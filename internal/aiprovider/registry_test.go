package aiprovider

import (
	"reflect"
	"testing"
)

func TestProviderRegistryOrdersSurfaces(t *testing.T) {
	t.Parallel()

	if got, want := providerIDs(SettingsVisible()), []ID{Claude, Codex, Antigravity}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SettingsVisible() = %#v, want %#v", got, want)
	}
	if got, want := providerIDs(PickerEligible()), []ID{Codex, Claude, Antigravity}; !reflect.DeepEqual(got, want) {
		t.Fatalf("PickerEligible() = %#v, want %#v", got, want)
	}
	if got, want := providerIDs(UsageSupported()), []ID{Claude, Codex, Antigravity}; !reflect.DeepEqual(got, want) {
		t.Fatalf("UsageSupported() = %#v, want %#v", got, want)
	}
	if got, want := providerIDs(HookDiagnosticSupported()), []ID{Claude, Codex, Antigravity}; !reflect.DeepEqual(got, want) {
		t.Fatalf("HookDiagnosticSupported() = %#v, want %#v", got, want)
	}
}

func TestProviderRegistryMetadataForCurrentAgents(t *testing.T) {
	t.Parallel()

	for _, id := range []ID{Claude, Codex, Antigravity} {
		provider, ok := Lookup(string(id))
		if !ok {
			t.Fatalf("Lookup(%q) missing", id)
		}
		if provider.DisplayName == "" || provider.BinaryName == "" {
			t.Fatalf("provider %#v missing display/binary metadata", provider)
		}
		if !provider.SettingsVisible || !provider.PickerEligible {
			t.Fatalf("provider %#v missing enabled-agent surface support", provider)
		}
	}

	for _, id := range []ID{Claude, Codex} {
		provider, ok := Lookup(string(id))
		if !ok {
			t.Fatalf("Lookup(%q) missing", id)
		}
		if provider.UsageModel == "" || !provider.UsageSupported {
			t.Fatalf("provider %#v missing usage metadata", provider)
		}
		if !provider.Integrate.Supported || provider.Integrate.Command == "" {
			t.Fatalf("provider %#v missing integrate metadata", provider)
		}
		if !provider.HookDiagnostics.Supported || provider.HookDiagnostics.ID == "" || provider.HookDiagnostics.Name == "" {
			t.Fatalf("provider %#v missing hook diagnostic metadata", provider)
		}
	}

	antigravity, ok := Lookup(string(Antigravity))
	if !ok {
		t.Fatalf("Lookup(antigravity) missing")
	}
	if !antigravity.UsageSupported || antigravity.UsageModel != "antigravity" {
		t.Fatalf("Antigravity metadata = %#v, want usage support", antigravity)
	}
	if !antigravity.Integrate.Supported || antigravity.Integrate.Command != "projmux agent integrate antigravity" {
		t.Fatalf("Antigravity metadata = %#v, want managed integration support", antigravity)
	}
	if !antigravity.HookDiagnostics.Supported || antigravity.HookDiagnostics.ID != "antigravity-hooks" || antigravity.HookDiagnostics.Name != "Antigravity hooks" || antigravity.HookProvider != "antigravity" {
		t.Fatalf("Antigravity hook metadata = %#v, want managed hook diagnostics support", antigravity)
	}
}

func providerIDs(providers []Metadata) []ID {
	out := make([]ID, 0, len(providers))
	for _, provider := range providers {
		out = append(out, provider.ID)
	}
	return out
}

// Grok is a process-host provider only: every other surface leaves it out.
func TestGrokIsProcessOnly(t *testing.T) {
	t.Parallel()

	grok, ok := Lookup("grok")
	if !ok || grok.DisplayName != "Grok" || grok.BinaryName != "grok" {
		t.Fatalf("Lookup(grok) = %#v, %t", grok, ok)
	}
	if grok.SettingsVisible || grok.PickerEligible || grok.UsageSupported || grok.CreateShortcut || grok.Integrate.Supported || grok.HookDiagnostics.Supported {
		t.Errorf("Grok opted into a surface it does not have: %#v", grok)
	}
	for _, provider := range All() {
		id := string(provider.ID)
		if !HasProcessHost(id) || IsACP(id) != (provider.ID == Antigravity || provider.ID == Grok) {
			t.Errorf("%s: process=%t acp=%t", id, HasProcessHost(id), IsACP(id))
		}
	}
	if HasProcessHost("") || IsACP("Grok") {
		t.Error("an unregistered spelling was accepted")
	}
}
