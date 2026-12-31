package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// Every input refusal SetConfig can reach names the SDK field, and the CLI
// message of the same input is exactly CLIInput + Reason. A message the CLI
// prints without a route and flag has an empty CLIInput and is the whole Reason.
func TestSetConfigRefusalFieldsRebuildCLIMessage(t *testing.T) {
	c, cmd, p := settingsClient(t, t.TempDir())
	str := func(s string) *string { return &s }
	cli := func(key core.ConfigKey, args ...string) error {
		var out, stderr bytes.Buffer
		switch key {
		case core.ConfigStatusbarResources:
			return cmd.runCentralSetting("config resources", args, &out, &stderr)
		case core.ConfigAIDefaultMode:
			return cmd.runCentralSetting("config ai-default-mode", args, &out, &stderr)
		case core.ConfigStatusbarVisibility:
			return cmd.runCentralSetting("config statusbar-visibility", args, &out, &stderr)
		}
		_, err := settingsCLI(cmd, key, args...)
		return err
	}
	invalid, unknownKey := projmux.CodeConfigValueInvalid, projmux.CodeConfigKeyInvalid
	for _, tc := range []struct {
		name  string
		u     core.ConfigUpdate
		args  []string
		code  projmux.Code
		field string
		input string
	}{
		{"enable empty provider", core.ConfigUpdate{Key: core.ConfigProviders, Enabled: true}, []string{"--enable", ""}, invalid, "ConfigUpdate.Provider", "config providers --enable"},
		{"disable empty provider", core.ConfigUpdate{Key: core.ConfigProviders}, []string{"--disable", ""}, invalid, "ConfigUpdate.Provider", "config providers --disable"},
		{"enable unknown provider", core.ConfigUpdate{Key: core.ConfigProviders, Provider: "unknown", Enabled: true}, []string{"--enable", "unknown"}, invalid, "ConfigUpdate.Provider", "config providers --enable"},
		{"disable unknown provider", core.ConfigUpdate{Key: core.ConfigProviders, Provider: "unknown"}, []string{"--disable", "unknown"}, invalid, "ConfigUpdate.Provider", "config providers --disable"},
		{"resources value", core.ConfigUpdate{Key: core.ConfigStatusbarResources, Resources: str("bad")}, []string{"--set", "bad"}, invalid, "ConfigUpdate.Resources", "config resources --set"},
		{"default mode", core.ConfigUpdate{Key: core.ConfigAIDefaultMode, DefaultMode: str("bad")}, []string{"--set", "bad"}, invalid, "ConfigUpdate.DefaultMode", "config ai-default-mode --set"},
		{"visibility value", core.ConfigUpdate{Key: core.ConfigStatusbarVisibility, Visibility: map[string]string{"clock": "bad"}}, []string{"--key", "clock", "--set", "bad"}, invalid, "ConfigUpdate.Visibility", "config statusbar-visibility --set"},
		{"visibility leaf", core.ConfigUpdate{Key: core.ConfigStatusbarVisibility, Visibility: map[string]string{"future-leaf": "on"}}, []string{"--key", "future-leaf", "--set", "on"}, unknownKey, "ConfigUpdate.Visibility", ""},
		{"questions empty answering", core.ConfigUpdate{Key: core.ConfigAgentQuestions, Answering: str("")}, []string{"--answering", ""}, invalid, "ConfigUpdate.Answering", "config agent-questions --answering"},
		{"questions unknown answering", core.ConfigUpdate{Key: core.ConfigAgentQuestions, Answering: str("bad")}, []string{"--answering", "bad"}, invalid, "ConfigUpdate.Answering", "config agent-questions --answering"},
		{"approvals empty answering", core.ConfigUpdate{Key: core.ConfigAgentApprovals, Answering: str("")}, []string{"--answering", ""}, invalid, "ConfigUpdate.Answering", "config agent-approvals --answering"},
		{"approvals unknown answering", core.ConfigUpdate{Key: core.ConfigAgentApprovals, Answering: str("bad")}, []string{"--answering", "bad"}, invalid, "ConfigUpdate.Answering", "config agent-approvals --answering"},
		{"default host", core.ConfigUpdate{Key: core.ConfigAgentHost, DefaultHost: str("bad")}, []string{"--default", "bad"}, invalid, "ConfigUpdate.DefaultHost", "config agent-host --default"},
		{"empty default host", core.ConfigUpdate{Key: core.ConfigAgentHost, DefaultHost: str("")}, []string{"--default", ""}, invalid, "ConfigUpdate.DefaultHost", "config agent-host --default"},
		{"questions empty window", core.ConfigUpdate{Key: core.ConfigAgentQuestions, Window: str("")}, []string{"--window", ""}, invalid, "ConfigUpdate.Window", "config agent-questions --window"},
		{"questions window", core.ConfigUpdate{Key: core.ConfigAgentQuestions, Window: str("0")}, []string{"--window", "0"}, invalid, "ConfigUpdate.Window", "config agent-questions --window"},
		{"approvals window", core.ConfigUpdate{Key: core.ConfigAgentApprovals, Window: str("unlimited")}, []string{"--window", "unlimited"}, invalid, "ConfigUpdate.Window", "config agent-approvals --window"},
		{"questions answering and window", core.ConfigUpdate{Key: core.ConfigAgentQuestions, Answering: str("projmux"), Window: str("0")}, []string{"--answering", "projmux", "--window", "0"}, invalid, "ConfigUpdate.Window", "config agent-questions --window"},
		{"approvals answering and window", core.ConfigUpdate{Key: core.ConfigAgentApprovals, Answering: str("projmux"), Window: str("unlimited")}, []string{"--answering", "projmux", "--window", "unlimited"}, invalid, "ConfigUpdate.Window", "config agent-approvals --window"},
		{"empty locale", core.ConfigUpdate{Key: core.ConfigLocale}, []string{"--set", ""}, invalid, "ConfigUpdate.Locale", "config locale --set"},
		{"unknown locale", core.ConfigUpdate{Key: core.ConfigLocale, Locale: "invalid"}, []string{"--set", "invalid"}, invalid, "ConfigUpdate.Locale", ""},
		// A caller value that spells a route stays part of the reason.
		{"quoted route", core.ConfigUpdate{Key: core.ConfigLocale, Locale: "config locale --set"}, []string{"--set", "config locale --set"}, invalid, "ConfigUpdate.Locale", ""},
		// The CLI has no route for an unknown key.
		{"unknown key", core.ConfigUpdate{Key: "unknown"}, nil, unknownKey, "ConfigUpdate.Key", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := settingsFiles(t, p)
			_, err := c.SetConfig(context.Background(), tc.u)
			var r *projmux.Refusal
			if !errors.As(err, &r) {
				t.Fatalf("want a refusal, got %v", err)
			}
			want := "unknown config key: " + string(tc.u.Key)
			if tc.args != nil {
				cliErr := cli(tc.u.Key, tc.args...)
				if !IsUsageError(cliErr) {
					t.Fatalf("CLI error = %v, want a usage error", cliErr)
				}
				want = cliErr.Error()
			}
			if got := r.CLIInput + r.Reason; got != want {
				t.Errorf("CLIInput + Reason = %q, want %q", got, want)
			}
			if r.Code != tc.code || r.Field != tc.field || r.CLIInput != tc.input {
				t.Errorf("refusal (%q, %q, %q), want (%q, %q, %q)", r.Code, r.Field, r.CLIInput, tc.code, tc.field, tc.input)
			}
			message := want
			if tc.input != "" {
				message = tc.field + strings.TrimPrefix(want, tc.input)
			}
			if err.Error() != message {
				t.Errorf("Error = %q, want %q", err.Error(), message)
			}
			if !reflect.DeepEqual(before, settingsFiles(t, p)) {
				t.Error("refused value wrote a file")
			}
		})
	}
	t.Run("read", func(t *testing.T) {
		_, err := c.GetConfig(context.Background(), "unknown")
		var r *projmux.Refusal
		if !errors.As(err, &r) || r.Code != unknownKey || r.Field != "" || r.Reason != "" || r.CLIInput != "" {
			t.Fatalf("read refusal %+v %v", r, err)
		}
		raw, err := json.Marshal(r)
		if err != nil || strings.Contains(string(raw), "cliInput") {
			t.Fatalf("read refusal JSON %s %v", raw, err)
		}
	})
}
