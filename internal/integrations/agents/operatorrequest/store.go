// Package operatorrequest is the durable store of operator message requests.
//
// A request holds one operator message that has not been sent. Nothing is sent
// when a request is stored; a person approves it from an approving client (a
// browser session is one example), and only then does the approval path send
// it, once. Every transition is decided under one exclusive file lock, and a
// request that reached delivering never leaves it for anything but delivered
// or failed, so a message is never sent twice for one approval.
package operatorrequest

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	localstate "github.com/crevissepartners/projmux/internal/state"
	"golang.org/x/sys/unix"
)

// State is the lifecycle position of one request.
type State string

const (
	// StatePending waits for an approval.
	StatePending State = "pending"
	// StateDelivering is the claimed approval: the send is in progress or was
	// cut short. It is never claimed again.
	StateDelivering State = "delivering"
	// StateDelivered is a send that returned no error; the receipt says more.
	StateDelivered State = "delivered"
	// StateFailed is a send that returned an error; it is never resent.
	StateFailed State = "failed"
	// StateExpired is a request whose deadline passed before any approval.
	StateExpired State = "expired"
)

// Terminal reports whether the state can no longer change.
func (s State) Terminal() bool {
	return s == StateDelivered || s == StateFailed || s == StateExpired
}

const (
	storeVersion = 1
	dirName      = "operator-requests"
	fileName     = "requests.json"
	// MaxRecords bounds the file; creating beyond it is refused.
	MaxRecords = 256
	// MaxPending bounds the requests that wait for an approval.
	MaxPending = 32
	// MaxPayloadBytes bounds one request body.
	MaxPayloadBytes = 16 * 1024
	maxStoreBytes   = 8 << 20
	// retention is how long a terminal request stays readable.
	retention = 24 * time.Hour
	idPrefix  = "operator-request-"
	lockWait  = 2 * time.Second
	lockRetry = 20 * time.Millisecond
)

// Refusals. Each is a closed reason; none of them sends anything.
var (
	ErrNotFound     = errors.New("operator-request-not-found")
	ErrNotPending   = errors.New("operator-request-not-pending")
	ErrExpired      = errors.New("operator-request-expired")
	ErrBodyMismatch = errors.New("operator-request-body-mismatch")
	ErrUnavailable  = errors.New("operator-request-store-unavailable")
	ErrTooMany      = errors.New("operator-request-limit")
	// ErrRecordFailed is the end of an approval whose send ran but whose result
	// could not be recorded. The message may have been sent; it is not resent.
	ErrRecordFailed = errors.New("operator-request-record-failed")
)

// Requester records who asked, as evidence for the approver. It proves nothing.
type Requester struct {
	PID   int    `json:"pid"`
	Start string `json:"start,omitempty"`
	TTY   string `json:"tty,omitempty"`
}

// Record is one stored request.
type Record struct {
	ID         string          `json:"id"`
	Target     string          `json:"target"`
	Payload    string          `json:"payload"`
	BodySHA256 string          `json:"bodySHA256"`
	TTL        time.Duration   `json:"ttl"`
	CreatedAt  time.Time       `json:"createdAt"`
	ExpiresAt  time.Time       `json:"expiresAt"`
	Requester  Requester       `json:"requester"`
	State      State           `json:"state"`
	UpdatedAt  time.Time       `json:"updatedAt"`
	Receipt    json.RawMessage `json:"receipt,omitempty"`
	// ContentBytes is the rendered push size the receipt's action is judged by.
	ContentBytes int    `json:"contentBytes,omitempty"`
	Failure      string `json:"failure,omitempty"`
}

