package app

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/app/usagecmd"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/resourcegraph"
	"github.com/crevissepartners/projmux/internal/core/usage"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// A point appended through the SDK and the same point written by the CLI's
// agent.live.count recorder read the same, and share one history.
func TestAppendUsageHistorySDKCLIParity(t *testing.T) {
	graph := resourcegraph.Graph{Agents: []resourcegraph.AgentNode{{Agent: coremetadata.Agent{Spec: coremetadata.AgentSpec{Provider: "codex"}}, Status: resourcegraph.StatusLive}}}
	useHome := func() *projmux.Client {
		t.Helper()
		t.Setenv("HOME", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("XDG_STATE_HOME", "")
		t.Setenv(usagecmd.StateDirEnvVar, "")
		client, err := projmux.NewClient(projmux.Options{})
		if err != nil {
			t.Fatal(err)
		}
		return client
	}
	read := func(client *projmux.Client) (cli, sdk []core.UsageMetricPoint) {
		t.Helper()
		var out, stderr bytes.Buffer
		if err := usagecmd.New(nil).Run([]string{"--history", "--json"}, &out, &stderr); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(out.Bytes(), &cli); err != nil {
			t.Fatal(err)
		}
		sdk, err := client.GetUsageHistory(context.Background(), core.UsageHistoryFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if encodedJSON(t, cli) != encodedJSON(t, sdk) {
			t.Fatalf("readers differ: %+v %+v", cli, sdk)
		}
		return cli, sdk
	}
	point := func(from usage.MetricPoint) core.UsageMetricPoint { return core.UsageMetricPoint(from) }

	client := useHome()
	if err := appendLiveAgentHistory(graph); err != nil {
		t.Fatal(err)
	}
	fromCLI, _ := read(client)

	client = useHome()
	observed := liveAgentMetricPoints(graph, time.Now().UTC())
	if err := client.AppendUsageHistory(context.Background(), []core.UsageMetricPoint{point(observed[0])}); err != nil {
		t.Fatal(err)
	}
	fromSDK, _ := read(client)
	if len(fromCLI) != 1 || len(fromSDK) != 1 {
		t.Fatalf("points: cli %+v sdk %+v", fromCLI, fromSDK)
	}
	// The CLI recorder takes its own clock.
	written := fromSDK[0]
	fromCLI[0].ObservedAt, fromSDK[0].ObservedAt = time.Time{}, time.Time{}
	if encodedJSON(t, fromCLI) != encodedJSON(t, fromSDK) {
		t.Fatalf("written parity: cli %+v sdk %+v", fromCLI, fromSDK)
	}

	// The CLI recorder, on the history the SDK wrote, is rate limited by it.
	if err := appendLiveAgentHistory(graph); err != nil {
		t.Fatal(err)
	}
	again, _ := read(client)
	if len(again) != 1 || !again[0].ObservedAt.Equal(written.ObservedAt) {
		t.Fatalf("shared dedup: %+v, want %+v", again, written)
	}
}
