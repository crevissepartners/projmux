package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// Model the observation boundary without depending on scheduler timing: a
// deadline can have elapsed before its context timer publishes Err/Done.
type detachedIdentityTimerContext struct {
	context.Context
	deadline time.Time
	done     chan struct{}
	err      error
}

func (c *detachedIdentityTimerContext) Deadline() (time.Time, bool) {
	return c.deadline, !c.deadline.IsZero()
}
func (c *detachedIdentityTimerContext) Done() <-chan struct{} { return c.done }
func (c *detachedIdentityTimerContext) Err() error            { return c.err }

func TestProcessDetachedIdentityFailureTimerOrder(t *testing.T) {
	for _, order := range []string{"socket-first", "context-first"} {
		t.Run(order, func(t *testing.T) {
			ctx := &detachedIdentityTimerContext{Context: context.Background(), deadline: time.Now().Add(-time.Second), done: make(chan struct{})}
			if order == "context-first" {
				ctx.err = context.DeadlineExceeded
				close(ctx.done)
			}
			readErr := &net.OpError{Op: "read", Net: "unix", Err: os.ErrDeadlineExceeded}
			wantText := fmt.Sprintf("process-detached-identity-handshake-failed: %v", errors.Join(readErr, ctx.Err()))
			err := processDetachedIdentityFailure(ctx, ctx.deadline, readErr)
			var transport *net.OpError
			if err.Error() != wantText || !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, os.ErrDeadlineExceeded) || !errors.As(err, &transport) || transport != readErr {
				t.Fatalf("%s: text=%q want=%q context=%v transport=%v", order, err, wantText, errors.Is(err, context.DeadlineExceeded), transport)
			}
			if order == "socket-first" && ctx.Err() != nil {
				t.Fatal("fixture published context timer before socket observation")
			}
		})
	}
}

func TestProcessDetachedIdentityFailureOtherCauses(t *testing.T) {
	past, future := time.Now().Add(-time.Second), time.Now().Add(time.Hour)
	for _, tc := range []struct {
		name                string
		deadline, applied   time.Time
		readErr, contextErr error
	}{
		{"early-eof", future, future, io.EOF, nil},
		{"eof-after-deadline", past, past, io.EOF, nil},
		{"manual-cancel", past, past, os.ErrDeadlineExceeded, context.Canceled},
		{"independent-io-deadline", future, past, os.ErrDeadlineExceeded, nil},
		{"different-elapsed-deadline", past, past.Add(-time.Second), os.ErrDeadlineExceeded, nil},
		{"no-context-deadline", time.Time{}, past, os.ErrDeadlineExceeded, nil},
		{"timeout-before-context-deadline", future, future, os.ErrDeadlineExceeded, nil},
		{"no-applied-deadline", past, time.Time{}, os.ErrDeadlineExceeded, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &detachedIdentityTimerContext{Context: context.Background(), deadline: tc.deadline, done: make(chan struct{}), err: tc.contextErr}
			if ctx.err != nil {
				close(ctx.done)
			}
			err := processDetachedIdentityFailure(ctx, tc.applied, tc.readErr)
			want := fmt.Sprintf("process-detached-identity-handshake-failed: %v", errors.Join(tc.readErr, tc.contextErr))
			if err.Error() != want || !errors.Is(err, tc.readErr) || errors.Is(err, context.DeadlineExceeded) || (tc.contextErr != nil && !errors.Is(err, tc.contextErr)) {
				t.Fatalf("cause/text changed: %q want %q", err, want)
			}
		})
	}
}

func TestProcessDetachedIdentitySocketFirstHasNoBinding(t *testing.T) {
	root := t.TempDir()
	executable := filepath.Join(root, "silent-launcher")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nexec sleep 20\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ctx := &detachedIdentityTimerContext{Context: context.Background(), deadline: time.Now().Add(-time.Second), done: make(chan struct{})}
	var output bytes.Buffer
	launcher := ProcessDetachedLauncher{Executable: executable, PayloadDir: root, Verify: func(ProcessDetachedReply, coremetadata.ProcessIdentity) error {
		t.Fatal("identity timeout reached binding verification")
		return nil
	}}
	reply, err := launcher.Launch(ctx, struct{}{}, &output, &output)
	var transport *net.OpError
	if !errors.As(err, &transport) || !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, os.ErrDeadlineExceeded) || output.Len() != 0 || !reflect.DeepEqual(reply, ProcessDetachedReply{}) {
		t.Fatalf("identity timeout: reply=%+v error=%v output=%q", reply, err, &output)
	}
	if want := "process-detached-identity-handshake-failed: " + transport.Error(); err.Error() != want {
		t.Fatalf("text=%q want=%q", err, want)
	}
}