// BodyDigest is the SHA-256 hex of a request body, the value an approver
// passes back to prove which body it showed.
func BodyDigest(payload string) string {
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

type diskState struct {
	Version int      `json:"version"`
	Records []Record `json:"records"`
}

// Store is the file-backed request store.
type Store struct {
	path string
	now  func() time.Time
	// rand reads the bytes of a new ID. Nil uses crypto/rand.
	rand io.Reader

	// maxBytes bounds the file in both directions; zero is maxStoreBytes.
	maxBytes int
}

// NewStore returns the store under stateDir.
func NewStore(stateDir string) *Store {
	return NewStoreAt(filepath.Join(stateDir, dirName, fileName))
}

// NewStoreAt returns the store at one explicit file path.
func NewStoreAt(path string) *Store { return &Store{path: path, now: time.Now} }

// WithClock returns a copy that reads time from now.
func (s *Store) WithClock(now func() time.Time) *Store {
	c := *s
	c.now = now
	return &c
}

// WithRand returns a copy that draws ID bytes from r.
func (s *Store) WithRand(r io.Reader) *Store {
	c := *s
	c.rand = r
	return &c
}

func (s *Store) limit() int {
	if s.maxBytes > 0 {
		return s.maxBytes
	}
	return maxStoreBytes
}

// Path is the store file.
func (s *Store) Path() string { return s.path }

func (s *Store) clock() time.Time {
	if s.now == nil {
		return time.Now().UTC()
	}
	return s.now().UTC()
}

// NewRequest is the input of Create.
type NewRequest struct {
	Target    string
	Payload   string
	TTL       time.Duration
	Requester Requester
}

// Create stores one pending request and returns it.
func (s *Store) Create(req NewRequest) (Record, error) {
	if req.Target == "" || req.Payload == "" || len(req.Payload) > MaxPayloadBytes || req.TTL <= 0 {
		return Record{}, fmt.Errorf("%w: invalid request", ErrUnavailable)
	}
	var out Record
	err := s.update(func(state *diskState, now time.Time) (bool, error) {
		// The limits are judged on the view a reader sees: a pending request
		// past its deadline is expired, and an old end state is gone. Judging the
		// stored state instead would refuse every new request for good once the
		// file filled, since nothing else removes those records.
		state.Records = prune(state.Records, now)
		pending := 0
		for _, r := range state.Records {
			if r.State == StatePending {
				pending++
			}
		}
		if pending >= MaxPending {
			return false, ErrTooMany
		}
		if len(state.Records) >= MaxRecords && !dropOldestEnded(state) {
			return false, ErrTooMany
		}
		id, err := s.newID()
		if err != nil {
			return false, err
		}
		out = Record{ID: id, Target: req.Target, Payload: req.Payload, BodySHA256: BodyDigest(req.Payload),
			TTL: req.TTL, CreatedAt: now, ExpiresAt: now.Add(req.TTL), Requester: req.Requester,
			State: StatePending, UpdatedAt: now}
		state.Records = append(state.Records, out)
		return true, nil
	})
	return out, err
}

func (s *Store) newID() (string, error) {
	var raw [16]byte
	reader := s.rand
	if reader == nil {
		reader = rand.Reader
	}
	if _, err := io.ReadFull(reader, raw[:]); err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return idPrefix + hex.EncodeToString(raw[:]), nil
}

// Get returns one request as it is now: a pending request past its deadline
// reads as expired. Reading writes nothing.
func (s *Store) Get(id string) (Record, error) {
	state, err := s.read()
	if err != nil {
		return Record{}, err
	}
	now := s.clock()
	for _, r := range state.Records {
		if r.ID == id {
			return judged(r, now), nil
		}
	}
	return Record{}, ErrNotFound
}

// List returns every request as it is now, oldest first. Reading writes
// nothing.
func (s *Store) List() ([]Record, error) {
	state, err := s.read()
	if err != nil {
		return nil, err
	}
	now := s.clock()
	out := make([]Record, 0, len(state.Records))
	for _, r := range state.Records {
		out = append(out, judged(r, now))
	}
	return out, nil
}

// judged applies the deadline to a pending request.
func judged(r Record, now time.Time) Record {
	if r.State == StatePending && !now.Before(r.ExpiresAt) {
		r.State = StateExpired
	}
	return r
}

// Claim is the one approval step. Under the lock it requires a pending request
// before its deadline whose body digest equals bodySHA256, and moves it to
// delivering. Any other case sends nothing: an expired request is closed as
// expired, a body mismatch leaves the request pending.
func (s *Store) Claim(id, bodySHA256 string) (Record, error) {
	var out Record
	err := s.update(func(state *diskState, now time.Time) (bool, error) {
		r := find(state, id)
		if r == nil {
			return false, ErrNotFound
		}
		if r.State == StatePending && !now.Before(r.ExpiresAt) {
			r.State, r.UpdatedAt = StateExpired, r.ExpiresAt
			return true, ErrExpired
		}
		if r.State != StatePending {
			if r.State == StateExpired {
				return false, ErrExpired
			}
			return false, ErrNotPending
		}
		if bodySHA256 == "" || bodySHA256 != r.BodySHA256 || BodyDigest(r.Payload) != r.BodySHA256 {
			return false, ErrBodyMismatch
		}
		r.State, r.UpdatedAt = StateDelivering, now
		out = *r
		return true, nil
	})
	return out, err
}

// Finish records the end of a claimed send. It accepts only a delivering
// request, so a request cannot end twice.
func (s *Store) Finish(id string, state State, receipt json.RawMessage, contentBytes int, failure string) (Record, error) {
	if state != StateDelivered && state != StateFailed {
		return Record{}, fmt.Errorf("%w: finish state %q", ErrUnavailable, state)
	}
	var out Record
	err := s.update(func(disk *diskState, now time.Time) (bool, error) {
		r := find(disk, id)
		if r == nil {
			return false, ErrNotFound
		}
		if r.State != StateDelivering {
			return false, ErrNotPending
		}
		r.State, r.UpdatedAt, r.Receipt, r.ContentBytes, r.Failure = state, now, receipt, contentBytes, failure
		out = *r
		return true, nil
	})
	return out, err
}

func find(state *diskState, id string) *Record {
	for i := range state.Records {
		if state.Records[i].ID == id {
			return &state.Records[i]
		}
	}
	return nil
}

// update runs fn on the decoded file under the exclusive lock and writes the
// result when fn asks. fn may return an error together with write=true: the
// change is written and the error returned (a request closed as expired).
func (s *Store) update(fn func(*diskState, time.Time) (bool, error)) error {
	if s == nil || s.path == "" {
		return fmt.Errorf("%w: empty path", ErrUnavailable)
	}
	if err := localstate.EnsurePrivateDir(filepath.Dir(s.path)); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	lock, err := os.OpenFile(s.path+".flock", os.O_CREATE|os.O_RDWR, localstate.PrivateFileMode) // #nosec G304 -- private store sibling.
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer lock.Close()
	if err := flock(int(lock.Fd())); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer unix.Flock(int(lock.Fd()), unix.LOCK_UN) //nolint:errcheck -- releasing an owned advisory lock.
	state, err := s.load()
	if err != nil {
		return err
	}
	now := s.clock()
	write, fnErr := fn(&state, now)
	if write {
		state.Records = prune(state.Records, now)
		if err := s.store(state); err != nil {
			return err
		}
	}
	return fnErr
}

// flock waits a bounded time for the exclusive lock.
func flock(fd int) error {
	deadline := time.Now().Add(lockWait)
	for {
		err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB)
		if err == nil || !(errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN)) {
			return err
		}
		if time.Now().After(deadline) {
			return errors.New("timed out waiting for the request store lock")
		}
		time.Sleep(lockRetry)
	}
}

