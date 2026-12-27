package codexappserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const methodThreadBackgroundTerminalsList = "thread/backgroundTerminals/list"

// AllLoadedThreadIDs is ListLoadedThreadIDs for a caller that must not miss one:
// it reads every page. An answer without a list, a cursor that repeats, and more
// than limit threads are errors, so a partial list is never returned.
func (c *Client) AllLoadedThreadIDs(ctx context.Context, limit int) ([]string, error) {
	var (
		loaded []string
		params threadLoadedListParams
	)
	seen, listed := map[string]bool{}, map[string]bool{}
	// Each page names a new cursor, so limit also bounds the pages read.
	for range limit + 1 {
		var result threadLoadedListResult
		if err := c.Request(ctx, methodThreadLoadedList, params, &result); err != nil {
			return nil, err
		}
		if result.Data == nil {
			return nil, fmt.Errorf("%w: thread/loaded/list returned no list", ErrProtocol)
		}
		for _, id := range result.Data {
			if strings.TrimSpace(id) == "" {
				return nil, fmt.Errorf("%w: thread/loaded/list returned a blank thread id", ErrProtocol)
			}
			if listed[id] {
				return nil, fmt.Errorf("%w: thread/loaded/list returned a duplicate thread id", ErrProtocol)
			}
			listed[id] = true
			loaded = append(loaded, id)
		}
		if len(loaded) > limit {
			break
		}
		if result.NextCursor == nil {
			return loaded, nil
		}
		cursor := *result.NextCursor
		if cursor == "" || seen[cursor] {
			return nil, fmt.Errorf("%w: thread/loaded/list pagination does not advance", ErrProtocol)
		}
		seen[cursor], params.Cursor = true, &cursor
	}
	return nil, fmt.Errorf("%w: thread/loaded/list names too many threads", ErrProtocol)
}

// IdleThreadGoal is ThreadGoal for a caller that must not take a missing answer
// for no goal: only an explicit null is none.
func (c *Client) IdleThreadGoal(ctx context.Context, threadID string) (*ThreadGoal, error) {
	params := struct {
		ThreadID string `json:"threadId"`
	}{threadID}
	var result struct {
		Goal json.RawMessage `json:"goal"`
	}
	if err := c.Request(ctx, methodThreadGoalGet, params, &result); err != nil {
		return nil, err
	}
	var goal *ThreadGoal
	if len(result.Goal) == 0 || json.Unmarshal(result.Goal, &goal) != nil || goal != nil && goal.Status == "" {
		return nil, fmt.Errorf("%w: thread/goal/get returned no readable goal", ErrProtocol)
	}
	return goal, nil
}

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

// ThreadRollout returns the file a thread/start or thread/resume answer named as
// the thread's rollout, empty when none did. The app-server writes it with the
// thread's first turn, and a thread cannot be resumed without it.
func (c *Client) ThreadRollout() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rollout
}

func (c *Client) rememberThreadPermissions(result threadResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sandbox, c.approval = CanonicalSetting(result.Sandbox), CanonicalSetting(result.ApprovalPolicy)
	if result.Thread.Path != "" {
		c.rollout = result.Thread.Path
	}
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
