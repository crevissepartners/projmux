package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestConfigApplyCreatesTheDefaultProfileOnce is the first install on both
// sides of the --no-reload branch: the first apply creates the file and says
// so, a later one is quiet and does not bring a deleted file back.
func TestConfigApplyCreatesTheDefaultProfileOnce(t *testing.T) {
	for _, extra := range [][]string{{"--no-reload"}, nil} {
		t.Run(strings.Join(append([]string{"args"}, extra...), " "), func(t *testing.T) {
			f := newReclaimFixture(t)
			path := filepath.Join(f.configDir, "profiles", "Default.toml")
			line := "created default Agent profile " + path + "\n"
			apply := func() string {
				t.Helper()
				args := append([]string{"--config", filepath.Join(f.home, "generated", "tmux.conf")}, extra...)
				var stdout, stderr bytes.Buffer
				if err := f.command().runApply("config apply", args, &stdout, &stderr); err != nil {
					t.Fatalf("apply error = %v\nstderr=%s", err, stderr.String())
				}
				return stdout.String()
			}

			if out := apply(); strings.Count(out, line) != 1 {
				t.Fatalf("first apply stdout = %q, want one %q", out, line)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if out := apply(); strings.Contains(out, "default Agent profile") {
				t.Fatalf("second apply stdout = %q, want no profile line", out)
			}
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Fatalf("deleted profile after a second apply: %v, want none", err)
			}
		})
	}
}

// TestSeedDefaultProfileReportsAFailure keeps a failure to one line.
func TestSeedDefaultProfileReportsAFailure(t *testing.T) {
	f := newReclaimFixture(t)
	reclaimWrite(t, filepath.Join(f.configDir, "profiles"), "")
	homeDir := func() (string, error) { return f.home, nil }
	var out bytes.Buffer
	seedDefaultProfile(homeDir, func(name string) string { return f.env[name] }, &out)
	if !strings.HasPrefix(out.String(), "create default Agent profile: failed (") || strings.Count(out.String(), "\n") != 1 {
		t.Fatalf("out = %q, want one failure line", out.String())
	}
}

// TestShellCreatesTheDefaultProfile covers the npm and go installs, whose first
// projmux command is the shell. --no-install writes nothing, this included.
func TestShellCreatesTheDefaultProfile(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want bool
	}{{nil, true}, {[]string{"--no-install"}, false}} {
		t.Run(strings.Join(append([]string{"args"}, tt.args...), " "), func(t *testing.T) {
			t.Setenv("TMUX", "")
			home := t.TempDir()
			cmd := newShellCommand(nil)
			cmd.executable = func() (string, error) { return "/tmp/projmux", nil }
			cmd.homeDir = func() (string, error) { return home, nil }
			cmd.lookupEnv = func(string) string { return "" }
			cmd.goos = func() string { return "linux" }
			cmd.welcomeInput = strings.NewReader("\n")
			cmd.runCommand = (&recordingShellRunner{}).run
			cmd.getwd, cmd.startCommand, cmd.tmuxRunner, cmd.controlSession, cmd.projectSession = nil, nil, nil, nil, nil
			var stdout, stderr bytes.Buffer
			if err := cmd.Run(tt.args, &stdout, &stderr); err != nil {
				t.Fatalf("Run() error = %v\nstderr=%s", err, stderr.String())
			}
			_, err := os.Stat(filepath.Join(home, ".config", "projmux", "profiles", "Default.toml"))
			if got := err == nil; got != tt.want {
				t.Fatalf("Default.toml created = %v (%v), want %v", got, err, tt.want)
			}
		})
	}
}
