package projmux

import (
	"context"
	"errors"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// claimResolverBuilds counts the Agent selectors a deferred claim read builds.
func claimResolverBuilds(t *testing.T) *int {
	t.Helper()
	builds := new(int)
	build := newClaimResolver
	newClaimResolver = func(reg metadata.Registry) *selector.Resolver {
		*builds++
		return build(reg)
	}
	t.Cleanup(func() { newClaimResolver = build })
	return builds
}

// The batch read builds its Agent selector (a Registry clone) once per call,
// whatever the number of refs, and not at all when no ref reaches selection.
func TestReadDeferredClaimStatesBuildsSelectorOncePerCall(t *testing.T) {
	ctx := context.Background()
	c, _ := graphFixtureClient(t, graphFixtureRegistry(t))
	snapshot, err := c.ReadRegistrySnapshot(ctx)
	if err != nil || len(snapshot.Agents) == 0 {
		t.Fatalf("fixture Agents: %d %v", len(snapshot.Agents), err)
	}
	good := "uid:" + snapshot.Agents[0].Metadata.UID
	prepared, _ := mustPrepare(t, c, nil)
	builds := claimResolverBuilds(t)

	many := []string{good, "uid:agent-missing", good, "uid:", " ", good, good, "uid:agent-missing"}
	for name, test := range map[string]struct {
		request DeferredClaimsRequest
		want    int
	}{
		"one ref":           {DeferredClaimsRequest{Refs: []string{good}}, 1},
		"many refs":         {DeferredClaimsRequest{Refs: many}, 1},
		"many prepared":     {DeferredClaimsRequest{Refs: many, Prepared: prepared}, 1},
		"only bad refs":     {DeferredClaimsRequest{Refs: []string{"uid:", " "}}, 0},
		"no refs":           {DeferredClaimsRequest{}, 0},
		"good after a bad":  {DeferredClaimsRequest{Refs: []string{"uid:", good, good}}, 1},
		"scoped many refs":  {DeferredClaimsRequest{Refs: many, Project: "uid:project-01"}, 1},
		"many missing refs": {DeferredClaimsRequest{Refs: []string{"uid:agent-a", "uid:agent-b", "uid:agent-c"}}, 1},
	} {
		*builds = 0
		if _, err := c.ReadDeferredClaimStates(ctx, test.request); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if *builds != test.want {
			t.Errorf("%s: built the selector %d times for %d refs, want %d", name, *builds, len(test.request.Refs), test.want)
		}
	}

	// One single read still builds one for its one ref.
	*builds = 0
	if _, err := c.ReadDeferredClaimState(ctx, DeferredClaimRequest{Ref: good}); err != nil || *builds != 1 {
		t.Errorf("single read built the selector %d times: %v", *builds, err)
	}
}

// A ref that does not parse sits between good refs and fails alone: the rows
// before and after it carry no error and equal the single reads.
func TestReadDeferredClaimStatesMalformedRefBetweenGoodRows(t *testing.T) {
	ctx := context.Background()
	c, _ := graphFixtureClient(t, graphFixtureRegistry(t))
	snapshot, err := c.ReadRegistrySnapshot(ctx)
	if err != nil || len(snapshot.Agents) == 0 {
		t.Fatalf("fixture Agents: %d %v", len(snapshot.Agents), err)
	}
	var refs []string
	for _, agent := range snapshot.Agents {
		refs = append(refs, "uid:"+agent.Metadata.UID)
	}
	refs = append(refs, "uid:", refs[0])
	malformed := len(refs) - 2

	got, err := c.ReadDeferredClaimStates(ctx, DeferredClaimsRequest{Refs: refs})
	if err != nil || len(got) != len(refs) {
		t.Fatalf("batch: %v %v", got, err)
	}
	for i, ref := range refs {
		want, wantErr := c.ReadDeferredClaimState(ctx, DeferredClaimRequest{Ref: ref})
		if got[i].Ref != ref || got[i].State != want || !sameClaimOutcome(got[i].Err, wantErr) {
			t.Fatalf("%s: batch %+v, single %+v %v", ref, got[i], want, wantErr)
		}
		if i == malformed {
			continue
		}
		if got[i].Err != nil || got[i].State.AgentUID == "" {
			t.Errorf("%s: a good ref beside a malformed one got %+v", ref, got[i])
		}
	}
	if got[malformed].Err == nil || got[malformed].State != (core.DeferredClaimState{}) {
		t.Errorf("malformed ref: %+v", got[malformed])
	}
}

// A uid: ref with no uid is refused by the single read as an invalid selector,
// with the field named, before the Registry is read.
func TestReadDeferredClaimStateRefusesMalformedUID(t *testing.T) {
	c, _ := graphFixtureClient(t, graphFixtureRegistry(t))
	counts := countSnapshotReads(t, nil)
	_, err := c.ReadDeferredClaimState(context.Background(), DeferredClaimRequest{Ref: "uid:"})
	var refusal *Refusal
	if !errors.As(err, &refusal) || refusal.Code != CodeSelectorInvalid {
		t.Fatalf("got %v, want a %s refusal", err, CodeSelectorInvalid)
	}
	const message = `parse selector: DeferredClaimRequest.Ref "uid:" requires a uid after "uid:"`
	if err.Error() != message {
		t.Errorf("message %q, want %q", err.Error(), message)
	}
	if counts.loads != 0 {
		t.Errorf("a refused ref read the Registry %d times", counts.loads)
	}
}
