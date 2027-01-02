package aiprovider

import (
	"sort"
	"strings"
)

type ID string

const (
	Claude      ID = "claude"
	Codex       ID = "codex"
	Antigravity ID = "antigravity"
	Grok        ID = "grok"
)

type Metadata struct {
	ID           ID
	DisplayName  string
	ShortName    string
	BinaryName   string
	UsageModel   string
	HookProvider string

	SettingsVisible bool
	PickerEligible  bool
	UsageSupported  bool
	// CreateShortcut opts this provider into a top-level `projmux create <id>`
	// shortcut. It is deliberately explicit: the CLI information architecture v2
	// contract forbids the public command surface from growing just because a
	// provider was discovered at runtime, so a new registry entry adds no CLI
	// node until this flag is set.
	CreateShortcut  bool
	Integrate       SupportMetadata
	HookDiagnostics SupportMetadata

	SettingsOrder int
	PickerOrder   int
}

type SupportMetadata struct {
	Supported bool
	ID        string
	Name      string
	Command   string
}

var registry = []Metadata{
	{
		ID:              Claude,
		DisplayName:     "Claude",
		ShortName:       "Claude",
		BinaryName:      "claude",
		UsageModel:      string(Claude),
		HookProvider:    string(Claude),
		SettingsVisible: true,
		PickerEligible:  true,
		UsageSupported:  true,
		CreateShortcut:  true,
		Integrate: SupportMetadata{
			Supported: true,
			Command:   IntegrationCommand(string(Claude)),
		},
		HookDiagnostics: SupportMetadata{
			Supported: true,
			ID:        "claude-hooks",
			Name:      "Claude Code hooks",
		},
		SettingsOrder: 10,
		PickerOrder:   20,
	},
	{
		ID:              Codex,
		DisplayName:     "Codex",
		ShortName:       "Codex",
		BinaryName:      "codex",
		UsageModel:      string(Codex),
		HookProvider:    string(Codex),
		SettingsVisible: true,
		PickerEligible:  true,
		UsageSupported:  true,
		CreateShortcut:  true,
		Integrate: SupportMetadata{
			Supported: true,
			Command:   IntegrationCommand(string(Codex)),
		},
		HookDiagnostics: SupportMetadata{
			Supported: true,
			ID:        "codex-hooks",
			Name:      "Codex hooks",
		},
		SettingsOrder: 20,
		PickerOrder:   10,
	},
	{
		ID:              Antigravity,
		DisplayName:     "Antigravity",
		ShortName:       "Antigravity",
		BinaryName:      "agy",
		UsageModel:      string(Antigravity),
		HookProvider:    string(Antigravity),
		SettingsVisible: true,
		PickerEligible:  true,
		UsageSupported:  true,
		CreateShortcut:  true,
		Integrate: SupportMetadata{
			Supported: true,
			Command:   IntegrationCommand(string(Antigravity)),
		},
		HookDiagnostics: SupportMetadata{
			Supported: true,
			ID:        "antigravity-hooks",
			Name:      "Antigravity hooks",
		},
		SettingsOrder: 30,
		PickerOrder:   30,
	},
	// Grok runs on the process host only: no tmux launch, hooks, usage or
	// settings row, so those surfaces keep their current providers.
	{
		ID:            Grok,
		DisplayName:   "Grok",
		ShortName:     "Grok",
		BinaryName:    "grok",
		SettingsOrder: 40,
		PickerOrder:   40,
	},
}

// IsACP reports whether the process host drives provider id over ACP.
func IsACP(id string) bool { return id == string(Antigravity) || id == string(Grok) }

// HasProcessHost reports whether provider id can run on the process host.
func HasProcessHost(id string) bool {
	return id == string(Claude) || id == string(Codex) || IsACP(id)
}

// CreateShortcuts returns the providers that own a `projmux create <id>`
// shortcut, in picker order.
//
// The shortcut is a spelling of `create agent --provider <id>`; it is not a
// resource kind, so the canonical route, the operations record, and the
// generated reference all keep using `create agent` plus the provider field.
func CreateShortcuts() []Metadata {
	out := filter(func(provider Metadata) bool {
		return provider.CreateShortcut
	})
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].PickerOrder < out[j].PickerOrder
	})
	return out
}

func All() []Metadata {
	return append([]Metadata(nil), registry...)
}

func Lookup(id string) (Metadata, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, provider := range registry {
		if string(provider.ID) == id {
			return provider, true
		}
	}
	return Metadata{}, false
}

func SettingsVisible() []Metadata {
	out := filter(func(provider Metadata) bool {
		return provider.SettingsVisible
	})
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].SettingsOrder < out[j].SettingsOrder
	})
	return out
}

func PickerEligible() []Metadata {
	out := filter(func(provider Metadata) bool {
		return provider.PickerEligible
	})
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].PickerOrder < out[j].PickerOrder
	})
	return out
}

func UsageSupported() []Metadata {
	out := filter(func(provider Metadata) bool {
		return provider.UsageSupported && strings.TrimSpace(provider.UsageModel) != ""
	})
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].SettingsOrder < out[j].SettingsOrder
	})
	return out
}

func HookDiagnosticSupported() []Metadata {
	out := filter(func(provider Metadata) bool {
		return provider.HookDiagnostics.Supported
	})
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].SettingsOrder < out[j].SettingsOrder
	})
	return out
}

func filter(keep func(Metadata) bool) []Metadata {
	out := []Metadata{}
	for _, provider := range registry {
		if keep(provider) {
			out = append(out, provider)
		}
	}
	return out
}
