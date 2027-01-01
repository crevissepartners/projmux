package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	localstate "github.com/crevissepartners/projmux/internal/state"
)

// The submitter's side of the deferred first-input lane, shared by the CLI and
// the SDK. The claimant that takes the input stays with the command.

// DeferredUserDeadline bounds one first input from the moment it is recorded.
const DeferredUserDeadline = 30 * time.Second

// DeferredUserInputMaxBytes bounds the text of one first input.
const DeferredUserInputMaxBytes = 32768

// deferredStateMaxBytes bounds one private sidecar.
const deferredStateMaxBytes = 65536

const deferredUserPoll = 20 * time.Millisecond

// Admission refusals a caller can tell apart. Each leaves no first input
// recorded.
var (
	ErrDeferredInputTarget = DeferredRefused("user input target changed")
	ErrDeferredInputOwner  = DeferredRefused("user input OS owner differs")
	ErrDeferredInputBound  = DeferredRefused("first user input exceeds its bound")
	ErrDeferredStateBound  = DeferredRefused("deferred state exceeds its bound or has no store")
)

// DeferredUserInput is one user's first input. A user input is not a
// coordination envelope. This single private slot is fenced by operation,
// retired conversation, claimant birth and recipe digest. Terminal records
// retain only content-free evidence for the submitter. Session holds the
// claim's conversation key, which for Codex is the thread.
type DeferredUserInput struct {
	Version                                                      int
	Operation, Nonce, Session, Recipe, Phase, Text, Turn, Reason string
	Binding                                                      coremetadata.ProcessBinding
	Process                                                      coremetadata.ProcessIdentity
	Deadline                                                     time.Time
	Success, Unknown                                             bool
}

// Settle ends the input and drops its text.
func (input *DeferredUserInput) Settle(success, unknown bool, turn, reason string) {
	input.Phase, input.Text, input.Success, input.Unknown, input.Turn, input.Reason = "settled", "", success, unknown, turn, reason
}

// Matches reports whether the input was recorded for this claim and recipe.
func (input *DeferredUserInput) Matches(claim DeferredClaimRecord, recipe string) bool {
	return input.Nonce == claim.Nonce && input.Process == claim.Process && input.Binding == claim.Binding && input.Session == claim.Conversation() && input.Recipe == recipe
}

// ReadDeferredInput returns the Agent's input slot, or nil when there is none.
func ReadDeferredInput(registryPath, uid string) (*DeferredUserInput, error) {
	var input DeferredUserInput
	found, err := ReadDeferredState(DeferredStatePath(registryPath, "deferred-inputs", uid), &input)
	if err != nil || !found {
		return nil, err
	}
	if input.Version != 1 || input.Operation == "" || input.Nonce == "" || input.Binding.AgentUID != uid || input.Session == "" || !input.Process.Valid() || input.Deadline.IsZero() || (input.Phase != "pending" && input.Phase != "inflight" && input.Phase != "settled") {
		return nil, DeferredRefused("damaged deferred user input")
	}
	return &input, nil
}

// WriteDeferredInput replaces the input slot. The caller holds the claim guard.
func WriteDeferredInput(registryPath string, input *DeferredUserInput) error {
	return WriteDeferredState(DeferredStatePath(registryPath, "deferred-inputs", input.Binding.AgentUID), input)
}

// WriteDeferredState atomically replaces one bounded private sidecar.
func WriteDeferredState(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) > deferredStateMaxBytes || path == "" {
		return ErrDeferredStateBound
	}
	if err = localstate.EnsurePrivateDir(filepath.Dir(path)); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".deferred-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	err = errors.Join(err, file.Close())
	if err != nil {
		return err
	}
	if err = os.Rename(file.Name(), path); err != nil {
		return err
	}
	return SyncDeferredDirectory(path)
}

