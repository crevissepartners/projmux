package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	m "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func hostLostPolicyClient(t *testing.T, f processCreateCLI) *projmux.Client {
	t.Helper()
	client, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: f.root + "/config/projmux", StateDir: f.root + "/state/projmux", ProjmuxExecutable: f.binary})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func hostLostPolicyRequest(provider, ref string, policy core.ResumeHostLostPolicy) core.ResumeAgentRequest {
	req := core.ResumeAgentRequest{Ref: ref, Detach: true, HostLost: policy}
	if provider == aiModeClaude {
		req.Prompt = "policy first input"
	}
	return req
}

// requireHostLostPolicyRefused expects the existing refusal: reply code
// process-resume-refused with the token in the message, and no Registry change.
func requireHostLostPolicyRefused(t *testing.T, err error, token string, f processCreateCLI, before m.Registry, step string) {
	t.Helper()
	var refusal *projmux.Refusal
	if !errors.As(err, &refusal) || string(refusal.Code) != "process-resume-refused" || !strings.Contains(err.Error(), token) {
		t.Fatalf("%s: want process-resume-refused with %s, got %#v (%v)", step, token, refusal, err)
	}
	if !reflect.DeepEqual(before, mustRegistry(t, f)) {
		t.Fatalf("%s: a refused resume changed the Registry", step)
	}
}

// ResumeAgentRequest.HostLost requires or refuses a host-lost resume in the
// owner process that also decides the candidate.
func TestPublicResumeAgentHostLostPolicyCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider+"/host-lost", func(t *testing.T) {
			f := hostLostCLIProviderFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			ref, before, old := recordedLostHostCLI(t, ctx, f, provider)
			cleanupDetachedResume(t, f, ref)
			client := hostLostPolicyClient(t, f)
			_, err := client.ResumeAgent(ctx, hostLostPolicyRequest(provider, ref, core.ResumeHostLostRefuse))
			requireHostLostPolicyRefused(t, err, "process-resume-not-resumable", f, before, "refuse a host-lost Agent")
			resumed, err := client.ResumeAgent(ctx, hostLostPolicyRequest(provider, ref, core.ResumeHostLostRequire))
			if err != nil {
				t.Fatal(err)
			}
			if resumed.Binding.AgentUID != old.Binding.AgentUID || resumed.Binding.Generation == old.Binding.Generation {
				t.Fatalf("require did not start a new generation of the same Agent: %+v", resumed.Binding)
			}
			next := awaitProcessResumeRecord(t, ctx, f, ref, func(r *m.ProcessSessionRecord) bool {
				return r.Binding.Generation != old.Binding.Generation && r.ConnectionID != ""
			})
			if next.SessionID != old.SessionID || next.ThreadID != old.ThreadID {
				t.Fatal("the conversation was replaced")
			}
		})
		t.Run(provider+"/offline", func(t *testing.T) {
			f := hostLostCLIProviderFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", provider, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first dialogue"))
			awaitDetachedInitialConversation(t, ctx, f, first.ref)
			first.shutdown(t)
			old := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *m.ProcessSessionRecord) bool { return r.ResumeState == m.ProcessResumable })
			cleanupDetachedResume(t, f, first.ref)
			client := hostLostPolicyClient(t, f)
			before := mustRegistry(t, f)
			_, err := client.ResumeAgent(ctx, hostLostPolicyRequest(provider, first.ref, core.ResumeHostLostRequire))
			requireHostLostPolicyRefused(t, err, "process-resume-not-resumable", f, before, "require on a resumable Agent")
			if _, err = client.ResumeAgent(ctx, hostLostPolicyRequest(provider, first.ref, core.ResumeHostLostRefuse)); err != nil {
				t.Fatal(err)
			}
			next := awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *m.ProcessSessionRecord) bool {
				return r.Binding.Generation != old.Binding.Generation && r.ConnectionID != ""
			})
			if next.SessionID != old.SessionID || next.ThreadID != old.ThreadID {
				t.Fatal("the conversation was replaced")
			}
			before = mustRegistry(t, f)
			_, err = client.ResumeAgent(ctx, hostLostPolicyRequest(provider, first.ref, core.ResumeHostLostRequire))
			requireHostLostPolicyRefused(t, err, "process-resume-owned", f, before, "require while an owner is alive")
		})
	}
}

