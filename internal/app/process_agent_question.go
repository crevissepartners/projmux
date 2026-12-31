package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/integrations/processquestions"
)

type ExactProcessQuestion = processquestions.ExactQuestion
type ProcessQuestionDispatcher struct{ RegistryPath string }

func ReadExactProcessQuestions(ctx context.Context, uid string) ([]ExactProcessQuestion, error) {
	return processquestions.ReadExactProcessQuestions(ctx, uid)
}
func AnswerExactProcessQuestion(ctx context.Context, uid, id string, selections map[int]agentquestion.Selection) error {
	return processquestions.AnswerExactProcessQuestion(ctx, uid, id, selections)
}
func (d ProcessQuestionDispatcher) ReadExactProcessQuestions(ctx context.Context, uid string) ([]ExactProcessQuestion, error) {
	return (processquestions.Dispatcher{RegistryPath: d.RegistryPath}).ReadExactProcessQuestions(ctx, uid)
}
func (d ProcessQuestionDispatcher) AnswerExactProcessQuestion(ctx context.Context, uid, id string, selections map[int]agentquestion.Selection) error {
	return (processquestions.Dispatcher{RegistryPath: d.RegistryPath}).AnswerExactProcessQuestion(ctx, uid, id, selections)
}

func (d ProcessQuestionDispatcher) SupportsAsyncQuestionAnswers() bool { return true }
func (d ProcessQuestionDispatcher) AnswerExactProcessQuestionReceipt(ctx context.Context, uid, id string, selections map[int]agentquestion.Selection) (processquestions.AnswerReceipt, error) {
	return (processquestions.Dispatcher{RegistryPath: d.RegistryPath}).AnswerExactProcessQuestionReceipt(ctx, uid, id, selections)
}

func (d ProcessQuestionDispatcher) SupportsAsyncQuestionDeclines() bool { return true }
func (d ProcessQuestionDispatcher) DeclineExactProcessQuestionReceipt(ctx context.Context, uid, id string) (processquestions.AnswerReceipt, error) {
	return (processquestions.Dispatcher{RegistryPath: d.RegistryPath}).DeclineExactProcessQuestionReceipt(ctx, uid, id)
}

func (d ProcessQuestionDispatcher) DeclineExactProcessQuestion(ctx context.Context, uid, id string) error {
	return (processquestions.Dispatcher{RegistryPath: d.RegistryPath}).DeclineExactProcessQuestion(ctx, uid, id)
}

// Callbacks are local to the owning host and keyed by the complete immutable
// binding. They carry no frontend authority and are removed with its socket.
var processQuestionCallbacks sync.Map // processhost.Binding -> func(context.Context, processQuestionRequest) ([]ExactProcessQuestion,error)
type processQuestionCallback func(context.Context, processQuestionRequest) ([]ExactProcessQuestion, error)

func captureNativeQuestion(native *map[string]bool, id string, resolver func() config.AgentQuestionAnswering) bool {
	if resolver == nil || resolver() == config.AgentQuestionAnsweringProjmux {
		return false
	}
	if *native == nil {
		*native = map[string]bool{}
	}
	(*native)[id] = true
	return true
}
func processQuestionPrompts(provider string, request processhost.Request) ([]agentquestion.Question, error) {
	var input struct {
		Questions json.RawMessage `json:"questions"`
	}
	raw := request.Input
	if provider == aiModeCodex {
		var n codexappserver.Notification
		if json.Unmarshal(raw, &n) != nil {
			return nil, agentquestion.ErrInvalidQuestions
		}
		raw = n.Params
	}
	if json.Unmarshal(raw, &input) != nil {
		return nil, agentquestion.ErrInvalidQuestions
	}
	if provider == aiModeCodex {
		return agentquestion.ParseCodexQuestions(input.Questions)
	}
	return agentquestion.ParseQuestions(input.Questions)
}

