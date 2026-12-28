package app

import (
	"errors"
	"fmt"
	"github.com/crevissepartners/projmux/internal/services/agentmessages"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	claudeadapter "github.com/crevissepartners/projmux/internal/integrations/agents/claude"
)

// claudeFrozenFrameProviderVersion is deliberately a single exact version,
// not a version family. A different running Claude must complete the isolated
// qualification canary before this constant can move.
const claudeFrozenFrameProviderVersion = claudeadapter.FrozenFrameProviderVersion

type claudeProviderPostOutcome struct {
	FullFrameWritten bool
	WroteAny         bool
	Reason           string
	Joined           bool
	// Refused names the helper's own check that refused before any write. It
	// is journaled, never sent; a failed fence journals itself and leaves it
	// empty.
	Refused diagnostics.ClaudeHandoffRouteStage
	// Unjudged marks a refusal before any write by a check that judged nothing.
	Unjudged bool
}

func (o claudeProviderPostOutcome) Ambiguous() bool {
	return o.WroteAny && !o.FullFrameWritten
}

type claudeProviderPoster interface {
	Post(string, func() bool) (claudeProviderPostOutcome, error)
}

type claudeProviderUserMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type claudeProviderUserFrame struct {
	Type    string                    `json:"type"`
	Message claudeProviderUserMessage `json:"message"`
}

// buildClaudeProviderPushFrame owns the only permitted post-auth vendor frame.
// Do not add a control, reply, status, or inferred frame to this boundary.
func buildClaudeProviderPushFrame(token, content string) ([]byte, error) {
	return agentmessages.BuildClaudePushFrame(token, content)
}

// Reasons cross the helper/public boundary and are persisted in existing
// receipts. Only closed tokens and canonical numeric frame sizes belong here;
// never attach a marshal, socket, credential, content, or writer error.
func claudeProviderFrameSizeReason(size int) string {
	return fmt.Sprintf("provider-frame-too-large: frameBytes=%d limitBytes=%d", size, claudeProviderFrameMaxBytes)
}

func isClaudeProviderFrameSizeReason(reason string) bool {
	value, ok := strings.CutPrefix(reason, "provider-frame-too-large: frameBytes=")
	if !ok {
		return false
	}
	sizeText, _, ok := strings.Cut(value, " ")
	size, err := strconv.Atoi(sizeText)
	return ok && err == nil && size > claudeProviderFrameMaxBytes && reason == claudeProviderFrameSizeReason(size)
}

func knownClaudeProviderFailureReason(reason string) bool {
	switch reason {
	case "provider-frame-invalid-auth", "provider-frame-invalid-content", "provider-frame-build-failed",
		"provider-prewrite-refused", "provider-write-zero":
		return true
	default:
		return isClaudeProviderFrameSizeReason(reason)
	}
}

// writeClaudeProviderPushFrame makes exactly one write. Retrying a partial
// provider write could duplicate a model-visible message and is forbidden.
func writeClaudeProviderPushFrame(writer io.Writer, frame []byte) claudeProviderPostOutcome {
	n, err := writer.Write(frame)
	if n < 0 || n > len(frame) {
		return claudeProviderPostOutcome{WroteAny: true, Reason: "provider-handoff-outcome-unknown"}
	}
	if n == 0 {
		return claudeProviderPostOutcome{Reason: "provider-write-zero"}
	}
	if n < len(frame) {
		return claudeProviderPostOutcome{WroteAny: true, Reason: "provider-write-partial"}
	}
	if err != nil {
		return claudeProviderPostOutcome{WroteAny: true, Reason: "provider-handoff-outcome-unknown"}
	}
	return claudeProviderPostOutcome{FullFrameWritten: true, WroteAny: true}
}

type liveClaudeProviderPoster struct {
	socket         string
	token          string
	socketIdentity claudeSocketIdentity
	process        coremetadata.ProcessIdentity
	current        func() bool
}

func (p *liveClaudeProviderPoster) Post(content string, fence func() bool) (claudeProviderPostOutcome, error) {
	var stage diagnostics.ClaudeHandoffRouteStage
	current := func() bool {
		if p.current == nil || !p.current() {
			stage = diagnostics.ClaudeHandoffStageTargetNotCurrent
			return false
		}
		return fence == nil || fence()
	}
	refuse := func() (claudeProviderPostOutcome, error) {
		return claudeProviderPostOutcome{Reason: "provider-prewrite-refused", Refused: stage}, errors.New("claude provider push refused")
	}
	frame, err := buildClaudeProviderPushFrame(p.token, content)
	if err != nil {
		return claudeProviderPostOutcome{Reason: err.Error()}, err
	}
	if !current() {
		return refuse()
	}
	identity, err := claudeadapter.InspectSocket(p.socket)
	if err != nil || identity != p.socketIdentity {
		stage = diagnostics.ClaudeHandoffStageProviderSocketStale
		return refuse()
	}
	connection, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: p.socket, Net: "unix"})
	if err != nil {
		stage = diagnostics.ClaudeHandoffStageProviderDialRefused
		return refuse()
	}
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(2 * time.Second))
	peer, err := claudeadapter.PeerProcess(connection)
	if err != nil || peer != p.process {
		stage = diagnostics.ClaudeHandoffStageProviderPeerMismatch
		return refuse()
	}
	if !current() {
		return refuse()
	}
	identity, err = claudeadapter.InspectSocket(p.socket)
	if err != nil || identity != p.socketIdentity {
		stage = diagnostics.ClaudeHandoffStageProviderSocketStale
		return refuse()
	}
	if !current() {
		return refuse()
	}
	outcome := writeClaudeProviderPushFrame(connection, frame)
	if !outcome.FullFrameWritten {
		return outcome, errors.New("claude provider push failed")
	}
	return outcome, nil
}
