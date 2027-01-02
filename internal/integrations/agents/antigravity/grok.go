package antigravity

import (
	"errors"
	"fmt"
	"strings"
)

// GrokName is the provider id of the second ACP agent this client drives. It
// differs from agy only where this file and SessionConfig.Grok say so.
const GrokName = "grok"

// ErrGrokNotSignedIn is Grok's answer to a session request before sign-in.
var ErrGrokNotSignedIn = errors.New("grok is not signed in; run `grok login` in a terminal on this machine, then try again")

// grokError shows a cause the two agents share under Grok's name.
type grokError struct{ error }

func (e grokError) Error() string { return strings.ReplaceAll(e.error.Error(), "agy ", "grok ") }
func (e grokError) Unwrap() error { return e.error }

// grokRefusal names the provider and the next step for a refused launch. It
// keeps the cause, and still never repeats provider text.
func grokRefusal(err error) error {
	var rpc *RPCError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &rpc) && rpc.Code == -32000:
		return fmt.Errorf("%w: %w", ErrGrokNotSignedIn, grokError{err})
	case errors.As(err, &rpc):
		return fmt.Errorf("grok refused the session: %w", grokError{err})
	case errors.Is(err, ErrInvalidResumeID):
		return fmt.Errorf("grok: %w", err)
	}
	return grokError{err}
}

// unoffered lists what the session does offer for option id.
func (r sessionResult) unoffered(id, want string) error {
	var values []string
	for _, opt := range r.Config {
		if opt.ID != id {
			continue
		}
		for _, item := range opt.Options {
			choices := []optionValue{item}
			if item.Group != "" {
				choices = item.Options
			}
			for _, v := range choices {
				values = append(values, v.Value)
			}
		}
	}
	name := "model"
	if id != name {
		name = "effort"
	}
	if len(values) == 0 {
		return fmt.Errorf("%w: grok offers no %s choice for this session", ErrOptionUnavailable, name)
	}
	return fmt.Errorf("%w: grok does not offer %s %q; choose one of: %s", ErrOptionUnavailable, name, want, strings.Join(values, ", "))
}
