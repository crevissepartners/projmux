package state

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestOpenRegular(t *testing.T) {
	t.Parallel()
	dir, outside := t.TempDir(), filepath.Join(t.TempDir(), "outside")
	for _, path := range []string{filepath.Join(dir, "file"), outside} {
		if err := os.WriteFile(path, []byte("content"), 0o640); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0o640); err != nil { // whatever the umask
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		"file-link": "file", "fifo-link": "fifo", "dangling": "absent", "escape": outside,
	} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	type result struct {
		file *os.File
		info fs.FileInfo
		err  error
	}
	open := func(t *testing.T, name string) result {
		t.Helper()
		done := make(chan result, 1)
		go func() {
			file, info, err := OpenRegular(root, name)
			done <- result{file, info, err}
		}()
		select {
		case got := <-done:
			return got
		case <-time.After(30 * time.Second):
			t.Fatalf("OpenRegular(%s) did not return within 30s", name)
			return result{}
		}
	}
	for _, name := range []string{"file", "file-link"} {
		got := open(t, name)
		if got.err != nil {
			t.Fatalf("%s: %v", name, got.err)
		}
		content, err := io.ReadAll(got.file)
		_ = got.file.Close()
		if err != nil || string(content) != "content" || got.info.Mode() != 0o640 || got.info.Size() != 7 {
			t.Fatalf("%s: content %q, info %v %d, %v", name, content, got.info.Mode(), got.info.Size(), err)
		}
	}
	for _, name := range []string{"fifo", "fifo-link", "dir"} {
		if got := open(t, name); got.file != nil || !errors.Is(got.err, ErrNotRegular) {
			t.Fatalf("%s: file %v, error %v, want ErrNotRegular", name, got.file, got.err)
		}
	}
	for _, name := range []string{"absent", "dangling"} {
		if got := open(t, name); !errors.Is(got.err, fs.ErrNotExist) {
			t.Fatalf("%s: error %v, want ErrNotExist", name, got.err)
		}
	}
	// The text of a refused open is the one os.Root.Open gives.
	_, want := root.Open("escape")
	if got := open(t, "escape"); want == nil || got.err == nil || got.err.Error() != want.Error() || !strings.Contains(got.err.Error(), "escapes") {
		t.Fatalf("escape: error %v, want %v", got.err, want)
	}
}
