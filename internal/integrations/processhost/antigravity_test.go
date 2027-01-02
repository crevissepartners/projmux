package processhost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const agyID = "c84550c9-db50-4a19-9f52-83fa90c61670"

// Take longer than the normal one-second deadline, either by reading
// steadily or by pausing after the first chunk.
type slowImageReader struct {
	read     int
	pause    bool
	duplex   bool
	initial  bool
	original int
}

func (r *slowImageReader) Read(buf []byte) (int, error) {
	n, err := os.Stdin.Read(buf[:min(len(buf), 8192)])
	if r.initial || r.duplex && r.original != 0 {
		r.read += n
		if r.read >= 64<<10 && r.read-n < 64<<10 {
			// Complete the primary prompt while the steer is still being written.
			out := json.NewEncoder(os.Stdout)
			if r.duplex {
				_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "fixture/unknown", "id": 91})
				for {
					if _, err := os.Stat("resume-read"); err == nil {
						break
					}
					time.Sleep(time.Millisecond)
				}
				_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": r.original, "result": map[string]string{"stopReason": "end_turn"}})
			}
			for i := range 8 {
				if r.initial && i == 1 {
					emitTestPermission(out, 92)
				}
				update := map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": strings.Repeat("x", 64<<10)}}
				_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": agyID, "update": update}})
			}
			if os.Getenv("AGY_IMAGE_BREAK") == "1" {
				os.Exit(56)
			}
		}
	} else if r.pause {
		r.read += n
		if r.read >= 64<<10 && r.read-n < 64<<10 {
			// The first chunk may have been accepted by the pipe alone.
			if marker := os.Getenv("AGY_IMAGE_READING"); marker != "" {
				if err := os.WriteFile(marker, nil, 0600); err != nil {
					os.Exit(53)
				}
			}
			time.Sleep(1500 * time.Millisecond)
		}
	} else if n > 0 {
		time.Sleep(time.Duration(n) * time.Microsecond)
	}
	return n, err
}

