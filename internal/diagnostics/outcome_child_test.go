package diagnostics

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

type childEndError struct{ child bool }

func (childEndError) Error() string      { return "child ended with status 3" }
func (childEndError) ExitCode() int      { return 3 }
func (e childEndError) ChildEnded() bool { return e.child }

// A command that only passes on how its child ended did not fail. The same
// status inside another failure, or from an error that is not a child's, did.
func TestRecordOutcomeDoesNotReportAChildEndAsAFailure(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		want int
	}{
		{"child end", childEndError{child: true}, 0},
		{"own coded exit", childEndError{}, 1},
		{"wrapped child end", fmt.Errorf("could not go to sleep: %w", childEndError{child: true}), 1},
		{"joined child end", errors.Join(errors.New("write failed"), childEndError{child: true}), 1},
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
			if test.want == 1 && (events[0].Level != "error" || events[0].Command != "supervise") {
				t.Fatalf("event = %#v, want a named error", events[0])
			}
		})
	}
}
