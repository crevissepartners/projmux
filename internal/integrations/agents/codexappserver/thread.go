package codexappserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ThreadBinding is the content-free native identity returned for one launch.
// TurnID is empty when the caller intentionally resumes interactively without
// an initial prompt.
type ThreadBinding struct {
	ThreadID string
	TurnID   string
}

// ThreadActionError classifies whether the legacy CLI/hook lane can be used
// without risking a second conversation or duplicate prompt.
type ThreadActionError struct {
	Reason       string
	Guidance     string
	SafeFallback bool
	err          error
}

func (e *ThreadActionError) Error() string {
	message := "Codex native thread action: " + e.Reason
	if e.Guidance != "" {
		message += "; " + e.Guidance
	}
	return message
}
func (e *ThreadActionError) Unwrap() error { return e.err }

// CanFallback reports whether a failed native preparation mutated no provider
// conversation and can therefore safely use the current CLI/hook contract.
func CanFallback(err error) bool {
	var action *ThreadActionError
	return errors.As(err, &action) && action.SafeFallback
}

// ReasonAdditionalRootsUnsupported is the typed classification of a create that
// carries additional writable roots to an endpoint that cannot negotiate the
// experimental API those roots travel on. It is deliberately not a safe
// fallback: the alternative is an Agent created with a narrower writable
// workspace than the operator asked for, which is a silent capability loss
// rather than a lane choice.
const ReasonAdditionalRootsUnsupported = "additional-writable-roots-unsupported"

// StartDefaultThread creates one daemon-owned thread and sends exactly one
// turn/start. An empty prompt is not attachable native input, so it is
// classified as a safe fallback before opening or mutating the provider.
// requestKey is the caller's opaque activation generation and becomes Codex's
// client user-message id.
//
// Additional writable roots are an experimental-only request field, so a create
// that carries them negotiates that capability on its own connection and
// delivers the exact cleaned list. A create with no roots keeps the plain
// connection: the common launch must not widen the wire surface it never uses.
// When the endpoint cannot answer the negotiated form, the create fails closed
// with ReasonAdditionalRootsUnsupported instead of quietly dropping the roots.
func StartDefaultThread(ctx context.Context, projmuxVersion, cwd string, roots []string, prompt, requestKey string) (ThreadBinding, error) {
	if prompt == "" {
		return ThreadBinding{}, &ThreadActionError{Reason: "empty-prompt", SafeFallback: true}
	}
	requestedRoots := cleanRoots(roots)
	negotiate := len(requestedRoots) > 0
	client, err := openReadyThreadClient(ctx, projmuxVersion, negotiate)
	if err != nil {
		// An endpoint that refuses the experimental handshake outright is the
		// unsupported-roots row, not the unavailable-endpoint row.
		if negotiate && errors.Is(err, ErrUnsupported) {
			return ThreadBinding{}, unsupportedRootsError(err)
		}
		return ThreadBinding{}, err
	}
	defer client.Close()
	if negotiate && !client.ExperimentalAPI() {
		return ThreadBinding{}, unsupportedRootsError(
			fmt.Errorf("%w: %w: additional writable roots", ErrUnsupported, ErrExperimentalRequired))
	}
	binding, err := client.StartThread(ctx, cwd, requestedRoots, "", ThreadPolicy{})
	if err != nil {
		if negotiate && errors.Is(err, ErrUnsupported) {
			return ThreadBinding{}, unsupportedRootsError(err)
		}
		return ThreadBinding{}, &ThreadActionError{
			Reason: "thread-start-failed", SafeFallback: errors.Is(err, ErrUnsupported), err: err,
		}
	}
	turnID, err := client.StartTurn(ctx, binding.ThreadID, prompt, requestKey)
	if err != nil {
		// thread/start already returned. Falling back to a fresh CLI launch here
		// would synthesize a second lane and might submit the prompt twice.
		return ThreadBinding{}, &ThreadActionError{Reason: "turn-start-indeterminate", err: err}
	}
	binding.TurnID = turnID
	return binding, nil
}

// unsupportedRootsError classifies a create that asked for additional writable
// roots against an endpoint that cannot carry them. It never reports a safe
// fallback, so no caller may answer it by launching the Agent anyway.
func unsupportedRootsError(err error) error {
	return &ThreadActionError{
		Reason: ReasonAdditionalRootsUnsupported,
		Guidance: "this Codex app-server endpoint does not negotiate the experimental API that carries additional writable roots; " +
			"update Codex or create the Agent without additional writable roots",
		err: err,
	}
}

