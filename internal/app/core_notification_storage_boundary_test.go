package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/core/notify"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// notificationBoundaryFixture is an SDK client and a CLI command on one real
// queue under a temporary home.
func notificationBoundaryFixture(t *testing.T) (*projmux.Client, *notifyCommand, *notify.Store) {
	t.Helper()
	root := t.TempDir()
	client, _, paths := settingsClient(t, root)
	store := notify.NewDefaultStore(paths)
	cmd := &notifyCommand{store: store, homeDir: func() (string, error) { return root, nil }, lookupEnv: func(string) string { return "" }}
	return client, cmd, store
}

// seedExpiredNotifications pushes two entries whose TTL ended long ago.
func seedExpiredNotifications(t *testing.T, store *notify.Store) {
	t.Helper()
	pushed := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	store.SetClock(func() time.Time { return pushed })
	for _, id := range []string{"first", "second"} {
		if _, _, err := store.Push(notify.PushInput{ID: id, Text: "saved " + id, Severity: notify.SeverityWarn, Source: notify.SourceAI,
			TTL: time.Second, Target: notify.Target{Session: "saved-session"}}); err != nil {
			t.Fatal(err)
		}
	}
}

// listNotificationsBothWays requires the SDK list and the CLI JSON list to be
// the same bytes and returns the SDK rows.
func listNotificationsBothWays(t *testing.T, client *projmux.Client, cmd *notifyCommand) []core.Notification {
	t.Helper()
	rows, err := client.ListNotifications(context.Background(), core.NotificationFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if err := cmd.runList([]string{"--json"}, &out, &stderr); err != nil || out.String() != encodedJSON(t, rows) {
		t.Fatalf("CLI list %v %q, SDK %q", err, out.String(), encodedJSON(t, rows))
	}
	return rows
}

func notificationIDs(rows []core.Notification) []string {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestNotificationListKeepsExpiredEntriesInCLIAndSDK(t *testing.T) {
	client, cmd, store := notificationBoundaryFixture(t)
	seedExpiredNotifications(t, store)
	before := readCoordinationContractFile(t, store.Path())
	rows := listNotificationsBothWays(t, client, cmd)
	seen := map[string]bool{}
	for _, row := range rows {
		if !row.ExpiresAt.Before(time.Now()) {
			t.Fatalf("fixture row has not expired: %+v", row)
		}
		seen[row.ID] = true
	}
	if len(rows) != 2 || !seen["first"] || !seen["second"] {
		t.Fatalf("rows = %+v", rows)
	}
	if !bytes.Equal(before, readCoordinationContractFile(t, store.Path())) {
		t.Fatal("listing removed or rewrote expired entries")
	}
}

func TestNotificationListFailsOnAnUnreadableQueue(t *testing.T) {
	for _, damage := range []string{"invalid-json", "directory"} {
		t.Run(damage, func(t *testing.T) {
			client, cmd, store := notificationBoundaryFixture(t)
			if err := os.MkdirAll(filepath.Dir(store.Path()), 0o700); err != nil {
				t.Fatal(err)
			}
			var err error
			if damage == "directory" {
				err = os.Mkdir(store.Path(), 0o700)
			} else {
				err = os.WriteFile(store.Path(), []byte("{"), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			rows, sdkErr := client.ListNotifications(context.Background(), core.NotificationFilter{})
			var out, stderr bytes.Buffer
			cliErr := cmd.runList([]string{"--json"}, &out, &stderr)
			if sdkErr == nil || cliErr == nil || sdkErr.Error() != cliErr.Error() || rows != nil || out.Len() != 0 ||
				!strings.Contains(sdkErr.Error(), "notify file") {
				t.Fatalf("rows=%+v SDK=%v CLI=%v stdout=%q", rows, sdkErr, cliErr, out.String())
			}
		})
	}
}

// A single acknowledgement, not acknowledge-all, on a queue that does not
// decode fails and leaves its bytes as they were.
func TestNotificationSingleAckLeavesAMalformedQueueUnchanged(t *testing.T) {
	client, cmd, store := notificationBoundaryFixture(t)
	seedExpiredNotifications(t, store)
	malformed := []byte("{")
	if err := os.WriteFile(store.Path(), malformed, 0o600); err != nil {
		t.Fatal(err)
	}
	n, sdkErr := client.AckNotifications(context.Background(), core.NotificationAck{ID: "second"})
	var out, stderr bytes.Buffer
	cliErr := cmd.runAck("notification ack", []string{"second"}, &out, &stderr)
	var refusal *projmux.Refusal
	if n != 0 || sdkErr == nil || cliErr == nil || sdkErr.Error() != cliErr.Error() || errors.As(sdkErr, &refusal) ||
		!strings.HasPrefix(sdkErr.Error(), "ack notification: decode notify file: ") || out.Len() != 0 {
		t.Fatalf("n=%d SDK=%v CLI=%v stdout=%q", n, sdkErr, cliErr, out.String())
	}
	if after := readCoordinationContractFile(t, store.Path()); !bytes.Equal(malformed, after) {
		t.Fatalf("failed ack changed the queue: %q", after)
	}
}

func TestNotificationSingleAckIsWhatTheNextReadShows(t *testing.T) {
	client, cmd, store := notificationBoundaryFixture(t)
	seedExpiredNotifications(t, store)
	rows := listNotificationsBothWays(t, client, cmd)
	if !slices.Equal(notificationIDs(rows), []string{"first", "second"}) {
		t.Fatalf("rows before ack = %+v", rows)
	}
	n, err := client.AckNotifications(context.Background(), core.NotificationAck{ID: "first"})
	if err != nil || n != 1 {
		t.Fatalf("ack = %d, %v", n, err)
	}
	rows = listNotificationsBothWays(t, client, cmd)
	if !slices.Equal(notificationIDs(rows), []string{"second"}) {
		t.Fatalf("rows after ack = %+v", rows)
	}
	before := readCoordinationContractFile(t, store.Path())
	n, err = client.AckNotifications(context.Background(), core.NotificationAck{ID: "first"})
	var refusal *projmux.Refusal
	if n != 0 || !errors.As(err, &refusal) || refusal.Code != projmux.CodeNotificationNotFound {
		t.Fatalf("repeated ack = %d, %v", n, err)
	}
	if !bytes.Equal(before, readCoordinationContractFile(t, store.Path())) {
		t.Fatal("refused ack changed the queue")
	}
	if rows = listNotificationsBothWays(t, client, cmd); !slices.Equal(notificationIDs(rows), []string{"second"}) {
		t.Fatalf("rows after refusal = %+v", rows)
	}
}
