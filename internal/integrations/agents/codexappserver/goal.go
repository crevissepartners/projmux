package codexappserver

import "context"

const (
	methodThreadGoalGet = "thread/goal/get"
	methodThreadGoalSet = "thread/goal/set"
)

// Goal statuses this client writes or acts on.
const (
	GoalStatusActive = "active"
	GoalStatusPaused = "paused"
)

// ThreadGoal is the part of a thread's goal that a control decision reads.
type ThreadGoal struct {
	Objective string `json:"objective"`
	Status    string `json:"status"`
}

// threadGoalSetParams never carries a token budget. Origin is read from Codex
// 0.161.0 on and ignored by older servers.
type threadGoalSetParams struct {
	ThreadID  string `json:"threadId"`
	Objective string `json:"objective,omitempty"`
	Status    string `json:"status"`
	Origin    string `json:"origin"`
}

// ThreadGoal reads the thread's goal. A thread without one returns nil.
func (c *Client) ThreadGoal(ctx context.Context, threadID string) (*ThreadGoal, error) {
	return c.threadGoal(ctx, 0, threadID)
}

func (c *Client) threadGoal(ctx context.Context, mark uint64, threadID string) (*ThreadGoal, error) {
	var result struct {
		Goal *ThreadGoal `json:"goal"`
	}
	params := struct {
		ThreadID string `json:"threadId"`
	}{threadID}
	if err := c.request(ctx, mark, methodThreadGoalGet, params, &result); err != nil {
		return nil, err
	}
	return result.Goal, nil
}

// ConfirmThreadGoal is ThreadGoal with a reply mark. See Notification.Reply.
func (c *Client) ConfirmThreadGoal(ctx context.Context, threadID string, mark uint64) (*ThreadGoal, error) {
	return c.threadGoal(ctx, mark, threadID)
}

// SetUserThreadGoal makes objective the thread's active goal on a user's
// behalf. Codex then continues the thread on its own until the goal stops. It
// returns the goal the reply names, or nil when the reply names none. A nonzero
// mark has the next notification carry the success reply; see
// Notification.Reply.
func (c *Client) SetUserThreadGoal(ctx context.Context, threadID, objective string, mark uint64) (*ThreadGoal, error) {
	var result struct {
		Goal *ThreadGoal `json:"goal"`
	}
	if err := c.request(ctx, mark, methodThreadGoalSet, threadGoalSetParams{ThreadID: threadID, Objective: objective, Status: GoalStatusActive, Origin: "user"}, &result); err != nil {
		return nil, err
	}
	return result.Goal, nil
}

// PauseThreadGoal pauses the current goal. Read the goal first: the server
// refuses a thread without one, and pausing a finished goal erases that it
// finished.
func (c *Client) PauseThreadGoal(ctx context.Context, threadID string) error {
	return c.Request(ctx, methodThreadGoalSet, threadGoalSetParams{ThreadID: threadID, Status: GoalStatusPaused, Origin: "automatic"}, nil)
}