// exactQuestionViews skips a question whose saved record cannot be read and
// returns an UnreadableSavedError with the views of the others.
func exactQuestionViews(provider string, records map[string]processhost.Request, native map[string]bool, store *agentquestion.Store, snapshots ...processhost.Snapshot) ([]ExactProcessQuestion, error) {
	views := []ExactProcessQuestion{}
	var unreadable error
	for id, r := range records {
		if provider == aiModeCodex && r.Kind == "async-question" {
			var snap *processhost.Snapshot
			if len(snapshots) == 1 {
				snap = &snapshots[0]
			} else if len(snapshots) > 1 {
				return nil, processhost.ErrStale
			}
			view, err := asyncQuestionView(id, r, store, snap)
			if savedQuestionsUnreadable(err) {
				unreadable = err
				continue
			}
			if err != nil {
				return nil, err
			}
			if view.QuestionID == "" {
				delete(records, id)
				continue
			}
			views = append(views, view)
			continue
		}
		if r.Kind != "question" {
			continue
		}
		prompts, err := processQuestionPrompts(provider, r)
		if err != nil {
			return nil, err
		}
		view := ExactProcessQuestion{QuestionID: id, Policy: "native", Delivery: "process-exact-question", CanAnswer: true, State: agentquestion.StateWaiting, Prompts: prompts}
		if !native[id] {
			record, found, err := store.Get(id)
			if err != nil {
				unreadable = &processquestions.UnreadableSavedError{Cause: err}
				continue
			}
			if !found {
				return nil, agentquestion.ErrNotFound
			}
			view.Policy = "projmux"
			view.Delivery = "held-question"
			view.State = record.State
			view.CanAnswer = record.State == agentquestion.StateWaiting
			deadline := record.Deadline
			view.Deadline = &deadline
		}
		views = append(views, view)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].QuestionID < views[j].QuestionID })
	return views, unreadable
}

// endedQuestions names the tracked questions the provider no longer waits for.
// They are tracked only until their records are closed: a list does not show
// them and an answer to one is stale.
func endedQuestions(b processhost.Binding, snap processhost.Snapshot, records map[string]processhost.Request) map[string]bool {
	ended := map[string]bool{}
	for id, r := range records {
		if r.Kind == "question" {
			ended[id] = true
		}
	}
	for _, r := range snap.Pending {
		delete(ended, processControlID(b, r))
	}
	return ended
}

func withoutEnded(views []ExactProcessQuestion, ended map[string]bool) []ExactProcessQuestion {
	return slices.DeleteFunc(views, func(v ExactProcessQuestion) bool { return ended[v.QuestionID] })
}

func savedQuestionsUnreadable(err error) bool {
	var unreadable *processquestions.UnreadableSavedError
	return errors.As(err, &unreadable)
}

// unreadableSaved returns err as an UnreadableSavedError when the store could
// not read its file. Any other failure, such as a lock it could not open or a
// refused write, is returned as is.
func unreadableSaved(err error) error {
	var unreadable *agentquestion.UnreadableError
	if errors.As(err, &unreadable) {
		return &processquestions.UnreadableSavedError{Cause: err}
	}
	return err
}

// questionCloseError is a failure to close the record of an ended question.
type questionCloseError struct{ error }

func (e questionCloseError) Unwrap() error { return e.error }

// savedQuestionsRetryable reports a synchronization that left saved questions
// for the next one: their file cannot be read, or the record of an ended
// question was not closed. Neither is a reason to stop a provider.
func savedQuestionsRetryable(err error) bool {
	var unclosed questionCloseError
	return savedQuestionsUnreadable(err) || errors.As(err, &unclosed)
}

