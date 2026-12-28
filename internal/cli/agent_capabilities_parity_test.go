package cli

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/aiprovider"
)

func TestAgentCapabilityCatalogRoutesMatchExecutableHelpGraph(t *testing.T) {
	t.Parallel()

	agent, ok := LookupRoute("agent")
	if !ok {
		t.Fatal("agent route missing")
	}
	var groups []string
	for _, child := range agent.Children {
		if child.Name != "capabilities" && child.Name != "models" && child.Name != "guidance" {
			groups = append(groups, child.Name)
		}
	}
	if want := aiprovider.AgentGroups(); !reflect.DeepEqual(groups, want) {
		t.Fatalf("agent help groups = %v, capability groups = %v", groups, want)
	}
	for _, action := range aiprovider.AgentActions() {
		if !action.Callable {
			if action.Route != "" {
				t.Errorf("future action %s has route %q", action.ID, action.Route)
			}
			continue
		}
		if _, ok := LookupCanonicalRoute(action.Route); !ok {
			t.Errorf("callable action %s points at absent route %q", action.ID, action.Route)
		}
	}
	for _, provider := range aiprovider.AgentProviders() {
		if slices.ContainsFunc(agent.Children, func(child Route) bool { return child.Name == string(provider) }) {
			t.Errorf("provider-specific public agent namespace %q exists", provider)
		}
	}
	for _, group := range []string{"message", "wait"} {
		if !slices.ContainsFunc(agent.Children, func(child Route) bool { return child.Name == group }) {
			t.Errorf("coordination agent %s is absent", group)
		}
	}
}

// The reply-only Claude mode and the qualification command that served only it
// are gone from every route and its help.
func TestCatalogNamesNoReplyOnlyClaudeMode(t *testing.T) {
	t.Parallel()
	if _, ok := LookupCanonicalRoute("agent message qualify"); ok {
		t.Error("agent message qualify is still a route")
	}
	for _, route := range CanonicalRoutes() {
		_, help, ok := Resolve(strings.Fields(route.Spelling))
		if !ok {
			t.Fatalf("%s does not resolve", route.Spelling)
		}
		text := strings.Join(append([]string{route.Spelling, route.Summary, help.Summary}, help.Usage...), "\n")
		for _, gone := range []string{"dialogue-reply-only", "reply-only", "message qualify"} {
			if strings.Contains(text, gone) {
				t.Errorf("%s still names %q", route.Spelling, gone)
			}
		}
	}
}

func TestAgentIntegrationAndUsageLeafHelpMatchesCapabilityCatalog(t *testing.T) {
	t.Parallel()

	_, integrate, ok := Resolve([]string{"agent", "integrate"})
	if !ok {
		t.Fatal("agent integrate route missing")
	}
	help := strings.Join(integrate.Usage, "\n")
	for _, target := range aiprovider.IntegrationTargets() {
		if !strings.Contains(help, target.ID) {
			t.Errorf("agent integrate help omits target %q: %s", target.ID, help)
		}
	}
	for _, mode := range []string{"--remove", "--dry-run"} {
		if !strings.Contains(help, mode) {
			t.Errorf("agent integrate help omits %s: %s", mode, help)
		}
	}
	_, usage, ok := Resolve([]string{"agent", "usage"})
	if !ok {
		t.Fatal("agent usage route missing")
	}
	usageHelp := strings.Join(usage.Usage, "\n")
	for _, target := range aiprovider.UsageTargets() {
		if !strings.Contains(usageHelp, target) {
			t.Errorf("agent usage help omits target %q: %s", target, usageHelp)
		}
	}
}
