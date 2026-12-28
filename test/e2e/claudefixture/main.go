// Command claudefixture is an offline Claude process-shape fixture used only by
// the deterministic heterogeneous-dialogue E2E. It owns a private Unix socket,
// registers through the official SessionStart hook, accepts the documented auth
// line plus exactly one frozen user frame, and answers it with the public reply
// command. It has no model, tool, plugin, MCP, connector or credential.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

const sessionID = "fixture-claude-session"

// providerAuthFrame is the auth line the producer writes before its one user
// frame.
type providerAuthFrame struct {
	Type  string `json:"type"`
	Token string `json:"token"`
}

type providerFrame struct {
	Type    string `json:"type"`
	Message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"message"`
}

// coordinationContent is the frame content L20 receives. Source is a map on
// purpose: an Agent frame names {agentUID, provider} and an operator-input
// frame names {kind, client}.
type coordinationContent struct {
	Kind string `json:"kind"`
	// SchemaVersion has to be declared even though the fixture does not read
	// it: decodeExact rejects unknown fields on purpose, so every key the
	// producer emits must appear here or the frame stops decoding.
	SchemaVersion   int               `json:"schemaVersion"`
	Authority       string            `json:"authority"`
	MessageRef      string            `json:"messageRef"`
	ConversationRef string            `json:"conversationRef"`
	ReplyTo         string            `json:"replyTo,omitempty"`
	Source          map[string]string `json:"source"`
	Target          map[string]string `json:"target"`
	Payload         string            `json:"payload"`
	SourceNotice    string            `json:"sourceNotice"`
	ReplyAction     string            `json:"replyAction"`
}

func main() {
	if err := run(); err != nil {
		if root, _, openErr := fixturePaths(); openErr == nil {
			_ = atomicWrite(root, "fixture-error", []byte(err.Error()+"\n"))
			_ = root.Close()
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// fixturePaths confines every artifact to the existing E2E-owned directory.
// The executable is supplied by the local test harness, never model input.
func fixturePaths() (*os.Root, string, error) {
	statePath, binary := os.Getenv("PROJMUX_FAKE_CLAUDE_STATE"), os.Getenv("PROJMUX_FAKE_CLAUDE_BIN")
	if !filepath.IsAbs(statePath) || filepath.Clean(statePath) != statePath || !filepath.IsAbs(binary) || filepath.Clean(binary) != binary {
		return nil, "", errors.New("fake Claude requires absolute owned state and product binary")
	}
	info, err := os.Lstat(statePath) // #nosec G703 -- read-only validation before os.OpenRoot confinement.
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return nil, "", errors.New("fake Claude state is not a private directory")
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int64(owner.Uid) != int64(os.Getuid()) {
		return nil, "", errors.New("fake Claude state owner differs")
	}
	info, err = os.Lstat(binary) // #nosec G703 -- read-only validation of the harness-selected executable.
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 || info.Mode().Perm()&0o022 != 0 {
		return nil, "", errors.New("fake Claude product binary is not a fixed executable")
	}
	root, err := os.OpenRoot(statePath)
	return root, binary, err
}

func run() error {
	root, binary, err := fixturePaths()
	if err != nil {
		return err
	}
	defer root.Close()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	socketPath := filepath.Join(root.Name(), "provider.sock")
	// A stale file must not be reused or silently removed.
	if _, err := root.Lstat("provider.sock"); !errors.Is(err, os.ErrNotExist) {
		return errors.New("fixture provider socket already exists")
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socketPath, Net: "unix"})
	if err != nil {
		return err
	}
	listener.SetUnlinkOnClose(false)
	// Cancellation must unblock an accept before any message arrives.
	// The fixture owns this listener; no shared process or socket is signaled.
	go func() { <-ctx.Done(); _ = listener.Close() }()
	defer func() { _ = listener.Close(); _ = root.Remove("provider.sock") }()
	if err := root.Chmod("provider.sock", 0o600); err != nil {
		return err
	}
	tokenBytes := make([]byte, 24)
	if _, err := rand.Read(tokenBytes); err != nil {
		return errors.New("fixture token unavailable")
	}
	token := hex.EncodeToString(tokenBytes)
	environment := append(os.Environ(), "CLAUDE_CODE_MESSAGING_SOCKET="+socketPath, "CLAUDE_CODE_MESSAGING_TOKEN="+token)
	if err := registerSession(ctx, binary, environment); err != nil {
		return fmt.Errorf("registration hook: %w", err)
	}
	if err := atomicWrite(root, "registration-ready", []byte("ready\n")); err != nil {
		return err
	}

	message, err := receiveFrame(listener, token)
	if err != nil {
		return fmt.Errorf("coordination push: %w", err)
	}
	var content coordinationContent
	if decodeExact([]byte(message.Message.Content), &content) != nil || content.Kind != "projmux-coordination" ||
		content.Authority != "untrusted-coordination-only" || content.MessageRef == "" || content.ConversationRef == "" {
		return errors.New("invalid untrusted coordination content")
	}
	frameBytes, _ := json.Marshal(content)
	if err := atomicWrite(root, "frame.json", append(frameBytes, '\n')); err != nil {
		return err
	}
	if err := runExplicitReply(ctx, binary, environment, content, "HETEROGENEOUS_REPLY:"+content.MessageRef); err != nil {
		return fmt.Errorf("explicit reply: %w", err)
	}

	if err := atomicWrite(root, "round-trip-complete", []byte("ready\n")); err != nil {
		return err
	}
	<-ctx.Done()
	return nil
}

func receiveFrame(listener *net.UnixListener, token string) (providerFrame, error) {
	connection, err := listener.AcceptUnix()
	if err != nil {
		return providerFrame{}, err
	}
	defer connection.Close()
	reader := bufio.NewReader(io.LimitReader(connection, 16<<10))
	var auth providerAuthFrame
	authLine, err := reader.ReadBytes('\n')
	if err != nil || decodeExact(authLine, &auth) != nil || auth.Type != "auth" || auth.Token != token {
		return providerFrame{}, errors.New("invalid auth line")
	}
	messageLine, err := reader.ReadBytes('\n')
	var message providerFrame
	if err != nil || decodeExact(messageLine, &message) != nil || message.Type != "user" ||
		message.Message.Role != "user" || message.Message.Content == "" {
		return providerFrame{}, errors.New("invalid frozen user frame")
	}
	if trailing, err := reader.ReadByte(); err != io.EOF || trailing != 0 {
		return providerFrame{}, errors.New("unexpected provider frame")
	}
	return message, nil
}

func decodeExact(data []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON value")
	}
	return nil
}

func registerSession(ctx context.Context, binary string, environment []string) error {
	input, err := json.Marshal(map[string]any{"hook_event_name": "SessionStart", "session_id": sessionID})
	if err != nil {
		return err
	}
	// #nosec G204 G702 -- harness-owned executable validated by fixturePaths;
	// fixed internal command, with no shell.
	command := exec.CommandContext(ctx, binary, "internal", "claude-endpoint-register")
	command.Env, command.Stdin, command.Stdout, command.Stderr = environment, bytes.NewReader(input), io.Discard, io.Discard
	return command.Run()
}

// runExplicitReply answers content the way its replyAction asks: the public
// reply command, run by a descendant of this provider process.
func runExplicitReply(ctx context.Context, binary string, environment []string, content coordinationContent, payload string) error {
	if content.Source["agentUID"] == "" || content.Target["agentUID"] == "" || content.MessageRef == "" {
		return errors.New("fixture reply context missing")
	}
	var cleanEnvironment []string
	for _, value := range environment {
		if !strings.HasPrefix(value, "CLAUDE_CODE_MESSAGING_SOCKET=") && !strings.HasPrefix(value, "CLAUDE_CODE_MESSAGING_TOKEN=") {
			cleanEnvironment = append(cleanEnvironment, value)
		}
	}
	// #nosec G204 G702 -- harness-pinned product binary and the fixed public
	// reply argv; the refs come from the frame this fixture just validated.
	reply := exec.CommandContext(ctx, binary, "agent", "message", "send", "uid:"+content.Source["agentUID"],
		"--source", "uid:"+content.Target["agentUID"], "--reply-to", content.MessageRef, "--", payload)
	reply.Env = cleanEnvironment
	// Output() returns the collected stdout together with the *exec.ExitError,
	// so the receipt is available on the failure path.
	receipt, err := reply.Output()
	if err == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return err
	}
	// The reply's source is a Codex Agent, and a Codex coordination reply
	// reports its native turn push outcome. This offline fixture has no Codex
	// app-server, so the push cannot land and the command exits nonzero after
	// printing the terminal receipt. Read the receipt instead of the exit code;
	// anything that is not a terminal Codex push failure for a freshly minted
	// reply ref stays fatal here.
	if receiptErr := checkCodexPushFailureReceipt(receipt, content.MessageRef); receiptErr != nil {
		return fmt.Errorf("%w; stderr: %s", receiptErr, bytes.TrimSpace(exitErr.Stderr))
	}
	return nil
}

// codexPushFailureReasons are the terminal reasons `agent message send` reports
// when a Codex native turn push wrote no turn or its outcome cannot be known.
var codexPushFailureReasons = map[string]bool{
	"codex-native-control-unconfigured": true,
	"codex-native-binding-unavailable":  true,
	"codex-turn-push-refused":           true,
	"codex-turn-push-outcome-unknown":   true,
}

// replyReceiptRef is the shape of the fresh coordination ref the broker mints
// for an explicit reply. The fixture passes no --message-ref, so the ref is
// proved by shape and by being distinct from the ref it replies to.
var replyReceiptRef = regexp.MustCompile(`^message-[0-9a-f]{36}$`)

// checkCodexPushFailureReceipt accepts a nonzero explicit reply only when its
// stdout is exactly one four-field receipt line proving a terminal Codex push
// failure. An empty receipt, a different ref, or a non-Codex reason is fatal.
func checkCodexPushFailureReceipt(receipt []byte, originalRef string) error {
	text := string(receipt)
	if !strings.HasSuffix(text, "\n") || strings.Count(text, "\n") != 1 {
		return fmt.Errorf("fixture reply receipt is not one terminated line: %q", text)
	}
	fields := strings.Split(strings.TrimSuffix(text, "\n"), "\t")
	if len(fields) != 4 {
		return fmt.Errorf("fixture reply receipt has %d fields, want 4: %q", len(fields), text)
	}
	if !replyReceiptRef.MatchString(fields[0]) || fields[0] == originalRef {
		return fmt.Errorf("fixture reply receipt ref is not a fresh reply ref: %q", text)
	}
	if fields[1] != "failed" || !codexPushFailureReasons[fields[2]] {
		return fmt.Errorf("fixture reply receipt is not a terminal Codex push failure: %q", text)
	}
	return nil
}

func atomicWrite(root *os.Root, name string, data []byte) error {
	temporary := name + ".tmp"
	file, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		return err
	}
	return root.Rename(temporary, name)
}