// closeSavedQuestion closes the record of a question that is no longer pending.
// The caller forgets the question only when it returns nil, so a record that
// was not closed does not stay waiting unnoticed. Every error is
// savedQuestionsRetryable.
func closeSavedQuestion(store *agentquestion.Store, id string, reason agentquestion.CloseReason) error {
	_, err := store.Close(id, reason)
	if err == nil || errors.Is(err, agentquestion.ErrNotFound) {
		return nil // A record that is gone does not wait either.
	}
	if err = unreadableSaved(err); savedQuestionsUnreadable(err) {
		return err
	}
	return questionCloseError{err}
}
func exactQuestionRequest(provider string, r processQuestionRequest, records map[string]processhost.Request, native map[string]bool, store *agentquestion.Store) (processhost.Request, []agentquestion.Question, agentquestion.Record, error) {
	request, ok := records[r.QuestionID]
	var held agentquestion.Record
	if !ok || request.Kind != "question" || len(r.Selections) == 0 {
		return request, nil, held, processhost.ErrStale
	}
	prompts, err := processQuestionPrompts(provider, request)
	if err != nil {
		return request, nil, held, err
	}
	if !native[r.QuestionID] {
		record, found, err := store.Get(r.QuestionID)
		if err != nil {
			return request, nil, held, err
		}
		if !found || record.State != agentquestion.StateWaiting {
			return request, nil, held, processhost.ErrStale
		}
		stored, err := record.ParsedQuestions()
		if err != nil || !reflect.DeepEqual(stored, prompts) {
			return request, nil, held, processhost.ErrStale
		}
		held = record
	}
	return request, prompts, held, nil
}
func admitHeldDirect(store *agentquestion.Store, provider string, b processhost.Binding, request processhost.Request, held agentquestion.Record, native bool) (agentquestion.Record, error) {
	if native {
		return agentquestion.Record{}, nil
	}
	if provider == aiModeClaude {
		provider = ""
	}
	if held.AgentUID != b.Agent || held.PaneUID != b.Pane || held.SessionID != request.Session || held.Generation != b.Generation || held.RequestID != request.ID || held.Provider != provider || held.ID != processControlID(b, request) {
		return agentquestion.Record{}, processhost.ErrStale
	}
	return store.BeginDirect(held)
}