// ResumeDefaultThread loads exactly the stored thread. It never calls
// thread/start and never creates a new conversation.
//
// It negotiates the upstream experimental API, because thread/resume always
// excludes turns and upstream answers `excludeTurns` only on a negotiated
// connection. Create negotiates the same capability only when it actually
// carries additional writable roots, so the common rootless create keeps the
// narrower plain connection while a rooted one delivers the exact list or
// fails closed.
func ResumeDefaultThread(ctx context.Context, projmuxVersion, cwd string, roots []string, threadID string) (ThreadBinding, error) {
	client, err := openReadyThreadClient(ctx, projmuxVersion, true)
	if err != nil {
		return ThreadBinding{}, err
	}
	defer client.Close()
	binding, err := client.ResumeThread(ctx, threadID, cwd, roots, ThreadPolicy{})
	if err != nil {
		return ThreadBinding{}, &ThreadActionError{Reason: "thread-resume-failed", SafeFallback: true, err: err}
	}
	return binding, nil
}

// openReadyThreadClient opens the connection one native create or resume needs.
//
// The gate is endpoint attach authority, not the rendered native-action
// readiness: attaching to an endpoint that is already running is not process
// ownership, so a ready, protocol-compatible, exact-current endpoint is
// attachable whether or not the official daemon manager owns it. Every other
// row - a skew, an unknown running version, unknown ownership, an endpoint
// that is not ready - still refuses here, before the connection is opened and
// therefore before any provider conversation is mutated, and it still refuses
// as a safe fallback carrying the same typed reason it carried before.
//
// Daemon lifecycle authority is untouched by this: EnsureDefaultProxyReady
// only ever invokes the official idempotent start after an exact
// daemon-not-running probe, so an unmanaged endpoint this process may now
// attach to still receives zero lifecycle mutations.
func openReadyThreadClient(ctx context.Context, projmuxVersion string, experimental bool) (*Client, error) {
	health, err := EnsureDefaultProxyReady(ctx, TriggerNativeUserAction, projmuxVersion, true)
	if err != nil {
		return nil, &ThreadActionError{Reason: "readiness-cancelled", SafeFallback: true, err: err}
	}
	if health.Source != SourceAppServer || health.Availability != AvailabilityAvailable ||
		AuthorityFor(health).Attach != EndpointAttachAllowed {
		return nil, &ThreadActionError{Reason: string(health.LifecycleReason), Guidance: health.NativeActionGuidance(), SafeFallback: true, err: ErrDisconnected}
	}
	client, _, err := openDefaultProxyClientWith(ctx, projmuxVersion, experimental)
	if err != nil {
		return nil, &ThreadActionError{Reason: "proxy-open-failed", SafeFallback: true, err: err}
	}
	return client, nil
}

// StartThread performs the typed v2 thread/start request. Additional writable
// roots are an experimental-only field, so they are refused before the wire on
// a connection whose initialize did not negotiate that capability.
//
// developerInstructions is the persona the thread is started with, verbatim.
// It is the only moment it can be given: upstream writes it into the thread as
// a `developer` message here and every later resume replays that message, so a
// thread started with none never sends the field at all.
//
// policy is the sandbox and approval the thread is started with. A value
// outside the request vocabulary is refused before the wire. Each requested
// field is then held against the effective policy the answer reports, and a
// difference is a *PolicyMismatchError: the thread exists, but it is not the
// thread that was asked for, and no caller may launch it as if it were. A zero
// policy sends neither key and checks nothing.
func (c *Client) StartThread(ctx context.Context, cwd string, roots []string, developerInstructions string, policy ThreadPolicy) (ThreadBinding, error) {
	return c.StartThreadWithModel(ctx, cwd, roots, developerInstructions, policy, "")
}

func (c *Client) StartThreadWithModel(ctx context.Context, cwd string, roots []string, developerInstructions string, policy ThreadPolicy, model string) (ThreadBinding, error) {
	return c.startThread(ctx, cwd, roots, developerInstructions, ThreadSettings{Model: model, Policy: policy}, false)
}

