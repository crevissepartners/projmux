// Package agentmessage persists the local provider-neutral coordination inbox.
// The store is private to the same-user host and contains only the public v2
// envelope: provider locators, credentials, thread IDs, and session secrets are
// never part of its model.
//
// On-disk versions: 1 is the legacy unqualified-route store, migrated on read.
// 2 holds Agent messages only. 3 is the first version that may hold an
// operator-origin envelope; it differs from 2 by nothing else.
package agentmessage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	coremessage "github.com/crevissepartners/projmux/internal/core/agentmessage"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	localstate "github.com/crevissepartners/projmux/internal/state"
)

const (
	storeVersion       = 2
	legacyStoreVersion = 1
	storeDirName       = "agent-messages"
	storeFileName      = "messages.json"
	// tempPrefix names the file a write fills before renaming it over the
	// store file.
	tempPrefix                 = ".messages.tmp-"
	maxRecords                 = 256
	maxStoreBytes              = 2 << 20
	terminalRetention          = 24 * time.Hour
	maxReplyProtectedPerTarget = 64
	// capacityHeadroom is how many free records admission leaves once it has to
	// give up reply protection. A recovery attempt never makes room itself, and
	// neither does a helper of an earlier build for a protected store, so a
	// store held at exactly maxRecords would refuse both for good.
	capacityHeadroom = 16
	// outcomeByteRoom is the encoded size a waiting record may still gain when
	// its outcome is written, and storeByteFrame what surrounds the records.
	outcomeByteRoom = 512
	storeByteFrame  = 64
	// defaultLockWait bounds how long the broker view queues behind another
	// holder. A holder keeps the lock for a couple of fsyncs, and message
	// deadlines are minutes, so this absorbs contention without blocking.
	defaultLockWait   = 2 * time.Second
	lockRetryInterval = 2 * time.Millisecond
)

// operatorStoreVersion is written only while at least one record is operator
// input; see storeVersionFor.
const operatorStoreVersion = 3

var (
	ErrCapacity       = errors.New("agent message store is at capacity")
	ErrMalformedStore = errors.New("malformed Agent message store")
	ErrNotFound       = errors.New("agent message not found")
	ErrBusy           = errors.New("agent message store is busy")
)

type Record struct {
	Envelope        coremessage.Envelope `json:"envelope"`
	Delivery        coremessage.Delivery `json:"delivery"`
	Adapter         string               `json:"adapter"`
	HandoffObserved bool                 `json:"handoffObserved,omitempty"`
}

// ReplyConflictError preserves the prior immutable attempt when a second
// attempt cannot be authorized. The caller can report its public delivery
// cause without exposing payload or provider-private errors.
type ReplyConflictError struct {
	Previous Record
	Reason   string
}

func (e *ReplyConflictError) Error() string { return e.Reason }
func (e *ReplyConflictError) Unwrap() error { return coremessage.ErrRetryMismatch }

// KnownZeroReply is deliberately a closed list of Claude pre-write outcomes.
// A false unknown flag alone is not evidence that delivery did not happen.
// Codex delivery outcomes are outside this recovery contract.
func KnownZeroReply(record Record) bool {
	if record.Envelope.ReplyTo == "" || record.Adapter != "claude-coordination" || record.Delivery.OutcomeUnknown {
		return false
	}
	if record.Delivery.State == coremessage.StateRefused {
		return record.Delivery.Reason == "provider-frame-unsupported" || record.Delivery.Reason == "claude-private-frame-unsupported"
	}
	if record.Delivery.State != coremessage.StateFailed {
		return false
	}
	switch record.Delivery.Reason {
	case "provider-frame-invalid-auth", "provider-frame-invalid-content", "provider-frame-build-failed",
		"provider-prewrite-refused", "provider-write-zero", "broker-handoff-persist-failed":
		return true
	}
	value, ok := strings.CutPrefix(record.Delivery.Reason, "provider-frame-too-large: frameBytes=")
	sizeText, _, separated := strings.Cut(value, " ")
	size, err := strconv.Atoi(sizeText)
	return ok && separated && err == nil && size > 8192 &&
		record.Delivery.Reason == fmt.Sprintf("provider-frame-too-large: frameBytes=%d limitBytes=8192", size)
}

type diskState struct {
	Version int      `json:"version"`
	Records []Record `json:"records"`
}

type storeHooks struct {
	beforeHistoryAppend func() error
	beforeRename        func() error
	afterLock           func()
	// removeTemp replaces os.Remove for the temp files a dead write left.
	removeTemp func(path string) error
}

type Store struct {
	path            string
	now             func() time.Time
	hooks           storeHooks
	nonblocking     bool
	lockWait        time.Duration
	historyMaxBytes int
	// agentExists returns a lookup of the Agents that still exist, or nil when
	// that is not known. Admission asks only when it has to make room.
	agentExists func() func(uid string) bool
}

func NewStore(stateDir string) *Store {
	store := NewStoreAt(filepath.Join(stateDir, storeDirName, storeFileName))
	store.agentExists = func() func(string) bool { return registeredAgents(stateDir) }
	return store
}