// SyncDeferredDirectory makes a sidecar rename or removal durable.
func SyncDeferredDirectory(path string) error {
	dir, err := os.Open(filepath.Dir(path)) // #nosec G304 -- private state parent.
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

// DeferredUserAdmission is what accepting one first input reads.
type DeferredUserAdmission struct {
	RegistryPath string
	Load         func() (coremetadata.Registry, error)
	Now          func() time.Time
	NewOperation func() (string, error)
	// HeldPeer refuses when a peer message already waits for this claim. The
	// caller owns the message store.
	HeldPeer func(DeferredClaimRecord) error
}

// Accept records the first input for the claim read under the claim guard,
// which the caller still holds.
func (a DeferredUserAdmission) Accept(uid, text string, claim DeferredClaimRecord) (*DeferredUserInput, error) {
	registry, err := a.Load()
	if err != nil {
		return nil, err
	}
	if ProcessResumeCandidateToken(registry, uid) != "" || !TakesDeferredInput(claim.Provider) || claim.Conversation() == "" || !DeferredClaimMatches(claim, registry, uid) {
		return nil, ErrDeferredInputTarget
	}
	caller, _, err := localipc.Process(os.Getpid())
	if err != nil {
		return nil, err
	}
	if caller.OwnerUID != claim.Process.OwnerUID {
		return nil, ErrDeferredInputOwner
	}
	if len(text) > DeferredUserInputMaxBytes {
		return nil, ErrDeferredInputBound
	}
	previous, err := ReadDeferredInput(a.RegistryPath, uid)
	if err != nil {
		return nil, err
	}
	if previous != nil && previous.Phase != "settled" {
		if previous.Deadline.After(a.Now()) {
			return nil, processhost.ErrBusy
		}
		previous.Settle(false, previous.Phase == "inflight", "", "deadline-expired")
		if err = WriteDeferredInput(a.RegistryPath, previous); err != nil {
			return nil, err
		}
	}
	if err = a.HeldPeer(claim); err != nil {
		return nil, err
	}
	launch, err := ReadDeferredLaunch(a.RegistryPath, uid)
	if err != nil {
		return nil, err
	}
	operation, err := a.NewOperation()
	if err != nil {
		return nil, err
	}
	input := &DeferredUserInput{Version: 1, Operation: operation, Nonce: claim.Nonce, Binding: claim.Binding, Session: claim.Conversation(), Recipe: DeferredLaunchDigest(launch), Process: claim.Process, Phase: "pending", Text: text, Deadline: a.Now().Add(DeferredUserDeadline)}
	if err = input.fitsUntilSubmitted(); err != nil {
		return nil, err
	}
	return input, WriteDeferredInput(a.RegistryPath, input)
}

// fitsUntilSubmitted refuses an input whose record would outgrow its bound
// before the claimant submits it: a relaunch can still move it to a launch with
// a digest, and taking it marks it inflight.
func (input *DeferredUserInput) fitsUntilSubmitted() error {
	grown := *input
	grown.Recipe, grown.Phase = strings.Repeat("0", hex.EncodedLen(sha256.Size)), "inflight"
	data, err := json.Marshal(grown)
	if err != nil {
		return err
	}
	if len(data) > deferredStateMaxBytes {
		return ErrDeferredStateBound
	}
	return nil
}

// AwaitDeferredInput polls until the recorded input settles. ended reports
// that ctx ended first; the input is then still unsettled as last read.
func AwaitDeferredInput(ctx context.Context, registryPath string, input *DeferredUserInput) (settled *DeferredUserInput, ended bool, err error) {
	ticker := time.NewTicker(deferredUserPoll)
	defer ticker.Stop()
	for {
		current, err := ReadDeferredInput(registryPath, input.Binding.AgentUID)
		if err != nil {
			return nil, false, err
		}
		if current == nil || current.Operation != input.Operation {
			return nil, false, DeferredRefused("deferred input acknowledgement changed; inspect Agent before retrying")
		}
		if current.Phase == "settled" {
			return current, false, nil
		}
		select {
		case <-ctx.Done():
			return nil, true, nil
		case <-ticker.C:
		}
	}
}

// CancelDeferredInput settles the caller's own unsettled input. An input the
// claimant already took is settled with an unknown outcome.
func CancelDeferredInput(registryPath string, want *DeferredUserInput, reason string) error {
	unlock, err := LockDeferredClaim(DeferredClaimPath(registryPath, want.Binding.AgentUID))
	if err != nil {
		return err
	}
	defer unlock()
	input, err := ReadDeferredInput(registryPath, want.Binding.AgentUID)
	if err != nil || input == nil || input.Operation != want.Operation || input.Phase == "settled" {
		return err
	}
	input.Settle(false, input.Phase == "inflight", "", reason)
	return WriteDeferredInput(registryPath, input)
}
