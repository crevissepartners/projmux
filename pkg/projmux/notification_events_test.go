package projmux

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/services/notifications"
)

// The state dir is too long to hold a socket, so the temp dir decides where the
// queue change sockets are. No file is written outside the temp root.
func TestNotificationEventsUseCapturedTempDir(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, strings.Repeat("s", 90))
	t.Setenv("TMPDIR", "/x")
	client, err := NewClient(Options{HomeDir: root, ConfigDir: filepath.Join(root, "cfg"), StateDir: state})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", "/y")
	captured := notifications.NewEventTransport(state, "/x", os.Getuid()).Dir
	later := notifications.NewEventTransport(state, "/y", os.Getuid()).Dir
	if captured == later {
		t.Fatalf("control: both temp dirs give %q", captured)
	}
	if got := client.notificationEvents().Dir; got != captured {
		t.Fatalf("events dir %q, want %q from the temp dir captured by NewClient", got, captured)
	}
}
