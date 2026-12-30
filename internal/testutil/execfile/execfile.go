// Package execfile writes executables that the writing process then runs. It is
// test-support only: no product code imports it.
//
// Linux refuses to execute a file while any process has it open for writing
// (ETXTBSY, "text file busy"). A test that copies a program with os.WriteFile
// closes its own descriptor before it starts the copy, but a parallel test can
// fork in between. That child holds a duplicate of the descriptor until its own
// exec closes it, and the copy cannot be started until then.
package execfile

import (
	"os"
	"syscall"
)

// WriteProgram is os.WriteFile for a program this process will run. No child is
// forked while the file is open for writing, so none can inherit that
// descriptor. Holding syscall.ForkLock for reading is how the syscall package
// lets a caller exclude os/exec and os.StartProcess.
func WriteProgram(path string, data []byte, perm os.FileMode) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, data, perm)
}
