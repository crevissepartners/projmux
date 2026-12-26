package app

import (
	"errors"
	"flag"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A reason is the caller's own words on why it ran a stop, resume, relaunch, or
// Agent delete. It is recorded as given, never read back into the operation and
// never guessed: an empty reason means that none was given.

// reasonMaxBytes bounds a reason after its surrounding space is trimmed.
const reasonMaxBytes = 200

const reasonFlagUsage = "why this is done, recorded as written: one line of at most 200 bytes; do not put secrets in it"

// The reasons projmux records for what it stops itself or as one batch.
const (
	lifecycleReasonIdleSleep   = "idle-sleep"
	lifecycleReasonStopProject = "stop-project"
)

// registerReasonFlag adds --reason to fs. A value that breaks the rules fails
// the parse, so nothing has been changed or recorded yet.
func registerReasonFlag(fs *flag.FlagSet) *string {
	reason := new(string)
	fs.Func("reason", reasonFlagUsage, func(value string) error {
		parsed, err := parseReason(value)
		if err != nil {
			return err
		}
		*reason = parsed
		return nil
	})
	return reason
}

func parseReason(value string) (string, error) {
	if !utf8.ValidString(value) {
		return "", errors.New("a reason is UTF-8 text")
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("a reason is not empty")
	}
	if len(value) > reasonMaxBytes {
		return "", fmt.Errorf("a reason is at most %d bytes, got %d", reasonMaxBytes, len(value))
	}
	// U+2028 and U+2029 break a line without being control characters.
	if strings.ContainsFunc(value, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }) {
		return "", errors.New("a reason is one line without control characters")
	}
	return value, nil
}