// A launcher or owner that ends before it has an identity to send says why.
func TestProcessDetachedLaunchReportsWhyNoIdentityCame(t *testing.T) {
	for _, tc := range []struct{ name, frame, want string }{
		{name: "reason", frame: `{"Error":"process identity unavailable"}`, want: "process-detached-identity-handshake-failed: process identity unavailable"},
		{name: "nothing", want: "process-detached-identity-handshake-failed: EOF"},
		{name: "neither identity nor reason", frame: `{}`, want: "process-detached-owner-identity-invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			launcher := filepath.Join(root, "launcher")
			if err := os.WriteFile(launcher, []byte("#!/bin/sh\nprintf '%s' '"+tc.frame+"' >&3\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			reply, err := ProcessDetachedLauncher{Executable: launcher, PayloadDir: root}.Launch(ctx, struct{}{}, io.Discard, io.Discard)
			if err == nil || err.Error() != tc.want || !reflect.DeepEqual(reply, ProcessDetachedReply{}) {
				t.Fatalf("launch = %v, reply %+v", err, reply)
			}
		})
	}
}

// The owner of a refused start is already gone when the caller looks at its
// PID, because it sent its refusal and exited.
func TestProcessDetachedLaunchReportsTheRefusalOfAnEndedOwner(t *testing.T) {
	gone := endedProcess(t)
	owner := fmt.Sprintf(`{"pid":%d,"ownerUID":%d,"start":%q}`, gone.PID, gone.OwnerUID, gone.Start)
	const unconfirmed = "process-detached-owner-identity-unconfirmed"
	for _, tc := range []struct {
		name, frames, want, code string
		initial                  bool
	}{
		{name: "refused", frames: `{"Owner":` + owner + `,"Error":"the real reason","ErrorCode":"relaunch-agent-busy"}`, want: "the real reason", code: "relaunch-agent-busy"},
		{name: "refused after starting", frames: `{"Owner":` + owner + `,"Phase":"starting"}` + "\n" + `{"Owner":` + owner + `,"Error":"provider refused"}`, want: "provider refused"},
		{name: "resume refused before reservation", frames: `{"Owner":` + owner + `,"Phase":"` + ProcessDetachedResumeRefusedBeforeReservation + `","Error":"not resumable"}`, want: "not resumable", initial: true},
		{name: "nothing sent", want: unconfirmed},
		{name: "no refusal", frames: `{"Owner":` + owner + `,"Phase":"complete"}`, want: unconfirmed},
		{name: "another owner", frames: `{"Owner":{"pid":1,"ownerUID":0,"start":"other"},"Error":"not this owner"}`, want: unconfirmed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			launcher, sent := filepath.Join(root, "launcher"), filepath.Join(root, "sent")
			if err := os.WriteFile(sent, []byte(`{"Owner":`+owner+"}\n"+tc.frames+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(launcher, []byte("#!/bin/sh\nexec cat '"+sent+"' >&3\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cleaned := 0
			l := ProcessDetachedLauncher{Executable: launcher, PayloadDir: root, Cleanup: func(owner coremetadata.ProcessIdentity, _ ProcessDetachedReply) error {
				if owner == gone {
					cleaned++
				}
				return nil
			}}
			reply, err := l.Launch(ctx, struct{}{}, io.Discard, io.Discard)
			if err == nil || err.Error() != tc.want || reply.ErrorCode != tc.code || reply.Owner != gone || reply.initialResumeRefusal != tc.initial || cleaned != 1 {
				t.Fatalf("launch = %v, reply %+v, cleaned %d", err, reply, cleaned)
			}
		})
	}
}
