package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// relaunchInputFixture is a retired Claude Agent whose relaunch is run in its
// two steps, the claim and the commit of the new launch.
type relaunchInputFixture struct {
	t    *testing.T
	c    *agentCommand
	opts processAgentResumeOptions
	now  time.Time
	dir  string
}

func newRelaunchInputFixture(t *testing.T) *relaunchInputFixture {
	t.Helper()
	c, opts := deferredClaimFixture(t)
	f := &relaunchInputFixture{t: t, c: c, opts: opts, now: time.Now(), dir: t.TempDir()}
	reg, err := c.loadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	// The fixture's run ended: a relaunch plans over a retired provider only.
	agent, _ := reg.Agent(opts.Agent.UID)
	pane, _ := processResumePane(reg, opts.Agent.UID)
	binding, code := pane.Status.ProcessSession.Binding, 0
	receipt := &coremetadata.TerminationEvidence{Source: coremetadata.TerminationSourceSupervisor, Classification: coremetadata.TerminationNormal, ObservedAt: f.now.UTC(), PaneUID: binding.PaneUID, AgentUID: binding.AgentUID, Generation: binding.Generation, OperationID: binding.OperationID, ExitCode: &code}
	pane.Status.LastTermination, agent.Status.LastTermination = receipt.Clone(), receipt.Clone()
	c.messageNow = func() time.Time { return f.now }
	c.loadRegistry = func() (coremetadata.Registry, error) { return reg.Clone(), nil }
	c.rebind = &agentRebinder{create: &createCommand{store: &resourceStore{mutator: intmetadata.DefaultMutator, update: func(change func(*coremetadata.Registry) error) (coremetadata.Registry, error) {
		next := reg.Clone()
		if err := change(&next); err != nil {
			return reg.Clone(), err
		}
		reg = next
		return reg.Clone(), nil
	}}}}
	return f
}

func (f *relaunchInputFixture) claim() *deferredProcessClaim {
	f.t.Helper()
	claim, err := f.c.claimDeferredProcessAgent(context.Background(), f.opts, true)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { _ = claim.Close() })
	return claim
}

func (f *relaunchInputFixture) commit(claim *deferredProcessClaim, model string) {
	f.t.Helper()
	reg, err := f.c.loadRegistry()
	if err != nil {
		f.t.Fatal(err)
	}
	agent, _ := reg.Agent(claim.record.Agent)
	pane, _ := processResumePane(reg, claim.record.Agent)
	candidate := processResumeCandidate{Agent: agent.Clone(), Pane: pane.Clone(), Record: *pane.Status.ProcessSession.Clone()}
	annotations := maps.Clone(agent.Metadata.Annotations)
	if annotations == nil {
		annotations = map[string]string{}
	}
	annotations[coremetadata.AnnotationAgentModel] = model
	record := &deferredLaunchRecord{Version: 1, Agent: claim.record.Agent, Retired: candidate.Record, OldSpec: agent.Spec, NewSpec: agent.Spec, OldAnnotations: agent.Metadata.Annotations, NewAnnotations: annotations, Command: processhost.Command{Path: "/bin/true", Dir: f.dir, Args: []string{"--model", model}}, Model: model}
	if err = f.c.commitDeferredRelaunch(context.Background(), claim, candidate, record); err != nil {
		f.t.Fatal(err)
	}
}

func (f *relaunchInputFixture) send(text string) {
	f.t.Helper()
	unlock, err := lockDeferredClaim(f.c.deferredClaimPath(f.opts.Agent.UID))
	if err != nil {
		f.t.Fatal(err)
	}
	defer unlock()
	if _, handled, err := f.c.acceptDeferredUserTurn(f.opts.Agent.UID, text); err != nil || !handled {
		f.t.Fatal("input not accepted", handled, err)
	}
}

func (f *relaunchInputFixture) input() *deferredUserInput {
	f.t.Helper()
	input, err := f.c.readDeferredInput(f.opts.Agent.UID)
	if err != nil || input == nil {
		f.t.Fatal("recorded input", input, err)
	}
	return input
}

// dies gives the claim and the input it accepted to a claimant that is gone.
func (f *relaunchInputFixture) dies(claim *deferredProcessClaim) {
	f.t.Helper()
	dead := claim.record
	dead.Process.Start += "-dead"
	input := f.input()
	input.Process = dead.Process
	if err := writeDeferredClaim(claim.path, dead); err != nil {
		f.t.Fatal(err)
	}
	if err := f.c.writeDeferredInput(input); err != nil {
		f.t.Fatal(err)
	}
	if _, _, err := localipc.Process(dead.Process.PID); err != nil || deferredClaimLive(dead) {
		f.t.Fatal("the earlier claimant still counts as live", err)
	}
}