// registeredAgents looks Agents up in the Registry beside the store. A Registry
// that cannot be read, or that names no Agent, proves no deletion.
func registeredAgents(stateDir string) func(string) bool {
	registry, err := intmetadata.NewStore(intmetadata.PathFor(stateDir)).LoadDegradedReadOnly()
	if err != nil || len(registry.Agents) == 0 {
		return nil
	}
	uids := make(map[string]bool, len(registry.Agents))
	for _, agent := range registry.Agents {
		uids[agent.Metadata.UID] = true
	}
	return func(uid string) bool { return uids[uid] }
}

// NewNonblockingStore is the helper's reply-commit view of the same durable
// inbox. Lock contention refuses immediately, before any durable write, so no
// delayed writer may land after its caller gave up with obsolete correlation.
func NewNonblockingStore(stateDir string) *Store {
	store := NewStore(stateDir)
	store.nonblocking = true
	return store
}

// NewBoundedWaitStore is the broker view of the same durable inbox. Lock
// contention waits up to a short bound and only then refuses, so one holder
// does not turn a delivered message into a failed receipt.
func NewBoundedWaitStore(stateDir string) *Store {
	store := NewStore(stateDir)
	store.lockWait = defaultLockWait
	return store
}

// WithLockWait sets how long this view queues behind another holder, for a
// caller with less time than the default.
func (s *Store) WithLockWait(wait time.Duration) *Store {
	s.lockWait = wait
	return s
}

func NewStoreAt(path string) *Store {
	return &Store{path: path, now: time.Now}
}

func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func (s *Store) Get(messageRef string) (Record, bool, error) {
	var record Record
	var found bool
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		for _, candidate := range state.Records {
			if candidate.Envelope.MessageRef == messageRef {
				record, found = candidate, true
				break
			}
		}
		return nil
	})
	return record, found, err
}

// PutAccepted atomically installs the broker acceptance record. A repeated
// message ref returns the existing record only when the caller-controlled
// immutable envelope and original TTL match.
func (s *Store) PutAccepted(envelope coremessage.Envelope, adapter string) (Record, bool, error) {
	return s.putAccepted(envelope, adapter, "")
}

// PutDeferred atomically accepts and holds a peer for a live claimant.
func (s *Store) PutDeferred(envelope coremessage.Envelope, adapter string) (Record, bool, error) {
	return s.putAccepted(envelope, adapter, "target-awaiting-resume")
}

func (s *Store) putAccepted(envelope coremessage.Envelope, adapter, hold string) (Record, bool, error) {
	if err := envelope.Validate(); err != nil {
		return Record{}, false, err
	}
	if adapter != "codex-inbox" && adapter != "claude-coordination" && adapter != "antigravity-inbox" {
		return Record{}, false, fmt.Errorf("invalid Agent message adapter %q", adapter)
	}
	if adapter != AdapterFor(envelope.Target.Provider) {
		return Record{}, false, fmt.Errorf("agent message adapter %q does not match target provider %q", adapter, envelope.Target.Provider)
	}
	var out Record
	var created bool
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		for _, existing := range state.Records {
			if existing.Envelope.MessageRef != envelope.MessageRef {
				continue
			}
			if existing.Adapter != adapter || !existing.Envelope.SameRetry(envelope) {
				return coremessage.ErrRetryMismatch
			}
			out = existing
			return nil
		}
		// The caller read the original, and this ref as new, before this lock. If
		// both were reclaimed since, accepting would deliver the same reply again.
		if envelope.ReplyTo != "" && !slices.ContainsFunc(state.Records, func(record Record) bool {
			return record.Envelope.MessageRef == envelope.ReplyTo
		}) {
			return fmt.Errorf("original %s: %w", envelope.ReplyTo, ErrNotFound)
		}
		delivery, changed := coremessage.Reduce(coremessage.Delivery{}, envelope, coremessage.Event{
			Kind: coremessage.EventAccept, MessageRef: envelope.MessageRef, ConversationRef: envelope.ConversationRef,
			Target: envelope.Target, ObservedAt: envelope.AcceptedAt,
		})
		if !changed {
			return coremessage.EnvelopeRefusal(coremessage.ReasonQualificationInvalid,
				"the accept event is not admissible for this envelope")
		}
		if hold != "" {
			delivery, _ = coremessage.Reduce(delivery, envelope, coremessage.Event{Kind: coremessage.EventHold, MessageRef: envelope.MessageRef, ConversationRef: envelope.ConversationRef, Target: envelope.Target, Reason: hold, ObservedAt: envelope.AcceptedAt})
		}
		out = Record{Envelope: envelope, Delivery: delivery, Adapter: adapter}
		now := s.clock()
		kept, reclaimed := pruneRecords(state.Records, now, encodedRecordBytes(out), s.agentExists, envelope.ReplyTo)
		state.Records = kept
		if len(state.Records) >= maxRecords {
			return capacityError(state.Records)
		}
		state.Records = append(state.Records, out)
		if err := s.writeLocked(state, newHistoryRecords(reclaimed, now)); err != nil {
			return err
		}
		created = true
		return nil
	})
	return out, created, err
}

