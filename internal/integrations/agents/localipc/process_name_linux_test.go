package localipc

import (
	"errors"
	"os"
	"testing"
)

func TestReadLinuxProcessNameReadsCommBetweenTheOuterParentheses(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		stat string
		want string
	}{
		"plain":                 {"4242 (claude) S 1 4242 4242 0 -1", "claude"},
		"spaces and parens":     {"7 (tmux: server (x)) S 1 7", "tmux: server (x)"},
		"version looking comm":  {"9 (2.1.330) S 1 9", "2.1.330"},
	} {
		got, err := readLinuxProcessName(1, func(string) ([]byte, error) { return []byte(test.stat), nil })
		if err != nil || got != test.want {
			t.Errorf("%s: got %q, %v; want %q", name, got, err, test.want)
		}
	}
	for name, read := range map[string]func(string) ([]byte, error){
		"unreadable": func(string) ([]byte, error) { return nil, errors.New("denied") },
		"no parens":  func(string) ([]byte, error) { return []byte("1 S 1"), nil },
		"empty comm": func(string) ([]byte, error) { return []byte("1 () S 1"), nil },
	} {
		if got, err := readLinuxProcessName(1, read); err == nil {
			t.Errorf("%s: got %q, want an error", name, got)
		}
	}
	if _, err := readLinuxProcessName(0, os.ReadFile); err == nil {
		t.Error("pid 0 read a name")
	}
}

func TestProcessNameOfTheTestProcess(t *testing.T) {
	t.Parallel()
	name, err := ProcessName(os.Getpid())
	if err != nil || name == "" {
		t.Fatalf("ProcessName(self) = %q, %v", name, err)
	}
}
