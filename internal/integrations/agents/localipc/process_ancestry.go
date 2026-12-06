package localipc

import (
	"errors"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

var errProcessAncestryPID = errors.New("process ancestry pid invalid")

// ProcessAncestryMaxSteps bounds the parent-chain walk of ProcessAncestry.
const ProcessAncestryMaxSteps = coremetadata.ProcessChainMaxSteps

// ProcessAncestry reads the identity of pid and of each ancestor, nearest first,
// for at most ProcessAncestryMaxSteps processes. The walk ends at a parent of 1
// or lower, or at a process that is its own parent. A failed step returns the
// identities read so far together with that step's error (a pid of 0 or less
// fails the first step: an empty chain); the partial chain is
// not evidence of who acted.
func ProcessAncestry(pid int) ([]coremetadata.ProcessIdentity, error) {
	if pid <= 0 {
		return []coremetadata.ProcessIdentity{}, errProcessAncestryPID
	}
	return processAncestry(pid, Process)
}

// ProcessAncestryEnded is ProcessAncestry that also reports whether the walk
// reached the end of the chain: a parent of 1 or lower, or a process that is its
// own parent. A chain cut at ProcessAncestryMaxSteps returns ended false with no
// error, so a caller that must know every ancestor was read can refuse it.
func ProcessAncestryEnded(pid int) ([]coremetadata.ProcessIdentity, bool, error) {
	if pid <= 0 {
		return []coremetadata.ProcessIdentity{}, false, errProcessAncestryPID
	}
	return processAncestryEnded(pid, Process)
}

func processAncestry(pid int, read func(int) (coremetadata.ProcessIdentity, int, error)) ([]coremetadata.ProcessIdentity, error) {
	chain, _, err := processAncestryEnded(pid, read)
	return chain, err
}

func processAncestryEnded(pid int, read func(int) (coremetadata.ProcessIdentity, int, error)) ([]coremetadata.ProcessIdentity, bool, error) {
	chain := make([]coremetadata.ProcessIdentity, 0, 8)
	for range ProcessAncestryMaxSteps {
		identity, parent, err := read(pid)
		if err != nil {
			return chain, false, err
		}
		chain = append(chain, identity)
		if parent <= 1 || parent == pid {
			return chain, true, nil
		}
		pid = parent
	}
	return chain, false, nil
}
