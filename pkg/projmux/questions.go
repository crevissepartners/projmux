package projmux

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/crevissepartners/projmux/internal/config"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processquestions"
	"github.com/crevissepartners/projmux/internal/services/questions"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// QuestionDispatcher overrides the existing host transport, principally for
// isolated fixtures. Implementations must honor context and exact Agent identity.
type QuestionDispatcher interface {
	ListQuestions(context.Context, string) ([]core.ExactQuestion, error)
	AnswerQuestion(context.Context, string, string, []core.QuestionSelection) error
}

// QuestionReceiptDispatcher optionally supports complete async submissions.
// Implementations report submitted only after durable settlement and preserve
// the result on unknown delivery errors. Older dispatchers remain read-only.
type QuestionReceiptDispatcher interface {
	AnswerQuestionReceipt(context.Context, string, string, []core.QuestionSelection) (core.QuestionAnswerResult, error)
}

// QuestionDeclineReceiptDispatcher optionally submits a non-answer notice for
// the complete async question set. It does not extend QuestionDispatcher.
type QuestionDeclineReceiptDispatcher interface {
	DeclineQuestionReceipt(context.Context, string, string) (core.QuestionDeclineResult, error)
}

const (
	MaxAsyncQuestionTextBytes            = agentquestion.MaxAsyncQuestionTextBytes
	MaxAsyncQuestionSelectionsBytes      = agentquestion.MaxAsyncQuestionSelectionsBytes
	CodeQuestionDeclineUnsupported  Code = "question-decline-unsupported"
	CodeQuestionStale               Code = "question-stale"
	CodeQuestionBusy                Code = "question-busy"
	CodeQuestionHostUnsupported     Code = "question-host-unsupported"
	CodeQuestionAnswerTooLarge      Code = "question-answer-too-large"
	CodeQuestionDeliveryUnknown     Code = "question-delivery-unknown"
	CodeQuestionNotFound            Code = "question-not-found"
	CodeQuestionNotPending          Code = "question-not-pending"
	CodeQuestionExpired             Code = "question-expired"
	CodeQuestionClosed              Code = "question-closed"
	CodeQuestionAnsweredElsewhere   Code = "question-answered-elsewhere"
	CodeQuestionInvalidAnswer       Code = "question-invalid-answer"
	CodeQuestionProviderUnsupported Code = "question-provider-unsupported"
	CodeQuestionSecretNativeOnly    Code = "question-secret-native-only"
)

// AnswerQuestionRequest addresses one explicit Agent and question. No active
// Pane is inferred. Selections are repeated option, index or text occurrences.
type AnswerQuestionRequest struct {
	Agent      string
	QuestionID string
	Selections []core.QuestionSelection
}

func (c *Client) questionService() questions.Service {
	dispatcher := c.questionDispatcher
	if dispatcher == nil {
		dispatcher = processquestions.Dispatcher{RegistryPath: store.PathFor(c.paths.StateDir), LoadRegistry: c.loadRegistry}
	}
	return questions.Service{
		OpenStore:    func() (*agentquestion.Store, error) { return agentquestion.NewStore(c.paths.StateDir), nil },
		LoadRegistry: c.readRegistry,
		Answering: func() config.AgentQuestionAnswering {
			v, _ := config.LoadAgentQuestionAnsweringFile(c.paths.AgentQuestionAnsweringFile())
			return v
		},
		Dispatcher: dispatcher,
	}
}
func (c *Client) questionAgent(ctx context.Context, ref, spelling, field string) (metadata.Agent, error) {
	if err := ctx.Err(); err != nil {
		return metadata.Agent{}, err
	}
	if c.pathsErr != nil {
		return metadata.Agent{}, resourceRefusal(c.pathsErr)
	}
	reg, err := c.readRegistry()
	if err != nil {
		return metadata.Agent{}, resourceRefusal(err)
	}
	agent, err := questions.ResolveAgent(reg, ref)
	if err != nil {
		return metadata.Agent{}, resourceRefusal(selectorInputError(err, field))
	}
	if err = questions.ValidateProvider(spelling, reg, agent); err != nil {
		return metadata.Agent{}, questionRefusal(err)
	}
	return agent, nil
}

