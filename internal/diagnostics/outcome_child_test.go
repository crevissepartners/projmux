package diagnostics

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

type childEndError struct{ own error }

type codedError struct{}

func (codedError) Error() string { return "command exited with status 3" }
func (codedError) ExitCode() int { return 3 }

func (childEndError) Error() string       { return "child ended with status 3" }
func (childEndError) ExitCode() int       { return 3 }
func (e childEndError) OwnFailure() error { return e.own }

// A command that only passes on how its child ended did not fail. The same
// status inside another failure, or from an error that is not a child's, did, and
// so did a command with a failure of its own beside the child's end.
func TestRecordOutcomeDoesNotReportAChildEndAsAFailure(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		want int
		kind string
	}{
		{"child end", childEndError{}, 0, ""},
		{"own coded exit", codedError{}, 1, "exit"},
		{"own failure beside the child end", childEndError{own: errors.New("write failed")}, 1, "runtime"},
		{"wrapped child end", fmt.Errorf("could not go to sleep: %w", childEndError{}), 1, "exit"},
		{"joined child end", errors.Join(errors.New("write failed"), childEndError{}), 1, "exit"},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := NewStore(filepath.Join(t.TempDir(), "logs", LogFileName))
			if err := RecordOutcome(store, []string{"internal", "supervise"}, "child-end", "0.8.4", "tmux", time.Now(), test.err, false, false); err != nil {
				t.Fatal(err)
			}
			events, err := store.Read()
			if err != nil || len(events) != test.want {
				t.Fatalf("events = %#v, %v, want %d", events, err, test.want)
			}
			if test.want == 1 && (events[0].Level != "error" || events[0].Command != "supervise" || events[0].Kind != test.kind) {
				t.Fatalf("event = %#v, want a named error", events[0])
			}
		})
	}
}
