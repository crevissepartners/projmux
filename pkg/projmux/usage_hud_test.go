package projmux_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/app/usagecmd"
	"github.com/crevissepartners/projmux/internal/services/usage"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestUsageHUDProvidersEqualInternal(t *testing.T) {
	want := usagecmd.HUDProviderCapabilities()
	got := projmux.UsageHUDProviders()
	if len(got) == 0 || len(got) != len(want) {
		t.Fatalf("providers %d, want %d", len(got), len(want))
	}
	for i, provider := range want {
		g := got[i]
		if g.ID != string(provider.ID) || g.Model != provider.Model || g.DisplayName != provider.DisplayName || len(g.Windows) != len(provider.Windows) {
			t.Fatalf("provider %d = %+v, want %+v", i, g, provider)
		}
		for j, window := range provider.Windows {
			w := g.Windows[j]
			if string(w.Window) != string(window.Window) || w.Key != window.Key || w.Label != window.Label || string(w.DefaultVisibility) != string(window.DefaultVisibility) {
				t.Fatalf("provider %s window %d = %+v, want %+v", g.ID, j, w, window)
			}
		}
	}
}

func TestUsageHUDProvidersAreCopiedPerCall(t *testing.T) {
	first := projmux.UsageHUDProviders()
	want := projmux.UsageHUDProviders()
	for i := range first {
		first[i].ID, first[i].Model, first[i].DisplayName = "x", "x", "x"
		for j := range first[i].Windows {
			first[i].Windows[j].Key, first[i].Windows[j].DefaultVisibility = "x", "x"
		}
		first[i].Windows = nil
	}
	got := projmux.UsageHUDProviders()
	if len(got) != len(want) {
		t.Fatalf("providers %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].ID != want[i].ID || got[i].DisplayName != want[i].DisplayName || len(got[i].Windows) != len(want[i].Windows) {
			t.Fatalf("provider %d changed by a caller: %+v, want %+v", i, got[i], want[i])
		}
		for j := range want[i].Windows {
			if got[i].Windows[j] != want[i].Windows[j] {
				t.Fatalf("window %d.%d changed by a caller: %+v, want %+v", i, j, got[i].Windows[j], want[i].Windows[j])
			}
		}
	}
}

func TestUsageModelLabelEqualsInternal(t *testing.T) {
	for _, model := range []string{"", "claude", "CLAUDE", "Claude", "codex", "CODEX", "Codex", "gemini", "Gemini", "GEMINI", "élan", "Élan", "x", "ß"} {
		if got, want := projmux.UsageModelLabel(model), usagecmd.ModelDisplayLabel(model); got != want {
			t.Errorf("UsageModelLabel(%q) = %q, want %q", model, got, want)
		}
	}
	if got := projmux.UsageModelLabel(""); got != "?" {
		t.Errorf("empty = %q, want ?", got)
	}
}

func TestUsageErrorSummary(t *testing.T) {
	cut := strings.Repeat("x", 68)
	for _, tt := range []struct {
		name string
		err  error
		want string
	}{
		{"nil", nil, ""},
		{"whitespace", errors.New(" \n\t\u00a0"), "unknown"},
		{"trim-with-newline", errors.New("\u00a0 first\n second \t"), "first\n second"},
		{"72-bytes-after-trim", errors.New(" " + strings.Repeat("x", 70) + "é\n"), strings.Repeat("x", 70) + "é"},
		{"73-bytes", errors.New(strings.Repeat("x", 73)), strings.Repeat("x", 69) + "..."},
		{"split-rune", errors.New(cut + "éabc"), cut + "\xc3..."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := projmux.UsageErrorSummary(tt.err)
			if got != tt.want {
				t.Errorf("SDK summary = %q, want %q", got, tt.want)
			}
			if internal := usage.ErrorSummary(tt.err); got != internal {
				t.Errorf("SDK summary = %q, internal = %q", got, internal)
			}
		})
	}
}

