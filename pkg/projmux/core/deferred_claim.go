package core

// DeferredClaimState is one observation of an Agent's deferred first-input
// claim: the claim a process Agent's owner holds while it waits for the first
// input and has no provider process yet. It carries no authority.
type DeferredClaimState struct {
	AgentUID string
	// Present reports that a claim is recorded. The other fields are zero
	// without one.
	Present bool
	// Provider is the provider the claim names.
	Provider      string
	StopRequested bool
	// Inflight reports that a first input was selected and its provider write
	// is not settled.
	Inflight bool
	// Live reports that the claiming process still runs.
	Live bool
	// RegistryMatch reports that the claim names the Agent's recorded process
	// session.
	RegistryMatch bool
	// Waiting is exactly Present, and Provider equal to the Agent's spec
	// provider, and not StopRequested, and not Inflight, and Live, and
	// RegistryMatch. It does not check the Agent's phase or whether a Pane is
	// live.
	Waiting bool
}
