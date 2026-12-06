package operatorrequests

import (
	"errors"
	"testing"

	"github.com/crevissepartners/projmux/internal/core/metadata"
)

func process(pid int) metadata.ProcessIdentity {
	return metadata.ProcessIdentity{PID: pid, OwnerUID: 1000, Start: "linux:boot:" + string(rune('a'+pid%26))}
}

// lineage is the caller (100), its shell (90), a terminal (80) and init's child.
func lineage() []metadata.ProcessIdentity {
	return []metadata.ProcessIdentity{process(100), process(90), process(80), process(2)}
}

func namesOf(names map[int]string) func(int) (string, error) {
	return func(pid int) (string, error) {
		if name, ok := names[pid]; ok {
			return name, nil
		}
		return "", errors.New("unreadable")
	}
}

var humanNames = map[int]string{100: "projmux", 90: "zsh", 80: "tmux: server", 2: "systemd"}

func agentPane(owner *metadata.OwnerRef, host, child metadata.ProcessIdentity) metadata.Pane {
	pane := metadata.Pane{}
	pane.Metadata.OwnerRef = owner
	pane.Status.Activation.Process = &metadata.ProcessActivation{HostProcess: host, Child: child}
	return pane
}

func check(chain []metadata.ProcessIdentity, ancestryErr error, names map[int]string, panes ...metadata.Pane) error {
	return CallerCheck{PID: 100,
		Ancestry: func(int) ([]metadata.ProcessIdentity, bool, error) { return chain, ancestryErr == nil, ancestryErr },
		Name:     namesOf(names),
		Registry: func() (metadata.Registry, error) { return metadata.Registry{Panes: panes}, nil },
	}.Check()
}

func TestCallerOutsideAnyAgentPasses(t *testing.T) {
	t.Parallel()
	if err := check(lineage(), nil, humanNames); err != nil {
		t.Fatalf("a person's shell was refused: %v", err)
	}
}

// A projmux shell Pane has no Agent owner, so its processes are not Agent
// processes even when the Pane records a process activation.
func TestCallerInAProjmuxShellPanePasses(t *testing.T) {
	t.Parallel()
	window := &metadata.OwnerRef{Kind: metadata.KindWindow, UID: "win-1"}
	shell := agentPane(window, process(90), process(80))
	if err := check(lineage(), nil, humanNames, shell, agentPane(nil, process(80), process(90))); err != nil {
		t.Fatalf("a shell Pane without an Agent owner was refused: %v", err)
	}
}

func TestCallerUnderAnAgentOwnedProcessIsRefused(t *testing.T) {
	t.Parallel()
	agent := &metadata.OwnerRef{Kind: metadata.KindAgent, UID: "agent-1"}
	for name, pane := range map[string]metadata.Pane{
		"child process": agentPane(agent, process(7), process(90)),
		"host process":  agentPane(agent, process(80), process(7)),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := check(lineage(), nil, humanNames, pane); !errors.Is(err, ErrCallerInAgentLineage) {
				t.Fatalf("err = %v, want ErrCallerInAgentLineage", err)
			}
		})
	}
	t.Run("same pid, another start is a reused pid", func(t *testing.T) {
		t.Parallel()
		reused := process(90)
		reused.Start = "linux:boot:old"
		if err := check(lineage(), nil, humanNames, agentPane(agent, process(7), reused)); err != nil {
			t.Fatalf("a reused pid was refused: %v", err)
		}
	})
}

func TestCallerUnderAProviderProcessIsRefused(t *testing.T) {
	t.Parallel()
	for _, provider := range ProviderNames() {
		t.Run(provider, func(t *testing.T) {
			t.Parallel()
			names := map[int]string{100: "projmux", 90: "bash", 80: provider, 2: "systemd"}
			if err := check(lineage(), nil, names); !errors.Is(err, ErrCallerInAgentLineage) {
				t.Fatalf("err = %v, want ErrCallerInAgentLineage", err)
			}
		})
	}
	if names := ProviderNames(); len(names) == 0 {
		t.Fatal("the provider registry named no process")
	}
}

func TestCallerThatCannotBeObservedToTheEndIsRefused(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		chain []metadata.ProcessIdentity
		err   error
		names map[int]string
	}{
		"ancestry error with a partial chain": {chain: lineage()[:2], err: errors.New("step unreadable"), names: humanNames},
		"empty chain":                         {names: humanNames},
		"one name unreadable":                 {chain: lineage(), names: map[int]string{100: "projmux", 90: "zsh", 2: "systemd"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := check(test.chain, test.err, test.names); !errors.Is(err, ErrCallerUnobservable) {
				t.Fatalf("err = %v, want ErrCallerUnobservable", err)
			}
		})
	}
	t.Run("chain cut at the walk bound", func(t *testing.T) {
		t.Parallel()
		err := CallerCheck{PID: 100,
			Ancestry: func(int) ([]metadata.ProcessIdentity, bool, error) { return lineage(), false, nil },
			Name:     namesOf(humanNames),
			Registry: func() (metadata.Registry, error) { return metadata.Registry{}, nil },
		}.Check()
		if !errors.Is(err, ErrCallerUnobservable) {
			t.Fatalf("err = %v, want ErrCallerUnobservable", err)
		}
	})
	t.Run("registry unreadable", func(t *testing.T) {
		t.Parallel()
		err := CallerCheck{PID: 100,
			Ancestry: func(int) ([]metadata.ProcessIdentity, bool, error) { return lineage(), true, nil },
			Name:     namesOf(humanNames),
			Registry: func() (metadata.Registry, error) { return metadata.Registry{}, errors.New("locked") },
		}.Check()
		if !errors.Is(err, ErrCallerUnobservable) {
			t.Fatalf("err = %v, want ErrCallerUnobservable", err)
		}
	})
	t.Run("no readers wired", func(t *testing.T) {
		t.Parallel()
		if err := (CallerCheck{PID: 100}).Check(); !errors.Is(err, ErrCallerUnobservable) {
			t.Fatalf("err = %v, want ErrCallerUnobservable", err)
		}
	})
}
