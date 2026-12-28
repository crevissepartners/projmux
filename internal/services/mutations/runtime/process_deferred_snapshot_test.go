package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// TestDeferredLaunchFilesReadsOnlyRegularSnapshots pins the refusals of a
// snapshot that a deferred launch would hash.
func TestDeferredLaunchFilesReadsOnlyRegularSnapshots(t *testing.T) {
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	if err := os.WriteFile(path("file"), []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("file", path("link")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path("fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := DeferredLaunchFiles([]string{"--append-system-prompt-file", path("file")})
	if err != nil || files[path("file")] != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("files = %v, %v", files, err)
	}
	for _, name := range []string{"link", "fifo"} {
		if _, err := DeferredLaunchFiles([]string{"--settings=" + path(name)}); err == nil || !strings.Contains(err.Error(), "launch snapshot is not a regular file") {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
	if os.Geteuid() == 0 {
		return // root reads any file
	}
	if err := os.Chmod(path("file"), 0); err != nil {
		t.Fatal(err)
	}
	want := "open " + path("file") + ": permission denied"
	if _, err := DeferredLaunchFiles([]string{"--settings", path("file")}); err == nil || err.Error() != want {
		t.Errorf("unreadable: %v, want %s", err, want)
	}
}
