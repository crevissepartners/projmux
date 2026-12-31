package metadata

import "testing"

func TestProcessAntigravityRouteFollowsTheRecordedSession(t *testing.T) {
	const id = "01234567-89ab-4def-8123-456789abcdef"
	reg, _, agent, pane, _ := claudeRouteFixture(t)
	a, _ := reg.Agent(agent)
	a.Spec.Provider = "antigravity"
	accept := func(AntigravityProcessRouteEvidence, ProcessBinding) bool { return true }
	if _, reason := ResolveProcessAntigravityRoute(reg, agent, accept); reason != "Antigravity Agent messages require the process host" {
		t.Fatal("adopted tmux", reason)
	}
	p, _ := reg.Pane(pane)
	window, _ := reg.Window(a.Metadata.OwnerUID())
	binding := ProcessBinding{HostInstanceID: "host", ProjectUID: window.Metadata.OwnerUID(), WindowUID: window.Metadata.UID, AgentUID: agent, PaneUID: pane, Generation: "activation-1", OperationID: "connection"}
	host, child := ProcessIdentity{PID: 99, OwnerUID: 1000, Start: "test:host"}, ProcessIdentity{PID: 100, OwnerUID: 1000, Start: "test:child"}
	p.Spec.Runtime.Kind = RuntimeProcess
	p.Status.Activation = PaneActivation{Kind: RuntimeProcess, Generation: binding.Generation, AgentUID: agent, OperationID: binding.OperationID, Process: &ProcessActivation{Binding: binding, HostProcess: host, Child: child}}
	p.Status.ProcessSession = &ProcessSessionRecord{Provider: "antigravity", Binding: binding, SessionID: id, ConnectionID: binding.OperationID, ResumeState: ProcessResumeUnknown}
	if err := reg.Validate(); err != nil {
		t.Fatal(err)
	}

	want := AntigravityProcessRouteEvidence{HostInstance: "host", PaneUID: pane, Generation: binding.Generation, SessionID: id, Connection: binding.OperationID, Process: child, HostProcess: host}
	route, reason := ResolveProcessAntigravityRoute(reg, agent, func(e AntigravityProcessRouteEvidence, b ProcessBinding) bool { return e == want && b == binding })
	if reason != "" || route.Authority() != want || route.Incarnation() == "" {
		t.Fatalf("route %+v %s", route, reason)
	}
	other := want
	other.SessionID = "11234567-89ab-4def-8123-456789abcdef"
	if changed := (AgentRouteRef{AgentUID: agent, PaneUID: pane, Generation: binding.Generation, authority: other}); route.Same(changed) || route.Incarnation() == changed.Incarnation() {
		t.Fatal("another session is the same conversation")
	}
	for name, verify := range map[string]func(AntigravityProcessRouteEvidence, ProcessBinding) bool{
		"missing": nil,
		"refused": func(AntigravityProcessRouteEvidence, ProcessBinding) bool { return false },
	} {
		if r, reason := ResolveProcessAntigravityRoute(reg, agent, verify); reason == "" || r.Authority() != nil {
			t.Fatal(name, "verifier granted a route")
		}
	}
	p.Status.ProcessSession.ConnectionID = "old"
	if _, reason := ResolveProcessAntigravityRoute(reg, agent, accept); reason == "" {
		t.Fatal("stale connection granted a route")
	}
	p.Status.ProcessSession.ConnectionID = binding.OperationID
	a.Metadata.OwnerRef.UID = "foreign"
	if _, reason := ResolveProcessAntigravityRoute(reg, agent, accept); reason == "" {
		t.Fatal("foreign owner")
	}
}
