package core

// TurnImages holds raw image bytes in prompt order.
type TurnImages [][]byte

// TurnRequest requires one explicit Agent. Via is an explicit caller declaration
// required only for Claude interrupt. Binding and Generation optionally pin the
// observed process or tmux activation; no ambient actor or active Pane is used.
//
// AllowDeferredFirstInput matters to StartTurn only. It lets the call hand a
// first input to the claimant of a waiting child-free Claude or Codex claim,
// which then starts a provider. When false, StartTurn refuses such a claim before effects.
// SteerTurn, DeliverTurn and InterruptTurn ignore it.
type TurnRequest struct {
	Ref, Project, Window string
	Text, Via            string
	Binding              ProcessBinding
	Generation           string

	AllowDeferredFirstInput bool

	// Images adds ordered PNG, JPEG, GIF or WebP bytes to nonempty Text
	// on process Antigravity start, steer and deliver only. Keep the slices
	// unchanged until the call returns. No text-only fallback is attempted.
	// Leave nil for text only. Equality compares pointers, not image bytes.
	Images *TurnImages
}

// TurnResult preserves receipts on post-effect failures. Accepted records an
// observed acceptance, not provider completion. OutcomeUnknown forbids replay
// without inspection. Steer delivery stays unconfirmed: acceptance is
// provider for Codex and host (ACP write only) for Antigravity.
type TurnResult struct {
	AgentUID, PaneUID, Generation, ThreadID, TurnID, Operation string
	Mode, Acceptance, Delivery, RunningTurn, Origin            string
	Process                                                    bool
	Accepted, OutcomeUnknown                                   bool
}
