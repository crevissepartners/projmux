package codexappserver

import (
	"encoding/json"
	"fmt"
)

const (
	methodInitialize              = "initialize"
	methodInitialized             = "initialized"
	methodModelList               = "model/list"
	methodReviewStart             = "review/start"
	methodThreadList              = "thread/list"
	methodThreadLoadedList        = "thread/loaded/list"
	methodThreadRead              = "thread/read"
	methodThreadTurnsList         = "thread/turns/list"
	methodThreadStart             = "thread/start"
	methodThreadResume            = "thread/resume"
	methodThreadSettingsUpdate    = "thread/settings/update"
	methodTurnStart               = "turn/start"
	methodTurnSteer               = "turn/steer"
	methodTurnInterrupt           = "turn/interrupt"
	methodRemoteControlStatusRead = "remoteControl/status/read"
)

type wireRequest struct {
	Method string `json:"method"`
	ID     int64  `json:"id"`
	Params any    `json:"params,omitempty"`
}

type wireNotification struct {
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type wireServerResponse struct {
	ID     json.RawMessage `json:"id"`
	Result any             `json:"result"`
}

type wireServerRefusal struct {
	ID    json.RawMessage `json:"id"`
	Error wireError       `json:"error"`
}

type wireEnvelope struct {
	Method string          `json:"method"`
	ID     json.RawMessage `json:"id"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *wireError      `json:"error"`
}

type wireError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type initializeParams struct {
	ClientInfo   clientInfo              `json:"clientInfo"`
	Capabilities *initializeCapabilities `json:"capabilities,omitempty"`
}

type initializeCapabilities struct {
	ExperimentalAPI bool `json:"experimentalApi"`
}

type clientInfo struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Version string `json:"version"`
}

type initializeResult struct {
	UserAgent      string `json:"userAgent"`
	PlatformFamily string `json:"platformFamily"`
	PlatformOS     string `json:"platformOs"`
}

type remoteControlStatusReadResult struct {
	Status string `json:"status"`
}

type reviewStartParams struct {
	ThreadID string `json:"threadId"`
	Target   any    `json:"target"`
}

type reviewStartResult struct {
	ReviewThreadID string   `json:"reviewThreadId"`
	Turn           wireTurn `json:"turn"`
}

type wireTurn struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type threadStartParams struct {
	BaseInstructions      *string           `json:"baseInstructions,omitempty"`
	Config                map[string]string `json:"config,omitempty"`
	CWD                   string            `json:"cwd,omitempty"`
	RuntimeWorkspaceRoots []string          `json:"runtimeWorkspaceRoots,omitempty"`
	Model                 string            `json:"model,omitempty"`
	// DeveloperInstructions is the agent guidance and persona the thread is
	// started with. Upstream records it once as the thread's `developer`
	// message, so it is a start-only field: thread/resume neither records nor
	// applies one, which is why threadResumeParams has no counterpart. It
	// carries omitempty because a thread started without either must send the
	// exact request it sent before this field existed -- the key itself absent,
	// not an empty string.
	DeveloperInstructions string `json:"developerInstructions,omitempty"`
	// Sandbox and ApprovalPolicy are the thread policy a named profile asks
	// for, already spelled in the wire vocabulary (see ThreadPolicy). Both
	// carry omitempty for the reason DeveloperInstructions does: a thread
	// started without a policy must send the exact request it sent before
	// these fields existed, so the upstream configuration keeps deciding.
	Sandbox        string `json:"sandbox,omitempty"`
	ApprovalPolicy string `json:"approvalPolicy,omitempty"`
}

type threadResumeParams struct {
	BaseInstructions      *string  `json:"baseInstructions,omitempty"`
	ThreadID              string   `json:"threadId"`
	CWD                   string   `json:"cwd,omitempty"`
	RuntimeWorkspaceRoots []string `json:"runtimeWorkspaceRoots,omitempty"`
	ExcludeTurns          bool     `json:"excludeTurns"`
	// Sandbox and ApprovalPolicy re-send a profile's thread policy on a cold
	// resume. Unlike a persona they are resume fields upstream: a thread that
	// is not loaded is loaded with them. A thread that is already loaded
	// ignores them, which is why the answer is checked rather than trusted
	// (see checkThreadPolicy). omitempty keeps every resume without a policy
	// byte-identical to the request it sent before these fields existed.
	Sandbox        string `json:"sandbox,omitempty"`
	ApprovalPolicy string `json:"approvalPolicy,omitempty"`
}

// threadResult is the part of a thread/start or thread/resume answer projmux
// reads. Sandbox and ApprovalPolicy are the thread's effective policy, kept
// raw: they are read only when a policy was requested, so an answer that
// lacks them, or spells them in a shape projmux does not know, still decodes
// for every caller that asked for none.
//
// Model and ReasoningEffort are the model and effort the thread's next turn
// runs with. They are checked by start/resume operations that apply settings;
// a null effort decodes as "".
type threadResult struct {
	Thread          wireThread      `json:"thread"`
	Sandbox         json.RawMessage `json:"sandbox"`
	ApprovalPolicy  json.RawMessage `json:"approvalPolicy"`
	Model           string          `json:"model"`
	ReasoningEffort string          `json:"reasoningEffort"`
}

// threadSettingsUpdateParams is the experimental thread/settings/update
// request: each field set overrides the thread's setting for its later turns,
// and each field left empty stays off the wire and keeps the thread's value.
// With only threadId it changes nothing.
type threadSettingsUpdateParams struct {
	ThreadID       string             `json:"threadId"`
	Model          string             `json:"model,omitempty"`
	Effort         string             `json:"effort,omitempty"`
	ApprovalPolicy string             `json:"approvalPolicy,omitempty"`
	SandboxPolicy  *wireSandboxPolicy `json:"sandboxPolicy,omitempty"`
}

// wireSandboxPolicy is a sandbox in the settings vocabulary, which names the
// mode the way an answer does (sandboxResponseTypes) and leaves every other
// field to its upstream default.
type wireSandboxPolicy struct {
	Type string `json:"type"`
}

type threadListParams struct {
	Cursor        *string  `json:"cursor,omitempty"`
	Limit         uint32   `json:"limit"`
	SortKey       string   `json:"sortKey"`
	SortDirection string   `json:"sortDirection"`
	SourceKinds   []string `json:"sourceKinds"`
	Archived      bool     `json:"archived"`
	// UseStateDbOnly is always explicit and always true for the Resume Picker
	// catalog. Upstream returns the state DB page as-is for true and performs
	// a rollout JSONL scan-and-repair for false or omitted, so a bounded
	// metadata read never leaves the field off the wire. It carries no
	// omitempty for that reason: false must be impossible to send by accident.
	UseStateDbOnly bool `json:"useStateDbOnly"`
	CWD            any  `json:"cwd,omitempty"`
}

type threadListResult struct {
	Data       []wireCatalogThread `json:"data"`
	NextCursor *string             `json:"nextCursor"`
}

type threadLoadedListParams struct {
	Cursor *string `json:"cursor,omitempty"`
	Limit  *uint32 `json:"limit,omitempty"`
}

type threadLoadedListResult struct {
	Data       []string `json:"data"`
	NextCursor *string  `json:"nextCursor"`
}

type threadReadParams struct {
	ThreadID     string `json:"threadId"`
	IncludeTurns bool   `json:"includeTurns"`
}

type threadReadResult struct {
	Thread wireCatalogThread `json:"thread"`
}

type wireCatalogThread struct {
	ID        string           `json:"id"`
	CWD       string           `json:"cwd"`
	Name      *string          `json:"name"`
	CreatedAt int64            `json:"createdAt"`
	UpdatedAt int64            `json:"updatedAt"`
	RecencyAt *int64           `json:"recencyAt"`
	GitInfo   *wireGitInfo     `json:"gitInfo"`
	Status    wireThreadStatus `json:"status"`
}

type wireGitInfo struct {
	Branch *string `json:"branch"`
}

type wireThreadStatus struct {
	Type        string   `json:"type"`
	ActiveFlags []string `json:"activeFlags"`
}

type wireThread struct {
	ID string `json:"id"`
	// Path is the thread's rollout file, read from a start or resume answer.
	Path string `json:"path"`
}

type turnStartParams struct {
	ThreadID            string          `json:"threadId"`
	Input               []wireUserInput `json:"input"`
	ClientUserMessageID string          `json:"clientUserMessageId,omitempty"`
	Model               string          `json:"model,omitempty"`
	Effort              string          `json:"effort,omitempty"`
}

type wireUserInput struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type turnStartResult struct {
	Turn wireTurn `json:"turn"`
}

type exactTurnStartParams struct {
	ThreadID string          `json:"threadId"`
	Input    []wireUserInput `json:"input"`
}

type turnSteerParams struct {
	ThreadID       string          `json:"threadId"`
	ExpectedTurnID string          `json:"expectedTurnId"`
	Input          []wireUserInput `json:"input"`
}

type turnInterruptParams struct {
	ThreadID string `json:"threadId"`
	TurnID   string `json:"turnId"`
}

type response struct {
	result json.RawMessage
	err    error
}

// A missing/null/non-integer RPC code is a malformed envelope, never code zero.
func (w *wireError) UnmarshalJSON(data []byte) error {
	var raw struct {
		Code    *int   `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(data, &raw); err != nil || raw.Code == nil {
		return fmt.Errorf("%w: invalid RPC code", ErrProtocol)
	}
	w.Code, w.Message = *raw.Code, raw.Message
	return nil
}
