package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/sessionhistory"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// A process Agent created with its Window has the intent's Agent name from the
// start: every session history row of it, the first one written during the
// create included, records that name and not the Agent's UID. A name that is
// taken creates neither the Window nor the Agent.
func TestSDKWindowIntentAgentNameInFirstSessionRowProcess(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			var f processCreateCLI
			if provider == "codex" {
				f = newProcessCodexCreateCLI(t).processCreateCLI
			} else {
				f = newProcessCreateCLI(t)
			}
			c, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: filepath.Join(f.root, "config", "projmux"), StateDir: filepath.Join(f.root, "state", "projmux"), ProjmuxExecutable: f.binary})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			intent := core.WindowCreateIntent{Project: "uid:" + f.project, Name: "review", Host: "process", Detach: true,
				Agent: &core.WindowIntentAgent{Name: "reviewer", Provider: provider, Profile: "none", Model: "stub-model", Effort: "low", Payload: []string{"initial task"}}}
			result, err := c.CreateWindowFromIntent(ctx, intent)
			if result.Agent != nil {
				t.Cleanup(func() {
					clean, done := context.WithTimeout(context.Background(), 15*time.Second)
					defer done()
					if _, e := c.StopAgent(clean, core.StopAgentRequest{Ref: "uid:" + result.Agent.Metadata.UID, Binding: result.Binding}); e != nil {
						_ = os.WriteFile(filepath.Join(f.root, firstInputCleanupPending), []byte("window intent name Stop unconfirmed"), 0600)
						t.Errorf("cleanup %v", e)
					}
				})
			}
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			if result.Agent.Metadata.Name != "reviewer" || result.Window.Metadata.Name != "review" {
				t.Fatalf("Agent %q Window %q", result.Agent.Metadata.Name, result.Window.Metadata.Name)
			}
			// The rows as they were written, not as a list merges them.
			var history sessionhistory.ReadResult
			processCLIUntil(t, ctx, func() bool {
				history, err = sessionhistory.Read(filepath.Join(f.root, "state", "projmux"), result.Agent.Metadata.UID)
				return err == nil && len(history.Records) != 0
			})
			for _, row := range history.Records {
				t.Logf("session row source=%s agentName=%s agentUID=%s", row.Source, row.AgentName, row.AgentUID)
				if row.Source != sessionhistory.SourceObserved || row.AgentName != "reviewer" {
					t.Fatalf("session row %+v", row)
				}
			}
			listed, err := c.ListAgentSessions(ctx, projmux.ListAgentSessionsRequest{Agent: "uid:" + result.Agent.Metadata.UID})
			if err != nil || len(listed.Sessions) == 0 || listed.Sessions[0].AgentName != "reviewer" {
				t.Fatalf("listed sessions %+v %v", listed, err)
			}

			before, err := f.store.LoadReadOnly()
			if err != nil {
				t.Fatal(err)
			}
			intent.Name = "second"
			_, err = c.CreateWindowFromIntent(ctx, intent)
			var refusal *projmux.Refusal
			if !errors.As(err, &refusal) || refusal.Code != projmux.CodeResourceNameConflict {
				t.Fatalf("taken Agent name: %v", err)
			}
			after, err := f.store.LoadReadOnly()
			if err != nil || len(after.Windows) != len(before.Windows) || len(after.Agents) != len(before.Agents) {
				t.Fatalf("a refused Agent name left a Window or an Agent: %v", err)
			}
		})
	}
}

// Two creates that both pass the preflight race for one Agent name: the
// reservation that loses keeps the code of a taken name.
func TestSDKWindowIntentAgentNameRaceProcess(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	f := newProcessCreateCLI(t)
	c, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: filepath.Join(f.root, "config", "projmux"), StateDir: filepath.Join(f.root, "state", "projmux"), ProjmuxExecutable: f.binary})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	type answer struct {
		result core.WindowIntentResult
		err    error
	}
	answers, start := make(chan answer, 2), make(chan struct{})
	for _, window := range []string{"first", "second"} {
		go func() {
			<-start
			result, err := c.CreateWindowFromIntent(ctx, core.WindowCreateIntent{Project: "uid:" + f.project, Name: window, Host: "process", Detach: true,
				Agent: &core.WindowIntentAgent{Name: "reviewer", Provider: "claude", Profile: "none", Model: "stub-model", Effort: "low", Payload: []string{"initial task"}}})
			answers <- answer{result, err}
		}()
	}
	close(start)
	created := 0
	for range 2 {
		got := <-answers
		if got.result.Agent != nil {
			if _, err := c.StopAgent(ctx, core.StopAgentRequest{Ref: "uid:" + got.result.Agent.Metadata.UID, Binding: got.result.Binding}); err != nil {
				_ = os.WriteFile(filepath.Join(f.root, firstInputCleanupPending), []byte("window intent race Stop unconfirmed"), 0600)
				t.Errorf("cleanup %v", err)
			}
		}
		if got.err == nil {
			created++
			continue
		}
		var refusal *projmux.Refusal
		if !errors.As(got.err, &refusal) || refusal.Code != projmux.CodeResourceNameConflict {
			t.Errorf("losing create: %v", got.err)
		}
	}
	if created != 1 {
		t.Errorf("%d creates succeeded, want 1", created)
	}
}
