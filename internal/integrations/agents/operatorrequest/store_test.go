package operatorrequest

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

var storeEpoch = time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) read() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newTestStore(t *testing.T) (*Store, *fakeClock) {
	t.Helper()
	clock := &fakeClock{now: storeEpoch}
	return NewStore(t.TempDir()).WithClock(clock.read), clock
}

func create(t *testing.T, store *Store, payload string) Record {
	t.Helper()
	record, err := store.Create(NewRequest{Target: "agent-target", Payload: payload, TTL: 10 * time.Minute,
		Requester: Requester{PID: 41, Start: "linux:boot:7", TTY: "/dev/pts/3"}})
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func TestCreateStoresOnePendingRequestPrivately(t *testing.T) {
	t.Parallel()
	store, _ := newTestStore(t)
	record := create(t, store, "hello")
	if record.State != StatePending || record.BodySHA256 != BodyDigest("hello") || !record.ExpiresAt.Equal(storeEpoch.Add(10*time.Minute)) {
		t.Fatalf("record = %+v", record)
	}
	if record.Requester.PID != 41 || record.Target != "agent-target" {
		t.Fatalf("requester or target not kept: %+v", record)
	}
	info, err := os.Stat(store.Path())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("store file mode = %v err = %v, want 0600", info.Mode().Perm(), err)
	}
	dir, err := os.Stat(filepath.Dir(store.Path()))
	if err != nil || dir.Mode().Perm() != 0o700 {
		t.Fatalf("store dir mode = %v err = %v, want 0700", dir.Mode().Perm(), err)
	}
}

func TestUnapprovedRequestExpiresAndSendsNothing(t *testing.T) {
	t.Parallel()
	store, clock := newTestStore(t)
	record := create(t, store, "hello")
	clock.advance(10*time.Minute - time.Nanosecond)
	if got, err := store.Get(record.ID); err != nil || got.State != StatePending {
		t.Fatalf("before the deadline: %+v %v", got, err)
	}
	clock.advance(time.Nanosecond)
	if got, err := store.Get(record.ID); err != nil || got.State != StateExpired {
		t.Fatalf("at the deadline: %+v %v", got, err)
	}
	if _, err := store.Claim(record.ID, record.BodySHA256); !errors.Is(err, ErrExpired) {
		t.Fatalf("approval after expiry = %v, want ErrExpired", err)
	}
	if got, _ := store.Get(record.ID); got.State != StateExpired {
		t.Fatalf("state after a late approval = %s, want expired", got.State)
	}
	if _, err := store.Claim(record.ID, record.BodySHA256); !errors.Is(err, ErrExpired) {
		t.Fatalf("second late approval = %v, want ErrExpired", err)
	}
}

func TestClaimRefusesAChangedBodyAndKeepsTheRequestPending(t *testing.T) {
	t.Parallel()
	store, _ := newTestStore(t)
	record := create(t, store, "hello")
	for _, digest := range []string{"", BodyDigest("hello!"), "0000"} {
		if _, err := store.Claim(record.ID, digest); !errors.Is(err, ErrBodyMismatch) {
			t.Fatalf("Claim(%q) = %v, want ErrBodyMismatch", digest, err)
		}
	}
	if got, _ := store.Get(record.ID); got.State != StatePending {
		t.Fatalf("state after mismatches = %s, want pending", got.State)
	}
	// A body edited in the file after the digest was stored is refused too.
	data, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path(), bytes.Replace(data, []byte(`"payload":"hello"`), []byte(`"payload":"other"`), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Claim(record.ID, record.BodySHA256); !errors.Is(err, ErrBodyMismatch) {
		t.Fatalf("Claim of an edited body = %v, want ErrBodyMismatch", err)
	}
}

func TestSecondApprovalIsRefusedWhateverTheFirstBecame(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		finish State
	}{{"delivering", ""}, {"delivered", StateDelivered}, {"failed", StateFailed}} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store, _ := newTestStore(t)
			record := create(t, store, "hello")
			if _, err := store.Claim(record.ID, record.BodySHA256); err != nil {
				t.Fatal(err)
			}
			if test.finish != "" {
				if _, err := store.Finish(record.ID, test.finish, nil, 0, ""); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := store.Claim(record.ID, record.BodySHA256); !errors.Is(err, ErrNotPending) {
				t.Fatalf("second Claim = %v, want ErrNotPending", err)
			}
			want := test.finish
			if want == "" {
				want = StateDelivering
			}
			if got, _ := store.Get(record.ID); got.State != want {
				t.Fatalf("state = %s, want %s", got.State, want)
			}
		})
	}
}

func TestConcurrentApprovalsClaimOnce(t *testing.T) {
	t.Parallel()
	store, _ := newTestStore(t)
	record := create(t, store, "hello")
	const approvers = 8
	var wg sync.WaitGroup
	claimed := make(chan struct{}, approvers)
	for range approvers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := store.Claim(record.ID, record.BodySHA256); err == nil {
				claimed <- struct{}{}
			}
		}()
	}
	wg.Wait()
	if len(claimed) != 1 {
		t.Fatalf("%d approvals claimed one request, want 1", len(claimed))
	}
}