// StartThreadWithSettings creates exactly one new thread and checks its effective
// settings directly. A new thread has no durable rollout before its first turn,
// so thread/resume cannot be used as the initial settings barrier.
func (c *Client) StartThreadWithSettings(ctx context.Context, cwd string, roots []string, developerInstructions string, settings ThreadSettings) (ThreadBinding, error) {
	return c.startThread(ctx, cwd, roots, developerInstructions, settings, true)
}

func (c *Client) startThread(ctx context.Context, cwd string, roots []string, developerInstructions string, settings ThreadSettings, verifySettings bool) (ThreadBinding, error) {
	policy, model := settings.Policy, settings.Model
	if err := policy.validate(); err != nil {
		return ThreadBinding{}, err
	}
	workspaceRoots, err := c.negotiatedRoots(roots)
	if err != nil {
		return ThreadBinding{}, err
	}
	var config map[string]string
	if settings.Effort != "" {
		config = map[string]string{"model_reasoning_effort": settings.Effort}
	}
	var base *string
	if settings.ManagedInstructions != nil {
		base = &settings.ManagedInstructions.Base
		developerInstructions = ""
	}
	var result threadResult
	if err := c.Request(ctx, methodThreadStart, threadStartParams{
		CWD: strings.TrimSpace(cwd), RuntimeWorkspaceRoots: workspaceRoots, Model: model,
		DeveloperInstructions: developerInstructions, BaseInstructions: base,
		Sandbox: policy.Sandbox, ApprovalPolicy: policy.ApprovalPolicy, Config: config,
	}, &result); err != nil {
		return ThreadBinding{}, err
	}
	threadID := strings.TrimSpace(result.Thread.ID)
	if threadID == "" {
		return ThreadBinding{}, fmt.Errorf("%w: thread/start returned no thread id", ErrProtocol)
	}
	if err := checkThreadPolicy(methodThreadStart, policy, result); err != nil {
		return ThreadBinding{}, err
	}
	if verifySettings {
		if err := checkThreadSettings(methodThreadStart, settings, result); err != nil {
			return ThreadBinding{}, err
		}
	}
	if settings.ManagedInstructions != nil {
		settings.ManagedInstructions.Accepted = true
	}
	c.rememberThreadPermissions(result)
	return ThreadBinding{ThreadID: threadID}, nil
}

// ResumeThread performs the typed v2 thread/resume request and requires the
// provider to echo the exact requested thread.
//
// It always excludes turns, and upstream refuses `thread/resume.excludeTurns`
// without the experimental API capability, so this request is available only
// on a connection whose initialize negotiated that capability. A connection
// that did not negotiate it is refused before the wire with the same typed
// unsupported error upstream would have produced after the round trip.
//
// policy is re-sent on the request exactly as StartThread sends it. Upstream
// applies it only when this resume loads the thread; a thread that is already
// loaded keeps the policy it runs with and ignores the fields. So the answer
// is checked the same way StartThread checks it, and a requested field the
// thread does not run with is a *PolicyMismatchError. The durable-resume
// barrier, the bootstrap subscription, and the default resume all pass a zero
// policy, so their requests stay byte-identical.
func (c *Client) ResumeThread(ctx context.Context, threadID, cwd string, roots []string, policy ThreadPolicy) (ThreadBinding, error) {
	binding, result, err := c.resumeThread(ctx, threadID, cwd, roots, policy)
	if err != nil {
		return ThreadBinding{}, err
	}
	if err := checkThreadPolicy(methodThreadResume, policy, result); err != nil {
		return ThreadBinding{}, err
	}
	return binding, nil
}

