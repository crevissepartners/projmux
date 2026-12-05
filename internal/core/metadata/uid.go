package metadata

import (
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"strings"
)

// uidEntropyBytes is the random payload size behind every uid.
const uidEntropyBytes = 16

var uidEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// uidPrefixes keep a uid self-describing in logs and tmux options without
// making it derivable from any resource field.
var uidPrefixes = map[Kind]string{
	KindProject: "proj",
	KindWindow:  "win",
	KindPane:    "pane",
	KindAgent:   "agent",
	// "ctl" rather than "control" or "session": the prefix is read in tmux
	// option values and log lines, and it must not be mistakable for the tmux
	// session name it is bound to.
	KindControlSession: "ctl",
}

// NewUID mints an opaque Projmux identity for kind. The value is independent
// of tmux lifecycle, of the resource's name, and of its root path, so it
// survives snapshot/restore and rebind unchanged.
//
// Entropy comes from crypto/rand; callers that need determinism inject their
// own generator through Mutator.NewUID.
func NewUID(kind Kind) (string, error) {
	prefix, ok := uidPrefixes[kind]
	if !ok {
		return "", stateErr("uid", ErrInvalidRegistry, "unsupported resource kind %q", kind)
	}
	buf := make([]byte, uidEntropyBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("metadata: read uid entropy: %w", err)
	}
	return prefix + "-" + strings.ToLower(uidEncoding.EncodeToString(buf)), nil
}

// UIDLen is the length of every uid NewUID mints for kind, 0 for a kind it
// does not mint.
func UIDLen(kind Kind) int {
	prefix, ok := uidPrefixes[kind]
	if !ok {
		return 0
	}
	return len(prefix) + 1 + uidEncoding.EncodedLen(uidEntropyBytes)
}

// UIDKind reports the kind encoded in a uid prefix. It is a debugging aid;
// ownership and lookups always go through the registry, never through the
// prefix.
func UIDKind(uid string) (Kind, bool) {
	prefix, _, ok := strings.Cut(uid, "-")
	if !ok {
		return "", false
	}
	for kind, candidate := range uidPrefixes {
		if candidate == prefix {
			return kind, true
		}
	}
	return "", false
}

// isProjectUIDShaped reports whether name has exactly the shape NewUID mints
// for a Project: the `proj-` prefix followed by the canonical lowercase
// encoding of uidEntropyBytes random bytes. It is a shape test, not an
// ownership test -- it matches any Project's UID, live or deleted -- and a
// prefix alone is not enough: `proj-front` is an ordinary name.
func isProjectUIDShaped(name string) bool {
	payload, ok := strings.CutPrefix(name, uidPrefixes[KindProject]+"-")
	if !ok || len(payload) != uidEncoding.EncodedLen(uidEntropyBytes) {
		return false
	}
	raw, err := uidEncoding.DecodeString(strings.ToUpper(payload))
	if err != nil || len(raw) != uidEntropyBytes {
		return false
	}
	return strings.ToLower(uidEncoding.EncodeToString(raw)) == payload
}

// IsProjectUIDShaped reports whether uid has exactly the shape NewUID mints
// for a Project (isProjectUIDShaped). It matches a deleted Project's uid as
// well as a live one's; only the Registry says whether the Project exists.
func IsProjectUIDShaped(uid string) bool {
	return isProjectUIDShaped(uid)
}
