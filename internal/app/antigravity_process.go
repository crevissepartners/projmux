package app

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	messagestore "github.com/crevissepartners/projmux/internal/integrations/agents/agentmessage"
	"github.com/crevissepartners/projmux/internal/integrations/agents/antigravity"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

var agyForegroundActions = []string{"delete-stop", "interrupt", "peer-message", "stop", "turn", "user-deliver", "user-steer", "validate"}

// Grok has no input to a running turn and no peer messages.
var grokForegroundActions = []string{"delete-stop", "interrupt", "stop", "turn", "validate"}

// agyOwner serves one ACP child: agy, or Grok when provider says so.
type agyOwner struct {
	provider    string
	path, mode  string
	binding     processhost.Binding
	handle      *processhost.AntigravityHandle
	host, child coremetadata.ProcessIdentity
	recorder    *processOwnerStopRecorder
	media       sync.Mutex
	actions     []string
	messages    *codexProcessMessages
}

func startProcessAntigravity(ctx context.Context, host *processhost.Host, launch processhost.Launch, cfg processhost.AntigravityConfig, path string, resume *processhost.SessionRecord) (*processhost.AntigravityHandle, error) {
	if host == nil || exactActivationRegistryPath(path) != nil {
		return nil, errors.New("invalid process activation registry")
	}
	b := launch.Binding
	provider, actions := aiModeAntigravity, agyForegroundActions
	if cfg.Provider == providerGrok {
		provider, actions = providerGrok, grokForegroundActions
	}
	socket := processHostSocket(provider, path, b.Pane, b.Generation)
	listener, release, err := listenProcessHost(socket)
	if err != nil {
		return nil, err
	}
	var once sync.Once
	var closeErr error
	closeLease := func(ctx context.Context) error {
		once.Do(func() { processQuestionCallbacks.Delete(b); closeErr = release(ctx) })
		return closeErr
	}
	launch.Completion = &processhost.Completion{Cleanup: closeLease}
	// A message held while this owner could not take it is asked for again.
	launch.TurnCompleted = processClaudeTurnCompletion()
	// The child birth proof is independent of provider protocol.
	launch.Spawned = processCodexCreateSpawn(path, b)
	owner := &agyOwner{provider: provider, path: path, mode: processOwnerMode(ctx), binding: b, recorder: processStopRecorder(ctx),
		messages: &codexProcessMessages{store: messagestore.NewStore(filepath.Dir(filepath.Dir(path)))}}
	owner.actions = actions
	if cfg.Permissions || cfg.Questions {
		owner.actions = append(slices.Clone(actions), "respond")
		slices.Sort(owner.actions)
	}
	if resume == nil {
		owner.handle, err = host.StartAntigravity(ctx, launch, cfg)
	} else {
		owner.handle, err = host.ResumeAntigravity(ctx, launch, cfg, *resume)
	}
	if err == nil {
		err = owner.bind()
	}
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*localipc.Deadline)
		defer cancel()
		if owner.handle != nil {
			owner.recorder.record(processContextStopReason(ctx))
			_ = owner.handle.Stop(b)
			_, _ = owner.handle.Wait(cleanup, b)
		}
		return owner.handle, errors.Join(err, closeLease(cleanup))
	}
	go owner.serve(listener)
	return owner.handle, nil
}

func (o *agyOwner) bind() error {
	snap, err := o.handle.Observe(o.binding)
	if err != nil {
		return err
	}
	if o.host, _, err = localipc.Process(os.Getpid()); err != nil {
		return err
	}
	if o.child, _, err = localipc.Process(snap.PID); err != nil {
		return err
	}
	if _, ok := o.view(snap, false); !ok || snap.State != "ready" {
		return processhost.ErrStale
	}
	return nil
}

