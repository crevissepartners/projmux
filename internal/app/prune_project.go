package app

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/services/mutations"
)

// pruneProjectCandidate is one Project the missing-root prune would remove.
type pruneProjectCandidate struct {
	UID       string
	Name      string
	Root      string
	MissingAt time.Time
}

// pruneProjectCommand implements the canonical `prune project` route.
//
// The route is deliberately narrow and explicit. It only ever considers
// Projects whose `spec.root` is recorded as missing, it refuses to run without
// both `--missing` and `--older-than`, it lists a bounded set of candidates by
// default, and it deletes nothing at all until `--yes` is passed. A Project with
// a live runtime projection and a Project whose root has come back are both
// excluded, so a recovered Project can never be pruned by age alone. A live
// runtime includes a process Agent that is waking or working, and a sleeping
// Agent keeps its Project too.
type pruneProjectCommand struct {
	store *resourceStore
	now   func() time.Time
	// actor holds the deletion record's pane-chain actor seams.
	actor pruneDeletionActor
}

func newPruneProjectCommand() *pruneProjectCommand {
	return &pruneProjectCommand{store: newResourceStore(), now: time.Now, actor: newPruneDeletionActor()}
}

func (c *pruneProjectCommand) Run(args []string, stdout, stderr io.Writer) error {
	const spelling = "prune project"

	fs := flag.NewFlagSet(spelling, flag.ContinueOnError)
	fs.SetOutput(stderr)
	setRouteUsage(fs)
	missing := fs.Bool("missing", false, "select Projects whose spec.root has disappeared")
	olderThan := fs.String("older-than", "", "minimum age of the MissingRoot observation, for example 720h")
	yes := fs.Bool("yes", false, "actually delete the listed Projects")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return flagParseError(err)
	}
	if fs.NArg() != 0 {
		return usageError(fmt.Sprintf("%s does not accept positional arguments; got %q", spelling, fs.Arg(0)))
	}
	// Both selectors are mandatory. A bare `prune project` must never be able to
	// mean "every Project": the destructive scope has to be spelled out.
	if !*missing {
		return usageError(spelling + " requires --missing; it prunes only Projects whose spec.root has disappeared")
	}
	if strings.TrimSpace(*olderThan) == "" {
		return usageError(spelling + " requires --older-than <duration>, for example --older-than 720h")
	}
	age, err := time.ParseDuration(*olderThan)
	if err != nil {
		return usageError(fmt.Sprintf("%s --older-than %q is not a duration: %v", spelling, *olderThan, err))
	}
	if age < 0 {
		return usageError(spelling + " --older-than must not be negative")
	}

	registry, err := c.store.load()
	if err != nil {
		return MapMetadataError(err)
	}
	if len(registry.Projects) == 0 {
		_, err := fmt.Fprintf(stdout, "%s: no Projects are registered\n", spelling)
		return err
	}

	// Classification runs against a private copy, so the default listing never
	// writes the refreshed MissingRoot observations back to disk.
	preview := registry.Clone()
	mutator := c.store.mutator()
	if err := mutator.ObserveProjectRoots(&preview); err != nil {
		return MapMetadataError(err)
	}
	claims := newAgentClaimLookup(c.store.stateDir)
	candidates, kept := holdPruneProjects(preview, pruneProjectCandidates(preview, c.now().UTC(), age), claims)

	var protectedUIDs []string
	for _, entry := range candidates {
		protectedUIDs = append(protectedUIDs, entry.UID)
	}
	if err := mutations.ValidatePruneTargets(preview, coremetadata.KindProject, protectedUIDs); err != nil {
		return err
	}
	if !*yes {
		return writePruneProjectPlan(stdout, spelling, candidates, kept, true)
	}
	if len(candidates) == 0 {
		return writePruneProjectPlan(stdout, spelling, candidates, kept, false)
	}

	uids := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		uids = append(uids, candidate.UID)
	}
	var actor DeletionActor
	var affected []DeletionAffected
	var agents []string
	for _, uid := range uids {
		agents = append(agents, projectAgentUIDs(preview, uid)...)
	}
	release, err := lockAgentClaims(c.store.stateDir, preview, agents)
	if err != nil {
		return err
	}
	defer release()
	if err := c.store.mutate(coremetadata.KindProject, uids,
		func(working *coremetadata.Registry, mutator coremetadata.Mutator) error {
			if err := mutations.ValidatePruneTargets(*working, coremetadata.KindProject, uids); err != nil {
				return err
			}
			// Re-observe and re-select inside the lock: a root that came back
			// between the listing and the confirmation drops out of the set here
			// rather than being deleted on stale evidence.
			if err := mutator.ObserveProjectRoots(working); err != nil {
				return err
			}
			approved := map[string]bool{}
			current, held := holdPruneProjects(*working, pruneProjectCandidates(*working, c.now().UTC(), age), claims)
			for _, candidate := range current {
				approved[candidate.UID] = true
			}
			reasons := map[string]string{}
			for _, project := range held {
				reasons[project.UID] = project.Reason
			}
			for _, uid := range uids {
				if reason := reasons[uid]; reason != "" {
					return fmt.Errorf("%s: project %q is now kept (%s); nothing was deleted", spelling, uid, reason)
				}
				if !approved[uid] {
					return fmt.Errorf("%s: project %q no longer matches --missing --older-than; nothing was deleted", spelling, uid)
				}
			}
			actor = c.actor.observe(working)
			before := working.Clone()
			for _, uid := range uids {
				if err := mutator.DeleteProject(working, uid); err != nil {
					return err
				}
			}
			affected = deletionAffectedBetween(before, *working)
			return nil
		}); err != nil {
		return err
	}
	targets := make([]DeletionTarget, 0, len(candidates))
	for _, candidate := range candidates {
		targets = append(targets, DeletionTarget{Kind: string(coremetadata.KindProject), UID: candidate.UID, Name: candidate.Name})
	}
	c.actor.record(c.store, deletionOperationPruneProject, actor, targets, affected, stderr)
	return writePruneProjectPlan(stdout, spelling, candidates, kept, false)
}