// ListQuestions returns the same redacted display projection as agent question
// list -o json. A running process Agent queries its existing host; it never
// starts a provider. Reading may reconcile questions in the existing store.
func (c *Client) ListQuestions(ctx context.Context, agentRef string) (core.QuestionList, error) {
	agent, err := c.questionAgent(ctx, agentRef, "agent question list", "ListQuestions agentRef")
	if err != nil {
		return core.QuestionList{}, err
	}
	result, err := c.questionService().List(ctx, agent)
	if err != nil {
		return core.QuestionList{}, questionRefusal(err)
	}
	var out core.QuestionList
	b, err := json.Marshal(result)
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return out, err
}

// ListQuestionsWithOptions optionally returns source metadata captured around
// this single read. Running process reads use the existing host and discard the
// result with CodeQuestionStale if its identity or conversation changes.
func (c *Client) ListQuestionsWithOptions(ctx context.Context, agentRef string, options core.QuestionListOptions) (core.QuestionList, error) {
	if !options.IncludeSource {
		return c.ListQuestions(ctx, agentRef)
	}
	agent, err := c.questionAgent(ctx, agentRef, "agent question list", "ListQuestions agentRef")
	if err != nil {
		return core.QuestionList{}, err
	}
	result, err := c.questionService().ListWithSource(ctx, agent)
	if err != nil {
		return core.QuestionList{}, questionRefusal(err)
	}
	var out core.QuestionList
	b, err := json.Marshal(result)
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return out, err
}

// ReadStoredQuestions reads the Agent's saved questions as they are stored:
// held, then async, then CLI async records, each oldest first, with the item
// ID of async ones. Unlike ListQuestions it asks no host, needs no Pane and
// does not close a waiting async question that no host holds; an elapsed
// deadline still reads as expired, and a secret answer is left out. A held
// Codex question set with a secret prompt reads CanAnswer false. The
// source fields and ExactQuestions are empty. A question file that cannot be
// read is named in UnreadableDeliveries and does not hide the other files'
// questions; the read fails only when none can be read. Each call reads the
// Registry once to resolve agentRef, and writes nothing.
func (c *Client) ReadStoredQuestions(ctx context.Context, agentRef string) (core.QuestionList, error) {
	agent, err := c.questionAgent(ctx, agentRef, "agent question list", "ReadStoredQuestions agentRef")
	if err != nil {
		return core.QuestionList{}, err
	}
	result, err := c.questionService().Stored(ctx, agent)
	if err != nil {
		return core.QuestionList{}, questionRefusal(err)
	}
	var out core.QuestionList
	b, err := json.Marshal(result)
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return out, err
}

// ReadStoredQuestion is the entry of ReadStoredQuestions with questionID. No
// such question of the Agent, including another Agent's or a malformed ID, is
// a CodeQuestionNotFound refusal; when a question file could not be read, that
// error is returned instead, since the question may be in it. Its Delivery tells what AnswerQuestion will
// do without a host: an "async-message" question can be answered, while an
// "async" one needs its current process host.
func (c *Client) ReadStoredQuestion(ctx context.Context, agentRef, questionID string) (core.QuestionView, error) {
	agent, err := c.questionAgent(ctx, agentRef, "agent question list", "ReadStoredQuestion agentRef")
	if err != nil {
		return core.QuestionView{}, err
	}
	result, err := c.questionService().StoredQuestion(ctx, agent, questionID)
	if err != nil {
		return core.QuestionView{}, questionRefusal(err)
	}
	var out core.QuestionView
	b, err := json.Marshal(result)
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return out, err
}

