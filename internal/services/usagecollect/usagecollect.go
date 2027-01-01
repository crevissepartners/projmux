// Package usagecollect selects the provider adapters of one usage collection.
// It is shared by the CLI and the public SDK; each caller supplies the adapter
// constructors, so this package links no provider adapter.
package usagecollect

import (
	"fmt"

	"github.com/crevissepartners/projmux/internal/aiprovider"
	"github.com/crevissepartners/projmux/internal/core/usage"
)

// Registry registers the adapter of every model that names a usage-supported
// provider. models must be lower case and free of duplicates; the others are
// ignored. claude, codex and antigravity construct the caller's adapter of that provider and
// are only called for a provider in models.
func Registry(models []string, claude, codex, antigravity func() usage.Adapter) (*usage.Registry, error) {
	registry := usage.NewRegistry()
	for _, model := range models {
		provider, ok := aiprovider.Lookup(model)
		if !ok || !provider.UsageSupported || provider.UsageModel != model {
			continue
		}
		switch provider.ID {
		case aiprovider.Claude:
			if err := registry.Register(claude()); err != nil {
				return nil, fmt.Errorf("usage: register claude adapter: %w", err)
			}
		case aiprovider.Codex:
			if err := registry.Register(codex()); err != nil {
				return nil, fmt.Errorf("usage: register codex adapter: %w", err)
			}
		case aiprovider.Antigravity:
			if err := registry.Register(antigravity()); err != nil {
				return nil, fmt.Errorf("usage: register antigravity adapter: %w", err)
			}
		}
	}
	return registry, nil
}