// A relaunch accepts a person's input from its claim on. One accepted before it
// commits the new launch starts the provider on that launch, once.
func TestDeferredRelaunchCarriesInputAcceptedBeforeItsCommit(t *testing.T) {
	for _, again := range []bool{false, true} {
		name := "first relaunch"
		if again {
			name = "over a prepared launch"
		}
		t.Run(name, func(t *testing.T) {
			f := newRelaunchInputFixture(t)
			if again {
				earlier := f.claim()
				f.commit(earlier, "earlier-model")
				if err := earlier.Close(); err != nil {
					t.Fatal(err)
				}
			}
			claim := f.claim()
			f.send("while relaunching")
			f.commit(claim, "new-model")
			launch, err := f.c.readDeferredLaunch(claim.record.Agent)
			if err != nil || launch == nil || launch.Model != "new-model" {
				t.Fatal("committed launch", launch, err)
			}
			taken, err := claim.takeDeferredInput(context.Background())
			if err != nil || taken == nil || taken.Text != "while relaunching" || taken.Recipe != deferredLaunchDigest(launch) {
				t.Fatalf("the input was not handed over: taken=%+v recorded=%+v %v", taken, f.input(), err)
			}
			if twice, err := claim.takeDeferredInput(context.Background()); err == nil || twice != nil {
				t.Fatal("the input was handed over twice", twice)
			}
		})
	}
}

// An input is refused on arrival when its record could not take the digest of
// the launch a relaunch commits; the longest accepted one is still handed over,
// and neither stops the relaunch.
func TestDeferredRelaunchCommitsOverTheLongestInput(t *testing.T) {
	f := newRelaunchInputFixture(t)
	claim := f.claim()
	offer := func(size int) error {
		unlock, err := lockDeferredClaim(claim.path)
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		// JSON writes "<" as six bytes, so the record meets its bound before the
		// text does.
		escaped := size / 6
		_, _, err = f.c.acceptDeferredUserTurn(f.opts.Agent.UID, strings.Repeat("<", escaped)+strings.Repeat("x", size-6*escaped))
		return err
	}
	size := 65536
	for ; size > 0; size-- {
		err := offer(size)
		if err == nil {
			break
		}
		if !errors.Is(err, mutationruntime.ErrDeferredStateBound) {
			t.Fatal("refusal", err)
		}
	}
	want := f.input().Text
	f.commit(claim, "new-model")
	if taken, err := claim.takeDeferredInput(context.Background()); err != nil || taken == nil || taken.Text != want || len(want) == 0 {
		t.Fatalf("the longest input was not handed over: %v", err)
	}
	info, err := os.Stat(f.c.deferredStatePath("deferred-inputs", f.opts.Agent.UID))
	if err != nil || info.Size() != 65536 {
		t.Fatalf("the record does not reach its bound: %v %v", info, err)
	}
}

// Every other unsubmitted input still ends undelivered when the launch changes.
func TestDeferredRelaunchCommitEndsOtherInputs(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		claimed      func(*relaunchInputFixture) *deferredProcessClaim
	}{
		{"left by a dead claimant", "stale-binding", func(f *relaunchInputFixture) *deferredProcessClaim {
			earlier := f.claim()
			f.send("to the earlier claimant")
			f.dies(earlier)
			claim := f.claim()
			if input := f.input(); input.Phase != "pending" || input.Nonce != claim.record.Nonce {
				f.t.Fatalf("the new claim did not take the input over: %+v", input)
			}
			return claim
		}},
		{"expired", "deadline-expired", func(f *relaunchInputFixture) *deferredProcessClaim {
			claim := f.claim()
			f.send("too late")
			f.now = f.now.Add(deferredUserDeadline)
			return claim
		}},
		{"another conversation", "stale-binding", func(f *relaunchInputFixture) *deferredProcessClaim {
			claim := f.claim()
			f.send("elsewhere")
			input := f.input()
			input.Session = "another-conversation"
			if err := f.c.writeDeferredInput(input); err != nil {
				f.t.Fatal(err)
			}
			return claim
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRelaunchInputFixture(t)
			claim := tc.claimed(f)
			f.commit(claim, "new-model")
			if input := f.input(); input.Phase != "settled" || input.Success || input.Unknown || input.Text != "" || input.Reason != tc.reason {
				t.Fatalf("input %+v, want %s", input, tc.reason)
			}
			if taken, err := claim.takeDeferredInput(context.Background()); err != nil || taken != nil {
				t.Fatal("an ended input was handed over", taken, err)
			}
		})
	}
}
