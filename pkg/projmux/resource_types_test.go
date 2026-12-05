package projmux_test

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/crevissepartners/projmux/internal/core/receipt"
	"github.com/crevissepartners/projmux/internal/integrations/agentcontrol"
	"github.com/crevissepartners/projmux/internal/services/approvals"
	"github.com/crevissepartners/projmux/internal/services/mutations"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"reflect"
	"testing"
	"time"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/notify"
	"github.com/crevissepartners/projmux/internal/core/profile"
	"github.com/crevissepartners/projmux/internal/core/runtimediag"
	"github.com/crevissepartners/projmux/internal/core/usage"
	"github.com/crevissepartners/projmux/internal/integrations/processquestions"
	"github.com/crevissepartners/projmux/internal/services/agentcatalog"
	"github.com/crevissepartners/projmux/internal/services/profiles"
	candidateservice "github.com/crevissepartners/projmux/internal/services/projectcandidates"
	linkservice "github.com/crevissepartners/projmux/internal/services/projectlinks"
	"github.com/crevissepartners/projmux/internal/services/questions"
	"github.com/crevissepartners/projmux/internal/services/settings"
	"github.com/crevissepartners/projmux/internal/services/skills"
	savedusage "github.com/crevissepartners/projmux/internal/services/usage"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// Check the full JSON field graph, not just the currently populated fixture.
