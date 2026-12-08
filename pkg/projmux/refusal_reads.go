package projmux

import (
	"errors"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/persona"
	"github.com/crevissepartners/projmux/internal/core/profile"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// IsResourceNotFound reports whether err, or anything it wraps, says that a
// resource uid could not be resolved. It gives the same answer as an
// errors.Is check against the Registry's not-found cause, so it also sees a
// bare cause and one reached through Refusal.Unwrap. It reads only the error
// chain and changes no refusal.
func IsResourceNotFound(err error) bool {
	return errors.Is(err, metadata.ErrNotFound)
}

// IsResourceNameConflict reports whether err, or anything it wraps, is an
// explicit name that another resource of the kind already uses. It reads only
// the error chain and changes no refusal.
func IsResourceNameConflict(err error) bool {
	return errors.Is(err, metadata.ErrNameConflict)
}

// IsResourceNameInvalid reports whether err, or anything it wraps, is a
// resource name that cannot be a stable query key. It reads only the error
// chain and changes no refusal.
func IsResourceNameInvalid(err error) bool {
	return errors.Is(err, metadata.ErrInvalidName)
}

// PersonaReason returns the persona refusal token that err carries and true, or
// "" and false when err carries none. It reads the token a persona store
// refusal holds, and the token of the restart-specific persona refusals an
// Agent persona attach, detach or relaunch can return. It follows the error
// chain, including Refusal.Unwrap, so it reads the same token for the same
// error as the CLI does. A chain that holds both kinds reports the store
// refusal.
func PersonaReason(err error) (string, bool) {
	if reason := persona.ReasonOf(err); reason != "" {
		return reason, true
	}
	var restart *mutationruntime.AgentPersonaRefusal
	if errors.As(err, &restart) && restart.Reason != "" {
		return restart.Reason, true
	}
	return "", false
}

// AgentPersonaRestartReason returns the reason of the first typed Agent persona
// restart refusal in err and true, even if the reason is empty. It follows
// errors.As order through wrappers, including Refusal.Unwrap and joined errors.
// Store refusals and refusal codes alone do not match. If there is no match or
// the first match is a nil pointer, it returns "", false.
func AgentPersonaRestartReason(err error) (reason string, found bool) {
	var restart *mutationruntime.AgentPersonaRefusal
	if !errors.As(err, &restart) || restart == nil {
		return "", false
	}
	return restart.Reason, true
}

// ProfileReason returns the profile refusal token that err carries and true, or
// "" and false when err carries none. It follows the error chain, including
// Refusal.Unwrap, and reads the same token for the same error as the CLI does.
func ProfileReason(err error) (string, bool) {
	if reason := profile.ReasonOf(err); reason != "" {
		return reason, true
	}
	return "", false
}

// ProcessDeleteRefusalOf returns the refusal token and the Agent runtime that a
// refused process Agent delete carries, and true. The runtime is empty when the
// refusal names none. When err carries no process delete refusal it returns
// empty strings and false. It follows the error chain, including
// Refusal.Unwrap, and returns the values the delete refusal holds.
func ProcessDeleteRefusalOf(err error) (token, runtime string, ok bool) {
	var refusal *mutationruntime.ProcessDeleteError
	if !errors.As(err, &refusal) {
		return "", "", false
	}
	return refusal.Token, refusal.Runtime, true
}