// adapterForTarget keeps the stored adapter in step with the target provider.
// A reply used to be pinned to the Codex inbox because that was the only
// direction explicit replies could take.
func adapterForTarget(target coremessage.Route) string { return AdapterFor(target.Provider) }

// AdapterFor names the adapter that delivers to a provider. An earlier build
// that shares the store reads an antigravity-inbox record as a valid one.
func AdapterFor(provider string) string {
	switch provider {
	case "codex":
		return "codex-inbox"
	case "antigravity":
		return "antigravity-inbox"
	}
	return "claude-coordination"
}

// Reply returns the latest durable attempt, including a failed attempt. It is
// diagnostic evidence only; PutReply decides retry admission under one lock.
func (s *Store) Reply(originalRef string) (Record, bool, error) {
	if originalRef == "" {
		return Record{}, false, coremessage.EnvelopeRefusal(coremessage.ReasonCorrelationInvalid, "originalRef is empty")
	}
	var out Record
	var found bool
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		for _, record := range state.Records {
			if record.Envelope.ReplyTo == originalRef {
				out, found = record, true
			}
		}
		return nil
	})
	return out, found, err
}

// PutReply atomically authorizes one attempt on an exact reversed route. A
// same-ref replay only returns its immutable receipt. A fresh ref can follow
// known-zero failures while the original correlation is still live; every
// earlier attempt remains stored and any other outcome closes this lane.
func (s *Store) PutReply(originalRef, messageRef, payload string, source, target coremessage.Route, acceptedAt, deadline time.Time) (Record, bool, error) {
	var out Record
	var created bool
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		originalIndex := -1
		for i := range state.Records {
			if state.Records[i].Envelope.MessageRef == originalRef {
				originalIndex = i
			}
		}
		if originalIndex < 0 {
			return ErrNotFound
		}
		original := state.Records[originalIndex]
		// Operator input has no Agent route to answer on. The refusal precedes
		// every other check so its cause is the one reported.
		if original.Envelope.Operator() {
			return &ReplyConflictError{Reason: coremessage.ReasonExplicitReplyOperatorOrigin}
		}
		candidate := replyEnvelope(original.Envelope, messageRef, payload, source, target, acceptedAt, deadline)
		var previous Record
		for i := range state.Records {
			record := state.Records[i]
			if record.Envelope.MessageRef != messageRef {
				continue
			}
			if record.Adapter != adapterForTarget(candidate.Target) || !record.Envelope.SameRetry(candidate) {
				return &ReplyConflictError{Previous: record, Reason: "reply-ref-envelope-mismatch"}
			}
			out = record
			return nil
		}
		attempted := false
		for _, record := range state.Records {
			if record.Envelope.ReplyTo != originalRef {
				continue
			}
			previous, attempted = record, true
			if !KnownZeroReply(record) {
				return &ReplyConflictError{Previous: record, Reason: "reply-already-committed"}
			}
		}
		if original.Delivery.State != coremessage.StateDelivered {
			return &ReplyConflictError{Previous: previous, Reason: coremessage.ReasonBrokerReplyOriginalNotDelivered}
		}
		// The routes are judged by the one reply predicate, so a relaunch into
		// the same conversation, which moves an Agent to a new Pane and
		// activation, still correlates here as it does for the caller.
		if err := coremessage.ReplyRoutes(original.Envelope, candidate); err != nil {
			reason := coremessage.ReasonExplicitReplyCorrelation
			if errors.Is(err, coremessage.ErrReplyConversationChanged) {
				reason = coremessage.ReasonExplicitReplyConversationChanged
			}
			return &ReplyConflictError{Previous: previous, Reason: reason}
		}
		if !original.Envelope.Deadline.After(s.clock()) || !deadline.After(s.clock()) {
			return &ReplyConflictError{Previous: previous, Reason: "explicit-reply-deadline-expired"}
		}
		envelope := candidate
		if envelope.Deadline.After(original.Envelope.Deadline) {
			return &ReplyConflictError{Previous: previous, Reason: "explicit-reply-deadline-extended"}
		}
		if err := coremessage.ValidateReply(original.Envelope, envelope); err != nil {
			return err
		}
		delivery, changed := coremessage.Reduce(coremessage.Delivery{}, envelope, coremessage.Event{Kind: coremessage.EventAccept,
			MessageRef: envelope.MessageRef, ConversationRef: envelope.ConversationRef, Target: envelope.Target, ObservedAt: envelope.AcceptedAt})
		if !changed {
			return coremessage.EnvelopeRefusal(coremessage.ReasonQualificationInvalid,
				"the accept event is not admissible for this reply envelope")
		}
		out = Record{Envelope: envelope, Delivery: delivery, Adapter: adapterForTarget(envelope.Target)}
		// A first attempt is a new acceptance rather than recovery, so it makes
		// room under the same rule an accepted message does, pinning the original
		// and every attempt already stored against it. Recovery never removes or
		// resets an old attempt to make room.
		now := s.clock()
		var reclaimed []reclaimedRecord
		if !attempted {
			state.Records, reclaimed = pruneRecords(state.Records, now, encodedRecordBytes(out), s.agentExists, originalRef)
		}
		if len(state.Records) >= maxRecords {
			return capacityError(state.Records)
		}
		state.Records = append(state.Records, out)
		if err := s.writeLocked(state, newHistoryRecords(reclaimed, now)); err != nil {
			return err
		}
		created = true
		return nil
	})
	return out, created, err
}

