package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// newNotificationEventsFixture isolates HOME and the XDG homes below root, so
// no live queue or subscriber is reachable. The CLI and the Client each resolve
// the default paths from that environment.
func newNotificationEventsFixture(t *testing.T, stateHome string) (config.Paths, *projmux.Client) {
	t.Helper()
	root := shortTempDomain(t)
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "c"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, stateHome))
	paths, err := config.DefaultPathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	client, err := projmux.NewClient(projmux.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return paths, client
}

func awaitNotificationChange(t *testing.T, changes <-chan struct{}) {
	t.Helper()
	select {
	case _, open := <-changes:
		if !open {
			t.Fatal("change channel closed before a signal")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no notification change signal")
	}
}

func TestSDKSubscribeNotificationChangesReceivesCLIPublish(t *testing.T) {
	_, client := newNotificationEventsFixture(t, "s")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changes, err := client.SubscribeNotificationChanges(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if err := newNotifyCommand(nil).Run([]string{"push", "--text", "hello", "--target", "sdk-events", "--id", "sdk-events"}, &stdout, &stderr); err != nil {
		t.Fatalf("CLI push: %v %s", err, stderr.String())
	}
	awaitNotificationChange(t, changes)
	entries, err := client.ListNotifications(ctx, core.NotificationFilter{})
	if err != nil || len(entries) != 1 || entries[0].ID != "sdk-events" {
		t.Fatalf("queue after signal: %v %v", entries, err)
	}
}

func TestSDKPublishNotificationChangeReachesCLISubscriber(t *testing.T) {
	_, client := newNotificationEventsFixture(t, "s")
	changes, cancel := newNotifyCommand(nil).subscribeNotifyQueueRefreshBestEffort(context.Background())
	defer cancel()
	if changes == nil {
		t.Fatal("CLI subscription failed")
	}
	if err := client.PublishNotificationChange(context.Background()); err != nil {
		t.Fatal(err)
	}
	awaitNotificationChange(t, changes)
}

func TestSDKNotificationChangeSocketEqualsCLI(t *testing.T) {
	paths, client := newNotificationEventsFixture(t, "s")
	dir := newNotifyQueueRefreshTransport(paths.StateDir).Dir
	if !strings.HasPrefix(dir, paths.StateDir+string(filepath.Separator)) {
		t.Fatalf("control: CLI dir %q is outside the state dir %q", dir, paths.StateDir)
	}
	sockets := func() []string {
		found, err := filepath.Glob(filepath.Join(dir, fmt.Sprintf("refresh-%d-*.sock", os.Getpid())))
		if err != nil {
			t.Fatal(err)
		}
		return found
	}

	canceled, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if changes, err := client.SubscribeNotificationChanges(canceled); changes != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("canceled subscribe: channel %v err %v", changes != nil, err)
	}
	if err := client.PublishNotificationChange(canceled); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled publish: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changes, err := client.SubscribeNotificationChanges(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := sockets()
	if len(found) != 1 {
		t.Fatalf("sockets in the CLI dir %s: %v", dir, found)
	}
	info, err := os.Lstat(found[0])
	if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode: %v %v", info, err)
	}
	cancel()
	deadline := time.After(5 * time.Second)
	for open := true; open; {
		select {
		case _, open = <-changes:
		case <-deadline:
			t.Fatal("change channel not closed after cancel")
		}
	}
	if left := sockets(); len(left) != 0 {
		t.Fatalf("sockets after cancel: %v", left)
	}
}

func TestSDKNotificationEventsRefusal(t *testing.T) {
	requireRefusal := func(t *testing.T, got, cli, cause error) {
		t.Helper()
		var refusal *projmux.Refusal
		if cli == nil {
			t.Fatal("control: the CLI transport did not fail")
		}
		if !errors.As(got, &refusal) || refusal.Code != projmux.CodeNotificationEventsUnavailable {
			t.Fatalf("SDK error %v, CLI error %v", got, cli)
		}
		if got.Error() != cli.Error() {
			t.Fatalf("SDK message %q, CLI %q", got.Error(), cli.Error())
		}
		if cause != nil && !errors.Is(got, cause) {
			t.Fatalf("cause of %v is not %v", got, cause)
		}
	}

	t.Run("subscribe", func(t *testing.T) {
		paths, client := newNotificationEventsFixture(t, "s")
		transport := newNotifyQueueRefreshTransport(paths.StateDir)
		if err := os.MkdirAll(paths.StateDir, 0o700); err != nil {
			t.Fatal(err)
		}
		// A regular file where the socket dir belongs.
		if err := os.WriteFile(transport.Dir, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		_, cliErr := transport.Subscribe(ctx)
		_, err := client.SubscribeNotificationChanges(ctx)
		requireRefusal(t, err, cliErr, syscall.ENOTDIR)
	})

	t.Run("publish", func(t *testing.T) {
		// Neither the state dir nor the temp dir fits a socket path, so the
		// transport uses the shared short root, which must pass the trust check.
		t.Setenv("TMPDIR", "/"+strings.Repeat("t", 90))
		paths, client := newNotificationEventsFixture(t, strings.Repeat("s", 80))
		transport := newNotifyQueueRefreshTransport(paths.StateDir)
		if strings.HasPrefix(transport.Dir, paths.StateDir) {
			t.Fatalf("control: dir %q is not shared", transport.Dir)
		}
		if err := os.Mkdir(transport.Dir, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(transport.Dir) })
		if err := os.Chmod(transport.Dir, 0o755); err != nil {
			t.Fatal(err)
		}
		requireRefusal(t, client.PublishNotificationChange(context.Background()), transport.Publish(), nil)
	})
}
