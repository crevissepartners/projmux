package app

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/integrations/agents/codexbroker"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

func TestCLIRelaunchPendingCodexTransferSkipsController(t *testing.T) {
	const ref = "uid:" + personaAttachAgent
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"dry-run", []string{"--dry-run"}, "pending Codex transfer recovery; nothing was changed"},
		{"confirmed", []string{"--yes"}, "recover the previous exact recipe first"},
		{"not-confirmed", []string{"--effort", "low"}, "recover the previous exact recipe first"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
				t.Setenv(name, t.TempDir())
			}
			f, _, controller, annotations := codexRelaunchFixture(t)
			state := t.TempDir()
			f.command.store.stateDir = func() (string, error) { return state, nil }
			source := f.agent(t).Clone()
			pane, ok := f.store.registry.Pane(personaAttachPane)
			if !ok {
				t.Fatal("missing source Pane")
			}
			journal := mutationruntime.CodexHostTransferPath(state, source.Metadata.UID)
			record := &codexHostTransferRecord{
				Version: 1, Source: source, Pane: pane.Clone(), Phase: "restored",
				Receipt: codexbroker.TransferReceipt{
					Token:  strings.Repeat("a", 64),
					Source: codexbroker.TransferSource{Agent: source.Metadata.UID, Pane: pane.Metadata.UID},
				},
			}
			if err := writeCodexHostTransfer(journal, record); err != nil {
				t.Fatal(err)
			}
			pending, err := os.ReadFile(journal)
			if err != nil {
				t.Fatal(err)
			}
			before := f.store.snapshot()

			out, _, err := runRoute(t, f.command, append([]string{"relaunch", ref}, tc.args...)...)
			if out != "" || !IsUsageError(err) || !strings.Contains(err.Error(), tc.want+"; recover with: ") {
				t.Fatalf("pending transfer: stdout=%q err=%v, want a recovery refusal", out, err)
			}
			if len(controller.probes) != 0 || len(controller.resumes) != 0 {
				t.Fatalf("pending transfer: probes=%v resumes=%d, want neither", controller.probes, len(controller.resumes))
			}
			assertRelaunchNothingChanged(t, f, before, annotations)
			if after, err := os.ReadFile(journal); err != nil || !bytes.Equal(after, pending) {
				t.Fatalf("pending journal changed or became unreadable: %v", err)
			}

			// With only the journal removed, a settings relaunch must reach both
			// controller hooks on this same fixture.
			if err := os.Remove(journal); err != nil {
				t.Fatal(err)
			}
			if _, _, err := runRoute(t, f.command, "relaunch", ref, "--effort", "low"); err != nil {
				t.Fatalf("relaunch without pending transfer: %v", err)
			}
			if !slices.Equal(controller.probes, []string{resumeFixtureConversation}) || len(controller.resumes) != 1 {
				t.Fatalf("no pending transfer: probes=%v resumes=%d, want one of each", controller.probes, len(controller.resumes))
			}
		})
	}
}
