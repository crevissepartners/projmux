package state

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// ErrNotRegular reports that OpenRegular found something other than a regular
// file: a directory, a FIFO, a socket or a device.
var ErrNotRegular = errors.New("not a regular file")

// OpenRegular opens the regular file name inside root for reading and returns
// it with the FileInfo of the opened file. It is the only way the stores of
// user-edited files (profiles, instructions, agent guidance, Project link
// rules) and of their snapshots open a file;
// TestUserFilesAreOpenedOnlyThroughOpenRegular keeps it so.
//
// The type is checked before the open, because opening a FIFO for reading
// waits for a writer. The open itself is non-blocking and the type is checked
// again on the opened file, so a FIFO swapped in between the two cannot make
// it wait either. A symlink that stays inside root is followed; a caller that
// refuses links checks Lstat first. Anything that is not a regular file is
// ErrNotRegular. Other errors name the operation openat, as those of root.Open
// do, also when the first check is what failed.
func OpenRegular(root *os.Root, name string) (*os.File, fs.FileInfo, error) {
	notRegular := &fs.PathError{Op: "openat", Path: name, Err: ErrNotRegular}
	info, err := root.Stat(name)
	if err != nil {
		var pathError *fs.PathError
		if errors.As(err, &pathError) {
			pathError.Op = "openat"
		}
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, notRegular
	}
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err = file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = notRegular
	}
	if err != nil {
		_ = file.Close()
		return nil, nil, err
	}
	return file, info, nil
}
