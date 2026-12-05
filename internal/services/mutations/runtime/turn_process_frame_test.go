package runtime

import (
	"sort"
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// The binding a not yet created Agent is measured with is at least as wide as
// the one the generators of a create make.
func TestWidestNewProcessBindingCoversGenerators(t *testing.T) {
	uid := func(kind metadata.Kind) string {
		value, err := metadata.NewUID(kind)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	generation, err := metadata.NewGeneration()
	if err != nil {
		t.Fatal(err)
	}
	operation, err := intmetadata.NewOperationID()
	if err != nil {
		t.Fatal(err)
	}
	made := metadata.ProcessBinding{HostInstanceID: operation, OperationID: operation, Generation: generation,
		ProjectUID: uid(metadata.KindProject), WindowUID: uid(metadata.KindWindow), AgentUID: uid(metadata.KindAgent), PaneUID: uid(metadata.KindPane)}
	widest := widestNewProcessBinding()
	for name, pair := range map[string][2]string{
		"host":       {widest.HostInstanceID, made.HostInstanceID},
		"operation":  {widest.OperationID, made.OperationID},
		"project":    {widest.ProjectUID, made.ProjectUID},
		"window":     {widest.WindowUID, made.WindowUID},
		"agent":      {widest.AgentUID, made.AgentUID},
		"pane":       {widest.PaneUID, made.PaneUID},
		"generation": {widest.Generation, made.Generation},
	} {
		if len(pair[0]) < len(pair[1]) || len(pair[1]) == 0 {
			t.Fatalf("%s: widest %d, generated %d", name, len(pair[0]), len(pair[1]))
		}
	}
	// A text the new-Agent judgement admits fits the first input of a made one.
	session := strings.Repeat("s", processhost.MaxClaudeSessionID)
	length := sort.Search(128<<10, func(n int) bool { return CheckNewProcessAgentTurnInput(strings.Repeat("a", n)) != nil }) - 1
	if length <= 0 {
		t.Fatalf("admitted length %d", length)
	}
	envelope := newProcessTurnEnvelope(made, session, "", processTurnAction("start"), processTurnOperationPlaceholder(), strings.Repeat("a", length))
	if err := processTurnFrameFits(envelope); err != nil {
		t.Fatal(err)
	}
}