func agyFixture() {
	mode := os.Getenv("PROCESSHOST_AGY")
	in := bufio.NewScanner(os.Stdin)
	imageReader := &slowImageReader{initial: os.Getenv("AGY_IMAGE_INITIAL") == "1", pause: os.Getenv("AGY_IMAGE_PAUSE") == "1", duplex: os.Getenv("AGY_IMAGE_DUPLEX") == "1"}
	if mode == "image" {
		in = bufio.NewScanner(imageReader)
	}
	in.Buffer(nil, 2<<20)
	out := json.NewEncoder(os.Stdout)
	for in.Scan() {
		var f struct {
			ID     int
			Method string
			Params struct {
				SessionID string
				Cwd       string
			}
		}
		if json.Unmarshal(in.Bytes(), &f) != nil {
			os.Exit(21)
		}
		reply := map[string]any{"jsonrpc": "2.0", "id": f.ID}
		if mode == "overflow" && (f.Method == "session/new" || f.Method == "session/load") {
			f.Method = "fixture/overflow"
		}
		switch f.Method {
		case "session/prompt":
			if mode == "image" {
				var body struct {
					Params struct {
						Prompt []struct {
							Type, Text, MimeType string
							Data                 []byte
						}
					}
				}
				if json.Unmarshal(in.Bytes(), &body) != nil {
					os.Exit(51)
				}
				blocks := body.Params.Prompt
				if imageReader.duplex && imageReader.original == 0 {
					imageReader.original = f.ID
					continue
				}
				want := "profile\n\nlook"
				if imageReader.duplex {
					want = "look"
				}
				if len(blocks) != 2 || blocks[0].Text != want || blocks[1].Type != "image" || blocks[1].MimeType != "image/gif" || len(blocks[1].Data) != imageSize() {
					os.Exit(52)
				}
				if imageReader.duplex {
					var resp struct {
						ID    int
						Error struct{ Code int }
					}
					if !in.Scan() || json.Unmarshal(in.Bytes(), &resp) != nil || resp.ID != 91 || resp.Error.Code != -32601 {
						os.Exit(54)
					}
				}
				if imageReader.initial {
					var response struct {
						ID     int
						Result struct{ Outcome struct{ OptionID string } }
					}
					if !in.Scan() || json.Unmarshal(in.Bytes(), &response) != nil || response.ID != 92 || response.Result.Outcome.OptionID != "deny" {
						os.Exit(55)
					}
				}
				reply["result"] = map[string]string{"stopReason": "end_turn"}
				break
			}
			var prompt struct {
				Params struct{ Prompt []struct{ Text string } }
			}
			if json.Unmarshal(in.Bytes(), &prompt) != nil || len(prompt.Params.Prompt) != 1 {
				os.Exit(27)
			}
			text := prompt.Params.Prompt[0].Text
			if text == "profile\n\nhold" || text == "append" {
				continue
			}
			if text == "duplex-text" || text == "duplex-interrupt" || text == "duplex-answer" {
				duplexFixture(in, out, text, f.ID)
				continue
			}
			if text == "burst" {
				permissionBurstFixture(in, out, f.ID)
				continue
			}
			if text == "primary-first" || text == "steer-first" {
				steerPermissionFixture(in, out, text, f.ID)
				continue
			}
			if text == "permission" || text == "oversize" || text == "duplicate" || text == "abandon" || text == "broken-input" {
				permissionFixture(in, out, text, f.ID)
				continue
			}
			if text == "foreign-update" || text == "subagent" {
				_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "01234567-89ab-4def-8123-456789abcdef", "update": map[string]string{"sessionUpdate": "agent_message_chunk"}}})
				if text == "foreign-update" {
					continue
				}
			}
			if text == "profile\n\nrefuse" {
				reply["error"] = map[string]any{"code": -32000, "message": "private"}
			} else if text == "profile\n\ndecline" {
				reply["result"] = map[string]string{"stopReason": "refusal"}
			} else {
				reply["result"] = map[string]string{"stopReason": "end_turn", "echo": text}
			}
		case "fixture/partialExit":
			_, _ = os.Stdout.WriteString(`{"jsonrpc":`)
			os.Exit(7)
		case "fixture/overflow":
			// Keep the reply writer in the first frame until the queue fills.
			for i := range 6 {
				id := strings.Repeat("x", 256<<10) + string(rune('a'+i))
				_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "fixture/unknown", "id": id})
			}
			time.Sleep(time.Hour)
		case "fixture/dropOutput":
			_ = os.Stdout.Close()
			continue
		case "initialize":
			if mode == "stall" {
				time.Sleep(time.Hour)
			}
			reply["result"] = map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"loadSession": true, "promptCapabilities": map[string]bool{"image": mode == "image"}}}
		case "session/new":
			if mode == "new" {
				if os.Getenv("AGY_CANCEL_UNOWNED") == "1" {
					_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/request_permission"})
					_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/request_permission", "id": "unowned", "params": map[string]string{"sessionId": "other"}})
					var cancelled struct {
						ID     string
						Result struct {
							Outcome struct{ Outcome, OptionID string }
						}
					}
					if !in.Scan() || json.Unmarshal(in.Bytes(), &cancelled) != nil || cancelled.ID != "unowned" || cancelled.Result.Outcome.Outcome != "cancelled" || cancelled.Result.Outcome.OptionID != "" {
						os.Exit(57)
					}
				}
				_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "fixture/unknown", "id": 97})
				var response struct {
					ID    int
					Error struct{ Code int }
				}
				if !in.Scan() || json.Unmarshal(in.Bytes(), &response) != nil || response.ID != 97 || response.Error.Code != -32601 {
					os.Exit(26)
				}
			}
			if (mode != "image" && mode != "new" && mode != "disconnect") || f.Params.Cwd == "" {
				os.Exit(22)
			}
			reply["result"] = map[string]string{"sessionId": agyID}
		case "session/load":
			if f.Params.SessionID != agyID || mode == "new" {
				os.Exit(23)
			}
			if mode == "refuse" {
				reply["error"] = map[string]any{"code": -32002, "message": "not found"}
			} else {
				_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": agyID, "update": map[string]string{"sessionUpdate": "user_message_chunk"}}})
				if mode == "load" {
					image := make([]byte, 1<<20)
					copy(image, "GIF89a")
					content := map[string]any{"type": "image", "mimeType": "image/gif", "data": image}
					update := map[string]any{"sessionUpdate": "user_message_chunk", "content": content}
					_ = out.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": agyID, "update": update}})
				}
				reply["result"] = struct{}{}
			}
		default:
			os.Exit(24)
		}
		if out.Encode(reply) != nil {
			os.Exit(25)
		}
		if mode == "disconnect" && f.Method == "session/new" {
			return
		}
	}
}