func replyEnvelope(original coremessage.Envelope, messageRef, payload string, source, target coremessage.Route, acceptedAt, deadline time.Time) coremessage.Envelope {
	return coremessage.Envelope{Version: coremessage.Version, MessageRef: messageRef,
		ConversationRef: original.ConversationRef, ReplyTo: original.MessageRef, Source: source, Target: target,
		Authority: coremessage.PeerAuthority(), Payload: payload, AcceptedAt: acceptedAt.UTC(), Deadline: deadline.UTC()}
}

func (s *Store) Apply(messageRef string, event coremessage.Event) (Record, bool, error) {
	return s.apply(messageRef, event, nil)
}

// ApplyUnchanged applies an event judged from read only while the record still
// has the state and target that were read; otherwise it returns the record as
// it is now.
func (s *Store) ApplyUnchanged(read Record, event coremessage.Event) (Record, bool, error) {
	return s.apply(read.Envelope.MessageRef, event, func(now Record) bool {
		return now.Delivery.State == read.Delivery.State && now.Delivery.Reason == read.Delivery.Reason &&
			now.HandoffObserved == read.HandoffObserved && now.Envelope.Target == read.Envelope.Target
	})
}

func (s *Store) apply(messageRef string, event coremessage.Event, only func(Record) bool) (Record, bool, error) {
	var out Record
	var changed bool
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		for i := range state.Records {
			if state.Records[i].Envelope.MessageRef != messageRef {
				continue
			}
			if only != nil && !only(state.Records[i]) {
				out = state.Records[i]
				return nil
			}
			next, didChange := coremessage.Reduce(state.Records[i].Delivery, state.Records[i].Envelope, event)
			if didChange {
				state.Records[i].Delivery = next
				if err := s.writeLocked(state, nil); err != nil {
					return err
				}
				changed = true
			}
			out = state.Records[i]
			return nil
		}
		return ErrNotFound
	})
	return out, changed, err
}

// MarkHandoff durably remembers the provider-private point after which a lost
// receipt is ambiguous. It does not invent a public lifecycle state: the
// public reducer remains accepted|held -> terminal.
func (s *Store) MarkHandoff(messageRef string) (Record, bool, error) {
	var out Record
	var changed bool
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		for i := range state.Records {
			record := &state.Records[i]
			if record.Envelope.MessageRef != messageRef {
				continue
			}
			if record.Adapter != "claude-coordination" {
				return fmt.Errorf("agent message %q has no provider handoff phase", messageRef)
			}
			if !record.Delivery.State.Terminal() && !record.HandoffObserved {
				record.HandoffObserved = true
				if err := s.writeLocked(state, nil); err != nil {
					return err
				}
				changed = true
			}
			out = *record
			return nil
		}
		return ErrNotFound
	})
	return out, changed, err
}

// MarkHandoffMatching is MarkHandoff for a caller holding the envelope. It
// verifies the stored attempt is the same retry on adapter and records the
// handoff under one lock, so no other writer lands between check and write.
// A missing or different attempt is coremessage.ErrInvalidEnvelope.
func (s *Store) MarkHandoffMatching(envelope coremessage.Envelope, adapter string) (Record, bool, error) {
	var out Record
	var changed bool
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		record, err := matchingRecord(&state, envelope, adapter)
		if err != nil {
			return err
		}
		if !record.Delivery.State.Terminal() && !record.HandoffObserved {
			record.HandoffObserved = true
			if err := s.writeLocked(state, nil); err != nil {
				return err
			}
			changed = true
		}
		out = *record
		return nil
	})
	return out, changed, err
}

// ApplyMatching is Apply for a caller holding the envelope, with the same
// single-lock check as MarkHandoffMatching.
func (s *Store) ApplyMatching(envelope coremessage.Envelope, adapter string, event coremessage.Event) (Record, bool, error) {
	var out Record
	var changed bool
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		record, err := matchingRecord(&state, envelope, adapter)
		if err != nil {
			return err
		}
		if next, didChange := coremessage.Reduce(record.Delivery, record.Envelope, event); didChange {
			record.Delivery = next
			if err := s.writeLocked(state, nil); err != nil {
				return err
			}
			changed = true
		}
		out = *record
		return nil
	})
	return out, changed, err
}

