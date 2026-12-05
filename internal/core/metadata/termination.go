package metadata

import (
	"crypto/rand"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// generationEntropyBytes is the random payload behind one activation
// generation. It is the same width as a uid payload: a generation is compared
// for exact equality by an independently running supervisor, so a value that
// could be guessed or replayed would let a stale process overwrite the current
// binding's evidence.
const generationEntropyBytes = 16

// NewGeneration mints one opaque activation generation.
//
// A generation names one *materialization* of a Pane, not the Pane. The uid
// survives kill/recreate and resume; the generation does not, and that is the
// whole point: a receipt carries the generation it was launched with, so a
// receipt from the process a resume replaced can be recognized as stale instead
// of being applied to the Pane that now holds the uid.
func NewGeneration() (string, error) {
	buf := make([]byte, generationEntropyBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("metadata: read activation generation entropy: %w", err)
	}
	return generationPrefix + strings.ToLower(uidEncoding.EncodeToString(buf)), nil
}

const generationPrefix = "gen-"

// GenerationLen is the length of every generation NewGeneration mints.
func GenerationLen() int {
	return len(generationPrefix) + uidEncoding.EncodedLen(generationEntropyBytes)
}

// TerminationSource is the closed provenance vocabulary of one receipt.
//
// It is deliberately not caller-supplied free text. Provenance decides whether
// a receipt may claim intent, and an open string here would let anything that
// can write the registry manufacture "the operator asked for this".
type TerminationSource string

const (
	// TerminationSourceSupervisor is the managed process supervisor that
	// actually reaped the child and read its wait status.
	TerminationSourceSupervisor TerminationSource = "supervisor"
	// TerminationSourceControlAction is a canonical control-plane lifecycle
	// action recording its own intent before it mutates anything live.
	TerminationSourceControlAction TerminationSource = "control-action"
	// TerminationSourceReconcile is the exit reconciliation pass reporting that
	// it re-observed the exact host, found a managed runtime object gone, and
	// found no receipt that explains it.
	//
	// It is the only source that may claim TerminationUnknown, and unknown is
	// the only thing it may claim. That pairing is what keeps "nobody proved
	// anything" from being writable by the two sources that *do* observe
	// something: a supervisor that reaped a child and a control action that
	// stated its intent both know more than this, and a build that let either
	// of them file an unknown receipt could erase real evidence with it.
	TerminationSourceReconcile TerminationSource = "reconcile"
)

// ValidTerminationSource reports whether source is in the closed set.
func ValidTerminationSource(source TerminationSource) bool {
	switch source {
	case TerminationSourceSupervisor, TerminationSourceControlAction, TerminationSourceReconcile:
		return true
	default:
		return false
	}
}

// TerminationClassification is the closed evidence vocabulary.
//
// The six values are not a severity ladder, they are six different *kinds of
// proof*. Intentional and Interrupted mean a canonical control action said so
// in writing before it acted. Normal and Abnormal mean a supervisor actually
// reaped the child and read its wait status. Unknown means nothing proved
// anything, and it is a legal, expected answer rather than a failure.
type TerminationClassification string

const (
	// TerminationIntentional is a canonical delete action's own record of its
	// intent. Only TerminationSourceControlAction may carry it.
	TerminationIntentional TerminationClassification = "intentional"
	// TerminationInterrupted records that an exact Project stop interrupted a
	// currently Running Agent activation. It is committed before the runtime
	// session is killed and only a canonical control action may carry it.
	TerminationInterrupted TerminationClassification = "interrupted"
	// TerminationNormal is an observed exit status 0, or a process provider
	// exit following recorded owner shutdown intent. Owner shutdown preserves
	// the actual Wait exit code or signal, including non-zero results.
	//
	// This does not claim canonical deletion intent. A provider that exits 0 because the
	// operator typed a quit command and a provider that exits 0 because it
	// finished a batch produce byte-identical wait statuses, so promoting
	// exit 0 to "intentional" would invent evidence nobody produced.
	TerminationNormal TerminationClassification = "normal"
	// TerminationKilled is an observed external hangup. It says the managed
	// process was killed from outside its own exit path, but it deliberately
	// says nothing about whose intent caused that kill. A matching canonical
	// control-action receipt remains the only authority that can say
	// intentional.
	TerminationKilled TerminationClassification = "killed"
	// TerminationAbnormal is an observed non-zero exit status or a death by
	// signal.
	TerminationAbnormal TerminationClassification = "abnormal"
	// TerminationUnknown is an explicitly evidence-free record: the runtime
	// object is gone and no receipt explains why.
	//
	// It is a value rather than an absence precisely so that an absence is
	// never re-read as normality. Only TerminationSourceReconcile may write it,
	// and writing it is what makes the reconciliation idempotent: the second
	// pass over the same disappearance finds the same document already stored
	// and changes nothing.
	TerminationUnknown TerminationClassification = "unknown"
)

// validTerminationPairing reports whether one source may claim one
// classification.
//
// Two pairings are refused, and they are the two that would let a writer claim
// knowledge it does not have. Intentional is a statement about an operator's
// purpose, so only a canonical control action may make it. Unknown is a
// statement that nothing was observed, so only the reconciliation pass -- which
// observes exactly that -- may make it, and it may make nothing else.
func validTerminationPairing(source TerminationSource, classification TerminationClassification) bool {
	switch source {
	case TerminationSourceControlAction:
		return classification == TerminationIntentional || classification == TerminationInterrupted
	case TerminationSourceSupervisor:
		return classification == TerminationNormal || classification == TerminationAbnormal || classification == TerminationKilled
	case TerminationSourceReconcile:
		return classification == TerminationUnknown
	default:
		return false
	}
}

func validTerminationEvidenceShape(receipt TerminationEvidence) bool {
	if receipt.Classification != TerminationKilled {
		return true
	}
	return receipt.Source == TerminationSourceSupervisor && receipt.ExitCode == nil &&
		strings.EqualFold(strings.TrimSpace(receipt.Signal), "HUP")
}

// ValidTerminationClassification reports whether classification is in the
// closed set.
func ValidTerminationClassification(classification TerminationClassification) bool {
	switch classification {
	case TerminationIntentional, TerminationInterrupted, TerminationNormal, TerminationKilled, TerminationAbnormal, TerminationUnknown:
		return true
	default:
		return false
	}
}

// ClassifyProcessExit maps one reaped wait status without owner stop intent
// onto observed evidence. Process hosts may combine it with recorded Stop.
//
// signal is the empty string for a child that exited on its own. A signalled
// child is abnormal regardless of the code the platform reports alongside it,
// and exit status 0 is the only normal outcome.
func ClassifyProcessExit(exitCode int, signal string) TerminationClassification {
	if strings.EqualFold(strings.TrimSpace(signal), "HUP") {
		return TerminationKilled
	}
	if strings.TrimSpace(signal) != "" {
		return TerminationAbnormal
	}
	if exitCode == 0 {
		return TerminationNormal
	}
	return TerminationAbnormal
}

// Summary renders one stored receipt as a single compact operator-facing
// clause: the classification, the provenance that produced it, and the wait
// status when one was actually read.
//
// It carries no timestamp. Every surface that renders this already dates it in
// the unit that surface uses -- describe prints the absolute UTC instant, the
// columnar reads print a relative age -- and a clause that embedded one form
// would force the other surface to strip it back out.
func (t *TerminationEvidence) Summary() string {
	if t == nil || t.IsZero() {
		return ""
	}
	out := string(t.Classification) + "/" + string(t.Source)
	switch {
	case t.Signal != "":
		out += " signal=" + t.Signal
	case t.ExitCode != nil:
		out += " exit=" + strconv.Itoa(*t.ExitCode)
	}
	return out
}

// PaneActivation binds one Pane materialization to an opaque generation.
//
// RuntimeID is recorded for operator diagnostics only. tmux recycles `%N`
// handles, so the generation -- not the handle -- is what a receipt is matched
// against.
type PaneActivation struct {
	Kind        RuntimeKind        `json:"kind,omitempty"`
	Process     *ProcessActivation `json:"process,omitempty"`
	Generation  string             `json:"generation"`
	RuntimeID   string             `json:"runtimeID,omitempty"`
	AgentUID    string             `json:"agentUID,omitempty"`
	OperationID string             `json:"operationID,omitempty"`
	StartedAt   time.Time          `json:"startedAt,omitzero"`
	// Codex is the provider-native conversation/turn observed for exactly this
	// materialization. The durable conversation pointer remains on the Agent;
	// this refinement is nested under the generation so replacement clears it.
	Codex  *CodexActivationBinding  `json:"codex,omitempty"`
	Claude *ClaudeActivationBinding `json:"claude,omitempty"`
}

// CodexActivationBinding is the content-free native identity returned by the
// local app-server. TurnID is optional for an interactive create/resume that
// has not started a turn yet.
type CodexActivationBinding struct {
	ThreadID  string             `json:"threadId"`
	TurnID    string             `json:"turnId,omitempty"`
	Authority *CodexAuthorityRef `json:"authority,omitempty"`
}

// CodexAuthorityRef is the live authority namespace for one exact native
// binding. Epochs are local counters: StateDomainID, EndpointGenerationID and
// BrokerRuntimeID make equal numbers from another endpoint or restarted broker
// unambiguously foreign. A missing authority is legacy state, never authority
// for a current endpoint.
type CodexAuthorityRef struct {
	StateDomainID        string `json:"stateDomainID"`
	EndpointGenerationID string `json:"endpointGenerationID"`
	BrokerRuntimeID      string `json:"brokerRuntimeID"`
	ConnectionEpoch      uint64 `json:"connectionEpoch"`
	BindingEpoch         uint64 `json:"bindingEpoch"`
}

// Valid reports whether the complete composite authority is available.
func (r CodexAuthorityRef) Valid() bool {
	return ValidCodexIdentityToken(r.StateDomainID) &&
		ValidCodexIdentityToken(r.EndpointGenerationID) &&
		ValidCodexIdentityToken(r.BrokerRuntimeID) &&
		r.ConnectionEpoch != 0 && r.BindingEpoch != 0
}

// Endpoint returns the durable endpoint portion of this live authority.
func (r CodexAuthorityRef) Endpoint() CodexEndpointRef {
	return CodexEndpointRef{StateDomainID: r.StateDomainID, EndpointGenerationID: r.EndpointGenerationID}
}

// Authorizes requires an exact five-dimensional match. A partial or legacy
// value returns false even when the numeric epochs happen to be equal.
func (r CodexAuthorityRef) Authorizes(presented CodexAuthorityRef) bool {
	return r.Valid() && presented.Valid() && r == presented
}

// IsZero lets registry documents written before activation generations existed
// re-encode without the additive block.
func (a PaneActivation) IsZero() bool {
	return a.Kind == "" && a.Process == nil && a.Generation == "" && a.RuntimeID == "" && a.AgentUID == "" &&
		a.OperationID == "" && a.StartedAt.IsZero() && a.Codex == nil && a.Claude == nil
}

// Clone returns an activation record whose provider binding cannot alias the
// source Registry snapshot.
func (a PaneActivation) Clone() PaneActivation {
	out := a
	if a.Process != nil {
		process := *a.Process
		out.Process = &process
	}
	if a.Claude != nil {
		binding := *a.Claude
		if binding.Registration != nil {
			registration := *binding.Registration
			binding.Registration = &registration
		}
		out.Claude = &binding
	}
	if a.Codex != nil {
		binding := *a.Codex
		if a.Codex.Authority != nil {
			authority := *a.Codex.Authority
			binding.Authority = &authority
		}
		out.Codex = &binding
	}
	return out
}

// TerminationEvidence is the minimal durable record of why one managed process
// stopped.
//
// It is a pointer field with omitempty everywhere it is stored, which is the
// entire read-compatibility story: a registry written before this field existed
// decodes to nil, a nil value re-encodes to an absent key, and the document
// round-trips byte-identically. The block itself was additive inside
// schemaVersion 1. SchemaVersion 3 later closes its vocabulary over the new
// interrupted/control-action pair so older writers reject that document
// fail-closed instead of silently replacing the receipt.
//
// It carries no command text, no pane content, and no provider conversation
// data. Everything here is either a closed vocabulary value, a uid this build
// minted, or a numeric wait status.
type TerminationEvidence struct {
	Source         TerminationSource         `json:"source"`
	Classification TerminationClassification `json:"classification"`
	ObservedAt     time.Time                 `json:"observedAt,omitzero"`
	PaneUID        string                    `json:"paneUID,omitempty"`
	AgentUID       string                    `json:"agentUID,omitempty"`
	Generation     string                    `json:"generation,omitempty"`
	// ExitCode is a pointer so "exited with status 0" and "never exited on its
	// own" are different documents rather than the same zero value.
	ExitCode    *int   `json:"exitCode,omitempty"`
	Signal      string `json:"signal,omitempty"`
	OperationID string `json:"operationID,omitempty"`
}

// PaneTeardownEvidence pairs one exact pane-exited event with a later exact
// window-unlinked event without parsing Pane content or treating absence as
// authority. Every identity is current-generation and socket scoped.
type PaneTeardownEvidence struct {
	SocketIdentity   string                    `json:"socketIdentity"`
	RuntimeSessionID string                    `json:"runtimeSessionID"`
	RuntimePaneID    string                    `json:"runtimePaneID"`
	RuntimeWindowID  string                    `json:"runtimeWindowID"`
	WindowUID        string                    `json:"windowUID"`
	RootKind         Kind                      `json:"rootKind"`
	RootUID          string                    `json:"rootUID"`
	Generation       string                    `json:"generation"`
	Classification   TerminationClassification `json:"classification"`
	ObservedAt       time.Time                 `json:"observedAt"`
}

// Clone returns an independent teardown record.
func (e *PaneTeardownEvidence) Clone() *PaneTeardownEvidence {
	if e == nil {
		return nil
	}
	out := *e
	return &out
}

// IsZero reports an entirely empty receipt.
func (t TerminationEvidence) IsZero() bool {
	return t.Source == "" && t.Classification == "" && t.ObservedAt.IsZero() &&
		t.PaneUID == "" && t.AgentUID == "" && t.Generation == "" &&
		t.ExitCode == nil && t.Signal == "" && t.OperationID == ""
}

// Clone returns a deep copy, including the exit-code pointer.
func (t *TerminationEvidence) Clone() *TerminationEvidence {
	if t == nil {
		return nil
	}
	out := *t
	if t.ExitCode != nil {
		code := *t.ExitCode
		out.ExitCode = &code
	}
	return &out
}

// sameEvidence reports whether two receipts say exactly the same thing.
func sameEvidence(a, b *TerminationEvidence) bool {
	switch {
	case a == nil && b == nil:
		return true
	case a == nil || b == nil:
		return false
	}
	if a.Source != b.Source || a.Classification != b.Classification ||
		a.PaneUID != b.PaneUID || a.AgentUID != b.AgentUID ||
		a.Generation != b.Generation || a.Signal != b.Signal ||
		a.OperationID != b.OperationID {
		return false
	}
	switch {
	case a.ExitCode == nil && b.ExitCode == nil:
		return true
	case a.ExitCode == nil || b.ExitCode == nil:
		return false
	default:
		return *a.ExitCode == *b.ExitCode
	}
}

// PaneActivationOptions is the input to one generation issue.
type PaneActivationOptions struct {
	// Generation is the opaque value the launched process will quote back.
	Generation string
	// RuntimeID is the exact tmux pane handle at issue time, for diagnostics.
	RuntimeID string
	// AgentUID is set for an Agent-managed Pane and empty for a shell Pane.
	AgentUID string
	// OperationID labels the create/resume transaction that issued it.
	OperationID string
}

// RecordPaneActivation stamps a new activation generation onto one Pane.
//
// Issuing a generation clears any receipt the previous materialization left
// behind. A Pane that has just been relaunched has no termination evidence, and
// keeping the old receipt visible would present a dead process's exit status as
// the current one's.
func (m Mutator) RecordPaneActivation(reg *Registry, paneUID string, opts PaneActivationOptions) (Pane, error) {
	const op = "record pane activation"

	generation := strings.TrimSpace(opts.Generation)
	if generation == "" {
		return Pane{}, inputErr(op, ErrInvalidRegistry, "activation generation must not be empty")
	}
	pane, ok := reg.Pane(paneUID)
	if !ok {
		return Pane{}, stateErr(op, ErrNotFound, "pane %q does not exist", paneUID)
	}
	if agentUID := strings.TrimSpace(opts.AgentUID); agentUID != "" {
		if _, ok := reg.Agent(agentUID); !ok {
			return Pane{}, stateErr(op, ErrNotFound, "agent %q does not exist", agentUID)
		}
	}
	now := m.clock()().UTC()
	pane.Status.Activation = PaneActivation{
		Generation:  generation,
		RuntimeID:   strings.TrimSpace(opts.RuntimeID),
		AgentUID:    strings.TrimSpace(opts.AgentUID),
		OperationID: strings.TrimSpace(opts.OperationID),
		StartedAt:   now,
	}
	pane.Status.LastTermination = nil
	pane.Status.Teardown = nil
	if agentUID := strings.TrimSpace(opts.AgentUID); agentUID != "" {
		if agent, ok := reg.Agent(agentUID); ok {
			agent.Status.LastTermination = nil
		}
	}
	reg.UpdatedAt = now
	return pane.Clone(), nil
}

// TerminationOutcome is the result of offering one receipt to the registry.
//
// A refused receipt is not an error. Duplicate delivery, a receipt from a
// replaced generation, and a receipt naming a Pane that has since been deleted
// are all *expected* on this transport, and the honest answer to each of them
// is "nothing changed, here is why".
type TerminationOutcome struct {
	// Applied reports whether the registry now stores this receipt.
	Applied bool
	// Duplicate marks a receipt the registry already stores verbatim.
	Duplicate bool
	// Stale marks a receipt that lost a guard check.
	Stale bool
	// Reason is the operator-facing diagnostic for a refused receipt.
	Reason string
}

func staleTermination(format string, args ...any) TerminationOutcome {
	return TerminationOutcome{Stale: true, Reason: fmt.Sprintf(format, args...)}
}

// RecordTermination applies one receipt under the activation generation guard.
//
// The guards, in order, are the whole contract of this transport:
//
//   - the named Pane must still exist;
//   - the receipt's generation must be the Pane's *current* generation;
//   - a receipt naming an Agent must name the Agent that owns the Pane, and
//     that Agent's current pane binding must still be this Pane, except that a
//     same-generation supervisor receipt may refine the reconcile/unknown
//     evidence that already cleared this exact binding;
//   - a receipt the registry already stores verbatim changes nothing;
//   - recorded intent is sticky for its generation.
//
// The last one is not an optimization. A canonical delete records intent and
// then kills the live Pane; the supervisor watching that Pane sees its child
// die on a signal and reports abnormal. Letting the observation overwrite the
// intent would turn every deliberate deletion into a crash report.
//
// Nothing here changes an Agent phase, a paneRef, or a Pane's existence.
// Consuming this evidence is a separate concern with its own review.
func (m Mutator) RecordTermination(reg *Registry, receipt TerminationEvidence) (TerminationOutcome, error) {
	const op = "record termination"

	if !ValidTerminationSource(receipt.Source) {
		return TerminationOutcome{}, inputErr(op, ErrInvalidRegistry, "unsupported termination source %q", string(receipt.Source))
	}
	if !ValidTerminationClassification(receipt.Classification) {
		return TerminationOutcome{}, inputErr(op, ErrInvalidRegistry, "unsupported termination classification %q", string(receipt.Classification))
	}
	if !validTerminationPairing(receipt.Source, receipt.Classification) {
		return TerminationOutcome{}, inputErr(op, ErrInvalidRegistry,
			"source %q may not record %q termination", string(receipt.Source), string(receipt.Classification))
	}
	if !validTerminationEvidenceShape(receipt) {
		return TerminationOutcome{}, inputErr(op, ErrInvalidRegistry,
			"killed termination requires a supervisor SIGHUP wait status")
	}
	paneUID := strings.TrimSpace(receipt.PaneUID)
	if paneUID == "" {
		return TerminationOutcome{}, inputErr(op, ErrInvalidRegistry, "termination receipt must name a pane")
	}
	receipt.PaneUID = paneUID
	receipt.AgentUID = strings.TrimSpace(receipt.AgentUID)
	receipt.Generation = strings.TrimSpace(receipt.Generation)
	receipt.Signal = strings.TrimSpace(receipt.Signal)
	receipt.OperationID = strings.TrimSpace(receipt.OperationID)

	pane, ok := reg.Pane(paneUID)
	if !ok {
		return staleTermination("pane %q is not in the registry", paneUID), nil
	}
	if pane.Status.Activation.Generation != receipt.Generation {
		return staleTermination("receipt generation %q is not pane %s current generation %q",
			receipt.Generation, paneUID, pane.Status.Activation.Generation), nil
	}

	var agent *Agent
	if receipt.AgentUID != "" {
		owner := pane.Metadata.OwnerRef
		if owner == nil || owner.Kind != KindAgent || owner.UID != receipt.AgentUID {
			return staleTermination("pane %s is not owned by agent %q", paneUID, receipt.AgentUID), nil
		}
		found, ok := reg.Agent(receipt.AgentUID)
		if !ok {
			return staleTermination("agent %q is not in the registry", receipt.AgentUID), nil
		}
		if found.Status.PaneRef != paneUID && !mayRefineProjectedUnknown(*pane, *found, receipt) {
			return staleTermination("agent %s no longer binds pane %s", receipt.AgentUID, paneUID), nil
		}
		agent = found
	}

	if stored := pane.Status.LastTermination; stored != nil {
		if sameEvidence(stored, &receipt) {
			return TerminationOutcome{Duplicate: true, Reason: "receipt is already recorded verbatim"}, nil
		}
		if stored.Source == TerminationSourceControlAction && stored.Classification == TerminationInterrupted {
			return TerminationOutcome{
				Duplicate: true,
				Reason: fmt.Sprintf("pane %s already records interrupted control-action termination for generation %q operation %q",
					paneUID, receipt.Generation, stored.OperationID),
			}, nil
		}
		if stored.Source == TerminationSourceControlAction && stored.Classification == TerminationIntentional &&
			receipt.Classification != TerminationIntentional {
			return TerminationOutcome{
				Duplicate: true,
				Reason: fmt.Sprintf("pane %s already records %s control-action termination for generation %q",
					paneUID, stored.Classification, receipt.Generation),
			}, nil
		}
	}

	now := m.clock()().UTC()
	if receipt.ObservedAt.IsZero() {
		receipt.ObservedAt = now
	} else {
		receipt.ObservedAt = receipt.ObservedAt.UTC()
	}
	pane.Status.LastTermination = receipt.Clone()
	clearClaudeRegistration(pane)
	if agent != nil {
		agent.Status.LastTermination = receipt.Clone()
	}
	reg.UpdatedAt = now
	return TerminationOutcome{Applied: true}, nil
}

// mayRefineProjectedUnknown admits only the narrow async ordering where an
// absence pass ran before the supervisor's journal append became visible. It
// cannot admit a receipt from a resumed process: that Agent has a non-empty
// PaneRef to its new materialization. Ownership and activation generation have
// already been checked by RecordTermination before this predicate runs.
func mayRefineProjectedUnknown(pane Pane, agent Agent, receipt TerminationEvidence) bool {
	if receipt.Source != TerminationSourceSupervisor || agent.Status.PaneRef != "" {
		return false
	}
	paneReceipt := pane.Status.LastTermination
	agentReceipt := agent.Status.LastTermination
	return paneReceipt != nil && agentReceipt != nil &&
		paneReceipt.Source == TerminationSourceReconcile && paneReceipt.Classification == TerminationUnknown &&
		agentReceipt.Source == TerminationSourceReconcile && agentReceipt.Classification == TerminationUnknown &&
		paneReceipt.PaneUID == receipt.PaneUID && agentReceipt.PaneUID == receipt.PaneUID &&
		paneReceipt.AgentUID == receipt.AgentUID && agentReceipt.AgentUID == receipt.AgentUID &&
		paneReceipt.Generation == receipt.Generation && agentReceipt.Generation == receipt.Generation
}

// ObservePaneActivationRuntime records the exact tmux handle one activation
// generation was materialized onto.
//
// It is guarded by the generation rather than by the Pane uid alone: a handle
// observed for a generation the registry has already replaced describes a
// process that no longer holds the Pane, and writing it would make the
// diagnostic point at the wrong runtime object. A mismatch is a no-op.
func (m Mutator) ObservePaneActivationRuntime(reg *Registry, paneUID, generation, runtimeID string) (bool, error) {
	const op = "observe pane activation runtime"

	pane, ok := reg.Pane(paneUID)
	if !ok {
		return false, stateErr(op, ErrNotFound, "pane %q does not exist", paneUID)
	}
	generation = strings.TrimSpace(generation)
	runtimeID = strings.TrimSpace(runtimeID)
	if generation == "" || pane.Status.Activation.Generation != generation {
		return false, nil
	}
	if pane.Status.Activation.RuntimeID == runtimeID {
		return false, nil
	}
	pane.Status.Activation.RuntimeID = runtimeID
	reg.UpdatedAt = m.clock()().UTC()
	return true, nil
}

// ClearTermination removes a receipt this exact operation wrote.
//
// It is the compensating half of a control action that recorded its intent and
// then failed before carrying it out. The operation id guard is what makes the
// compensation safe: a receipt written by anything else -- another delete, a
// supervisor observing a real exit in the meantime -- is left alone, so a
// failed delete can never erase evidence it did not produce.
func (m Mutator) ClearTermination(reg *Registry, paneUID, operationID string) (bool, error) {
	const op = "clear termination"

	operationID = strings.TrimSpace(operationID)
	if operationID == "" {
		return false, inputErr(op, ErrInvalidRegistry, "clearing a termination receipt requires an operation id")
	}
	pane, ok := reg.Pane(paneUID)
	if !ok {
		return false, nil
	}
	cleared := false
	if stored := pane.Status.LastTermination; stored != nil && stored.OperationID == operationID {
		pane.Status.LastTermination = nil
		cleared = true
	}
	if owner := pane.Metadata.OwnerRef; owner != nil && owner.Kind == KindAgent {
		if agent, ok := reg.Agent(owner.UID); ok {
			if stored := agent.Status.LastTermination; stored != nil && stored.OperationID == operationID {
				agent.Status.LastTermination = nil
				cleared = true
			}
		}
	}
	if cleared {
		reg.UpdatedAt = m.clock()().UTC()
	}
	return cleared, nil
}
