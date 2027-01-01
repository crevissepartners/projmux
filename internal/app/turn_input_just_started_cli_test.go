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

// antigravityInputRun is an Antigravity Agent whose first turn runs, and is
// recorded in the Registry, until interrupt ends it.
type antigravityInputRun struct {
	f         processCreateCLI
	ctx       context.Context
	client    *projmux.Client
	run       *processResumeCLIInvocation
	past      coremetadata.ProcessSessionRecord
	interrupt func()
}

func startAntigravityInputRun(t *testing.T) antigravityInputRun {
	t.Helper()
	f := newProcessCreateCLI(t)
	script := patchFixture(t, agyOwnerFixture, " elif method=='session/prompt':", ` elif method=='session/cancel':
  emit(id=active,result=dict(stopReason='cancelled'))
  continue
 elif method=='session/prompt':
  if n['params']['prompt'][0]['text'].endswith('hold'):
   active=n['id']
   continue`)
	script = patchFixture(t, script, "{'protocolVersion':1}", "{'protocolVersion':1,'agentCapabilities':{'promptCapabilities':{'image':True}}}")
	script = patchFixture(t, script, " n=json.loads(line)", " open('"+f.trace+"','a').write(line)\n n=json.loads(line)")
	if err := os.WriteFile(filepath.Join(f.root, "agy"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	t.Cleanup(cancel)
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
	if err != nil {
		t.Fatal(err)
	}
	run := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeAntigravity, "--profile", "none", "--", "hold"))
	past := awaitProcessResumeRecord(t, ctx, f, run.ref, func(r *coremetadata.ProcessSessionRecord) bool {
		return r.TurnID != "" && r.SessionID != ""
	})
	interrupt := func() {
		t.Helper()
		if out, err := client.InterruptTurn(ctx, core.TurnRequest{Ref: run.ref}); err != nil || !out.Accepted {
			t.Fatalf("interrupt: %+v %v", out, err)
		}
		processCLIUntil(t, ctx, func() bool {
			snap, err := client.ReadAgentProcess(ctx, core.AgentProcessRequest{Agent: run.ref})
			return err == nil && !snap.Running
		})
	}
	return antigravityInputRun{f, ctx, client, run, past, interrupt}
}

// The Antigravity owner refuses an input that names another turn than its own,
// and records a turn in the Registry some time after it starts. Here that write
// is held back, so the Registry names no turn or the one before. Each input
// still joins the running turn once; an input that names the past turn, no turn
// or another binding still reaches nothing.
func TestAntigravityInputReachesTurnTheRegistryHasNotRecorded(t *testing.T) {
	for _, recorded := range []bool{false, true} {
		name := "no turn recorded"
		if recorded {
			name = "previous turn recorded"
		}
		t.Run(name, func(t *testing.T) {
			r := startAntigravityInputRun(t)
			f, ctx, client, run, past, interrupt := r.f, r.ctx, r.client, r.run, r.past, r.interrupt
			wantRecord := past.TurnID
			if !recorded {
				interrupt()
				awaitProcessResumeRecord(t, ctx, f, run.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.TurnID == "" })
				wantRecord = ""
			}
			// Update holds the Registry's writer lock while this runs; the
			// sentinel leaves the Registry as it was.
			held := errors.New("held")
			if _, err := f.store.Update(func(*coremetadata.Registry) error {
				if recorded {
					interrupt()
				}
				started, err := client.StartTurn(ctx, core.TurnRequest{Ref: run.ref, Text: "hold"})
				if err != nil || !started.Accepted || started.TurnID == past.TurnID {
					t.Fatalf("second turn: %+v %v", started, err)
				}
				reg, err := f.store.LoadReadOnly()
				if err != nil {
					t.Fatal(err)
				}
				pane, _ := processResumePane(reg, strings.TrimPrefix(run.ref, "uid:"))
				if pane == nil || pane.Status.ProcessSession.TurnID != wantRecord {
					t.Fatal("the Registry recorded the second turn")
				}

				binding := processSchemaBinding(past.Binding)
				socket := processHostSocket(aiModeAntigravity, f.store.Path(), binding.Pane, binding.Generation)
				inode, err := localipc.InspectOwnedSocket(socket)
				if err != nil {
					t.Fatal(err)
				}
				other := binding
				other.Generation += "-old"
				for _, action := range []string{"user-steer", "user-deliver"} {
					for name, target := range map[string]processForegroundRequest{
						"past turn":     {Authority: processhost.Authority{Binding: binding}, Turn: past.TurnID},
						"no turn":       {Authority: processhost.Authority{Binding: binding}},
						"other binding": {Authority: processhost.Authority{Binding: other}, Turn: started.TurnID},
					} {
						target.Authority.Connection, target.Authority.Session = binding.Operation, past.SessionID
						target.Action, target.Operation, target.Prompt = action, "op-"+action+name, "refused-input"
						result, err := callProcessForeground(ctx, socket, inode, pane.Status.Activation.Process.HostProcess, processHostRequest(aiModeAntigravity, nil, &target))
						if err != nil || result.Accepted || !result.Stale {
							t.Fatalf("%s to %s: %+v %v", action, name, result, err)
						}
					}
				}

				images := &core.TurnImages{[]byte("GIF89a")}
				for _, input := range []struct {
					text   string
					images *core.TurnImages
					send   func(context.Context, core.TurnRequest) (core.TurnResult, error)
				}{
					{"steer-text", nil, client.SteerTurn},
					{"deliver-text", nil, client.DeliverTurn},
					{"steer-image", images, client.SteerTurn},
					{"deliver-image", images, client.DeliverTurn},
				} {
					req := core.TurnRequest{Ref: run.ref, Text: "refused-input", Images: input.images, Generation: binding.Generation + "-old"}
					var refusal *projmux.Refusal
					if out, err := input.send(ctx, req); !errors.As(err, &refusal) || refusal.Code != projmux.CodeTurnStale || out.Accepted {
						t.Errorf("%s to another generation: %+v %v", input.text, out, err)
					}
					req.Text, req.Generation = input.text, binding.Generation
					out, err := input.send(ctx, req)
					if err != nil || !out.Accepted || out.OutcomeUnknown || out.Mode != "steer" || out.TurnID != started.TurnID || out.Acceptance != "host" || out.Delivery != "unconfirmed" {
						t.Errorf("%s: %+v %v", input.text, out, err)
					}
				}
				return held
			}); !errors.Is(err, held) {
				t.Fatal(err)
			}
			run.shutdown(t)
			raw, err := os.ReadFile(f.trace)
			if err != nil {
				t.Fatal(err)
			}
			for text, want := range map[string]int{"steer-text": 1, "deliver-text": 1, "steer-image": 1, "deliver-image": 1, "refused-input": 0} {
				if got := bytes.Count(raw, []byte(`"`+text+`"`)); got != want {
					t.Errorf("the provider read %s %d times, want %d", text, got, want)
				}
			}
		})
	}
}

