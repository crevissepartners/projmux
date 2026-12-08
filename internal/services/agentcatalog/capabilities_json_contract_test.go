package agentcatalog

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/crevissepartners/projmux/internal/aiprovider"
)

func TestCapabilityCatalogJSONRoundTrip(t *testing.T) {
	reg, agent := processControlFixture(t)
	for _, tc := range []struct {
		name string
		got  Capabilities
	}{
		{"static", Static(aiprovider.Codex)},
		{"exact", Exact(reg, agent, aiprovider.Codex)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.got)
			if err != nil {
				t.Fatal(err)
			}
			var decoded Capabilities
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatal(err)
			}
			again, err := json.Marshal(decoded)
			if err != nil || string(again) != string(data) || !reflect.DeepEqual(decoded, tc.got) {
				t.Fatalf("catalog changed on readback: %s → %s (%v)", data, again, err)
			}
		})
	}
}

func TestCapabilityJSONOptionalAvailability(t *testing.T) {
	const fixture = `{"provider":"codex","agent":{"uid":"agent-fixture","name":"worker","phase":"Running"},"runtimeEligibility":{"registryReady":true,"evidence":"registry","liveVerified":false,"reason":"ready","paneUID":"pane-fixture","paneRuntimeID":"%7","activationGeneration":"gen-fixture","routeIncarnation":"route-fixture","stateDomainID":"domain-fixture","endpointGenerationID":"endpoint-fixture","brokerRuntimeID":"broker-fixture","connectionEpoch":2,"bindingEpoch":3,"coordination":{"eligible":false,"evidence":"registry","reason":"not-ready","recovery":"inspect"}},"capabilities":[{"action":"approval.list","group":"approval","callable":true,"mode":"native","completionPrecision":"exact"},{"action":"approval.review","group":"approval","callable":true,"mode":"native","completionPrecision":"exact","available":false,"evidence":"registry","reason":"not-ready"}]}`
	var decoded Capabilities
	if err := json.Unmarshal([]byte(fixture), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Capabilities) != 2 || decoded.Capabilities[0].Available != nil ||
		decoded.Capabilities[1].Available == nil || *decoded.Capabilities[1].Available {
		t.Fatalf("omitted and false availability must remain distinct: %+v", decoded.Capabilities)
	}
	data, err := json.Marshal(decoded)
	if err != nil || string(data) != fixture {
		t.Fatalf("capability JSON changed: %s (%v)", data, err)
	}
}
