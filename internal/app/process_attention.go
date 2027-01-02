package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"sort"
	"strings"
	"sync"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/aibadge"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/notify"
	"github.com/crevissepartners/projmux/internal/i18n"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	"github.com/crevissepartners/projmux/internal/services/processattention"
)

// The foreground owner explicitly activates the store generation before
// installing this seam. A nil seam keeps both existing control paths unchanged.
type processAttentionProjection struct {
	store *processAttentionStore
	queue notifyStore
	// cursor is read and committed only under the store's writer lock, which
	// orders synchronizations. mu is never held while waiting for that lock.
	mu     sync.Mutex
	cursor processAttentionCursor
}

// processAttentionCursor is the owner's read position in its host's events. The
// file is rewritten only when a record's meaning changes, so its Sequence may
// trail read. stored is the Sequence the file held for binding when read was
// taken: a different value was written by someone else, and the file then wins.
type processAttentionCursor struct {
	binding      processhost.Binding
	read, stored uint64
}

// The file trails the host by less than half its event ring, so reading again
// from the file alone still finds every event and reports no false gap.
var processAttentionSequenceLag = uint64(processhost.DefaultLimits().Events / 2)

// sameMeaning reports whether two records differ at most in Sequence.
func (r processAttentionRecord) sameMeaning(other processAttentionRecord) bool {
	if !maps.Equal(r.Pending, other.Pending) {
		return false
	}
	r.Pending, other.Pending, r.Sequence = nil, nil, other.Sequence
	return reflect.DeepEqual(r, other)
}

func processAttentionID(binding processhost.Binding, sequence uint64) string {
	raw, _ := json.Marshal(binding)
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("ai:process:%s:%d", hex.EncodeToString(sum[:16]), sequence)
}

