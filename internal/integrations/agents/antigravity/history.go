package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"syscall"
	"time"
)

const (
	historyFrameBytes = 16 << 20
	historyBytes      = 16 << 20
	historyExitGrace  = 2 * time.Second
)

// History is one conversation as session/load replays it: raw session/update
// objects in order. Omitted counts older updates left out for size.
type History struct {
	Updates []json.RawMessage
	Omitted int
}

type historyStream struct {
	io.Reader
	io.WriteCloser
}

// ReadHistory loads one conversation in a private agy process, never prompts it,
// and ends the process. The conversation's own Agent may be running.
func ReadHistory(ctx context.Context, cmd *exec.Cmd, session string) (History, error) {
	return readHistory(ctx, cmd, session, historyBytes)
}

func readHistory(ctx context.Context, cmd *exec.Cmd, session string, keep int) (History, error) {
	if !IsUUIDLike(session) {
		return History{}, ErrInvalidResumeID
	}
	// The provider can start helpers, so its whole group is ended with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return History{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return History{}, err
	}
	if err := cmd.Start(); err != nil {
		return History{}, err
	}
	stop := context.AfterFunc(ctx, func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	client := NewACP(historyStream{stdout, stdin}, historyFrameBytes)
	// Only the reader touches these until it ends.
	var out History
	size, loading := 0, true
	reader := make(chan struct{})
	go func() {
		defer close(reader)
		_ = client.Run(func(e ACPEvent) error {
			var p struct {
				SessionID string          `json:"sessionId"`
				Update    json.RawMessage `json:"update"`
			}
			if e.Method != "session/update" || json.Unmarshal(e.Params, &p) != nil || p.SessionID != session || len(p.Update) == 0 || !loading {
				return nil
			}
			out.Updates = append(out.Updates, p.Update)
			for size += len(p.Update); size > keep; out.Omitted++ {
				size -= len(out.Updates[0])
				out.Updates = out.Updates[1:]
			}
			return nil
		})
	}()
	err = client.load(ctx, session, cmd.Dir, func() { loading = false })
	_ = stdin.Close()
	grace := time.AfterFunc(historyExitGrace, func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	<-reader
	_ = cmd.Wait()
	grace.Stop()
	stop()
	if ctx.Err() != nil {
		return History{}, ctx.Err()
	}
	if err != nil {
		return History{}, err
	}
	return out, nil
}

func (c *ACP) load(ctx context.Context, session, dir string, replied func()) error {
	server, err := c.Initialize(ctx, ClientCapabilities{})
	if err != nil {
		return err
	}
	if !server.Capabilities.LoadSession {
		return ErrLoadUnsupported
	}
	err = c.call(ctx, "session/load", map[string]any{"sessionId": session, "cwd": dir, "mcpServers": []any{}}, nil, replied)
	if errors.Is(err, io.ErrClosedPipe) {
		return errors.New("agy ended before the conversation was read")
	}
	return err
}
