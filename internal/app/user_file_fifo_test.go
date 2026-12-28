package app

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/crevissepartners/projmux/internal/core/persona"
	"github.com/crevissepartners/projmux/internal/core/profile"
)

// TestProfileCommandsDoNotWaitOnAFIFOInPlaceOfAProfile: a FIFO is not a
// profile, so list shows the others and show reports not found, as for a
// directory of that name.
func TestProfileCommandsDoNotWaitOnAFIFOInPlaceOfAProfile(t *testing.T) {
	cmd, dir := newProfileTestCommand(t, profileTestContent)
	if _, _, err := runProfile(cmd, "set", "reviewer", "--file", "-"); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe.toml"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout string
	var err error
	within(t, "profile list", func() { stdout, _, err = runProfile(cmd, "list") })
	if err != nil {
		t.Fatal(err)
	}
	if rows := profileListRows(t, stdout); len(rows) != 1 || rows["reviewer"] == nil {
		t.Fatalf("profile list = %q, want only reviewer", stdout)
	}
	within(t, "profile show", func() { _, _, err = runProfile(cmd, "show", "pipe") })
	if profile.ReasonOf(err) != profile.ReasonNotFound {
		t.Fatalf("profile show = %v, want %s", err, profile.ReasonNotFound)
	}
}

// TestInstructionsCommandsDoNotWaitOnAFIFOInPlaceOfAFile is the instructions
// side of the same rule. A profile that names the FIFO is listed as invalid.
func TestInstructionsCommandsDoNotWaitOnAFIFOInPlaceOfAFile(t *testing.T) {
	profiles, profileDir := newProfileTestCommand(t, "instructions = \"pipe\"\n")
	cmd := newPersonaCommand("instructions", profiles.homeDir, profiles.lookupEnv, strings.NewReader(""), nil)
	if err := syscall.Mkfifo(filepath.Join(filepath.Dir(profileDir), "personas", "pipe.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout string
	var err error
	within(t, "instructions list", func() { stdout, _, err = runPersona(cmd, "list") })
	if err != nil || !strings.Contains(stdout, "reviewer") || strings.Contains(stdout, "pipe") {
		t.Fatalf("instructions list = %q, %v, want only reviewer", stdout, err)
	}
	within(t, "instructions show", func() { _, _, err = runPersona(cmd, "show", "pipe") })
	if persona.ReasonOf(err) != persona.ReasonNotFound || !strings.Contains(err.Error(), "is not a regular file at ") {
		t.Fatalf("instructions show = %v, want %s", err, persona.ReasonNotFound)
	}

	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profileDir, "piped.toml"), []byte("instructions = \"pipe\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	within(t, "profile list", func() { stdout, _, err = runProfile(profiles, "list") })
	if err != nil || profileListRows(t, stdout)["piped"] == nil || !strings.Contains(stdout, profile.ReasonInstructionsNotFound) {
		t.Fatalf("profile list = %q, %v, want piped invalid with %s", stdout, err, profile.ReasonInstructionsNotFound)
	}
}
