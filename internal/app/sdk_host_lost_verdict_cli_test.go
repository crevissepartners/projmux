package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// TestSDKHostLostVerdictParity records a lost host through the real CLI and
// requires the read-only verdict to name that record as a candidate for both
// providers. The verdict's Client cannot start an owner.
func TestSDKHostLostVerdictParity(t *testing.T) {
	if os.Getenv("PMX_TEST_CLI") == "" {
		t.Skip("copied CLI required")
	}
	for _, provider := range []string{aiModeClaude, aiModeCodex} {
		t.Run(provider, func(t *testing.T) {
			f := hostLostCLIProviderFixture(t, provider)
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			ref, _, old := recordedLostHostCLI(t, ctx, f, provider)
			options := projmux.Options{HomeDir: f.root, ConfigDir: f.root + "/config/projmux", StateDir: f.root + "/state/projmux", ProjmuxExecutable: f.binary}
			client, err := projmux.NewClient(options)
			if err != nil {
				t.Fatal(err)
			}
			handle, _, err := client.PrepareRegistrySnapshot(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			options.ProjmuxExecutable = filepath.Join(f.root, "missing-owner")
			noOwner, err := projmux.NewClient(options)
			if err != nil {
				t.Fatal(err)
			}
			verdict, err := noOwner.ReadAgentHostLostFromPrepared(ctx, handle, core.ReadAgentHostLostRequest{Ref: ref})
			if err != nil {
				t.Fatal(err)
			}
			if !verdict.Candidate || !verdict.HostIdentityAbsent || !verdict.ChildIdentityAbsent || !verdict.ActivationAbsent || verdict.AgentUID != old.Binding.AgentUID || verdict.PaneUID != old.Binding.PaneUID || verdict.Binding.Generation != old.Binding.Generation || verdict.Binding.OperationID != old.Binding.OperationID {
				t.Fatalf("verdict %+v for recorded %+v", verdict, old.Binding)
			}
			if provider == aiModeCodex && verdict.Conversation != old.ThreadID {
				t.Fatalf("codex: verdict %+v", verdict)
			}
		})
	}
}
