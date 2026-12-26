package projmux

import (
	"context"
	"errors"
	"strings"

	"github.com/crevissepartners/projmux/internal/services/settings"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

const (
	CodeConfigKeyInvalid   Code = "config-key-invalid"
	CodeConfigValueInvalid Code = "config-value-invalid"
)

// GetConfig reads one public central setting. Providers and policies retain
// the CLI's default-on-read-error behavior; locale parse errors are returned.
func (c *Client) GetConfig(ctx context.Context, key core.ConfigKey) (core.ConfigValue, error) {
	v, err := (settings.Service{Paths: c.instructions.Paths}).Get(ctx, string(key))
	if err != nil {
		return core.ConfigValue{}, settingsRefusal(err, false)
	}
	return publicConfig(v), nil
}

// SetConfig writes the same files as config providers/locale/agent-questions/
// agent-approvals/agent-host/agent-idle-sleep and the central resources, mode and visibility routes.
// Cancellation before admission writes nothing. Policy writes
// finish once admitted; the two policy files are not a multi-file transaction.
//
// A rejected input is a *Refusal whose Field is the ConfigUpdate field, and
// whose CLIInput followed by Reason is the CLI message for the same input.
func (c *Client) SetConfig(ctx context.Context, u core.ConfigUpdate) (core.ConfigValue, error) {
	v, err := (settings.Service{Paths: c.instructions.Paths}).Set(ctx, settings.Update{Key: string(u.Key), Provider: u.Provider, Enabled: u.Enabled, Locale: u.Locale, Answering: u.Answering, Window: u.Window, DefaultHost: u.DefaultHost, SleepAfter: u.SleepAfter, Resources: u.Resources, DefaultMode: u.DefaultMode, Visibility: u.Visibility})
	if err != nil {
		return core.ConfigValue{}, settingsRefusal(err, true)
	}
	return publicConfig(v), nil
}
func publicConfig(v settings.Value) core.ConfigValue {
	out := core.ConfigValue{Key: core.ConfigKey(v.Key), Locale: v.Locale, Source: v.Source, Answering: v.Answering, Window: v.Window, DefaultHost: v.DefaultHost, SleepAfter: v.SleepAfter}
	if v.Resources != nil {
		out.Resources = &core.ConfigToggleState{Effective: v.Resources.Effective, Saved: v.Resources.Saved, Source: v.Resources.Source, Invalid: v.Resources.Invalid}
	}
	if v.Visibility != nil {
		out.Visibility = make([]core.ConfigVisibilityState, len(v.Visibility))
		for i, v := range v.Visibility {
			out.Visibility[i] = core.ConfigVisibilityState(v)
		}
	}
	out.DefaultMode = v.DefaultMode
	if v.Providers != nil {
		out.Providers = make([]core.ProviderState, len(v.Providers))
		for i, p := range v.Providers {
			out.Providers[i] = core.ProviderState(p)
		}
	}
	return out
}

// settingsRefusal renders a rejected input in SDK words. Only a write reports
// Field, CLIInput and Reason.
func settingsRefusal(err error, write bool) error {
	var input *settings.InputError
	if !errors.As(err, &input) {
		return err
	}
	field, cliInput, reason := settingsInputMessage(err.Error())
	message := reason
	if cliInput != "" {
		message = field + reason
	}
	refusal := &Refusal{Code: Code(input.Code), message: message}
	if write {
		refusal.Field, refusal.CLIInput, refusal.Reason = field, cliInput, reason
	}
	return refusal
}

// settingsInputMessage splits a generated input message into the ConfigUpdate
// field, the CLI route and flag it starts with, and the rest. Quoted caller
// values stay intact. A message without a route keeps all of its text as the
// reason, and an unlisted one has no field either.
func settingsInputMessage(message string) (field, cliInput, reason string) {
	for _, p := range []struct{ cli, sdk string }{
		{"config resources --set", "ConfigUpdate.Resources"},
		{"config ai-default-mode --set", "ConfigUpdate.DefaultMode"},
		{"config statusbar-visibility --set", "ConfigUpdate.Visibility"},
		{"config agent-host --default", "ConfigUpdate.DefaultHost"},
		{"config agent-idle-sleep --after", "ConfigUpdate.SleepAfter"},
		{"config providers --enable", "ConfigUpdate.Provider"},
		{"config providers --disable", "ConfigUpdate.Provider"},
		{"config locale --set", "ConfigUpdate.Locale"},
		{"config agent-questions --answering", "ConfigUpdate.Answering"},
		{"config agent-approvals --answering", "ConfigUpdate.Answering"},
		{"config agent-questions --window", "ConfigUpdate.Window"},
		{"config agent-approvals --window", "ConfigUpdate.Window"},
	} {
		if detail, ok := strings.CutPrefix(message, p.cli); ok {
			return p.sdk, p.cli, detail
		}
	}
	for _, p := range []struct{ prefix, sdk string }{
		{"unsupported locale setting: ", "ConfigUpdate.Locale"},
		{"unknown central visibility leaf: ", "ConfigUpdate.Visibility"},
		{"unknown config key: ", "ConfigUpdate.Key"},
	} {
		if strings.HasPrefix(message, p.prefix) {
			return p.sdk, "", message
		}
	}
	return "", "", message
}