func TestFinishAcceptsOnlyAClaimedRequestOnce(t *testing.T) {
	t.Parallel()
	store, _ := newTestStore(t)
	record := create(t, store, "hello")
	if _, err := store.Finish(record.ID, StateDelivered, nil, 0, ""); !errors.Is(err, ErrNotPending) {
		t.Fatalf("Finish of a pending request = %v, want ErrNotPending", err)
	}
	if _, err := store.Claim(record.ID, record.BodySHA256); err != nil {
		t.Fatal(err)
	}
	receipt := json.RawMessage(`{"messageRef":"message-1"}`)
	done, err := store.Finish(record.ID, StateFailed, receipt, 12, "refused")
	if err != nil || done.State != StateFailed || string(done.Receipt) != string(receipt) || done.ContentBytes != 12 || done.Failure != "refused" {
		t.Fatalf("Finish = %+v %v", done, err)
	}
	if _, err := store.Finish(record.ID, StateDelivered, nil, 0, ""); !errors.Is(err, ErrNotPending) {
		t.Fatalf("second Finish = %v, want ErrNotPending", err)
	}
	if _, err := store.Finish(record.ID, StateExpired, nil, 0, ""); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Finish into expired = %v, want ErrUnavailable", err)
	}
}

func TestUnknownRequestIsNotFound(t *testing.T) {
	t.Parallel()
	store, _ := newTestStore(t)
	if _, err := store.Get("operator-request-none"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get = %v", err)
	}
	if _, err := store.Claim("operator-request-none", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Claim = %v", err)
	}
}

func TestUnreadableOrMalformedStoreRefusesApproval(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"not json":      "{",
		"empty":         "",
		"unknown field": `{"version":1,"records":[],"extra":1}`,
		"wrong version": `{"version":2,"records":[]}`,
		"trailing data": `{"version":1,"records":[]} {}`,
		"unknown state": `{"version":1,"records":[{"id":"a","state":"approved"}]}`,
		"duplicate id":  `{"version":1,"records":[{"id":"a","state":"pending"},{"id":"a","state":"pending"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store, _ := newTestStore(t)
			if err := os.MkdirAll(filepath.Dir(store.Path()), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(store.Path(), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := store.Claim("a", "x"); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("Claim = %v, want ErrUnavailable", err)
			}
			if _, err := store.List(); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("List = %v, want ErrUnavailable", err)
			}
		})
	}
	t.Run("directory is a file", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, dirName), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		store := NewStore(root)
		if _, err := store.Create(NewRequest{Target: "a", Payload: "b", TTL: time.Minute}); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("Create = %v, want ErrUnavailable", err)
		}
	})
}

func TestPendingLimitAndInvalidInputStoreNothing(t *testing.T) {
	t.Parallel()
	store, _ := newTestStore(t)
	for range MaxPending {
		create(t, store, "hello")
	}
	if _, err := store.Create(NewRequest{Target: "a", Payload: "b", TTL: time.Minute}); !errors.Is(err, ErrTooMany) {
		t.Fatalf("Create over the limit = %v, want ErrTooMany", err)
	}
	for name, req := range map[string]NewRequest{
		"no target":  {Payload: "b", TTL: time.Minute},
		"no payload": {Target: "a", TTL: time.Minute},
		"no ttl":     {Target: "a", Payload: "b"},
		"too big":    {Target: "a", Payload: string(make([]byte, MaxPayloadBytes+1)), TTL: time.Minute},
	} {
		if _, err := store.Create(req); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%s: Create = %v, want ErrUnavailable", name, err)
		}
	}
	if records, err := store.List(); err != nil || len(records) != MaxPending {
		t.Fatalf("List = %d records, %v; want %d", len(records), err, MaxPending)
	}
}

func TestTerminalRequestsAreDroppedAfterRetention(t *testing.T) {
	t.Parallel()
	store, clock := newTestStore(t)
	old := create(t, store, "old")
	clock.advance(retention + 11*time.Minute)
	create(t, store, "new")
	records, err := store.List()
	if err != nil || len(records) != 1 || records[0].ID == old.ID {
		t.Fatalf("records = %+v %v; the expired request past retention should be gone", records, err)
	}
}

func TestListJudgesDeadlineWithoutWriting(t *testing.T) {
	t.Parallel()
	store, clock := newTestStore(t)
	create(t, store, "hello")
	before, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	clock.advance(time.Hour)
	records, err := store.List()
	if err != nil || len(records) != 1 || records[0].State != StateExpired {
		t.Fatalf("List = %+v %v", records, err)
	}
	after, _ := os.ReadFile(store.Path())
	if !bytes.Equal(before, after) {
		t.Fatal("List wrote the store")
	}
}

func TestIDsComeFromTheInjectedSourceAndAreRefusedWhenItFails(t *testing.T) {
	t.Parallel()
	store, _ := newTestStore(t)
	short := store.WithRand(bytes.NewReader([]byte("short")))
	if _, err := short.Create(NewRequest{Target: "a", Payload: "b", TTL: time.Minute}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Create with a failing source = %v, want ErrUnavailable", err)
	}
	fixed := store.WithRand(bytes.NewReader(bytes.Repeat([]byte{0xab}, 16)))
	record, err := fixed.Create(NewRequest{Target: "a", Payload: "b", TTL: time.Minute})
	if err != nil || record.ID != idPrefix+"abababababababababababababababab" {
		t.Fatalf("record = %+v %v", record, err)
	}
}