// A turn that ended can stay in the Registry for a while too; here the write
// that clears it is held back. A deliver then starts one new turn. A steer, and
// an input that names the ended turn or another binding, still reach nothing.
func TestAntigravityDeliverStartsTurnWhileTheRegistryNamesTheEndedOne(t *testing.T) {
	for text, images := range map[string]*core.TurnImages{"deliver-text": nil, "deliver-image": {[]byte("GIF89a")}} {
		t.Run(text, func(t *testing.T) {
			r := startAntigravityInputRun(t)
			held := errors.New("held")
			if _, err := r.f.store.Update(func(*coremetadata.Registry) error {
				r.interrupt()
				reg, err := r.f.store.LoadReadOnly()
				if err != nil {
					t.Fatal(err)
				}
				pane, _ := processResumePane(reg, strings.TrimPrefix(r.run.ref, "uid:"))
				if pane == nil || pane.Status.ProcessSession.TurnID != r.past.TurnID {
					t.Fatal("the Registry no longer names the ended turn")
				}

				binding := processSchemaBinding(r.past.Binding)
				socket := processHostSocket(aiModeAntigravity, r.f.store.Path(), binding.Pane, binding.Generation)
				inode, err := localipc.InspectOwnedSocket(socket)
				if err != nil {
					t.Fatal(err)
				}
				other := binding
				other.Generation += "-old"
				for _, action := range []string{"user-steer", "user-deliver"} {
					for name, target := range map[string]processForegroundRequest{
						"ended turn":    {Authority: processhost.Authority{Binding: binding}, Turn: r.past.TurnID},
						"other binding": {Authority: processhost.Authority{Binding: other}},
					} {
						target.Authority.Connection, target.Authority.Session = binding.Operation, r.past.SessionID
						target.Action, target.Operation, target.Prompt = action, "op-"+action+name, "refused-input"
						result, err := callProcessForeground(r.ctx, socket, inode, pane.Status.Activation.Process.HostProcess, processHostRequest(aiModeAntigravity, nil, &target))
						if err != nil || result.Accepted || !result.Stale {
							t.Fatalf("%s to %s: %+v %v", action, name, result, err)
						}
					}
				}
				req := core.TurnRequest{Ref: r.run.ref, Text: "refused-input", Images: images, Generation: binding.Generation}
				var refusal *projmux.Refusal
				if out, err := r.client.SteerTurn(r.ctx, req); !errors.As(err, &refusal) || refusal.Code != projmux.CodeTurnStale || out.Accepted {
					t.Errorf("steer after the turn ended: %+v %v", out, err)
				}
				req.Generation += "-old"
				if out, err := r.client.DeliverTurn(r.ctx, req); !errors.As(err, &refusal) || refusal.Code != projmux.CodeTurnStale || out.Accepted {
					t.Errorf("deliver to another generation: %+v %v", out, err)
				}

				req.Text, req.Generation = text, binding.Generation
				out, err := r.client.DeliverTurn(r.ctx, req)
				if err != nil || !out.Accepted || out.OutcomeUnknown || out.Mode != "start" || out.TurnID == "" || out.TurnID == r.past.TurnID {
					t.Errorf("deliver: %+v %v", out, err)
				}
				return held
			}); !errors.Is(err, held) {
				t.Fatal(err)
			}
			r.run.shutdown(t)
			raw, err := os.ReadFile(r.f.trace)
			if err != nil {
				t.Fatal(err)
			}
			for text, want := range map[string]int{text: 1, "refused-input": 0} {
				// Guidance can precede the text in the same prompt.
				if got := bytes.Count(raw, []byte(text+`"`)); got != want {
					t.Errorf("the provider read %s %d times, want %d: %s", text, got, want, raw)
				}
			}
			if images != nil {
				sent := 0
				for line := range bytes.Lines(raw) {
					if bytes.Contains(line, []byte(text+`"`)) && bytes.Contains(line, []byte(`"R0lGODlh"`)) {
						sent++
					}
				}
				if sent != 1 {
					t.Errorf("the provider read the image with its text %d times, want 1: %s", sent, raw)
				}
			}
		})
	}
}