func (o *agyOwner) view(snap processhost.Snapshot, readOnly bool) (processHostObservation, bool) {
	view := newProcessHostObservation(o.binding, o.host, o.child, snap, o.actions)
	if o.handle.SupportsImages() {
		view.Actions = append(view.Actions, mutationruntime.ImageTurnCapability)
		slices.Sort(view.Actions)
	}
	view.OwnerMode = o.mode
	view.Coordination = 0
	store := intmetadata.NewStore(o.path)
	load := store.LoadReadOnlyReused
	if readOnly {
		load = store.LoadDegradedReadOnlyReused
	}
	reg, err := load()
	if err != nil || snap.Provider != o.provider || snap.PID != o.child.PID || !processObservationMatches(reg, o.binding, view) {
		return view, false
	}
	pane, ok := reg.Pane(o.binding.Pane)
	if !ok {
		return view, false
	}
	record := pane.Status.ProcessSession
	return view, record != nil && record.Binding == metadataProcessBinding(o.binding) && record.SessionID == snap.Session && record.ConnectionID == snap.Connection
}

func (o *agyOwner) serve(listener *localipc.Listener) {
	// Leave capacity for observation while an attachment is being sent.
	slots := make(chan struct{}, 4)
	for {
		conn, err := acceptThroughClaudeShortage(listener.Unix)
		if err != nil {
			return
		}
		slots <- struct{}{}
		go func() { defer func() { <-slots }(); o.exchange(conn) }()
	}
}

func (o *agyOwner) exchange(conn *net.UnixConn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(localipc.Deadline))
	peer, _, err := localipc.PeerProcess(conn)
	if err != nil || int64(peer.OwnerUID) != int64(os.Getuid()) {
		return
	}
	// Share the process observation envelope, never the Claude helper path.
	var req claudeProcessCheck
	input := bufio.NewReader(conn)
	first, err := input.Peek(1)
	if err != nil {
		return
	}
	var images [][]byte
	if first[0] == 0 {
		// Only one request can allocate an image batch at a time.
		if !o.media.TryLock() {
			// Do not queue an input for an unrelated later turn. Drain the
			// bounded sender before returning its explicit busy refusal.
			// Stalled losers must not occupy all observation slots for
			// the full control deadline.
			_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
			if _, err := io.Copy(io.Discard, io.LimitReader(input, antigravity.MaxTotalImageBytes+2*localipc.MaxFrameBytes)); err == nil {
				_ = localipc.WriteJSON(conn, processForegroundResult{Busy: true})
			}
			return
		}
		defer o.media.Unlock()
		images, err = mutationruntime.ReadImageTurn(input, &req)
		if err != nil || req.Foreground == nil || req.Observe != nil || req.Events != nil || !mutationruntime.ImageTurnAction(req.Foreground.Action) || strings.TrimSpace(req.Foreground.Prompt) == "" {
			return
		}
	} else if localipc.ReadJSON(input, &req) != nil {
		return
	}
	if req.Helper != nil || req.Input != nil || req.Register || req.Lookup || req.Session != "" || req.Binding != (processhost.Binding{}) || req.Idle {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), localipc.Deadline)
	defer cancel()
	_ = localipc.WriteJSON(conn, o.respond(ctx, peer, req, images))
}

func (o *agyOwner) currentQuestionOwner(ctx context.Context, b processhost.Binding) error {
	snap, err := o.handle.Observe(b)
	if err != nil {
		return err
	}
	if _, ok := o.view(snap, false); !ok {
		return processhost.ErrStale
	}
	return o.handle.CheckGeneration(ctx, b)
}

