package processhost

import (
	"errors"
	"testing"
)

// The judgment of a failed boot: only a resume of a recorded Claude
// conversation can be unknown, and once its input's write began an end that was
// not fully observed is not a refusal.
func TestResumeFailureJudgment(t *testing.T) {
	refused, waitFailed := errors.New("refused"), errors.New("wait")
	for name, tc := range map[string]struct {
		record     bool
		state      string
		begun      bool
		incomplete bool
		initSeen   bool
		wait       error
		unknown    bool
	}{
		"observed end":                {record: true, state: "exited", begun: true},
		"init":                        {record: true, state: "exited", begun: true, initSeen: true, unknown: true},
		"wait failed":                 {record: true, state: "stopping", begun: true, wait: waitFailed, unknown: true},
		"supervisor evidence missing": {record: true, state: "unknown", begun: true, unknown: true},
		"output unread":               {record: true, state: "exited", begun: true, incomplete: true, unknown: true},
		"nothing written":             {record: true, state: "unknown", incomplete: true, wait: waitFailed},
		"new conversation":            {state: "unknown", begun: true, incomplete: true, initSeen: true, wait: waitFailed},
	} {
		t.Run(name, func(t *testing.T) {
			p := &Handle{state: tc.state, resumeInputBegun: tc.begun, outputIncomplete: tc.incomplete, resumeInitSeen: tc.initSeen}
			if tc.record {
				p.launch.resume = &SessionRecord{Session: "session"}
			}
			err := p.resumeFailure(refused, tc.wait)
			if !errors.Is(err, refused) || errors.Is(err, ErrResumeInputUnknown) != tc.unknown {
				t.Fatalf("unknown=%t: %v", errors.Is(err, ErrResumeInputUnknown), err)
			}
		})
	}
}
