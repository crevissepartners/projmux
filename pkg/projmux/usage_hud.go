package projmux

import (
	"github.com/crevissepartners/projmux/internal/services/usage"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// UsageHUDProviders returns the providers the usage HUD can show, in the order
// the CLI and Settings list them, each with the account windows it can project
// and their built-in default visibility. It reads nothing and needs no Client.
// The caller owns the returned slices; changing them affects no later call.
func UsageHUDProviders() []core.UsageHUDProvider {
	internal := usage.HUDProviderCapabilities()
	out := make([]core.UsageHUDProvider, len(internal))
	for i, provider := range internal {
		out[i] = usageHUDProvider(provider)
	}
	return out
}

// LookupUsageHUDProvider looks up a HUD provider by ID, ignoring surrounding
// whitespace and case. It returns the canonical capability with caller-owned
// windows, or the zero value and false when the ID is not found.
func LookupUsageHUDProvider(provider string) (core.UsageHUDProvider, bool) {
	capability, ok := usage.LookupHUDProvider(provider)
	if !ok {
		return core.UsageHUDProvider{}, false
	}
	return usageHUDProvider(capability), true
}

// LookupUsageHUDWindow looks up a HUD window by provider ID and window key,
// ignoring surrounding whitespace and case in both. It returns the canonical
// window, or the zero value and false when either input is not found.
func LookupUsageHUDWindow(provider, window string) (core.UsageHUDWindow, bool) {
	capability, ok := usage.LookupHUDWindow(provider, window)
	if !ok {
		return core.UsageHUDWindow{}, false
	}
	return usageHUDWindow(capability), true
}

func usageHUDProvider(provider usage.HUDProviderCapability) core.UsageHUDProvider {
	windows := make([]core.UsageHUDWindow, len(provider.Windows))
	for i, window := range provider.Windows {
		windows[i] = usageHUDWindow(window)
	}
	return core.UsageHUDProvider{
		ID:          string(provider.ID),
		Model:       provider.Model,
		DisplayName: provider.DisplayName,
		Windows:     windows,
	}
}

func usageHUDWindow(window usage.HUDWindowCapability) core.UsageHUDWindow {
	return core.UsageHUDWindow{
		Window:            core.UsageWindow(window.Window),
		Key:               window.Key,
		Label:             window.Label,
		DefaultVisibility: core.StatusbarVisibility(window.DefaultVisibility),
	}
}

// UsageErrorSummary formats a usage load error as the CLI HUD does. Nil yields
// an empty string; whitespace-only text yields "unknown". After trimming,
// text over 72 bytes is shortened to its first 69 bytes followed by "...".
// Interior newlines are kept, and the byte cut can split a UTF-8 rune.
func UsageErrorSummary(err error) string { return usage.ErrorSummary(err) }

// UsageModelLabel maps a usage model name to the capitalized label the HUD
// shows. Matching of claude and codex ignores case, an empty name is "?", and
// any other name keeps its first rune upper case and the rest lower case. It
// reads nothing and never fails.
func UsageModelLabel(model string) string { return usage.ModelDisplayLabel(model) }