// projectAgentUIDs lists the Agents deleting one Project would delete.
func projectAgentUIDs(registry coremetadata.Registry, projectUID string) []string {
	var out []string
	for _, window := range registry.WindowsOf(projectUID) {
		for _, agent := range registry.AgentsOf(window.Metadata.UID) {
			out = append(out, agent.Metadata.UID)
		}
	}
	return out
}

// The reasons an Agent keeps a Project from the missing-root prune.
const (
	// pruneKeptSleeping and pruneKeptWaking are not listed: a waiting Agent is
	// an ordinary state that needs no operator action.
	pruneKeptSleeping   = "agent=sleeping"
	pruneKeptWaking     = "agent=waking"
	pruneKeptUnreadable = "claim=unreadable"
)

// keptPruneProject is a candidate an Agent or its claim keeps.
type keptPruneProject struct {
	pruneProjectCandidate
	// Reason is the key=value the listing and the refusal name.
	Reason string
}

// holdPruneProjects splits the candidates an Agent keeps from the rest.
func holdPruneProjects(registry coremetadata.Registry, candidates []pruneProjectCandidate, claims agentClaimLookup) (remaining []pruneProjectCandidate, kept []keptPruneProject) {
	for _, candidate := range candidates {
		if reason := pruneProjectHold(registry, candidate.UID, claims); reason != "" {
			kept = append(kept, keptPruneProject{pruneProjectCandidate: candidate, Reason: reason})
			continue
		}
		remaining = append(remaining, candidate)
	}
	return remaining, kept
}

