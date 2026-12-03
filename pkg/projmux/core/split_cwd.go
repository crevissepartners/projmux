package core

// SplitCWDSource names where a UI split's shell or Agent starts.
type SplitCWDSource string

const (
	// SplitCWDSourceProject starts in the owner Project root.
	SplitCWDSourceProject SplitCWDSource = "project"
	// SplitCWDSourcePane starts in the source Pane's directory while that
	// directory is inside the owner Project root.
	SplitCWDSourcePane SplitCWDSource = "pane"
)

// SplitCWDOrigin names the tier that decided a SplitCWDSource.
type SplitCWDOrigin string

const (
	// SplitCWDOriginFlag is the request's own From value.
	SplitCWDOriginFlag SplitCWDOrigin = "flag"
	// SplitCWDOriginProject is `[ai] split_cwd_from` in the Project root's
	// `.projmux/config.toml`.
	SplitCWDOriginProject SplitCWDOrigin = "project"
	// SplitCWDOriginGlobal is `[ai] split_cwd_from` in the global config.
	SplitCWDOriginGlobal SplitCWDOrigin = "global"
	// SplitCWDOriginDefault is the built-in fallback, project.
	SplitCWDOriginDefault SplitCWDOrigin = "default"
)

// SplitCWDSourceRequest names the inputs of one UI split start source. From is
// a per-call value; a blank or unknown one decides nothing. ProjectRoot is the
// owner Project root, absolute, or blank to read no Project config.
type SplitCWDSourceRequest struct {
	From        string
	ProjectRoot string
}

// SplitCWDResolution is a resolved UI split start source and the tier that
// decided it.
type SplitCWDResolution struct {
	Source SplitCWDSource
	Origin SplitCWDOrigin
}
