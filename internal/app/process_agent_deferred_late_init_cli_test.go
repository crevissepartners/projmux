package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// A waking claim waits longer than the ordinary init limit, and agent stop ends
// that wait at once: the provider never sent init, so the message is refused.
func TestDeferredClaimWakeOutlastsTheStartupLimitAndStopsAtOnceActualCLI(t *testing.T) {
	f := deferredResumeCLIFixture(t, aiModeClaude)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	first := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeClaude, "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "first task"))
	awaitProcessConversationConfirmed(t, ctx, f, first.ref)
	first.shutdown(t)
	awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	source := startResumeCLIInvocation(t, ctx, f, f.args("--provider", aiModeClaude, "--name", "source", "--profile", "none", "--model", "stub-model", "--effort", "low", "--", "source task"))
	awaitProcessResumeRecord(t, ctx, f, source.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ConnectionID != "" })
	claim := startDeferredCLIClaim(t, ctx, f, first.ref)

	path := filepath.Join(f.root, "provider.py")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("import sys,time\nif '--resume' in sys.argv: time.sleep(60)\n"+string(raw)), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(ctx, f.binary, "agent", "message", "send", first.ref, "--source", source.ref, "--message-ref", "late-init-stop", "--ttl", "5m", "--", "deferred task").CombinedOutput(); err != nil {
		t.Fatalf("send: %v %s", err, out)
	}
	ended := make(chan error, 1)
	go func() { ended <- claim.cmd.Wait() }()
	select {
	case err := <-ended:
		claim.done = true
		t.Fatalf("wake ended at the startup limit: %v %s", err, claim.stderr.String())
	case <-time.After(processhost.DefaultLimits().Startup + 3*time.Second):
	}

	started := time.Now()
	if out, err := exec.CommandContext(ctx, f.binary, "agent", "stop", first.ref).CombinedOutput(); err != nil {
		t.Fatalf("stop: %v %s", err, out)
	}
	select {
	case <-ended:
		claim.done = true
	case <-time.After(10 * time.Second):
		t.Fatal("the waking claim outlived Stop")
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Fatalf("stop took %s", took)
	}
	receipt := deferredCLIStatus(t, ctx, f, "late-init-stop", "failed")
	if reason := receipt["delivery"].(map[string]any)["reason"]; reason != processResumeRefused {
		t.Fatalf("reason %v: %v", reason, receipt)
	}
	awaitProcessResumeRecord(t, ctx, f, first.ref, func(r *coremetadata.ProcessSessionRecord) bool { return r.ResumeState == coremetadata.ProcessResumable })
	source.shutdown(t)
}
