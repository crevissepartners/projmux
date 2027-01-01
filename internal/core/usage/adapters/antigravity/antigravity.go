// Package antigravity implements the usage Adapter for the Antigravity CLI.
//
// `agy usage --json` (seen in agy 1.6.7) prints the account quota without
// starting a conversation. The part this adapter reads is:
//
//	{"command": {"data": {"groups": [{"buckets": [{
//	  "id": "gemini-weekly", "window": "weekly",
//	  "remaining_fraction": 0.75, "reset_time": "2030-01-08T00:00:00Z"
//	}]}]}}}
//
// Each weekly bucket becomes one weekly row whose Bucket is the upstream id.
// Buckets of any other window are not rows projmux shows and are skipped. A
// value that is missing or out of range is never replaced by a made-up one.
package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/crevissepartners/projmux/internal/core/usage"
)

// Name is the adapter's registered identifier.
const Name = "antigravity"

const (
	// throttle matches Claude's: each collection starts a process that asks
	// the account service, which takes a few seconds.
	throttle = 5 * time.Minute
	// commandTimeout bounds one agy run; a healthy one takes about four seconds.
	commandTimeout = 15 * time.Second
	// outputGrace bounds the wait for a pipe a killed agy's helper still holds.
	outputGrace = time.Second
	outputLimit = 1 << 20
)

// unreadError is a collection that learned nothing. It clears the saved rows,
// so an unreadable quota shows as absent and not as an old value. The message
// never carries agy's output.
type unreadError string

func (e unreadError) Error() string { return string(e) }

func (unreadError) Unwrap() error { return usage.ErrClearRows }

const (
	errNotInstalled = unreadError("agy is not installed")
	errTimeout      = unreadError("agy usage did not answer in time")
	errCommand      = unreadError("agy usage failed; agy may be signed out or too old")
	errAnswer       = unreadError("agy usage gave an answer that could not be read")
	errNoWeekly     = unreadError("agy usage reported no weekly limit")
)

// Adapter is the Antigravity implementation of usage.Adapter.
type Adapter struct {
	home    string
	path    string
	env     []string
	timeout time.Duration
}

// New returns an Adapter that runs agy from this process's PATH and
// environment. TMUX and projmux variables are left out, so nothing agy starts
// is taken for the calling Pane or Agent.
func New() *Adapter {
	home, _ := os.UserHomeDir()
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key == "TMUX" || key == "TMUX_PANE" || strings.HasPrefix(key, "PROJMUX_") || strings.HasPrefix(key, "__PROJMUX_") {
			continue
		}
		env = append(env, entry)
	}
	return &Adapter{home: home, path: os.Getenv("PATH"), env: env, timeout: commandTimeout}
}

// NewWithEnvironment returns an Adapter for a caller that does not read the
// process environment: agy is looked up in path and gets only HOME and PATH.
func NewWithEnvironment(home, path string) *Adapter {
	return &Adapter{home: home, path: path, env: []string{"HOME=" + home, "PATH=" + path}, timeout: commandTimeout}
}

// Name implements usage.Adapter.
func (a *Adapter) Name() string { return Name }

// ThrottleHint implements usage.ThrottleHinter.
func (a *Adapter) ThrottleHint() time.Duration { return throttle }

// Collect implements usage.Adapter.
func (a *Adapter) Collect(ctx context.Context) ([]usage.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	executable := findExecutable(a.path)
	if executable == "" {
		return nil, errNotInstalled
	}
	output, err := a.run(ctx, executable)
	if err != nil {
		return nil, err
	}
	return parse(output)
}

// findExecutable returns the first agy in the absolute directories of path.
func findExecutable(path string) string {
	for _, dir := range filepath.SplitList(path) {
		candidate := filepath.Join(dir, "agy")
		if !filepath.IsAbs(candidate) {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return candidate
		}
	}
	return ""
}

