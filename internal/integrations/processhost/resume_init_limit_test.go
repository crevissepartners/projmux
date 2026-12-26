package processhost

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A launch with a longer init limit accepts an init that arrives after
// Limits.Startup.
func TestResumeClaudeInitLimitAdmitsALateInit(t *testing.T) {
	launch := Launch{Binding: resumedBinding(), Command: fixtureCommand("resume-claude-late-init"), InitLimit: 20 * time.Second}
	p, err := lateInitHost(t).ResumeClaude(context.Background(), launch, lateInitRecord(), "new-turn", "ordinary")
	if err != nil {
		t.Fatal(err)
	}
	defer stopResume(t, p)
	waitResume(t, p, func(s Snapshot) bool { return s.State == "ready" && s.Turn == "" })
}

// The longer limit delays neither Stop nor the owner's cancellation, and a
// provider that never sent an init refused the input.
func TestResumeClaudeInitLimitDoesNotHoldStopOrCancel(t *testing.T) {
	for _, way := range []string{"stop", "cancel"} {
		t.Run(way, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			spawned := make(chan *Handle, 1)
			launch := Launch{Binding: resumedBinding(), Command: fixtureCommand("resume-claude-silent"), InitLimit: time.Minute,
				Spawned: &SpawnCallback{Publish: func(_ context.Context, p *Handle) error { spawned <- p; return nil }}}
			host := lateInitHost(t)
			done := make(chan error, 1)
			go func() {
				_, err := host.ResumeClaude(ctx, launch, lateInitRecord(), "new-turn", "ordinary")
				done <- err
			}()
			var p *Handle
			select {
			case p = <-spawned:
			case err := <-done:
				t.Fatal(err)
			}
			// Past the ordinary limit the resume is still waiting.
			select {
			case err := <-done:
				t.Fatalf("ended before the init limit: %v", err)
			case <-time.After(lateInitStartup + time.Second):
			}
			if way == "stop" {
				if err := p.Stop(p.launch.Binding); err != nil {
					t.Fatal(err)
				}
			} else {
				cancel()
			}
			select {
			case err := <-done:
				if !errors.Is(err, ErrResumeRefused) || errors.Is(err, ErrResumeInputUnknown) {
					t.Fatalf("%s: %v", way, err)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("%s waited for the init limit", way)
			}
		})
	}
}