// resumeThread sends one thread/resume and returns the answer of the exact
// requested thread, unchecked against policy.
func (c *Client) resumeThread(ctx context.Context, threadID, cwd string, roots []string, policy ThreadPolicy, base ...*string) (ThreadBinding, threadResult, error) {
	threadID = strings.TrimSpace(threadID)
	if threadID == "" {
		return ThreadBinding{}, threadResult{}, fmt.Errorf("%w: resume thread is empty", ErrProtocol)
	}
	if err := policy.validate(); err != nil {
		return ThreadBinding{}, threadResult{}, err
	}
	if !c.ExperimentalAPI() {
		return ThreadBinding{}, threadResult{}, fmt.Errorf("%w: %w: thread/resume excludeTurns", ErrUnsupported, ErrExperimentalRequired)
	}
	workspaceRoots, err := c.negotiatedRoots(roots)
	if err != nil {
		return ThreadBinding{}, threadResult{}, err
	}
	var instructions *string
	if len(base) > 0 {
		instructions = base[0]
	}
	var result threadResult
	if err := c.Request(ctx, methodThreadResume, threadResumeParams{
		BaseInstructions: instructions, ThreadID: threadID, CWD: strings.TrimSpace(cwd), RuntimeWorkspaceRoots: workspaceRoots, ExcludeTurns: true,
		Sandbox: policy.Sandbox, ApprovalPolicy: policy.ApprovalPolicy,
	}, &result); err != nil {
		return ThreadBinding{}, threadResult{}, err
	}
	returned := strings.TrimSpace(result.Thread.ID)
	if returned == "" || returned != threadID {
		return ThreadBinding{}, threadResult{}, fmt.Errorf("%w: thread/resume returned a different thread", ErrProtocol)
	}
	c.rememberThreadPermissions(result)
	return ThreadBinding{ThreadID: returned}, result, nil
}

// ThreadSettings are what one native resume runs the thread's later turns
// with: the model, the effort, and the sandbox and approval policy. An empty
// field is not requested and the thread keeps its own value. The zero value
// requests nothing.
type ThreadSettings struct {
	ManagedInstructions *ManagedInstructions

	Model  string
	Effort string
	Policy ThreadPolicy
}

// IsZero reports settings that request nothing.
func (s ThreadSettings) IsZero() bool {
	return s.Model == "" && s.Effort == "" && s.Policy.IsZero() && s.ManagedInstructions == nil
}

// ReasonSettingsMismatch is the stable reason token of a thread whose model or
// effort is not the one a resume applied.
const ReasonSettingsMismatch = "codex-thread-settings-mismatch"

// ErrSettingsNotApplied is the sentinel of a resume that could not make the
// thread's later turns run with the settings it was asked for: the update was
// refused, or the thread still reports another model or effort after it. A
// policy the thread does not take is ErrPolicyMismatch instead.
var ErrSettingsNotApplied = errors.New("codex app-server thread settings were not applied")

// SettingsMismatchError is a thread that still reports another model or
// effort after thread/settings/update. It names only the requested values,
// never the effective ones the provider reported.
type SettingsMismatchError struct {
	Field     string
	Requested string
}

func (e *SettingsMismatchError) Error() string {
	return fmt.Sprintf("%s: the thread did not take %s %s", ReasonSettingsMismatch, e.Field, e.Requested)
}

func (e *SettingsMismatchError) Unwrap() error { return ErrSettingsNotApplied }

// UpdateThreadSettings performs the experimental thread/settings/update
// request, which changes the settings of a thread's later turns without
// starting one, whether or not another client holds the thread. It is the
// one way to change a thread that stays loaded: thread/resume ignores its
// overrides then. Empty settings send only the thread id, which changes
// nothing and so tells whether the endpoint takes the request at all.
func (c *Client) UpdateThreadSettings(ctx context.Context, threadID string, settings ThreadSettings) error {
	threadID = strings.TrimSpace(threadID)
	if threadID == "" {
		return fmt.Errorf("%w: settings thread is empty", ErrProtocol)
	}
	if err := settings.Policy.validate(); err != nil {
		return err
	}
	if !c.ExperimentalAPI() {
		return fmt.Errorf("%w: %w: thread/settings/update", ErrUnsupported, ErrExperimentalRequired)
	}
	params := threadSettingsUpdateParams{
		ThreadID: threadID, Model: settings.Model, Effort: settings.Effort, ApprovalPolicy: settings.Policy.ApprovalPolicy,
	}
	if settings.Policy.Sandbox != "" {
		params.SandboxPolicy = &wireSandboxPolicy{Type: sandboxResponseTypes[settings.Policy.Sandbox]}
	}
	return c.Request(ctx, methodThreadSettingsUpdate, params, nil)
}

