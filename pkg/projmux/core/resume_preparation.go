package core

// AgentResumePreparation is observed evidence of a frozen Claude resume plan,
// not authority or a writer grant. RelaunchAgentResult.Preparation carries it.
// Session authorization, mutation locks and acknowledgement storage belong to
// the consumer.
type AgentResumePreparation struct {
	AgentUID, PaneUID, Conversation, LaunchDigest string
	Binding                                       ProcessBinding
	HostLost                                      bool
}
