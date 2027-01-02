package cli

import (
	"fmt"
	core "github.com/crevissepartners/projmux/internal/core/receipt"
	"github.com/crevissepartners/projmux/internal/i18n"
	"slices"
	"strings"
)

// Disposition is the primary Phase 0 classification of a current public or
// hidden route. Every current route carries exactly one disposition; the
// compatibility contract keeps orphan routes at zero for every later Phase.
type Disposition string

// The seven effect enums separate the independent resource-graph consequences
// of one executable route. They deliberately describe allowed outcomes rather
// than promises that every invocation mutates: preflight refusal is always a
// zero-effect outcome, and conditional routes such as create project may
// create or reuse the same schema-v3 graph.
type IdentityEffect = core.IdentityEffect
type AddressEffect = core.AddressEffect
type TopologyEffect = core.TopologyEffect
type DesiredStateEffect = core.DesiredStateEffect
type RuntimeEffect = core.RuntimeEffect
type FocusEffect = core.FocusEffect
type CardinalityEffect string

const (
	IdentityUnchanged = core.IdentityUnchanged
	IdentityCreated   = core.IdentityCreated
	IdentityReused    = core.IdentityReused
	IdentityRemoved   = core.IdentityRemoved
	IdentityReplaced  = core.IdentityReplaced
)

const (
	AddressUnchanged = core.AddressUnchanged
	AddressAllocated = core.AddressAllocated
	AddressRenamed   = core.AddressRenamed
	AddressReleased  = core.AddressReleased
)

const (
	TopologyUnchanged   = core.TopologyUnchanged
	TopologyEstablished = core.TopologyEstablished
	TopologyReparented  = core.TopologyReparented
	TopologyRemoved     = core.TopologyRemoved
	TopologyReplaced    = core.TopologyReplaced
)

const (
	DesiredStateUnchanged = core.DesiredStateUnchanged
	DesiredStateCreated   = core.DesiredStateCreated
	DesiredStateReused    = core.DesiredStateReused
	DesiredStateRemoved   = core.DesiredStateRemoved
	DesiredStateReplaced  = core.DesiredStateReplaced
)

const (
	RuntimeUnchanged        = core.RuntimeUnchanged
	RuntimeMaterialized     = core.RuntimeMaterialized
	RuntimeAlreadyLive      = core.RuntimeAlreadyLive
	RuntimeReparented       = core.RuntimeReparented
	RuntimeStopped          = core.RuntimeStopped
	RuntimePartiallyStopped = core.RuntimePartiallyStopped
	RuntimeAgentsStopped    = core.RuntimeAgentsStopped
	RuntimePreserved        = core.RuntimePreserved
)

const (
	FocusUnchanged          = core.FocusUnchanged
	FocusMovedCurrentClient = core.FocusMovedCurrentClient
	FocusAttachedCaller     = core.FocusAttachedCaller
)

const (
	CardinalityUnchanged  CardinalityEffect = "unchanged"
	CardinalityExactOne   CardinalityEffect = "exact-one"
	CardinalityOneOrMore  CardinalityEffect = "one-or-more"
	CardinalityZeroOrMore CardinalityEffect = "zero-or-more"
)

var (
	identityEffects = []IdentityEffect{IdentityUnchanged, IdentityCreated, IdentityReused, IdentityRemoved, IdentityReplaced}
	addressEffects  = []AddressEffect{AddressUnchanged, AddressAllocated, AddressRenamed, AddressReleased}
	topologyEffects = []TopologyEffect{TopologyUnchanged, TopologyEstablished, TopologyReparented, TopologyRemoved, TopologyReplaced}
	desiredEffects  = []DesiredStateEffect{DesiredStateUnchanged, DesiredStateCreated, DesiredStateReused, DesiredStateRemoved, DesiredStateReplaced}
	runtimeEffects  = []RuntimeEffect{RuntimeUnchanged, RuntimeMaterialized, RuntimeAlreadyLive, RuntimeReparented, RuntimeStopped, RuntimePartiallyStopped, RuntimeAgentsStopped, RuntimePreserved}
	focusEffects    = []FocusEffect{FocusUnchanged, FocusMovedCurrentClient, FocusAttachedCaller}
	cardinalities   = []CardinalityEffect{CardinalityUnchanged, CardinalityExactOne, CardinalityOneOrMore, CardinalityZeroOrMore}
)

// reasonNote documents --reason on every route that takes it.
const reasonNote = "`--reason <text>` records why this was done: one line of UTF-8, 1 to 200 bytes after trimming, without control characters; anything else is a usage error before the command changes or records anything, and `--dry-run` only checks it. It is kept as written in the record of this command and nothing reads it to decide anything. It is the caller's claim, not a verified fact; do not put secrets in it."

// creatorFlagNote documents --creator on every route that creates an Agent from
// argv.
const creatorFlagNote = "`--creator uid:<agent>` declares the Agent that created this one. It is recorded as `projmux.io/creator-basis=explicit` with `projmux.io/creator-agent` only when no pane or process chain is observed; a valid pane chain wins over process-chain, which wins over a declaration, and a different declaration is reported on stderr. A value that names no Agent refuses the create before anything changes. The record is provenance, never authentication."

// DomainEffectKind is the closed extension discriminant for effects outside
// the Projmux resource graph. Phase 0 introduces only the downstream delivery
// seam; it does not add a send route, reducer, receipt, or provider adapter.
type DomainEffectKind = core.DomainEffectKind

const DomainEffectAgentDelivery = core.DomainEffectAgentDelivery

var domainEffectKinds = []DomainEffectKind{DomainEffectAgentDelivery}

// DomainEffect declares one optional non-resource effect. Nil is the explicit
// null form used by current routes whose contract is fully described by the
// resource tuple in this Phase.
type DomainEffect struct {
	Kind DomainEffectKind
}

// AllowedEffects is the one seven-axis effect record carried by a Route. Each
// field is a non-empty closed set because one route can have conditional
// success outcomes (for example create versus reuse) without becoming two
// command rows.
type AllowedEffects struct {
	Identity     []IdentityEffect
	Address      []AddressEffect
	Topology     []TopologyEffect
	DesiredState []DesiredStateEffect
	Runtime      []RuntimeEffect
	Focus        []FocusEffect
	Cardinality  []CardinalityEffect
	DomainEffect *DomainEffect
}

func allowedEffects(
	identity []IdentityEffect,
	address []AddressEffect,
	topology []TopologyEffect,
	desired []DesiredStateEffect,
	runtime []RuntimeEffect,
	focus []FocusEffect,
	cardinality []CardinalityEffect,
) *AllowedEffects {
	return &AllowedEffects{
		Identity: identity, Address: address, Topology: topology,
		DesiredState: desired, Runtime: runtime, Focus: focus,
		Cardinality: cardinality,
	}
}

func unchangedEffects(cardinality CardinalityEffect) *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged},
		[]AddressEffect{AddressUnchanged},
		[]TopologyEffect{TopologyUnchanged},
		[]DesiredStateEffect{DesiredStateUnchanged},
		[]RuntimeEffect{RuntimeUnchanged},
		[]FocusEffect{FocusUnchanged},
		[]CardinalityEffect{cardinality},
	)
}

func agentDeliveryEffects(cardinality CardinalityEffect) *AllowedEffects {
	effects := unchangedEffects(cardinality)
	effects.DomainEffect = &DomainEffect{Kind: DomainEffectAgentDelivery}
	return effects
}

func createProjectEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityCreated, IdentityReused},
		[]AddressEffect{AddressAllocated, AddressUnchanged},
		[]TopologyEffect{TopologyEstablished, TopologyUnchanged},
		[]DesiredStateEffect{DesiredStateCreated, DesiredStateReused},
		[]RuntimeEffect{RuntimeUnchanged},
		[]FocusEffect{FocusUnchanged},
		[]CardinalityEffect{CardinalityExactOne},
	)
}

func createResourceEffects(cardinality CardinalityEffect) *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityCreated},
		[]AddressEffect{AddressAllocated},
		[]TopologyEffect{TopologyEstablished},
		[]DesiredStateEffect{DesiredStateCreated},
		[]RuntimeEffect{RuntimeMaterialized},
		[]FocusEffect{FocusUnchanged},
		[]CardinalityEffect{cardinality},
	)
}

func resumeAgentEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityReused, IdentityCreated},
		[]AddressEffect{AddressUnchanged, AddressAllocated},
		[]TopologyEffect{TopologyUnchanged, TopologyEstablished},
		[]DesiredStateEffect{DesiredStateUnchanged, DesiredStateCreated},
		[]RuntimeEffect{RuntimeMaterialized},
		[]FocusEffect{FocusUnchanged},
		[]CardinalityEffect{CardinalityExactOne},
	)
}

// personaAgentEffects is `agent persona attach|detach`: the Agent keeps its
// identity and name, its managed Pane is replaced when it was Running, its
// persona annotations are replaced, and its provider runtime is stopped and
// materialized again. An `unchanged` run and a dry run change nothing.
func personaAgentEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged, IdentityReused},
		[]AddressEffect{AddressUnchanged},
		[]TopologyEffect{TopologyUnchanged, TopologyReplaced},
		[]DesiredStateEffect{DesiredStateUnchanged, DesiredStateReplaced},
		[]RuntimeEffect{RuntimeUnchanged, RuntimeMaterialized},
		[]FocusEffect{FocusUnchanged},
		[]CardinalityEffect{CardinalityExactOne},
	)
}

// relaunchAgentEffects is `agent relaunch`: the Agent keeps its identity and
// name, its managed Pane is replaced when it was Running, its settings
// annotations are replaced by the ones it relaunches with, and its provider
// runtime is stopped and materialized again. An `unchanged` run and a dry run change
// nothing.
func relaunchAgentEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged, IdentityReused},
		[]AddressEffect{AddressUnchanged},
		[]TopologyEffect{TopologyUnchanged, TopologyReplaced},
		[]DesiredStateEffect{DesiredStateUnchanged, DesiredStateReplaced},
		[]RuntimeEffect{RuntimeUnchanged, RuntimeMaterialized},
		[]FocusEffect{FocusUnchanged},
		[]CardinalityEffect{CardinalityExactOne},
	)
}

func renameResourceEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged},
		[]AddressEffect{AddressRenamed},
		[]TopologyEffect{TopologyUnchanged},
		[]DesiredStateEffect{DesiredStateUnchanged},
		[]RuntimeEffect{RuntimeUnchanged},
		[]FocusEffect{FocusUnchanged},
		[]CardinalityEffect{CardinalityExactOne},
	)
}

// labelResourceEffects is one metadata.labels write.
//
// Every resource axis stays unchanged, and that is the contract rather than an
// omission: a label is classification, so it moves no identity, no reserved
// name, no owner edge, no desired state, no runtime, and no client. It is the
// same tuple `agent topic` carries, the other route that writes a metadata map
// and nothing else. The one thing the write does change -- which resources a
// `--selector` resolves -- is not an axis, because the axes describe what
// happened to the graph, not which queries would now match it.
func labelResourceEffects() *AllowedEffects {
	return unchangedEffects(CardinalityExactOne)
}

// unregisterProjectEffects removes the Registry subtree and preserves
// everything outside it, runtime included.
func unregisterProjectEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityRemoved},
		[]AddressEffect{AddressReleased},
		[]TopologyEffect{TopologyRemoved},
		[]DesiredStateEffect{DesiredStateRemoved},
		[]RuntimeEffect{RuntimePreserved},
		[]FocusEffect{FocusUnchanged},
		[]CardinalityEffect{CardinalityOneOrMore},
	)
}

// deleteProjectEffects is the deprecated alias's record, and it is the same
// function call rather than a copied literal on purpose: "behavior-preserving
// alias" is only true if the two cannot drift, and sharing the constructor is
// what makes a future edit to one an edit to both.
func deleteProjectEffects() *AllowedEffects {
	return unregisterProjectEffects()
}

func deleteChildEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityRemoved},
		[]AddressEffect{AddressReleased},
		[]TopologyEffect{TopologyRemoved},
		[]DesiredStateEffect{DesiredStateRemoved},
		[]RuntimeEffect{RuntimeUnchanged, RuntimeStopped},
		[]FocusEffect{FocusUnchanged, FocusMovedCurrentClient},
		[]CardinalityEffect{CardinalityOneOrMore},
	)
}

// startProjectEffects is the detached materialize cell of the Project
// lifecycle table: the runtime axis is the only one that can move, and the
// current client stays where it is.
func startProjectEffects() *AllowedEffects {
	return runtimeEffectsOnly(
		[]RuntimeEffect{RuntimeMaterialized, RuntimeAlreadyLive},
		[]FocusEffect{FocusUnchanged},
		CardinalityExactOne,
	)
}

// openProjectEffects is start plus the current-client move. It is the one
// spelling that materializes *and* navigates, which is exactly why it is not
// `focus project`: Project focus never materializes, and open never replaces identity.
func openProjectEffects() *AllowedEffects {
	return virtualShellCreationEffects(runtimeEffectsOnly(
		[]RuntimeEffect{RuntimeMaterialized, RuntimeAlreadyLive},
		[]FocusEffect{FocusMovedCurrentClient},
		CardinalityExactOne,
	))
}

// stopProjectEffects ends the exact persistent session and nothing else. The
// focus axis carries the existing safe-fallback policy for a client attached to
// the session being stopped.
func stopProjectEffects() *AllowedEffects {
	return runtimeEffectsOnly(
		[]RuntimeEffect{RuntimeStopped, RuntimePartiallyStopped, RuntimeAgentsStopped},
		[]FocusEffect{FocusUnchanged, FocusMovedCurrentClient},
		CardinalityExactOne,
	)
}

func attachProjectEffects() *AllowedEffects {
	return virtualShellCreationEffects(allowedEffects(
		[]IdentityEffect{IdentityUnchanged},
		[]AddressEffect{AddressUnchanged},
		[]TopologyEffect{TopologyUnchanged},
		[]DesiredStateEffect{DesiredStateUnchanged},
		[]RuntimeEffect{RuntimeMaterialized, RuntimeAlreadyLive},
		[]FocusEffect{FocusAttachedCaller},
		[]CardinalityEffect{CardinalityExactOne},
	))
}

func focusResourceEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged},
		[]AddressEffect{AddressUnchanged},
		[]TopologyEffect{TopologyUnchanged},
		[]DesiredStateEffect{DesiredStateUnchanged},
		[]RuntimeEffect{RuntimeUnchanged},
		[]FocusEffect{FocusMovedCurrentClient},
		[]CardinalityEffect{CardinalityExactOne},
	)
}

func focusWindowEffects() *AllowedEffects {
	effects := focusResourceEffects()
	effects.Runtime = []RuntimeEffect{RuntimeUnchanged, RuntimeMaterialized}
	return virtualShellCreationEffects(effects)
}

// virtualShellCreationEffects includes the new child Pane identity, address,
// owner edge and declaration allocated when a virtual Window needs a shell.
// The selected Project and Window identities remain unchanged.
func virtualShellCreationEffects(effects *AllowedEffects) *AllowedEffects {
	effects.Identity = []IdentityEffect{IdentityUnchanged, IdentityCreated}
	effects.Address = []AddressEffect{AddressUnchanged, AddressAllocated}
	effects.Topology = []TopologyEffect{TopologyUnchanged, TopologyEstablished}
	effects.DesiredState = []DesiredStateEffect{DesiredStateUnchanged, DesiredStateCreated}
	return effects
}

func switchProjectEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged, IdentityCreated, IdentityReused, IdentityReplaced},
		[]AddressEffect{AddressUnchanged, AddressAllocated, AddressReleased},
		[]TopologyEffect{TopologyUnchanged, TopologyEstablished, TopologyReplaced},
		[]DesiredStateEffect{DesiredStateUnchanged, DesiredStateCreated, DesiredStateReused, DesiredStateReplaced},
		[]RuntimeEffect{RuntimeUnchanged, RuntimeMaterialized, RuntimeAlreadyLive, RuntimeStopped},
		[]FocusEffect{FocusUnchanged, FocusMovedCurrentClient, FocusAttachedCaller},
		[]CardinalityEffect{CardinalityUnchanged, CardinalityExactOne},
	)
}

// switchOpenEffects is `switch open` and `switch sidebar-open`: the picker's
// open of one selected row without the picker. A candidate row registers the
// Project, an offline one materializes, a fresh start replaces the desired
// topology, a live one is focused or attached, and a trust refusal or a home
// row changes nothing. It never stops a runtime, which is what separates it
// from the whole switch record.
func switchOpenEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged, IdentityCreated, IdentityReused, IdentityReplaced},
		[]AddressEffect{AddressUnchanged, AddressAllocated, AddressReleased},
		[]TopologyEffect{TopologyUnchanged, TopologyEstablished, TopologyReplaced},
		[]DesiredStateEffect{DesiredStateUnchanged, DesiredStateCreated, DesiredStateReused, DesiredStateReplaced},
		[]RuntimeEffect{RuntimeUnchanged, RuntimeMaterialized, RuntimeAlreadyLive},
		[]FocusEffect{FocusUnchanged, FocusMovedCurrentClient, FocusAttachedCaller},
		[]CardinalityEffect{CardinalityUnchanged, CardinalityExactOne},
	)
}

// switchKillEffects is `switch kill`: the exact live session of one project
// path is stopped, a client attached to it may be moved by tmux, and a path
// with no live session is a zero-effect success.
func switchKillEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged},
		[]AddressEffect{AddressUnchanged},
		[]TopologyEffect{TopologyUnchanged},
		[]DesiredStateEffect{DesiredStateUnchanged},
		[]RuntimeEffect{RuntimeUnchanged, RuntimeStopped},
		[]FocusEffect{FocusUnchanged, FocusMovedCurrentClient},
		[]CardinalityEffect{CardinalityUnchanged, CardinalityExactOne},
	)
}

// switchSidebarFocusEffects is `switch sidebar-focus`: the client moves to the
// live session of one project path, and a path with no live session is a
// zero-effect success. It never materializes anything.
func switchSidebarFocusEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged},
		[]AddressEffect{AddressUnchanged},
		[]TopologyEffect{TopologyUnchanged},
		[]DesiredStateEffect{DesiredStateUnchanged},
		[]RuntimeEffect{RuntimeUnchanged},
		[]FocusEffect{FocusUnchanged, FocusMovedCurrentClient},
		[]CardinalityEffect{CardinalityUnchanged, CardinalityExactOne},
	)
}

func rebindProjectEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged},
		[]AddressEffect{AddressUnchanged},
		[]TopologyEffect{TopologyUnchanged},
		[]DesiredStateEffect{DesiredStateReplaced},
		[]RuntimeEffect{RuntimeUnchanged},
		[]FocusEffect{FocusUnchanged},
		[]CardinalityEffect{CardinalityExactOne},
	)
}

func pruneProjectEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityRemoved},
		[]AddressEffect{AddressReleased},
		[]TopologyEffect{TopologyRemoved},
		[]DesiredStateEffect{DesiredStateRemoved},
		[]RuntimeEffect{RuntimeUnchanged},
		[]FocusEffect{FocusUnchanged},
		[]CardinalityEffect{CardinalityZeroOrMore},
	)
}

// pruneAgentEffects is the bounded stale-Agent prune. Every deletion it
// commits is exactly Mutator.DeleteAgent, the Registry cascade `delete agent`
// already records as removed: the Agent and its remaining managed Pane
// identities go, their name reservations are released, their ownership edges
// are removed, and their desired state is removed. The route has no live half,
// so no tmux object stops and the current client never moves, and a run that
// selects nothing is a legal zero-cardinality outcome.
func pruneAgentEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityRemoved},
		[]AddressEffect{AddressReleased},
		[]TopologyEffect{TopologyRemoved},
		[]DesiredStateEffect{DesiredStateRemoved},
		[]RuntimeEffect{RuntimeUnchanged},
		[]FocusEffect{FocusUnchanged},
		[]CardinalityEffect{CardinalityZeroOrMore},
	)
}

func shellEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged, IdentityCreated, IdentityReused},
		[]AddressEffect{AddressUnchanged, AddressAllocated},
		[]TopologyEffect{TopologyUnchanged, TopologyEstablished},
		[]DesiredStateEffect{DesiredStateUnchanged, DesiredStateCreated, DesiredStateReused},
		[]RuntimeEffect{RuntimeMaterialized, RuntimeAlreadyLive},
		[]FocusEffect{FocusAttachedCaller},
		[]CardinalityEffect{CardinalityExactOne, CardinalityOneOrMore},
	)
}

func reconcileResourcesEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged, IdentityCreated},
		[]AddressEffect{AddressUnchanged, AddressAllocated},
		[]TopologyEffect{TopologyUnchanged, TopologyEstablished, TopologyReparented},
		[]DesiredStateEffect{DesiredStateUnchanged, DesiredStateCreated, DesiredStateReplaced},
		[]RuntimeEffect{RuntimeUnchanged, RuntimeMaterialized},
		[]FocusEffect{FocusUnchanged},
		[]CardinalityEffect{CardinalityExactOne, CardinalityZeroOrMore},
	)
}

func reconcileRegistryEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged, IdentityCreated, IdentityRemoved, IdentityReplaced},
		[]AddressEffect{AddressUnchanged, AddressAllocated, AddressRenamed, AddressReleased},
		[]TopologyEffect{TopologyUnchanged, TopologyEstablished, TopologyReparented, TopologyRemoved, TopologyReplaced},
		[]DesiredStateEffect{DesiredStateUnchanged, DesiredStateCreated, DesiredStateRemoved, DesiredStateReplaced},
		[]RuntimeEffect{RuntimeUnchanged},
		[]FocusEffect{FocusUnchanged},
		[]CardinalityEffect{CardinalityZeroOrMore},
	)
}

func focusIngressEffects() *AllowedEffects {
	return runtimeEffectsOnly(
		[]RuntimeEffect{RuntimeUnchanged},
		[]FocusEffect{FocusUnchanged, FocusMovedCurrentClient},
		CardinalityExactOne,
	)
}

func openRuntimeTargetEffects() *AllowedEffects {
	return runtimeEffectsOnly(
		[]RuntimeEffect{RuntimeAlreadyLive},
		[]FocusEffect{FocusMovedCurrentClient, FocusAttachedCaller},
		CardinalityExactOne,
	)
}

func runtimeSessionsEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged},
		[]AddressEffect{AddressUnchanged},
		[]TopologyEffect{TopologyUnchanged},
		[]DesiredStateEffect{DesiredStateUnchanged},
		[]RuntimeEffect{RuntimeUnchanged, RuntimeMaterialized, RuntimeAlreadyLive, RuntimeStopped},
		[]FocusEffect{FocusUnchanged, FocusMovedCurrentClient, FocusAttachedCaller},
		[]CardinalityEffect{CardinalityUnchanged, CardinalityExactOne},
	)
}

func agentPaneLaunchEffects(allowResume bool) *AllowedEffects {
	identity := []IdentityEffect{IdentityUnchanged, IdentityCreated}
	if allowResume {
		identity = append(identity, IdentityReused)
	}
	return allowedEffects(
		identity,
		[]AddressEffect{AddressUnchanged, AddressAllocated},
		[]TopologyEffect{TopologyUnchanged, TopologyEstablished},
		[]DesiredStateEffect{DesiredStateUnchanged, DesiredStateCreated},
		[]RuntimeEffect{RuntimeUnchanged, RuntimeMaterialized},
		[]FocusEffect{FocusUnchanged},
		[]CardinalityEffect{CardinalityUnchanged, CardinalityExactOne},
	)
}

func runtimeDiagnosticsEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged},
		[]AddressEffect{AddressUnchanged},
		[]TopologyEffect{TopologyUnchanged},
		[]DesiredStateEffect{DesiredStateUnchanged},
		[]RuntimeEffect{RuntimeUnchanged, RuntimeMaterialized, RuntimeAlreadyLive},
		[]FocusEffect{FocusUnchanged, FocusMovedCurrentClient, FocusAttachedCaller},
		[]CardinalityEffect{CardinalityUnchanged, CardinalityExactOne},
	)
}

func statusbarClickEffects() *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged},
		[]AddressEffect{AddressUnchanged},
		[]TopologyEffect{TopologyUnchanged},
		[]DesiredStateEffect{DesiredStateUnchanged},
		[]RuntimeEffect{RuntimeUnchanged},
		[]FocusEffect{FocusUnchanged, FocusMovedCurrentClient},
		[]CardinalityEffect{CardinalityUnchanged, CardinalityExactOne},
	)
}

func runtimeEffectsOnly(runtime []RuntimeEffect, focus []FocusEffect, cardinality CardinalityEffect) *AllowedEffects {
	return allowedEffects(
		[]IdentityEffect{IdentityUnchanged},
		[]AddressEffect{AddressUnchanged},
		[]TopologyEffect{TopologyUnchanged},
		[]DesiredStateEffect{DesiredStateUnchanged},
		runtime,
		focus,
		[]CardinalityEffect{cardinality},
	)
}

// InvocationAuthority is the selectorless authority contract of one executable
// command node. It is carried by the unified Route graph beside the parser,
// help, canonical, and output projections; it is not a second command
// manifest.
//
// Every node declares the field directly. Parent inheritance is forbidden: a
// newly added command with no deliberate classification must fail the graph
// completeness gate.
type InvocationAuthority string

const (
	// InvocationNatural selects one predictable current Pane, Window, or owner
	// resource when the operator omits selectors. An explicit selector replaces
	// that natural target rather than blending with it.
	InvocationNatural InvocationAuthority = "natural-omitted"
	// InvocationExplicit requires the operator or generated caller to name the
	// target. Ambient tmux context may prove the runtime route, but cannot choose
	// or narrow the resource target.
	InvocationExplicit InvocationAuthority = "explicit-target"
	// InvocationRefusal has no safe selectorless target. Omission is a typed,
	// pre-write refusal rather than an implicit whole-set operation.
	InvocationRefusal InvocationAuthority = "refusal"
	// InvocationFanOut permits a whole-set or named global operation only through
	// that route's explicit opt-in spelling.
	InvocationFanOut InvocationAuthority = "explicit-fan-out"
)

var invocationAuthorities = []InvocationAuthority{
	InvocationNatural,
	InvocationExplicit,
	InvocationRefusal,
	InvocationFanOut,
}