// pruneProjectHold names why one Project is kept, or "". A Pending or Running
// process Agent is judged by its phase alone and outranks a waiting one, which
// outranks a claim that cannot be read.
func pruneProjectHold(registry coremetadata.Registry, projectUID string, claims agentClaimLookup) string {
	reason := ""
	for _, uid := range projectAgentUIDs(registry, projectUID) {
		agent, ok := registry.Agent(uid)
		if !ok {
			continue
		}
		phase := agent.Status.Phase
		if (phase == coremetadata.PhasePending || phase == coremetadata.PhaseRunning) && holdsProcessPane(registry, *agent) {
			return "agent=" + strings.ToLower(string(phase))
		}
		switch claims.judge(registry, *agent) {
		case agentClaimSleeping:
			reason = pruneKeptSleeping
		case agentClaimWaking:
			reason = pruneKeptWaking
		case agentClaimUnreadable:
			if reason == "" {
				reason = pruneKeptUnreadable
			}
		}
	}
	return reason
}

// pruneProjectCandidates selects the Projects eligible for a missing-root prune.
func pruneProjectCandidates(registry coremetadata.Registry, now time.Time, age time.Duration) []pruneProjectCandidate {
	var out []pruneProjectCandidate
	for _, project := range registry.Projects {
		condition, ok := project.HasCondition(coremetadata.ConditionMissingRoot)
		if !ok || condition.Status != coremetadata.ConditionTrue {
			// The root exists again. A recovered Project keeps its uid and is
			// never pruned by age.
			continue
		}
		if session := project.Status.Session; session != nil && session.Live {
			// A live runtime is proof the Project is still in use.
			continue
		}
		if now.Sub(condition.FirstObservedAt.UTC()) < age {
			continue
		}
		out = append(out, pruneProjectCandidate{
			UID:       project.Metadata.UID,
			Name:      project.Metadata.Name,
			Root:      project.Spec.Root,
			MissingAt: condition.FirstObservedAt.UTC(),
		})
	}
	return out
}

// writePruneProjectPlan renders the bounded candidate listing.
//
// The listing is capped at the same bound the selector contract uses for
// ambiguity output, so a wide match reports a count instead of flooding a
// terminal or a log.
func writePruneProjectPlan(stdout io.Writer, spelling string, candidates []pruneProjectCandidate, kept []keptPruneProject, dryRun bool) error {
	var b strings.Builder
	listed := slices.DeleteFunc(slices.Clone(kept), func(project keptPruneProject) bool {
		return project.Reason == pruneKeptSleeping || project.Reason == pruneKeptWaking
	})
	if len(candidates) == 0 && len(listed) == 0 {
		fmt.Fprintf(&b, "%s: no Project matches --missing --older-than\n", spelling)
		_, err := io.WriteString(stdout, b.String())
		return err
	}
	verb := "deleted"
	if dryRun {
		verb = "would delete"
	}
	fmt.Fprintf(&b, "%s: %s %d project%s\n", spelling, verb, len(candidates), plural(len(candidates)))
	shown := candidates
	omitted := 0
	if len(shown) > selector.MaxCandidates {
		omitted = len(shown) - selector.MaxCandidates
		shown = shown[:selector.MaxCandidates]
	}
	for _, candidate := range shown {
		fmt.Fprintf(&b, "  project/%s uid=%s root=%s missingSince=%s\n",
			candidate.Name, candidate.UID, candidate.Root, candidate.MissingAt.Format("2006-01-02T15:04:05Z"))
	}
	if omitted > 0 {
		fmt.Fprintf(&b, "  ... %d more omitted\n", omitted)
	}
	for i, project := range listed {
		if i == selector.MaxCandidates {
			fmt.Fprintf(&b, "  ... %d more kept\n", len(listed)-i)
			break
		}
		fmt.Fprintf(&b, "  kept project/%s uid=%s %s\n", project.Name, project.UID, project.Reason)
	}
	if dryRun {
		b.WriteString("dry-run: nothing was deleted; re-run with --yes to delete\n")
	}
	_, err := io.WriteString(stdout, b.String())
	return err
}
