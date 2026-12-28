package persona

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestWriteSnapshotReplacesAFIFO(t *testing.T) {
	t.Parallel()
	s, _, _ := newTestStore(t)
	content := []byte("You review.\n")
	path, err := s.SnapshotPath(Digest(content))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.WriteSnapshot(content)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("WriteSnapshot did not return within 30s")
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("snapshot = %v, %v, want a regular file", info, err)
	}
}

// TestEscapingLinkErrorKeepsItsText pins the error of an instructions file
// that is a symlink out of the instructions directory.
func TestEscapingLinkErrorKeepsItsText(t *testing.T) {
	t.Parallel()
	s, _, _ := newTestStore(t)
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
	const want = `read instructions "x": openat x.md: path escapes from parent`
	if _, err := s.Load("x"); err == nil || err.Error() != want {
		t.Fatalf("Load = %v, want %s", err, want)
	}
}