// InvocationAuthorities returns the closed four-class set in documentation
// order.
func InvocationAuthorities() []InvocationAuthority {
	return slices.Clone(invocationAuthorities)
}

// Summary explains the omission behavior represented by the stable machine
// label. Runtime help pairs both so an explicit selector on a natural-default
// route is not mistaken for a contradiction.
func (a InvocationAuthority) Summary() string {
	switch a {
	case InvocationNatural:
		return "omission resolves one predictable current resource or documented contextual read/scope; any selector replaces it"
	case InvocationExplicit:
		return "the route or caller must name the exact target"
	case InvocationRefusal:
		return "there is no safe selectorless action; refuse before output or mutation"
	case InvocationFanOut:
		return "the route spelling is an intentional global or whole-set opt-in"
	default:
		return "unclassified"
	}
}

// The four primary dispositions from the CLI information architecture v2
// compatibility contract.
const (
	// DispositionCanonical marks a route whose current noun/domain namespace
	// (or standard global command) already fits the v2 model.
	DispositionCanonical Disposition = "canonical"
	// DispositionShortcut marks a high-frequency product entrypoint kept as a
	// top-level alias over a canonical handler.
	DispositionShortcut Disposition = "shortcut"
	// DispositionCompatibility marks a currently public route whose name or
	// responsibility is ambiguous in the v2 model.
	DispositionCompatibility Disposition = "compatibility"
	// DispositionInternal marks plumbing invoked by generated tmux config,
	// hooks, or popups rather than by users.
	DispositionInternal Disposition = "internal"
)

// dispositions is the closed disposition set used by the coverage audit.
var dispositions = []Disposition{
	DispositionCanonical,
	DispositionShortcut,
	DispositionCompatibility,
	DispositionInternal,
}

// Dispositions returns the closed disposition set in contract order.
func Dispositions() []Disposition {
	out := make([]Disposition, len(dispositions))
	copy(out, dispositions)
	return out
}

// Route is one node of the current CLI surface. Top-level routes own the
// primary Disposition and Hidden flag; nested children describe the current
// sub-route tree used by the shared help renderer and carry no disposition of
// their own (the parent's disposition covers the whole node).
type Route struct {
	// Effects is the route's single seven-axis allowed-effect record. It is a
	// pointer so omission cannot be confused with an all-unchanged declaration;
	// Routes fails closed on nil, unknown, empty, or duplicate values.
	Effects *AllowedEffects
	// Name is the exact current argv token for this node. It is the canonical
	// spelling: everything a route prints about itself is built from it, and an
	// alias never replaces it anywhere.
	Name string
	// Aliases are extra argv tokens that reach this exact node.
	//
	// An alias is a spelling and never a second behavior. Dispatch normalizes it
	// to Name before the handler runs, so both spellings share one flag set, one
	// output-catalog lookup, one cardinality cell, and one error vocabulary --
	// which is what makes the two byte-identical rather than merely similar.
	//
	// The resource verbs use this to accept the singular and the plural of every
	// kind they implement, because `get panes` next to `describe pane` made the
	// operator memorize a form per verb for no gain. The one spelling that is
	// deliberately absent is `get pane`: it is not the singular of `get panes`
	// but a separate exact-one read that owns the `--current -o cwd` projection,
	// so it stays its own canonical child rather than becoming an alias of the
	// list.
	Aliases []string
	// Summary is the one-line description. For top-level visible routes this
	// string is byte-identical to the historical `printUsage` column so root
	// help stays stable while its source of truth moves into this manifest.
	Summary string
	// Disposition is the primary classification. Only top-level routes set it.
	Disposition Disposition
	// Hidden keeps a route, and every node under it, out of the listings: root
	// help, a parent's subcommand listing, and the generated reference. The
	// internal namespace invoked from generated popup/key payloads is hidden,
	// and so is a deprecated spelling.
	Hidden bool
	// Deprecated is the replacement command line of a spelling that was public
	// and still runs. Such a node is hidden, itself or through an ancestor, and
	// unlike plumbing it keeps answering `--help`, the `help` verb, and a
	// rejected flag with its catalog usage, exactly as it did while it was
	// listed. Every invocation that reaches it prints DeprecationNotice on
	// stderr.
	Deprecated string
	// Invocation is this node's selectorless authority class. Every node must
	// set it directly; empty is always a completeness failure.
	Invocation InvocationAuthority
	// ProviderShortcut marks a `create <provider>` node. The contract keeps
	// provider shortcuts out of the resource-kind listing, so the shared help
	// renderer groups these separately and no reference or telemetry surface
	// counts a provider as a resource kind.
	ProviderShortcut bool
	// Namespace marks a child that groups sub-routes instead of naming a
	// resource kind of its parent verb.
	//
	// It exists for `get runtime`, whose children are tmux object kinds rather
	// than Projmux resource kinds. Without it the kind-parity contracts would
	// read `runtime` as a fifth kind of the read family and demand a `runtimes`
	// alias, a singular `runtime` read, and a Registry projection catalog for
	// objects that have no Registry identity at all -- which is exactly the
	// merge between runtime inventory and managed resources this surface exists
	// to keep apart.
	Namespace bool
	// Usage holds representative synopsis lines (not an exhaustive flag list).
	Usage []string
	// Notes are short paragraphs about behavior a synopsis cannot show, such
	// as what a listener requires of its callers. Help and the generated
	// reference print them under the usage lines.
	Notes []string
	// Canonical lists the canonical route spellings this executable node reaches.
	// The node whose own path appears in this list owns that canonical command;
	// other entries are explicit source aliases. CanonicalRoutes, help hints, and
	// the source audit are all projections of these edges.
	Canonical []string
	// CanonicalOrder orders canonical command families independently of public
	// root-help order. Only top-level canonical owners set it.
	CanonicalOrder int
	// CanonicalNodeOrder overrides depth-first order inside one family without
	// changing public help order. Zero keeps graph order.
	CanonicalNodeOrder int
	// CanonicalSummary overrides Summary only when the canonical contract and
	// the current help sentence intentionally differ. Empty means Summary.
	CanonicalSummary string
	// AcceptedOutputs overrides Outputs only when parser acceptance is wider
	// than help advertising (notably pane-id on Registry reads). Nil means
	// Outputs. Both values stay on this one command node.
	AcceptedOutputs []OutputMode
	// CanonicalSelfFirst preserves source ordering for the few canonical routes
	// whose own namespace historically precedes a compatibility source.
	CanonicalSelfFirst bool
	// Outputs pins the route-local shared output modes where the contract
	// fixes them for this node today.
	Outputs []OutputMode
	// Fields pins route-local field projections such as the Pane-read `cwd`.
	Fields []FieldProjection
	// Children is the current sub-route tree, in help display order.
	Children []Route
}

// InvocationCensusRow is one mechanically projected command or root-parser
// entrypoint in the selectorless-authority census. Catalog routes use their
// exact graph path; parser bridges use a stable angle-bracketed family name.
type InvocationCensusRow struct {
	Spelling  string
	Authority InvocationAuthority
	Catalog   bool
}

// InvocationCensus projects every graph node and the few public root parser
// bridges that exist outside the graph. The bridge rows come from the same
// token/name lists consumed by the parser, so adding an ad-hoc spelling cannot
// bypass this inventory through a separately maintained semantic table.
func InvocationCensus() []InvocationCensusRow {
	var out []InvocationCensusRow
	walkInvocationGraph(Routes(), nil, func(path []string, route Route) {
		out = append(out, InvocationCensusRow{
			Spelling: strings.Join(path, " "), Authority: route.Invocation, Catalog: true,
		})
	})
	out = append(out, rootInvocationBridgeRows()...)
	return out
}

func walkInvocationGraph(nodes []Route, prefix []string, visit func([]string, Route)) {
	for _, node := range nodes {
		path := append(append([]string{}, prefix...), node.Name)
		visit(path, node)
		walkInvocationGraph(node.Children, path, visit)
	}
}

// readProjectionCatalog is the shared `-o` catalog minus `pane-id`, and it is
// what the registry read routes advertise.
//
// A `%N` pane id is a live transport binding rather than stored metadata, so
// the read path answers `-o pane-id` with "needs a live transport binding,
// which is not wired yet" and exits 1. The parser still accepts the token --
// `ResolveOutputToken` consults the graph's canonical projection, whose Outputs list is
// parser input rather than advertising -- but a route may not advertise a
// projection whose only outcome today is an error. The create routes, where the
// projection does work, keep the full catalog.
//
// Splitting the two is what keeps the error classification stable. Dropping
// `pane-id` from the accepted graph projection would make the token malformed rather than
// unimplemented and move `get panes -o pane-id` from exit 1 to exit 2, which is
// a behavior change; narrowing only what the route lists changes nothing a
// caller can observe except the help text.
var readProjectionCatalog = []OutputMode{
	OutputModeUID,
	OutputModeName,
	OutputModeRef,
	OutputModeMetadata,
	OutputModeJSON,
	OutputModeNone,
}

// listProjectionCatalog adds wide only to plural Registry read surfaces.
var listProjectionCatalog = append(append([]OutputMode{}, readProjectionCatalog...), OutputModeWide)
var acceptedListOutputModes = append(append([]OutputMode{}, sharedOutputModes...), OutputModeWide)

// runtimeProjectionCatalog is the `-o` catalog of the runtime read route.
//
// It offers wide, JSON, and quiet output. `uid`, `name`, and `ref` are Registry
// projections of a Projmux resource, and most of what a runtime read returns is
// not one: an operator's own pane has no uid to print, no `metadata.name`, and
// no `kind/name` reference. Advertising those modes here would promise a
// projection that is empty for the majority of rows, which is worse than not
// offering it. The whole runtime object -- its exact handle, its attribution,
// and the reason for it -- is in the JSON document.
var runtimeProjectionCatalog = []OutputMode{
	OutputModeWide,
	OutputModeJSON,
	OutputModeNone,
}

// jsonOnlyOutputModes is the `-o` catalog of the reconcile routes, whose
// parsers accept `json` and nothing else. A plan or repair report is not a
// Registry resource, so the Registry projections have nothing to print, and
// the default human report is what omitting `-o` gives.
var jsonOnlyOutputModes = []OutputMode{OutputModeJSON}

