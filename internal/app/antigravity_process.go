package app

import (
	"context"
	"errors"
	"net"
	"os"
	"sync"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

var agyForegroundActions = []string{"delete-stop", "interrupt", "stop", "turn", "user-deliver", "user-steer"}

type agyOwner struct {
	path, mode  string
	binding     processhost.Binding
	handle      *processhost.AntigravityHandle
	host, child coremetadata.ProcessIdentity
	recorder    *processOwnerStopRecorder
}

func startProcessAntigravity(ctx context.Context, host *processhost.Host, launch processhost.Launch, cfg processhost.AntigravityConfig, path string, resume *processhost.SessionRecord) (*processhost.AntigravityHandle, error) {
	if host == nil || exactActivationRegistryPath(path) != nil {
		return nil, errors.New("invalid process activation registry")
	}
	b := launch.Binding
	socket := processHostSocket(aiModeAntigravity, path, b.Pane, b.Generation)
	listener, release, err := listenProcessHost(socket)
	if err != nil {
		return nil, err
	}
	var once sync.Once
	var closeErr error
	closeLease := func(ctx context.Context) error { once.Do(func() { closeErr = release(ctx) }); return closeErr }
	launch.Completion = &processhost.Completion{Cleanup: closeLease}
	// The child birth proof is independent of provider protocol.
	launch.Spawned = processCodexCreateSpawn(path, b)
	owner := &agyOwner{path: path, mode: processOwnerMode(ctx), binding: b, recorder: processStopRecorder(ctx)}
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
	view := newProcessHostObservation(o.binding, o.host, o.child, snap, agyForegroundActions)
	view.OwnerMode = o.mode
	view.Coordination = 0
	store := intmetadata.NewStore(o.path)
	load := store.LoadReadOnlyReused
	if readOnly {
		load = store.LoadDegradedReadOnlyReused
	}
	reg, err := load()
	if err != nil || snap.Provider != aiModeAntigravity || snap.PID != o.child.PID || !processObservationMatches(reg, o.binding, view) {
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
	for {
		conn, err := acceptThroughClaudeShortage(listener.Unix)
		if err != nil {
			return
		}
		o.exchange(conn)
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
	if localipc.ReadJSON(conn, &req) != nil || req.Helper != nil || req.Input != nil || req.Register || req.Lookup || req.Session != "" || req.Binding != (processhost.Binding{}) || req.Questions != nil || req.Idle {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), localipc.Deadline)
	defer cancel()
	_ = localipc.WriteJSON(conn, o.respond(ctx, peer, req))
}

func (o *agyOwner) respond(ctx context.Context, peer coremetadata.ProcessIdentity, req claudeProcessCheck) processForegroundResult {
	stale := processForegroundResult{Stale: true}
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
		var delivery *processhost.UserTurnDelivery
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
			if err := processForegroundSupported(agyForegroundActions, r.Action); err != nil {
				return err
			}
			if r.Action == "user-deliver" || r.Action == "user-steer" {
				value, err := o.handle.Deliver(ctx, r.Authority, r.Operation, r.Turn, r.Prompt, r.Action == "user-steer")
				if err == nil {
					delivery = &value
				}
				return err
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
		result.UserDelivery = delivery
		return result
	}
	return stale
}
