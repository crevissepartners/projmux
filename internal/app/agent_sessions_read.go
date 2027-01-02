package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/services/agentsessions"
)

// runSessionsRead is `agent sessions read`: one past conversation of a process
// or tmux Antigravity Agent, replayed by its provider. It sends no prompt.
func (c *agentCommand) runSessionsRead(args []string, stdout, stderr io.Writer) error {
	const spelling = "agent sessions read"
	fs := flag.NewFlagSet(spelling, flag.ContinueOnError)
	fs.SetOutput(stderr)
	setRouteUsage(fs)
	flags := resourceQueryFlags{kind: coremetadata.KindAgent}
	flags.register(fs)
	var output, session string
	fs.StringVar(&session, "session", "", "conversation ID from agent sessions list (default: the current one)")
	fs.StringVar(&output, "output", "", "result projection: json")
	fs.StringVar(&output, "o", "", "result projection: json (alias of --output)")
	positionals, err := parseWithPositionals(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return flagParseError(err)
	}
	if len(positionals) != 1 {
		return usageError(spelling + " requires <agent-ref>")
	}
	if output != "" && output != "json" {
		return usageError(fmt.Sprintf("%s: unsupported output %q; want json", spelling, output))
	}
	flags.addPositionalRef(positionals[0])
	query, err := flags.query()
	if err != nil {
		return MapMetadataError(err)
	}
	service := agentsessions.Service{LoadRegistry: c.loadRegistry, StateDir: func() (string, error) {
		if c.store == nil || c.store.stateDir == nil {
			return "", errors.New("the projmux state directory is not configured")
		}
		return c.store.stateDir()
	}}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	read, err := service.ReadConversation(ctx, query, session, func(workspace coremetadata.AgentWorkspace) (*exec.Cmd, error) {
		ai, ok := c.ai.(*aiCommand)
		if !ok {
			return nil, errors.New("the Antigravity launcher is not configured")
		}
		command, err := ai.PlanProcessACPCommand(aiModeAntigravity, workspace)
		if err != nil {
			return nil, err
		}
		return command.Exec(), nil
	})
	if err != nil {
		return MapMetadataError(err)
	}
	if output == "json" {
		encoder := json.NewEncoder(stdout)
		encoder.SetEscapeHTML(false)
		return encoder.Encode(read)
	}
	return writeConversation(stdout, read)
}

// writeConversation prints messages and tool titles. Thoughts and tool contents
// are in the JSON projection.
func writeConversation(out io.Writer, read agentsessions.Conversation) error {
	var text strings.Builder
	if read.Omitted > 0 {
		fmt.Fprintf(&text, "(%d older updates omitted)\n", read.Omitted)
	}
	last := ""
	for _, raw := range read.Updates {
		var u struct {
			SessionUpdate, Title, Status string
			Content                      json.RawMessage
		}
		if json.Unmarshal(raw, &u) != nil {
			continue
		}
		speaker := map[string]string{"user_message_chunk": "user", "agent_message_chunk": "agent", "tool_call": "tool"}[u.SessionUpdate]
		var content struct{ Text string }
		if speaker == "" {
			continue
		}
		if speaker == "tool" {
			content.Text = strings.TrimSpace(u.Title + " " + u.Status)
		} else if json.Unmarshal(u.Content, &content) != nil || content.Text == "" {
			continue
		}
		if speaker != last || speaker != "agent" {
			fmt.Fprintf(&text, "\n[%s]\n", speaker)
		}
		last = speaker
		text.WriteString(strings.TrimRight(content.Text, "\n") + "\n")
	}
	if text.Len() == 0 {
		text.WriteString("the conversation is empty\n")
	}
	_, err := io.WriteString(out, strings.TrimPrefix(text.String(), "\n"))
	return err
}
