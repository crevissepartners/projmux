package app

// A Ready Claude helper ends only on a read that proved its registration is no
// longer current: the provider or host process is gone or another one, a socket
// is gone or another one, or the Registry or the host names another
// registration. A check that failed any other way proves nothing, so the helper
// stays and keeps refusing delivery until a check answers.

import (
	"errors"
	"os"
	"syscall"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// claudeRegistrationGoneError is such a proof. It is still a stale refusal to
// every caller that only asks whether the check passed.
type claudeRegistrationGoneError struct {
	evidence diagnostics.ClaudeRegistrationEvidence
}

func (e claudeRegistrationGoneError) Error() string { return processhost.ErrStale.Error() }
func (e claudeRegistrationGoneError) Unwrap() error { return processhost.ErrStale }

func claudeRegistrationGone(evidence diagnostics.ClaudeRegistrationEvidence) error {
	return claudeRegistrationGoneError{evidence: evidence}
}

// claudeRegistrationEvidence names what proved err, and is empty when err
// proves nothing.
func claudeRegistrationEvidence(err error) diagnostics.ClaudeRegistrationEvidence {
	var gone claudeRegistrationGoneError
	if errors.As(err, &gone) {
		return gone.evidence
	}
	return ""
}

// claudeUnjudged reports a check that failed without proving anything.
func claudeUnjudged(err error) bool {
	return err != nil && claudeRegistrationEvidence(err) == ""
}

// checkClaudeRegisteredProcess reads whether want is still the process at its
// pid. Only an absent process and another birth are proofs.
func checkClaudeRegisteredProcess(want coremetadata.ProcessIdentity, evidence diagnostics.ClaudeRegistrationEvidence) error {
	actual, _, err := claudeadapter.Process(want.PID)
	if errors.Is(err, localipc.ErrProcessAbsent) || err == nil && actual != want {
		return claudeRegistrationGone(evidence)
	}
	return err
}

// checkClaudeRegisteredSocket judges one inspection of a socket the
// registration holds: same and failed are what that inspection answered. A
// failed inspection is a proof only when the path holds no socket, or something
// that is not this user's private socket.
func checkClaudeRegisteredSocket(path string, same bool, failed error, evidence diagnostics.ClaudeRegistrationEvidence) error {
	if failed == nil {
		if same {
			return nil
		}
		return claudeRegistrationGone(evidence)
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) ||
		err == nil && (info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0o600 || !localipc.OwnedByCurrentUser(info)) {
		return claudeRegistrationGone(evidence)
	}
	return failed
}