func agyLaunch(t *testing.T, mode string) Launch {
	t.Helper()
	dir := t.TempDir()
	cmd := AntigravityCommand(os.Args[0], dir, []string{"HOME=" + dir, "TMUX_PANE=%9", "CODEX_THREAD_ID=foreign", "CLAUDECODE=1"})
	if !slices.Equal(cmd.Env, []string{"HOME=" + dir}) || !slices.Equal(cmd.Args, []string{"acp"}) {
		t.Fatal("unexpected command or inherited environment")
	}
	cmd.Env = append(cmd.Env, "PROCESSHOST_AGY="+mode, "GORACE=atexit_sleep_ms=0")
	b := binding()
	b.Generation, b.Operation = "gen-"+mode, "op-"+mode
	return Launch{Command: cmd, Binding: b}
}

func TestAntigravityLifecycle(t *testing.T) {
	h := testHost(t, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cfg := AntigravityConfig{}
	var record SessionRecord
	for _, mode := range []string{"new", "load", "restart"} {
		launch := agyLaunch(t, mode)
		b := launch.Binding
		var p *AntigravityHandle
		var err error
		if mode == "new" {
			p, err = h.StartAntigravity(ctx, launch, cfg)
		} else {
			p, err = h.ResumeAntigravity(ctx, launch, cfg, record)
		}
		if err != nil {
			t.Fatal(mode, err)
		}
		defer p.Stop(b)
		events, s, err := p.Events(b, 0)
		if err != nil || s.State != "ready" || s.Session != agyID || s.Provider != "antigravity" || s.Turn != "" || s.PID <= 0 || len(events) != 1 || events[0].Kind != "ready" {
			t.Fatalf("%s ready: %+v %v events=%v", mode, s, err, events)
		}
		if mode != "new" && (s.Resume == nil || s.Resume.Binding != record.Binding || s.Connection == record.Connection) {
			t.Fatalf("bad resume: %+v", s)
		}
		record = RecordSession("antigravity", s)
		if _, err := h.ResumeAntigravity(ctx, launch, cfg, record); !errors.Is(err, ErrResumeRefused) {
			t.Fatal("accepted same generation", err)
		}
		if err := p.Stop(binding()); !errors.Is(err, ErrStale) {
			t.Fatal(err)
		}
		if err := p.Stop(b); err != nil {
			t.Fatal(err)
		}
		end, err := p.Wait(ctx, b)
		if err != nil || end.State != "exited" || end.Exit == nil || end.Failure != "" || !end.ownerStopped {
			t.Fatalf("stop: %+v %v", end, err)
		}
	}
	launch := agyLaunch(t, "refuse")
	p, err := h.ResumeAntigravity(ctx, launch, cfg, record)
	if !errors.Is(err, ErrResumeRefused) || p == nil {
		t.Fatal(err)
	}
	s, err := p.Wait(ctx, launch.Binding)
	if err != nil || s.Session != "" || s.Exit == nil || s.Failure != "agy ACP error -32002" {
		t.Fatalf("refused: %+v %v", s, err)
	}
}

func TestAntigravityStartupFailure(t *testing.T) {
	for _, mode := range []string{"stall", "new"} {
		t.Run(mode, func(t *testing.T) {
			h := testHost(t, func(tx *Transactions, l *Limits) {
				if mode == "stall" {
					l.Startup = time.Second
				}
				tx.Commit = func(context.Context, Binding, string) error { return ErrStale }
			})
			launch := agyLaunch(t, mode)
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			defer cancel()
			p, err := h.StartAntigravity(ctx, launch, AntigravityConfig{})
			want := ErrStale
			if mode == "stall" {
				want = context.DeadlineExceeded
			}
			if !errors.Is(err, want) || p == nil {
				t.Fatal(err)
			}
			s, err := p.Wait(ctx, launch.Binding)
			if err != nil || s.Session != "" || s.Exit == nil || s.Failure == "" {
				t.Fatalf("failed startup: %+v %v", s, err)
			}
		})
	}
}

func TestAntigravityDisconnectDuringCommit(t *testing.T) {
	var child *Handle
	h := testHost(t, func(tx *Transactions, l *Limits) {
		tx.Commit = func(ctx context.Context, b Binding, id string) error {
			select {
			case <-child.adapter.(*agyAdapter).client.Done():
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	})
	launch := agyLaunch(t, "disconnect")
	launch.Spawned = &SpawnCallback{Publish: func(_ context.Context, p *Handle) error { child = p; return nil }}
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	p, err := h.StartAntigravity(ctx, launch, AntigravityConfig{})
	if !errors.Is(err, ErrClosed) || p == nil {
		t.Fatalf("expected closed, got %v", err)
	}
	s, err := p.Wait(ctx, launch.Binding)
	if err != nil || s.Session != "" || s.Exit == nil {
		t.Fatalf("disconnected: %+v %v", s, err)
	}
}

func TestAntigravityLostOutput(t *testing.T) {
	h := testHost(t, nil)
	launch := agyLaunch(t, "new")
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	var child *Handle
	launch.Spawned = &SpawnCallback{Publish: func(_ context.Context, p *Handle) error { child = p; return nil }}
	p, err := h.StartAntigravity(ctx, launch, AntigravityConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop(launch.Binding)
	if err := child.adapter.(*agyAdapter).client.Notify(ctx, "fixture/dropOutput", struct{}{}); err != nil {
		t.Fatal(err)
	}
	s, err := p.Wait(ctx, launch.Binding)
	if err != nil || s.Exit == nil || s.Failure != "agy ACP connection lost" || s.ownerStopped {
		t.Fatalf("lost output: %+v %v", s, err)
	}
}

func TestAntigravityNoRollbackProofWithoutHandle(t *testing.T) {
	h := testHost(t, nil)
	launch := agyLaunch(t, "new")
	launch.Command.Args = append(launch.Command.Args, "--unexpected")
	p, err := h.StartAntigravity(t.Context(), launch, AntigravityConfig{})
	if err == nil || p != nil || p.SupervisorNotStarted(launch.Binding) || p.ProviderStartRejected(launch.Binding) {
		t.Fatal("invalid launch established rollback authority")
	}
}

func TestAntigravityGuidanceAfterRefusal(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	launch := agyLaunch(t, "new")
	b := launch.Binding
	h, err := testHost(t, nil).StartAntigravity(ctx, launch, AntigravityConfig{Instructions: "profile"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Stop(b); _, _ = h.Wait(ctx, b) }()
	a := Authority{Binding: b, Session: agyID, Connection: b.Operation}
	for _, item := range []struct{ prompt, want string }{{"refuse", ""}, {"decline", ""}, {"retry", "profile\n\nretry"}, {"next", "next"}} {
		if err := h.Turn(ctx, a, item.prompt, item.prompt); err != nil {
			t.Fatal(err)
		}
		for {
			changed, err := h.Changed(b)
			if err != nil {
				t.Fatal(err)
			}
			events, s, err := h.Events(b, 0)
			if err != nil || s.State != "ready" {
				t.Fatal(s, err)
			}
			if s.Turn == "" {
				last := events[len(events)-1]
				var result struct {
					Echo       string
					StopReason string
					Error      struct {
						Code    int
						Message string
					}
				}
				if last.Kind != "turn-result" || last.Turn != item.prompt || json.Unmarshal(last.Raw, &result) != nil || result.Echo != item.want || result.Error.Message != "" || (item.prompt == "decline" && result.StopReason != "refusal") || (item.prompt == "refuse" && result.Error.Code != -32000) {
					t.Fatalf("%s: %s", item.prompt, last.Raw)
				}
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-changed:
			}
		}
	}
}

func TestAntigravityRejectsForeignUpdate(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	launch := agyLaunch(t, "new")
	b := launch.Binding
	h, err := testHost(t, nil).StartAntigravity(ctx, launch, AntigravityConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Stop(b)
	// The reader can reject the foreign update before the writer has
	// reacquired the host lock to commit admission. Both paths must
	// terminate the connection without exposing the foreign output.
	delivery, err := h.Deliver(ctx, Authority{Binding: b, Session: agyID, Connection: b.Operation}, "turn", "", "foreign-update", false)
	if !delivery.WriteAttempted || (err != nil && !errors.Is(err, ErrClosed)) {
		t.Fatal(delivery, err)
	}
	end, err := h.Wait(ctx, b)
	if err != nil || end.Failure != "agy ACP connection lost" {
		t.Fatal(end, err)
	}
	events, _, err := h.Events(b, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if e.Kind == "provider-event" {
			t.Fatal("foreign event reached reader")
		}
	}
}

func TestAntigravitySteerFences(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	launch := agyLaunch(t, "new")
	b := launch.Binding
	h, err := testHost(t, nil).StartAntigravity(ctx, launch, AntigravityConfig{Instructions: "profile"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Stop(b); _, _ = h.Wait(ctx, b) }()
	a := Authority{Binding: b, Session: agyID, Connection: b.Operation}
	if err := h.Turn(ctx, a, "start", "hold"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Deliver(ctx, a, "op", "old", "append", false); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if _, err := h.Deliver(ctx, a, "op", "start", "append", true); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"start", "op"} {
		if _, err := h.Deliver(ctx, a, id, "start", "append", false); !errors.Is(err, ErrStale) {
			t.Fatal(err)
		}
	}
}

func imageSize() int {
	if os.Getenv("AGY_IMAGE_SMALL") == "1" {
		return 700 << 10
	}
	return 1 << 20
}

func TestAntigravityLargeImage(t *testing.T) {
	for _, mode := range []string{"steady", "paused", "small", "duplex", "initial", "broken"} {
		t.Run(mode, func(t *testing.T) { testLargeImage(t, mode) })
	}
}

func testLargeImage(t *testing.T, mode string) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	launch := agyLaunch(t, "image")
	marker := launch.Command.Dir + "/reading"
	if mode == "paused" {
		launch.Command.Env = append(launch.Command.Env, "AGY_IMAGE_READING="+marker)
	}
	if mode == "paused" || mode == "small" {
		launch.Command.Env = append(launch.Command.Env, "AGY_IMAGE_PAUSE=1")
	}
	size := 1 << 20
	if mode == "small" {
		size = 700 << 10
		launch.Command.Env = append(launch.Command.Env, "AGY_IMAGE_SMALL=1")
	}
	if mode == "broken" {
		launch.Command.Env = append(launch.Command.Env, "AGY_IMAGE_BREAK=1")
	}
	if mode == "initial" || mode == "broken" {
		launch.Command.Env = append(launch.Command.Env, "AGY_IMAGE_INITIAL=1")
	}
	if mode == "duplex" {
		launch.Command.Env = append(launch.Command.Env, "AGY_IMAGE_DUPLEX=1")
	}
	b := launch.Binding
	h, err := testHost(t, func(_ *Transactions, l *Limits) { l.Write = DefaultLimits().Write }).StartAntigravity(ctx, launch, AntigravityConfig{Instructions: "profile", Permissions: mode == "initial" || mode == "broken"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Stop(b); _, _ = h.Wait(ctx, b) }()
	a := Authority{Binding: b, Session: agyID, Connection: b.Operation}
	data := make([]byte, size)
	copy(data, "GIF89a")
	if mode == "broken" {
		if _, err := h.ImageTurn(ctx, a, "start", "", "look", [][]byte{data}, UserTurnStart); err == nil {
			t.Fatal("accepted broken write")
		}
		h.adapter.p.mu.Lock()
		staged := len(h.adapter.early) + h.adapter.earlyControls
		h.adapter.p.mu.Unlock()
		events, s, err := h.Events(b, 0)
		if err != nil || staged != 0 || s.Turn != "" || len(s.Pending) != 0 {
			t.Fatal("failed write retained staged input", err)
		}
		for _, e := range events {
			if e.Kind == "turn-started" || e.Request != nil {
				t.Fatal("published failed write")
			}
		}
		return
	}
	if mode == "duplex" {
		if err := h.Turn(ctx, a, "start", "hold"); err != nil {
			t.Fatal(err)
		}
		sent := make(chan error, 1)
		go func() {
			_, err := h.submit(ctx, a, "extra", "start", "look", [][]byte{data}, UserTurnSteer)
			sent <- err
		}()
		for {
			h.adapter.p.mu.Lock()
			writing := h.adapter.writing != nil
			h.adapter.p.mu.Unlock()
			if writing {
				break
			}
			select {
			case err := <-sent:
				t.Fatal("steer not reserved", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(time.Millisecond):
			}
		}
		if err := h.Interrupt(ctx, a, "start"); !errors.Is(err, ErrBusy) {
			t.Fatal("concurrent interrupt", err)
		}
		if err := os.WriteFile(launch.Command.Dir+"/resume-read", nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := <-sent; err != nil {
			t.Fatal(err)
		}
	} else if mode == "paused" {
		sent := make(chan error, 1)
		go func() {
			_, err := h.submit(ctx, a, "start", "", "look", [][]byte{data}, UserTurnStart)
			sent <- err
		}()
		for {
			if _, err := os.Stat(marker); err == nil {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case err := <-sent:
				t.Fatal("missing reader marker", err)
			case <-time.After(10 * time.Millisecond):
			}
		}
		snap, err := h.Observe(b)
		if err != nil || snap.State != "ready" || snap.Turn != "" {
			t.Fatalf("observation waited for write or exposed uncommitted turn: %+v %v", snap, err)
		}
		if err := h.Turn(ctx, a, "duplicate", "hold"); !errors.Is(err, ErrBusy) {
			t.Fatal("concurrent admission", err)
		}
		if err := <-sent; err != nil {
			t.Fatal(err)
		}
	} else if _, err := h.submit(ctx, a, "start", "", "look", [][]byte{data}, UserTurnStart); err != nil {
		t.Fatal(err)
	}
	for {
		changed, err := h.Changed(b)
		if err != nil {
			t.Fatal(err)
		}
		events, s, err := h.Events(b, 0)
		if err != nil || s.State != "ready" {
			t.Fatal(s, err)
		}
		if mode == "initial" && len(s.Pending) == 1 {
			if err := h.RespondControl(ctx, a, s.Pending[0], Response{Deny: "no"}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if s.Turn == "" {
			if mode == "initial" {
				// The owner can answer as soon as the request is published.
				// Later stdout updates may still be in flight at that point.
				kinds := make([]string, len(events))
				for i, event := range events {
					kinds[i] = event.Kind
				}
				if len(events) != 13 || !slices.Equal(kinds[:4], []string{"ready", "turn-started", "provider-event", "control-pending"}) || events[3].Turn != "start" {
					t.Fatalf("wrong initial event sequence: %v", kinds)
				}
				answered := 0
				for _, kind := range kinds[4:12] {
					switch kind {
					case "provider-event":
					case "control-answered":
						answered++
					default:
						t.Fatalf("unexpected event: %v", kinds)
					}
				}
				if answered != 1 {
					t.Fatalf("expected one answer: %v", kinds)
				}
			}
			if mode == "duplex" && (len(events) != 12 || events[10].Kind != "steer-result" || events[9].Kind != "provider-event") {
				t.Fatalf("wrong duplex event sequence: %d", len(events))
			}
			if events[len(events)-1].Kind != "turn-result" {
				t.Fatal(events)
			}
			return
		}
		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
func TestAntigravityPartialExit(t *testing.T) {
	h := testHost(t, nil)
	launch := agyLaunch(t, "new")
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	var child *Handle
	launch.Spawned = &SpawnCallback{Publish: func(_ context.Context, p *Handle) error { child = p; return nil }}
	p, err := h.StartAntigravity(ctx, launch, AntigravityConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop(launch.Binding)
	if err := child.adapter.(*agyAdapter).client.Notify(ctx, "fixture/partialExit", struct{}{}); err != nil {
		t.Fatal(err)
	}
	s, err := p.Wait(ctx, launch.Binding)
	if err != nil || s.Exit == nil || s.Exit.Code != 7 || s.Failure != "" || s.ownerStopped {
		t.Fatalf("partial exit: %+v %v", s, err)
	}
}

func TestAntigravityUnownedPermission(t *testing.T) {
	h := testHost(t, nil)
	launch := agyLaunch(t, "new")
	launch.Command.Env = append(launch.Command.Env, "AGY_CANCEL_UNOWNED=1")
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	p, err := h.StartAntigravity(ctx, launch, AntigravityConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop(launch.Binding)
}

func TestAntigravityReplyOverflow(t *testing.T) {
	h := testHost(t, func(_ *Transactions, limits *Limits) { limits.Requests = 2; limits.Write = 3 * time.Second })
	launch := agyLaunch(t, "new")
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	var child *Handle
	launch.Spawned = &SpawnCallback{Publish: func(_ context.Context, p *Handle) error { child = p; return nil }}
	p, err := h.StartAntigravity(ctx, launch, AntigravityConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop(launch.Binding)
	if err := child.adapter.(*agyAdapter).client.Notify(ctx, "fixture/overflow", struct{}{}); err != nil {
		t.Fatal(err)
	}
	s, err := p.Wait(ctx, launch.Binding)
	if err != nil || s.Exit == nil || s.Failure != "agy ACP reply queue full" {
		t.Fatalf("overflow: %q %v", s.Failure, err)
	}
}

func TestAntigravityStartupReplyOverflow(t *testing.T) {
	h := testHost(t, func(_ *Transactions, l *Limits) { l.Requests = 2; l.Write = 3 * time.Second })
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	launch := agyLaunch(t, "overflow")
	p, err := h.StartAntigravity(ctx, launch, AntigravityConfig{})
	if err == nil || p == nil {
		t.Fatal("expected startup refusal", err)
	}
	s, err := p.Wait(ctx, launch.Binding)
	if err != nil || s.Session != "" || s.Exit == nil || s.Failure != "agy ACP reply queue full" {
		t.Fatalf("startup overflow: %q %v", s.Failure, err)
	}
}
