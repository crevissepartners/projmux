package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

func TestCLIRelaunchRefusalBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, flag, message string
		parser, settings    bool
	}{
		{name: "unsupported provider", flag: "--effort=max", message: `is a "antigravity" Agent; --model and --effort apply only to --provider claude or codex (relaunch-provider-unsupported)`},
		{name: "no conversation", flag: "--effort=max", message: "has no provider conversation to resume; projmux records one the first time its provider hook fires (relaunch-no-conversation)"},
		{name: "unknown instructions", flag: "--instructions=absent", message: `cannot take instructions absent: persona-not-found: instructions "absent" does not exist`, settings: true},
		{name: "unknown profile", flag: "--profile=absent", message: `cannot take profile "absent": profile-not-found: profile "absent" does not exist`, settings: true},
		{name: "missing root before settings", flag: "--instructions=absent"},
		{name: "malformed effort", flag: "--effort=huge", message: "--effort must be one of: low, medium, high, xhigh, max; nothing was changed"},
		{name: "malformed model", flag: "--model=a b", message: `--model "a b" is not a model name; nothing was changed`},
		{name: "malformed profile", flag: "--profile=-x", message: `profile-name-invalid: profile "-x" `, parser: true},
		{name: "malformed instructions", flag: "--instructions=.x", message: `persona-name-invalid: instructions ".x" `, parser: true},
		{name: "malformed reset item", flag: "--reset=bogus", message: `--reset "bogus" is not an item; want instructions,model,effort, or all; nothing was changed`, parser: true},
	} {
		for _, mode := range []string{"--dry-run", "--yes"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				f := newRelaunchFixture(t)
				f.command.resolveWorkspace = nil // Use the production resolver, including stat.
				f.writePersona(t, "reviewer", "Review changes.\n")
				project, _ := f.store.registry.Project("prj-alpha")
				project.Spec.Root = t.TempDir()
				agent, _ := f.store.registry.Agent(personaAttachAgent)
				agent.Spec.Workspace = metadata.AgentWorkspace{}
				want := tc.message
				switch tc.name {
				case "unsupported provider":
					agent.Spec.Provider = "antigravity"
					agent.Status.SessionRef = &metadata.AgentSessionRef{Provider: "antigravity", Antigravity: &metadata.AntigravitySessionRef{ConversationID: "antigravity-exact"}}
				case "no conversation":
					agent.Status.SessionRef = nil
				case "missing root before settings":
					root := filepath.Join(project.Spec.Root, "missing")
					project.Spec.Root = root
					want = fmt.Sprintf(`cannot be resumed: agent resume: owner Project root %q: stat %s: no such file or directory (relaunch-no-conversation)`, root, root)
				}
				if err := f.store.registry.Validate(); err != nil {
					t.Fatal(err)
				}
				before, annotations := f.store.snapshot(), f.agent(t).Metadata.Annotations
				// Count accesses to the isolated settings home through the resume
				// launcher. Restore before the zero-effect check reads snapshots.
				home := f.planner.homeDir
				settingsReads := 0
				f.planner.homeDir = func() (string, error) {
					settingsReads++
					return home()
				}
				out, stderr, err := runRoute(t, f.command, "relaunch", "uid:"+personaAttachAgent,
					"--project", "uid:prj-alpha", "--window", "uid:win-alpha-main", tc.flag, mode, "--socket", "test", "-o", "json")
				f.planner.homeDir = home
				if err == nil || !IsUsageError(err) || !strings.Contains(err.Error(), want) || !strings.HasSuffix(err.Error(), "nothing was changed") || out != "" {
					t.Fatalf("relaunch stdout=%q stderr=%q err=%v; want a usage refusal containing %q", out, stderr, err, want)
				}
				if (tc.parser && !strings.Contains(stderr, err.Error())) || (!tc.parser && stderr != "") {
					t.Fatalf("relaunch stderr=%q for err=%v; parser refusal=%t", stderr, err, tc.parser)
				}
				if (settingsReads > 0) != tc.settings {
					t.Fatalf("settings home accesses=%d, want access=%t", settingsReads, tc.settings)
				}
				assertRelaunchNothingChanged(t, f, before, annotations)
			})
		}
	}
}