// AnswerQuestion follows the existing store or exact process dispatcher path.
// Secret questions require the provider's native surface and are refused here.
// A canceled context before admission changes nothing. An accepted write is
// never retried, including when its delivery outcome is uncertain.
func (c *Client) AnswerQuestion(ctx context.Context, input AnswerQuestionRequest) (core.QuestionAnswerResult, error) {
	agent, err := c.questionAgent(ctx, input.Agent, "agent question answer", "AnswerQuestionRequest.Agent")
	if err != nil {
		return core.QuestionAnswerResult{}, err
	}
	request := questions.Request{Spelling: "agent question answer", QuestionID: input.QuestionID}
	if len(input.Selections) == 0 {
		return core.QuestionAnswerResult{}, &Refusal{Code: CodeQuestionInvalidAnswer, message: "AnswerQuestionRequest.Selections requires at least one selection with Option, Index, or Text"}
	}
	for _, v := range input.Selections {
		n := 0
		if v.Option != nil {
			n++
		}
		if v.Index != nil {
			n++
		}
		if v.Text != nil {
			n++
		}
		if n != 1 {
			return core.QuestionAnswerResult{}, &Refusal{Code: CodeQuestionInvalidAnswer, message: "each question selection requires exactly one Option, Index, or Text"}
		}
		prefix := strconv.Itoa(v.Question) + "="
		if v.Option != nil {
			request.Options = append(request.Options, prefix+*v.Option)
		}
		if v.Index != nil {
			request.Indexes = append(request.Indexes, prefix+strconv.Itoa(*v.Index))
		}
		if v.Text != nil {
			request.Texts = append(request.Texts, prefix+*v.Text)
		}
	}
	result, err := c.questionService().Answer(ctx, request, agent)
	return core.QuestionAnswerResult{QuestionID: result.QuestionID, AgentUID: result.AgentUID, AgentName: result.AgentName, Delivery: result.Delivery, Outcome: result.Outcome}, questionRefusal(err)
}

// DeclineQuestion explicitly declines the whole current question set: a Codex
// async one with an operator notice, an Antigravity form with its own decline.
// Submitted means the host wrote it, not that the model read it.
// A delivery marked unknown is locked and must never be resent.
func (c *Client) DeclineQuestion(ctx context.Context, agentRef, questionID string) (core.QuestionDeclineResult, error) {
	agent, err := c.questionAgent(ctx, agentRef, "agent question decline", "DeclineQuestion agentRef")
	if err != nil {
		return core.QuestionDeclineResult{}, err
	}
	result, err := c.questionService().Decline(ctx, questions.Request{Spelling: "agent question decline", QuestionID: questionID}, agent)
	return core.QuestionDeclineResult{QuestionID: result.QuestionID, AgentUID: result.AgentUID, AgentName: result.AgentName, Delivery: result.Delivery, Outcome: result.Outcome}, questionRefusal(err)
}

func questionRefusal(err error) error {
	// The host can reject a validated choice when its live question changes.
	// Preserve the CLI transport error text while exposing its refusal code.
	if errors.Is(err, agentquestion.ErrInvalidAnswer) {
		return &Refusal{Code: CodeQuestionInvalidAnswer, message: err.Error(), cause: err}
	}
	var failure *questions.Failure
	if errors.As(err, &failure) {
		message := failure.Error()
		var selection *questions.SelectionError
		if errors.As(failure, &selection) {
			message = "AnswerQuestionRequest.Selections: " + selection.InputMessage
		}
		return &Refusal{Code: Code(failure.Code), message: message, cause: err}
	}
	return err
}

// DeclineExactProcessQuestion sends a held decline through the same optional
// interface; a dispatcher without it is refused before any input.
func (d publicQuestionDispatcher) DeclineExactProcessQuestion(ctx context.Context, uid, id string) error {
	capability, ok := d.QuestionDispatcher.(QuestionDeclineReceiptDispatcher)
	if !ok {
		return processquestions.ErrDeclineUnsupported
	}
	_, err := capability.DeclineQuestionReceipt(ctx, uid, id)
	return err
}

type publicQuestionDispatcher struct{ QuestionDispatcher }