func processAttentionFailed(provider string, raw json.RawMessage) bool {
	if aiprovider.IsACP(provider) {
		var result struct {
			StopReason string           `json:"stopReason"`
			Error      *json.RawMessage `json:"error"`
		}
		return json.Unmarshal(raw, &result) != nil || result.Error != nil || (result.StopReason != "end_turn" && result.StopReason != "cancelled")
	}
	var result struct {
		IsError bool   `json:"is_error"`
		Subtype string `json:"subtype"`
		Status  string `json:"status"`
		Turn    struct {
			Status string `json:"status"`
		} `json:"turn"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return true
	}
	return result.IsError || result.Status == "failed" || result.Turn.Status == "failed" || (result.Subtype != "" && result.Subtype != "success")
}

func processAttentionInput(r processAttentionRecord, sequence uint64, kind string) notify.PushInput {
	severity, key, event := notify.SeverityInfo, i18n.KeyNotifyProcessReady, "turn-complete"
	switch kind {
	case aibadge.InputRequired:
		severity, key, event = notify.SeverityCritical, i18n.KeyNotifyProcessInputRequired, "question"
	case aibadge.ApprovalRequired:
		severity, key, event = notify.SeverityCritical, i18n.KeyNotifyProcessApprovalRequired, "permission"
	case "error":
		severity, key, event = notify.SeverityCritical, i18n.KeyNotifyProcessError, "stop-failure"
	}
	// Durable notification text follows the queue's canonical English contract.
	text, err := i18n.NewLocalizer(i18n.FallbackLocale).Text(key)
	if err != nil {
		panic(err)
	} // Missing embedded keys are a build defect.
	return notify.PushInput{ID: processAttentionID(r.Binding, sequence), Text: text.String(), Severity: severity, Source: notify.SourceAI, TTL: attentionNotifyTTL,
		Target: notify.Target{Session: r.Binding.Project, Window: r.Binding.Window, Pane: r.Binding.Pane},
		Metadata: mergeAttentionNotifyMetadata(map[string]string{notify.MetaEvent: event, notify.MetaAgentUID: r.Binding.Agent, notify.MetaPaneUID: r.Binding.Pane,
			notify.MetaAuthorityFence: processAttentionID(r.Binding, 0), notify.MetaCategory: kind}, r.Provider, "", severity)}
}

// sync holds the attention writer lock while obtaining a bounded host view and
// publishing idempotent queue IDs. The cursor commits only after queue writes
// and the store update: a retry can replace an entry, but can never lose an
// observed request/result.
type processAttentionHost interface {
	Events(processhost.Binding, uint64) ([]processhost.Event, processhost.Snapshot, error)
}

func (p *processAttentionProjection) sync(handle processAttentionHost, binding processhost.Binding) error {
	if p == nil {
		return nil
	}
	if p.store == nil || p.queue == nil || handle == nil {
		return errors.New("incomplete process attention projection")
	}
	var projectionErr error
	var next processAttentionCursor
	err := p.store.update(func(records map[string]processAttentionRecord) (err error) {
		defer func() { projectionErr = err }()
		key, r, ok := findProcessAttention(records, binding)
		if !ok {
			var err error
			r, err = processAttentionRestore(handle, binding)
			if err != nil {
				return err
			}
		}
		before := r
		before.Pending = maps.Clone(r.Pending)
		if cursor := p.readCursor(); ok && cursor.binding == binding && cursor.stored == r.Sequence {
			r.Sequence = cursor.read
		}
		if r.Pending == nil {
			r.Pending = map[string]processAttentionPending{}
		}
		events, snap, err := handle.Events(binding, r.Sequence)
		if err != nil {
			return err
		}
		// Events prepends its ring-gap marker ahead of retained critical events.
		// Consume by sequence so that marker cannot hide an earlier request.
		sort.SliceStable(events, func(i, j int) bool { return events[i].Sequence < events[j].Sequence })
		noticed := false
		for _, event := range events {
			if event.Sequence <= r.Sequence {
				continue
			}
			kind, applyErr := r.applyEvent(event)
			if applyErr != nil {
				return applyErr
			}
			if kind != "" {
				noticed = true
				if err = p.push(processAttentionInput(r, event.Sequence, kind)); err != nil {
					return err
				}
				if kind == "error" || kind == aibadge.ResponseComplete {
					r.NoticeSequence, r.NoticeKind = event.Sequence, kind
				}
			}
			r.Sequence = event.Sequence
		}
		if err = r.reconcilePending(snap, p.push); err != nil {
			return err
		}
		next = processAttentionCursor{binding: binding, read: r.Sequence, stored: r.Sequence}
		if ok && !noticed && r.Sequence-before.Sequence < processAttentionSequenceLag && r.sameMeaning(before) {
			next.stored = before.Sequence
			return errProcessAttentionUnchanged
		}
		if !ok {
			key = placeProcessAttention(records, r)
		}
		records[key] = r
		return nil
	}, func() { p.commitCursor(next) })
	if err != nil && projectionErr == nil {
		return processAttentionWriteError{err}
	}
	return err
}

func (p *processAttentionProjection) readCursor() processAttentionCursor {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cursor
}

func (p *processAttentionProjection) commitCursor(cursor processAttentionCursor) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cursor = cursor
}

// Only a live owned host can reconstruct its own record after recovery.
// Observational implementations of Events never gain generation authority.
func processAttentionRestore(handle processAttentionHost, binding processhost.Binding) (processAttentionRecord, error) {
	validator, ok := handle.(interface {
		ValidateAuthority(context.Context, processhost.Authority) error
	})
	if !ok {
		return processAttentionRecord{}, processhost.ErrStale
	}
	_, snap, err := handle.Events(binding, 0)
	if err != nil {
		return processAttentionRecord{}, err
	}
	if snap.Binding != binding || snap.Exit != nil || (snap.State != "starting" && snap.State != "ready") || !aiprovider.HasProcessHost(snap.Provider) {
		return processAttentionRecord{}, processhost.ErrStale
	}
	ctx, cancel := context.WithTimeout(context.Background(), processAttentionLockWaitLimit)
	defer cancel()
	if err = validator.ValidateAuthority(ctx, processhost.Authority{Binding: binding, Connection: snap.Connection, Session: snap.Session}); err != nil {
		return processAttentionRecord{}, err
	}
	return processAttentionRecord{Binding: binding, Provider: snap.Provider, Pending: map[string]processAttentionPending{}}, nil
}

func (r *processAttentionRecord) applyEvent(event processhost.Event) (string, error) {
	kind := ""
	switch event.Kind {
	case "turn-started", "turn-submitted", "message-reserved", "provider-turn-started":
		r.PendingEnded = false
		r.Badge = aibadge.InProgress
	case "control-pending":
		if event.Request == nil {
			return "", errors.New("process request has no identity")
		}
		kind = aibadge.ApprovalRequired
		if event.Request.Kind == "question" {
			kind = aibadge.InputRequired
		}
		r.Pending[event.Request.ID] = processAttentionPending{Kind: kind, Sequence: event.Sequence}
	case "async-question":
		kind = aibadge.InputRequired
	case "turn-result":
		r.PendingEnded = false
		if event.GoalContinues {
			// Codex opens the next turn itself, so the Agent is still working.
			r.Badge = aibadge.InProgress
			break
		}
		r.Badge, kind = aibadge.ResponseComplete, aibadge.ResponseComplete
		if processAttentionFailed(r.Provider, event.Raw) {
			kind = "error"
		}
	case "protocol-error", "host-unknown", "stream-gap", "message-reservation-expired":
		r.Badge, kind = aibadge.ResponseComplete, "error"
	case "control-expired", "control-answered":
		if event.Request != nil {
			if _, exists := r.Pending[event.Request.ID]; exists && event.Kind == "control-expired" {
				r.PendingEnded = true
			}
			delete(r.Pending, event.Request.ID)
		}
	case "process-exited":
		r.Terminal = true
		if r.PendingEnded || len(r.Pending) > 0 || (event.Exit != nil && (event.Exit.Code != 0 || event.Exit.Signal != "")) {
			r.Badge, kind = aibadge.ResponseComplete, "error"
		}
	}
	return kind, nil
}

func (r *processAttentionRecord) reconcilePending(snap processhost.Snapshot, push func(notify.PushInput) error) error {
	if len(snap.AsyncQuestions) > 0 && snap.Binding != r.Binding {
		return processhost.ErrStale
	}
	previous := r.Pending
	r.Pending = map[string]processAttentionPending{}
	if snap.Exit != nil || snap.State == "unknown" || snap.State == "failed" {
		r.Terminal = true
	}
	if !r.Terminal {
		for _, q := range snap.AsyncQuestions {
			if q.Closed {
				continue
			}
			id := "async:" + codexAsyncQuestionID(snap.Binding, q.Request)
			pending, exists := previous[id]
			if !exists {
				pending = processAttentionPending{Kind: aibadge.InputRequired, Sequence: q.Sequence}
				if err := push(processAttentionInput(*r, pending.Sequence, pending.Kind)); err != nil {
					return err
				}
			}
			r.Pending[id] = pending
		}
		for _, request := range snap.Pending {
			kind := aibadge.ApprovalRequired
			if request.Kind == "question" {
				kind = aibadge.InputRequired
			}
			pending, exists := previous[request.ID]
			if !exists {
				pending = processAttentionPending{Kind: kind, Sequence: snap.Sequence}
				if err := push(processAttentionInput(*r, pending.Sequence, kind)); err != nil {
					return err
				}
			}
			r.Pending[request.ID] = pending
		}
	}
	// Pending is authoritative, so settling one request cannot clear another
	// request or leave an obsolete required-action badge after an answer.
	// A stream gap can hide the start of a new ACP turn. Its live
	// snapshot still distinguishes a running prompt from a final result.
	runningACP := aiprovider.IsACP(r.Provider) && !r.Terminal && snap.State == "ready" && snap.Failure == ""
	if snap.Turn != "" && (r.Badge != aibadge.ResponseComplete || runningACP) {
		r.Badge = aibadge.InProgress
	}
	r.Sequence = snap.Sequence
	return nil
}

func (p *processAttentionProjection) push(in notify.PushInput) (err error) {
	defer func() {
		if err != nil {
			err = processAttentionNotifyError{err}
		}
	}()
	entry, _, err := p.queue.Push(in)
	if err != nil {
		return err
	}
	if entry.Severity == notify.SeverityCritical {
		return nil
	}
	entries, err := p.queue.List()
	if err != nil {
		return err
	}
	return ackOlderSameTargetAINotifications(p.queue, entry, entries)
}

func (r processAttentionRecord) badge() string {
	return processattention.Record(r).Effective()
}

// processAttentionConsumer is invocation-scoped; declarations are supplied by
// the owner, including unavailable hosts. Reads neither discover nor start a
// runtime. The durable store binding must match the current declaration.
type processAttentionConsumer struct {
	store        *processAttentionStore
	bindings     []processhost.Binding
	readRegistry func() (coremetadata.Registry, error)
	processOnly  bool
	providers    map[string]string
}

func newRegistryProcessAttentionConsumer(readRegistry func() (coremetadata.Registry, error)) *processAttentionConsumer {
	return &processAttentionConsumer{readRegistry: readRegistry}
}

// Refresh the declarations for every read, including unavailable hosts. This
// snapshot has no runtime discovery, lock creation, or generation authority.
func (c *processAttentionConsumer) refresh() error {
	if c.readRegistry == nil {
		return nil
	}
	c.bindings = nil
	c.processOnly = false
	reg, err := c.readRegistry()
	if err != nil {
		return err
	}
	declared := processattention.Declarations(reg)
	c.bindings, c.providers, c.processOnly = declared.Bindings, declared.Providers, declared.ProcessOnly
	return nil
}

func (c *processAttentionConsumer) records() ([]processAttentionRecord, error) {
	if c == nil {
		return nil, nil
	}
	if c.readRegistry != nil {
		c.bindings = nil
		c.processOnly = false
		paths, err := config.DefaultPathsFromEnv()
		if err != nil {
			return nil, err
		}
		c.store = newProcessAttentionStore(paths.StateDir)
	}
	records, err := c.store.read()
	if err != nil {
		return nil, err
	}
	// Most status refreshes have no process projection. Do not decode the
	// Registry on that path; missing stores remain read-only and absent.
	if c.readRegistry != nil && len(records) == 0 {
		return nil, nil
	}
	if err := c.refresh(); err != nil {
		return nil, err
	}
	out := make([]processAttentionRecord, 0, len(c.bindings))
	for _, binding := range c.bindings {
		if _, r, ok := findProcessAttention(records, binding); ok && binding.Generation != "" && (c.readRegistry == nil || r.Provider == c.providers[binding.Pane]) {
			out = append(out, r)
		} else if c.readRegistry != nil {
			// Retain the current declaration without exposing a stale generation's
			// notices, even when the host or durable projection is unavailable.
			out = append(out, processAttentionRecord{Binding: binding, Provider: c.providers[binding.Pane]})
		}
	}
	return out, nil
}

func (c *processAttentionConsumer) clear(pane string) (bool, error) {
	if c == nil {
		return false, nil
	}
	// Exact tmux runtime targets never need a process Registry observation.
	if exactTmuxHandle(pane, "%") == pane && pane != "" {
		return false, nil
	}
	if _, err := c.records(); err != nil {
		return true, err
	}
	for _, binding := range c.bindings {
		if binding.Pane != pane {
			continue
		}
		records, err := c.store.read()
		if err != nil {
			return true, err
		}
		_, r, ok := findProcessAttention(records, binding)
		if !ok {
			return true, processhost.ErrStale
		}
		return true, c.store.clear(binding, r.Sequence)
	}
	if c.readRegistry != nil && strings.HasPrefix(pane, "pane-") {
		return true, processhost.ErrStale
	}
	return false, nil
}

func (c *processAttentionConsumer) liveRows() ([]livePaneRow, error) {
	records, err := c.records()
	if err != nil {
		return nil, err
	}
	rows := []livePaneRow{}
	for _, r := range records {
		inputs := []notify.PushInput{}
		for _, pending := range r.Pending {
			inputs = append(inputs, processAttentionInput(r, pending.Sequence, pending.Kind))
		}
		if r.Badge == aibadge.ResponseComplete && r.NoticeSequence != 0 {
			inputs = append(inputs, processAttentionInput(r, r.NoticeSequence, r.NoticeKind))
		}
		// Include idle/terminal panes in inventory so retained notices follow
		// the existing expired+gone rule rather than tmux absence.
		if len(inputs) == 0 {
			rows = append(rows, livePaneRow{Session: r.Binding.Project, Window: r.Binding.Window, Pane: r.Binding.Pane, Agent: r.Provider})
		}
		for i := range inputs {
			in := inputs[i]
			rows = append(rows, livePaneRow{Session: in.Target.Session, Window: in.Target.Window, Pane: in.Target.Pane, Agent: r.Provider,
				AttentionState: attentionStateReply, AIState: "waiting", ReplyState: true,
				AgentUID: r.Binding.Agent, PaneUID: r.Binding.Pane, AuthorityFence: in.Metadata[notify.MetaAuthorityFence], processNotice: &in})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].Pane < rows[j].Pane || (rows[i].Pane == rows[j].Pane && reconcileEntryID(rows[i]) < reconcileEntryID(rows[j]))
	})
	return rows, nil
}