func matchingRecord(state *diskState, envelope coremessage.Envelope, adapter string) (*Record, error) {
	for i := range state.Records {
		record := &state.Records[i]
		if record.Envelope.MessageRef != envelope.MessageRef {
			continue
		}
		if record.Adapter != adapter || !record.Envelope.SameRetry(envelope) {
			return nil, coremessage.EnvelopeRefusal(coremessage.ReasonCorrelationInvalid,
				"a stored record with this messageRef has a different adapter or envelope")
		}
		return record, nil
	}
	return nil, coremessage.EnvelopeRefusal(coremessage.ReasonCorrelationInvalid, "no stored record has this messageRef")
}

// Status expires an unclaimed pre-handoff record at its broker deadline. A
// terminal record is returned unchanged, and payload remains available only to
// the private caller which decides its public projection.
func (s *Store) Status(messageRef string, now time.Time) (Record, bool, error) {
	record, found, err := s.Get(messageRef)
	if err != nil || !found || record.Delivery.State.Terminal() || record.Envelope.Deadline.After(now) {
		return record, found, err
	}
	event := deadlineEvent(record, now)
	record, _, err = s.Apply(messageRef, event)
	return record, true, err
}

// Claim returns the oldest compatible full envelope and commits delivered in
// the same file lock. It is the Codex safe boundary: target self read, not model
// processing, reply, user input, or app-server history mutation.
func (s *Store) Claim(target coremessage.Route, now time.Time) (Record, bool, error) {
	if !target.Valid() {
		return Record{}, false, coremessage.EnvelopeRefusal(coremessage.ReasonRouteInvalid,
			"claim target is not a valid Agent route")
	}
	var out Record
	var claimed bool
	err := s.withLock(func() error {
		state, err := s.loadLocked()
		if err != nil {
			return err
		}
		changed := false
		for i := range state.Records {
			record := &state.Records[i]
			if record.Adapter == "codex-inbox" && record.Envelope.Target.Same(target) &&
				!record.Delivery.State.Terminal() && !record.Envelope.Deadline.After(now) {
				next, didChange := coremessage.Reduce(record.Delivery, record.Envelope, deadlineEvent(*record, now))
				if didChange {
					record.Delivery, changed = next, true
				}
			}
		}
		order := make([]int, len(state.Records))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(i, j int) bool {
			return state.Records[order[i]].Envelope.AcceptedAt.Before(state.Records[order[j]].Envelope.AcceptedAt)
		})
		for _, index := range order {
			record := &state.Records[index]
			if record.Adapter != "codex-inbox" || (record.Delivery.State != coremessage.StateAccepted && record.Delivery.State != coremessage.StateHeld) ||
				!record.Envelope.Target.Same(target) {
				continue
			}
			next, didChange := coremessage.Reduce(record.Delivery, record.Envelope, coremessage.Event{
				Kind: coremessage.EventDeliver, MessageRef: record.Envelope.MessageRef,
				ConversationRef: record.Envelope.ConversationRef, Target: record.Envelope.Target,
				Reason: "target-self-claim", ObservedAt: now,
			})
			if didChange {
				record.Delivery = next
				out, changed, claimed = *record, true, true
			}
			break
		}
		if changed {
			return s.writeLocked(state, nil)
		}
		return nil
	})
	return out, claimed, err
}

func deadlineEvent(record Record, now time.Time) coremessage.Event {
	kind, reason, unknown := coremessage.EventExpire, "deadline-expired", false
	if record.HandoffObserved {
		kind, reason, unknown = coremessage.EventFail, "provider-handoff-outcome-unknown", true
	}
	return coremessage.Event{Kind: kind, MessageRef: record.Envelope.MessageRef,
		ConversationRef: record.Envelope.ConversationRef, Target: record.Envelope.Target,
		Reason: reason, ObservedAt: now, OutcomeUnknown: unknown}
}

func (s *Store) clock() time.Time {
	if s == nil || s.now == nil {
		return time.Now().UTC()
	}
	return s.now().UTC()
}

func (s *Store) withLock(fn func() error) error {
	if s == nil || s.path == "" {
		return errors.New("agent message store path is empty")
	}
	dir := filepath.Dir(s.path)
	if err := localstate.EnsurePrivateDir(dir); err != nil {
		return err
	}
	lock, err := os.OpenFile(s.path+".flock", os.O_CREATE|os.O_RDWR, localstate.PrivateFileMode) // #nosec G304 -- private store sibling.
	if err != nil {
		return err
	}
	defer lock.Close()
	operation := unix.LOCK_EX
	if s.nonblocking || s.lockWait > 0 {
		operation |= unix.LOCK_NB
	}
	if err := s.flock(int(lock.Fd()), operation); err != nil {
		if lockBusy(err) {
			return ErrBusy
		}
		return err
	}
	defer unix.Flock(int(lock.Fd()), unix.LOCK_UN) //nolint:errcheck -- releasing an owned advisory lock.
	if s.hooks.afterLock != nil {
		s.hooks.afterLock()
	}
	return fn()
}

