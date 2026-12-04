package projmux

import (
	"context"
	"encoding/json"
	"path/filepath"
	"time"

	"github.com/crevissepartners/projmux/internal/core/usage"
	claudeadapter "github.com/crevissepartners/projmux/internal/core/usage/adapters/claude"
	codexadapter "github.com/crevissepartners/projmux/internal/core/usage/adapters/codex"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	savedusage "github.com/crevissepartners/projmux/internal/services/usage"
	"github.com/crevissepartners/projmux/internal/services/usagecollect"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// GetUsage reads the statusbar's saved snapshot state, never a provider API.
// Existing private-permission repair remains; snapshot bytes and collection
// timestamps are never written. Results are independent deep copies.
func (c *Client) GetUsage(ctx context.Context) (core.UsageCache, error) {
	if err := ctx.Err(); err != nil {
		return core.UsageCache{}, err
	}
	if c.pathsErr != nil {
		return core.UsageCache{}, c.pathsErr
	}
	paths, err := c.instructions.Paths()
	if err != nil {
		return core.UsageCache{}, err
	}
	models, unsupported := savedusage.ProviderScope(paths)
	store := usage.NewStore(c.usageDir)
	result, err := savedusage.Cached(ctx, store.LoadState, store.FilePath(), models, unsupported)
	if err != nil {
		return core.UsageCache{}, err
	}
	out := core.UsageCache{CacheModTime: result.ModTime, LastCollect: result.State.LastCollect, Unsupported: make([]core.UnsupportedUsageProvider, len(result.Unsupported))}
	for i, v := range result.Unsupported {
		out.Unsupported[i] = core.UnsupportedUsageProvider(v)
	}
	if err := copyUsage(usage.SortedSnapshots(result.State.Snapshots), &out.Snapshots); err != nil {
		return core.UsageCache{}, err
	}
	if err := copyUsage(result.State.Backoff, &out.Backoff); err != nil {
		return core.UsageCache{}, err
	}
	return out, nil
}

// RefreshUsage collects account usage into the saved usage state and returns
// what GetUsage reads afterwards. It is the status line's collection: the
// providers enabled for this Client, the same snapshots, backoff and history
// rules, and no start of a Codex daemon. Without Force there is no collection
// throttle and active backoff is kept, as in `agent usage`; Force also clears
// backoff, as --force does.
//
// A provider, state lock or save failure is not an error, as the command only
// warns about it, and its text is dropped; read the returned StaleReason and
// Backoff. ctx canceled during the collection returns its error after what was
// already saved.
func (c *Client) RefreshUsage(ctx context.Context, request core.UsageRefreshRequest) (core.UsageCache, error) {
	if err := ctx.Err(); err != nil {
		return core.UsageCache{}, err
	}
	if c.pathsErr != nil {
		return core.UsageCache{}, c.pathsErr
	}
	paths, err := c.instructions.Paths()
	if err != nil {
		return core.UsageCache{}, err
	}
	if models, _ := savedusage.ProviderScope(paths); len(models) > 0 {
		registry, err := usagecollect.Registry(models,
			func() usage.Adapter { return claudeadapter.NewForHome(c.discoveryHome) },
			func() usage.Adapter { return codexadapter.NewReadOnlyWithEnvironment(c.usageCodexEnvironment()) })
		if err != nil {
			return core.UsageCache{}, err
		}
		manager := usage.NewManager(registry, usage.NewStore(c.usageDir), time.Now)
		// The collection error is dropped on purpose: it can name credential
		// paths, and the command succeeds despite it.
		if request.Force {
			_, _ = manager.ForceCollect(ctx)
		} else {
			_, _ = manager.Collect(ctx)
		}
	}
	return c.GetUsage(ctx)
}

// RefreshUsageIfDue is the status line's periodic refresh.
func (c *Client) RefreshUsageIfDue(ctx context.Context) (core.UsageDueRefresh, error) {
	return core.UsageDueRefresh{}, nil
}

// usageCodexEnvironment is the captured environment a usage collection gives
// its Codex subprocesses: PATH, CODEX_HOME and the captured home.
func (c *Client) usageCodexEnvironment() *codexappserver.ProxyEnvironment {
	environment := &codexappserver.ProxyEnvironment{HomeDir: c.discoveryHome, Values: map[string]string{"PATH": c.agentEnvironment["PATH"]}}
	if home := c.agentEnvironment["CODEX_HOME"]; home != "" {
		environment.Values["CODEX_HOME"] = home
	}
	for _, dir := range filepath.SplitList(c.agentEnvironment["PATH"]) {
		candidate := filepath.Join(dir, "codex")
		if filepath.IsAbs(candidate) && mutationruntime.IsExecutable(candidate) {
			environment.Executable = candidate
			break
		}
	}
	return environment
}

// AppendUsageHistory appends metric points to the history GetUsageHistory and
// `agent usage --history` read, under the history store's own lock, one-minute
// deduplication and 30-day retention. An empty batch does nothing. A point
// without a name or observation time, or with a non-finite value, refuses the
// whole batch.
func (c *Client) AppendUsageHistory(ctx context.Context, points []core.UsageMetricPoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.pathsErr != nil {
		return c.pathsErr
	}
	if len(points) == 0 {
		return nil
	}
	saved := make([]usage.MetricPoint, len(points))
	for i, point := range points {
		saved[i] = usage.MetricPoint(point)
	}
	return usage.NewStore(c.usageDir).AppendHistory(saved, time.Now().UTC())
}

// GetUsageHistory reads the same retained metric history as agent usage
// --history. It retains the existing reader's lock and permission repair;
// no metric observations, segments or collection metadata are added.
func (c *Client) GetUsageHistory(ctx context.Context, f core.UsageHistoryFilter) ([]core.UsageMetricPoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.pathsErr != nil {
		return nil, c.pathsErr
	}
	points, err := savedusage.History(ctx, c.usageDir, usage.HistoryFilter{Provider: f.Provider, Window: f.Window, Metric: f.Metric, Now: f.Now})
	if err != nil {
		return nil, err
	}
	var out []core.UsageMetricPoint
	if err := copyUsage(points, &out); err != nil {
		return nil, err
	}
	return out, nil
}
func copyUsage(source, target any) error {
	b, err := json.Marshal(source)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, target)
}

// defaultUsageDir resolves only captured state paths and the explicit SDK override.
func defaultUsageDir(stateDir, override string) string {
	if override != "" {
		return filepath.Clean(override)
	}
	return filepath.Join(stateDir, "usage")
}
