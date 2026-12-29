// Package antigravity contains Antigravity CLI session and ACP helpers.
package antigravity

import (
	"errors"
	"fmt"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	"github.com/crevissepartners/projmux/internal/integrations/agents"
)

const (
	AgentName = "antigravity"
)

var ErrInvalidResumeID = errors.New("invalid antigravity resume id")

var adapter = agents.ResumeAdapter{
	ErrInvalidResumeID: ErrInvalidResumeID,
	BuildArgv: func(id string) []string {
		return []string{"agy", "--conversation", id}
	},
	ValidateID: func(id string) error {
		if !IsUUIDLike(id) {
			return fmt.Errorf("%w: expected conversation uuid", ErrInvalidResumeID)
		}
		return nil
	},
}

// ResumeArgs returns the structured Antigravity CLI argv for resuming a saved
// conversation. Antigravity's stable external id is the conversation UUID
// surfaced as the hook payload `conversationId`.
func ResumeArgs(resumeID string) ([]string, error) {
	return adapter.ResumeArgs(resumeID)
}

// ResumeCommand renders ResumeArgs as a shell command suitable for tmux
// send-keys. Arguments are shell-quoted because the typed command is still
// interpreted by the pane's shell.
func ResumeCommand(resumeID string) (string, error) {
	return adapter.ResumeCommand(resumeID)
}

// NormalizeResumeID trims and validates an Antigravity conversation id.
func NormalizeResumeID(resumeID string) (string, error) {
	return adapter.NormalizeResumeID(resumeID)
}

// IsUUIDLike reports whether id is a canonical 36-character UUID spelling.
func IsUUIDLike(id string) bool {
	return aiprovider.ValidAntigravityConversationID(id)
}