// flock retries a non-blocking attempt until the view's bound. The deadline
// uses the monotonic wall clock, never the injectable record clock.
func (s *Store) flock(fd, operation int) error {
	err := unix.Flock(fd, operation)
	if s.nonblocking || s.lockWait <= 0 {
		return err
	}
	deadline := time.Now().Add(s.lockWait)
	for lockBusy(err) && time.Now().Before(deadline) {
		time.Sleep(lockRetryInterval)
		err = unix.Flock(fd, operation)
	}
	return err
}

func lockBusy(err error) bool {
	return errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN)
}

func (s *Store) loadLocked() (diskState, error) {
	data, err := os.ReadFile(s.path) // #nosec G304 -- explicit private store path.
	if errors.Is(err, os.ErrNotExist) {
		return diskState{Version: storeVersion}, nil
	}
	if err != nil {
		return diskState{}, err
	}
	return decodeState(data)
}

// decodeState is the whole store decode and validation, shared by the locked
// writers and the lock-free archive reader so both accept exactly the same
// files. It touches no file.
func decodeState(data []byte) (diskState, error) {
	if len(data) == 0 || len(data) > maxStoreBytes {
		return diskState{}, ErrMalformedStore
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var state diskState
	if decoder.Decode(&state) != nil || (state.Version != storeVersion && state.Version != legacyStoreVersion &&
		state.Version != operatorStoreVersion) || len(state.Records) > maxRecords {
		return diskState{}, ErrMalformedStore
	}
	// An origin exists only from version 3 on. Finding one in an older file
	// means a writer that did not follow storeVersionFor, not a record to keep.
	if state.Version != operatorStoreVersion {
		for _, record := range state.Records {
			if record.Envelope.Origin != (coremessage.Origin{}) {
				return diskState{}, ErrMalformedStore
			}
		}
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return diskState{}, ErrMalformedStore
	}
	if state.Version == legacyStoreVersion {
		for i := range state.Records {
			if state.Records[i].Envelope.Version != 1 {
				return diskState{}, ErrMalformedStore
			}
			state.Records[i].Envelope.Version = coremessage.Version
			state.Records[i].Envelope.Source.Incarnation = "legacy-unqualified-" + state.Records[i].Envelope.Source.Provider
			state.Records[i].Envelope.Target.Incarnation = "legacy-unqualified-" + state.Records[i].Envelope.Target.Provider
		}
		state.Version = storeVersion
	}
	seen := make(map[string]bool, len(state.Records))
	for _, record := range state.Records {
		if !validRecord(record) || seen[record.Envelope.MessageRef] {
			return diskState{}, ErrMalformedStore
		}
		seen[record.Envelope.MessageRef] = true
	}
	return state, nil
}

func validRecord(record Record) bool {
	if record.Envelope.Validate() != nil || record.Delivery.MessageRef != record.Envelope.MessageRef ||
		record.Delivery.ConversationRef != record.Envelope.ConversationRef ||
		!record.Delivery.AcceptedAt.Equal(record.Envelope.AcceptedAt) {
		return false
	}
	if (record.Adapter == "codex-inbox") != (record.Envelope.Target.Provider == "codex") ||
		(record.Adapter == "claude-coordination") != (record.Envelope.Target.Provider == "claude") ||
		(record.HandoffObserved && record.Adapter != "claude-coordination") {
		return false
	}
	switch record.Delivery.State {
	case coremessage.StateAccepted, coremessage.StateHeld:
		return record.Delivery.TerminalAt.IsZero() && !record.Delivery.OutcomeUnknown
	case coremessage.StateDelivered, coremessage.StateRefused, coremessage.StateExpired, coremessage.StateStale:
		return !record.Delivery.TerminalAt.IsZero() && !record.Delivery.OutcomeUnknown
	case coremessage.StateFailed:
		return !record.Delivery.TerminalAt.IsZero()
	default:
		return false
	}
}

// storeVersionFor is the store write rule: version 3 only while at least one
// record is operator input, and version 2 otherwise, including once the last
// operator record is reclaimed. A helper from an older build still shares this
// file and refuses any version but 1 and 2 and any unknown field, and an Agent
// record serializes exactly as it did in version 2. So a store holding only
// Agent messages stays readable by that helper, and rolling back to a build
// that knows only version 2 stays safe until operator input is written.
func storeVersionFor(records []Record) int {
	for _, record := range records {
		if record.Envelope.Operator() {
			return operatorStoreVersion
		}
	}
	return storeVersion
}

func (s *Store) writeLocked(state diskState, history []historyRecord) error {
	state.Version = storeVersionFor(state.Records)
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > maxStoreBytes || len(state.Records) > maxRecords {
		return capacityError(state.Records)
	}
	dir := filepath.Dir(s.path)
	// Every write holds the store lock, which the kernel releases when its
	// holder dies, so a temp file seen here is one a dead write left.
	localstate.RemoveLockedTemps(dir, tempPrefix, s.hooks.removeTemp)
	tmp, err := os.CreateTemp(dir, tempPrefix+"*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		_ = tmp.Close()
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(localstate.PrivateFileMode); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// The history log is durable before the store commits, so a crash in this
	// window can duplicate a reclaimed record but cannot lose one.
	if err := s.appendHistoryLocked(history); err != nil {
		return err
	}
	if s.hooks.beforeRename != nil {
		if err := s.hooks.beforeRename(); err != nil {
			return err
		}
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return err
	}
	committed = true
	localstate.RepairPrivateFile(s.path)
	return syncDir(dir)
}

// syncDir makes a new or renamed directory entry durable. A filesystem that
// refuses the fsync is reported as a success because the entry is not this
// process's to repair.
func syncDir(dir string) error {
	directory, err := os.Open(dir) // #nosec G304 -- withLock validated this exact parent as a private directory.
	if err != nil {
		return nil
	}
	if syncErr := directory.Sync(); syncErr != nil && !errors.Is(syncErr, fs.ErrInvalid) && !errors.Is(syncErr, fs.ErrPermission) {
		_ = directory.Close()
		return syncErr
	}
	_ = directory.Close()
	return nil
}

// pruneRecords returns the records the store keeps and the ones it reclaimed.
// Reclaiming is not deleting: every returned record is written to the history
// log before the caller's store write commits.
// pinned names refs the caller must keep whatever their delivery state: the
// reply path pins the original it is answering, so making room for a first
// attempt never reclaims the correlation that attempt depends on.
// Before any reclaim decision it expires every non-terminal record whose
// deadline has passed, with the same deadline event Status and Claim use,
// observed at now; those records then follow the terminal rules below.
//
// incoming is the encoded size of the record about to be added.
// agentExists may be nil. It is asked only at capacity; a message whose target
// Agent is gone has nobody left to answer it and gets no reply protection.
func pruneRecords(records []Record, now time.Time, incoming int, agentExists func() func(string) bool, pinned ...string) ([]Record, []reclaimedRecord) {
	for i := range records {
		if records[i].Delivery.State.Terminal() || records[i].Envelope.Deadline.After(now) {
			continue
		}
		if next, changed := coremessage.Reduce(records[i].Delivery, records[i].Envelope, deadlineEvent(records[i], now)); changed {
			records[i].Delivery = next
		}
	}
	// An original and its attempts form one durable idempotency boundary.
	// Reclaim the whole connected group or keep it: removing only an attempt
	// could authorize a duplicate reply after reload. A non-terminal or pinned
	// member, including an independently reply-protected attempt, keeps its group.
	protected := replyProtectedRecords(records, now, nil, pinned...)
	groups := replyRecordGroups(records)
	cutoff := now.Add(-terminalRetention)
	removed := make(map[int]string)
	remaining, size := len(records), storeByteFrame+incoming+outcomeByteRoom
	sizes := make([]int, len(records))
	for i := range records {
		sizes[i] = encodedRecordBytes(records[i])
		if !records[i].Delivery.State.Terminal() {
			sizes[i] += outcomeByteRoom
		}
		size += sizes[i]
	}
	remove := func(i int, reason string) {
		removed[i] = reason
		remaining--
		size -= sizes[i]
	}
	full := func(headroom int) bool {
		return remaining >= maxRecords-headroom || size > maxStoreBytes
	}
	for _, group := range groups {
		old := true
		for _, i := range group {
			record := records[i]
			if protected[record.Envelope.MessageRef] || !record.Delivery.State.Terminal() ||
				record.Delivery.TerminalAt.IsZero() || !record.Delivery.TerminalAt.Before(cutoff) {
				old = false
				break
			}
		}
		if old {
			for _, i := range group {
				remove(i, reclaimRetention)
			}
		}
	}
	if full(0) && agentExists != nil {
		if exists := agentExists(); exists != nil {
			protected = replyProtectedRecords(records, now, exists, pinned...)
		}
	}
	// At capacity, visit groups by their oldest terminal member's AcceptedAt.
	// Records outside the per-target protection set still follow the existing
	// oldest-terminal-first policy, and are not reclaimed until room is needed.
	sort.SliceStable(groups, func(i, j int) bool {
		oldest := func(group []int) time.Time {
			at := records[group[0]].Envelope.AcceptedAt
			for _, index := range group[1:] {
				if records[index].Envelope.AcceptedAt.Before(at) {
					at = records[index].Envelope.AcceptedAt
				}
			}
			return at
		}
		return oldest(groups[i]).Before(oldest(groups[j]))
	})
	for _, group := range groups {
		if !full(0) {
			break
		}
		eligible := true
		for _, i := range group {
			if removed[i] != "" || protected[records[i].Envelope.MessageRef] || !records[i].Delivery.State.Terminal() {
				eligible = false
				break
			}
		}
		if eligible {
			for _, i := range group {
				remove(i, reclaimCapacity)
			}
		}
	}
	if full(0) {
		reclaimDelivered(records, removed, pinned, func() bool { return full(capacityHeadroom) },
			func(i int) { remove(i, reclaimCapacity) })
	}
	var reclaimed []reclaimedRecord
	out := records[:0]
	for i, record := range records {
		if reason := removed[i]; reason != "" {
			reclaimed = append(reclaimed, reclaimedRecord{Record: record, Reason: reason})
		} else {
			out = append(out, record)
		}
	}
	return out, reclaimed
}

// reclaimDelivered gives up reply protection, oldest record first, while more
// reports that room is still needed: protection is bounded per target, so
// enough targets together can protect the whole store, and a finished message
// must never refuse a new one. Only terminal, unpinned records go.
//
// A record goes only after the original it answers, so an original never stays
// behind without an attempt made against it and cannot authorize a second
// reply. An original that went is unknown to the store, which refuses a reply
// to it. Going one record at a time, rather than by group, keeps the newest
// messages of a long conversation answerable.
func reclaimDelivered(records []Record, removed map[int]string, pinned []string, more func() bool, remove func(int)) {
	byRef := make(map[string]int, len(records))
	order := make([]int, len(records))
	for i, record := range records {
		byRef[record.Envelope.MessageRef] = i
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return records[order[i]].Envelope.AcceptedAt.Before(records[order[j]].Envelope.AcceptedAt)
	})
	// An attempt can carry an earlier time than its original when the clock
	// stepped back, so passes repeat until one finds nothing.
	for progressed := true; progressed; {
		progressed = false
		for _, i := range order {
			if !more() {
				return
			}
			if removed[i] != "" || !records[i].Delivery.State.Terminal() || slices.Contains(pinned, records[i].Envelope.MessageRef) {
				continue
			}
			if original, stored := byRef[records[i].Envelope.ReplyTo]; stored && removed[original] == "" {
				continue
			}
			remove(i)
			progressed = true
		}
	}
}

// encodedRecordBytes is what one record adds to the store file. A record that
// does not encode counts nothing here and fails the write itself.
func encodedRecordBytes(record Record) int {
	data, err := json.Marshal(record)
	if err != nil {
		return 0
	}
	return len(data) + 1
}

// replyProtectedRecords bounds Claude delivered-message reply correlation by
// target Agent, independent of route generation. Self messages have no peer
// to answer, and neither has a target that exists reports as gone; a nil exists
// means that is not known. Equal acceptance times use the immutable ref for a
// stable choice.
func replyProtectedRecords(records []Record, now time.Time, exists func(string) bool, pinned ...string) map[string]bool {
	protected := make(map[string]bool)
	for _, ref := range pinned {
		if ref != "" {
			protected[ref] = true
		}
	}
	var candidates []Record
	for _, record := range records {
		envelope := record.Envelope
		if envelope.Target.Provider == "claude" && envelope.Source.AgentUID != envelope.Target.AgentUID &&
			(exists == nil || exists(envelope.Target.AgentUID)) &&
			envelope.Deadline.After(now) && record.Delivery.State == coremessage.StateDelivered {
			candidates = append(candidates, record)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i].Envelope, candidates[j].Envelope
		if a.AcceptedAt.Equal(b.AcceptedAt) {
			return a.MessageRef < b.MessageRef
		}
		return a.AcceptedAt.After(b.AcceptedAt)
	})
	counts := make(map[string]int)
	for _, record := range candidates {
		target := record.Envelope.Target.AgentUID
		if counts[target] < maxReplyProtectedPerTarget {
			protected[record.Envelope.MessageRef] = true
			counts[target]++
		}
	}
	return protected
}