// prune drops terminal requests older than the retention. A pending request
// past its deadline is closed as expired first.
func prune(records []Record, now time.Time) []Record {
	out := records[:0]
	for _, r := range records {
		if r.State == StatePending && !now.Before(r.ExpiresAt) {
			r.State, r.UpdatedAt = StateExpired, r.ExpiresAt
		}
		// A delivering request is an approval that was claimed and never
		// recorded. After the retention nothing reads it, and a claim of its
		// ID would find nothing, so the send is still never repeated.
		if (r.State.Terminal() || r.State == StateDelivering) && now.Sub(r.UpdatedAt) > retention {
			continue
		}
		out = append(out, r)
	}
	return out
}

// dropOldestEnded removes the oldest request that reached an end state to make
// room, and reports whether it found one. A pending or delivering request is
// never dropped for room.
func dropOldestEnded(state *diskState) bool {
	oldest := -1
	for i, r := range state.Records {
		if r.State.Terminal() && (oldest < 0 || r.UpdatedAt.Before(state.Records[oldest].UpdatedAt)) {
			oldest = i
		}
	}
	if oldest < 0 {
		return false
	}
	state.Records = append(state.Records[:oldest], state.Records[oldest+1:]...)
	return true
}

func (s *Store) read() (diskState, error) {
	state, err := s.load()
	if err != nil {
		return diskState{}, err
	}
	return state, nil
}

func (s *Store) load() (diskState, error) {
	limit := s.limit()
	file, err := os.Open(s.path) // #nosec G304 -- explicit private store path.
	if errors.Is(err, os.ErrNotExist) {
		return diskState{Version: storeVersion}, nil
	}
	if err != nil {
		return diskState{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer file.Close()
	// Read one byte past the bound so an oversized file is refused without
	// reading all of it.
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return diskState{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if len(data) == 0 || len(data) > limit {
		return diskState{}, fmt.Errorf("%w: malformed store", ErrUnavailable)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var state diskState
	if decoder.Decode(&state) != nil || state.Version != storeVersion || len(state.Records) > MaxRecords {
		return diskState{}, fmt.Errorf("%w: malformed store", ErrUnavailable)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return diskState{}, fmt.Errorf("%w: malformed store", ErrUnavailable)
	}
	seen := make(map[string]bool, len(state.Records))
	for _, r := range state.Records {
		if r.ID == "" || seen[r.ID] || !validState(r.State) {
			return diskState{}, fmt.Errorf("%w: malformed store", ErrUnavailable)
		}
		seen[r.ID] = true
	}
	return state, nil
}

func validState(s State) bool {
	switch s {
	case StatePending, StateDelivering, StateDelivered, StateFailed, StateExpired:
		return true
	}
	return false
}

// store replaces the file atomically with mode 0600.
func (s *Store) store(state diskState) error {
	state.Version = storeVersion
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	// Refuse a file the reader would refuse, and keep the file that is there.
	if len(data) > s.limit() {
		return fmt.Errorf("%w: the request file would pass %d bytes", ErrTooMany, s.limit())
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".requests-*.tmp")
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	name := tmp.Name()
	fail := func(err error) error {
		_ = tmp.Close()
		_ = os.Remove(name)
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if err := tmp.Chmod(localstate.PrivateFileMode); err != nil {
		return fail(err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if err := os.Rename(name, s.path); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return nil
}
