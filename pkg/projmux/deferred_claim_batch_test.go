package projmux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// sameClaimOutcome reports that two errors are the same outcome: both nil, or the
// same text and the same refusal code.
func sameClaimOutcome(a, b error) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	var ra, rb *Refusal
	okA, okB := errors.As(a, &ra), errors.As(b, &rb)
	if okA != okB || (okA && ra.Code != rb.Code) {
		return false
	}
	return a.Error() == b.Error()
}

// One batch call over K refs reads the Registry once and returns, for every
// ref, what K single ReadDeferredClaimState calls return, an Agent whose claim
// record is damaged and a ref that selects nothing included.
func TestReadDeferredClaimStatesEqualsSingleReads(t *testing.T) {
	ctx := context.Background()
	c, paths := graphFixtureClient(t, graphFixtureRegistry(t))
	snapshot, err := c.ReadRegistrySnapshot(ctx)
	if err != nil || len(snapshot.Agents) == 0 {
		t.Fatalf("fixture Agents: %d %v", len(snapshot.Agents), err)
	}
	var refs []string
	for _, agent := range snapshot.Agents {
		refs = append(refs, "uid:"+agent.Metadata.UID)
	}
	// A damaged claim record for the first Agent refuses only that Agent.
	damaged := runtime.DeferredClaimPath(store.PathFor(paths.StateDir), snapshot.Agents[0].Metadata.UID)
	if err := os.MkdirAll(filepath.Dir(damaged), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(damaged, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A ref that selects nothing, a ref that does not parse and a blank ref each
	// fail alone, between a duplicate of a good one.
	refs = append(refs, "uid:agent-missing", "uid:", " ", refs[len(refs)-1])

	counts := countSnapshotReads(t, nil)
	got, err := c.ReadDeferredClaimStates(ctx, DeferredClaimsRequest{Refs: refs})
	if err != nil {
		t.Fatal(err)
	}
	if counts.loads != 1 {
		t.Fatalf("batch of %d refs read the Registry %d times, want once", len(refs), counts.loads)
	}
	if len(got) != len(refs) {
		t.Fatalf("%d results for %d refs", len(got), len(refs))
	}
	var refused, missing int
	for i, ref := range refs {
		want, wantErr := c.ReadDeferredClaimState(ctx, DeferredClaimRequest{Ref: ref})
		if got[i].Ref != ref || got[i].State != want || !sameClaimOutcome(got[i].Err, wantErr) {
			t.Fatalf("%s: batch %+v, single %+v %v", ref, got[i], want, wantErr)
		}
		if got[i].Err != nil && got[i].State != (core.DeferredClaimState{}) {
			t.Fatalf("%s: error with a state: %+v", ref, got[i])
		}
		var refusal *Refusal
		switch {
		case errors.As(got[i].Err, &refusal) && refusal.Code == CodeProcessResumeRefused:
			refused++
		case got[i].Err != nil:
			missing++
		}
	}
	if refused == 0 || missing < 3 {
		t.Fatalf("fixture must cover a damaged claim, a missing Agent, a malformed and a blank ref: %d %d", refused, missing)
	}

	// A prepared handle reads no Registry at all and gives the same results.
	prepared, _ := mustPrepare(t, c, nil)
	counts.loads = 0
	again, err := c.ReadDeferredClaimStates(ctx, DeferredClaimsRequest{Refs: refs, Prepared: prepared})
	if err != nil || counts.loads != 0 {
		t.Fatalf("prepared batch: loads %d, %v", counts.loads, err)
	}
	for i := range got {
		if again[i].Ref != got[i].Ref || again[i].State != got[i].State || !sameClaimOutcome(again[i].Err, got[i].Err) {
			t.Fatalf("%s: prepared %+v, read %+v", refs[i], again[i], got[i])
		}
	}
}

// Call-level inputs refuse as the single read refuses them and read nothing.
// A bad ref is not one of them: it is that ref's own result.
func TestReadDeferredClaimStatesCallRefusals(t *testing.T) {
	ctx := context.Background()
	c, _ := graphFixtureClient(t, graphFixtureRegistry(t))
	other, _ := graphFixtureClient(t, graphFixtureRegistry(t))
	foreign, _ := mustPrepare(t, other, nil)
	counts := countSnapshotReads(t, nil)

	for name, test := range map[string]struct {
		request DeferredClaimsRequest
		code    Code
	}{
		"foreign snapshot": {DeferredClaimsRequest{Refs: []string{"uid:agent-a"}, Prepared: foreign}, CodePreparedSnapshotInvalid},
		"zero snapshot":    {DeferredClaimsRequest{Refs: []string{"uid:agent-a"}, Prepared: &PreparedRegistrySnapshot{}}, CodePreparedSnapshotInvalid},
	} {
		got, err := c.ReadDeferredClaimStates(ctx, test.request)
		var refusal *Refusal
		if got != nil || !errors.As(err, &refusal) || refusal.Code != test.code {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	if got, err := c.ReadDeferredClaimStates(ctx, DeferredClaimsRequest{}); err != nil || len(got) != 0 || got == nil {
		t.Errorf("no refs: %v %v", got, err)
	}
	if counts.loads != 0 {
		t.Errorf("refused or empty calls read the Registry %d times", counts.loads)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.ReadDeferredClaimStates(canceled, DeferredClaimsRequest{Refs: []string{"uid:agent-a"}}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
}