// replyRecordGroups joins only correlations whose original is still stored.
// Walking both directions also preserves multi-step reply chains and pins on
// attempts, regardless of the on-disk record order.
func replyRecordGroups(records []Record) [][]int {
	byRef := make(map[string]int, len(records))
	for i, record := range records {
		byRef[record.Envelope.MessageRef] = i
	}
	edges := make([][]int, len(records))
	for i, record := range records {
		if parent, ok := byRef[record.Envelope.ReplyTo]; ok {
			edges[i] = append(edges[i], parent)
			edges[parent] = append(edges[parent], i)
		}
	}
	seen := make([]bool, len(records))
	var groups [][]int
	for i := range records {
		if seen[i] {
			continue
		}
		seen[i] = true
		group := []int{i}
		for next := 0; next < len(group); next++ {
			for _, index := range edges[group[next]] {
				if !seen[index] {
					seen[index] = true
					group = append(group, index)
				}
			}
		}
		groups = append(groups, group)
	}
	return groups
}

// The caller supplies the records admission cannot reclaim on this path.
// Recovery deliberately does not prune, so all its existing receipts count.
// The diagnostic contains Agent refs and counts only, never message payloads.
func capacityError(records []Record) error {
	counts := make(map[string]int)
	target, count := "", 0
	for _, record := range records {
		uid := record.Envelope.Target.AgentUID
		counts[uid]++
		if counts[uid] > count || (counts[uid] == count && uid < target) {
			target, count = uid, counts[uid]
		}
	}
	return fmt.Errorf("%w: target=%s records=%d", ErrCapacity, target, count)
}