// A resume whose provider answers for another conversation is refused. The
// refused generation is then the Pane's newest while the attention row still
// names the one before it; the same Agent must stay resumable all the same.
func TestProcessClaudeResumeAfterRefusedResumeCLI(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	const refused = "provider did not accept recorded session"
	for _, source := range []string{"host-lost", "stopped"} {
		for _, route := range []string{"sdk", "detach", "foreground"} {
			t.Run(source+"/"+route, func(t *testing.T) {
				f := hostLostCLIProviderFixture(t, aiModeClaude)
				path, wrongSession := filepath.Join(f.root, "provider.py"), filepath.Join(f.root, "wrong-session")
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				script := patchFixture(t, string(raw),
					"  emit({'type':'system','subtype':'init','session_id':'process-session'})\n  if prompt",
					"  emit({'type':'system','subtype':'init','session_id':'other-session' if os.path.exists(os.path.join(os.environ['PMX_TEST_PROCESS_ROOT'],'wrong-session')) else 'process-session'})\n  if prompt")
				if err = os.WriteFile(path, []byte(script), 0600); err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				var ref string
				var old m.ProcessSessionRecord
				if source == "host-lost" {
					ref, _, old = recordedLostHostCLI(t, ctx, f, aiModeClaude)
				} else {
					first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeClaude, "--profile", "none", "--", "first dialogue"))
					awaitDetachedInitialConversation(t, ctx, f, first.ref)
					first.shutdown(t)
					ref = first.ref
					old = awaitProcessResumeRecord(t, ctx, f, ref, func(r *m.ProcessSessionRecord) bool { return r.ResumeState == m.ProcessResumable })
				}
				cleanupDetachedResume(t, f, ref)
				client := hostLostPolicyClient(t, f)
				resume := func() error {
					if route == "sdk" {
						_, err := client.ResumeAgent(ctx, core.ResumeAgentRequest{Ref: ref, Detach: true, Prompt: "continue dialogue"})
						return err
					}
					args := []string{"agent", "resume", ref}
					if route == "detach" {
						args = append(args, "--detach")
					}
					out, err := exec.CommandContext(ctx, f.binary, append(args, "--", "continue dialogue")...).CombinedOutput()
					if err != nil {
						return fmt.Errorf("%w: %s", err, out)
					}
					return nil
				}
				if err = os.WriteFile(wrongSession, nil, 0600); err != nil {
					t.Fatal(err)
				}
				last := old.Binding.Generation
				// The second refusal starts from the generation the first left.
				for _, attempt := range []string{"first", "second"} {
					if err = resume(); err == nil || !strings.Contains(err.Error(), refused) {
						t.Fatalf("%s resume: want %q, got %v", attempt, refused, err)
					}
					// A detached refusal returns before its generation is retired.
					failed := awaitProcessResumeRecord(t, ctx, f, ref, func(r *m.ProcessSessionRecord) bool {
						return r.Binding.Generation != last && r.ResumeState == m.ProcessResumable
					})
					if failed.SessionID != old.SessionID {
						t.Fatalf("%s refused resume replaced the recorded conversation: %q", attempt, failed.SessionID)
					}
					last = failed.Binding.Generation
				}
				if err = os.Remove(wrongSession); err != nil {
					t.Fatal(err)
				}
				if route == "foreground" {
					run := startResumeCLIInvocation(t, ctx, f, []string{"agent", "resume", ref, "--", "continue dialogue"})
					defer run.shutdown(t)
				} else if err = resume(); err != nil {
					t.Fatalf("resume after refused resumes: %v", err)
				}
				next := awaitProcessResumeRecord(t, ctx, f, ref, func(r *m.ProcessSessionRecord) bool {
					return r.Binding.Generation != last && r.ConnectionID != ""
				})
				if next.Binding.AgentUID != old.Binding.AgentUID || next.Binding.PaneUID != old.Binding.PaneUID || next.SessionID != old.SessionID {
					t.Fatalf("the Agent or its conversation was replaced: %+v", next)
				}
			})
		}
	}
}
