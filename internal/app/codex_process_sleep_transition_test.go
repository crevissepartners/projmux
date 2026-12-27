package app

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	agentquestion "github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// sleepingCodexProviderFixture answers what an idle check asks. It reads the
// goal slowly, so input can wait behind the check, and ignores the end of its
// input for a while, so the stop for sleep lasts long enough to be asked about.
func sleepingCodexProviderFixture() string {
	patched := mustPatchFixture(processCodexProviderFixture, "import os,sys,json\n", "import os,sys,json,time,signal\nsignal.signal(signal.SIGTERM,signal.SIG_IGN)\n")
	patched = mustPatchFixture(patched, " elif method.startswith('thread/goal/'):\n", ` elif method=='thread/loaded/list':reply({'data':['process-thread'],'nextCursor':None})
 elif method=='thread/backgroundTerminals/list':reply({'data':[],'nextCursor':None})
 elif method.startswith('thread/goal/'):
  if method=='thread/goal/get':time.sleep(0.5)
`)
	return patched + "time.sleep(5)\n"
}

// While a Codex generation goes to sleep, its question list is empty, input that
// waited for the check is busy by name with nothing written, and a generation it
// is not is still stale.
func TestProcessCodexGoingToSleepAnswersByName(t *testing.T) {
	f := newProcessCodexFixture(t, func(root, _ string, env []string) processhost.Command {
		return processhost.Command{Path: "python3", Args: []string{"-u", "-c", sleepingCodexProviderFixture()}, Dir: root, Env: env}
	})
	e := f.endpoint
	processQuestionCallbacks.Store(e.binding, processQuestionCallback(f.control.exactQuestions))
	t.Cleanup(func() { processQuestionCallbacks.Delete(e.binding) })
	f.waitNamed(t, "ready", func(s processhost.Snapshot) bool { return s.State == "ready" })
	host, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ask := func(request any) processForegroundResult {
		result, err := callProcessForeground(ctx, e.socket, e.socketIdentity, host, request)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	type outcome struct {
		report  processhost.IdleReport
		stopped bool
		err     error
	}
	stopped := make(chan outcome, 1)
	go func() {
		report, done, err := e.handle.StopIfIdle(ctx, e.binding, 0, 0)
		stopped <- outcome{report, done, err}
	}()
	// The goal is being read: the control is held and nothing sleeps yet.
	for !wrote(f.pollWire(t), "thread/goal/get") {
		select {
		case o := <-stopped:
			t.Fatalf("no goal was read: %+v", o)
		case <-time.After(5 * time.Millisecond):
		}
	}
	input := ask(codexProcessExchange{Foreground: &processForegroundRequest{Action: "turn", Authority: e.authority(), Operation: "waiting", Prompt: "waiting"}})
	if !input.Busy || input.BusyReason != processBusyGoingToSleep || input.Stale || input.Accepted {
		t.Errorf("waiting input: %+v", input)
	}
	list := ask(codexProcessExchange{Questions: &processQuestionRequest{Binding: e.binding}})
	if !list.Accepted || list.Stale || len(list.Questions) != 0 {
		t.Fatalf("list while going to sleep: %+v", list)
	}
	other := e.binding
	other.Generation = "earlier"
	if got := ask(codexProcessExchange{Questions: &processQuestionRequest{Binding: other}}); got.Accepted {
		t.Fatalf("another generation's list: %+v", got)
	}
	if got := ask(codexProcessExchange{Questions: &processQuestionRequest{Binding: e.binding, QuestionID: "question", Selections: map[int]agentquestion.Selection{0: {}}}}); got.Accepted {
		t.Fatalf("an answer while going to sleep: %+v", got)
	}
	if o := <-stopped; o.err != nil || !o.stopped {
		t.Fatalf("not stopped for sleep: %+v", o)
	}
	if wrote(f.pollWire(t), "turn/start") {
		t.Fatal("the refused input was written")
	}
}

// Input that passes the check before the sleep begins is refused where it would
// be written, and still says why.
func TestProcessCodexForegroundRefusedAtApplyKeepsItsReason(t *testing.T) {
	peer, _, err := localipc.Process(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	result := controlCodexForeground(context.Background(), peer, processForegroundRequest{Action: "turn"},
		func(context.Context, processhost.Authority) error { return nil },
		func() error { return processhost.ErrClaudeGoingToSleep })
	if !result.Busy || result.BusyReason != processBusyGoingToSleep || result.Stale || result.Accepted {
		t.Fatalf("%+v", result)
	}
}

func wrote(rows []map[string]json.RawMessage, method string) bool {
	for _, row := range rows {
		if string(row["method"]) == `"`+method+`"` {
			return true
		}
	}
	return false
}
