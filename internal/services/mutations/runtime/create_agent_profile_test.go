package runtime

import (
	"slices"
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/profile"
	"github.com/crevissepartners/projmux/internal/core/receipt"
)

func TestResolveCreateProfileProviderOptionReason(t *testing.T) {
	paths := config.DefaultPaths(t.TempDir(), t.TempDir())
	settings := AgentSettings{Paths: func() (config.Paths, error) { return paths, nil }}
	if _, err := profile.NewDefaultStore(paths).Write("options", []byte("model = \"opus\"\neffort = \"high\"\n")); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		provider   string
		modelFlag  string
		wantEffort string
		wantItems  []receipt.ReceiptProfileItem
		wantLines  []string
	}{
		{
			provider: "antigravity",
			wantItems: []receipt.ReceiptProfileItem{
				{Item: "model", Provider: "antigravity", Reason: "provider-option-unsupported"},
				{Item: "effort", Provider: "antigravity", Reason: "provider-option-unsupported"},
			},
			wantLines: []string{
				"profile options: model not applied on antigravity (provider-option-unsupported)",
				"profile options: effort not applied on antigravity (provider-option-unsupported)",
			},
		},
		{
			provider:   "claude",
			modelFlag:  "sonnet",
			wantEffort: "high",
			wantItems: []receipt.ReceiptProfileItem{
				{Item: "model", Provider: "claude", Reason: "overridden-by-flag"},
			},
			wantLines: []string{"profile options: model not applied on claude (overridden-by-flag)"},
		},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			flags := AgentSettingsFlags{Profile: "options", Model: tc.modelFlag}
			if err := settings.ResolveCreateProfile("create agent", tc.provider, &flags); err != nil {
				t.Fatal(err)
			}
			if flags.Model != tc.modelFlag || flags.Effort != tc.wantEffort {
				t.Errorf("resolved options = (%q, %q), want (%q, %q)", flags.Model, flags.Effort, tc.modelFlag, tc.wantEffort)
			}
			got := flags.ProfileLaunch.Receipt()
			if got == nil {
				t.Fatal("missing profile receipt")
			}
			if !slices.Equal(got.NotApplied, tc.wantItems) {
				t.Errorf("receipt notApplied = %+v, want %+v", got.NotApplied, tc.wantItems)
			}
			if lines := flags.ProfileLaunch.Notices(); !slices.Equal(lines, tc.wantLines) {
				t.Errorf("notices = %q, want %q", lines, tc.wantLines)
			}
		})
	}
}
