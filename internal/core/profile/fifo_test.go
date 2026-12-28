package profile

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// within fails the test when call does not return in time, so a call that
// waits on a FIFO ends the test instead of hanging it.
func within(t *testing.T, name string, call func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		call()
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatalf("%s did not return within 30s", name)
	}
}

func TestRecreateDoesNotWaitOnAFIFO(t *testing.T) {
	t.Parallel()
	s, _ := newTestStore(t)
	path, err := s.Path("pipe")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	within(t, "Recreate", func() { _, err = s.Recreate("pipe", []byte("model = \"opus\"\n")) })
	if ReasonOf(err) != ReasonNotFound {
		t.Fatalf("Recreate = %v, want %s", err, ReasonNotFound)
	}
}

func TestWriteSettingsSnapshotReplacesAFIFO(t *testing.T) {
	t.Parallel()
	stateDir, rules := t.TempDir(), Permissions{Allow: []string{"Read"}}
	content, err := SettingsContent(rules)
	if err != nil {
		t.Fatal(err)
	}
	path := SettingsSnapshotPath(stateDir, content)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	within(t, "WriteSettingsSnapshot", func() { _, err = WriteSettingsSnapshot(stateDir, rules) })
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("snapshot = %v, %v, want a regular file", info, err)
	}
}

// TestEscapingLinkErrorKeepsItsText pins the error of a profile that is a
// symlink out of the profiles directory.
func TestEscapingLinkErrorKeepsItsText(t *testing.T) {
	t.Parallel()
	s, _ := newTestStore(t)
	path, err := s.Path("x")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), path); err != nil {
		t.Fatal(err)
	}
	const want = "openat x.toml: path escapes from parent"
	if _, err := s.Load("x"); err == nil || err.Error() != want {
		t.Fatalf("Load = %v, want %s", err, want)
	}
}
