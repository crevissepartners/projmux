package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// The actor of a command outside any Agent Pane comes from the process chain,
// and says no-agent-ancestor only when every ancestor was read.
func TestCommandActorFromProcessChain(t *testing.T) {
	c, reg, child := processCreatorFixture(t)
	agent := reg.Panes[len(reg.Panes)-1].Metadata.OwnerUID()
	found, _ := c.processCreatorAncestors()
	stranger := coremetadata.ProcessIdentity{PID: 90001, OwnerUID: child.OwnerUID, Start: "shell"}
	full := make([]coremetadata.ProcessIdentity, coremetadata.ProcessChainMaxSteps)
	for i := range full {
		full[i] = coremetadata.ProcessIdentity{PID: 100000 + i, OwnerUID: child.OwnerUID, Start: "deep"}
	}
	reused := child
	reused.Start = "another-birth"
	for _, test := range []struct {
		name  string
		chain []coremetadata.ProcessIdentity
		err   error
		want  DeletionActor
	}{
		{name: "agent ancestor", chain: found, want: DeletionActor{AgentUID: agent, Basis: "process-chain"}},
		{name: "no agent ancestor", chain: []coremetadata.ProcessIdentity{stranger}, want: DeletionActor{Basis: "no-agent-ancestor"}},
		{name: "walk failed", chain: []coremetadata.ProcessIdentity{stranger}, err: errors.New("gone"), want: DeletionActor{Basis: "process-chain-unobservable"}},
		{name: "nothing read", want: DeletionActor{Basis: "process-chain-unobservable"}},
		{name: "walk cut at its bound", chain: full, err: errProcessAncestryCut, want: DeletionActor{Basis: "process-chain-unobservable"}},
		{name: "whole chain as long as the bound", chain: full, want: DeletionActor{Basis: "no-agent-ancestor"}},
		{name: "agent ancestor below the cut", chain: found, err: errProcessAncestryCut, want: DeletionActor{AgentUID: agent, Basis: "process-chain"}},
		{name: "reused pid", chain: []coremetadata.ProcessIdentity{reused}, want: DeletionActor{Basis: "process-child-identity-mismatch"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			working := reg.Clone()
			got := observeCommandActor(context.Background(), func(string) string { return "" },
				func() ([]int, error) { return nil, nil },
				func() ([]coremetadata.ProcessIdentity, error) { return test.chain, test.err },
				&working, func(context.Context, string, string) (int, string) { return 0, creatorSkipServerUnproven })
			if test.want.AgentUID != "" {
				if got.PaneUID == "" {
					t.Fatalf("actor = %+v, want the Agent's Pane", got)
				}
				got.PaneUID = ""
			}
			if got != test.want {
				t.Fatalf("actor = %+v, want %+v", got, test.want)
			}
		})
	}
}

// A tmux server that does not answer holds a command for a bounded time, and
// the pane chain is reported as unproven.
func TestLifecycleActorQueryIsBounded(t *testing.T) {
	f := newRelaunchFixture(t)
	seedDeletionActorRegistry(t, f.store)
	for i := range f.store.registry.Panes {
		if pane := &f.store.registry.Panes[i]; pane.Metadata.UID == "pan-alpha-claude" {
			pane.Status.Activation = coremetadata.PaneActivation{
				Generation: "gen-caller", AgentUID: "agt-alpha-claude", OperationID: "op-caller",
				StartedAt: resourceFixtureClock, RuntimeID: "%77",
			}
		}
	}
	f.env["TMUX_PANE"] = "%77"
	f.command.selfTargetRunner = hungTmuxRunner{}
	f.command.processAncestors = func() ([]int, error) { return []int{90001, 7001}, nil }
	f.command.processActorAncestors = func() ([]coremetadata.ProcessIdentity, error) { return nil, nil }
	registry := f.store.registry.Clone()
	answered := make(chan DeletionActor, 1)
	go func() { answered <- f.command.observeLifecycleActor(&registry) }()
	select {
	case got := <-answered:
		if got != (DeletionActor{Basis: creatorSkipAnchorQueryFailed}) {
			t.Fatalf("actor = %+v", got)
		}
	case <-time.After(5 * lifecycleActorQueryTimeout):
		t.Fatal("the actor query was not bounded")
	}
}

type hungTmuxRunner struct{}

func (hungTmuxRunner) Run(ctx context.Context, _ string, _ ...string) ([]byte, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// A relaunch run from a tmux Agent's Pane names that Agent on the pane chain,
// and one refused before anything changed records nothing.
func TestAgentLifecycleRecordFromAgentPane(t *testing.T) {
	f := newRelaunchFixture(t)
	seedDeletionActorRegistry(t, f.store)
	for i := range f.store.registry.Panes {
		if pane := &f.store.registry.Panes[i]; pane.Metadata.UID == "pan-alpha-claude" {
			pane.Status.Activation = coremetadata.PaneActivation{
				Generation: "gen-caller", AgentUID: "agt-alpha-claude", OperationID: "op-caller",
				StartedAt: resourceFixtureClock, RuntimeID: "%77",
			}
		}
	}
	path := filepath.Join(filepath.Dir(bindDeletionRecords(t, f.command.store)), "agent-lifecycle-records.jsonl")
	f.env["TMUX_PANE"] = "%77"
	runner := &deletionActorRunner{row: []string{deletionTestSocket, deletionTestServerPID, "%77", "7001", "pan-alpha-claude"}}
	f.command.selfTargetRunner = runner
	f.command.processAncestors = func() ([]int, error) { return []int{90001, 7001}, nil }
	f.command.processActorAncestors = func() ([]coremetadata.ProcessIdentity, error) { return nil, nil }

	stdout, stderr, err := runRoute(t, f.command, "relaunch", "uid:"+personaAttachAgent, "--effort", "max", "--dry-run")
	if err != nil {
		t.Fatalf("dry run: stdout=%q stderr=%q err=%v", stdout, stderr, err)
	}
	if stdout, stderr, err = runRoute(t, f.command, "relaunch", "uid:"+personaAttachAgent); err != nil {
		t.Fatalf("unchanged: stdout=%q stderr=%q err=%v", stdout, stderr, err)
	}
	if lines := readLifecycleCLILines(t, path); len(lines) != 0 {
		t.Fatalf("a dry run or an unchanged relaunch was recorded: %+v", lines)
	}

	stdout, stderr, err = runRoute(t, f.command, "relaunch", "uid:"+personaAttachAgent, "--effort", "max")
	if err != nil || stderr != "" {
		t.Fatalf("relaunch: stdout=%q stderr=%q err=%v", stdout, stderr, err)
	}
	requested, settled := assertLifecyclePair(t, readLifecycleCLILines(t, path), "relaunch", "uid:"+personaAttachAgent, "succeeded")
	if requested.Actor.AgentUID != "agt-alpha-claude" || requested.Actor.PaneUID != "pan-alpha-claude" || requested.Actor.Basis != "pane-chain" {
		t.Fatalf("actor = %+v", requested.Actor)
	}
	if requested.Before.PaneUID != personaAttachPane || settled.After.PaneUID == "" || settled.After.PaneUID == personaAttachPane {
		t.Fatalf("panes: before %+v after %+v", requested.Before, settled.After)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"human", "person", "operator"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("record names a %s: %s", forbidden, raw)
		}
	}
}
