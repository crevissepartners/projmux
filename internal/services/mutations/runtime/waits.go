package runtime

import "time"

// Waits shortens waits that a test in this module would otherwise sit out. It
// travels in a request Context under WaitsKey. A zero field, like a Context
// without Waits, keeps the product value; product code never sets one.
type Waits struct {
	// NativeCodex replaces nativeCodexTimeout while a fresh native create is
	// prepared.
	NativeCodex time.Duration
}

// WaitsKey is the Context key of a Waits value.
type WaitsKey struct{}
