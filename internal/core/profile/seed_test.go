package profile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func seedFixture(t *testing.T) (Store, string, string) {
	t.Helper()
	root := t.TempDir()
	configDir, stateDir := filepath.Join(root, "config"), filepath.Join(root, "state")
	return NewStore(configDir, stateDir), filepath.Join(configDir, DirName), filepath.Join(stateDir, "seeded")
}

func seed(t *testing.T, store Store, record string) string {
	t.Helper()
	path, err := store.SeedDefault(record, time.Unix(0, 0))
	if err != nil {
		t.Fatalf("SeedDefault() error = %v", err)
	}
	return path
}

func TestSeedDefaultCreatesOneNeutralValidProfile(t *testing.T) {
	store, dir, record := seedFixture(t)
	if got, want := seed(t, store, record), filepath.Join(dir, "Default.toml"); got != want {
		t.Fatalf("created %q, want %q", got, want)
	}
	entries, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name != SeedName || !entries[0].Valid {
		t.Fatalf("entries = %+v, want one valid %s", entries, SeedName)
	}
	_, spec, err := store.Resolve(SeedName)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Provider != "" || spec.Model != "" || spec.Effort != "" || spec.Instructions != "" || spec.Project != "" ||
		len(spec.Roles) != 0 || spec.Permissions.HasPermissions() {
		t.Fatalf("spec = %+v, want nothing set", spec)
	}
	info, err := os.Stat(filepath.Join(dir, "Default.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", info.Mode())
	}
}

func TestSeedDefaultDoesNotComeBackAfterDelete(t *testing.T) {
	store, _, record := seedFixture(t)
	seed(t, store, record)
	if err := store.Delete(SeedName); err != nil {
		t.Fatal(err)
	}
	if got := seed(t, store, record); got != "" {
		t.Fatalf("second seed created %q, want nothing", got)
	}
	// Without the record and any profile, it is a first install again.
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	if got := seed(t, store, record); got == "" {
		t.Fatal("seed without a record created nothing")
	}
}

func TestSeedDefaultLeavesExistingProfilesAlone(t *testing.T) {
	for _, name := range []string{"mine.toml", "Default.toml", "broken name.toml"} {
		t.Run(name, func(t *testing.T) {
			store, dir, record := seedFixture(t)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, name)
			if err := os.WriteFile(path, []byte("not a profile"), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := seed(t, store, record); got != "" {
				t.Fatalf("created %q beside %s", got, name)
			}
			if body, err := os.ReadFile(path); err != nil || string(body) != "not a profile" {
				t.Fatalf("%s = %q, %v; want it unchanged", name, body, err)
			}
			// The decision holds after the last profile is gone.
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if got := seed(t, store, record); got != "" {
				t.Fatalf("created %q after the user removed every profile", got)
			}
		})
	}
}

func TestSeedDefaultFailureLeavesNoRecord(t *testing.T) {
	store, dir, record := seedFixture(t)
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := store.SeedDefault(record, time.Unix(0, 0)); err == nil || got != "" {
		t.Fatalf("SeedDefault() = %q, %v; want an error", got, err)
	}
	if _, err := os.Lstat(record); !os.IsNotExist(err) {
		t.Fatalf("record after a failure: %v, want none", err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if got := seed(t, store, record); got == "" {
		t.Fatal("retry created nothing")
	}
}

// TestSeedDefaultDanglingDirectoryIsAFailure keeps a profiles symlink whose
// target is missing from counting as an existing profile.
func TestSeedDefaultDanglingDirectoryIsAFailure(t *testing.T) {
	store, dir, record := seedFixture(t)
	target := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, dir); err != nil {
		t.Fatal(err)
	}
	if got, err := store.SeedDefault(record, time.Unix(0, 0)); err == nil || got != "" {
		t.Fatalf("SeedDefault() = %q, %v; want an error", got, err)
	}
	if _, err := os.Lstat(record); !os.IsNotExist(err) {
		t.Fatalf("record after a failure: %v, want none", err)
	}
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := seed(t, store, record); got == "" {
		t.Fatal("retry after the target exists created nothing")
	}
}