func (d publicQuestionDispatcher) ReadExactProcessQuestions(ctx context.Context, uid string) ([]processquestions.ExactQuestion, error) {
	result, err := d.ListQuestions(ctx, uid)
	if err != nil {
		return nil, err
	}
	var out []processquestions.ExactQuestion
	b, err := json.Marshal(result)
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return out, err
}
func (d publicQuestionDispatcher) AnswerExactProcessQuestion(ctx context.Context, uid, id string, selections map[int]agentquestion.Selection) error {
	out := []core.QuestionSelection{}
	keys := make([]int, 0, len(selections))
	for i := range selections {
		keys = append(keys, i)
	}
	slices.Sort(keys)
	for _, i := range keys {
		v := selections[i]
		for _, label := range v.Labels {
			value := label
			out = append(out, core.QuestionSelection{Question: i + 1, Option: &value})
		}
		if v.HasText {
			value := v.Text
			out = append(out, core.QuestionSelection{Question: i + 1, Text: &value})
		}
	}
	return d.AnswerQuestion(ctx, uid, id, out)
}

func (d publicQuestionDispatcher) SupportsAsyncQuestionAnswers() bool {
	_, ok := d.QuestionDispatcher.(QuestionReceiptDispatcher)
	return ok
}
func (d publicQuestionDispatcher) AnswerExactProcessQuestionReceipt(ctx context.Context, uid, id string, selections map[int]agentquestion.Selection) (processquestions.AnswerReceipt, error) {
	capability, ok := d.QuestionDispatcher.(QuestionReceiptDispatcher)
	if !ok {
		return processquestions.AnswerReceipt{}, &processquestions.DeliveryError{Receipt: processquestions.AnswerReceipt{QuestionID: id, Delivery: "async", Code: "question-host-unsupported"}}
	}
	out := []core.QuestionSelection{}
	keys := make([]int, 0, len(selections))
	for i := range selections {
		keys = append(keys, i)
	}
	slices.Sort(keys)
	for _, i := range keys {
		v := selections[i]
		for _, label := range v.Labels {
			value := label
			out = append(out, core.QuestionSelection{Question: i + 1, Option: &value})
		}
		if v.HasText {
			value := v.Text
			out = append(out, core.QuestionSelection{Question: i + 1, Text: &value})
		}
	}
	result, err := capability.AnswerQuestionReceipt(ctx, uid, id, out)
	receipt := processquestions.AnswerReceipt{QuestionID: result.QuestionID, Delivery: result.Delivery, Outcome: result.Outcome}
	if err != nil {
		var refusal *Refusal
		if errors.As(err, &refusal) {
			receipt.Code = string(refusal.Code)
		} else {
			receipt.Code = "question-delivery-unknown"
			receipt.Outcome = "unknown"
		}
		receipt.QuestionID, receipt.Delivery, receipt.Message = id, "async", err.Error()
		return receipt, &processquestions.DeliveryError{Receipt: receipt, Cause: err}
	}
	return receipt, nil
}

func (d publicQuestionDispatcher) SupportsAsyncQuestionDeclines() bool {
	_, ok := d.QuestionDispatcher.(QuestionDeclineReceiptDispatcher)
	return ok
}
func (d publicQuestionDispatcher) DeclineExactProcessQuestionReceipt(ctx context.Context, uid, id string) (processquestions.AnswerReceipt, error) {
	capability, ok := d.QuestionDispatcher.(QuestionDeclineReceiptDispatcher)
	if !ok {
		return processquestions.AnswerReceipt{}, &processquestions.DeliveryError{Receipt: processquestions.AnswerReceipt{QuestionID: id, Delivery: "async", Code: "question-decline-unsupported"}}
	}
	result, err := capability.DeclineQuestionReceipt(ctx, uid, id)
	receipt := processquestions.AnswerReceipt{QuestionID: result.QuestionID, Delivery: result.Delivery, Outcome: result.Outcome}
	if err != nil {
		var refusal *Refusal
		if errors.As(err, &refusal) {
			receipt.Code = string(refusal.Code)
		} else {
			receipt.Code = "question-delivery-unknown"
			receipt.Outcome = "unknown"
		}
		receipt.QuestionID, receipt.Delivery, receipt.Message = id, "async", err.Error()
		return receipt, &processquestions.DeliveryError{Receipt: receipt, Cause: err}
	}
	return receipt, nil
}
