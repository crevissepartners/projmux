package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// An owner records a turn in the Registry some time after it starts. Here that
// write is held back, so the Registry still names the turn before the running
// one. The interrupt reaches the running turn once; an interrupt that names the
// past turn, or another binding, still reaches nothing.
func TestInterruptReachesTurnTheRegistryHasNotRecorded(t *testing.T) {
	for _, tc := range []struct{ provider, via, wire string }{
		{aiModeClaude, operatorTestClient, `"subtype":"interrupt"`},
		{aiModeCodex, "", `"method":"turn/interrupt"`},
		{aiModeAntigravity, "", `"method":"session/cancel"`},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			var f processCreateCLI
			args := []string{"--", "hold"}
			if tc.provider == aiModeCodex {
				f = newProcessCodexCreateCLI(t).processCreateCLI
				args = append([]string{"--provider", aiModeCodex, "--profile", "none"}, args...)
			} else {
				f = newProcessCreateCLI(t)
			}
			if tc.provider == aiModeAntigravity {
				args = append([]string{"--provider", aiModeAntigravity, "--profile", "none"}, args...)
				script := patchFixture(t, agyOwnerFixture, " elif method=='session/prompt':", ` elif method=='session/cancel':
  emit(id=active,result=dict(stopReason='cancelled'))
  continue
 elif method=='session/prompt':
  if n['params']['prompt'][0]['text'].endswith('hold'):
   active=n['id']
   continue`)
				script = patchFixture(t, script, " n=json.loads(line)", " open('"+f.trace+"','a').write(line)\n n=json.loads(line)")
				if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte(script), 0700); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			paths, err := config.DefaultPathsFromEnv()
			if err != nil {
				t.Fatal(err)
			}
			client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
			if err != nil {
				t.Fatal(err)
			}
			run := startResumeCLIInvocation(t, ctx, f, f.args(args...))
			past := awaitProcessResumeRecord(t, ctx, f, run.ref, func(r *coremetadata.ProcessSessionRecord) bool {
				return r.TurnID != "" && (r.SessionID != "" || r.ThreadID != "")
			})
			interrupts := func() int {
				raw, err := os.ReadFile(f.trace)
				if err != nil {
					t.Fatal(err)
				}
				return bytes.Count(raw, []byte(tc.wire))
			}
			running := func(want bool) {
				t.Helper()
				processCLIUntil(t, ctx, func() bool {
					snap, err := client.ReadAgentProcess(ctx, core.AgentProcessRequest{Agent: run.ref})
					return err == nil && snap.Running == want
				})
			}
			req := core.TurnRequest{Ref: run.ref, Via: tc.via}
			// Update holds the Registry's writer lock while this runs; the
			// sentinel leaves the Registry as it was.
			held := errors.New("held")
			if _, err := f.store.Update(func(*coremetadata.Registry) error {
				if out, err := client.InterruptTurn(ctx, req); err != nil || !out.Accepted {
					t.Fatalf("interrupt of the recorded turn: %+v %v", out, err)
				}
				running(false)
				if out, err := client.InterruptTurn(ctx, req); err == nil || out.Accepted || interrupts() != 1 {
					t.Fatalf("interrupt of an idle Agent: %+v %v, sent %d", out, err, interrupts())
				}
				if out, err := client.StartTurn(ctx, core.TurnRequest{Ref: run.ref, Text: "hold"}); err != nil || !out.Accepted {
					t.Fatalf("second turn: %+v %v", out, err)
				}
				running(true)

				reg, err := f.store.LoadReadOnly()
				if err != nil {
					t.Fatal(err)
				}
				pane, _ := processResumePane(reg, strings.TrimPrefix(run.ref, "uid:"))
				if pane == nil || pane.Status.ProcessSession.TurnID != past.TurnID {
					t.Fatal("the Registry recorded the second turn")
				}
				binding := processSchemaBinding(past.Binding)
				session := past.SessionID
				if tc.provider == aiModeCodex {
					session = past.ThreadID
				}
				socket := processHostSocket(tc.provider, f.store.Path(), binding.Pane, binding.Generation)
				inode, err := localipc.InspectOwnedSocket(socket)
				if err != nil {
					t.Fatal(err)
				}
				ask := func(observe *processhost.Binding, interrupt *processForegroundRequest) processForegroundResult {
					t.Helper()
					result, err := callProcessForeground(ctx, socket, inode, pane.Status.Activation.Process.HostProcess, processHostRequest(tc.provider, observe, interrupt))
					if err != nil {
						t.Fatal(err)
					}
					return result
				}
				seen := ask(&binding, nil).Observation
				if seen == nil || !seen.Turn {
					t.Fatalf("owner observation: %+v", seen)
				}
				other := binding
				other.Generation += "-old"
				for name, target := range map[string]processForegroundRequest{
					"past turn":     {Authority: processhost.Authority{Binding: binding, Connection: binding.Operation, Session: session}, Turn: past.TurnID},
					"no turn":       {Authority: processhost.Authority{Binding: binding, Connection: binding.Operation, Session: session}},
					"other binding": {Authority: processhost.Authority{Binding: other, Connection: binding.Operation, Session: session}, Turn: seen.TurnID},
				} {
					target.Action, target.Operation = "interrupt", "op-"+name
					if result := ask(nil, &target); result.Accepted || !result.Stale {
						t.Fatalf("%s: %+v", name, result)
					}
				}
				stale := req
				stale.Generation = binding.Generation + "-old"
				var refusal *projmux.Refusal
				if out, err := client.InterruptTurn(ctx, stale); !errors.As(err, &refusal) || refusal.Code != projmux.CodeTurnStale || out.Accepted {
					t.Fatalf("other generation: %+v %v", out, err)
				}
				if interrupts() != 1 {
					t.Fatalf("a refused interrupt reached the provider: %d", interrupts())
				}

				if out, err := client.InterruptTurn(ctx, req); err != nil || !out.Accepted || out.OutcomeUnknown {
					t.Fatalf("interrupt of the unrecorded turn: %+v %v", out, err)
				}
				if seen.TurnID == "" || seen.TurnID == past.TurnID {
					t.Fatalf("owner's running turn: %+v", seen)
				}
				running(false)
				return held
			}); !errors.Is(err, held) {
				t.Fatal(err)
			}
			if interrupts() != 2 {
				t.Fatalf("provider interrupts = %d, want one per turn", interrupts())
			}
			run.shutdown(t)
		})
	}
}