func (o *agyOwner) respond(ctx context.Context, peer coremetadata.ProcessIdentity, req claudeProcessCheck, images [][]byte) processForegroundResult {
	stale := processForegroundResult{Stale: true}
	if q := req.Questions; q != nil {
		if !o.handle.QuestionsEnabled() || q.Binding != o.binding || req.Foreground != nil || req.Observe != nil || req.Events != nil || (q.QuestionID == "" && (!q.isList() || len(q.Selections) != 0)) {
			return stale
		}
		return dispatchProcessQuestions(ctx, peer, *q, o.currentQuestionOwner)
	}
	switch {
	case req.Observe != nil && req.Events == nil && req.Foreground == nil:
		snap, err := o.handle.Observe(*req.Observe)
		if err != nil {
			return stale
		}
		if view, ok := o.view(snap, true); ok {
			return processForegroundResult{Accepted: true, Observation: &view}
		}
	case req.Events != nil && req.Observe == nil && req.Foreground == nil:
		events, snap, err := o.handle.Events(req.Events.Binding, req.Events.After)
		if err != nil {
			return stale
		}
		if view, ok := o.view(snap, true); ok {
			if batch, fits := fitProcessHostEvents(events, view, snap.Sequence, req.Events.After); fits {
				return processForegroundResult{Accepted: true, Events: &batch}
			}
		}
	case req.Foreground != nil && req.Observe == nil && req.Events == nil:
		r := *req.Foreground
		if r.Action == "respond" && r.Token.Kind == "question" {
			if !o.handle.QuestionsEnabled() || r.Authority.Binding != o.binding {
				return stale
			}
			q := processQuestionRequest{Binding: o.binding, QuestionID: processControlID(o.binding, r.Token.request()), agyToken: &r}
			return dispatchProcessQuestions(ctx, peer, q, o.currentQuestionOwner)
		}
		var delivery *processhost.UserTurnDelivery
		var receipt *codexProcessReceipt
		result := controlProcessForeground(ctx, peer, r, func(ctx context.Context, a processhost.Authority) error {
			snap, err := o.handle.Observe(a.Binding)
			if err != nil {
				return err
			}
			if _, ok := o.view(snap, false); !ok {
				return processhost.ErrStale
			}
			if r.Action == "stop" || r.Action == "delete-stop" {
				return o.handle.CheckGeneration(ctx, a.Binding)
			}
			return o.handle.ValidateAuthority(ctx, a)
		}, func() error {
			if err := processForegroundSupported(o.actions, r.Action); err != nil {
				return err
			}
			switch r.Action {
			case "validate":
				return nil
			case "peer-message":
				value, err := o.receive(ctx, r.Authority, r.MessageRef)
				if err == nil {
					receipt = &value
				}
				return err
			}
			if len(images) > 0 {
				var mode processhost.UserTurnMode
				switch r.Action {
				case "turn":
					mode = processhost.UserTurnStart
				case "user-steer":
					mode = processhost.UserTurnSteer
				case "user-deliver":
				default:
					return errProcessHostUnsupportedAction
				}
				value, err := o.handle.ImageTurn(ctx, r.Authority, r.Operation, r.Turn, r.Prompt, images, mode)
				if errors.Is(err, antigravity.ErrImagesUnsupported) {
					return errProcessHostUnsupportedAction
				}
				if err == nil && mode != processhost.UserTurnStart {
					delivery = &value
				}
				return err
			}
			if r.Action == "user-deliver" || r.Action == "user-steer" {
				value, err := o.handle.Deliver(ctx, r.Authority, r.Operation, r.Turn, r.Prompt, r.Action == "user-steer")
				if err == nil {
					delivery = &value
				}
				return err
			}
			if r.Action == "respond" {
				if r.Decision != "" || r.Selections != nil || r.Prompt != "" || r.MessageRef != "" || (r.Turn != "" && r.Turn != r.Token.Turn) {
					return processhost.ErrStale
				}
				return o.handle.RespondControl(ctx, r.Authority, r.Token.request(), r.Response)
			}
			if r.Action == "interrupt" {
				return o.handle.Interrupt(ctx, r.Authority, r.Turn)
			}
			if r.Action == "turn" {
				return o.handle.Turn(ctx, r.Authority, r.Operation, r.Prompt)
			}
			return admitProcessDeleteStop(o.path, r, func() error {
				o.recorder.record(diagnostics.OwnerStopControl)
				return o.handle.Stop(r.Authority.Binding)
			})
		})
		result.UserDelivery, result.Receipt = delivery, receipt
		return result
	}
	return stale
}
