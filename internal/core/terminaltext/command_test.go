package terminaltext

import (
	"os/exec"
	"testing"
)

func TestCommandWordLeavesPlainValuesAlone(t *testing.T) {
	t.Parallel()

	for _, value := range []string{
		"projmux", "projmux-2", "work_1.2", "/tmp/tmux-1000/default", "uid:agent-abc", "a=b", "me@host", "50%", "a+b,c", "팀",
	} {
		if got := CommandWord(value); got != value {
			t.Errorf("CommandWord(%q) = %q, want it unchanged", value, got)
		}
	}
}

// Some of these read back bare in the shells the next test runs, so their
// spelling is pinned here.
func TestCommandWordQuotesWhatAShellMayChange(t *testing.T) {
	t.Parallel()

	for value, want := range map[string]string{
		"": "''", "=ls": "'=ls'", "a^b": "'a^b'", "a\rb": "'a\rb'", "a\x1bb": "'a\x1bb'", "a b": "'a b'", "it's": `'it'\''s'`,
	} {
		if got := CommandWord(value); got != want {
			t.Errorf("CommandWord(%q) = %q, want %q", value, got, want)
		}
	}
}

// A shell must hand each printed word back as the value it was made from. The
// shells run without startup files, zsh once more with the option that makes
// `^` a pattern.
func TestCommandWordReadsBackInShells(t *testing.T) {
	t.Parallel()

	values := []string{
		"", "projmux", "=", "=ls", "=projmux", "a=b", "a b", "a\tb", "a\nb", "a\rb", "it's", "''", `a"b`, `a\b`, "$HOME", "$(id)", "`id`",
		"a;b", "a&b", "a|b", "a<b", "a>b", "(a)", "*", "a?", "[a]", "{a,b}", "~", "~root", "#a", "!a", "a^b", "^a", "50%", "팀 하나",
	}
	for _, shell := range [][]string{
		{"sh", "-c"},
		{"bash", "--norc", "--noprofile", "-c"},
		{"zsh", "-f", "-c"},
		{"zsh", "-f", "-o", "extendedglob", "-c"},
	} {
		path, err := exec.LookPath(shell[0])
		if err != nil {
			t.Logf("%s is not installed", shell[0])
			continue
		}
		for _, value := range values {
			args := append(append([]string{}, shell[1:]...), "printf '<%s>' "+CommandWord(value))
			out, err := exec.Command(path, args...).CombinedOutput()
			if want := "<" + value + ">"; err != nil || string(out) != want {
				t.Errorf("%v read %s as %q (%v), want %q", shell, CommandWord(value), out, err, want)
			}
		}
	}
}
