package projmux

import (
	"context"
	"errors"
	"testing"

	runtime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// ok is false only when there is nothing to judge; for every Agent row, a tmux
// or paneless one included, the code is the internal records-only judgement.
func TestResumeCandidateCode(t *testing.T) {
	prepared, reg := relaunchHostFixture(t)
	for _, agent := range reg.Agents {
		uid := agent.Metadata.UID
		code, ok := prepared.ResumeCandidateCode(uid)
		if want := runtime.ProcessResumeCandidateToken(reg, uid); !ok || code != want {
			t.Fatalf("ResumeCandidateCode(%q) = %q, %t, internal = %q", uid, code, ok, want)
		}
	}
	if code, ok := prepared.ResumeCandidateCode("agent-rh-tmux"); !ok || code != runtime.ProcessResumeNotResumable {
		t.Fatalf("tmux Agent = %q, %t", code, ok)
	}
	var nilHandle *PreparedRegistrySnapshot
	for _, handle := range []*PreparedRegistrySnapshot{nilHandle, {}} {
		if code, ok := handle.ResumeCandidateCode("agent-rh-tmux"); ok || code != "" {
			t.Fatalf("unprepared handle = %q, %t", code, ok)
		}
	}
	if code, ok := prepared.ResumeCandidateCode("agent-does-not-exist"); ok || code != "" {
		t.Fatalf("unknown Agent = %q, %t", code, ok)
	}
}

func TestPreparedResumeAndStopPreflightRefusals(t *testing.T) {
	client, _, uid, _ := sdkStopFixture(t)
	other, _, _, _ := sdkStopFixture(t)
	ctx := context.Background()
	prepared, _, err := client.PrepareRegistrySnapshot(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	foreign, _, err := other.PrepareRegistrySnapshot(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	code := func(err error) Code {
		var refusal *Refusal
		if !errors.As(err, &refusal) {
			return ""
		}
		return refusal.Code
	}
	req := core.PreviewResumeRequest{Refs: []string{"uid:" + uid}}
	for _, handle := range []*PreparedRegistrySnapshot{nil, {}, foreign} {
		if items, err := client.PreviewResumeFromPrepared(ctx, handle, req); code(err) != CodePreparedSnapshotInvalid || items != nil {
			t.Fatalf("preview with a bad handle: %+v %v", items, err)
		}
		if _, err := client.PreflightStopAgentFromPrepared(ctx, handle, "uid:"+uid); code(err) != CodePreparedSnapshotInvalid {
			t.Fatalf("preflight with a bad handle: %v", err)
		}
	}
	if items, err := client.PreviewResumeFromPrepared(ctx, prepared, core.PreviewResumeRequest{HostLost: "sometimes"}); code(err) != CodeResumeRequestInvalid || items != nil {
		t.Fatalf("unknown HostLost: %+v %v", items, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if items, err := client.PreviewResumeFromPrepared(canceled, prepared, req); !errors.Is(err, context.Canceled) || items != nil {
		t.Fatalf("canceled preview: %+v %v", items, err)
	}
	if _, err := client.PreflightStopAgentFromPrepared(canceled, prepared, "uid:"+uid); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled preflight: %v", err)
	}
	// One Ref that cannot be judged does not affect the others.
	items, err := client.PreviewResumeFromPrepared(ctx, prepared, core.PreviewResumeRequest{Refs: []string{"", "uid:agent-missing", "uid:" + uid}})
	if err != nil || len(items) != 3 {
		t.Fatalf("items %+v %v", items, err)
	}
	if code(items[0].Err) != CodeSelectorInvalid || code(items[1].Err) != CodeResourceNotFound || items[2].Err != nil || items[2].Ref != "uid:"+uid || items[2].Preview.AgentUID != uid {
		t.Fatalf("items %+v", items)
	}
	for ref, want := range map[string]Code{"": CodeSelectorInvalid, "uid:agent-missing": CodeResourceNotFound, "stop-agent": "process-delete-refused"} {
		out, err := client.PreflightStopAgentFromPrepared(ctx, prepared, ref)
		if code(err) != want || out != (core.ProcessStopPreflight{}) {
			t.Fatalf("preflight %q: %+v %v", ref, out, err)
		}
	}
}
