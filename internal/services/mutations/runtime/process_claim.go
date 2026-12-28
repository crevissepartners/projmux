package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	localstate "github.com/crevissepartners/projmux/internal/state"
)

type DeferredClaimRecord struct {
	Version                   int
	Agent                     string
	Binding                   coremetadata.ProcessBinding
	Provider, Session, Thread string
	Process                   coremetadata.ProcessIdentity
	Nonce                     string
	// Inflight is persisted before the first provider frame. A replacement
	// claimant fails it as unknown rather than writing the frame twice.
	Inflight      string
	Detached      bool `json:",omitempty"`
	StopRequested bool `json:",omitempty"`
	// Parked marks the claim of an owner that went back to sleep after a wake
	// failed: what it then held does not wake it again, so a person's input may
	// go ahead of a held message.
	Parked bool `json:",omitempty"`
	// Visible says that Process was read in the outermost PID namespace. The
	// PID of any other claimant may name another process, or none, there, so not
	// finding it proves nothing. Claims of older versions leave it out.
	Visible bool `json:",omitempty"`
}

// Conversation is the provider's key for the claimed conversation: a Codex
// thread or a Claude session.
func (record DeferredClaimRecord) Conversation() string {
	if record.Provider == "codex" {
		return record.Thread
	}
	return record.Session
}

func DeferredClaimPath(registryPath, uid string) string {
	if registryPath == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(uid))
	return filepath.Join(filepath.Dir(filepath.Dir(registryPath)), "deferred-claims", fmt.Sprintf("%x.json", digest[:]))
}

func LockDeferredClaim(path string) (func(), error) {
	return LockDeferredClaimContext(context.Background(), path)
}
func LockDeferredClaimContext(ctx context.Context, path string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if path == "" {
		return func() {}, nil
	}
	if err := localstate.EnsurePrivateDir(filepath.Dir(path)); err != nil {
		return nil, deferredClaimFailure(path, err)
	}
	lock, err := localstate.AcquireFileLockContext(ctx, path+".lock", 2*time.Second, nil)
	if err != nil {
		if err == ctx.Err() {
			return nil, err
		}
		return nil, deferredClaimFailure(path, err)
	}
	// Closing releases flock. Never unlink its persistent inode.
	return func() { _ = lock.Close() }, nil
}

// deferredClaimFailure marks a failure to lock or read the claim at path with
// the state directory that its text can name.
func deferredClaimFailure(path string, err error) error {
	return &localstate.FileError{Dir: filepath.Dir(filepath.Dir(path)), Cause: err}
}

func ReadDeferredClaim(path string) (DeferredClaimRecord, error) {
	var record DeferredClaimRecord
	if path == "" {
		return record, nil
	}
	file, err := os.Open(path) // #nosec G304 -- private state path derived from Agent digest.
	if errors.Is(err, os.ErrNotExist) {
		return record, nil
	}
	if err != nil {
		return record, deferredClaimFailure(path, err)
	}
	data, err := io.ReadAll(io.LimitReader(file, 8193))
	err = errors.Join(err, file.Close())
	if err != nil {
		return record, deferredClaimFailure(path, err)
	}
	if len(data) > 8192 || json.Unmarshal(data, &record) != nil || record.Version != 1 || record.Nonce == "" || record.Agent == "" || !record.Process.Valid() {
		return record, fmt.Errorf("%s: %w: damaged deferred claim", "process-resume-refused", processhost.ErrResumeRefused)
	}
	return record, nil
}

func WriteDeferredClaim(path string, record DeferredClaimRecord) (err error) {
	defer func() { err = localstate.MarkFileError(filepath.Dir(filepath.Dir(path)), err) }()
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".claim-*")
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
	dir, err := os.Open(filepath.Dir(path)) // #nosec G304 -- private claim parent validated by EnsurePrivateDir.
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

// DeferredClaimWaiting is the conjunction of a recorded claim that names the
// Agent's provider, has no stop request and no selected input, is live and
// matches the Registry. live and match are the caller's DeferredClaimLive and
// DeferredClaimMatches results, so one observation answers every part.
func DeferredClaimWaiting(record DeferredClaimRecord, provider string, live, match bool) bool {
	return record.Nonce != "" && record.Provider == provider && !record.StopRequested && record.Inflight == "" && live && match
}

// deferredClaimantGone reports whether the claimant is proven to have ended. A
// claimant that merely cannot be confirmed, which DeferredClaimLive also calls
// not live, still protects its Agent.
func deferredClaimantGone(registryPath string, record DeferredClaimRecord, read ProcessIdentityReader) bool {
	return record.Nonce != "" && localipc.SeesAllProcesses() &&
		(record.Visible || visibleProcessOwnerIs(registryPath, record.Agent, record.Process)) &&
		ProcessIdentityAbsent(record.Process, read) && processGone(record.Process, read)
}

func DeferredClaimLive(record DeferredClaimRecord) bool {
	if record.Nonce == "" {
		return false
	}
	identity, _, err := localipc.Process(record.Process.PID)
	return err == nil && identity == record.Process
}