// routes is the maintained manifest of the current CLI surface: the canonical
// and Shortcut top-level nodes plus the hidden internal plumbing namespace.
// Top-level order is the historical primary help order and is load bearing for
// root help byte-identity.
//
// Hidden is not removal: the `internal` namespace remains live, and so does a
// deprecated spelling (Route.Deprecated), which stays in this one graph so it
// keeps its handler, effect record, and help. Retired roots are absent entirely
// so every old spelling follows the ordinary unknown-root contract instead of
// retaining a second dispatch surface.
var routes = []Route{
	{
		// The Agent domain namespace. An Agent is a Window-owned workload with a
		// provider conversation and an Offline/resumable life of its own, so its
		// workflow verbs sit in a noun-first domain; the CRUD half of the Agent
		// surface stays with the shared verbs (`create`, `get`, `describe`,
		// `delete agent`).
		//
		// `integrate` and `usage` remain compatibility aliases. Semantic status
		// and topic are Registry-owned Agent workflows with exact-one resolution;
		// the compatibility `ai` routes forward their managed-Pane mutations into
		// the same authority. `agent usage` forwards to the existing usage
		// handler unchanged: provider account quota is a read-only Agent-domain
		// workflow, not an addressable `usage` resource.
		//
		// The namespace is not read-only as a whole -- `status set`, `topic
		// set|clear`, and `integrate` all write -- so the summary says "manage"
		// rather than "read".
		//
		// `resume` is the one route with logic of its own: it resolves exactly
		// one existing Agent, applies the phase gate, and rebinds it to a new
		// managed Pane launched with the provider's resume argv.
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "agent",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 17,
		Summary:        "Manage Agent state, messages, waits, capabilities, integrations, and account usage",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux agent status [get [<agent-ref>] | set <unknown|idle|in_progress|approval_required|input_required|response_complete> [<agent-ref>]] [--agent <ref>]",
			"projmux agent topic get|clear [<agent-ref>] [--agent <ref>]",
			"projmux agent topic set <text> [<agent-ref>] [--agent <ref>]",
			"projmux agent stop <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--reason <text>]",
			"projmux agent mark-offline <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]",
			"projmux agent resume <ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--model <model>] [--effort <level>] [--wait-for-peer] [--detach] [-o <mode>] [--reason <text>] [-- <prompt>]",
			"projmux agent resume <ref> --dry-run [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]",
			"projmux agent relaunch <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--profile <name>|none] [--instructions <name>|none] [--model <model>] [--effort <level>] [--reset <item>[,...]|all] [--host tmux|process] [--detach] [--yes] [--dry-run] [--socket <name> | --socket-path <absolute>] [-o json] [--reason <text>] [-- <prompt>]",
			"projmux agent turn start|steer <agent-ref> [--image <path>]... -- <text>",
			"projmux agent turn deliver <agent-ref> [--image <path>]... -- <text>",
			"projmux agent turn interrupt <agent-ref> [--via <client>]",
			"projmux agent approval review <agent-ref> [--request <normalized-id>]",
			"projmux agent approval list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]",
			"projmux agent approval answer <agent-ref> <request-id> (--allow | --deny) [--via <popup|cli|client>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...",
			"projmux agent review [<agent-ref>] [--agent <ref>] [--base <branch> | --commit <sha> | --instructions <text>]",
			"projmux agent integrate <codex|claude|antigravity|tmux-bell> [--remove] [--dry-run]",
			"projmux agent guidance show [--process] [-o json]",
			"projmux agent guidance read [--project <ref> | -p <ref>] [-o json]",
			"projmux agent guidance validate [--project <ref> | -p <ref>] --file <path|-> [-o json]",
			"projmux agent guidance set [--project <ref> | -p <ref>] --file <path|-> --if-match <revision> [-o json]",
			"projmux agent guidance reset --if-match <revision> [-o json]",
			"projmux agent guidance delete {--project <ref> | -p <ref>} --if-match <revision> [-o json]",
			"projmux agent guidance enable [fragment.md]",
			"projmux agent guidance disable [fragment.md]",
			"projmux agent usage [--model <codex|claude|antigravity|all>] [--window <name>] [--json] [--force]",
			"projmux agent capabilities [<agent-ref> | --provider <codex|claude|antigravity|grok>] [-o json] [--json]",
			"projmux agent models [--provider <claude|codex>] [-o json]",
			"projmux agent message send <agent-ref> [--source <agent-ref>] [--message-ref <ref>] [--reply-to <ref>] [--ttl <duration>] -- <text>", "projmux agent message send <agent-ref> --operator [--ttl <duration>] [--wait <duration>] -- <text>",
			"projmux agent message status <message-ref> [-o json]",
			"projmux agent wait <agent-ref> [--until idle] [--timeout <duration>] [-o json]",
			"projmux agent question enable <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...",
			"projmux agent question disable <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...",
			"projmux agent question ask <agent-ref> --questions <JSON-array> [--expires-in <duration>] [-o json]", "projmux agent question list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]",
			"projmux agent question answer <agent-ref> <question-id> [--option <n>=<label>]... [--index <n>=<k>]... [--text <n>=<text>]... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...",
			"projmux agent question decline <agent-ref> <question-id> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...",
			"projmux agent sessions list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]",
			"projmux agent sessions read <agent-ref> [--session <conversation-id>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]",
			"projmux agent sessions backfill [--dry-run] [-o json]",
			"projmux agent sessions project <project-ref> [-o json]",
			"projmux agent sessions attribute [--dry-run] [-o json]",
		},
		Canonical: []string{"agent guidance show", "agent guidance read", "agent guidance validate", "agent guidance set", "agent guidance reset", "agent guidance delete", "agent guidance enable", "agent guidance disable", "agent status", "agent topic", "agent stop", "agent mark-offline", "agent resume", "agent relaunch", "agent turn start", "agent turn steer", "agent turn deliver", "agent turn interrupt", "agent approval review", "agent approval list", "agent approval answer", "agent review", "agent integrate", "agent usage", "agent capabilities", "agent models", "agent message send", "agent message status", "agent wait", "agent question enable", "agent question disable", "agent question ask", "agent question list", "agent question answer", "agent question decline", "agent sessions list", "agent sessions read", "agent sessions backfill", "agent sessions project", "agent sessions attribute"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "guidance", Invocation: InvocationRefusal, Usage: []string{"projmux agent guidance read [--project <ref> | -p <ref>] [-o json]", "projmux agent guidance validate [--project <ref> | -p <ref>] --file <path|-> [-o json]", "projmux agent guidance set [--project <ref> | -p <ref>] --file <path|-> --if-match <revision> [-o json]", "projmux agent guidance reset --if-match <revision> [-o json]", "projmux agent guidance delete {--project <ref> | -p <ref>} --if-match <revision> [-o json]", "projmux agent guidance show [--process] [-o json]", "projmux agent guidance enable [fragment.md]", "projmux agent guidance disable [fragment.md]"}, Summary: "Inspect and control global or explicit Project Agent guidance", Canonical: []string{"agent guidance show", "agent guidance read", "agent guidance validate", "agent guidance set", "agent guidance reset", "agent guidance delete", "agent guidance enable", "agent guidance disable"}, Children: []Route{
				{Effects: unchangedEffects(CardinalityUnchanged), Name: "read", Invocation: InvocationFanOut, Summary: "Read raw guidance without writes; Project JSON includes oversize recovery metadata", Usage: []string{"projmux agent guidance read [--project <ref> | -p <ref>] [-o json]"}, Canonical: []string{"agent guidance read"}, Outputs: []OutputMode{OutputModeJSON}},
				{Effects: unchangedEffects(CardinalityUnchanged), Name: "validate", Invocation: InvocationFanOut, Summary: "Validate a candidate without writes; check assembly limits for global guidance", Usage: []string{"projmux agent guidance validate [--project <ref> | -p <ref>] --file <path|-> [-o json]"}, Canonical: []string{"agent guidance validate"}, Outputs: []OutputMode{OutputModeJSON}},
				{Effects: unchangedEffects(CardinalityUnchanged), Name: "set", Invocation: InvocationFanOut, Summary: "Atomically replace global user or Project guidance if the revision matches", Usage: []string{"projmux agent guidance set [--project <ref> | -p <ref>] --file <path|-> --if-match <revision> [-o json]"}, Canonical: []string{"agent guidance set"}, Outputs: []OutputMode{OutputModeJSON}},
				{Effects: unchangedEffects(CardinalityUnchanged), Name: "reset", Invocation: InvocationFanOut, Summary: "Remove user guidance and restore the whole switch if the revision matches", Usage: []string{"projmux agent guidance reset --if-match <revision> [-o json]"}, Canonical: []string{"agent guidance reset"}, Outputs: []OutputMode{OutputModeJSON}},
				{Effects: unchangedEffects(CardinalityUnchanged), Name: "delete", Invocation: InvocationFanOut, Summary: "Delete explicit Project guidance if its revision matches", Usage: []string{"projmux agent guidance delete {--project <ref> | -p <ref>} --if-match <revision> [-o json]"}, Canonical: []string{"agent guidance delete"}, Outputs: []OutputMode{OutputModeJSON}},
				{Effects: unchangedEffects(CardinalityUnchanged), Name: "show", Invocation: InvocationFanOut, Summary: "Show ordered guidance sources, effective states, and the final body; migrate legacy guidance once", Usage: []string{"projmux agent guidance show [--process] [-o json]"}, Canonical: []string{"agent guidance show"}, Outputs: []OutputMode{OutputModeJSON}},
				{Effects: unchangedEffects(CardinalityUnchanged), Name: "enable", Invocation: InvocationFanOut, Summary: "Enable whole guidance or one fragment basename without removing user content", Usage: []string{"projmux agent guidance enable [fragment.md]"}, Canonical: []string{"agent guidance enable"}},
				{Effects: unchangedEffects(CardinalityUnchanged), Name: "disable", Invocation: InvocationFanOut, Summary: "Disable whole guidance or one fragment basename while preserving other policy", Usage: []string{"projmux agent guidance disable [fragment.md]"}, Canonical: []string{"agent guidance disable"}},
			}},
			{Effects: unchangedEffects(CardinalityExactOne), Name: "status", Invocation: InvocationNatural, Summary: "Read or set semantic Agent interaction independently of lifecycle", CanonicalSummary: "Read or set Agent status state", Usage: []string{"projmux agent status [get [<agent-ref>] | set <unknown|idle|in_progress|approval_required|input_required|response_complete> [<agent-ref>]] [--agent <ref>]"}, Canonical: []string{"agent status"}},
			{Effects: unchangedEffects(CardinalityExactOne), Name: "topic", Invocation: InvocationNatural, Summary: "Read, set, or clear one exact Agent topic annotation", CanonicalSummary: "Read, set, or clear the Agent topic annotation", Usage: []string{"projmux agent topic get|clear [<agent-ref>] [--agent <ref>]", "projmux agent topic set <text> [<agent-ref>] [--agent <ref>]"}, Canonical: []string{"agent topic"}},
			{Effects: runtimeEffectsOnly([]RuntimeEffect{RuntimeStopped}, []FocusEffect{FocusUnchanged}, CardinalityExactOne), Name: "stop", Invocation: InvocationExplicit, Summary: "Stop one exact process Agent after its provider Wait; preserve the Agent, Pane, and conversation", Usage: []string{"projmux agent stop <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--reason <text>]"}, Canonical: []string{"agent stop"}, Notes: []string{"Process Agents only; tmux targets are refused before a control write. A detached deferred claim is released by exact claimant identity before child birth, without creating Wait evidence. After birth, success requires the exact generation's durable provider Wait and kernel retirement of its owner and provider. A target already stopped with that evidence is a no-op. A claimant the kernel proves gone counts as released. Unknown or stale owners never become successful stops. Resume uses the preserved conversation.", reasonNote}},
			{Effects: runtimeEffectsOnly([]RuntimeEffect{RuntimeUnchanged}, []FocusEffect{FocusUnchanged}, CardinalityExactOne), Name: "mark-offline", Invocation: InvocationExplicit, Summary: "Mark one process Agent whose host died Offline without starting its provider; preserve the Agent, Pane, and conversation", Usage: []string{"projmux agent mark-offline <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]"}, Canonical: []string{"agent mark-offline"}, Outputs: receiptOnlyOutputModes, Notes: []string{"Process Agents only; tmux targets are refused before a write with agent-mark-offline-process-unsupported. It proceeds only when the kernel proves both the recorded host and provider child absent, and proves it again inside the Registry transaction against the exact current activation. A live or unprovable owner is refused with agent-mark-offline-owner-present and nothing is written; use agent stop for a live owner.", "Success clears the activation, records status.lastTermination source=reconcile classification=unknown without exit status, sets the Agent Offline and processSession.resumeState=resumable, and keeps the Agent UID, Pane UID, and conversation. No provider Wait evidence is created and the result is never a stop. A target already marked this way is a no-op (already offline). agent resume continues the same conversation.", "This also happens by itself: the start of the tmux app, and every running or waiting process owner of the same state directory, 30 seconds after it starts and then every 1 to 2 minutes, makes Agents whose host is gone Offline. When the lost owner had already journaled its provider's Wait, that Wait is recorded instead of unknown, and an Agent without a recorded conversation becomes Offline without becoming resumable. An owner inside a nested PID namespace never does this, and the Agent of an owner that ran in one, or that an older projmux started, is left as it is, because its recorded PIDs prove nothing to others; agent mark-offline still works on it. While no owner and no app has run since the loss, the stored phase stays Running and the status reads unknown.", "Other refusals: agent-mark-offline-not-host-lost (no recorded process host, for example already retired after Wait or pending), agent-mark-offline-conversation-unavailable (no resumable conversation recorded for the current generation), and agent-mark-offline-stale (the generation changed while it was read). The receipt operation is agent.mark-offline with every effect axis unchanged; -o receipt prints it and -o none prints nothing."}},
			{
				// This route resolves exactly one existing Agent, refuses a
				// Running one, and rebinds an Offline or Failed one to a new
				// managed Pane built from the conversation its `status.sessionRef`
				// records. The help and canonical graph views now state
				// the same sentence, because the route does what the contract
				// asked for.
				Effects:          resumeAgentEffects(),
				Name:             "resume",
				Invocation:       InvocationExplicit,
				Summary:          "Resume one retired process Agent with optional detached ownership, or rebind an Offline or Failed tmux Agent",
				CanonicalSummary: "Resume the recorded conversation of one Agent",
				Usage:            []string{"projmux agent resume <ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--model <model>] [--effort <level>] [--wait-for-peer] [--detach] [-o <mode>] [--reason <text>] [-- <prompt>]", "projmux agent resume <ref> --dry-run [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]"},
				Outputs:          receiptOutputModes,
				Notes:            []string{agentLifecycleHelp("help.resume"), agentLifecycleHelp("help.application"), agentLifecycleHelp("help.mapping"), agentLifecycleHelp("help.lifetime"), "Process resume keeps the Agent UID and Pane UID, starts a fresh owned host generation, and never creates a replacement conversation. It requires processSession.resumeState=resumable and no live owner.", "When delete pane removed an Agent's process Pane row, a direct resume or relaunch restores that row under the same Pane UID from the Agent's retirement evidence and stays on the process host; --dry-run previews it and writes nothing. When the deletion is recorded but no evidence pairs with the last termination, it refuses with process-resume-not-resumable instead of starting in tmux; agent relaunch --host tmux still moves it.", "Without --wait-for-peer, process Claude requires -- <prompt>: stream-json emits init only after the first user frame. Codex and Antigravity can reattach without a prompt. Antigravity requires ACP session loading and does not support --wait-for-peer. Its instructions accompany the first user turn. This is a new user turn; interrupted turns are not resent.", "Process stdout starts with agent uid:<agent> pane uid:<pane> runtime=process foreground=owned. Other -o projections keep their format with ownership on stderr, none suppresses displays, and pane-id is refused. Foreground exit is actual provider Wait, including 128+signal; stdin EOF, INT and TERM stop only this owned provider. The receipt operation is agent.resume: identity reused, address/topology/desired-state unchanged, runtime materialized, and focus unchanged; tmux resume keeps its existing result without a receipt.", "Process resume is foreground-owned by default: keep stdin open for the intended lifetime. --detach starts an independent owner and returns exit 0 only after exact owner/binding startup and output commit. Claude requires a prompt; Codex and Antigravity can reattach promptlessly. Ownership reports foreground=detached. Caller EOF, HUP, and caller exit do not end the resumed generation. Tmux targets are refused before mutation. Process-destination agent relaunch also supports --detach as an explicit restart.", "--wait-for-peer claims one Offline, resumable Claude or Codex process Agent without starting its provider. It cannot be combined with a prompt or a tmux Agent. The first peer message resumes the recorded conversation as untrusted coordination; the remaining held messages follow in acceptance order. A claimed Claude or Codex Agent also accepts agent turn start as raw first input; a committed relaunch uses its frozen configuration.", "A waiting claim prints agent uid:<agent> pane uid:<pane> runtime=process foreground=claimed, followed by the usual foreground=owned result after resume. Other -o modes put ownership on stderr; none suppresses output. In foreground mode, EOF, INT or TERM before provider startup release the claim and exit 0; after startup exit is actual provider Wait. --wait-for-peer --detach returns after an exact child-free claim handshake and survives caller EOF. It reports foreground=detached claim=waiting, with the selected output projection; first peer input starts a new generation of the same conversation. agent stop releases this exact detached claim without inventing child or Wait evidence; after provider birth it requires actual Wait.", "Only one exact live claimant can own a deferred Agent. A second claim or ordinary resume is refused with process-resume-owned. A killed claimant is replaced on the next claim attempt, preserving undispatched messages until their deadlines; a potentially dispatched frame is failed with outcomeUnknown and never automatically resent.", "Previous interrupted turns and expired controls remain in processSession.history. A killed owner without durable Wait evidence reads unknown and refuses a claim until its Agent is made Offline, by agent mark-offline or by the next look of a running process owner; nothing revives it automatically. Process Claude, Codex and Antigravity can change their launch configuration through agent relaunch.", "The preceding killed-owner refusal has one exception: explicit CLI agent resume can recover a current process conversation when the kernel proves both its recorded owner and provider identities absent. It rechecks both inside the reservation transaction, records reconcile/unknown without exit status, and warns that the last turn may have been truncated. Either identity alive or unreadable, or a retired unknown record without identities, keeps the existing refusal. Automatic reattachment and deferred claims do not use this recovery.", "Detached resume does not escape the nearest subreaper, cgroup, or PID namespace. Reboot, logout, and whole service/cgroup or PID namespace termination survival are not guaranteed. A Codex sandbox native tool may create a temporary namespace that ends with the tool; detached Agent survival there is not guaranteed.", "Resume refusals are process-resume-not-resumable (no resumable record or unknown), process-resume-owned (exact live owner), and process-resume-refused (invalid, ambiguous, unretired, or provider-rejected evidence). They exit nonzero without falling back to a new conversation.", "Process Codex resumes the recorded thread when a mismatched attention binding belongs to the same Agent and Pane and exact supervisor Wait evidence, or the Registry's record of the generation before, proves that older generation retired. Attention transfers after owned child birth, before provider initialization, so failed initialization can be retried. Without that proof it refuses before reserving a generation or invoking the provider. process-resume-attention-binding-mismatch reports recordedGeneration and attentionGeneration; Registry, Agent, conversation, and attention records remain unchanged. Inspect the Agent and resolve the attention ownership conflict before retrying; a terminal attention badge alone is not retirement evidence. A matching, absent or damaged attention record does not hold a resume back; the next writer keeps a copy of a damaged file. Process Claude does not refuse for an attention binding: it starts and leaves the other generation's record in place.", "Tmux resume retains its existing syntax and detached behavior; process prompt and output options do not apply.", "--dry-run previews whether a process Agent can resume now and changes nothing: no Registry or claim write, no provider and no tmux object. It reports resumable, the existing refusal token (process-resume-not-resumable, process-resume-owned, process-resume-refused) with its reason, the recorded generation and conversation ID, whether the owner was lost, and whether a prompt is required. A refusal is an answer with exit 0; an unresolved reference fails as usual. It does not check the provider binary, workspace, profile, instructions or attention ownership, so the resume can still refuse for those. It takes -o json; tmux Agents are refused as a usage error.", "A Codex CLI resume reapplies the Agent's current Profile sandbox and approval. Codex CLI cannot apply approval=untrusted; that resume is refused before creating a Pane.", "Codex keeps the developer instructions its thread started with; resume cannot replace them.", "A native Codex resume applies the model and effort it launches with, and the Profile sandbox and approval, to its thread's later turns, the ones the TUI starts included.", "--model and --effort are recorded on the Agent with the source resume (projmux.io/model-source, projmux.io/effort-source).", agentLifecycleHelp("help.model"), "The new Pane carries the name of the Agent's old Pane row; when delete pane left no such row, it is named <agent-name>-pane as create agent names it. A name that cannot be used leaves the automatic one, and a held name is disclosed in one stderr line.", reasonNote},
				Canonical:        []string{"agent resume"},
			},
			{
				// Relaunch is `delete pane` on a Running Agent's managed Pane
				// followed by the `agent resume` rebind with the settings the
				// Agent's layers and the flags resolve to; an Offline or
				// Failed Agent is only resumed. The Agent keeps its uid and
				// its provider conversation, and the rebind records the
				// settings. The deprecated `agent instructions attach|detach`
				// run the same restart.
				Effects:    relaunchAgentEffects(),
				Name:       "relaunch",
				Invocation: InvocationExplicit,
				Summary:    "Restart one exact Claude, Codex, process Antigravity or process Grok Agent on the same conversation with another profile, instructions, model, or effort",
				Notes: []string{
					agentLifecycleHelp("help.relaunch"), agentLifecycleHelp("help.application"), agentLifecycleHelp("help.mapping"), agentLifecycleHelp("help.lifetime"),
					agentLifecycleHelp("help.model"),
					"--profile switches the Agent's profile (none: no profile) and clears every override but the ones given with it; naming the profile it has keeps its overrides. --instructions overrides the instructions (none: no instructions), and --reset removes the overrides of instructions, model, or effort (all: every one) so they follow the profile again. It is all one restart.",
					"A Codex Agent applies the new model, effort, sandbox, and approval to its thread's later turns. It refreshes its managed base instructions while retaining the same conversation, and refuses a profile switch that would keep the old sandbox or approval (relaunch-codex-permissions-kept), and, while Running in tmux, a restart whose Codex app server does not take thread/settings/update (relaunch-codex-settings-unsupported).",
					"--detach applies only to a process destination, including --host process. It explicitly restarts even with unchanged settings or an already detached owner. The CLI returns exit 0 after an exact startup or child-free claim handshake and reports foreground=detached; later provider exit is read from termination records. Same-host promptless Claude retains its frozen recipe in a detached claim until the first peer input; agent stop releases a child-free claim without inventing Wait, or waits for the actual provider after birth. Unsupported tmux destinations, self-target, and unconfirmed busy restarts are refused before Stop; dry-run changes nothing. With config agent-host=process, a process Agent relaunched without --detach or --host detaches the same way, except that one with nothing to change reports unchanged and keeps running; --detach=false keeps the relaunch in the foreground. With the tmux default, and for tmux Agents, nothing detaches unless asked. Detached owners remain inside their subreaper, cgroup, and PID namespace: reboot, logout, and whole service/cgroup or PID namespace termination survival are not guaranteed, including temporary Codex sandbox native tool namespaces.",
					"Without flags it restarts the Agent with the settings its profile and overrides resolve to now, or reports unchanged; -o json carries currentSettings, newSettings, and relaunchReasons.",
					"When delete pane removed an Agent's process Pane row, a direct resume or relaunch restores that row under the same Pane UID from the Agent's retirement evidence and stays on the process host; --dry-run previews it and writes nothing. When the deletion is recorded but no evidence pairs with the last termination, it refuses with process-resume-not-resumable instead of starting in tmux; agent relaunch --host tmux still moves it.",
					"Claude and Codex execution host changes use --host tmux|process; omitted keeps the current host. Moving preserves Agent UID and conversation, creates a new Pane, and adds host-changed to relaunchReasons. currentHost and targetHost describe both hosts. Claude moving to process requires -- <prompt>, including dry-run; Codex can resume without a prompt. Without --detach, the CLI owns the new process in the foreground; keep stdin open. Moving to tmux takes no first prompt and retires the process through exact supervisor Wait. Codex moving to process reserves the exact broker thread, drains admitted control, retires the old Pane, and waits for unsubscribe plus absence from the loaded catalog on the captured connection. An ACK alone is insufficient; another subscriber or an active turn can delay retirement. Same-thread input remains fenced until the new writer verifies its thread and commits readiness. Cancellation or uncertain retirement preserves an owner-private recovery journal; use its exact --host tmux --yes command to restore the previous recipe after target actual Wait and ownership CAS. Unknown target Wait, changed ownership, or a replaced broker runtime/endpoint refuses recovery without creating a conversation.",
					"Recorded process resume recipe changes refuse before launch with safe recorded-to-current details. Use the exact UID command in the refusal: projmux agent relaunch uid:<agent> --detach (Claude adds -- <prompt>). Explicit relaunch preserves Agent UID, Pane UID, and the recorded conversation; relaunch-no-conversation remains the resume refusal token and does not mean conversation loss.",
					"The process relaunch for Claude, Codex, Antigravity and Grok preserves the Agent UID, Pane UID, and recorded conversation. It stops the old owned child, waits for its durable supervisor Wait and host retirement, then starts a fresh generation, foreground-owned unless the relaunch detaches. If the recorded owner and child kernel identities are both absent, explicit same-host relaunch skips Stop and rechecks their absence with the exact record when reserving a fresh generation. Missing endpoints alone grant no recovery. Lost-host Claude execution requires a nonempty -- <prompt>; an omitted or blank prompt is refused before effects with an exact detached relaunch command. Dry-run accepts an omitted or blank prompt without effects and reports the execution requirement and exact command; JSON adds promptRequired and relaunchCommand only for this preview. Existing promptless claims for live or normally retired Claude hosts are unchanged. The lost generation retains unknown termination evidence, without an invented Wait or exit status. In the foreground, on the same process host, an omitted or whitespace-only Claude prompt stops the old provider and waits with foreground=claimed and no child, even when settings are unchanged. It durably freezes the new launch configuration until the first peer message or user agent turn start; the peer retains its coordination envelope and user text is raw. EOF before input releases the claim with exit 0 and preserves the configuration; SIGKILL permits exact reclaim via agent resume --wait-for-peer. A changed snapshot or conflicting resume override is refused. Other output modes put the claim on stderr. Codex and Antigravity can reattach without a prompt; dry-run requires no prompt. A prompt explicitly restarts a Running Agent even with unchanged settings; use agent turn start to keep the current provider. In foreground mode keep stdin open: EOF, INT, or TERM stops the new owned provider. A process self-target is refused before Stop. Codex resumes through a new dedicated app server after the old writer has an exact Wait; no settings probe is sent to the old writer. The existing resume barrier checks the new writer and uses thread/settings/update followed by another thread/resume when requested settings differ. An active-writer (-32600) refusal retains the recorded conversation and previous settings and prints an exact recovery command.",
					reasonNote,
				},
				Usage:     []string{"projmux agent relaunch <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--profile <name>|none] [--instructions <name>|none] [--model <model>] [--effort <level>] [--reset <item>[,...]|all] [--host tmux|process] [--detach] [--yes] [--dry-run] [--socket <name> | --socket-path <absolute>] [-o json] [--reason <text>] [-- <prompt>]"},
				Canonical: []string{"agent relaunch"},
				Outputs:   []OutputMode{OutputModeJSON},
			},
			{
				// Attach and detach are `delete pane` on a Running Agent's
				// managed Pane followed by the `agent resume` rebind, with the
				// persona annotations changed in between. The Agent keeps its
				// uid and its provider conversation.
				//
				// Deprecated: `agent relaunch --instructions` is the one way
				// to change a started Agent's instructions.
				Effects:    unchangedEffects(CardinalityExactOne),
				Name:       "instructions",
				Hidden:     true,
				Deprecated: deprecatedAttachDetachReplacement,
				Invocation: InvocationExplicit,
				Summary:    "Attach or detach an instruction on one exact Claude Agent and resume it on the same conversation",
				Notes:      []string{"Codex refreshes managed base instructions on restart; historical developer messages remain and loaded-thread application can be unconfirmed."},
				Usage:      []string{"projmux agent instructions attach <agent-ref> <name> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--yes] [--dry-run] [--socket <name> | --socket-path <absolute>] [-o json]", "projmux agent instructions detach <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--yes] [--dry-run] [--socket <name> | --socket-path <absolute>] [-o json]"},
				Canonical:  []string{"agent instructions attach", "agent instructions detach"},
				Children: []Route{
					{Effects: personaAgentEffects(), Name: "attach", Deprecated: deprecatedAttachReplacement, Invocation: InvocationExplicit, Summary: "Give one exact Claude Agent an instruction and restart it on the same conversation", Usage: []string{"projmux agent instructions attach <agent-ref> <name> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--yes] [--dry-run] [--socket <name> | --socket-path <absolute>] [-o json]"}, Canonical: []string{"agent instructions attach"}, Outputs: []OutputMode{OutputModeJSON}},
					{Effects: personaAgentEffects(), Name: "detach", Deprecated: deprecatedDetachReplacement, Invocation: InvocationExplicit, Summary: "Take the instructions off one exact Claude Agent and restart it on the same conversation", Usage: []string{"projmux agent instructions detach <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--yes] [--dry-run] [--socket <name> | --socket-path <absolute>] [-o json]"}, Canonical: []string{"agent instructions detach"}, Outputs: []OutputMode{OutputModeJSON}},
				},
			},
			{
				// Attach and detach are `delete pane` on a Running Agent's
				// managed Pane followed by the `agent resume` rebind, with the
				// persona annotations changed in between. The Agent keeps its
				// uid and its provider conversation.
				//
				// Deprecated, like `agent instructions` above.
				Effects:    unchangedEffects(CardinalityExactOne),
				Name:       "persona",
				Hidden:     true,
				Deprecated: deprecatedAttachDetachReplacement,
				Invocation: InvocationExplicit,
				Summary:    "Attach or detach a persona on one exact Claude Agent and resume it on the same conversation",
				Notes:      []string{"Codex refreshes managed base instructions on restart; historical developer messages remain and loaded-thread application can be unconfirmed."},
				Usage:      []string{"projmux agent persona attach <agent-ref> <persona> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--yes] [--dry-run] [--socket <name> | --socket-path <absolute>] [-o json]", "projmux agent persona detach <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--yes] [--dry-run] [--socket <name> | --socket-path <absolute>] [-o json]"},
				Canonical:  []string{"agent instructions attach", "agent instructions detach"},
				Children: []Route{
					{Effects: personaAgentEffects(), Name: "attach", Deprecated: deprecatedAttachReplacement, Invocation: InvocationExplicit, Summary: "Give one exact Claude Agent a persona and restart it on the same conversation", Usage: []string{"projmux agent persona attach <agent-ref> <persona> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--yes] [--dry-run] [--socket <name> | --socket-path <absolute>] [-o json]"}, Canonical: []string{"agent instructions attach"}, Outputs: []OutputMode{OutputModeJSON}},
					{Effects: personaAgentEffects(), Name: "detach", Deprecated: deprecatedDetachReplacement, Invocation: InvocationExplicit, Summary: "Take the persona off one exact Claude Agent and restart it on the same conversation", Usage: []string{"projmux agent persona detach <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--yes] [--dry-run] [--socket <name> | --socket-path <absolute>] [-o json]"}, Canonical: []string{"agent instructions detach"}, Outputs: []OutputMode{OutputModeJSON}},
				},
			},
			{
				Effects:    unchangedEffects(CardinalityExactOne),
				Name:       "turn",
				Invocation: InvocationExplicit,
				Summary:    "Send, steer, deliver or interrupt a turn on one exact Agent",
				Usage: []string{"projmux agent turn start|steer <agent-ref> [--image <path>]... -- <text>",
					"projmux agent turn deliver <agent-ref> [--image <path>]... -- <text>", "projmux agent turn interrupt <agent-ref> [--via <client>]"},
				Canonical: []string{"agent turn start", "agent turn steer", "agent turn deliver", "agent turn interrupt"},
				Children: []Route{
					{Effects: unchangedEffects(CardinalityExactOne), Name: "start", Invocation: InvocationExplicit, Summary: "Send a new turn to one exact idle Agent", Notes: []string{turnImageNote, "An idle Antigravity or Grok process Agent accepts text through its existing ACP session.", "For an Offline, resumable Claude Agent with a live claimant, the claimant starts its owned provider using the exact raw text as the first frame. Success requires verified same-session init; concurrent pending input returns busy. The internal deadline is 30 seconds; expired or cancelled pending input is not submitted, and an uncertain handoff is never automatically replayed. Live Claude turns retain their existing behavior.", "For a process-hosted Claude Agent with a running turn, including one Claude started itself, the text joins that turn and the result line adds delivery=joined running-turn=<turn> origin=<host|message|provider>. A pending permission or question (control-pending), 8 joined inputs or 262144 bytes per turn (joined-input-limit), a turn Claude has not visibly started (turn-not-open, or message-handoff-pending and message-handoff-expired for a peer message turn), an interrupt (interrupt-pending) or the turn's event limit (event-limit) refuse with busy, name the reason and write nothing. A peer message turn accepts joined input once Claude visibly starts it, even if its handoff outcome is late. An input Claude answers in a turn of its own after the result is recorded as written with unknown result attribution and is never resent."}, Usage: []string{"projmux agent turn start <agent-ref> [--image <path>]... -- <text>"}, Canonical: []string{"agent turn start"}},
					{Effects: unchangedEffects(CardinalityExactOne), Name: "steer", Invocation: InvocationExplicit, Summary: "Steer an active Codex or process Antigravity turn; delivery remains unconfirmed", Notes: []string{turnImageNote}, Usage: []string{"projmux agent turn steer <agent-ref> [--image <path>]... -- <text>"}, Canonical: []string{"agent turn steer"}},
					{Effects: unchangedEffects(CardinalityExactOne), Name: "deliver", Invocation: InvocationExplicit, Summary: "Deliver one input as a new or steered turn to one exact Codex or process Antigravity Agent", Usage: []string{"projmux agent turn deliver <agent-ref> [--image <path>]... -- <text>"}, Notes: []string{turnImageNote, "The control epoch (tmux) or owned process host chooses start or steer from one lifecycle read. The receipt includes mode=start or mode=steer; steer confirms provider acceptance for Codex or a host write for Antigravity and keeps delivery=unconfirmed. Only an older tmux observer's invalid-operation refusal allows the legacy start-then-steer path. Other failures are never resent. Claude and Grok are unsupported. Quote the text as one argument after --; flag-shaped text stays input."}, Canonical: []string{"agent turn deliver"}},
					{Effects: unchangedEffects(CardinalityExactOne), Name: "interrupt", Invocation: InvocationExplicit, Summary: "Request interruption of a Codex, Claude, process Antigravity or process Grok turn", Usage: []string{"projmux agent turn interrupt <agent-ref> [--via <client>]"}, Notes: []string{"Antigravity and Grok process owners send session/cancel for the recorded active turn. Acceptance is not cancellation confirmation; wait for the prompt result before starting another turn.", "Claude requires explicit --via <client>: cli, popup, or an operator client name of 1-32 lowercase ASCII letters, digits, and '-', starting with a letter; another name is refused as operator-client-invalid. The source is reported by the caller and does not prove which client was used or who the user is. A sent Esc confirms tmux delivery, not Claude cancellation. The private state file agent-turn-interrupt-audit.jsonl records the exact Agent and Pane UIDs, time, source, and delivery outcome."}, Canonical: []string{"agent turn interrupt"}},
				},
			},
			{
				// review answers a Codex app-server approval through a picker.
				// list and answer read and settle, without a picker, the Claude
				// permission requests the installed PermissionRequest hook
				// captures while agent-approval-answering is projmux, and the
				// pending approvals of a Codex Agent's native control binding
				// (answer: accept, or decline else cancel, and only while
				// answering is projmux).
				Effects:    unchangedEffects(CardinalityUnchanged),
				Name:       "approval",
				Invocation: InvocationExplicit,
				Summary:    "Review one exact pending native Codex approval, or list and answer Claude, Codex, process Antigravity and process Grok permission requests",
				Usage:      []string{"projmux agent approval review <agent-ref> [--request <normalized-id>]", "projmux agent approval list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]", "projmux agent approval answer <agent-ref> <request-id> (--allow | --deny) [--via <popup|cli|client>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]..."},
				Canonical:  []string{"agent approval review", "agent approval list", "agent approval answer"},
				Children: []Route{
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "review", Invocation: InvocationExplicit, Summary: "Review one exact pending native Codex approval", Usage: []string{"projmux agent approval review <agent-ref> [--request <normalized-id>]"}, Canonical: []string{"agent approval review"}},
					{
						Effects: unchangedEffects(CardinalityExactOne), Name: "list", Invocation: InvocationExplicit,
						Summary: "List one exact Agent's waiting permission requests with their full tool input",
						Usage:   []string{"projmux agent approval list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]"},
						Notes: []string{
							"Process Antigravity and Grok list saved ACP requests with only the offered one-time answers. There is no tmux or review fallback.",
							"A Claude Agent lists the permission requests captured while `config agent-approvals --answering projmux` is set.",
							"A Codex Agent lists the pending approvals of its exact native control binding in either answering way: toolName is the approval kind, toolInput its details, answers the flags `agent approval answer` can send, and denyDecision what --deny sends (decline: the turn continues; cancel: the turn stops). An ambiguous request id, or one offering neither allow nor deny, is marked for `agent approval review`.",
							"A listed request may already have been answered in Claude Code's own prompt, the Codex TUI, or `agent approval review`, which stay usable; the first answer wins.",
						},
						Canonical: []string{"agent approval list"},
						Outputs:   []OutputMode{OutputModeJSON},
					},
					{
						Effects: unchangedEffects(CardinalityExactOne), Name: "answer", Invocation: InvocationExplicit,
						Summary: "Allow or deny one waiting permission request once; the first answer wins",
						Usage:   []string{"projmux agent approval answer <agent-ref> <request-id> (--allow | --deny) [--via <popup|cli|client>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]..."},
						Notes: []string{
							"For process Antigravity and Grok, --allow records allow_once and --deny records reject_once only when offered. The owner delivers the saved decision; it never selects a persistent grant.",
							"--allow runs that one tool call as requested; it never changes a permission rule or the tool input. --deny blocks it. Exactly one of them is required.",
							"--via (default cli) is recorded in the audit log as the caller reports it; it is not verified. It takes popup, cli, or an operator client name under the same rule as `agent turn interrupt --via`; another name is refused as operator-client-invalid.",
							"A second or late answer, or one on a request already answered in Claude Code's own prompt, is refused as permission-not-pending.",
							"For a Codex Agent, --allow sends accept, never a widened grant; --deny sends decline when offered, otherwise cancel, which also interrupts the turn; nothing runs either way. A request offering no fitting decision is refused as permission-decision-unavailable, and the result line names the decision sent. It needs `config agent-approvals --answering projmux`, an unknown or ambiguous id is permission-not-pending, and the allowed or denied audit line is written before the answer is sent. `agent approval review` keeps every decision and the picker.",
						},
						Canonical: []string{"agent approval answer"},
					},
				},
			},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "review", Invocation: InvocationNatural, Summary: "Start a native review on an exact-bound Codex Agent", Usage: []string{"projmux agent review [<agent-ref>] [--agent <ref>] [--base <branch> | --commit <sha> | --instructions <text>]"}, Canonical: []string{"agent review"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "integrate", Invocation: InvocationExplicit, Summary: "Install, remove, or preview provider hooks and tmux-bell integration", Usage: []string{"projmux agent integrate <codex|claude|antigravity|tmux-bell> [--remove] [--dry-run]"}, Canonical: []string{"agent integrate"}},
			{
				Effects:    unchangedEffects(CardinalityUnchanged),
				Name:       "usage",
				Invocation: InvocationFanOut,
				Summary:    "Read provider account usage quota snapshots",
				Usage:      []string{"projmux agent usage [--model <codex|claude|antigravity|all>] [--window <name>] [--json] [--force]", "projmux agent usage --history [--json] [--model <provider>] [--window <name>] [--metric <name>]"},
				Canonical:  []string{"agent usage"},
			},
			{
				Effects:    unchangedEffects(CardinalityExactOne),
				Name:       "capabilities",
				Invocation: InvocationNatural,
				Summary:    "Read static provider support or one exact Agent's Registry-backed runtime eligibility",
				Usage:      []string{"projmux agent capabilities [<agent-ref> | --provider <codex|claude|antigravity|grok>] [-o json] [--json]"},
				Canonical:  []string{"agent capabilities"},
				Outputs:    []OutputMode{OutputModeJSON},
			},
			{
				// Claude defaults to the static core list; Codex reads the
				// running app-server. Both lists are suggestions, not allowlists.
				Effects:    unchangedEffects(CardinalityUnchanged),
				Name:       "models",
				Invocation: InvocationNatural,
				Summary:    "List model suggestions for Claude (default) or Codex (app-server); other names are still accepted",
				Usage:      []string{"projmux agent models [--provider <claude|codex>] [-o json]"},
				Canonical:  []string{"agent models"},
				Outputs:    []OutputMode{OutputModeJSON},
			},
			{
				Effects: agentDeliveryEffects(CardinalityExactOne), Name: "message", Invocation: InvocationRefusal,
				Summary: "Exchange bounded untrusted coordination messages; --source selects a source Agent anchor, not caller authentication (default: active Pane)",
				Usage: []string{
					"projmux agent message send <agent-ref> [--source <agent-ref>] [--message-ref <ref>] [--reply-to <ref>] [--ttl <duration>] -- <text>", "projmux agent message send <agent-ref> --operator [--ttl <duration>] [--wait <duration>] -- <text>",
					"projmux agent message status <message-ref> [-o json]",
				},
				Canonical: []string{"agent message send", "agent message status"},
				Children: []Route{
					{Effects: agentDeliveryEffects(CardinalityExactOne), Name: "send", Invocation: InvocationExplicit, Summary: "Submit bounded peer coordination; --source selects a source Agent anchor, not caller authentication (default: active Pane); exits nonzero after printing a failed, refused, expired, or stale receipt", Usage: []string{"projmux agent message send <agent-ref> [--source <agent-ref>] [--message-ref <ref>] [--reply-to <ref>] [--ttl <duration>] -- <text>", "projmux agent message send <agent-ref> --operator [--ttl <duration>] [--wait <duration>] -- <text>"}, Canonical: []string{"agent message send"}},
					{Effects: agentDeliveryEffects(CardinalityUnchanged), Name: "status", Invocation: InvocationExplicit, Summary: "Read a payload-free broker delivery receipt", Usage: []string{"projmux agent message status <message-ref> [-o json]"}, Canonical: []string{"agent message status"}, Outputs: []OutputMode{OutputModeJSON}},
				},
			},
			{Effects: unchangedEffects(CardinalityExactOne), Name: "wait", Invocation: InvocationExplicit, Summary: "Wait read-only for one exact Agent's Registry-backed idle observation", Usage: []string{"projmux agent wait <agent-ref> [--until idle] [--timeout <duration>] [-o json]"}, Canonical: []string{"agent wait"}, Outputs: []OutputMode{OutputModeJSON}},
			{
				// The question channel answers an opted-in Claude or Codex Agent's
				// questions from the command line. enable and
				// disable change one Agent annotation; list and answer read
				// and settle the question records the installed PreToolUse
				// hook holds open.
				Effects:    unchangedEffects(CardinalityExactOne),
				Name:       "question",
				Invocation: InvocationExplicit,
				Summary:    "Answer one exact Claude, Codex or process Antigravity Agent's current or waiting questions",
				Usage:      []string{"projmux agent question enable <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...", "projmux agent question disable <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...", "projmux agent question ask <agent-ref> --questions <JSON-array> [--expires-in <duration>] [-o json]", "projmux agent question list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]", "projmux agent question answer <agent-ref> <question-id> [--option <n>=<label>]... [--index <n>=<k>]... [--text <n>=<text>]... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...", "projmux agent question decline <agent-ref> <question-id> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]..."},
				Canonical:  []string{"agent question enable", "agent question disable", "agent question ask", "agent question list", "agent question answer", "agent question decline"},
				Children: []Route{
					{Effects: unchangedEffects(CardinalityExactOne), Name: "enable", Invocation: InvocationExplicit, Summary: "Deprecated compatibility command; questions follow the global setting; no effect", Usage: []string{"projmux agent question enable <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]..."}, Canonical: []string{"agent question enable"}},
					{Effects: unchangedEffects(CardinalityExactOne), Name: "disable", Invocation: InvocationExplicit, Summary: "Deprecated compatibility command; questions follow the global setting; no effect", Usage: []string{"projmux agent question disable <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]..."}, Canonical: []string{"agent question disable"}},
					{Effects: unchangedEffects(CardinalityExactOne), Name: "ask", Invocation: InvocationExplicit, Summary: "Record an asynchronous question and return immediately; results arrive as peer messages", Usage: []string{"projmux agent question ask <agent-ref> --questions <JSON-array> [--expires-in <duration>] [-o json]"}, Canonical: []string{"agent question ask"}, Outputs: []OutputMode{OutputModeJSON}},
					{Effects: unchangedEffects(CardinalityExactOne), Name: "list", Invocation: InvocationExplicit, Summary: "List one exact Agent's waiting and recent questions", Usage: []string{"projmux agent question list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]"}, Canonical: []string{"agent question list"}, Outputs: []OutputMode{OutputModeJSON}},
					{Effects: unchangedEffects(CardinalityExactOne), Name: "answer", Invocation: InvocationExplicit, Summary: "Answer one waiting question by option label, option number, or explicit free text", Usage: []string{"projmux agent question answer <agent-ref> <question-id> [--option <n>=<label>]... [--index <n>=<k>]... [--text <n>=<text>]... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]..."}, Canonical: []string{"agent question answer"}},
					{Effects: unchangedEffects(CardinalityExactOne), Name: "decline", Invocation: InvocationExplicit, Summary: "Decline a CLI async, native async Codex or process Antigravity question set", Usage: []string{"projmux agent question decline <agent-ref> <question-id> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]..."}, Canonical: []string{"agent question decline"}},
				},
			},
			{
				// The session history lists the Claude or Codex conversations an Agent
				// has moved through: the append-only history file joined with
				// the conversation `status.sessionRef` records now. `backfill`
				// adds estimated rows for sessions from before the history;
				// `project` lists the sessions attributed to one Project;
				// `attribute` persists the current Registry affiliation of
				// rows that carry none.
				Effects:    unchangedEffects(CardinalityExactOne),
				Name:       "sessions",
				Invocation: InvocationExplicit,
				Summary:    "List the conversations an Agent or a Project has moved through, read one of an Antigravity Agent, backfill past Claude sessions from delivered message frames, or persist their current Registry affiliation",
				Usage:      []string{"projmux agent sessions list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]", "projmux agent sessions read <agent-ref> [--session <conversation-id>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]", "projmux agent sessions backfill [--dry-run] [-o json]", "projmux agent sessions project <project-ref> [-o json]", "projmux agent sessions attribute [--dry-run] [-o json]"},
				Canonical:  []string{"agent sessions list", "agent sessions read", "agent sessions backfill", "agent sessions project", "agent sessions attribute"},
				Children: []Route{
					{Effects: unchangedEffects(CardinalityExactOne), Name: "list", Invocation: InvocationExplicit, Summary: "List one exact Agent's recorded and current conversations in time order", Usage: []string{"projmux agent sessions list <agent-ref> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]"}, Canonical: []string{"agent sessions list"}, Outputs: []OutputMode{OutputModeJSON}},
					{Effects: unchangedEffects(CardinalityExactOne), Name: "read", Invocation: InvocationExplicit, Summary: "Read one past conversation of an exact Antigravity Agent, by default its current one", Notes: []string{"projmux asks a separate Antigravity process to load the conversation and then ends it. It sends no prompt and uses no model turn; the Agent may be running or stopped.", "The JSON projection holds the provider's update objects oldest first, in the shape live provider events carry, and omitted counts older updates left out beyond 16 MiB. Sent images are not replayed.", "Refusals are sessions-provider-unsupported (not Antigravity), sessions-session-not-found (not in agent sessions list) and sessions-read-failed (not installed, not signed in, or refused by Antigravity)."}, Usage: []string{"projmux agent sessions read <agent-ref> [--session <conversation-id>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o json]"}, Canonical: []string{"agent sessions read"}, Outputs: []OutputMode{OutputModeJSON}},
					// The one explicit reader of Claude transcript contents:
					// read-only, and only to attribute a past session to the
					// single Agent its delivered coordination frames name.
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "backfill", Invocation: InvocationExplicit, Summary: "Append past Claude sessions attributable to exactly one Agent by their delivered message frames as estimated history", Usage: []string{"projmux agent sessions backfill [--dry-run] [-o json]"}, Canonical: []string{"agent sessions backfill"}, Outputs: []OutputMode{OutputModeJSON}},
					// Read-only: history rows are attributed by the affiliation
					// they recorded, else by the current Registry's chain.
					{Effects: unchangedEffects(CardinalityExactOne), Name: "project", Invocation: InvocationExplicit, Summary: "List the conversations attributed to one exact Project, by recorded affiliation or the current Registry", Usage: []string{"projmux agent sessions project <project-ref> [-o json]"}, Canonical: []string{"agent sessions project"}, Outputs: []OutputMode{OutputModeJSON}},
					// Reads only the history file and the current Registry, and
					// appends one row per conversation the Registry attributes.
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "attribute", Invocation: InvocationExplicit, Summary: "Append the current Registry affiliation of sessions whose history rows carry no Project, so they stay attributed after their Agent is deleted", Usage: []string{"projmux agent sessions attribute [--dry-run] [-o json]"}, Canonical: []string{"agent sessions attribute"}, Outputs: []OutputMode{OutputModeJSON}},
				},
			},
		},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "attention",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 18,
		Summary:        "View and manage live tmux pane attention state",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux attention toggle [pane]",
			"projmux attention clear [pane]",
			"projmux attention arm [pane]",
			"projmux attention list [--json] [--all]",
			"projmux attention window [window] [style]",
		},
		Canonical: []string{"attention list", "attention toggle", "attention clear", "attention arm", "attention window"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityExactOne), Name: "toggle", Invocation: InvocationNatural, Summary: "Toggle attention state for a pane", CanonicalSummary: "Toggle live Pane attention state", CanonicalNodeOrder: 2, Usage: []string{"projmux attention toggle [pane]"}, Canonical: []string{"attention toggle"}},
			{Effects: unchangedEffects(CardinalityExactOne), Name: "clear", Invocation: InvocationNatural, Summary: "Clear attention state for a pane", CanonicalSummary: "Clear live Pane attention state", CanonicalNodeOrder: 3, Usage: []string{"projmux attention clear [pane]"}, Canonical: []string{"attention clear"}},
			{Effects: unchangedEffects(CardinalityExactOne), Name: "arm", Invocation: InvocationNatural, Summary: "Arm focus-only attention consumption", CanonicalNodeOrder: 4, Usage: []string{"projmux attention arm [pane]"}, Canonical: []string{"attention arm"}},
			{Effects: unchangedEffects(CardinalityZeroOrMore), Name: "list", Invocation: InvocationNatural, Summary: "List live pane attention state", CanonicalSummary: "List live Pane attention state", CanonicalNodeOrder: 1, Usage: []string{"projmux attention list [--json] [--all]"}, Canonical: []string{"attention list"}},
			{Effects: unchangedEffects(CardinalityZeroOrMore), Name: "window", Invocation: InvocationNatural, Summary: "Render window-scoped attention badges", CanonicalNodeOrder: 5, Usage: []string{"projmux attention window [window] [style]"}, Canonical: []string{"attention window"}},
		},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "attach",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 6,
		Summary:        "Enter a Project runtime from outside tmux",
		Disposition:    DispositionCanonical,
		Usage:          []string{"projmux attach project <ref>"},
		Canonical:      []string{"attach project"},
		Children: []Route{
			{
				Effects:          attachProjectEffects(),
				Name:             "project",
				Invocation:       InvocationExplicit,
				Summary:          "Enter a Project runtime from outside tmux, materializing it when offline",
				CanonicalSummary: "Enter a Project runtime from outside tmux",
				Usage:            []string{"projmux attach project <ref>"},
				Canonical:        []string{"attach project"},
			},
		},
	},
	{
		// The public config domain. It closes the gap the CLI information
		// architecture v2 track left open: generated tmux config was reachable
		// only through `tmux`, a route the internal isolation Phase classified as
		// plumbing and took out of the primary listing, so the two operations an
		// operator genuinely runs by hand had no public spelling at all.
		//
		// Every route is a parity alias forwarding raw argv to the tmux handler,
		// so stdout, stderr, the exit code, and the side effects are identical to
		// `tmux print-config`, `tmux print-app-config`, and `tmux apply`.
		//
		// `render` takes the artifact as a positional kind because projmux
		// generates two different tmux configs and the `tmux` route has always
		// had two printers for them. Both `print-config` and `print-app-config`
		// declare the canonical spelling `config render`, so a public `render`
		// that reached only one of them would leave the other with no public door
		// at all -- the same gap this route exists to close. Naming the artifact
		// also keeps the node a pure forwarder: dispatch reads leading tokens and
		// passes the remainder through untouched, so `DisableFlagParsing` stays
		// on everywhere and `--bin` remains the leaf parser's business.
		//
		// `apply` takes no kind because there is one: it writes the app config and
		// reloads the live server. `install` and `install-app` deliberately get no
		// public spelling -- they are installer plumbing, reachable only through
		// the hidden `tmux` / `internal tmux` routes, which are unchanged and
		// undeprecated. The summaries below name the exact artifact each route
		// touches so the public surface cannot be read as covering them.
		//
		// `providers` is the CLI door onto the enabled-providers policy that
		// `create agent`, `create window`, and `agent resume` enforce; their
		// disabled-provider refusal names it. It shares the Settings toggle's
		// writer, and like `edit` it rewrites a saved setting rather than any
		// resource, so it declares the same unchanged effects.
		//
		// `locale` and `agent-questions` are the CLI doors onto the central
		// settings every front shares: `[ui] locale`, and the way and window
		// the Claude question hook reads. They show the current value bare and
		// store through the same central writer the Settings rows use, so they
		// too declare unchanged effects.
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "config",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 21,
		Summary:        "Edit AI split-mode, enabled-provider, default-agent-host, locale, and agent-question settings; render or apply generated tmux configuration",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux config edit [--get|--set <mode>]",
			"projmux config providers [--enable <id>|--disable <id>]",
			"projmux config accounts add <name> --provider <codex|claude> --root <absolute-directory> [-o json]",
			"projmux config accounts list [-o json]",
			"projmux config accounts remove <name|uid:account-…> [-o json]",
			"projmux config locale [--set <value>]",
			"projmux config agent-host [--default <tmux|process>]",
			"projmux config agent-idle-sleep [--after <duration|off>]",
			"projmux config resources [--set <on|off>]",
			"projmux config ai-default-mode [--set <mode>]",
			"projmux config statusbar-visibility [--key <leaf> --set <on|off>]",
			"projmux config agent-questions [--answering <claude|projmux>] [--window <seconds|unlimited>]",
			"projmux config agent-approvals [--answering <claude|projmux>] [--window <seconds>]",
			"projmux config render standalone|app [--bin <path>]",
			"projmux config apply [--bin <path>] [--config <path>] [--socket <name>] [--no-reload]",
		},
		Canonical: []string{"config edit", "config providers", "config accounts add", "config accounts list", "config accounts remove", "config locale", "config agent-questions", "config agent-approvals", "config agent-host", "config agent-idle-sleep", "config resources", "config ai-default-mode", "config statusbar-visibility", "config render", "config apply"},
		Children: []Route{
			{
				Effects:    unchangedEffects(CardinalityUnchanged),
				Name:       "edit",
				Invocation: InvocationNatural,
				Summary:    "Edit the AI split-mode configuration",
				Usage:      []string{"projmux config edit [--get|--set <mode>]"},
				Notes: []string{
					"`--get` prints the TUI split default `tmux-ai-split-mode` when it holds a valid mode, else the central `ai-new-window-mode`, else `selective`. `--set` writes only `tmux-ai-split-mode`.",
				},
				Canonical: []string{"config edit"},
			},
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "providers",
				Invocation:       InvocationNatural,
				Summary:          "List AI providers as enabled or disabled; --enable or --disable changes one",
				CanonicalSummary: "List or change the enabled AI providers",
				Usage: []string{
					"projmux config providers",
					"projmux config providers --enable <id>",
					"projmux config providers --disable <id>",
				},
				Canonical: []string{"config providers"},
			},
			{
				Effects:    unchangedEffects(CardinalityUnchanged),
				Name:       "accounts",
				Invocation: InvocationRefusal,
				Summary:    "Register, list, or retire non-sensitive provider account references",
				Usage:      []string{"projmux config accounts add <name> --provider <codex|claude> --root <absolute-directory> [-o json]", "projmux config accounts list [-o json]", "projmux config accounts remove <name|uid:account-…> [-o json]"},
				Canonical:  []string{"config accounts add", "config accounts list", "config accounts remove"},
				Notes:      []string{"Registration only canonicalizes and stats an existing directory. Authentication remains unverified; no credentials, provider execution, or Agent lifecycle changes. Removal retains a tombstone; same-name re-registration creates a fresh UID. Unknown write outcomes must not be automatically retried."},
				Children: []Route{
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "add", Invocation: InvocationExplicit, Summary: "Register a non-sensitive provider directory reference", Usage: []string{"projmux config accounts add <name> --provider <codex|claude> --root <absolute-directory> [-o json]"}, Canonical: []string{"config accounts add"}, Outputs: []OutputMode{OutputModeJSON}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "list", Invocation: InvocationNatural, Summary: "List active provider account references", Usage: []string{"projmux config accounts list [-o json]"}, Canonical: []string{"config accounts list"}, Outputs: []OutputMode{OutputModeJSON}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "remove", Invocation: InvocationExplicit, Summary: "Retire an exact account name or UID reference", Usage: []string{"projmux config accounts remove <name|uid:account-…> [-o json]"}, Canonical: []string{"config accounts remove"}, Outputs: []OutputMode{OutputModeJSON}},
				},
			},
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "locale",
				Invocation:       InvocationNatural,
				Summary:          "Show the [ui] locale setting and its config.toml; --set stores a new one",
				CanonicalSummary: "Show or change the [ui] locale setting",
				Usage: []string{
					"projmux config locale",
					"projmux config locale --set <value>",
				},
				Canonical: []string{"config locale"},
			},
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "agent-questions",
				Invocation:       InvocationNatural,
				Summary:          "Show how Claude and Codex agent questions are answered and how long they wait; --answering or --window changes them",
				CanonicalSummary: "Show or change how agent questions are answered and how long they wait",
				Usage: []string{
					"projmux config agent-questions",
					"projmux config agent-questions --answering <claude|projmux>",
					"projmux config agent-questions --window <seconds|unlimited>",
				},
				Canonical: []string{"config agent-questions"},
			},
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "agent-approvals",
				Invocation:       InvocationNatural,
				Summary:          "Show how agent permission requests are answered and how long a captured one waits; --answering or --window changes them",
				CanonicalSummary: "Show or change how agent permission requests are answered and how long they wait",
				Usage:            []string{"projmux config agent-approvals [--answering <claude|projmux>] [--window <seconds>]"},
				Notes: []string{
					"`claude` (default) leaves every Claude request to Claude Code's own prompt and refuses `agent approval answer`. `projmux` also captures Claude permission requests and lets `agent approval answer` allow or deny Claude and Codex requests remotely; the provider's own prompt stays usable and the first answer wins.",
					"Codex approvals are never captured: the provider holds them, `agent approval list` shows them in either way, and `agent approval review` answers them in either way.",
					"--window is 60..3600 seconds (default 900); there is no unlimited value. An unanswered request expires with no decision.",
				},
				Canonical: []string{"config agent-approvals"},
			},
			{
				Effects:    unchangedEffects(CardinalityUnchanged),
				Name:       "agent-host",
				Invocation: InvocationNatural,
				Summary:    "Show the central default agent host; --default stores tmux or process",
				Usage:      []string{"projmux config agent-host [--default <tmux|process>]"},
				Notes:      []string{"Reads and writes agent-default-host in the central config directory. Unset or invalid stored values read as tmux. Prints `default <host>` after a read or save. Public CLI new Agents follow this value when --host is omitted; process selects detached startup. Explicit --host wins, and explicit process retains foreground ownership."},
				Canonical:  []string{"config agent-host"},
			},
			{
				Effects:    unchangedEffects(CardinalityUnchanged),
				Name:       "agent-idle-sleep",
				Invocation: InvocationNatural,
				Summary:    "Show how long an idle process Agent waits before it sleeps; --after stores a duration or off",
				Usage:      []string{"projmux config agent-idle-sleep [--after <duration|off>]"},
				Notes:      []string{"Reads and writes agent-idle-sleep in the central config directory. Unset reads as 30m; a stored value that cannot be read reads as off. --after takes a duration of at least 1m, such as 45m or 2h, or off. Prints `after <value>` after a read or save. Only a detached headless Claude or Codex Agent is put to sleep, and a running owner follows a changed value."},
				Canonical:  []string{"config agent-idle-sleep"},
			},
			{
				Effects:    unchangedEffects(CardinalityUnchanged),
				Invocation: InvocationNatural,
				Name:       "resources",
				Summary:    "Read or change central resource sampling; returns JSON",
				Usage:      []string{"projmux config resources [--set <on|off>]"},
				Notes:      []string{"Reads and writes live-resources only; default off. JSON resources reports effective, saved, source (default/saved), and invalid. Does not start sampling or reload tmux."},
				Canonical:  []string{"config resources"},
			},
			{
				Effects:    unchangedEffects(CardinalityUnchanged),
				Invocation: InvocationNatural,
				Name:       "ai-default-mode",
				Summary:    "Read or change the central default AI window mode; returns JSON",
				Usage:      []string{"projmux config ai-default-mode [--set <mode>]"},
				Notes:      []string{"Modes: claude, codex, antigravity, selective, resume, shell. Default selective. Front overrides still win; saving does not launch a provider."},
				Canonical:  []string{"config ai-default-mode"},
			},
			{
				Effects:    unchangedEffects(CardinalityUnchanged),
				Invocation: InvocationNatural,
				Name:       "statusbar-visibility",
				Summary:    "Read or patch central status bar visibility; returns JSON",
				Usage:      []string{"projmux config statusbar-visibility [--key <leaf> --set <on|off>]"},
				Notes:      []string{"Reads all 12 central leaves in key order. --key and --set must appear together. Leaf keys: notifications-hud, agent-usage-hud, project, working-directory, git, clock, agent-usage-provider-claude, agent-usage-provider-codex, agent-usage-window-claude-5h, agent-usage-window-claude-weekly, agent-usage-window-codex-5h, agent-usage-window-codex-weekly. Defaults on except codex-5h off. settings-launcher is TUI only and refused. Patches preserve other values and unknown stored fields; concurrent writers are not serialized. Front overrides still win; their settings are not written. JSON reports effective, saved, source (default/central), and invalid with existing loader semantics."},
				Canonical:  []string{"config statusbar-visibility"},
			},
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "render",
				Invocation:       InvocationExplicit,
				Summary:          "Print a generated tmux config to stdout; writes nothing",
				CanonicalSummary: "Print a generated tmux config to stdout",
				Usage: []string{
					"projmux config render standalone [--bin <path>]",
					"projmux config render app [--bin <path>]",
				},
				Canonical: []string{"config render"},
				Children: []Route{
					{
						Effects:    unchangedEffects(CardinalityUnchanged),
						Name:       "standalone",
						Invocation: InvocationExplicit,
						Summary:    "Print the snippet you source from your own tmux.conf",
						Usage:      []string{"projmux config render standalone [--bin <path>]"},
						Canonical:  []string{"config render"},
					},
					{
						Effects:    unchangedEffects(CardinalityUnchanged),
						Name:       "app",
						Invocation: InvocationExplicit,
						Summary:    "Print the config the app-owned projmux tmux server runs from",
						Usage:      []string{"projmux config render app [--bin <path>]"},
						Canonical:  []string{"config render"},
					},
				},
			},
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "apply",
				Invocation:       InvocationFanOut,
				Summary:          "Write the generated app tmux config and reload the live projmux server",
				CanonicalSummary: "Write the generated app tmux config and reload the live server",
				Usage:            []string{"projmux config apply [--bin <path>] [--config <path>] [--socket <name>] [--no-reload]"},
				Canonical:        []string{"config apply"},
			},
		},
	},
	{
		// The create verb. An Agent split is `create agent`, and a shell split
		// is `create pane`, because a plain shell surface is a Pane and never
		// an Agent.
		//
		// Every kind is resource-backed and shares one parser. `--project` is a
		// scope flag, not a mode selector: omitted, the scope comes from the
		// active managed runtime, and there is no second product model behind
		// its absence.
		//
		// The kinds and the provider shortcuts share one handler and one schema.
		// A shortcut is a spelling of `create agent --provider <id>`, so it is
		// listed apart from the resource kinds and is never counted as one.
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "create",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 3,
		Summary:        "Create Projmux resources",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux create project --root <absolute-path> [--name <name>] [--label key=value]... [-o <mode>]",
			"projmux create window [--host tmux|process] [--project <ref> | -p <ref>] [--provider shell|<provider>] [--creator uid:<agent>] [--name <name>] [--label key=value]... [-o <mode>] [-- <payload>]",
			"projmux create pane [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]",
			"projmux create agent [--host tmux|process] [--detach] [--provider <provider>] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--interactive-only] [--model <model>] [--effort <level>] [--instructions <name>] [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]",
			"projmux create codex [--host tmux|process] [--detach] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--interactive-only] [--model <model>] [--effort <level>] [--instructions <name>] [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]",
			"projmux create claude [--host tmux|process] [--detach] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--model <model>] [--effort <level>] [--instructions <name>] [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]",
			"projmux create antigravity [--host tmux|process] [--detach] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]",
			"projmux create notification --text <s> --target <SESSION[:WINDOW[.PANE]]> [--socket <s>] [--severity info|warn|critical] [--source <source>] [--ttl <seconds>] [--id <id>] [--json]",
		},
		Canonical: []string{"create project", "create window", "create pane", "create agent", "create notification", "create codex", "create claude", "create antigravity"},
		Children: []Route{
			{
				// The explicit Project bootstrap. It is the only route that adds a
				// Project, which is what makes a filesystem scan stop being one:
				// discovery finds candidate directories and this decides that one
				// exact path is a managed resource.
				//
				// Registration is Registry-only -- no session, window or pane is
				// materialized -- so `-o pane-id` is deliberately absent from the
				// projections it advertises.
				Effects:          createProjectEffects(),
				Name:             "project",
				Invocation:       InvocationExplicit,
				Summary:          "Register one exact filesystem path as a Registry Project; no runtime is materialized",
				CanonicalSummary: "Register one exact filesystem path as a Registry Project",
				Usage: []string{
					"projmux create project --root <absolute-path> [--name <name>] [--label key=value]... [-o <mode>]",
				},
				Notes: []string{
					"Without `--name` a new Project is named after its root directory, sanitized into a valid name (`my repo` becomes `my-repo`). When that basename is empty (the filesystem root) or another Project already holds it, the Project is named by its exact uid instead; no numbered variant is ever invented.",
					"An explicit `--name` that another Project holds exits 2 with no Registry write. A root that is already registered reuses its Project; an explicit `--name` there must match the stored name.",
				},
				Outputs:   createProjectOutputModes,
				Canonical: []string{"create project"},
			},
			{
				// A Window is always created together with the initial Pane it
				// owns, and that Pane's uid is stored as the Window's
				// compatibility shell ref -- the anchor a later `create pane` splits
				// when no explicit --pane is given.
				//
				// `--provider` names what that first Pane is. Omitted, and with
				// `shell` spelled out loud, it is the shell Pane above. Naming an
				// Agent provider instead opens that Agent as the Window's only
				// Pane, in one transaction: a provider that refuses leaves no
				// Window at all. The saved UI split mode is never consulted --
				// this route's result is decided by its own argv.
				Effects:          createResourceEffects(CardinalityExactOne),
				Name:             "window",
				Invocation:       InvocationNatural,
				Summary:          "Create a Window below one Project, opening on a shell Pane or on one Agent; the runtime is materialized detached",
				CanonicalSummary: "Create a Window opening on a shell Pane or one Agent",
				Usage: []string{
					"projmux create window [--host tmux|process] [--project <ref> | -p <ref>] [--provider shell|<provider>] [--creator uid:<agent>] [--name <name>] [--label key=value]... [-o <mode>] [-- <payload>]",
				},
				Notes:     []string{creatorFlagNote, "With an Agent --provider, omitted --host follows config agent-host; process selects detached startup. Without --host, a create run by a process-hosted Agent (observed from its process chain, never from --creator) is process-hosted with detached startup, whatever the saved default is. Shell-only Windows remain tmux. Explicit --host overrides the setting. --host process creates a virtual Window with one foreground-owned Claude, Codex, Antigravity or Grok Agent, no shell, and no tmux calls. It requires an explicit Project and --provider claude|codex|antigravity|grok; missing providers fail with process-window-provider-required and other providers (including shell) with process-window-provider-unsupported before any write. Keep stdin open; EOF stops the owned provider. The payload is the Agent initial task.", "A virtual Window materializes when it needs tmux. create agent, create pane, and agent relaunch --host tmux use the requested Pane as its first tmux Pane without adding a shell. focus window uid:<ref> opens one shell. open and attach use an existing terminal Window, or materialize the primary Window with one shell when all Windows are virtual. Project picker and sidebar selection retain the virtual-primary-window refusal until virtual navigation is supported. Process Pane actions retain their process capability refusals."},
				Outputs:   receiptOutputModes,
				Canonical: []string{"create window"},
			},
			{
				// One resource-backed spelling. It resolves Windows from the
				// registry, anchors on an explicit Pane or each Window's exact
				// role-agnostic anchorPaneRef, splits
				// detached, and never moves the client. With no scope flag at
				// all the Project, the Window, and the anchor come from the
				// active managed runtime, so the split lands where the operator
				// is looking.
				Effects:          createResourceEffects(CardinalityOneOrMore),
				Name:             "pane",
				Invocation:       InvocationNatural,
				Summary:          "Create a shell Pane detached on an explicit Pane or the Window's exact shell or Agent anchor",
				CanonicalSummary: "Create a shell Pane below a Window",
				Usage: []string{
					"projmux create pane [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]",
				},
				Outputs:   receiptOutputModes,
				Canonical: []string{"create pane"},
			},
			{
				// One resource-backed spelling, sharing `create pane`'s scope
				// rule. It allocates a Window-owned Agent plus its managed Pane,
				// splits the resolved Windows detached, and never moves the
				// client.
				Effects:          createResourceEffects(CardinalityOneOrMore),
				Name:             "agent",
				Invocation:       InvocationNatural,
				Summary:          "Create an Agent detached on an explicit Pane or the Window's exact shell or Agent anchor; --provider or the selected profile names the provider",
				CanonicalSummary: "Create an Agent and its managed Pane",
				Usage: []string{
					"projmux create agent [--host tmux|process] [--detach] [--provider <provider>] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--interactive-only] [--model <model>] [--effort <level>] [--instructions <name>] [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]",
				},
				Notes: []string{
					"Omitted --host follows config agent-host --default tmux|process (unset: tmux). Without --host, a create run by a process-hosted Agent (observed from its process chain, never from --creator) is process-hosted with detached startup, whatever the saved default is. Inferred process returns after detached startup, regardless of tty or stdin; explicit --host overrides the setting, and explicit --host process owns one foreground Claude, Codex, Antigravity or Grok Agent without tmux. Antigravity uses agy acp and prefixes launch instructions to the first user prompt. Only text input is supported; reverse requests are rejected. Grok runs only on the process host, through grok agent stdio with the sign-in of grok login; it takes text turns, interrupts and approvals, and refuses images, input to a running turn, questions and agent messages. Without the grok CLI or its sign-in the create fails and names the missing step. It requires an exact Project or Window, and accepts --create-window --window <exact name> to ensure a virtual Window when absent (an existing name is reused). It refuses fan-out, Pane anchors, placement, interactive modes, and -o pane-id before creation.",
					"Agent provider shortcuts accept the same host/detach policy. Explicit --detach=true or --detach=false overrides inferred lifetime; detach requires selected process. create agent --host process --detach returns exit 0 after verified startup and ownership; its Agent stays alive after stdin EOF, caller exit, terminal HUP, or caller provider group termination. Ownership reports foreground=detached; provider exit is read through existing termination records. agent stop stops one exact process generation after actual Wait and preserves its conversation. Direct create window --detach and tmux detach are unsupported. Reboot, logout, and whole service/cgroup or PID namespace termination survival are not guaranteed. An owner may reparent to the nearest subreaper; detachment does not escape its cgroup or PID namespace. Codex sandbox native tools may use a temporary PID namespace that ends with the tool, so detached Agents launched there may die after success.",
					"Foreground process creation exits with the provider's actual Wait exit code (signals: 128 + signal number). EOF, INT, and TERM stop the owned provider. Provider content never appears on stdout. Default output starts with Agent/Pane UID ownership; other projections keep their existing stdout and put ownership on stderr; -o none suppresses both displays.",
					"The foreground owner stops its provider on stdin EOF: </dev/null or closed stdin (CI steps, cron, nohup, or a noninteractive shell's &) can end it immediately. Keep stdin open, for example: `d=$(mktemp -d); mkfifo \"$d/in\"; exec 3<>\"$d/in\"; projmux create agent --host process --provider claude --project alpha <\"$d/in\"; exec 3>&-; rm -r \"$d\"`.",
					"Measured isolated foreground CLI exits (exit always follows actual provider Wait, rather than the owner's signal):\n\n| Owner/provider ending | Graceful EOF-aware stub | Provider requiring TERM |\n| --- | --- | --- |\n| Owner stdin EOF, including /dev/null | 0 | 143 |\n| Owner INT or TERM | 0 | 128 + the provider's actual signal |\n| Provider exits itself | Its exit code (tested: 9) | 143 for SIGTERM |",
					"Process post-create hooks run only with [hooks.post-create] runtime=\"process\"; this also opts the hook into process Agents, while tmux execution stays unchanged. Questions follow the global setting: native process questions use exact typed delivery; projmux questions retain their answer window. Approvals use agent approval commands. Default guidance explains process execution; off/custom guidance is unchanged.",
					"An explicit `--provider` wins, and a profile that names another provider is refused. Without `--provider`, the provider is the one named by the profile that `--profile <name>` or a `role` creation label selects.",
					"When neither decides it -- no profile, `--profile none`, or a profile without `provider` -- the create is refused as requiring `--provider`.",
					"Codex applies --instructions only when a new Agent starts with a prompt through its native thread. A promptless or --interactive-only Codex create with instructions is refused before creation.",
					creatorFlagNote,
				},
				Outputs:   receiptOutputModes,
				Canonical: []string{"create agent"},
			},
			{
				Effects:    unchangedEffects(CardinalityUnchanged),
				Name:       "notification",
				Invocation: InvocationExplicit,
				Summary:    "Create a pending notification row",
				Usage:      []string{"projmux create notification --text <s> --target <SESSION[:WINDOW[.PANE]]> [--socket <s>] [--severity info|warn|critical] [--source <source>] [--ttl <seconds>] [--id <id>] [--json]"},
				Canonical:  []string{"create notification"},
			},
			{
				Effects:    createResourceEffects(CardinalityOneOrMore),
				Name:       "codex",
				Invocation: InvocationNatural,
				Summary:    "Provider shortcut for create agent --provider codex",
				Usage: []string{
					"projmux create codex [--host tmux|process] [--detach] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--interactive-only] [--model <model>] [--effort <level>] [--instructions <name>] [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]",
				},
				Notes:            []string{"Omitted --host follows config agent-host (unset: tmux; process: detached startup). Without --host, a create run by a process-hosted Agent (observed from its process chain, never from --creator) is process-hosted with detached startup, whatever the saved default is. Explicit --host wins; explicit process is foreground. --detach=true|false overrides process lifetime; tmux detach is unsupported. The process restrictions of create agent also apply.", "Profile sandbox and approval apply on native and plain CLI creates. A plain CLI create with approval=untrusted is refused before creating an Agent.", "Instructions from --instructions or a Profile apply when the create includes a prompt and opens a native thread. Promptless and --interactive-only creates with instructions are refused."},
				ProviderShortcut: true,
				Outputs:          receiptOutputModes,
				Canonical:        []string{"create codex"},
			},
			{
				Effects:    createResourceEffects(CardinalityOneOrMore),
				Name:       "claude",
				Invocation: InvocationNatural,
				Summary:    "Provider shortcut for create agent --provider claude",
				Usage: []string{
					"projmux create claude [--host tmux|process] [--detach] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--model <model>] [--effort <level>] [--instructions <name>] [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]",
				},
				Notes:            []string{"Omitted --host follows config agent-host (unset: tmux; process: detached startup). Without --host, a create run by a process-hosted Agent (observed from its process chain, never from --creator) is process-hosted with detached startup, whatever the saved default is. Explicit --host wins; explicit process is foreground. --detach=true|false overrides process lifetime; tmux detach is unsupported. The process restrictions of create agent also apply."},
				ProviderShortcut: true,
				Outputs:          receiptOutputModes,
				Canonical:        []string{"create claude"},
			},
			{
				Effects:    createResourceEffects(CardinalityOneOrMore),
				Name:       "antigravity",
				Invocation: InvocationNatural,
				Summary:    "Provider shortcut for create agent --provider antigravity",
				Usage: []string{
					"projmux create antigravity [--host tmux|process] [--detach] [--project <ref> | -p <ref>] [--cwd <path>] [--add-dir <path>]... [--profile <name>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--create-window] [--all-windows | --primary-window] [--creator uid:<agent>] [--name <name>] [--label key=value]... [--placement right|down] [--cwd-from project|pane] [-o <mode>] [-- <payload>]",
				},
				Notes:            []string{"Omitted --host follows config agent-host (unset: tmux; process: detached startup). Without --host, a create run by a process-hosted Agent (observed from its process chain, never from --creator) is process-hosted with detached startup, whatever the saved default is. Explicit --host wins; explicit process is foreground. --detach=true|false overrides process lifetime; tmux detach is unsupported. The process restrictions of create agent also apply."},
				ProviderShortcut: true,
				Outputs:          receiptOutputModes,
				Canonical:        []string{"create antigravity"},
			},
		},
	},
	{
		// The registry-backed kinds own the cascade planner; `notification`
		// forwards raw argv to the handler that already owns it.
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "delete",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 13,
		Summary:        "Delete Projmux resources with an explicit cascade plan",
		Disposition:    DispositionCanonical,
		// The `<ref>` is bracketed for the same reason it is on `describe`:
		// omitting the whole selector is a meaningful invocation inside tmux,
		// where it addresses the active target. It is spelled `[<ref>...]`
		// rather than `<ref>...` and paired with `[--all]` because the two
		// bracketed forms are not interchangeable here -- an omitted selector
		// deletes exactly one resource, and the whole-registry fan-out has to be
		// asked for by name.
		//
		// Every summary below says "in the registry" rather than a bare "all",
		// deliberately and permanently. `--all` is the all-within-current-scope
		// spelling, and projmux has exactly one scope today: the registry. If a
		// later change ever gives the CLI a narrower default scope, "all" would
		// start reading as "all within that scope" while this route kept
		// deleting registry-wide, and that drift would be silent on a
		// destructive verb. Naming the scope in the string it prints is what
		// makes the drift loud instead.
		Usage: []string{
			"projmux delete project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]",
			"projmux delete window [<ref>...] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]",
			"projmux delete pane [<ref>...] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]",
			"projmux delete agent [<ref>...] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes] [--reason <text>]",
			"projmux delete notification <id> | --all",
		},
		Canonical: []string{"unregister project", "delete window", "delete pane", "delete agent", "delete notification"},
		Children: []Route{
			{
				// The deprecated spelling of `unregister project`.
				//
				// It is a source edge rather than a canonical owner, and it
				// shares the canonical route's effect record, so the two cannot
				// drift into different behavior. What it does not do is change:
				// removing it, or giving it the live-mirror cascade its three
				// sibling kinds have, would be a breaking change to every script
				// that already relies on runtime surviving a Project delete.
				Effects:    deleteProjectEffects(),
				Name:       "project",
				Invocation: InvocationNatural,
				Summary:    "Deprecated alias of unregister project; unregisters Projects and Registry descendants while preserving roots, Git/worktrees, and runtime",
				Aliases:    []string{"projects"},
				Usage:      []string{"projmux delete project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]"},
				Canonical:  []string{"unregister project"},
			},
			{
				Effects:          deleteChildEffects(),
				Name:             "window",
				Invocation:       InvocationNatural,
				Summary:          "Delete Registry Windows and every descendant Agent and Pane, killing an exact live tmux mirror when present and first stopping any running process Agent of the plan through its owner host, as delete pane and delete agent do; no selector inside tmux means the active Window, and --all means every Window in the registry",
				CanonicalSummary: "Delete a Window and its descendants",
				Aliases:          []string{"windows"},
				Usage:            []string{"projmux delete window [<ref>...] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]"},
				Canonical:        []string{"delete window"},
			},
			{
				Effects:          deleteChildEffects(),
				Name:             "pane",
				Invocation:       InvocationNatural,
				Summary:          "Delete Panes; an Agent-owned current Pane leaves its Agent Offline; no selector inside tmux means the active Pane, and --all means every Pane in the registry",
				CanonicalSummary: "Delete a Pane resource and its live binding",
				Aliases:          []string{"panes"},
				Usage:            []string{"projmux delete pane [<ref>...] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]"},
				// The rule is internal/app's (deletePlan).needsConfirmation: a
				// named exact-one leaf Pane is the only delete that skips the
				// prompt, and a Pane delete never ends its Window or session.
				Notes:     []string{"A selector that resolves to exactly one Pane deletes it without confirmation. No selector (the active Pane), --all, or several Panes need --yes, or a yes at the terminal prompt; without a terminal the delete is refused with exit 2. --dry-run only prints the plan."},
				Canonical: []string{"delete pane"},
			},
			{
				Effects:          deleteChildEffects(),
				Name:             "agent",
				Invocation:       InvocationNatural,
				Summary:          "Delete Agents and their managed Panes; projmux.io/protected labels refuse deletion; no selector inside tmux means the active Agent, and --all means every Agent in the registry",
				CanonicalSummary: "Delete an Agent and its managed Panes",
				Aliases:          []string{"agents"},
				Usage:            []string{"projmux delete agent [<ref>...] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes] [--reason <text>]"},
				Canonical:        []string{"delete agent"},
				Notes:            []string{reasonNote},
			},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "notification", Invocation: InvocationExplicit, Summary: "Delete pending notification rows", Aliases: []string{"notifications"}, Usage: []string{"projmux delete notification <id> | --all"}, Canonical: []string{"delete notification"}},
		},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "describe",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 2,
		Summary:        "Describe one Projmux resource",
		Disposition:    DispositionCanonical,
		// The `<ref>` is bracketed because omitting the whole selector is a
		// meaningful invocation inside tmux, where it addresses the active
		// target. Outside tmux it stays the ambiguity error it always was, so
		// the per-kind summaries say "inside tmux" rather than implying the
		// reference is optional everywhere.
		Usage: []string{
			"projmux describe project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... [-o <mode>]",
			"projmux describe window [<ref>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]",
			"projmux describe pane [<ref>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [-o <mode>]",
			"projmux describe agent [<ref>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]",
		},
		Canonical: []string{"describe project", "describe window", "describe pane", "describe agent"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityExactOne), Name: "project", Invocation: InvocationNatural, Summary: "Describe one Project resource; with no selector inside tmux, the active Project", CanonicalSummary: "Describe one Project resource", Aliases: []string{"projects"}, Usage: []string{"projmux describe project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... [-o <mode>]"}, Canonical: []string{"describe project"}, Outputs: readProjectionCatalog, AcceptedOutputs: sharedOutputModes},
			{Effects: unchangedEffects(CardinalityExactOne), Name: "window", Invocation: InvocationNatural, Summary: "Describe one Window resource; inside tmux a reference resolves within the active Project and no selector means the active Window", CanonicalSummary: "Describe one Window resource", Aliases: []string{"windows"}, Usage: []string{"projmux describe window [<ref>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]"}, Canonical: []string{"describe window"}, Outputs: readProjectionCatalog, AcceptedOutputs: sharedOutputModes},
			{Effects: unchangedEffects(CardinalityExactOne), Name: "pane", Invocation: InvocationNatural, Summary: "Describe one Pane resource; inside tmux a reference resolves within the active Project and no selector means the active Pane", CanonicalSummary: "Describe one Pane resource", Aliases: []string{"panes"}, Usage: []string{"projmux describe pane [<ref>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [-o <mode>]"}, Canonical: []string{"describe pane"}, Outputs: readProjectionCatalog, AcceptedOutputs: sharedOutputModes},
			{Effects: unchangedEffects(CardinalityExactOne), Name: "agent", Invocation: InvocationNatural, Summary: "Describe one Agent resource; inside tmux a reference resolves within the active Project and no selector means the Agent owning the active Pane", CanonicalSummary: "Describe one Agent resource", Aliases: []string{"agents"}, Usage: []string{"projmux describe agent [<ref>] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]"}, Canonical: []string{"describe agent"}, Outputs: readProjectionCatalog, AcceptedOutputs: sharedOutputModes},
		},
	},
	{
		Effects:     unchangedEffects(CardinalityUnchanged),
		Name:        "doctor",
		Invocation:  InvocationFanOut,
		Summary:     "Run read-only runtime and integration diagnostics",
		Disposition: DispositionShortcut,
		Usage:       []string{"projmux doctor [--json] [--section <name>] [--verbose]"},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "diagnostics",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 23,
		Summary:        "Read operational events or create an explicit local support report",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux diagnostics log [--json] [--tail <n>] [--level info|warn|error] [--component <name>] [--path]",
			"projmux diagnostics agent-hook [--tail <n>] [--json] [--path]",
			"projmux diagnostics report [--output <path>]",
		},
		Canonical: []string{"diagnostics log", "diagnostics agent-hook", "diagnostics report"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "log", Invocation: InvocationFanOut, Summary: "Read the bounded local operations journal", Usage: []string{"projmux diagnostics log [--json] [--tail <n>] [--level info|warn|error] [--component <name>] [--path]"}, Canonical: []string{"diagnostics log"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "agent-hook", Invocation: InvocationFanOut, Summary: "Read the bounded Agent hook ingest journal", Usage: []string{"projmux diagnostics agent-hook [--tail <n>] [--json] [--path]"}, Canonical: []string{"diagnostics agent-hook"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "report", Invocation: InvocationFanOut, Summary: "Create an explicit redacted local support report", Usage: []string{"projmux diagnostics report [--output <path>]"}, Canonical: []string{"diagnostics report"}},
		},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "focus",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 7,
		Summary:        "Move the current client to a live resource",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux focus project <ref> [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]",
			"projmux focus window <ref> {--project <ref> | -p <ref>} [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]",
			"projmux focus window uid:<uid> [--project <ref> | -p <ref>] [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]",
			"projmux focus pane <ref> {--project <ref> | -p <ref>} {--window <ref> | -w <ref>} [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]",
			"projmux focus pane uid:<uid> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>] [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]",
		},
		Canonical: []string{"focus project", "focus window", "focus pane"},
		Children: []Route{
			{
				Effects:            focusResourceEffects(),
				Name:               "project",
				Invocation:         InvocationExplicit,
				Summary:            "Move the current client to an already-live Project; never materializes",
				CanonicalSummary:   "Move the current client to a live Project",
				CanonicalSelfFirst: true,
				Usage:              []string{"projmux focus project <ref> [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]"},
				Notes: []string{
					"`<ref>` is the live tmux session name, or `uid:<uid>` for a Registry Project, which resolves to its `status.session.name`. A `uid:` ref uses the Project's recorded socket; an explicit `--socket` naming another server exits 2. The resolved session must still be live.",
				},
				Canonical: []string{"focus project"},
			},
			{
				Effects:            focusWindowEffects(),
				Name:               "window",
				Invocation:         InvocationExplicit,
				Summary:            "Move the current client to a Window; a virtual Window uid materializes with one shell",
				CanonicalSummary:   "Move the current client to a Window, materializing a virtual Window uid",
				CanonicalSelfFirst: true,
				Usage: []string{
					"projmux focus window <ref> {--project <ref> | -p <ref>} [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]",
					"projmux focus window uid:<uid> [--project <ref> | -p <ref>] [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]",
				},
				Notes: []string{
					"A plain `<ref>` is a live window name or `@id` and requires `--project`. `uid:<uid>` names a Registry Window, which resolves to its `status.runtimeID` inside its owning Project's session, so `--project` is optional; when given it must be that Project (`uid:` or its session name) or the route exits 2. `--project uid:<uid>` also works with a plain `<ref>`.",
					"A `uid:` resolution uses the Project's recorded socket; an explicit `--socket` naming another server exits 2. A virtual Window uid materializes with one shell in its Project session before navigation. If that socket has no tmux server, focus refuses without materialization and directs the caller to attach the Project first. A plain window reference must already be live.",
				},
				Canonical: []string{"focus window"},
			},
			{
				Effects:          focusResourceEffects(),
				Name:             "pane",
				Invocation:       InvocationExplicit,
				Summary:          "Move the current client to an already-live Pane in an exact live root session; never materializes",
				CanonicalSummary: "Move the current client to a live Pane",
				Usage: []string{
					"projmux focus pane <ref> {--project <ref> | -p <ref>} {--window <ref> | -w <ref>} [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]",
					"projmux focus pane uid:<uid> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>] [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>] [--json]",
				},
				Notes: []string{
					"A plain `<ref>` is a live pane name or `%id` and requires `--project` and `--window`. `uid:<uid>` names a Registry Pane, which resolves to its `status.activation.runtimeID` inside its owning Window and Project, so both flags are optional; when given they must match that owner chain or the route exits 2. `--project` and `--window` also accept `uid:<uid>` with a plain `<ref>`.",
					"A `uid:` resolution uses the Project's recorded socket; an explicit `--socket` naming another server exits 2. The resolved pane must still be live.",
				},
				Canonical: []string{"focus pane"},
			},
		},
	},
	{
		// The plural kinds are 0..N reads over the resource registry; the
		// singular `pane` is the exact-one read that also owns the `cwd` field
		// projection. `notifications` forwards raw argv to the handler that
		// already owns it.
		//
		// Every plural kind here accepts its singular as an alias except
		// `panes`. `pane` is already taken by the exact-one read below, and that
		// read is not the singular of this list: it resolves one Pane resource,
		// it owns `--current -o cwd`, and it is what `projmux current` maps onto.
		// Aliasing `pane` onto `panes` would delete a shipped route's meaning, so
		// the two stay separate canonical children and the asymmetry is
		// deliberate rather than an omission.
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "get",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 1,
		Summary:        "Read Projmux resources by selector",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux get project-candidates [-o json]",
			"projmux get projects [--project <ref> | -p <ref>] [--selector key=value]... [-o <mode>]",
			"projmux get windows [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all-projects | -A] [-o <mode>]",
			"projmux get panes [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--all-projects | -A] [-o <mode>]",
			"projmux get agents [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all-projects | -A] [-o <mode>]",
			"projmux get pane --current -o cwd",
			"projmux get pane [--current] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [-o <mode>]",
			"projmux get runtime sessions|windows|panes [--socket <name> | --socket-path <absolute>] [-o wide|json|none]",
			"projmux get notifications [--json] [--live] [--limit <n>] [--ui table|sidebar] [--client <tty>] [--severity <severity>]... [--source <source>]...",
		},
		Canonical: []string{"get project-candidates", "get projects", "get windows", "get panes", "get agents",
			"get runtime sessions", "get runtime windows", "get runtime panes",
			"get notifications", "get pane"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityZeroOrMore), Name: "project-candidates", Aliases: []string{"project-candidate"}, Invocation: InvocationFanOut, Summary: "List configured project candidate paths without writing pins or discovery memory", Usage: []string{"projmux get project-candidates [-o json]"}, Canonical: []string{"get project-candidates"}, Outputs: []OutputMode{OutputModeJSON}},
			{Effects: unchangedEffects(CardinalityZeroOrMore), Name: "projects", Invocation: InvocationFanOut, Summary: "List Project resources as NAME STATUS ACTIONS AGE; route-implied KIND is omitted, shifting stdout positions; -o wide retains KIND and diagnostics, and -o json retains kind and invocation context", CanonicalSummary: "List Project resources", Aliases: []string{"project"}, Usage: []string{"projmux get projects [--project <ref> | -p <ref>] [--selector key=value]... [-o <mode>]"}, Canonical: []string{"get projects"}, Outputs: listProjectionCatalog, AcceptedOutputs: acceptedListOutputModes},
			{
				Effects: unchangedEffects(CardinalityZeroOrMore),
				Name:    "windows", Summary: "List Window resources as NAME STATUS ACTIONS AGE; route-implied KIND is omitted, shifting stdout positions; -o wide retains KIND and diagnostics, and -o json retains kind and invocation context; inside tmux defaults to the active managed root, and --all-projects lists the whole Registry",
				Invocation:       InvocationNatural,
				CanonicalSummary: "List Window resources",
				Aliases:          []string{"window"}, Usage: []string{"projmux get windows [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all-projects | -A] [-o <mode>]"},
				Canonical: []string{"get windows"}, Outputs: listProjectionCatalog, AcceptedOutputs: acceptedListOutputModes,
			},
			{
				Effects: unchangedEffects(CardinalityZeroOrMore),
				Name:    "panes", Summary: "List Pane resources as NAME STATUS ACTIONS AGE; route-implied KIND is omitted, shifting stdout positions; -o wide retains KIND and diagnostics, and -o json retains kind and invocation context; inside tmux defaults to the active managed root, and --all-projects lists the whole Registry",
				Invocation:       InvocationNatural,
				CanonicalSummary: "List Pane resources",
				Usage:            []string{"projmux get panes [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [--all-projects | -A] [-o <mode>]"},
				Canonical:        []string{"get panes"}, Outputs: listProjectionCatalog, AcceptedOutputs: acceptedListOutputModes,
			},
			{
				Effects: unchangedEffects(CardinalityZeroOrMore),
				Name:    "agents", Summary: "List Agent resources as NAME STATUS ACTIONS AGE; route-implied KIND is omitted, shifting stdout positions; -o wide retains KIND and diagnostics, and -o json retains kind and invocation context; inside tmux defaults to the active managed root, and --all-projects lists the whole Registry",
				Invocation:       InvocationNatural,
				CanonicalSummary: "List Agent resources",
				Aliases:          []string{"agent"}, Usage: []string{"projmux get agents [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [--all-projects | -A] [-o <mode>]"},
				Canonical: []string{"get agents"}, Outputs: listProjectionCatalog, AcceptedOutputs: acceptedListOutputModes,
			},
			{
				// The Runtime diagnostics escape hatch. It is a child of `get`
				// rather than of the `runtime` domain because it is a read with a
				// projection, and every other `get` child is too; the `runtime`
				// domain owns the surfaces that act on the inventory.
				//
				// Its kinds are tmux object kinds, not resource kinds. A tmux
				// session is not a Projmux resource, a window here is any window
				// on the server rather than a Registry Window, and neither
				// accepts a selector -- most of what this route reports has no
				// name to resolve. The plural spellings stand alone with no
				// singular alias for the same reason `get pane` is not the
				// singular of `get panes`: an exact-one runtime read would have
				// to resolve an identity these objects do not have.
				Effects:    unchangedEffects(CardinalityZeroOrMore),
				Name:       "runtime",
				Invocation: InvocationFanOut,
				Namespace:  true,
				Summary:    "List every tmux Session, Window, and Pane on one exact server with its attribution",
				Usage: []string{
					"projmux get runtime sessions [--socket <name> | --socket-path <absolute>] [-o wide|json|none]",
					"projmux get runtime windows [--socket <name> | --socket-path <absolute>] [-o wide|json|none]",
					"projmux get runtime panes [--socket <name> | --socket-path <absolute>] [-o wide|json|none]",
				},
				Canonical: []string{"get runtime sessions", "get runtime windows", "get runtime panes"},
				Children: []Route{
					{
						Effects: unchangedEffects(CardinalityZeroOrMore),
						Name:    "sessions", Invocation: InvocationFanOut, Summary: "List every tmux session on one exact server with its attribution",
						Usage:     []string{"projmux get runtime sessions [--socket <name> | --socket-path <absolute>] [-o wide|json|none]"},
						Canonical: []string{"get runtime sessions"}, Outputs: runtimeProjectionCatalog,
					},
					{
						Effects: unchangedEffects(CardinalityZeroOrMore),
						Name:    "windows", Invocation: InvocationFanOut, Summary: "List every tmux window on one exact server with its attribution",
						Usage:     []string{"projmux get runtime windows [--socket <name> | --socket-path <absolute>] [-o wide|json|none]"},
						Canonical: []string{"get runtime windows"}, Outputs: runtimeProjectionCatalog,
					},
					{
						Effects: unchangedEffects(CardinalityZeroOrMore),
						Name:    "panes", Invocation: InvocationFanOut, Summary: "List every tmux pane on one exact server with its attribution",
						Usage:     []string{"projmux get runtime panes [--socket <name> | --socket-path <absolute>] [-o wide|json|none]"},
						Canonical: []string{"get runtime panes"}, Outputs: runtimeProjectionCatalog,
					},
				},
			},
			{Effects: unchangedEffects(CardinalityZeroOrMore), Name: "notifications", Invocation: InvocationFanOut, Summary: "List pending notification rows", Aliases: []string{"notification"}, Usage: []string{"projmux get notifications [--json] [--live] [--limit <n>] [--ui table|sidebar] [--client <tty>] [--severity <severity>]... [--source <source>]..."}, Canonical: []string{"get notifications"}},
			{
				Effects:          unchangedEffects(CardinalityExactOne),
				Name:             "pane",
				Invocation:       InvocationNatural,
				Summary:          "Read one Pane resource; with no selector inside tmux, the active Pane",
				CanonicalSummary: "Read one Pane resource",
				Usage:            []string{"projmux get pane [--current] [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [-o <mode>]"},
				Canonical:        []string{"get pane"},
				Outputs:          readProjectionCatalog,
				AcceptedOutputs:  sharedOutputModes,
				Fields:           []FieldProjection{FieldProjectionCWD},
			},
		},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "hook",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 20,
		Summary:        "List, edit, validate, and trust lifecycle hook config",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux hook list [--global | --project | --effective]",
			"projmux hook edit [--global | --project] [--editor] <event>",
			"projmux hook validate",
			"projmux hook trust [<project>]",
			"projmux hook untrust [<project>]",
		},
		// The event list is hooks.SupportedEvents sorted; a guard in package app
		// fails when the two drift.
		Notes:     []string{"Events:\n  post-attach, post-create, pre-create, send-noti"},
		Canonical: []string{"hook list", "hook edit", "hook validate", "hook trust", "hook untrust"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "list", Invocation: InvocationNatural, Summary: "List global and project lifecycle hooks", CanonicalSummary: "List lifecycle hook config", Usage: []string{"projmux hook list [--global | --project | --effective]"}, Canonical: []string{"hook list"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "edit", Invocation: InvocationNatural, Summary: "Edit lifecycle hook config", Usage: []string{"projmux hook edit [--global | --project] [--editor] <event>"}, Canonical: []string{"hook edit"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "validate", Invocation: InvocationNatural, Summary: "Validate lifecycle hook config", Usage: []string{"projmux hook validate"}, Canonical: []string{"hook validate"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "trust", Invocation: InvocationNatural, Summary: "Trust the current project hook config", Usage: []string{"projmux hook trust [<project>]"}, Canonical: []string{"hook trust"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "untrust", Invocation: InvocationNatural, Summary: "Revoke project hook config trust", Usage: []string{"projmux hook untrust [<project>]"}, Canonical: []string{"hook untrust"}},
		},
	},
	{
		// The post-creation writer for `metadata.labels`, the one classification
		// field `--selector` reads. `create --label` writes the same field at
		// creation and keeps its exact behavior; this route is what makes that
		// field editable afterwards rather than a property fixed for the life of
		// the resource.
		//
		// The operand grammar is Kubernetes': `key=value` sets, `key=` sets the
		// empty string, and `key-` removes. The resource model this CLI already
		// projects is the same shape -- apiVersion, kind, metadata.labels,
		// metadata.annotations, ownerRef, spec, status -- so borrowing a second
		// spelling for the same idea would cost the consistency and buy nothing.
		// What is deliberately not borrowed is Kubernetes' value policy: a label
		// value here has no length or character-set rule, because `create
		// --label` has none and two writers of one field must not disagree.
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "label",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 14,
		Summary:        "Set or remove Projmux resource metadata.labels after creation",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux label project [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--selector key=value]...",
			"projmux label window [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...",
			"projmux label pane [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]...",
			"projmux label agent [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]...",
		},
		Canonical: []string{"label project", "label window", "label pane", "label agent"},
		Children: []Route{
			{Effects: labelResourceEffects(), Name: "project", Invocation: InvocationNatural, Summary: "Set or remove Project labels; with no selector inside tmux, the active Project", CanonicalSummary: "Set or remove Project labels", Aliases: []string{"projects"}, Usage: []string{"projmux label project [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--selector key=value]..."}, Canonical: []string{"label project"}},
			{Effects: labelResourceEffects(), Name: "window", Invocation: InvocationNatural, Summary: "Set or remove Window labels; inside tmux a reference resolves within the active Project or ControlSession and no selector means the active Window", CanonicalSummary: "Set or remove Window labels", Aliases: []string{"windows"}, Usage: []string{"projmux label window [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]..."}, Canonical: []string{"label window"}},
			{Effects: labelResourceEffects(), Name: "pane", Invocation: InvocationNatural, Summary: "Set or remove Pane labels; inside tmux a reference resolves within the active Project or ControlSession and no selector means the active Pane", CanonicalSummary: "Set or remove Pane labels", Aliases: []string{"panes"}, Usage: []string{"projmux label pane [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]..."}, Canonical: []string{"label pane"}},
			{Effects: labelResourceEffects(), Name: "agent", Invocation: InvocationNatural, Summary: "Set or remove Agent labels within the active Project or ControlSession without changing its name, topic, provider, or managed Pane", CanonicalSummary: "Set or remove Agent labels", Aliases: []string{"agents"}, Usage: []string{"projmux label agent [<ref>] <key=value|key->... [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]..."}, Canonical: []string{"label agent"}},
		},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "notification",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 19,
		Summary:        "Manage pending notification workflow state",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux notification ack <id> | --all",
			"projmux notification reconcile [--json]",
		},
		Canonical: []string{"notification ack", "notification reconcile"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "ack", Invocation: InvocationExplicit, Summary: "Acknowledge notification rows", Usage: []string{"projmux notification ack <id> | --all"}, Canonical: []string{"notification ack"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "reconcile", Invocation: InvocationFanOut, Summary: "Reconcile the notification queue against live targets", Usage: []string{"projmux notification reconcile [--json]"}, Canonical: []string{"notification reconcile"}},
		},
	},
	{
		// The current-client half of the Project runtime lifecycle.
		//
		// `open` exists because the two things it does were previously reachable
		// only as a pair of half-answers: `focus project` moves the client but
		// refuses an offline Project, and `attach project` materializes but is
		// the outside-tmux door and refuses a caller that already has a client.
		// Neither is what "open this Project" means from inside tmux, and the
		// gap was filled by `switch`, whose spelling says nothing about which of
		// the two happened.
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "open",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 5,
		Summary:        "Open a Project runtime and move the current client to it",
		Disposition:    DispositionCanonical,
		Usage:          []string{"projmux open project <ref> [-o receipt|none]"},
		Canonical:      []string{"open project"},
		Children: []Route{
			{
				Effects:          openProjectEffects(),
				Name:             "project",
				Invocation:       InvocationExplicit,
				Summary:          "Materialize an offline Project runtime when needed and move the current tmux client to it; outside tmux it refuses and points at attach",
				CanonicalSummary: "Materialize a Project runtime when offline and move the current client to it",
				Usage:            []string{"projmux open project <ref> [-o receipt|none]"},
				Canonical:        []string{"open project"},
				Outputs:          receiptOnlyOutputModes,
			},
		},
	},
	{
		// Instructions are files, not Registry resources: their content extends a
		// new Claude Agent's system prompt at `create agent --instructions`.
		// Like `hook` and `config` they are a noun-first group, because the
		// get/create/delete verbs are Registry resource grammar. Changing
		// instructions changes no resource, so every effect axis is unchanged.
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "instructions",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 29,
		Summary:        "List, show, edit, set, and delete Agent instruction files",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux instructions list",
			"projmux instructions show <name>",
			"projmux instructions edit <name>",
			"projmux instructions set <name> [--file <path> | -]",
			"projmux instructions delete <name> --yes",
		},
		Canonical: []string{"instructions list", "instructions show", "instructions edit", "instructions set", "instructions delete"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "list", Invocation: InvocationFanOut, Summary: "List every stored instructions with their digest, size, and modification time", CanonicalSummary: "List stored instructions", Usage: []string{"projmux instructions list"}, Canonical: []string{"instructions list"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "show", Invocation: InvocationExplicit, Summary: "Print one instruction's content exactly as stored", Usage: []string{"projmux instructions show <name>"}, Canonical: []string{"instructions show"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "edit", Invocation: InvocationExplicit, Summary: "Edit one instruction in $EDITOR or $VISUAL, creating it when missing", CanonicalSummary: "Edit one instruction in $EDITOR", Usage: []string{"projmux instructions edit <name>"}, Canonical: []string{"instructions edit"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "set", Invocation: InvocationExplicit, Summary: "Write one instruction from a file or stdin without an editor", CanonicalSummary: "Write one instruction from a file or stdin", Usage: []string{"projmux instructions set <name> [--file <path> | -]"}, Canonical: []string{"instructions set"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "delete", Invocation: InvocationExplicit, Summary: "Delete one instruction file no profile names; Agents already started with it keep their snapshot", CanonicalSummary: "Delete one instruction file", Usage: []string{"projmux instructions delete <name> --yes"}, Canonical: []string{"instructions delete"}},
		},
	},
	{
		// Personas are files, not Registry resources: the text a new Claude
		// Agent's system prompt is extended with at `create agent --persona`.
		// Like `hook` and `config` they are a noun-first group, because the
		// get/create/delete verbs are Registry resource grammar. Writing a
		// persona changes no resource, so every effect axis is unchanged.
		//
		// Deprecated: `instructions` is the one public name of these files.
		Effects:     unchangedEffects(CardinalityUnchanged),
		Name:        "persona",
		Hidden:      true,
		Deprecated:  "projmux instructions <subcommand>",
		Invocation:  InvocationRefusal,
		Summary:     "List, show, edit, set, and delete Agent persona files",
		Disposition: DispositionCompatibility,
		Usage: []string{
			"projmux persona list",
			"projmux persona show <name>",
			"projmux persona edit <name>",
			"projmux persona set <name> [--file <path> | -]",
			"projmux persona delete <name> --yes",
		},
		Canonical: []string{"instructions list", "instructions show", "instructions edit", "instructions set", "instructions delete"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "list", Deprecated: "projmux instructions list", Invocation: InvocationFanOut, Summary: "List every stored persona with its digest, size, and modification time", Usage: []string{"projmux persona list"}, Canonical: []string{"instructions list"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "show", Deprecated: "projmux instructions show", Invocation: InvocationExplicit, Summary: "Print one persona's content exactly as stored", Usage: []string{"projmux persona show <name>"}, Canonical: []string{"instructions show"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "edit", Deprecated: "projmux instructions edit", Invocation: InvocationExplicit, Summary: "Edit one persona in $EDITOR or $VISUAL, creating it when missing", Usage: []string{"projmux persona edit <name>"}, Canonical: []string{"instructions edit"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "set", Deprecated: "projmux instructions set", Invocation: InvocationExplicit, Summary: "Write one persona from a file or stdin without an editor", Usage: []string{"projmux persona set <name> [--file <path> | -]"}, Canonical: []string{"instructions set"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "delete", Deprecated: "projmux instructions delete", Invocation: InvocationExplicit, Summary: "Delete one persona file no profile names; Agents already started with it keep their snapshot", Usage: []string{"projmux persona delete <name> --yes"}, Canonical: []string{"instructions delete"}},
		},
	},
	{
		// Profiles are files, not Registry resources: named sets of Agent
		// start settings (provider, instructions, model, effort, roles,
		// permissions) kept under <ConfigDir>/profiles. Like `instructions`
		// they are a noun-first group. Storing a profile applies it to
		// nothing, so every effect axis is unchanged.
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "profile",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 30,
		Summary:        "List, show, parse, preview, set, and delete named Agent profiles",
		Notes:          []string{"Codex applies Profile sandbox and approval on native and CLI lanes. Codex CLI accepts approval=on-request or never; approval=untrusted requires the native lane."},
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux profile list [--project <ref> | -p <ref>]",
			"projmux profile show <name>",
			"projmux profile parse [--file <path | ->]",
			"projmux profile preview <name> [--file <path | ->]",
			"projmux profile set <name> [--file <path> | -]",
			"projmux profile delete <name> --yes",
		},
		Canonical: []string{"profile list", "profile show", "profile parse", "profile preview", "profile set", "profile delete"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "list", Invocation: InvocationFanOut, Summary: "List every stored profile with its source, the provider, instructions, model, effort, and roles it names, its digest, validity, and Project scope", CanonicalSummary: "List stored profiles", Usage: []string{"projmux profile list [--project <ref> | -p <ref>]"}, Canonical: []string{"profile list"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "show", Invocation: InvocationExplicit, Summary: "Print one profile's content exactly as stored", Usage: []string{"projmux profile show <name>"}, Canonical: []string{"profile show"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "parse", Invocation: InvocationExplicit, Summary: "Parse profile TOML from a file or stdin as typed JSON without reading storage", Usage: []string{"projmux profile parse [--file <path | ->]"}, Canonical: []string{"profile parse"}, Notes: []string{"Returns project, provider, instructions, model, effort, roles and permissions as lower-camel JSON with non-null lists. Validates UTF-8, the 64 KiB byte limit and the current profile vocabulary without reading storage or the Registry. Named instructions need not exist. Omitted --file or --file - reads stdin. Invalid input exits 2 with its profile reason; I/O failures exit 1."}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "preview", Invocation: InvocationExplicit, Summary: "Check a profile storage candidate from a file or stdin without writing files", Usage: []string{"projmux profile preview <name> [--file <path | ->]"}, Canonical: []string{"profile preview"}, Notes: []string{"Returns name, digest, size, spec and dryRun=true as JSON. Checks the same name, size, parse, instructions, role and scope rules as profile set. Reserves nothing; profile set checks again. Omitted --file or --file - reads stdin. No files, directories, migrations, locks or Registry changes are made."}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "set", Invocation: InvocationExplicit, Summary: "Validate one profile from a file or stdin and write it only when valid", CanonicalSummary: "Validate and write one profile", Usage: []string{"projmux profile set <name> [--file <path> | -]"}, Canonical: []string{"profile set"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "delete", Invocation: InvocationExplicit, Summary: "Delete one stored profile file", Usage: []string{"projmux profile delete <name> --yes"}, Canonical: []string{"profile delete"}},
		},
	},
	{
		Effects: unchangedEffects(CardinalityUnchanged), Name: "link-rules", Invocation: InvocationRefusal,
		CanonicalOrder: 31, Summary: "Show, replace, and delete one Project's label link rules", Disposition: DispositionCanonical,
		Notes:     []string{"Project refs are explicit names or uid:<project>; the Project must be registered. Set reads the stored JSON format (urls is a map), atomically replaces the whole file, and --dry-run previews the same validation without writing. Delete requires --yes and is idempotent. JSON lists are always arrays; unreadable files are refused rather than shown as empty rules.", "Validation refusals carry invalid-link-rules, a field, and a reason (exit 2). Stored file read refusals carry link-rules-unreadable (exit 1). These commands never contact tmux or change Agents."},
		Usage:     []string{"projmux link-rules show <project-ref> [--allow-degraded-registry] [-o text|json]", "projmux link-rules set <project-ref> [--allow-degraded-registry] [--file <path> | <path> | -] [--dry-run] [-o text|json]", "projmux link-rules delete <project-ref> [--allow-degraded-registry] --yes [-o text|json]"},
		Canonical: []string{"link-rules show", "link-rules set", "link-rules delete"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "show", Invocation: InvocationExplicit, Summary: "Show rules, example links, placeholders, and Project variables", Usage: []string{"projmux link-rules show <project-ref> [--allow-degraded-registry] [-o text|json]"}, Canonical: []string{"link-rules show"}, Outputs: []OutputMode{OutputModeJSON}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "set", Invocation: InvocationExplicit, Summary: "Validate and replace rules from stored-format JSON; omitted input reads stdin", Usage: []string{"projmux link-rules set <project-ref> [--allow-degraded-registry] [--file <path> | <path> | -] [--dry-run] [-o text|json]"}, Canonical: []string{"link-rules set"}, Outputs: []OutputMode{OutputModeJSON}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "delete", Invocation: InvocationExplicit, Summary: "Delete the rule file and show the resulting empty rules", Usage: []string{"projmux link-rules delete <project-ref> [--allow-degraded-registry] --yes [-o text|json]"}, Canonical: []string{"link-rules delete"}, Outputs: []OutputMode{OutputModeJSON}},
		},
	},
	{
		Effects: unchangedEffects(CardinalityUnchanged), Name: "skill", Invocation: InvocationRefusal,
		CanonicalOrder: 32, Summary: "List, show, preview, write and delete Claude and Codex skills in their standard locations", Disposition: DispositionCanonical,
		Notes:     []string{"A skill is a provider's file, not a Registry resource. list, show and preview only read; set and delete change one skill. No provider process runs. Claude: ~/.claude/skills, synced and plugin skills, managed skills, ~/.claude/commands/*.md. Codex: ~/.agents/skills, $CODEX_HOME/skills (default ~/.codex/skills) with its .system and plugin skills, /etc/codex/skills. -p adds one Project's .claude/skills, .claude/commands and .agents/skills under its root.", "Scopes are user, codexHome, project, synced, plugin, system, admin and command; only user, codexHome and project are writable. Keys are <provider>/<scope>[/<project uid>]/<name>."},
		Usage:     []string{"projmux skill list [--provider claude|codex] [--scope <scope>] [--project <ref> | -p <ref>] [-o text|json]", "projmux skill show <name> --provider claude|codex --scope <scope> [--project <ref> | -p <ref>] [--path <relative path>] [-o text|json]", "projmux skill preview <name> --provider claude|codex --scope user|codexHome|project [--project <ref> | -p <ref>] [--file <path | ->] [--expect-digest <digest>] [-o text|json]", "projmux skill set <name> --provider claude|codex --scope user|codexHome|project [--project <ref> | -p <ref>] [--file <path | ->] [--expect-digest <digest>] [--yes] [--confirm-target <resolved path>]", "projmux skill delete <name> --provider claude|codex --scope user|codexHome|project [--project <ref> | -p <ref>] --expect-digest <digest> --yes"},
		Canonical: []string{"skill list", "skill show", "skill preview", "skill set", "skill delete"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "list", Invocation: InvocationFanOut, Summary: "List skills with provider, scope, writability, symlink, digest, collision marks and errors", CanonicalSummary: "List skills", Usage: []string{"projmux skill list [--provider claude|codex] [--scope <scope>] [--project <ref> | -p <ref>] [-o text|json]"}, Canonical: []string{"skill list"}, Outputs: []OutputMode{OutputModeJSON}, Notes: []string{"Items with a broken header or link stay listed with error tokens. Claude names are marked shadowedBy in the order managed, user, project, with skills before commands; Codex skills listed under one name are counted as sameName."}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "show", Invocation: InvocationExplicit, Summary: "Print one skill's SKILL.md, or one of its files, exactly as stored", CanonicalSummary: "Show one skill", Usage: []string{"projmux skill show <name> --provider claude|codex --scope <scope> [--project <ref> | -p <ref>] [--path <relative path>] [-o text|json]"}, Canonical: []string{"skill show"}, Outputs: []OutputMode{OutputModeJSON}, Notes: []string{"Files over 64 KiB are refused. --path must be relative to the skill folder, without .., and name UTF-8 text. Only auxiliary files are confined to the resolved skill folder: an auxiliary link that leaves it is refused, while a linked skill folder or SKILL.md is followed to its target. -o json adds the auxiliary file list and carries content as base64. A missing skill or file exits 1; other refusals exit 2 with their skill reason token."}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "preview", Invocation: InvocationExplicit, Summary: "Check new SKILL.md content and report what set would need, without writing", CanonicalSummary: "Preview one skill write", Usage: []string{"projmux skill preview <name> --provider claude|codex --scope user|codexHome|project [--project <ref> | -p <ref>] [--file <path | ->] [--expect-digest <digest>] [-o text|json]"}, Canonical: []string{"skill preview"}, Outputs: []OutputMode{OutputModeJSON}, Notes: []string{"Applies the checks of skill set and reports the resolved path, the escalations and the confirmations set would need. Without --expect-digest it plans a create. Omitted --file or --file - reads stdin."}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "set", Invocation: InvocationExplicit, Summary: "Create one skill, or replace the SKILL.md of one that has not changed since it was read", CanonicalSummary: "Create or update one skill", Usage: []string{"projmux skill set <name> --provider claude|codex --scope user|codexHome|project [--project <ref> | -p <ref>] [--file <path | ->] [--expect-digest <digest>] [--yes] [--confirm-target <resolved path>]"}, Canonical: []string{"skill set"}, Notes: []string{"Without --expect-digest the skill is created and an existing one is refused (skill-exists); with it, SKILL.md must still have that digest (skill-changed). New names are lowercase letters, digits and single hyphens, at most 64 bytes (projmux limit). New Codex user skills go to ~/.agents/skills and are refused when $CODEX_HOME/skills has the name. Content is UTF-8 text of at most 64 KiB; auxiliary files are not written.", "The file is replaced atomically and keeps its mode; a linked SKILL.md stays a link. A write through a link needs --confirm-target with the resolved path that preview reports. Adding or changing allowed-tools, hooks or shell, adding a command that runs when the skill loads, or a header that cannot be read needs --yes (skill-confirmation-required). Running provider sessions may pick the change up at once."}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "delete", Invocation: InvocationExplicit, Summary: "Delete one skill: remove a linked folder's link, or move a real folder to the projmux trash", CanonicalSummary: "Delete one skill", Usage: []string{"projmux skill delete <name> --provider claude|codex --scope user|codexHome|project [--project <ref> | -p <ref>] --expect-digest <digest> --yes"}, Canonical: []string{"skill delete"}, Notes: []string{"--expect-digest and --yes are required. A linked skill folder loses only the link; its target is not touched. A real folder is renamed with everything in it into skill-trash under the projmux state directory. It is never copied: another file system is refused (skill-trash-unavailable). projmux does not empty or restore the trash."}},
		},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "pin",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 15,
		Summary:        "Manage pinned project directories",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux pin project list [--kind project|candidate]",
			"projmux pin project add <dir|uid:uid>",
			"projmux pin project remove <dir|uid:uid>",
			"projmux pin project toggle <dir|uid:uid>",
			"projmux pin project clear",
			"projmux pin project migrate [--dry-run]",
		},
		Canonical: []string{"pin project"},
		Children: []Route{
			// The store behind this route is a lines file of directory paths, not
			// a Project registry: there is no uid, no ownerRef, and no resource
			// document. So the summary says "project directories" like every
			// sibling below it, rather than "Project resources", which would name
			// a resource kind the route never touches.
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "project",
				Invocation:       InvocationExplicit,
				Summary:          "Manage pinned project directories (canonical spelling)",
				CanonicalSummary: "Manage pinned project directories",
				Usage: []string{
					"projmux pin project list [--kind project|candidate]",
					"projmux pin project add <dir|uid:uid>",
					"projmux pin project remove <dir|uid:uid>",
					"projmux pin project toggle <dir|uid:uid>",
					"projmux pin project clear",
					"projmux pin project migrate [--dry-run]",
				},
				Notes: []string{
					"Pins are presentation preferences in two kinds:\n" +
						"  project    a Registry Project uid; its root and name are projected from the Registry\n" +
						"  candidate  a filesystem path that no Registry Project claims",
					"Discovery roots (workdirs) are a separate collection; manage them in `projmux settings`.",
				},
				Canonical: []string{"pin project"},
				// The verbs the pin handler dispatches. Each is a public route
				// with its own usage, help, and exit 2 for misuse, and each is
				// its own canonical spelling. A pin is a presentation preference
				// outside the seven axes; only the cardinality differs per verb:
				// one named pin, or the whole pin file. add, remove, and toggle
				// parse no flags: their argv is the operand, taken verbatim, so a
				// leading dash is part of the path. The pin kinds stay in the
				// parent's Notes, which every pin verb rejection prints under its
				// usage.
				Children: []Route{
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "list", Invocation: InvocationFanOut, Summary: "List every pin as a typed row, optionally limited to one pin kind", CanonicalSummary: "List pinned project directories", Usage: []string{"projmux pin project list [--kind project|candidate]"}, Canonical: []string{"pin project list"}},
					{Effects: unchangedEffects(CardinalityExactOne), Name: "add", Invocation: InvocationExplicit, Summary: "Pin one project directory or Registry Project uid", Usage: []string{"projmux pin project add <dir|uid:uid>"}, Canonical: []string{"pin project add"}},
					{Effects: unchangedEffects(CardinalityExactOne), Name: "remove", Invocation: InvocationExplicit, Summary: "Unpin one project directory or Registry Project uid", Usage: []string{"projmux pin project remove <dir|uid:uid>"}, Canonical: []string{"pin project remove"}},
					{Effects: unchangedEffects(CardinalityExactOne), Name: "toggle", Invocation: InvocationExplicit, Summary: "Pin or unpin one project directory or Registry Project uid", Usage: []string{"projmux pin project toggle <dir|uid:uid>"}, Canonical: []string{"pin project toggle"}},
					{Effects: unchangedEffects(CardinalityZeroOrMore), Name: "clear", Invocation: InvocationFanOut, Summary: "Remove every pin", Usage: []string{"projmux pin project clear"}, Canonical: []string{"pin project clear"}},
					{Effects: unchangedEffects(CardinalityZeroOrMore), Name: "migrate", Invocation: InvocationFanOut, Summary: "Store the typed form of a legacy pin file, or report it with --dry-run", Usage: []string{"projmux pin project migrate [--dry-run]"}, Canonical: []string{"pin project migrate"}},
				},
			},
		},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "prune",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 16,
		Summary:        "Prune stale Projects and Agents",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux prune project --missing --older-than <duration> [--yes]",
			"projmux prune agent --older-than <duration> [--no-session-ref] [--no-pane] [--exclude <agent-ref>]... [--yes]",
		},
		Canonical: []string{"prune agent", "prune project"},
		Children: []Route{
			{
				Effects:          pruneAgentEffects(),
				Name:             "agent",
				Invocation:       InvocationFanOut,
				Summary:          "Delete Offline or Failed Agents past a bounded age whose session ref or managed Panes are gone; live Panes and Running Agents are never selected",
				CanonicalSummary: "Prune stale Offline and Failed Agents by age and session-ref or Pane evidence",
				Usage:            []string{"projmux prune agent --older-than <duration> [--no-session-ref] [--no-pane] [--exclude <agent-ref>]... [--yes]"},
				Canonical:        []string{"prune agent"},
			},
			{
				Effects:          pruneProjectEffects(),
				Name:             "project",
				Invocation:       InvocationFanOut,
				Summary:          "Delete Projects whose spec.root has been missing for a bounded age",
				CanonicalSummary: "Prune Projects whose spec.root has been missing for a bounded age",
				Usage:            []string{"projmux prune project --missing --older-than <duration> [--yes]"},
				Canonical:        []string{"prune project"},
				Notes:            []string{"A Project holding a Pending or Running process Agent is listed as kept and not selected. One holding an Agent asleep on a live agent resume --wait-for-peer claim is not selected, and one holding an unreadable claim is listed as kept."},
			},
		},
	},
	{
		Effects:     runtimeEffectsOnly([]RuntimeEffect{RuntimeStopped}, []FocusEffect{FocusUnchanged}, CardinalityZeroOrMore),
		Name:        "quit",
		Invocation:  InvocationFanOut,
		Summary:     "Quit the app-owned projmux tmux runtime",
		Disposition: DispositionShortcut,
		Usage:       []string{"projmux quit [--yes|--force]"},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "reconcile",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 11,
		Summary:        "Preview or repair Registry and exact tmux resource drift",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux reconcile resources [--dry-run] [--materialize-project <name|uid:uid>] [--import-orphan-mirrors] [--yes] [--socket <name> | --socket-path <absolute>] [-o json]",
			"projmux reconcile registry [--dry-run] [--source <name|absolute-path>] [--expect-source-checksum <sha256:hex>] [--expect-current-checksum <sha256:hex>] [--socket <name> | --socket-path <absolute>] [-o json]",
		},
		Canonical: []string{"reconcile resources", "reconcile registry"},
		Children: []Route{
			{
				Effects:          reconcileResourcesEffects(),
				Name:             "resources",
				Invocation:       InvocationFanOut,
				Summary:          "Preview or repair exact anchor-aware Registry and tmux topology on one exact socket",
				CanonicalSummary: "Preview or repair Registry and exact tmux resource drift",
				Usage:            []string{"projmux reconcile resources [--dry-run] [--materialize-project <name|uid:uid>] [--import-orphan-mirrors] [--yes] [--socket <name> | --socket-path <absolute>] [-o json]"},
				Canonical:        []string{"reconcile resources"},
				Outputs:          jsonOnlyOutputModes,
			},
			{
				Effects:    reconcileRegistryEffects(),
				Name:       "registry",
				Invocation: InvocationExplicit,
				Summary:    "Plan Registry state-loss recovery with zero writes, then restore one explicitly named verified source",
				Usage:      []string{"projmux reconcile registry [--dry-run] [--source <name|absolute-path>] [--expect-source-checksum <sha256:hex>] [--expect-current-checksum <sha256:hex>] [--socket <name> | --socket-path <absolute>] [-o json]"},
				Canonical:  []string{"reconcile registry"},
				Outputs:    jsonOnlyOutputModes,
			},
		},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "rebind",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 10,
		Summary:        "Rebind a Project to a new absolute root without moving files",
		Disposition:    DispositionCanonical,
		Usage:          []string{"projmux rebind project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... --root <absolute-path>"},
		Canonical:      []string{"rebind project"},
		Children: []Route{
			{
				Effects:          rebindProjectEffects(),
				Name:             "project",
				Invocation:       InvocationNatural,
				Summary:          "Rewrite one Project spec.root; no filesystem move, no heuristic uid merge",
				CanonicalSummary: "Rebind one Project spec.root to a new absolute directory",
				Usage:            []string{"projmux rebind project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... --root <absolute-path>"},
				Canonical:        []string{"rebind project"},
			},
		},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "rename",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 9,
		Summary:        "Rename a Projmux resource metadata.name",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux rename project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... --name <name> [-o <mode>]",
			"projmux rename window [<ref>] --name <name> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]",
			"projmux rename pane [<ref>] --name <name> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [-o <mode>]",
			"projmux rename agent [<ref>] --name <name> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]",
		},
		Canonical: []string{"rename project", "rename window", "rename pane", "rename agent"},
		Children: []Route{
			{Effects: renameResourceEffects(), Name: "project", Invocation: InvocationNatural, Summary: "Rename a Projmux Project resource; with no selector inside tmux, the active Project", CanonicalSummary: "Rename a Projmux Project resource", Aliases: []string{"projects"}, Usage: []string{"projmux rename project [<ref>] [--project <ref> | -p <ref>] [--selector key=value]... --name <name> [-o <mode>]"}, Canonical: []string{"rename project"}, Outputs: receiptOnlyOutputModes},
			{Effects: renameResourceEffects(), Name: "window", Invocation: InvocationNatural, Summary: "Rename a Projmux Window resource; inside tmux a reference resolves within the active Project or ControlSession, no selector means the active Window, and the tmux tab is renamed with it", CanonicalSummary: "Rename a Projmux Window resource", Aliases: []string{"windows"}, Usage: []string{"projmux rename window [<ref>] --name <name> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]"}, Canonical: []string{"rename window"}, Outputs: receiptOnlyOutputModes},
			{Effects: renameResourceEffects(), Name: "pane", Invocation: InvocationNatural, Summary: "Rename a Projmux Pane resource; inside tmux a reference resolves within the active Project or ControlSession and no selector means the active Pane; does not change tmux pane_title", CanonicalSummary: "Rename a Projmux Pane resource; does not change tmux pane_title", Aliases: []string{"panes"}, Usage: []string{"projmux rename pane [<ref>] --name <name> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--pane <ref>]... [--selector key=value]... [-o <mode>]"}, Canonical: []string{"rename pane"}, Outputs: receiptOnlyOutputModes},
			{Effects: renameResourceEffects(), Name: "agent", Invocation: InvocationNatural, Summary: "Rename an Agent stable resource name within the active Project or ControlSession without changing its topic, provider, or managed Pane", CanonicalSummary: "Rename an Agent stable resource name only", Aliases: []string{"agents"}, Usage: []string{"projmux rename agent [<ref>] --name <name> [--project <ref> | -p <ref>] [--window <ref> | -w <ref>]... [--selector key=value]... [-o <mode>]"}, Canonical: []string{"rename agent"}, Outputs: receiptOnlyOutputModes},
		},
	},
	{
		Effects:     unchangedEffects(CardinalityUnchanged),
		Name:        "resources",
		Invocation:  InvocationNatural,
		Summary:     "Inspect live Project, Window, and Pane CPU/RSS attribution",
		Disposition: DispositionShortcut,
		Usage:       []string{"projmux resources"},
	},
	{
		// The runtime domain owns the live and ephemeral tmux inventory, which
		// carries no uid, name reservation, or ownerRef and is therefore not a
		// Projmux resource. Every subcommand forwards raw argv to the handler
		// that already owns the behavior.
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "runtime",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 22,
		Summary:        "Manage the live and ephemeral tmux runtime inventory",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux runtime sessions [--ui popup|sidebar]",
			"projmux runtime diagnostics [--socket <name> | --socket-path <absolute>] [--ui popup|sidebar]",
			"projmux runtime attach [--keep <n>] [--fallback home|ephemeral]",
			"projmux runtime stop [<session>...]",
			"projmux runtime tag list",
			"projmux runtime tag clear",
			"projmux runtime tag toggle <name>",
			"projmux runtime prune [--keep <n>]",
		},
		Canonical: []string{"runtime sessions", "runtime diagnostics", "runtime attach", "runtime stop", "runtime tag", "runtime prune"},
		Children: []Route{
			{Effects: runtimeSessionsEffects(), Name: "sessions", Invocation: InvocationNatural, Summary: "Pick a live or ephemeral tmux session", Usage: []string{"projmux runtime sessions [--ui popup|sidebar]"}, Canonical: []string{"runtime sessions"}},
			{
				// The diagnostics escape hatch, kept separate from `runtime
				// sessions` on purpose. That picker lists recent sessions to open
				// one; this one lists every object on the server -- control,
				// ephemeral, unattributed, foreign, contradictory -- to explain
				// what they are. Merging them would put an operator's own shell
				// into the open-a-session list, which is the adoption this track
				// refuses.
				Effects:    runtimeDiagnosticsEffects(),
				Name:       "diagnostics",
				Invocation: InvocationNatural,
				Summary:    "Inspect every tmux object on one exact server, with attribution and safe actions",
				Usage:      []string{"projmux runtime diagnostics [--socket <name> | --socket-path <absolute>] [--ui popup|sidebar]"},
				Canonical:  []string{"runtime diagnostics"},
			},
			{Effects: runtimeEffectsOnly([]RuntimeEffect{RuntimeAlreadyLive}, []FocusEffect{FocusAttachedCaller}, CardinalityExactOne), Name: "attach", Invocation: InvocationExplicit, Summary: "Attach a live or ephemeral runtime without Project identity", Usage: []string{"projmux runtime attach [--keep <n>] [--fallback home|ephemeral]"}, Canonical: []string{"runtime attach"}},
			{Effects: runtimeEffectsOnly([]RuntimeEffect{RuntimeStopped}, []FocusEffect{FocusUnchanged}, CardinalityOneOrMore), Name: "stop", Invocation: InvocationFanOut, Summary: "Terminate live tmux sessions by tagged selection", Usage: []string{"projmux runtime stop [<session>...]"}, Canonical: []string{"runtime stop"}},
			{
				Effects:    unchangedEffects(CardinalityZeroOrMore),
				Name:       "tag",
				Invocation: InvocationFanOut,
				Summary:    "Manage the ephemeral tagged session selection",
				Usage:      []string{"projmux runtime tag list", "projmux runtime tag clear", "projmux runtime tag toggle <name>"},
				Canonical:  []string{"runtime tag"},
				// The verbs the tag handler dispatches, each a public route with
				// its own usage, help, and exit 2 for misuse, and each its own
				// canonical spelling. The tagged selection is a set of tmux
				// session names outside the seven axes; only its cardinality
				// differs per verb. toggle parses no flags: its argv is the
				// session name operand, taken verbatim.
				Children: []Route{
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "list", Invocation: InvocationFanOut, Summary: "Print the tagged session names, one per line", CanonicalSummary: "List the tagged session selection", Usage: []string{"projmux runtime tag list"}, Canonical: []string{"runtime tag list"}},
					{Effects: unchangedEffects(CardinalityZeroOrMore), Name: "clear", Invocation: InvocationFanOut, Summary: "Clear the whole tagged session selection", Usage: []string{"projmux runtime tag clear"}, Canonical: []string{"runtime tag clear"}},
					{Effects: unchangedEffects(CardinalityExactOne), Name: "toggle", Invocation: InvocationExplicit, Summary: "Tag or untag one tmux session name", Usage: []string{"projmux runtime tag toggle <name>"}, Canonical: []string{"runtime tag toggle"}},
				},
			},
			{Effects: runtimeEffectsOnly([]RuntimeEffect{RuntimeStopped}, []FocusEffect{FocusUnchanged}, CardinalityZeroOrMore), Name: "prune", Invocation: InvocationFanOut, Summary: "Trim old ephemeral tmux sessions", Usage: []string{"projmux runtime prune [--keep <n>]"}, Canonical: []string{"runtime prune"}},
		},
	},
	{
		Effects:     unchangedEffects(CardinalityUnchanged),
		Name:        "settings",
		Invocation:  InvocationNatural,
		Summary:     "Configure projmux",
		Disposition: DispositionShortcut,
		Usage:       []string{"projmux settings"},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "setup",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 24,
		Summary:        "Probe terminal keys or remediate them with setup terminal",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux setup [--timeout <duration>] [--non-interactive]",
			"projmux setup terminal [terminal] [--apply] [--config <path>] [--allow-symlink]",
		},
		Canonical: []string{"setup terminal"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "terminal", Invocation: InvocationFanOut, Summary: "Show or apply terminal key remediation", Usage: []string{"projmux setup terminal [terminal] [--apply] [--config <path>] [--allow-symlink]"}, Canonical: []string{"setup terminal"}},
		},
	},
	{
		Effects:     shellEffects(),
		Name:        "shell",
		Invocation:  InvocationNatural,
		Summary:     "Open the isolated projmux tmux app",
		Disposition: DispositionShortcut,
		Usage:       []string{"projmux shell [--session <name>] [--socket <name>] [--config <path>] [--bin <path>] [--no-install]"},
	},
	{
		// The detached half of the Project runtime lifecycle: bring the desired
		// topology up and leave every client where it is.
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "start",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 4,
		Summary:        "Start a Project runtime without moving any client",
		Disposition:    DispositionCanonical,
		Usage:          []string{"projmux start project <ref> [-o receipt|none]"},
		Canonical:      []string{"start project"},
		Children: []Route{
			{
				Effects:          startProjectEffects(),
				Name:             "project",
				Invocation:       InvocationExplicit,
				Summary:          "Materialize an offline Project runtime detached; no client is moved and no Registry identity changes",
				CanonicalSummary: "Materialize a Project runtime detached",
				Usage:            []string{"projmux start project <ref> [-o receipt|none]"},
				Canonical:        []string{"start project"},
				Outputs:          receiptOnlyOutputModes,
			},
		},
	},
	{
		// The inverse of `start`. It ends a runtime and nothing else: the
		// Registry graph, the root, and every external asset survive, which is
		// what separates it from `unregister project` on the other axis.
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "stop",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 8,
		Summary:        "Stop a Project runtime without unregistering anything",
		Disposition:    DispositionCanonical,
		Usage:          []string{"projmux stop project <ref> [-o receipt|none]"},
		Canonical:      []string{"stop project"},
		Children: []Route{
			{
				Effects:          stopProjectEffects(),
				Name:             "project",
				Invocation:       InvocationExplicit,
				Summary:          "Terminate the exact persistent tmux session of a Project; the Registry graph, root, and external assets are preserved",
				Notes:            []string{"Stops Running headless Agents through their process hosts before terminating tmux; durable Wait confirmation shares one 10-second limit. A Project with only Running headless Agents can also be stopped. Receipts use runtime=stopped only for a live session and all selected Agents confirmed stopped, partially-stopped for confirmed stops mixed with failure or uncertainty, and agents-stopped when only Agents existed and all stopped. The Project action is stopped only when its session stopped; otherwise it is unchanged. Unconfirmed Agents remain Running and are named with project-stop-agents-still-running; the command exits nonzero after continuing the tmux stop. Retry stop project for remaining Agents. Project session Ctrl-X in the sidebar and session picker follows the same stop path."},
				CanonicalSummary: "Terminate a Project runtime and preserve its Registry graph",
				Usage:            []string{"projmux stop project <ref> [-o receipt|none]"},
				Canonical:        []string{"stop project"},
				Outputs:          receiptOnlyOutputModes,
			},
		},
	},
	{
		// `switch` is the picker composition of two canonical operations, not a
		// synonym for either of them. A live row focuses, an offline row opens,
		// and a candidate row is `create project` followed by `open project` --
		// which is why both spellings are listed here and `focus project`, which
		// never materializes anything, is not.
		Effects:     switchProjectEffects(),
		Name:        "switch",
		Invocation:  InvocationNatural,
		Summary:     "Pick a project and compose create project with open project",
		Disposition: DispositionShortcut,
		Usage: []string{
			"projmux switch [--ui popup|sidebar] [--anchor <pane>]",
			"projmux switch open <path>",
			"projmux switch toggle-tag [path]",
			"projmux switch toggle-pin [path]",
			"projmux switch kill [path]",
			"projmux switch preview [--ui popup|sidebar] [path]",
			"projmux switch settings",
			"projmux switch cycle-pane <path> <next|prev>",
			"projmux switch cycle-window <path> <next|prev>",
			"projmux switch sidebar-focus <path>",
			"projmux switch sidebar-open --path <path> --anchor <pane> [--session <name>] [--mode <mode>] [--query <text>] [--client <client>]",
		},
		Canonical: []string{"create project", "open project"},
		// The dispatch verbs the picker, its preview pane, its key bindings, and
		// the sidebar continuation run. Generated callers emit them, but each is
		// a public route: its own usage, help, and exit 2 for misuse. Only `open`
		// and `sidebar-open` compose create project and open project; the other
		// verbs perform no public route's operation, so they name no canonical
		// spelling (internal/cli shortcutRoutesWithoutACanonicalSpelling).
		Children: []Route{
			{Effects: switchOpenEffects(), Name: "open", Invocation: InvocationExplicit, Summary: "Open the project at a path the way the picker opens a selected row", Usage: []string{"projmux switch open <path>"}, Canonical: []string{"create project", "open project"}},
			{Effects: unchangedEffects(CardinalityExactOne), Name: "toggle-tag", Invocation: InvocationNatural, Summary: "Toggle the picker tag on a project path; no path means the current directory", Usage: []string{"projmux switch toggle-tag [path]"}},
			{Effects: unchangedEffects(CardinalityExactOne), Name: "toggle-pin", Invocation: InvocationNatural, Summary: "Toggle the pin on a project path; no path means the current directory", Usage: []string{"projmux switch toggle-pin [path]"}},
			{Effects: switchKillEffects(), Name: "kill", Invocation: InvocationNatural, Summary: "Stop the tmux session of a project path; no path means the current directory", Usage: []string{"projmux switch kill [path]"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "preview", Invocation: InvocationNatural, Summary: "Render the picker preview of a project path; no path means the current directory", Usage: []string{"projmux switch preview [--ui popup|sidebar] [path]"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "settings", Invocation: InvocationNatural, Summary: "Open the picker's pin settings menu", Usage: []string{"projmux switch settings"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "cycle-pane", Invocation: InvocationExplicit, Summary: "Advance the picker preview pane cursor of a project path", Usage: []string{"projmux switch cycle-pane <path> <next|prev>"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "cycle-window", Invocation: InvocationExplicit, Summary: "Advance the picker preview window cursor of a project path", Usage: []string{"projmux switch cycle-window <path> <next|prev>"}},
			{Effects: switchSidebarFocusEffects(), Name: "sidebar-focus", Invocation: InvocationExplicit, Summary: "Move the client to the live session of a project path; a path with no live session does nothing", Usage: []string{"projmux switch sidebar-focus <path>"}},
			{Effects: switchOpenEffects(), Name: "sidebar-open", Invocation: InvocationExplicit, Summary: "Open a project the sidebar selected, anchored on an exact tmux Pane", Usage: []string{"projmux switch sidebar-open --path <path> --anchor <pane> [--session <name>] [--mode <mode>] [--query <text>] [--client <client>]"}, Canonical: []string{"create project", "open project"}},
		},
	},
	{
		// The canonical spelling of the Registry-only removal.
		//
		// `delete project` keeps working and keeps its exact behavior; it is a
		// deprecated source edge of this route rather than a second
		// implementation. The rename is the whole point: the verb `delete` sits
		// beside `delete window|pane|agent`, which do kill an exact live mirror,
		// and reading one cascade meaning across the four was the defect.
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "unregister",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 12,
		Summary:        "Unregister Projects from the Registry while preserving runtime and files",
		Disposition:    DispositionCanonical,
		Usage:          []string{"projmux unregister project [<ref>...] [--project <ref> | -p <ref>] [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]"},
		Canonical:      []string{"unregister project"},
		Children: []Route{
			{
				Effects:          unregisterProjectEffects(),
				Name:             "project",
				Invocation:       InvocationNatural,
				Summary:          "Unregister Projects and their Registry descendants while preserving roots, Git/worktrees, and runtime",
				CanonicalSummary: "Unregister a Project and its Registry graph while preserving runtime and external assets",
				Aliases:          []string{"projects"},
				Usage:            []string{"projmux unregister project [<ref>...] [--project <ref> | -p <ref>] [--selector key=value]... [--all] [--socket <name> | --socket-path <absolute>] [--dry-run] [--yes]"},
				Canonical:        []string{"unregister project"},
				Notes:            []string{"Also ends the detached processes that only kept the removed Agents asleep. Running providers are left alone."},
				// The canonical owner precedes its deprecated `delete` source in
				// the generated reference, so a reader meets the spelling they
				// should type first.
				CanonicalSelfFirst: true,
			},
		},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "update",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 25,
		Summary:        "Check installer-aware release update status",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux update status [--json]",
			"projmux update check [--json]",
			"projmux update apply [--dry-run] [--no-apply] [--from <absolute-binary>] [--target <absolute-path>]",
		},
		Canonical: []string{"update status", "update check", "update apply"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "status", Invocation: InvocationFanOut, Summary: "Show read-only update status", Usage: []string{"projmux update status [--json]"}, Canonical: []string{"update status"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "check", Invocation: InvocationFanOut, Summary: "Check for a newer release and refresh the cache", Usage: []string{"projmux update check [--json]"}, Canonical: []string{"update check"}},
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "apply", Invocation: InvocationFanOut, Summary: "Apply an available update", Usage: []string{"projmux update apply [--dry-run] [--no-apply] [--from <absolute-binary>] [--target <absolute-path>]"}, Canonical: []string{"update apply"}, Notes: []string{
				"--from accepts an executable regular-file candidate at an absolute path and pins a private copy. --target selects an existing executable regular file at an absolute path; npm package updates do not support --target.",
				"Binary candidates are probed with version -o json in an isolated HOME. Go resolves latest to an exact module version, and GitHub pins the release and verified asset digest; a changed channel is refused before any config apply or binary replacement.",
				"Schema bump, downgrade, or unknown metadata is refused before publication. Follow the manual stop, backup, install, and resume procedure in docs/registry.md. Automatic fleet stop, backup, and resume are not implemented yet.",
				"Channel --dry-run is a pure preview: candidate digest and schema stay unknown until download/build preparation. --from --dry-run probes the pinned copy and reports its digest and schema judgment. Both show the installation target and whether PATH resolves the same file.",
				"npm cannot judge the candidate schema before publication and retains its existing installation behavior. Expected refusal errors may append the diagnostics journal; Registry, configuration, and other state remain unchanged.",
			}},
		},
	},
	{
		Effects:     unchangedEffects(CardinalityUnchanged),
		Name:        "welcome",
		Invocation:  InvocationNatural,
		Summary:     "Reprint the shell welcome guide",
		Disposition: DispositionShortcut,
		Usage:       []string{"projmux welcome [--popup [--force]]"},
	},
	{
		Effects:     unchangedEffects(CardinalityUnchanged),
		Name:        "window",
		Invocation:  InvocationRefusal,
		Summary:     "Open recent window navigation surfaces",
		Disposition: DispositionCanonical,
		Usage: []string{
			"projmux window record",
			"projmux window recent",
		},
		Canonical: []string{"get windows", "describe window", "create window", "focus window", "rename window"},
		Children: []Route{
			{Effects: unchangedEffects(CardinalityUnchanged), Name: "record", Invocation: InvocationNatural, Summary: "Record the current window into the MRU store", Usage: []string{"projmux window record"}, Canonical: []string{"get windows"}},
			{Effects: runtimeDiagnosticsEffects(), Name: "recent", Invocation: InvocationNatural, Summary: "Open the recent-window navigation picker", Usage: []string{"projmux window recent"}, Canonical: []string{"get windows"}},
		},
	},
	{
		Effects:          unchangedEffects(CardinalityUnchanged),
		Name:             "help",
		Invocation:       InvocationFanOut,
		CanonicalOrder:   26,
		Summary:          "Show bootstrap help",
		CanonicalSummary: "Show help for projmux or one route",
		Disposition:      DispositionCanonical,
		Usage: []string{
			"projmux help",
			"projmux --help",
			"projmux <route> --help",
		},
		Canonical: []string{"help"},
	},
	{
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "version",
		Invocation:     InvocationFanOut,
		CanonicalOrder: 27,
		Summary:        "Print the current version",
		Disposition:    DispositionCanonical,
		Usage: []string{
			"projmux version [-o json]",
			"projmux --version [-o json]",
		},
		Canonical: []string{"version"},
		Outputs:   []OutputMode{OutputModeJSON},
		Notes:     []string{"The JSON output arguments are exactly -o json or --output json (space-separated; equals forms and other formats are not accepted). -o json emits version, commit, and schema_version without reading or writing Registry/config state. commit is unknown when the build has no VCS revision stamp. --version and -version accept the same JSON option; plain version output is unchanged."},
	},
	{
		// The hidden `internal` namespace. Everything under it is plumbing
		// invoked by generated tmux config, tmux hooks, popup payloads, or
		// provider hook commands -- never by a user typing at a prompt. Keeping
		// it in one hidden namespace is what lets the primary help listing carry
		// zero internal routes.
		//
		// Every subcommand forwards raw argv to the handler that owns the
		// behavior. Old pre-namespace spellings are absent from the public and
		// hidden route graph; generated config uses only this namespace.
		Effects:        unchangedEffects(CardinalityUnchanged),
		Name:           "internal",
		Invocation:     InvocationRefusal,
		CanonicalOrder: 28,
		Summary:        "Internal plumbing invoked by generated tmux config, hooks, and popups",
		Disposition:    DispositionInternal,
		Hidden:         true,
		Usage: []string{
			"projmux internal tmux print-config|apply|popup-toggle|rebalance-panes|autosave-session-state ...",
			"projmux internal status git|project|usage|notify|resources",
			"projmux internal statusbar click|usage-refresh ...",
			"projmux internal preview cycle-pane|cycle-window|select ...",
			"projmux internal session-popup preview|open|cycle-pane|cycle-window ...",
			"projmux internal agent-pane launch-default|picker ...",
			"projmux internal agent-hook ingest|watch-title ...",
			"projmux internal focus --target <target> ...",
			"projmux internal key-broker [--once]",
			"projmux internal popup-wait-key",
			"projmux internal supervise --pane-uid <uid> --generation <gen> [--agent-uid <uid> --operation-id <id> --registry-path <absolute>] -- <command> ...",
			"projmux internal activation-exec --pane-uid <uid> --agent-uid <uid> --generation <gen> --operation-id <id> --registry-path <absolute> -- <command> ...",
			// The Codex endpoint broker runtime is listed here but is
			// deliberately absent from the canonical command projection: it is
			// a per-state-domain service entrypoint, not a command spelling a
			// user reaches for, and the canonical graph is the surface a
			// generated reference and a release boundary are built from.
			"projmux internal codex-broker serve|probe [--state-domain <absolute>] ...",
			// The install preflight, invoked by `make install` before anything
			// is published. It is absent from the canonical projection for the
			// same reason as the census below: installer plumbing, not a
			// command spelling.
			"projmux internal install-preflight",
			// The install residue census, invoked by `make install` and by the
			// npm wrapper's first interactive run after an install. Like the
			// broker runtime it is deliberately absent from the canonical
			// command projection: it is installer plumbing, not a command
			// spelling a user reaches for.
			"projmux internal install-residue",
			// The install-side replacement pass, invoked by `make install`
			// immediately before the census above. It is absent from the
			// canonical projection for the same reason: installer plumbing,
			// not a command spelling.
			"projmux internal install-replace",
		},
		Canonical: []string{
			"internal tmux",
			"internal status",
			"internal statusbar",
			"internal preview",
			"internal session-popup",
			"internal agent-pane",
			"internal agent-hook",
			"internal focus",
			"internal key-broker",
			"internal popup-wait-key",
			"internal supervise",
			"internal activation-exec",
		},
		Children: []Route{
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "tmux",
				Invocation:       InvocationExplicit,
				Summary:          "Generated tmux config, popup, and pane plumbing",
				CanonicalSummary: "Generated tmux config and popup plumbing",
				Usage:            []string{"projmux internal tmux print-config|print-app-config|install|install-app|apply", "projmux internal tmux popup-preview|popup-switch|popup-sessions|popup-toggle", "projmux internal tmux hook-trust-prompt|rebalance-panes|rename-pane|autosave-session-state"},
				Canonical:        []string{"internal tmux"},
				Children: []Route{
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "hook-trust-prompt", Invocation: InvocationExplicit, Summary: "Show the project hook trust prompt", Canonical: []string{"internal tmux"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "popup-preview", Invocation: InvocationExplicit, Summary: "Open the preview popup", Usage: []string{"projmux internal tmux popup-preview <session>"}, Canonical: []string{"internal tmux"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "popup-switch", Invocation: InvocationExplicit, Summary: "Open the project switch popup", Usage: []string{"projmux internal tmux popup-switch"}, Canonical: []string{"internal tmux"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "popup-sessions", Invocation: InvocationExplicit, Summary: "Open the sessions popup", Usage: []string{"projmux internal tmux popup-sessions"}, Canonical: []string{"internal tmux"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "popup-toggle", Invocation: InvocationExplicit, Summary: "Toggle a client-scoped popup surface", Usage: []string{"projmux internal tmux popup-toggle [--client <key>] <session-popup|sessionizer|sessionizer-sidebar|notify-sidebar|recent-windows|resource-inspector|ai-split-picker-right|ai-split-picker-down|ai-split-resume-right|ai-split-resume-down|ai-split-settings>"}, Canonical: []string{"internal tmux"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "rebalance-panes", Invocation: InvocationExplicit, Summary: "Rebalance panes after a pane exit", Usage: []string{"projmux internal tmux rebalance-panes"}, Canonical: []string{"internal tmux"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "rename-pane", Invocation: InvocationExplicit, Summary: "Run the pane rename prompt helper", Usage: []string{"projmux internal tmux rename-pane <pane> <label>"}, Canonical: []string{"rename pane"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "print-config", Invocation: InvocationExplicit, Summary: "Print the generated tmux config", Usage: []string{"projmux internal tmux print-config [--bin <path>]"}, Canonical: []string{"config render"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "print-app-config", Invocation: InvocationExplicit, Summary: "Print the generated app tmux config", Usage: []string{"projmux internal tmux print-app-config [--bin <path>]"}, Canonical: []string{"config render"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "install", Invocation: InvocationExplicit, Summary: "Install the generated tmux config", Usage: []string{"projmux internal tmux install [--bin <path>] [--config <path>] [--include <path>]"}, Canonical: []string{"internal tmux"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "install-app", Invocation: InvocationExplicit, Summary: "Install the generated app tmux config", Usage: []string{"projmux internal tmux install-app [--bin <path>] [--config <path>]"}, Canonical: []string{"internal tmux"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "apply", Invocation: InvocationExplicit, Summary: "Apply the generated tmux config to a live server", Usage: []string{"projmux internal tmux apply [--bin <path>] [--config <path>] [--socket <name>]"}, Canonical: []string{"config apply"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "autosave-session-state", Invocation: InvocationExplicit, Summary: "Retained no-op for status lines rendered by older installs", Canonical: []string{"internal tmux"}},
				},
			},
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "status",
				Invocation:       InvocationExplicit,
				Summary:          "Render tmux status bar segments",
				CanonicalSummary: "tmux status segment renderer",
				Usage:            []string{"projmux internal status git|project|usage|notify|resources"},
				Canonical:        []string{"internal status", "agent usage"},
				Children: []Route{
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "git", Invocation: InvocationExplicit, Summary: "Render the git status segment", Usage: []string{"projmux internal status git [path]"}, Canonical: []string{"internal status"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "project", Invocation: InvocationExplicit, Summary: "Render the project status segment", Usage: []string{"projmux internal status project"}, Canonical: []string{"internal status"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "usage", Invocation: InvocationExplicit, Summary: "Render the AI usage status segment", Canonical: []string{"agent usage"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "notify", Invocation: InvocationExplicit, Summary: "Render the notify status segment", Canonical: []string{"internal status"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "resources", Invocation: InvocationExplicit, Summary: "Render the live resource status segment", Usage: []string{"projmux internal status resources"}, Canonical: []string{"internal status"}},
				},
			},
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "statusbar",
				Invocation:       InvocationExplicit,
				Summary:          "Dispatch projmux status bar clicks and shortcuts",
				CanonicalSummary: "tmux status bar click and key dispatcher",
				Usage:            []string{"projmux internal statusbar click <range-id> ...", "projmux internal statusbar usage-refresh"},
				// One note: a refusal prints it straight under the usage lines, so
				// the compatibility line keeps the usage indent.
				Notes: []string{
					"  (--mouse-window <v> is accepted for compatibility with older bindings and ignored)\n\n" +
						"Range ids: session pwd git usage notify resources settings",
				},
				Canonical: []string{"internal statusbar"},
				Children: []Route{
					{Effects: statusbarClickEffects(), Name: "click", Invocation: InvocationExplicit, Summary: "Dispatch a status bar click range", Usage: []string{"projmux internal statusbar click <range-id> [--socket <s>] [--client <tty>] [--mouse-x N] [--mouse-y N]"}, Canonical: []string{"internal statusbar"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "usage-refresh", Invocation: InvocationExplicit, Summary: "Refresh the AI usage snapshot", Usage: []string{"projmux internal statusbar usage-refresh"}, Canonical: []string{"internal statusbar"}},
				},
			},
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "preview",
				Invocation:       InvocationExplicit,
				Summary:          "Manage persisted tmux preview selection",
				CanonicalSummary: "Persisted preview cursor plumbing",
				Usage:            []string{"projmux internal preview cycle-pane|cycle-window|select"},
				Canonical:        []string{"internal preview"},
				Children: []Route{
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "cycle-pane", Invocation: InvocationExplicit, Summary: "Advance the persisted preview pane cursor", Usage: []string{"projmux internal preview cycle-pane <session> <next|prev>"}, Canonical: []string{"internal preview"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "cycle-window", Invocation: InvocationExplicit, Summary: "Advance the persisted preview window cursor", Usage: []string{"projmux internal preview cycle-window <session> <next|prev>"}, Canonical: []string{"internal preview"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "select", Invocation: InvocationExplicit, Summary: "Persist the preview selection", Usage: []string{"projmux internal preview select <session> <window> [pane]"}, Canonical: []string{"internal preview"}},
				},
			},
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "session-popup",
				Invocation:       InvocationExplicit,
				Summary:          "Read tmux popup preview state",
				CanonicalSummary: "Generated session popup payload",
				Usage:            []string{"projmux internal session-popup preview|open|cycle-pane|cycle-window"},
				Canonical:        []string{"internal session-popup"},
				Children: []Route{
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "preview", Invocation: InvocationExplicit, Summary: "Render the session popup preview", Usage: []string{"projmux internal session-popup preview <session>"}, Canonical: []string{"internal session-popup"}},
					{Effects: openRuntimeTargetEffects(), Name: "open", Invocation: InvocationExplicit, Summary: "Open the previewed session", Usage: []string{"projmux internal session-popup open <session>"}, Canonical: []string{"internal session-popup"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "cycle-pane", Invocation: InvocationExplicit, Summary: "Advance the popup pane cursor", Usage: []string{"projmux internal session-popup cycle-pane <session> <next|prev>"}, Canonical: []string{"internal session-popup"}},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "cycle-window", Invocation: InvocationExplicit, Summary: "Advance the popup window cursor", Usage: []string{"projmux internal session-popup cycle-window <session> <next|prev>"}, Canonical: []string{"internal session-popup"}},
				},
			},
			{
				Effects:    unchangedEffects(CardinalityUnchanged),
				Name:       "agent-pane",
				Invocation: InvocationExplicit,
				Summary:    "Generated Agent and Pane launch plumbing",
				Usage:      []string{"projmux internal agent-pane launch-default <right|down>", "projmux internal agent-pane picker [--resume] --inside <right|down>"},
				Canonical:  []string{"internal agent-pane"},
				Children: []Route{
					{Effects: agentPaneLaunchEffects(false), Name: "launch-default", Invocation: InvocationExplicit, Summary: "Launch the saved default target in a new Pane", Canonical: []string{"internal agent-pane"}},
					{Effects: agentPaneLaunchEffects(true), Name: "picker", Invocation: InvocationExplicit, Summary: "Run the Agent launch or resume picker inside its popup", Canonical: []string{"internal agent-pane"}},
					{Effects: agentPaneLaunchEffects(true), Name: "launch-selection", Invocation: InvocationExplicit, Summary: "Create the Pane a split picker selected, after its popup closed", Canonical: []string{"internal agent-pane"}},
				},
			},
			{
				// Provider hook plumbing is invoked by provider hook commands
				// and by the pane title watcher, never by a user, so the Agent
				// decomposition parks it here rather than in the public `agent`
				// namespace.
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "agent-hook",
				Invocation:       InvocationExplicit,
				Summary:          "Provider hook ingest and Agent pane title watcher plumbing",
				CanonicalSummary: "Provider hook ingest and title watcher plumbing",
				Usage:            []string{"projmux internal agent-hook ingest <source> ...", "projmux internal agent-hook watch-title [pane]"},
				Canonical:        []string{"internal agent-hook"},
				Children: []Route{
					{
						Effects:    unchangedEffects(CardinalityUnchanged),
						Name:       "ingest",
						Invocation: InvocationExplicit,
						Summary:    "Ingest provider hook and log events",
						Usage: []string{
							"projmux internal agent-hook ingest codex-hook [--pane <pane_uid|pane_id>] < payload.json",
							"projmux internal agent-hook ingest claude-hook [--pane <pane_uid|pane_id>] < payload.json",
							"projmux internal agent-hook ingest antigravity-hook [--event <PreInvocation|PostInvocation|PostToolUse|Stop>] [--pane <pane_uid|pane_id>] < payload.json",
							"projmux internal agent-hook ingest bell --pane <pane_id>",
						},
						Canonical: []string{"internal agent-hook"},
					},
					{Effects: unchangedEffects(CardinalityUnchanged), Name: "watch-title", Invocation: InvocationExplicit, Summary: "Run the Agent pane title watcher", Usage: []string{"projmux internal agent-hook watch-title [pane]"}, Canonical: []string{"internal agent-hook"}},
				},
			},
			{
				Effects:    focusIngressEffects(),
				Name:       "focus",
				Invocation: InvocationExplicit,
				Summary:    "Machine focus ingress",
				Usage:      []string{"projmux internal focus --target <target> [--socket <path>] [--client <tty>] [--source <source>] [--kind <kind>]", "projmux internal focus --uri <uri>"},
				Canonical:  []string{"internal focus"},
			},
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "key-broker",
				Invocation:       InvocationExplicit,
				Summary:          "Forward captured physical key chords into the tmux root table",
				CanonicalSummary: "Darwin physical key transport",
				Usage:            []string{"projmux internal key-broker [--once]"},
				Canonical:        []string{"internal key-broker"},
			},
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "popup-wait-key",
				Invocation:       InvocationExplicit,
				Summary:          "Read a single key for a display-only tmux popup",
				CanonicalSummary: "Display-only popup single-key reader",
				Usage:            []string{"projmux internal popup-wait-key"},
				Canonical:        []string{"internal popup-wait-key"},
			},
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "supervise",
				Invocation:       InvocationExplicit,
				Summary:          "Supervise one managed Pane process and record its exit evidence",
				CanonicalSummary: "Managed Pane process supervisor and termination receipt writer",
				Usage:            []string{"projmux internal supervise --pane-uid <uid> --generation <gen> [--agent-uid <uid> --operation-id <id> --registry-path <absolute>] [--argv0 <name>] -- <command> ..."},
				Canonical:        []string{"internal supervise"},
			},
			{
				Effects:          unchangedEffects(CardinalityUnchanged),
				Name:             "activation-exec",
				Invocation:       InvocationExplicit,
				Summary:          "Admit one exact committed Agent activation before provider exec",
				CanonicalSummary: "Exact committed Agent activation admission",
				Usage:            []string{"projmux internal activation-exec --pane-uid <uid> --agent-uid <uid> --generation <gen> --operation-id <id> --registry-path <absolute> [--failure-fd <fd>] [--argv0 <name>] -- <command> ..."},
				Canonical:        []string{"internal activation-exec"},
			},
		},
	},
}

// Routes returns a deep copy of the command manifest. Callers cannot reorder or
// mutate shared graph storage, and no projection fills a missing authority.
func Routes() []Route {
	nodes := manifestRoutes()
	if err := validateInvocationGraph(nodes, nil); err != nil {
		panic(err)
	}
	if err := validateEffectGraph(nodes, nil); err != nil {
		panic(err)
	}
	return cloneRoutes(nodes)
}

func validateInvocationGraph(nodes []Route, prefix []string) error {
	for _, node := range nodes {
		path := append(append([]string{}, prefix...), node.Name)
		if !slices.Contains(invocationAuthorities, node.Invocation) {
			return fmt.Errorf("route %q has missing or unknown selectorless authority %q", strings.Join(path, " "), node.Invocation)
		}
		if err := validateInvocationGraph(node.Children, path); err != nil {
			return err
		}
	}
	return nil
}

func validateEffectGraph(nodes []Route, prefix []string) error {
	for _, node := range nodes {
		path := append(append([]string{}, prefix...), node.Name)
		if err := validateAllowedEffects(strings.Join(path, " "), node.Effects); err != nil {
			return err
		}
		if err := validateEffectGraph(node.Children, path); err != nil {
			return err
		}
	}
	return nil
}

func validateAllowedEffects(route string, effects *AllowedEffects) error {
	if effects == nil {
		return fmt.Errorf("route %q has no effect record", route)
	}
	checks := []struct {
		axis string
		err  error
	}{
		{"identity", validateEffectValues(effects.Identity, identityEffects)},
		{"address", validateEffectValues(effects.Address, addressEffects)},
		{"topology", validateEffectValues(effects.Topology, topologyEffects)},
		{"desired-state", validateEffectValues(effects.DesiredState, desiredEffects)},
		{"runtime", validateEffectValues(effects.Runtime, runtimeEffects)},
		{"focus", validateEffectValues(effects.Focus, focusEffects)},
		{"cardinality", validateEffectValues(effects.Cardinality, cardinalities)},
	}
	for _, check := range checks {
		if check.err != nil {
			return fmt.Errorf("route %q has invalid %s effects: %w", route, check.axis, check.err)
		}
	}
	if effects.DomainEffect != nil && !slices.Contains(domainEffectKinds, effects.DomainEffect.Kind) {
		return fmt.Errorf("route %q has unknown domain effect %q", route, effects.DomainEffect.Kind)
	}
	return nil
}

func validateEffectValues[T comparable](values, closed []T) error {
	if len(values) == 0 {
		return fmt.Errorf("missing value")
	}
	seen := make(map[T]bool, len(values))
	for _, value := range values {
		if !slices.Contains(closed, value) {
			return fmt.Errorf("unknown value %v", value)
		}
		if seen[value] {
			return fmt.Errorf("duplicate value %v", value)
		}
		seen[value] = true
	}
	return nil
}

// RouteEffectRow is the flat, machine-readable projection of one graph row.
// Route is the canonical argv path; aliases deliberately do not create a
// second effect record because they reach the same handler.
type RouteEffectRow struct {
	Route   string
	Effects AllowedEffects
}

// EffectManifest projects the unified command graph into one effect row per
// route. It is useful to audits and future receipt consumers without creating
// a separately maintained command/effect table.
func EffectManifest() []RouteEffectRow {
	return effectManifest(Routes())
}

func effectManifest(nodes []Route) []RouteEffectRow {
	var rows []RouteEffectRow
	walkInvocationGraph(nodes, nil, func(path []string, route Route) {
		rows = append(rows, RouteEffectRow{
			Route:   strings.Join(path, " "),
			Effects: cloneAllowedEffects(route.Effects),
		})
	})
	return rows
}

func cloneRoutes(nodes []Route) []Route {
	out := make([]Route, len(nodes))
	for i, node := range nodes {
		if node.Effects != nil {
			effects := cloneAllowedEffects(node.Effects)
			node.Effects = &effects
		}
		node.Children = cloneRoutes(node.Children)
		out[i] = node
	}
	return out
}

func cloneAllowedEffects(effects *AllowedEffects) AllowedEffects {
	if effects == nil {
		return AllowedEffects{}
	}
	out := *effects
	out.Identity = slices.Clone(effects.Identity)
	out.Address = slices.Clone(effects.Address)
	out.Topology = slices.Clone(effects.Topology)
	out.DesiredState = slices.Clone(effects.DesiredState)
	out.Runtime = slices.Clone(effects.Runtime)
	out.Focus = slices.Clone(effects.Focus)
	out.Cardinality = slices.Clone(effects.Cardinality)
	if effects.DomainEffect != nil {
		domain := *effects.DomainEffect
		out.DomainEffect = &domain
	}
	return out
}

// LookupRoute returns the top-level route for token.
func LookupRoute(token string) (Route, bool) {
	for _, route := range Routes() {
		if route.Name == token {
			return route, true
		}
	}
	return Route{}, false
}

// Resolve walks tokens against the manifest and returns the path of the
// deepest matched route plus that route. It stops at the first token that does
// not match a child of the current node, so unknown trailing tokens and flags
// resolve to their nearest documented ancestor. ok is false when the first
// token is not a known top-level route.
func Resolve(tokens []string) (path []string, route Route, ok bool) {
	if len(tokens) == 0 {
		return nil, Route{}, false
	}
	current, found := LookupRoute(tokens[0])
	if !found {
		return nil, Route{}, false
	}
	path = []string{current.Name}
	for _, token := range tokens[1:] {
		child, childFound := findChild(current, token)
		if !childFound {
			break
		}
		current = child
		path = append(path, child.Name)
	}
	return path, current, true
}

// findChild resolves one child token, canonical spelling first.
//
// The two passes are ordered rather than merged so a canonical name always
// wins: `get pane` is a child in its own right and must never be reached as
// some other child's alias, whatever order the manifest happens to list them
// in. TestNoChildAliasShadowsACanonicalSpelling makes that a checked property
// instead of a comment.
func findChild(parent Route, token string) (Route, bool) {
	for _, child := range parent.Children {
		if child.Name == token {
			return child, true
		}
	}
	for _, child := range parent.Children {
		if slices.Contains(child.Aliases, token) {
			return child, true
		}
	}
	return Route{}, false
}

// CanonicalChildToken normalizes one child token of a top-level route onto the
// canonical spelling of the node it addresses.
//
// This is the single normalization point the resource verbs dispatch through.
// Returning the canonical token rather than a bool-plus-original is what makes
// an alias byte-identical to what it aliases: everything downstream -- the flag
// set name, the `-o` catalog lookup keyed by `<verb> <kind>`, every usage and
// selector message that interpolates the spelling -- is built from the returned
// token, so no per-alias string can exist to drift.
func CanonicalChildToken(parent, token string) (string, bool) {
	route, ok := LookupRoute(parent)
	if !ok {
		return "", false
	}
	child, ok := findChild(route, token)
	if !ok {
		return "", false
	}
	return child.Name, true
}

// ChildSpellings renders the accepted child tokens of a top-level route in
// manifest order, each canonical spelling followed by its aliases joined with
// `|`.
//
// The unknown-kind refusals are built from this, so a spelling the manifest
// accepts can never be missing from the list the refusal offers. A child with
// no alias renders as the bare canonical token, which is what keeps `get pane`
// visibly distinct from `panes` in the same line.
func ChildSpellings(parent string) []string {
	route, ok := LookupRoute(parent)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(route.Children))
	for _, child := range route.Children {
		out = append(out, strings.Join(append([]string{child.Name}, child.Aliases...), "|"))
	}
	return out
}

// CanonicalGrandchildToken normalizes one token of a two-level route onto the
// canonical spelling of the node it addresses.
//
// It is the depth-two sibling of CanonicalChildToken and exists for the same
// reason: `get runtime sessions` is one route with three kinds, and the kind
// token has to reach the manifest that owns its spellings rather than a second
// hand-written list inside the handler.
func CanonicalGrandchildToken(parent, child, token string) (string, bool) {
	route, ok := LookupRoute(parent)
	if !ok {
		return "", false
	}
	node, ok := findChild(route, child)
	if !ok {
		return "", false
	}
	grandchild, ok := findChild(node, token)
	if !ok {
		return "", false
	}
	return grandchild.Name, true
}

// GrandchildSpellings renders the accepted tokens of a two-level route in
// manifest order, each canonical spelling followed by its aliases joined with
// `|`.
func GrandchildSpellings(parent, child string) []string {
	route, ok := LookupRoute(parent)
	if !ok {
		return nil
	}
	node, ok := findChild(route, child)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(node.Children))
	for _, grandchild := range node.Children {
		out = append(out, strings.Join(append([]string{grandchild.Name}, grandchild.Aliases...), "|"))
	}
	return out
}

// Canonical help uses the catalog fallback; route help locale support stays
// unchanged. Wire enums, command spellings and recipe fields are literal data.
func agentLifecycleHelp(key string) string {
	text, err := i18n.NewLocalizer(i18n.FallbackLocale).Text(i18n.Key("agent.lifecycle." + key))
	if err != nil {
		panic(err)
	}
	return text.String()
}

const turnImageNote = "Only an image-capable Antigravity process accepts --image. Repeat it before -- to send local PNG, JPEG, GIF or WebP files with the text (64 files, 20 MiB each, 30 MiB total)."
