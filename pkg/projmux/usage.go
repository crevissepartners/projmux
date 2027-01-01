package projmux

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/usage"
	antigravityadapter "github.com/crevissepartners/projmux/internal/core/usage/adapters/antigravity"
	claudeadapter "github.com/crevissepartners/projmux/internal/core/usage/adapters/claude"
	codexadapter "github.com/crevissepartners/projmux/internal/core/usage/adapters/codex"
	"github.com/crevissepartners/projmux/internal/diagnostics"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
	savedusage "github.com/crevissepartners/projmux/internal/services/usage"
	"github.com/crevissepartners/projmux/internal/services/usagecollect"
	"github.com/crevissepartners/projmux/internal/version"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// GetUsage reads the statusbar's saved snapshot state, never a provider API.
// Existing private-permission repair remains; snapshot bytes and collection
// timestamps are never written. Results are independent deep copies.
func (c *Client) GetUsage(ctx context.Context) (core.UsageCache, error) {
	result, _, err := c.readUsageCache(ctx)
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

// readUsageCache is the saved state GetUsage and ReadUsageDisplay read, scoped
// to the enabled usage providers, with the paths the scope was read from.
func (c *Client) readUsageCache(ctx context.Context) (savedusage.Cache, config.Paths, error) {
	if err := ctx.Err(); err != nil {
		return savedusage.Cache{}, config.Paths{}, err
	}
	if c.pathsErr != nil {
		return savedusage.Cache{}, config.Paths{}, c.pathsErr
	}
	paths, err := c.instructions.Paths()
	if err != nil {
		return savedusage.Cache{}, config.Paths{}, err
	}
	models, unsupported := savedusage.ProviderScope(paths)
	store := usage.NewStore(c.usageDir)
	result, err := savedusage.Cached(ctx, store.LoadState, store.FilePath(), models, unsupported)
	if err != nil {
		return savedusage.Cache{}, config.Paths{}, err
	}
	return result, paths, nil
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
		registry, err := c.usageRegistry(models)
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

// RefreshUsageIfDue is the status line's periodic refresh without rendering,
// for a caller that refreshes on its own timer. Over the providers enabled for
// this Client it applies a fresh Codex native event batch a running watcher
// published, then collects every adapter past the status line's collection
// throttle, keeping active backoff. It starts neither a Codex daemon nor the
// watcher. A refresh that collected or failed is journaled in the operations
// journal below the captured StateDir, as the status line does; one Client
// journals each provider failure once.
//
// A provider, state lock or save failure is not an error: it is reported in
// Failures as closed tokens. Read the rows with GetUsage. An error means the
// refresh did not run, except that ctx canceled during the collection returns
// the result with its error.
func (c *Client) RefreshUsageIfDue(ctx context.Context) (core.UsageDueRefresh, error) {
	if err := ctx.Err(); err != nil {
		return core.UsageDueRefresh{}, err
	}
	if c.pathsErr != nil {
		return core.UsageDueRefresh{}, c.pathsErr
	}
	paths, err := c.instructions.Paths()
	if err != nil {
		return core.UsageDueRefresh{}, err
	}
	models, _ := savedusage.ProviderScope(paths)
	if len(models) == 0 {
		return core.UsageDueRefresh{}, nil
	}
	registry, err := c.usageRegistry(models)
	if err != nil {
		return core.UsageDueRefresh{}, err
	}
	nativeStateDir := ""
	if slices.Contains(models, codexadapter.Name) {
		nativeStateDir = c.usageDir
	}
	refresher := savedusage.StatusRefresher{
		Now: time.Now, HeartbeatFresh: savedusage.NativeWatcherHeartbeatFresh,
		BatchMaxAge: savedusage.NativeEventBatchMaxAge, Journal: c.usageJournal,
	}
	manager := usage.NewManager(registry, usage.NewStore(c.usageDir), time.Now)
	refreshed, snapshots, refreshErr := refresher.Background(ctx, manager, nativeStateDir, models)
	out := core.UsageDueRefresh{Refreshed: refreshed, Failures: usageRefreshFailures(refreshErr, snapshots)}
	return out, ctx.Err()
}

// usageRefreshFailures names a refresh error with the operations journal's
// tokens. The error text is dropped: it can name credential paths.
func usageRefreshFailures(refreshErr error, snapshots []usage.Snapshot) []core.UsageRefreshFailure {
	var failures []core.UsageRefreshFailure
	for _, outcome := range savedusage.CollectErrorOutcomes(refreshErr, snapshots) {
		failures = append(failures, core.UsageRefreshFailure{Provider: string(outcome.Provider), Reason: string(outcome.Failure)})
	}
	return failures
}

// usageRegistry holds the collection adapters of models on this Client's
// captured home and environment.
func (c *Client) usageRegistry(models []string) (*usage.Registry, error) {
	return usagecollect.Registry(models,
		func() usage.Adapter { return claudeadapter.NewForHome(c.discoveryHome) },
		func() usage.Adapter { return codexadapter.NewReadOnlyWithEnvironment(c.usageCodexEnvironment()) },
		func() usage.Adapter {
			return antigravityadapter.NewWithEnvironment(c.discoveryHome, c.agentEnvironment["PATH"])
		})
}

// newUsageJournal resolves one recorder on first use, so one Client journals a
// failure once and a healthy refresh never touches the journal.
func newUsageJournal(stateDir string) func() *diagnostics.UsageRecorder {
	return sync.OnceValue(func() *diagnostics.UsageRecorder {
		store := diagnostics.NewStore(filepath.Join(stateDir, diagnostics.LogDirName, diagnostics.LogFileName))
		return diagnostics.NewUsageRecorder(store, diagnostics.NewRunID(), version.String(), diagnostics.MuxBackend())
	})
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
