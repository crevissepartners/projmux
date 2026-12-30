package execfile

import (
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A FIFO with no room left keeps WriteProgram inside its write, with the descriptor
// open, for as long as the test needs to look at the fork lock.
func TestWriteProgramExcludesForksWhileTheFileIsOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "program")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	const size = 4 << 20 // More than any default pipe capacity.
	written := make(chan error, 1)
	go func() { written <- WriteProgram(path, make([]byte, size), 0o700) }()

	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if _, err := io.ReadFull(reader, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	if syscall.ForkLock.TryLock() {
		syscall.ForkLock.Unlock()
		t.Error("a child could be forked while the program was open for writing")
	}
	if n, err := io.Copy(io.Discard, reader); err != nil || n != size-1 {
		t.Fatalf("drained %d bytes: %v", n, err)
	}
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	if !syscall.ForkLock.TryLock() {
		t.Fatal("fork lock is still held after the write")
	}
	syscall.ForkLock.Unlock()
}

func TestWriteProgramReportsTheFileError(t *testing.T) {
	if err := WriteProgram(filepath.Join(t.TempDir(), "absent", "program"), nil, 0o700); !os.IsNotExist(err) {
		t.Fatalf("WriteProgram = %v, want a missing directory", err)
	}
	if !syscall.ForkLock.TryLock() {
		t.Fatal("fork lock is still held after a failed write")
	}
	syscall.ForkLock.Unlock()
}
