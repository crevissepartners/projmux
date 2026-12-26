package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAgentIdleSleepFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projmux", AgentIdleSleepFileName)
	if got, err := LoadAgentIdleSleepFile(path); err != nil || got != 30*time.Minute {
		t.Fatalf("unset = %v %v, want 30m", got, err)
	}
	for _, save := range []struct {
		after time.Duration
		text  string
	}{{45 * time.Minute, "45m\n"}, {0, "off\n"}, {90 * time.Second, "1m30s\n"}, {2 * time.Hour, "2h\n"}} {
		if err := SaveAgentIdleSleepFile(path, save.after); err != nil {
			t.Fatal(err)
		}
		content, err := os.ReadFile(path)
		if err != nil || string(content) != save.text {
			t.Fatalf("stored %q %v, want %q", content, err, save.text)
		}
		if got, err := LoadAgentIdleSleepFile(path); err != nil || got != save.after {
			t.Fatalf("read %v %v, want %v", got, err, save.after)
		}
	}
	for _, refused := range []time.Duration{-time.Minute, time.Second} {
		if err := SaveAgentIdleSleepFile(path, refused); err == nil {
			t.Fatalf("saved %v", refused)
		}
	}
	// A value nobody can read never puts an Agent to sleep.
	for _, stored := range []string{"", "soon", "10s", "-5m"} {
		if err := os.WriteFile(path, []byte(stored), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := LoadAgentIdleSleepFile(path); err != nil || got != 0 {
			t.Fatalf("stored %q = %v %v, want off", stored, got, err)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadAgentIdleSleepFile(path); err == nil || got != 0 {
		t.Fatalf("unreadable = %v %v, want off with its error", got, err)
	}
}
