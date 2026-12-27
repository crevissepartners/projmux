package config

import (
	"os"
	"testing"
)

func TestExperimentalClaudeIdleHelperIsOffUnlessOn(t *testing.T) {
	paths := DefaultPaths(t.TempDir(), "")
	path := paths.ExperimentalClaudeIdleHelperFile()
	if ExperimentalClaudeIdleHelperEnabled(path) {
		t.Fatal("enabled without a file")
	}
	if err := os.MkdirAll(paths.ConfigDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for content, want := range map[string]bool{"on\n": true, " ON ": true, "": false, "off\n": false, "true": false, "on off": false} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := ExperimentalClaudeIdleHelperEnabled(path); got != want {
			t.Errorf("%q enabled = %t, want %t", content, got, want)
		}
	}
}