// New fields in any reachable internal struct fail until the public model follows.
func TestPublicResourceFieldCoverage(t *testing.T) {
	for _, pair := range [][2]reflect.Type{
		{reflect.TypeFor[profiles.Spec](), reflect.TypeFor[core.ProfileSpec]()},
		{reflect.TypeFor[profiles.Preview](), reflect.TypeFor[core.ProfilePreview]()},
		{reflect.TypeFor[mutationruntime.StopProjectResult](), reflect.TypeFor[core.StopProjectResult]()},
		{reflect.TypeFor[mutationruntime.ProjectStopInterruption](), reflect.TypeFor[core.ProjectStopInterruption]()},
		{reflect.TypeFor[receipt.OperationReceipt](), reflect.TypeFor[core.OperationReceipt]()},
		{reflect.TypeFor[mutationruntime.WindowLiveDeleteTarget](), reflect.TypeFor[core.DeleteWindow]()},
		{reflect.TypeFor[mutationruntime.PaneLiveDeleteTarget](), reflect.TypeFor[core.DeletePane]()},
		{reflect.TypeFor[mutationruntime.PaneRegistryOnlyDeleteTarget](), reflect.TypeFor[core.DeleteRegistryOnly]()},
		{reflect.TypeFor[mutations.DeletePreview](), reflect.TypeFor[core.DeletePlan]()},

		{reflect.TypeFor[linkservice.Result](), reflect.TypeFor[core.ProjectLinkRulesResult]()},
		{reflect.TypeFor[skills.Info](), reflect.TypeFor[core.SkillInfo]()},
		{reflect.TypeFor[skills.File](), reflect.TypeFor[core.SkillFile]()},
		{reflect.TypeFor[skills.FileContent](), reflect.TypeFor[core.SkillFileContent]()},
		{reflect.TypeFor[skills.Plan](), reflect.TypeFor[core.SkillPlan]()},
		{reflect.TypeFor[skills.WriteResult](), reflect.TypeFor[core.SkillWriteResult]()},
		{reflect.TypeFor[skills.DeleteResult](), reflect.TypeFor[core.SkillDeleteResult]()},
		{reflect.TypeFor[candidateservice.Result](), reflect.TypeFor[core.ProjectCandidatesResult]()},
		{reflect.TypeFor[approvals.List](), reflect.TypeFor[core.ApprovalList]()},
		{reflect.TypeFor[agentcontrol.PendingApproval](), reflect.TypeFor[core.PendingApproval]()},
		{reflect.TypeFor[questions.List](), reflect.TypeFor[core.QuestionList]()},
		{reflect.TypeFor[processquestions.ExactQuestion](), reflect.TypeFor[core.ExactQuestion]()},
		{reflect.TypeFor[usage.Snapshot](), reflect.TypeFor[core.UsageSnapshot]()},
		{reflect.TypeFor[usage.MetricPoint](), reflect.TypeFor[core.UsageMetricPoint]()},
		{reflect.TypeFor[usage.BackoffState](), reflect.TypeFor[core.BackoffState]()},
		{reflect.TypeFor[notify.Notification](), reflect.TypeFor[core.Notification]()},
		{reflect.TypeFor[savedusage.UnsupportedProvider](), reflect.TypeFor[core.UnsupportedUsageProvider]()},
		{reflect.TypeFor[settings.Value](), reflect.TypeFor[core.ConfigValue]()}, {reflect.TypeFor[profiles.WriteResult](), reflect.TypeFor[core.ProfileWriteResult]()}, {reflect.TypeFor[profiles.Info](), reflect.TypeFor[core.ProfileInfo]()}, {reflect.TypeFor[profile.Profile](), reflect.TypeFor[core.ProfileContent]()}, {reflect.TypeFor[metadata.Project](), reflect.TypeFor[core.Project]()}, {reflect.TypeFor[metadata.Window](), reflect.TypeFor[core.Window]()}, {reflect.TypeFor[metadata.Pane](), reflect.TypeFor[core.Pane]()}, {reflect.TypeFor[metadata.Agent](), reflect.TypeFor[core.Agent]()}, {reflect.TypeFor[runtimediag.Report](), reflect.TypeFor[core.RuntimeReport]()}, {reflect.TypeFor[agentcatalog.Capabilities](), reflect.TypeFor[core.Capabilities]()}, {reflect.TypeFor[agentcatalog.ModelSuggestions](), reflect.TypeFor[core.ModelSuggestions]()}} {
		compareResourceShape(t, pair[0], pair[1], map[[2]reflect.Type]bool{})
		source := reflect.New(pair[0]).Elem()
		fillResourceFields(source)
		b, err := json.Marshal(source.Interface())
		if err != nil {
			t.Fatal(err)
		}
		target := reflect.New(pair[1])
		if err = json.Unmarshal(b, target.Interface()); err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(target.Interface())
		if err != nil || !bytes.Equal(got, b) {
			t.Fatalf("%s full fixture JSON differs:\n%s\n%s\n%v", pair[0], b, got, err)
		}
		// Omission behavior, including custom IsZero methods, must agree too.
		b, _ = json.Marshal(reflect.New(pair[0]).Interface())
		got, _ = json.Marshal(reflect.New(pair[1]).Interface())
		if !bytes.Equal(b, got) {
			t.Fatalf("%s zero JSON differs: %s vs %s", pair[0], b, got)
		}
	}
}
func compareResourceShape(t *testing.T, a, b reflect.Type, seen map[[2]reflect.Type]bool) {
	t.Helper()
	key := [2]reflect.Type{a, b}
	if seen[key] {
		return
	}
	seen[key] = true
	if a.Kind() != b.Kind() {
		t.Fatalf("shape %s vs %s", a, b)
	}
	if a.PkgPath() == "time" {
		if a != b {
			t.Fatal("time type differs")
		}
		return
	}
	switch a.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array:
		compareResourceShape(t, a.Elem(), b.Elem(), seen)
	case reflect.Map:
		compareResourceShape(t, a.Key(), b.Key(), seen)
		compareResourceShape(t, a.Elem(), b.Elem(), seen)
	case reflect.Struct:
		n := 0
		for i := 0; i < a.NumField(); i++ {
			f := a.Field(i)
			if !f.IsExported() || f.Tag.Get("json") == "-" {
				continue
			}
			n++
			g, ok := b.FieldByName(f.Name)
			if !ok || f.Tag.Get("json") != g.Tag.Get("json") {
				t.Fatalf("missing/different JSON field %s.%s", a, f.Name)
			}
			compareResourceShape(t, f.Type, g.Type, seen)
		}
		// Fields excluded from JSON on both sides (graph process keys) are
		// copied explicitly and checked by their own tests.
		m := 0
		for i := 0; i < b.NumField(); i++ {
			if b.Field(i).Tag.Get("json") != "-" {
				m++
			}
		}
		if n != m {
			t.Fatalf("extra public fields %s", b)
		}
	}
}
func fillResourceFields(v reflect.Value) {
	if v.Type() == reflect.TypeFor[json.RawMessage]() {
		v.Set(reflect.ValueOf(json.RawMessage(`{"fixture":"<populated>"}`)))
		return
	}
	if v.Type() == reflect.TypeFor[time.Time]() {
		v.Set(reflect.ValueOf(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fillResourceFields(v.Elem())
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Field(i).CanSet() {
				fillResourceFields(v.Field(i))
			}
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fillResourceFields(v.Index(0))
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		k := reflect.New(v.Type().Key()).Elem()
		x := reflect.New(v.Type().Elem()).Elem()
		fillResourceFields(k)
		fillResourceFields(x)
		v.SetMapIndex(k, x)
	case reflect.String:
		v.SetString("populated")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64, reflect.Int32:
		v.SetInt(7)
	case reflect.Uint, reflect.Uint64, reflect.Uint32:
		v.SetUint(7)
	}
}

// The public settings application keeps the untagged convention of public
// results, so it is checked by field name: every runtime field has a public
// field of the same name and shape, and the runtime JSON (the CLI's
// settingsApplication) decodes into it without loss.
func TestPublicRelaunchSettingsApplicationCoverage(t *testing.T) {
	runtimeType, publicType := reflect.TypeFor[mutationruntime.AgentSettingsApplication](), reflect.TypeFor[core.AgentSettingsApplication]()
	compareUntaggedShape(t, runtimeType, publicType)
	source := reflect.New(runtimeType)
	fillResourceFields(source.Elem())
	b, err := json.Marshal(source.Interface())
	if err != nil {
		t.Fatal(err)
	}
	public := reflect.New(publicType)
	if err := json.Unmarshal(b, public.Interface()); err != nil {
		t.Fatal(err)
	}
	// Back through the public names into the runtime type, then its own JSON.
	b2, _ := json.Marshal(public.Interface())
	back := reflect.New(runtimeType)
	if err := json.Unmarshal(b2, back.Interface()); err != nil {
		t.Fatal(err)
	}
	if got, _ := json.Marshal(back.Interface()); !bytes.Equal(got, b) {
		t.Fatalf("settings application JSON differs:\n%s\n%s", b, got)
	}
	result := reflect.TypeFor[core.RelaunchAgentResult]()
	for name, want := range map[string]reflect.Type{"CurrentModel": reflect.TypeFor[string](), "CurrentEffort": reflect.TypeFor[string](), "SettingsApplication": reflect.PointerTo(publicType)} {
		if f, ok := result.FieldByName(name); !ok || f.Type != want || f.Tag != "" {
			t.Fatalf("RelaunchAgentResult.%s missing or not %s", name, want)
		}
	}
}
func compareUntaggedShape(t *testing.T, a, b reflect.Type) {
	t.Helper()
	if a.Kind() != b.Kind() {
		t.Fatalf("shape %s vs %s", a, b)
	}
	switch a.Kind() {
	case reflect.Pointer, reflect.Slice:
		compareUntaggedShape(t, a.Elem(), b.Elem())
	case reflect.Struct:
		if a.NumField() != b.NumField() {
			t.Fatalf("field count %s vs %s", a, b)
		}
		for i := 0; i < a.NumField(); i++ {
			f := a.Field(i)
			g, ok := b.FieldByName(f.Name)
			if !ok || g.Tag != "" {
				t.Fatalf("missing or tagged public field %s.%s", b, f.Name)
			}
			compareUntaggedShape(t, f.Type, g.Type)
		}
	}
}

// The operator creator is opaque: it has no exported field, so decoding request
// data cannot name an operator, and CreateAgentRequest carries it only as that
// type. Its zero value names none.
func TestPublicOperatorCreatorIsOpaque(t *testing.T) {
	operator := reflect.TypeFor[core.OperatorCreator]()
	for i := range operator.NumField() {
		if operator.Field(i).IsExported() {
			t.Fatalf("core.OperatorCreator exports %s", operator.Field(i).Name)
		}
	}
	if f, ok := reflect.TypeFor[core.CreateAgentRequest]().FieldByName("Operator"); !ok || f.Type != operator || f.Tag != "" {
		t.Fatal("CreateAgentRequest.Operator missing or not core.OperatorCreator")
	}
	var req core.CreateAgentRequest
	if err := json.Unmarshal([]byte(`{"Operator":{"client":"tester","Client":"tester"}}`), &req); err != nil || req.Operator.Client() != "" {
		t.Fatalf("decoded operator %q: %v", req.Operator.Client(), err)
	}
	if got := core.NewOperatorCreator("tester").Client(); got != "tester" || (core.OperatorCreator{}).Client() != "" {
		t.Fatalf("operator client %q", got)
	}
}

// The create preflight takes the CreateAgentRequest CreateAgent takes and
// answers only the resolved provider, untagged like the other public results.
func TestPublicCreateAgentPreflightSurface(t *testing.T) {
	result := reflect.TypeFor[core.CreateAgentPreflight]()
	if result.NumField() != 1 {
		t.Fatalf("CreateAgentPreflight has %d fields", result.NumField())
	}
	if f, ok := result.FieldByName("Provider"); !ok || f.Type != reflect.TypeFor[string]() || f.Tag != "" {
		t.Fatal("CreateAgentPreflight.Provider missing or not an untagged string")
	}
	method, ok := reflect.TypeFor[*projmux.Client]().MethodByName("PreflightCreateAgent")
	create, _ := reflect.TypeFor[*projmux.Client]().MethodByName("CreateAgent")
	if !ok || method.Type.NumIn() != 3 || method.Type.In(1) != create.Type.In(1) || method.Type.In(2) != reflect.TypeFor[core.CreateAgentRequest]() ||
		method.Type.NumOut() != 2 || method.Type.Out(0) != result || method.Type.Out(1) != reflect.TypeFor[error]() {
		t.Fatalf("PreflightCreateAgent signature %v", method.Type)
	}
}

// The Claude hook preview and apply take and answer exactly these untagged
// fields: the plan the CLI makes plus its Base, and the apply's outcome.
func TestPublicClaudeHooksSurface(t *testing.T) {
	str, flag := reflect.TypeFor[string](), reflect.TypeFor[bool]()
	for typ, fields := range map[reflect.Type]map[string]reflect.Type{
		reflect.TypeFor[core.ClaudeHooksRequest]():      {"Remove": flag},
		reflect.TypeFor[core.ClaudeHookStatus]():        {"Event": reflect.TypeFor[core.ClaudeHookEvent](), "State": reflect.TypeFor[core.ClaudeHookState](), "Path": str, "Reason": reflect.TypeFor[core.ClaudeHookReason]()},
		reflect.TypeFor[core.ClaudeHooksPlan]():         {"Path": str, "Exists": flag, "Changed": flag, "Base": str, "Current": str, "Next": str, "Conflict": str, "Action": str},
		reflect.TypeFor[core.ApplyClaudeHooksRequest](): {"Remove": flag, "Base": str},
		reflect.TypeFor[core.ApplyClaudeHooksResult]():  {"Changed": flag, "Path": str, "Action": str},
	} {
		if typ.NumField() != len(fields) {
			t.Fatalf("%s has %d fields, want %d", typ, typ.NumField(), len(fields))
		}
		for name, want := range fields {
			if f, ok := typ.FieldByName(name); !ok || f.Type != want || f.Tag != "" {
				t.Fatalf("%s.%s missing or not an untagged %s", typ, name, want)
			}
		}
	}
	client := reflect.TypeFor[*projmux.Client]()
	ctx := reflect.TypeFor[context.Context]()
	for name, io := range map[string][2]reflect.Type{
		"PreviewClaudeHooks": {reflect.TypeFor[core.ClaudeHooksRequest](), reflect.TypeFor[core.ClaudeHooksPlan]()},
		"ApplyClaudeHooks":   {reflect.TypeFor[core.ApplyClaudeHooksRequest](), reflect.TypeFor[core.ApplyClaudeHooksResult]()},
	} {
		method, ok := client.MethodByName(name)
		if !ok || method.Type.NumIn() != 3 || method.Type.In(1) != ctx || method.Type.In(2) != io[0] ||
			method.Type.NumOut() != 2 || method.Type.Out(0) != io[1] || method.Type.Out(1) != reflect.TypeFor[error]() {
			t.Fatalf("%s signature %v", name, method.Type)
		}
	}
	for code, want := range map[projmux.Code]string{projmux.CodeClaudeSettingsChanged: "claude-settings-changed", projmux.CodeClaudeHooksConflict: "claude-hooks-conflict", projmux.CodeClaudeSettingsUnreadable: "claude-settings-unreadable", projmux.CodeClaudeHookEventInvalid: "claude-hook-event-invalid"} {
		if string(code) != want {
			t.Fatalf("refusal code %q, want %q", code, want)
		}
	}
}
