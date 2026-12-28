package agentguidance

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestEscapingLinkErrorsKeepTheirText pins the whole error of a guidance file
// that is a symlink out of the config directory, as Project guidance prints it.
func TestEscapingLinkErrorsKeepTheirText(t *testing.T) {
	configDir, outside := t.TempDir(), filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("text"), 0o600); err != nil {
		t.Fatal(err)
	}
	const uid = "proj-aaaaaaaaaaaaaaaaaaaaaaaaaa"
	projects, global := NewProjectStore(configDir, t.TempDir()), NewStore(configDir, t.TempDir())
	projectPath, err := projects.Path(uid)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{projectPath, global.Path()} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, path); err != nil {
			t.Fatal(err)
		}
	}
	for want, read := range map[string]func() error{
		"read Project guidance: statat " + uid + ".md: path escapes from parent": func() error {
			_, err := projects.Load(uid)
			return err
		},
		"agent-guidance-unreadable: statat agent-guidance.md: path escapes from parent": func() error {
			_, err := global.ReadFile(context.Background())
			return err
		},
		"read agent guidance agent-guidance.md: statat agent-guidance.md: path escapes from parent": func() error {
			_, err := global.loadCurrent(false)
			return err
		},
	} {
		if err := read(); err == nil || err.Error() != want {
			t.Errorf("error = %v\nwant    %s", err, want)
		}
	}
}