func (c *claudeProcessControl) exactQuestions(ctx context.Context, r processQuestionRequest) ([]ExactProcessQuestion, error) {
	if (r.Action != "" && r.Action != "decline") || (r.Action == "decline" && (r.QuestionID == "" || len(r.Selections) != 0)) {
		return nil, processhost.ErrStale
	}
	if r.Binding != c.binding {
		return nil, processhost.ErrStale
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	snap, err := c.handle.Observe(c.binding)
	if err != nil {
		return nil, err
	}
	authority := processhost.Authority{Binding: c.binding, Connection: snap.Connection, Session: snap.Session}
	if err = c.handle.ValidateAuthority(ctx, authority); r.isList() && errors.Is(err, processhost.ErrClaudeGoingToSleep) {
		return []ExactProcessQuestion{}, nil
	} else if err != nil {
		return nil, err
	}
	if err = captureExactQuestions(aiModeClaude, c.binding, snap, &c.records, &c.nativeQuestions, c.questionAnswering, c.questions, c.questionWindow, c.now); err != nil && (!r.isList() || !savedQuestionsUnreadable(err)) {
		return nil, err
	}
	ended := endedQuestions(c.binding, snap, c.records)
	if r.QuestionID == "" {
		views, viewErr := exactQuestionViews(aiModeClaude, c.records, c.nativeQuestions, c.questions)
		return withoutEnded(views, ended), cmp.Or(viewErr, err)
	}
	if ended[r.QuestionID] {
		return nil, processhost.ErrStale
	}
	if r.Action == "decline" {
		return nil, &asyncAnswerError{receipt: processquestions.AnswerReceipt{QuestionID: r.QuestionID, Delivery: "async", Code: "question-decline-unsupported"}, cause: errors.New("question-decline-unsupported")}
	}
	request, prompts, held, err := exactQuestionRequest(aiModeClaude, r, c.records, c.nativeQuestions, c.questions)
	if err != nil {
		return nil, err
	}
	answers, err := agentquestion.BuildAnswers(prompts, r.Selections)
	if err != nil {
		return nil, agentquestion.ErrInvalidAnswer
	}
	receipt, err := admitHeldDirect(c.questions, aiModeClaude, c.binding, request, held, c.nativeQuestions[r.QuestionID])
	if err != nil {
		return nil, err
	}
	err = c.handle.Respond(ctx, authority, request, processhost.Response{Answers: answers})
	if !c.nativeQuestions[r.QuestionID] {
		err = errors.Join(err, settleDirect(c.questions, receipt, request, func() (processhost.Snapshot, error) { return c.handle.Observe(c.binding) }, err))
	}
	if err != nil {
		return nil, err
	}
	delete(c.records, r.QuestionID)
	delete(c.nativeQuestions, r.QuestionID)
	return nil, err
}
func (c *codexProcessControl) exactQuestions(ctx context.Context, r processQuestionRequest) ([]ExactProcessQuestion, error) {
	if (r.Action != "" && r.Action != "decline") || (r.Action == "decline" && (r.QuestionID == "" || len(r.Selections) != 0)) {
		return nil, processhost.ErrStale
	}
	if c.endpoint == nil || r.Binding != c.endpoint.binding {
		return nil, processhost.ErrStale
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if r.isList() && c.endpoint.goingToSleep(ctx) != nil {
		return []ExactProcessQuestion{}, nil
	}
	if _, err := c.endpoint.route(ctx); err != nil {
		if r.isList() && c.endpoint.goingToSleep(ctx) != nil {
			return []ExactProcessQuestion{}, nil
		}
		return nil, err
	}
	snap, err := c.endpoint.handle.Observe(c.endpoint.binding)
	if err != nil {
		return nil, err
	}
	// The stop can begin between the route check and this read.
	if r.isList() && snap.GoingToSleep() {
		return []ExactProcessQuestion{}, nil
	}
	if err = captureExactQuestions(aiModeCodex, c.endpoint.binding, snap, &c.records, &c.nativeQuestions, c.questionAnswering, c.questions, c.questionWindow, c.now); err != nil && (!r.isList() || !savedQuestionsUnreadable(err)) {
		return nil, err
	}
	ended := endedQuestions(c.endpoint.binding, snap, c.records)
	if r.QuestionID == "" {
		views, viewErr := exactQuestionViews(aiModeCodex, c.records, c.nativeQuestions, c.questions, snap)
		return withoutEnded(views, ended), cmp.Or(viewErr, err)
	}
	if ended[r.QuestionID] {
		return nil, processhost.ErrStale
	}
	if request, ok := c.records[r.QuestionID]; ok && request.Kind == "async-question" {
		return c.answerAsyncQuestion(ctx, r, snap)
	}
	if r.Action == "decline" {
		return nil, &asyncAnswerError{receipt: processquestions.AnswerReceipt{QuestionID: r.QuestionID, Delivery: "async", Code: "question-decline-unsupported"}, cause: errors.New("question-decline-unsupported")}
	}
	request, prompts, held, err := exactQuestionRequest(aiModeCodex, r, c.records, c.nativeQuestions, c.questions)
	if err != nil {
		return nil, err
	}
	if _, err = agentquestion.BuildCodexAnswers(prompts, r.Selections); err != nil {
		return nil, agentquestion.ErrInvalidAnswer
	}
	receipt, err := admitHeldDirect(c.questions, aiModeCodex, c.endpoint.binding, request, held, c.nativeQuestions[r.QuestionID])
	if err != nil {
		return nil, err
	}
	err = c.endpoint.handle.RespondQuestion(ctx, c.endpoint.authority(), request, r.Selections)
	if !c.nativeQuestions[r.QuestionID] {
		err = errors.Join(err, settleDirect(c.questions, receipt, request, func() (processhost.Snapshot, error) { return c.endpoint.handle.Observe(c.endpoint.binding) }, err))
	}
	if err != nil {
		return nil, err
	}
	delete(c.records, r.QuestionID)
	delete(c.nativeQuestions, r.QuestionID)
	return nil, err
}
func applyExactProcessQuestions(ctx context.Context, peer coremetadata.ProcessIdentity, r processQuestionRequest, current func(context.Context, processhost.Binding) error) processForegroundResult {
	result := processForegroundResult{Stale: true}
	if (r.Action != "" && r.Action != "decline") || (r.Action == "decline" && (r.QuestionID == "" || len(r.Selections) != 0)) || (r.Action == "" && ((r.QuestionID == "" && len(r.Selections) != 0) || (r.QuestionID != "" && len(r.Selections) == 0))) {
		return result
	}
	return dispatchProcessQuestions(ctx, peer, r, current)
}

// dispatchProcessQuestions also serves owners that validate answer shape
// against the live question before classifying a malformed submission.
func dispatchProcessQuestions(ctx context.Context, peer coremetadata.ProcessIdentity, r processQuestionRequest, current func(context.Context, processhost.Binding) error) processForegroundResult {
	result := processForegroundResult{Stale: true}
	callback, ok := processQuestionCallbacks.Load(r.Binding)
	if !ok {
		return result
	}
	var views []ExactProcessQuestion
	invalidAnswer, unreadable := false, false
	var receipt *processquestions.AnswerReceipt
	result = controlProcessForeground(ctx, peer, processForegroundRequest{Authority: processhost.Authority{Binding: r.Binding}}, func(ctx context.Context, a processhost.Authority) error { return current(ctx, a.Binding) }, func() error {
		var err error
		views, err = callback.(processQuestionCallback)(ctx, r)
		var async *asyncAnswerError
		if errors.As(err, &async) {
			copy := async.receipt
			receipt = &copy
			return async.cause
		}
		invalidAnswer = errors.Is(err, agentquestion.ErrInvalidAnswer)
		unreadable = r.isList() && savedQuestionsUnreadable(err)
		return err
	})
	// Return only redacted question metadata, never selections or provider response.
	result.InvalidAnswer = invalidAnswer
	result.UnreadableSaved = unreadable
	result.Questions = views
	result.QuestionReceipt = receipt
	return result
}

// Query admission is question-only: it never consumes an approval or message.
// A saved file that cannot be read does not stop the capture of the questions
// that do not need it; it is returned as an UnreadableSavedError at the end.
func captureExactQuestions(provider string, b processhost.Binding, snap processhost.Snapshot, records *map[string]processhost.Request, native *map[string]bool, resolver func() config.AgentQuestionAnswering, store *agentquestion.Store, window time.Duration, now func() time.Time) error {
	var unreadable error
	if provider == aiModeCodex {
		if err := captureAsyncQuestions(b, snap, records, store, window); savedQuestionsUnreadable(err) {
			unreadable = err
		} else if err != nil && !savedQuestionsRetryable(err) {
			// The owner's synchronization reports and retries a failed close.
			return err
		}
	}
	if snap.State != "ready" || now == nil || store == nil {
		return processhost.ErrStale
	}
	if *records == nil {
		*records = map[string]processhost.Request{}
	}
	pending := map[string]bool{}
	for _, r := range snap.Pending {
		if r.Kind != "question" {
			continue
		}
		id := processControlID(b, r)
		pending[id] = true
		if _, known := (*records)[id]; known {
			continue
		}
		prompts, err := processQuestionPrompts(provider, r)
		if err != nil {
			return err
		}
		if !captureNativeQuestion(native, id, resolver) {
			questions, _ := json.Marshal(prompts)
			created := now().UTC()
			recordProvider := ""
			if provider == aiModeCodex {
				recordProvider = provider
			}
			if err = createSavedQuestion(store, agentquestion.Record{ID: id, Provider: recordProvider, AgentUID: b.Agent, PaneUID: b.Pane, SessionID: r.Session, Generation: b.Generation, RequestID: r.ID, Questions: questions, CreatedAt: created, Deadline: created.Add(window)}); err != nil {
				if savedQuestionsUnreadable(err) {
					unreadable = err
					continue
				}
				return err
			}
		}
		(*records)[id] = r
	}
	for id, r := range *records {
		if r.Kind == "question" && !pending[id] {
			if !(*native)[id] {
				reason := agentquestion.CloseReasonHookCanceled
				if provider == aiModeCodex {
					reason = agentquestion.CloseReasonTurnEnded
				}
				if closeSavedQuestion(store, id, reason) != nil {
					continue
				}
			}
			delete(*records, id)
			delete(*native, id)
		}
	}
	return unreadable
}

// Conversation identity is checked on the reader and again against the host's
// live snapshot. A Registry observation cannot retarget a provider conversation.
func exactQuestionSessionMatches(reg coremetadata.Registry, b processhost.Binding, provider, session, connection string) bool {
	return processquestions.SessionMatches(reg, b, provider, session, connection)
}
func currentExactQuestionSession(path string, b processhost.Binding, snap processhost.Snapshot) error {
	reg, err := intmetadata.NewStore(path).LoadDegradedReadOnly()
	if err != nil {
		return err
	}
	if !exactQuestionSessionMatches(reg, b, snap.Provider, snap.Session, snap.Connection) {
		return processhost.ErrStale
	}
	return nil
}
