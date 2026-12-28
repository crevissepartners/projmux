package core

import "time"

type UsageWindow string
type SnapshotSource string
type SnapshotReason string

// UsageSnapshot preserves every saved account usage field.
type UsageSnapshot struct {
	Model  string      `json:"model"`
	Window UsageWindow `json:"window"`
	Bucket string      `json:"bucket,omitempty"`
	Tokens int64       `json:"tokens,omitempty"`
	Limit  int64       `json:"limit,omitempty"`
	Pct    float64     `json:"pct"`
	// ResetInSeconds preserves an upstream relative reset value independently
	// from ResetsAt. A pointer distinguishes an absent value from an explicit
	// zero without deriving one representation from the other.
	ResetInSeconds *int64    `json:"reset_in_seconds,omitempty"`
	ResetsAt       time.Time `json:"resets_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	// NamedQuota preserves the typed upstream identity and scope attached to
	// a named account-quota row. It is nil for canonical 5h/weekly rows and
	// for adapters whose opaque quota source does not expose this metadata.
	NamedQuota *NamedQuota `json:"named_quota,omitempty"`
	// Source is the bounded collector lane that produced this row. It is
	// optional so snapshots written before source-aware adapters remain valid.
	Source SnapshotSource `json:"source,omitempty"`
	// FallbackReason explains why a fresh fallback row was selected instead of
	// the preferred source. StaleReason explains why an older row was retained
	// as last-known-good. Both are closed, content-free values.
	FallbackReason SnapshotReason `json:"fallback_reason,omitempty"`
	StaleReason    SnapshotReason `json:"stale_reason,omitempty"`
	// RateLimit preserves native Codex bucket identity, label, slot, and
	// nullable cadence without changing the established Snapshot fields.
	RateLimit *RateLimitMetadata `json:"rate_limit,omitempty"`
}
type RateLimitMetadata struct {
	BucketKey      string  `json:"bucket_key,omitempty"`
	LimitID        *string `json:"limit_id"`
	Label          *string `json:"label"`
	Slot           string  `json:"slot"`
	CadenceMinutes *int64  `json:"cadence_minutes"`
}
type NamedQuota struct {
	Kind     string           `json:"kind"`
	Group    string           `json:"group"`
	Severity string           `json:"severity"`
	IsActive bool             `json:"is_active"`
	Scope    *NamedQuotaScope `json:"scope"`
}
type NamedQuotaScope struct {
	Model   *NamedQuotaModel `json:"model"`
	Surface *string          `json:"surface"`
}
type NamedQuotaModel struct {
	ID          *string `json:"id"`
	DisplayName string  `json:"display_name"`
}
type BackoffState struct {
	Until       time.Time `json:"until"`
	Consecutive int       `json:"consecutive"`
}
type UsageMetricPoint struct {
	Name       string     `json:"name"`
	Value      float64    `json:"value"`
	ObservedAt time.Time  `json:"observed_at"`
	Provider   string     `json:"provider,omitempty"`
	Window     string     `json:"window,omitempty"`
	Bucket     string     `json:"bucket,omitempty"`
	ResetsAt   *time.Time `json:"resets_at,omitempty"`
}

// UsageHistoryFilter matches the public history CLI filters. Empty fields mean
// all values; Now defaults to the wall clock and controls 30-day retention.
type UsageHistoryFilter struct {
	Provider, Window, Metric string
	Now                      time.Time
}

// UsageRefreshRequest selects how Client.RefreshUsage collects. Force ignores
// the collection throttle and clears active backoff, as --force does.
type UsageRefreshRequest struct {
	Force bool
}

// UsageDueRefresh is what Client.RefreshUsageIfDue did. Refreshed reports that
// a fresh native event batch was applied or an adapter past its floor was
// walked. Failures is empty exactly when the refresh had no error.
type UsageDueRefresh struct {
	Refreshed bool
	Failures  []UsageRefreshFailure
}

// UsageRefreshFailure is one closed failure of a refresh: the provider (a
// usage model, or "projmux" for its own state) and a reason token as the
// operations journal spells it; "refresh-failed" is any failure outside the
// providers that has no token of its own. It never carries error text.
type UsageRefreshFailure struct {
	Provider string
	Reason   string
}

// UsageHUDWindow is one account window the usage HUD can show for a provider.
// Key is the stable window key and Label its display text. DefaultVisibility
// is the built-in value used when nothing is saved.
type UsageHUDWindow struct {
	Window            UsageWindow
	Key               string
	Label             string
	DefaultVisibility StatusbarVisibility
}

// UsageHUDProvider is the HUD capability of one usage-supported provider: its
// ID, the usage Model name its snapshots carry, its display name and the
// windows it can show.
type UsageHUDProvider struct {
	ID          string
	Model       string
	DisplayName string
	Windows     []UsageHUDWindow
}

type UnsupportedUsageProvider struct{ Model, Label, Reason string }

// UsageCache is the stored state visible to the statusbar, scoped to enabled
// usage providers, excluding legacy conversation-context rows. CacheModTime
// is zero for a missing cache. This reader never collects provider usage.
type UsageCache struct {
	Snapshots    []UsageSnapshot
	LastCollect  map[string]time.Time
	Backoff      map[string]BackoffState
	Unsupported  []UnsupportedUsageProvider
	CacheModTime time.Time
}

// UsageDisplayRequest selects what the HUD rows of a usage display show.
type UsageDisplayRequest struct {
	// Visible answers whether the HUD shows a provider or one of its windows.
	// provider is a UsageHUDProvider ID. window "" asks about the whole
	// provider, and a provider answered false hides all of its windows; any
	// other window is a UsageHUDWindow Key. It is called once per provider and
	// window of UsageHUDProviders, on the calling goroutine.
	//
	// nil uses the visibility saved in Settings, as the status bar does.
	Visible func(provider, window string) bool
}

// UsageDisplayRow is one row of a usage display.
type UsageDisplayRow struct {
	Snapshot UsageSnapshot
	// WindowLabel is the window text the usage popup and `agent usage` show.
	// It is cut to at most 72 runes. Only the bucket and the metadata names in
	// it are escaped; an unknown Window value is kept as saved, so a caller
	// that draws the label escapes it for its own output. Snapshot keeps the
	// values as saved.
	WindowLabel string
	// Fallback classifies this snapshot's source: a Codex row read from the
	// fallback source. It is false for a stale row and for other providers. The
	// status bar marks the provider label, not each window.
	Fallback bool
}

// UsageDisplay is what the CLI's usage displays show from the saved state.
type UsageDisplay struct {
	// HUD is the status bar's windows in its order, before the bar leaves any
	// out for lack of width.
	HUD []UsageDisplayRow
	// Rows is the rows the usage popup lists, in its order. Visibility does not
	// filter them.
	Rows []UsageDisplayRow
	// Unsupported is the enabled providers without usage support. Label is the
	// name the popup shows.
	Unsupported []UnsupportedUsageProvider
	// LastSync is the popup's sync time: the latest collection, else the cache
	// file's modification time. It is zero when neither is known.
	LastSync time.Time
	// LastSyncSource is UsageSyncSourceLastCollect, UsageSyncSourceCacheMTime
	// or "" when LastSync is zero.
	LastSyncSource string
	// SyncStale reports that the popup dims LastSync as old at the time of this
	// read: more than one minute ago.
	SyncStale bool
	// CacheModTime is zero for a missing cache.
	CacheModTime time.Time
}

// The values of UsageDisplay.LastSyncSource.
const (
	UsageSyncSourceLastCollect = "last collect"
	UsageSyncSourceCacheMTime  = "cache mtime"
)
