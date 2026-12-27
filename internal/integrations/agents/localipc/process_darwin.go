package localipc

import (
	"errors"
	"strconv"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"golang.org/x/sys/unix"
)

func Process(pid int) (coremetadata.ProcessIdentity, int, error) {
	if pid <= 0 {
		return coremetadata.ProcessIdentity{}, 0, errors.New("process unavailable")
	}
	infos, err := unix.SysctlKinfoProcSlice("kern.proc.pid", pid)
	if errors.Is(err, unix.ESRCH) {
		return coremetadata.ProcessIdentity{}, 0, ErrProcessAbsent
	}
	if err != nil {
		return coremetadata.ProcessIdentity{}, 0, err
	}
	if len(infos) == 0 {
		return coremetadata.ProcessIdentity{}, 0, ErrProcessAbsent
	}
	if len(infos) != 1 {
		return coremetadata.ProcessIdentity{}, 0, errors.New("process identity unavailable")
	}
	info := infos[0]
	if info.Proc.P_pid == 0 || info.Proc.P_stat == 5 {
		return coremetadata.ProcessIdentity{}, 0, ErrProcessAbsent
	}
	if int(info.Proc.P_pid) != pid {
		return coremetadata.ProcessIdentity{}, 0, errors.New("process identity unavailable")
	}
	start := info.Proc.P_starttime
	return coremetadata.ProcessIdentity{PID: pid, OwnerUID: info.Eproc.Ucred.Uid,
		Start: "darwin:" + strconv.FormatInt(start.Sec, 10) + ":" + strconv.FormatInt(int64(start.Usec), 10)}, int(info.Eproc.Ppid), nil
}

// SeesAllProcesses reports whether an absent PID means the process is gone for
// everyone. Darwin has no PID namespaces.
func SeesAllProcesses() bool { return true }

// FromEarlierBoot is always false: a Darwin identity does not name its boot.
func FromEarlierBoot(coremetadata.ProcessIdentity) bool { return false }

// ProcessName reads the kernel's short process name (p_comm) of pid. A process
// can rename itself, so the name is a hint for an early refusal, never an
// identity.
func ProcessName(pid int) (string, error) {
	if pid <= 0 {
		return "", errors.New("process name unavailable")
	}
	infos, err := unix.SysctlKinfoProcSlice("kern.proc.pid", pid)
	if err != nil || len(infos) != 1 || int(infos[0].Proc.P_pid) != pid {
		return "", errors.New("process name unavailable")
	}
	comm := infos[0].Proc.P_comm
	end := 0
	for end < len(comm) && comm[end] != 0 {
		end++
	}
	if end == 0 {
		return "", errors.New("process name unavailable")
	}
	return string(comm[:end]), nil
}
