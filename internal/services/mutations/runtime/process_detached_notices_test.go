package runtime

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

type refusingWriter struct {
	kept   bytes.Buffer
	refuse string
}

func (w *refusingWriter) Write(raw []byte) (int, error) {
	if strings.Contains(string(raw), w.refuse) {
		return 0, errors.New("refused")
	}
	return w.kept.Write(raw)
}

func TestDetachedReplyStderrLosesOnlyNotices(t *testing.T) {
	reply := ProcessDetachedReply{Stderr: "hook\nnotice one\nnotice two\nowner\n", Notices: "notice one\nnotice two\n"}
	for _, tc := range []struct {
		name, refuse, want string
		reply              ProcessDetachedReply
		fails              bool
	}{
		{"all written in order", "none", reply.Stderr, reply, false},
		{"notices refused", "notice", "hook\nowner\n", reply, false},
		{"earlier output refused", "hook", "", reply, true},
		{"later output refused", "owner", "hook\nnotice one\nnotice two\n", reply, true},
		{"only notices, all refused", "", "", ProcessDetachedReply{Stderr: "notice\n", Notices: "notice\n"}, false},
		{"notices the output lacks", "owner", "", ProcessDetachedReply{Stderr: "owner\n", Notices: "notice\n"}, true},
		{"an owner that marks none", "none", "owner\n", ProcessDetachedReply{Stderr: "owner\n"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := refusingWriter{refuse: tc.refuse}
			err := writeDetachedReplyStderr(&w, tc.reply)
			if (err != nil) != tc.fails || w.kept.String() != tc.want {
				t.Fatalf("wrote %q, %v; want %q, failure %t", w.kept.String(), err, tc.want, tc.fails)
			}
		})
	}
}
