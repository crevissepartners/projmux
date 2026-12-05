package projmux

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// sameConversationRefs is one fully populated ref per provider.
func sameConversationRefs() map[string]core.AgentSessionRef {
	observed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	claude := &core.ClaudeSessionRef{SessionID: "session", TranscriptPath: "/transcript"}
	codex := &core.CodexSessionRef{ThreadID: "thread", SessionID: "session", HasStartedTurn: true}
	codex.Endpoint = &core.CodexEndpointRef{StateDomainID: "domain", EndpointGenerationID: "generation"}
	codex.Lifecycle = &core.CodexGenerationLifecycleRef{}
	codex.HandoverResume = &core.CodexHandoverResumeReceipt{}
	antigravity := &core.AntigravitySessionRef{ConversationID: "conversation", TranscriptPath: "/transcript"}
	refs := map[string]core.AgentSessionRef{}
	refs["claude"] = core.AgentSessionRef{Provider: "claude", ObservedAt: observed, Claude: claude}
	refs["codex"] = core.AgentSessionRef{Provider: "codex", ObservedAt: observed, Codex: codex}
	refs["antigravity"] = core.AgentSessionRef{Provider: "antigravity", ObservedAt: observed, Antigravity: antigravity}
	refs["bare"] = core.AgentSessionRef{Provider: "claude", ObservedAt: observed}
	return refs
}

// changedSessionRefs returns copies of ref that each differ in one field,
// found by walking the type, so a field added later is covered too.
func changedSessionRefs(t *testing.T, ref core.AgentSessionRef) map[string]core.AgentSessionRef {
	t.Helper()
	data, err := json.Marshal(ref)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]core.AgentSessionRef{}
	var walk func(path []int, name string, value reflect.Value)
	add := func(path []int, name string, change func(reflect.Value)) {
		var copied core.AgentSessionRef
		if err := json.Unmarshal(data, &copied); err != nil {
			t.Fatal(err)
		}
		value := reflect.ValueOf(&copied).Elem()
		for _, index := range path {
			if value.Kind() == reflect.Pointer {
				value = value.Elem()
			}
			value = value.Field(index)
		}
		change(value)
		out[name] = copied
	}
	walk = func(path []int, name string, value reflect.Value) {
		switch {
		case value.Type() == reflect.TypeFor[time.Time]():
			add(path, name, func(v reflect.Value) { v.Set(reflect.ValueOf(time.Unix(1, 0).UTC())) })
		case value.Kind() == reflect.Pointer:
			if value.IsNil() {
				return
			}
			add(path, name+" nil", func(v reflect.Value) { v.SetZero() })
			walk(path, name, value.Elem())
		case value.Kind() == reflect.Struct:
			for i := range value.NumField() {
				walk(append(slices.Clone(path), i), name+"."+value.Type().Field(i).Name, value.Field(i))
			}
		case value.Kind() == reflect.String:
			add(path, name, func(v reflect.Value) { v.SetString(v.String() + "-changed") })
		case value.Kind() == reflect.Bool:
			add(path, name, func(v reflect.Value) { v.SetBool(!v.Bool()) })
		}
	}
	walk(nil, "ref", reflect.ValueOf(ref))
	return out
}

func TestSameConversationEqualsInternal(t *testing.T) {
	internal := func(ref *core.AgentSessionRef) *metadata.AgentSessionRef {
		if ref == nil {
			return nil
		}
		data, err := json.Marshal(ref)
		if err != nil {
			t.Fatal(err)
		}
		out := &metadata.AgentSessionRef{}
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	check := func(name string, a, b *core.AgentSessionRef) {
		if got, want := SameConversation(a, b), internal(a).SameConversation(internal(b)); got != want {
			t.Errorf("%s: SameConversation = %v, internal = %v", name, got, want)
		}
	}
	refs := sameConversationRefs()
	check("nil-nil", nil, nil)
	for name, base := range refs {
		check(name+" same", &base, &base)
		check(name+" nil-left", nil, &base)
		check(name+" nil-right", &base, nil)
		for other, ref := range refs {
			check(name+" vs "+other, &base, &ref)
		}
		for field, changed := range changedSessionRefs(t, base) {
			check(name+" "+field, &base, &changed)
			check(name+" reversed "+field, &changed, &base)
		}
	}
	// The excluded fields, and one identifying field, fixed by value.
	base := refs["codex"]
	changed := changedSessionRefs(t, base)
	for _, field := range []string{"ref.ObservedAt", "ref.Codex.HasStartedTurn", "ref.Codex.Lifecycle nil", "ref.Codex.HandoverResume nil"} {
		ref, ok := changed[field]
		if !ok || !SameConversation(&base, &ref) {
			t.Errorf("%s: ok=%v, want the same conversation", field, ok)
		}
	}
	if ref, ok := changed["ref.Codex.ThreadID"]; !ok || SameConversation(&base, &ref) {
		t.Errorf("ref.Codex.ThreadID: ok=%v, want another conversation", ok)
	}
}
