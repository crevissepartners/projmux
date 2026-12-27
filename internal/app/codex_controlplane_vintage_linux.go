package app

import (
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// codexProcessScanLimit bounds one process-table read. A diagnostics section
// that walked an unbounded table would turn `projmux doctor` into a scan of the
// machine; this sits far above any real process count and exists only so that
// a pathological /proc cannot hold the command open.
const codexProcessScanLimit = 8192

// codexProcessCmdlineLimit bounds one argv read. The routes this reader matches
// are a few hundred bytes; anything past this bound is not one of them.
const codexProcessCmdlineLimit = 8 << 10

// defaultCodexProcessImages reads the local process table.
//
// It reads two files per process and never writes, signals, or opens anything
// the process owns. A link it cannot read is skipped, which is the ordinary
// answer for a process belonging to another user.
func defaultCodexProcessImages() ([]codexProcessImage, bool) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, false
	}
	images := make([]codexProcessImage, 0, 64)
	for _, entry := range entries {
		if len(images) >= codexProcessScanLimit {
			break
		}
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		exe, err := os.Readlink("/proc/" + entry.Name() + "/exe")
		if err != nil || strings.TrimSpace(exe) == "" {
			continue
		}
		images = append(images, claudeIdleHelperImage(codexProcessImage{
			PID:       pid,
			Exe:       exe,
			Cmdline:   readProcCmdline(entry.Name()),
			StartedAt: readProcStartedAt(entry.Name()),
		}))
	}
	return images, true
}

// readProcCmdline reads one process's argv. An unreadable or empty argv yields
// no words, which classifies the process into no control-plane role rather than
// into the wrong one.
func readProcCmdline(pid string) []string {
	// #nosec G304 -- pid is one numeric directory entry of /proc, rendered by
	// the kernel; the fixed procfs path cannot carry caller traversal.
	file, err := os.Open("/proc/" + pid + "/cmdline")
	if err != nil {
		return nil
	}
	defer file.Close()
	payload, err := io.ReadAll(io.LimitReader(file, codexProcessCmdlineLimit))
	if err != nil || len(payload) == 0 {
		return nil
	}
	words := strings.Split(strings.TrimRight(string(payload), "\x00"), "\x00")
	kept := words[:0]
	for _, word := range words {
		if word != "" {
			kept = append(kept, word)
		}
	}
	return kept
}

// readProcStartedAt reads when one process started, and the zero time when that
// cannot be established.
//
// The source is the modification time of /proc/<pid> itself. The kernel stamps
// that directory when it creates the process and never moves it afterwards, so
// it is the process's start instant with one-second resolution. Verified on
// this machine against `ps -o etimes=` for three live long-lived projmux
// children: agreement within one second in all three.
//
// Chosen over the classic /proc/<pid>/stat field 22 plus /proc/stat btime
// arithmetic because that path needs a USER_HZ assumption, a second file read
// for boot time, and parsing around the comm field -- which is an executable
// name in parentheses and may itself contain ')' and spaces, the standard way
// /proc/<pid>/stat parsers get the field offsets wrong. Second resolution is
// far below what the question needs: a drain bound is chosen in minutes and
// hours, not in milliseconds.
//
// This reads a directory's metadata. It opens nothing the process owns, writes
// nothing, and signals nothing.
func readProcStartedAt(pid string) time.Time {
	info, err := os.Stat("/proc/" + pid)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// defaultProjmuxImageReplaced reports whether the image this process is running
// has been unlinked out from under it.
//
// It is the vintage trigger's whole evidence, and it is one readlink of this
// process's own executable link. `make install` publishes the new binary with a
// rename, so a process that started before it keeps a mapping to a file that no
// longer has a name, and the kernel says so with the `(deleted)` suffix. A link
// that cannot be read answers false: an unreadable link is not evidence that an
// install happened, and draining a runtime on no evidence would replace a
// process for no reason.
func defaultProjmuxImageReplaced() bool {
	exe, err := os.Readlink("/proc/self/exe")
	if err != nil {
		return false
	}
	_, replaced := codexProcessImagePath(exe)
	return replaced
}