// ResumeThreadWithSettings resumes a thread and makes its later turns run with
// settings. The resume carries the policy, which a thread no client holds
// takes on load. When the answer still differs from any requested field, the
// thread is updated with every requested field on the same connection and
// read again, and a field it still does not report is a *PolicyMismatchError
// or a *SettingsMismatchError. Zero settings send exactly the request
// ResumeThread sends with a zero policy.
func (c *Client) ResumeThreadWithSettings(ctx context.Context, threadID, cwd string, roots []string, settings ThreadSettings) (bindingOut ThreadBinding, errOut error) {
	defer func() {
		if errOut != nil {
			bindingOut, errOut = c.recoverManagedBase(ctx, threadID, cwd, roots, settings, errOut)
		}
	}()

	if err := settings.Policy.validate(); err != nil {
		return ThreadBinding{}, err
	}
	var base *string
	if managed := settings.ManagedInstructions; managed != nil {
		base = &managed.Base
		if managed.Shared {
			ids, err := c.ListLoadedThreadIDs(ctx)
			if err != nil {
				return ThreadBinding{}, err
			}
			managed.Warm = false
			for _, id := range ids {
				if id == threadID {
					managed.Warm = true
				}
			}
		}
	}
	binding, result, err := c.resumeThread(ctx, threadID, cwd, roots, settings.Policy, base)
	if err != nil {
		return ThreadBinding{}, err
	}
	if checkThreadSettings(methodThreadResume, settings, result) == nil {
		return binding, c.finishManagedResume(ctx, threadID, settings.ManagedInstructions)
	}
	if err := c.UpdateThreadSettings(ctx, binding.ThreadID, settings); err != nil {
		return ThreadBinding{}, fmt.Errorf("%w: %w", ErrSettingsNotApplied, err)
	}
	if _, result, err = c.resumeThread(ctx, binding.ThreadID, cwd, roots, ThreadPolicy{}); err != nil {
		return ThreadBinding{}, err
	}
	if err := checkThreadSettings(methodThreadSettingsUpdate, settings, result); err != nil {
		return ThreadBinding{}, err
	}
	return binding, c.finishManagedResume(ctx, threadID, settings.ManagedInstructions)
}

// checkThreadSettings holds every requested field of settings against the
// answer: the policy as checkThreadPolicy does, the model and the effort by
// exact string.
func checkThreadSettings(method string, settings ThreadSettings, result threadResult) error {
	if err := checkThreadPolicy(method, settings.Policy, result); err != nil {
		return err
	}
	if settings.Model != "" && strings.TrimSpace(result.Model) != settings.Model {
		return &SettingsMismatchError{Field: "model", Requested: settings.Model}
	}
	if settings.Effort != "" && strings.TrimSpace(result.ReasoningEffort) != settings.Effort {
		return &SettingsMismatchError{Field: "effort", Requested: settings.Effort}
	}
	return nil
}

// StartTurn submits one text input and returns the exact turn id. The prompt is
// never retained by the adapter.
func (c *Client) StartTurn(ctx context.Context, threadID, prompt, requestKey string) (string, error) {
	return c.StartTurnWithOptions(ctx, threadID, prompt, requestKey, "", "")
}

func (c *Client) StartTurnWithOptions(ctx context.Context, threadID, prompt, requestKey, model, effort string) (string, error) {
	threadID = strings.TrimSpace(threadID)
	if threadID == "" || prompt == "" {
		return "", fmt.Errorf("%w: turn/start requires thread and prompt", ErrProtocol)
	}
	var result turnStartResult
	if err := c.Request(ctx, methodTurnStart, turnStartParams{
		ThreadID:            threadID,
		Input:               []wireUserInput{{Type: "text", Text: prompt}},
		ClientUserMessageID: strings.TrimSpace(requestKey),
		Model:               model,
		Effort:              effort,
	}, &result); err != nil {
		return "", err
	}
	turnID := strings.TrimSpace(result.Turn.ID)
	if turnID == "" {
		return "", fmt.Errorf("%w: turn/start returned no turn id", ErrProtocol)
	}
	return turnID, nil
}

// negotiatedRoots returns the cleaned additional writable roots this
// connection may put on the wire. An empty list is always allowed; a non-empty
// one requires the negotiated experimental API capability and is otherwise a
// typed unsupported refusal with zero requests sent.
func (c *Client) negotiatedRoots(roots []string) ([]string, error) {
	cleaned := cleanRoots(roots)
	if len(cleaned) > 0 && !c.ExperimentalAPI() {
		return nil, fmt.Errorf("%w: %w: additional writable roots", ErrUnsupported, ErrExperimentalRequired)
	}
	return cleaned, nil
}

func cleanRoots(roots []string) []string {
	out := make([]string, 0, len(roots))
	for _, root := range roots {
		if root = strings.TrimSpace(root); root != "" {
			out = append(out, root)
		}
	}
	return out
}
