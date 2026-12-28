package app

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// A running host whose held question file is damaged keeps its Agent running
// through its own reads of that file. It still answers a source read with the
// questions of the other files, and a list without the option keeps refusing.
// Once the file reads again, the held question can be answered.
func TestSDKQuestionSourceSurvivesDamagedHeldFileProcess(t *testing.T) {
	copiedCLI(t, "PMX_TEST_CLI")
	f := newProcessCreateCLI(t)
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if err = config.SaveAgentQuestionAnsweringFile(paths.AgentQuestionAnsweringFile(), config.AgentQuestionAnsweringProjmux); err != nil {
		t.Fatal(err)
	}
	c, err := projmux.NewClient(projmux.Options{HomeDir: f.root, ConfigDir: filepath.Join(f.root, "config", "projmux"), StateDir: paths.StateDir, ProjmuxExecutable: f.binary})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.binary, f.args("--", "question")...)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	// Nobody reads the owner's stderr: a line written there while it retries
	// would end it with SIGPIPE.
	unread, stderr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = stderr.Close()
	defer func() { _ = in.Close(); _ = cmd.Wait() }()
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	ref := strings.Fields(line)[1]
	st := agentquestion.NewStore(paths.StateDir)
	independent, err := st.CLIAsyncStore().Create(strings.TrimPrefix(ref, "uid:"), json.RawMessage(`[{"question":"Independent","options":[{"label":"yes"}]}]`), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	read := func() (core.QuestionList, error) {
		return c.ListQuestionsWithOptions(ctx, ref, core.QuestionListOptions{IncludeSource: true})
	}
	whole := func() bool {
		list, err := read()
		return err == nil && len(list.ExactQuestions) == 1 && len(list.Questions) == 2 && len(list.UnreadableDeliveries) == 0
	}
	processCLIUntil(t, ctx, whole)
	if err = unread.Close(); err != nil {
		t.Fatal(err)
	}

	saved, err := os.ReadFile(st.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(st.Path(), []byte("malformed"), 0600); err != nil {
		t.Fatal(err)
	}
	// The host reads the file once per recheck while the question is pending.
	time.Sleep(5 * processOwnedRecheck)
	list, readErr := read()
	_, strictErr := c.ListQuestions(ctx, ref)
	if err = os.WriteFile(st.Path(), saved, 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("held file damaged: questions=%d unreadable=%v err=%v", len(list.Questions), list.UnreadableDeliveries, readErr)
	if readErr != nil || len(list.Questions) != 1 || list.Questions[0].ID != independent.ID || len(list.ExactQuestions) != 0 || !slices.Equal(list.UnreadableDeliveries, []string{"held-question"}) {
		t.Errorf("source read %+v %v", list, readErr)
	}
	if strictErr == nil {
		t.Error("ListQuestions hid the damaged file")
	}
	if list.Phase != core.AgentPhase(coremetadata.PhaseRunning) {
		t.Errorf("the damaged file ended the Agent: phase %q", list.Phase)
	}
	if !whole() {
		t.Fatal("the restored file is not read again")
	}
	list, err = read()
	if err != nil || len(list.ExactQuestions) != 1 {
		t.Fatalf("restored read %+v %v", list, err)
	}
	blue := "blue"
	if _, err = c.AnswerQuestion(ctx, projmux.AnswerQuestionRequest{Agent: ref, QuestionID: list.ExactQuestions[0].QuestionID, Selections: []core.QuestionSelection{{Question: 1, Option: &blue}}}); err != nil {
		t.Fatalf("answer after the file was restored: %v", err)
	}
}