func (a *Adapter) run(ctx context.Context, executable string) ([]byte, error) {
	runCtx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, executable, "usage", "--json") // #nosec G204 -- executable is the agy found on PATH; the arguments are fixed.
	cmd.Dir = a.home
	cmd.Env = a.env
	output := &boundedBuffer{}
	cmd.Stdout = output
	// agy can start helpers, so its whole group is ended with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = outputGrace
	err := cmd.Run()
	switch {
	case err == nil || errors.Is(err, exec.ErrWaitDelay):
		if output.overflow {
			return nil, errAnswer
		}
		return output.data.Bytes(), nil
	case ctx.Err() != nil:
		// The caller gave up; that says nothing about the saved rows.
		return nil, ctx.Err()
	case runCtx.Err() != nil:
		return nil, errTimeout
	}
	return nil, errCommand
}

// boundedBuffer keeps at most outputLimit bytes and drains the rest.
type boundedBuffer struct {
	data     bytes.Buffer
	overflow bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > outputLimit {
		b.overflow = true
		return len(p), nil
	}
	return b.data.Write(p)
}

// answer keeps groups and buckets raw, so one that does not decode costs only
// itself.
type answer struct {
	Command struct {
		Data struct {
			Groups []json.RawMessage `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

type bucket struct {
	ID                string   `json:"id"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
}

func parse(output []byte) ([]usage.Snapshot, error) {
	var decoded answer
	if json.Unmarshal(output, &decoded) != nil {
		return nil, errAnswer
	}
	var (
		rows    []usage.Snapshot
		skipped []string
		index   int
	)
	seen := map[string]bool{}
	for i, raw := range decoded.Command.Data.Groups {
		var group struct {
			Buckets []json.RawMessage `json:"buckets"`
		}
		if json.Unmarshal(raw, &group) != nil {
			skipped = append(skipped, fmt.Sprintf("group %d: unreadable", i))
			continue
		}
		for _, raw := range group.Buckets {
			row, weekly, problem := readBucket(raw)
			if problem == "" && weekly && seen[row.Bucket] {
				problem = "repeated id"
			}
			if problem != "" {
				skipped = append(skipped, fmt.Sprintf("row %d: %s", index, problem))
			} else if weekly {
				seen[row.Bucket] = true
				rows = append(rows, row)
			}
			index++
		}
	}
	warning := usage.RowSkipWarning(skipped)
	if len(rows) > 0 {
		return rows, warning
	}
	if warning != nil {
		return nil, unreadError(warning.Error())
	}
	return nil, errNoWeekly
}

// readBucket decodes the window first: the other fields matter only for a
// weekly bucket.
func readBucket(raw json.RawMessage) (row usage.Snapshot, weekly bool, problem string) {
	var kind struct {
		Window string `json:"window"`
	}
	if json.Unmarshal(raw, &kind) != nil {
		return usage.Snapshot{}, false, "unreadable window"
	}
	if kind.Window != string(usage.WindowWeekly) {
		return usage.Snapshot{}, false, ""
	}
	var b bucket
	if json.Unmarshal(raw, &b) != nil {
		return usage.Snapshot{}, true, "unreadable fields"
	}
	row, problem = b.snapshot()
	return row, true, problem
}

// snapshot returns the bucket's row, or the field that keeps it from being one.
func (b bucket) snapshot() (usage.Snapshot, string) {
	if strings.TrimSpace(b.ID) == "" {
		return usage.Snapshot{}, "missing id"
	}
	if b.RemainingFraction == nil {
		return usage.Snapshot{}, "missing remaining_fraction"
	}
	remaining := *b.RemainingFraction
	if remaining < 0 || remaining > 1 {
		return usage.Snapshot{}, "invalid remaining_fraction"
	}
	if b.ResetTime == "" {
		return usage.Snapshot{}, "missing reset_time"
	}
	reset, err := time.Parse(time.RFC3339, b.ResetTime)
	if err != nil || reset.IsZero() {
		return usage.Snapshot{}, "invalid reset_time"
	}
	return usage.Snapshot{
		Model:  Name,
		Window: usage.WindowWeekly,
		Bucket: b.ID,
		// Rounding drops only the noise of the subtraction.
		Pct:      math.Round((1-remaining)*1e11) / 1e9,
		ResetsAt: reset.UTC(),
	}, ""
}
