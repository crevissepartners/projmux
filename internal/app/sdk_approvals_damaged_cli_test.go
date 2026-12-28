package app

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	"github.com/crevissepartners/projmux/pkg/projmux"
)

// A running host whose approval file is damaged keeps its Agent running and
// sends no decision. Every read of the approvals fails meanwhile. Once the file
// reads again, the approval is still waiting and its answer reaches the
// provider.
func TestProcessAgentSurvivesDamagedApprovalFileProcess(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	check := func(t *testing.T, f processCreateCLI, args []string, answers func(trace []byte) int, answered int) {
		t.Helper()
		paths, err := config.DefaultPathsFromEnv()
		if err != nil {
			t.Fatal(err)
		}
		c, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: filepath.Join(f.root, "config", "projmux"), StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, f.binary, args...)
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		ref, _ := readCodexOwnership(t, cmd, in, out, &stderr)
		defer func() { _ = in.Close(); _ = cmd.Wait() }()
		uid := strings.TrimPrefix(ref, "uid:")
		st := agentapproval.NewStore(paths.StateDir)
		waiting := func() []agentapproval.Record {
			records, _ := st.List(uid)
			return records
		}
		processCLIUntil(t, ctx, func() bool { r := waiting(); return len(r) == 1 && r[0].State == agentapproval.StateWaiting })
		id := waiting()[0].ID
		sent := func() int {
			raw, err := os.ReadFile(f.trace)
			if err != nil {
				t.Fatal(err)
			}
			return answers(raw)
		}
		before := sent()

		restore := damageSavedFile(t, st.Path())
		// The host reads the file once per recheck while the approval is pending.
		time.Sleep(5 * processOwnedRecheck)
		_, listErr := c.ListApprovals(ctx, ref)
		cliOut, cliErr := exec.CommandContext(ctx, f.binary, "agent", "approval", "list", ref).CombinedOutput()
		_, answerErr := c.AnswerApproval(ctx, projmux.AnswerApprovalRequest{Agent: ref, RequestID: id, Allow: true})
		during := sent()
		restore()
		t.Logf("approval file damaged: sdk list=%v; cli list=%v %s; answer=%v", listErr, cliErr, cliOut, answerErr)
		if listErr == nil || cliErr == nil || !strings.Contains(string(cliOut), agentapproval.ErrMalformedStore.Error()) || answerErr == nil {
			t.Error("a read or an answer hid the damaged file")
		}
		if during != before {
			t.Errorf("the damaged file decided the approval: %d answers, then %d", before, during)
		}
		reg, err := f.store.LoadReadOnly()
		if err != nil {
			t.Fatal(err)
		}
		if agent, ok := reg.Agent(uid); !ok || agent.Status.Phase != coremetadata.PhaseRunning {
			t.Fatalf("the damaged file ended the Agent: phase %q; %s", agent.Status.Phase, stderr.String())
		}
		time.Sleep(2 * processOwnedRecheck)
		if r := waiting(); len(r) != 1 || r[0].ID != id || r[0].State != agentapproval.StateWaiting {
			t.Fatalf("restored approval %+v", r)
		}
		if raw, err := exec.CommandContext(ctx, f.binary, "agent", "approval", "answer", ref, id, "--allow").CombinedOutput(); err != nil {
			t.Fatalf("answer after the file was restored: %v %s", err, raw)
		}
		processCLIUntil(t, ctx, func() bool { return sent() == before+answered })
	}
	t.Run(aiModeClaude, func(t *testing.T) {
		f := newProcessCreateCLI(t)
		check(t, f, f.args("--", "permission"), func(raw []byte) int { return bytes.Count(raw, []byte("control_response")) }, 1)
	})
	t.Run(aiModeCodex, func(t *testing.T) {
		f := newProcessCodexCreateCLI(t)
		check(t, f.processCreateCLI, append(f.args(), "--", "controls"), func(raw []byte) int { return bytes.Count(raw, []byte(`"result"`)) }, 1)
	})
}
