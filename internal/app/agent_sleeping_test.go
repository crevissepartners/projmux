package app

import (
	"bytes"
	"os"
	"strings"
	"testing"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
)

// Only a sleeping Agent's human rows change; every other state and every
// structured read is byte for byte what a command that reads no claim writes.
func TestGetAndDescribeShowASleepingAgent(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		claim    func(*deferredClaimRecord)
		noClaim  bool
		damaged  bool
		sleeping bool
	}{
		{name: "no claim", noClaim: true},
		{name: "sleeping", sleeping: true},
		{name: "waking", claim: func(r *deferredClaimRecord) { r.Inflight = "message-selected" }},
		{name: "dead claimant", claim: func(r *deferredClaimRecord) { r.Process.Start += "-other-birth" }},
		{name: "stop requested", claim: func(r *deferredClaimRecord) { r.StopRequested = true }},
		{name: "other binding", claim: func(r *deferredClaimRecord) { r.Binding.Generation = "replaced" }},
		{name: "damaged", damaged: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			f := newSleepingAgentFixture(t)
			switch {
			case test.damaged:
				if err := os.WriteFile(f.claimPath, []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			case !test.noClaim:
				f.writeClaim(t, test.claim)
			}
			load := f.resourceStore().load
			runtime := fixedRuntimeLookup(nil, nil)
			read := func(claims agentClaimLookup, verb string, args ...string) string {
				var stdout, stderr bytes.Buffer
				var err error
				args = append(args, "--project", "uid:"+f.project)
				switch verb {
				case "get":
					command := &getCommand{loadRegistry: load, runtime: runtime, claims: claims, now: fixedResourceClock}
					err = command.Run(append([]string{"agents"}, args...), &stdout, &stderr)
				default:
					command := &describeCommand{loadRegistry: load, runtime: runtime, claims: claims}
					err = command.Run(append([]string{"agent", "uid:" + f.agent}, args...), &stdout, &stderr)
				}
				if err != nil {
					t.Fatalf("%s %v: %v %s", verb, args, err, stderr.String())
				}
				return stdout.String()
			}
			claims := newAgentClaimLookup(func() (string, error) { return f.state, nil })
			for _, invocation := range []struct {
				verb  string
				args  []string
				human bool
			}{
				{verb: "get", human: true},
				{verb: "get", args: []string{"-o", "wide"}, human: true},
				{verb: "get", args: []string{"-o", "json"}},
				{verb: "describe", human: true},
				{verb: "describe", args: []string{"-o", "json"}},
			} {
				before := read(nil, invocation.verb, invocation.args...)
				after := read(claims, invocation.verb, invocation.args...)
				if !test.sleeping || !invocation.human {
					if after != before {
						t.Fatalf("%s %v changed:\n%s\n%s", invocation.verb, invocation.args, before, after)
					}
					continue
				}
				if strings.Contains(before, "sleeping") || !strings.Contains(after, "sleeping") {
					t.Fatalf("%s %v:\n%s\n%s", invocation.verb, invocation.args, before, after)
				}
				if invocation.verb == "describe" && !strings.Contains(after, string(coremetadata.PhaseOffline)) {
					t.Fatalf("describe lost the stored phase:\n%s", after)
				}
			}
		})
	}
}
