package codexappserver

import (
	"context"
	"encoding/json"
	"fmt"
)

const methodThreadBackgroundTerminalsList = "thread/backgroundTerminals/list"

// BackgroundTerminalCount counts the commands a loaded thread still has running
// in the background. Only the number is read, never a command. A build without
// the method refuses it, which is an error here, never a zero.
func (c *Client) BackgroundTerminalCount(ctx context.Context, threadID string) (int, error) {
	params := struct {
		ThreadID string `json:"threadId"`
	}{threadID}
	var result struct {
		Data       *[]json.RawMessage `json:"data"`
		NextCursor *string            `json:"nextCursor"`
	}
	if err := c.Request(ctx, methodThreadBackgroundTerminalsList, params, &result); err != nil {
		return 0, err
	}
	if result.Data == nil {
		return 0, fmt.Errorf("%w: thread/backgroundTerminals/list returned no list", ErrProtocol)
	}
	count := len(*result.Data)
	if result.NextCursor != nil {
		count++
	}
	return count, nil
}

// ThreadPermissions returns the sandbox and approval policy the last
// thread/start or thread/resume answer named, each in CanonicalSetting form.
func (c *Client) ThreadPermissions() (sandbox, approval string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sandbox, c.approval
}

func (c *Client) rememberThreadPermissions(result threadResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sandbox, c.approval = CanonicalSetting(result.Sandbox), CanonicalSetting(result.ApprovalPolicy)
}

// CanonicalSetting spells a thread setting of the wire in one form, so that two
// answers naming the same value compare equal. Empty means none or unreadable.
func CanonicalSetting(raw json.RawMessage) string {
	var value any
	if json.Unmarshal(raw, &value) != nil || value == nil {
		return ""
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}
