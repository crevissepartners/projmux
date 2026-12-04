package runtime

import (
	"context"
	"time"
)

// Waits shortens waits that a test in this module would otherwise sit out. It
// travels in a request Context under WaitsKey. A zero field, like a Context
// without Waits, keeps the product value; product code never sets one.
type Waits struct {
	// ActivationStartup replaces AgentActivationStartupDeadline.
	ActivationStartup time.Duration
	// NativeCodex replaces nativeCodexTimeout while a fresh native create is
	// prepared.
	NativeCodex       time.Duration
}

// WaitsKey is the Context key of a Waits value.
type WaitsKey struct{}

func waitsFrom(ctx context.Context) Waits {
	waits, _ := ctx.Value(WaitsKey{}).(Waits)
	return waits
}

func nativeCodexWait(ctx context.Context) time.Duration {
	if wait := waitsFrom(ctx).NativeCodex; wait > 0 {
		return wait
	}
	return nativeCodexTimeout
}

// ActivationStartupWait is the startup deadline for a create requested with ctx.
func ActivationStartupWait(ctx context.Context) time.Duration {
	if wait := waitsFrom(ctx).ActivationStartup; wait > 0 {
		return wait
	}
	return AgentActivationStartupDeadline
}
