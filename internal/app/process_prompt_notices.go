package app

import (
	"fmt"
	"io"
	"strings"
)

// processPromptParts are the agent guidance and the label link rules one
// process resume could not read. The zero value has nothing to tell: the resume
// passes the snapshots its Agent records.
type processPromptParts struct {
	links    projectLinksLaunch
	guidance agentGuidanceLaunch
}

// promptNotice is the text of a notice together with the failures it quotes.
type promptNotice struct {
	text   string
	causes []error
}

func (n promptNotice) Error() string   { return n.text }
func (n promptNotice) Unwrap() []error { return n.causes }

// processPromptNotices are the lines that name the parts of the system prompt a
// process launch of agent name goes ahead without, in the words and the order
// of a tmux launch. A file of the state directory is named below it only: a
// detached owner sends these lines to its caller.
func processPromptNotices(name string, links projectLinksLaunch, guidance agentGuidanceLaunch) []string {
	// Only what could not be read is told here, not a migration.
	guidance.migrationNotice = ""
	var notices []string
	for _, notice := range []promptNotice{
		{links.notice(name), []error{links.unavailable, links.project.unavailable}},
		{guidance.notice(name), []error{guidance.unavailable}},
	} {
		if notice.text != "" {
			notices = append(notices, detachedReplyText(notice))
		}
	}
	return notices
}

// managedBaseFallbackNotices is the line of a Codex launch that keeps the last
// confirmed managed instructions because it could not read the current ones.
func managedBaseFallbackNotices(settings agentSettingsLaunch) []string {
	if settings.managedBase == nil || !settings.managedBase.Fallback {
		return nil
	}
	return []string{settings.managedBase.Notice()}
}

// writeProcessNotices is best effort: a notice never fails the start it tells of.
func writeProcessNotices(stderr io.Writer, notices []string) {
	for _, notice := range notices {
		fmt.Fprintln(stderr, notice)
	}
}

// processNoticeText is what writeProcessNotices writes. A detached owner marks it
// in its reply, so that the caller too can lose it without undoing the start.
func processNoticeText(notices []string) string {
	var text strings.Builder
	writeProcessNotices(&text, notices)
	return text.String()
}

// unreadablePromptParts looks at the current agent guidance and link rules of a
// Claude resume and keeps only the ones that cannot be read, which the resume
// then goes ahead without, as a tmux resume does. It writes nothing.
func (c *aiCommand) unreadablePromptParts(projectUID string) processPromptParts {
	service := c.sharedGuidance()
	return processPromptParts{
		links:    localProjectLinksLaunch(service.UnreadableProjectLinks(projectUID)),
		guidance: localAgentGuidanceLaunch(service.UnreadableProcessAgentGuidance()),
	}
}