func TestLookupUsageHUDCapabilities(t *testing.T) {
	catalog := []core.UsageHUDProvider{
		{ID: "claude", Model: "claude", DisplayName: "Claude", Windows: []core.UsageHUDWindow{
			{Window: "5h", Key: "5h", Label: "5h", DefaultVisibility: "on"},
			{Window: "weekly", Key: "weekly", Label: "Weekly", DefaultVisibility: "on"},
		}},
		{ID: "codex", Model: "codex", DisplayName: "Codex", Windows: []core.UsageHUDWindow{
			{Window: "5h", Key: "5h", Label: "5h", DefaultVisibility: "off"},
			{Window: "weekly", Key: "weekly", Label: "Weekly", DefaultVisibility: "on"},
		}},
	}
	if got := projmux.UsageHUDProviders(); !reflect.DeepEqual(got, catalog) {
		t.Fatalf("provider catalog = %+v, want %+v", got, catalog)
	}
	for i, spelling := range []string{"\u00a0cLaUdE\n", "\tCoDeX "} {
		want := catalog[i]
		got, ok := projmux.LookupUsageHUDProvider(spelling)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("provider lookup %q = %+v, %t; want %+v, true", spelling, got, ok, want)
		}
		internal, ok := usage.LookupHUDProvider(spelling)
		if !ok || string(internal.ID) != got.ID || internal.Model != got.Model || internal.DisplayName != got.DisplayName || len(internal.Windows) != len(got.Windows) {
			t.Fatalf("provider lookup %q: SDK %+v, internal %+v (%t)", spelling, got, internal, ok)
		}
		for j, key := range []string{" 5H\t", "\nWeEkLy "} {
			window, ok := projmux.LookupUsageHUDWindow(spelling, key)
			if !ok || window != want.Windows[j] {
				t.Fatalf("window lookup %q/%q = %+v, %t; want %+v, true", spelling, key, window, ok, want.Windows[j])
			}
			inWindow, inOK := usage.LookupHUDWindow(spelling, key)
			if !inOK || inWindow != internal.Windows[j] ||
				string(inWindow.Window) != string(window.Window) || inWindow.Key != window.Key ||
				inWindow.Label != window.Label || string(inWindow.DefaultVisibility) != string(window.DefaultVisibility) {
				t.Errorf("window lookup %q/%q: SDK %+v, internal %+v (%t)", spelling, key, window, inWindow, inOK)
			}
		}
	}
	for _, spelling := range []string{"", "  ", "unknown"} {
		got, ok := projmux.LookupUsageHUDProvider(spelling)
		if ok || !reflect.DeepEqual(got, core.UsageHUDProvider{}) {
			t.Errorf("missing provider %q = %+v, %t; want zero, false", spelling, got, ok)
		}
		if got, ok := usage.LookupHUDProvider(spelling); ok || !reflect.DeepEqual(got, usage.HUDProviderCapability{}) {
			t.Errorf("internal missing provider %q = %+v, %t; want zero, false", spelling, got, ok)
		}
	}
	for _, pair := range [][2]string{{"unknown", "5h"}, {"codex", "unknown"}, {"codex", " \t"}} {
		provider, key := pair[0], pair[1]
		if got, ok := projmux.LookupUsageHUDWindow(provider, key); ok || got != (core.UsageHUDWindow{}) {
			t.Errorf("missing window %q/%q = %+v, %t; want zero, false", provider, key, got, ok)
		}
		if got, ok := usage.LookupHUDWindow(provider, key); ok || got != (usage.HUDWindowCapability{}) {
			t.Errorf("internal missing window %q/%q = %+v, %t; want zero, false", provider, key, got, ok)
		}
	}
}

func TestLookupUsageHUDProviderWindowsAreCopied(t *testing.T) {
	first, ok := projmux.LookupUsageHUDProvider("codex")
	if !ok || len(first.Windows) == 0 {
		t.Fatalf("missing Codex windows: %+v, %t", first, ok)
	}
	simultaneous, ok := projmux.LookupUsageHUDProvider(" CODEX ")
	if !ok || len(simultaneous.Windows) == 0 {
		t.Fatalf("missing second Codex windows: %+v, %t", simultaneous, ok)
	}
	want := first.Windows[0]
	first.Windows[0] = core.UsageHUDWindow{}
	later, ok := projmux.LookupUsageHUDWindow("codex", "5h")
	if simultaneous.Windows[0] != want || !ok || later != want {
		t.Fatalf("caller mutation leaked: simultaneous %+v; later %+v, %t; want %+v", simultaneous.Windows[0], later, ok, want)
	}
}
