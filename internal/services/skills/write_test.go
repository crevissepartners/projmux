package skills

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/crevissepartners/projmux/internal/core/skill"
)

// writeFixture is newFixture with the home folder a create needs.
func writeFixture(t *testing.T) fixture {
	t.Helper()
	f := newFixture(t)
	if err := os.MkdirAll(f.at.Home, 0o700); err != nil {
		t.Fatal(err)
	}
	return f
}

// tree returns every entry under root with its mode and content or link target,
// so that "nothing changed" is one comparison.
func tree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(path string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := item.Info()
		if err != nil {
			return err
		}
		line := path + " " + info.Mode().String()
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			line += " -> " + target
		case info.Mode().IsRegular():
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			line += " " + string(content)
		}
		out = append(out, line)
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return out
}

func unchangedTree(t *testing.T, root string, before []string) {
	t.Helper()
	if after := tree(t, root); !slices.Equal(before, after) {
		t.Errorf("files changed:\nbefore %q\nafter  %q", before, after)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func mode(t *testing.T, path string) fs.FileMode {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode()
}

func claudeUser(name string) Ref {
	return Ref{Provider: ProviderClaude, Scope: ScopeUser, Name: name}
}

func digest(content string) string { return skill.Digest([]byte(content)) }

func TestCreateSkills(t *testing.T) {
	f := writeFixture(t)
	ctx := context.Background()
	for _, test := range []struct {
		ref  Ref
		path string
	}{
		{claudeUser("one"), filepath.Join(f.at.Home, ".claude", "skills", "one")},
		// A new Codex user skill goes to ~/.agents/skills, which is made.
		{Ref{Provider: ProviderCodex, Scope: ScopeUser, Name: "two"}, filepath.Join(f.at.Home, ".agents", "skills", "two")},
		{Ref{Provider: ProviderClaude, Scope: ScopeProject, Project: "sample", Name: "three"}, filepath.Join(f.project, ".claude", "skills", "three")},
		{Ref{Provider: ProviderCodex, Scope: ScopeProject, Project: "uid:" + f.projectUID, Name: "four"}, filepath.Join(f.project, ".agents", "skills", "four")},
	} {
		content := header(test.ref.Name)
		plan, err := f.service.Preview(ctx, test.ref, []byte(content), "")
		if err != nil {
			t.Fatalf("%+v: %v", test.ref, err)
		}
		if plan.Action != ActionCreate || plan.Path != test.path || plan.ResolvedPath != test.path || plan.Symlink || plan.ConfirmationRequired || plan.TargetConfirmationRequired || len(plan.Errors) != 0 || plan.Digest != digest(content) {
			t.Errorf("plan: %+v", plan)
		}
		if _, err := os.Lstat(test.path); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("preview created %s: %v", test.path, err)
		}
		result, err := f.service.Write(ctx, test.ref, []byte(content), WriteOptions{})
		if err != nil {
			t.Fatalf("%+v: %v", test.ref, err)
		}
		main := filepath.Join(test.path, skill.FileName)
		if result.Digest != digest(content) || result.Key != plan.Key || readFile(t, main) != content {
			t.Errorf("result: %+v", result)
		}
		if mode(t, main) != 0o644 || mode(t, test.path).Perm() != 0o755 || mode(t, filepath.Dir(test.path)).Perm() != 0o755 {
			t.Errorf("%s modes: %v %v %v", test.path, mode(t, main), mode(t, test.path), mode(t, filepath.Dir(test.path)))
		}
		detail, err := f.service.Read(ctx, test.ref)
		if err != nil || detail.Digest != result.Digest || len(detail.Files) != 0 {
			t.Errorf("read back: %+v %v", detail, err)
		}
		if _, err := f.service.Write(ctx, test.ref, []byte(content), WriteOptions{}); code(err) != CodeExists {
			t.Errorf("second create: %v", err)
		}
	}
}

func TestCreateRefusals(t *testing.T) {
	f := writeFixture(t)
	ctx := context.Background()
	add(t, filepath.Join(f.at.CodexHome, "skills"), "taken")
	write(t, filepath.Join(f.at.CodexHome, "skills", "folder", skill.FileName), header("by-header"))
	write(t, filepath.Join(f.at.Home, ".claude", "skills", "occupied", "note.md"), "x")
	before := tree(t, f.root)
	for _, test := range []struct {
		ref  Ref
		code string
		in   string
	}{
		{Ref{Provider: ProviderCodex, Scope: ScopeUser, Name: "taken"}, CodeExists, filepath.Join(f.at.CodexHome, "skills", "taken")},
		{Ref{Provider: ProviderCodex, Scope: ScopeUser, Name: "by-header"}, CodeExists, filepath.Join(f.at.CodexHome, "skills", "folder")},
		{Ref{Provider: ProviderCodex, Scope: ScopeCodexHome, Name: "fresh"}, CodeQueryInvalid, "scope user"},
		{Ref{Provider: ProviderClaude, Scope: ScopeCodexHome, Name: "fresh"}, CodeQueryInvalid, "codexHome"},
		{claudeUser("occupied"), CodeExists, "occupied"},
		{claudeUser("synced"), CodeNameReserved, "synced"},
		{claudeUser("Upper"), CodeNameInvalid, "projmux limit"},
		{claudeUser(strings.Repeat("a", skill.MaxNameLength+1)), CodeNameInvalid, "projmux limit"},
		{claudeUser(".."), CodeNameInvalid, ""},
		{claudeUser("a/b"), CodeNameInvalid, ""},
		{Ref{Provider: ProviderClaude, Scope: ScopeProject, Name: "fresh"}, CodeQueryInvalid, "Project"},
	} {
		_, previewErr := f.service.Preview(ctx, test.ref, []byte(header("x")), "")
		_, err := f.service.Write(ctx, test.ref, []byte(header("x")), WriteOptions{Confirm: true})
		for _, err := range []error{previewErr, err} {
			if code(err) != test.code || !strings.Contains(err.Error(), test.in) {
				t.Errorf("%+v: %v, want %s", test.ref, err, test.code)
			}
		}
	}
	for content, want := range map[string]string{
		strings.Repeat("a", skill.MaxFileSize+1): CodeTooLarge,
		"a\xff":                                  CodeFileNotText,
		"a\x00":                                  CodeFileNotText,
	} {
		if _, err := f.service.Write(ctx, claudeUser("fresh"), []byte(content), WriteOptions{}); code(err) != want {
			t.Errorf("%d bytes: %v, want %s", len(content), err, want)
		}
	}
	if _, err := f.service.Write(ctx, claudeUser("absent"), []byte("x\n"), WriteOptions{ExpectedDigest: digest("x")}); code(err) != CodeNotFound {
		t.Errorf("update of nothing: %v", err)
	}
	unchangedTree(t, f.root, before)
}

func TestUpdateKeepsModeAndAcceptsExistingNames(t *testing.T) {
	f := writeFixture(t)
	ctx := context.Background()
	for _, test := range []struct {
		name string
		mode fs.FileMode
	}{{"plain", 0o600}, {"shared", 0o664}, {"Not_A_Valid_Name", 0o755}} {
		folder := filepath.Join(f.at.Home, ".claude", "skills", test.name)
		main := filepath.Join(folder, skill.FileName)
		add(t, filepath.Dir(folder), test.name)
		if err := os.Chmod(main, test.mode); err != nil {
			t.Fatal(err)
		}
		next := header(test.name) + "more\n"
		result, err := f.service.Write(ctx, claudeUser(test.name), []byte(next), WriteOptions{ExpectedDigest: digest(header(test.name))})
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		if result.Action != ActionUpdate || readFile(t, main) != next || mode(t, main) != test.mode {
			t.Errorf("%s: %+v mode %v", test.name, result, mode(t, main))
		}
		items, err := os.ReadDir(folder)
		if err != nil || len(items) != 1 {
			t.Errorf("%s keeps a temporary file: %v %v", test.name, items, err)
		}
	}
}

// A change made after the digest was read, or between the checks and the
// replacement, refuses the write or deletion and keeps the newer bytes.
func TestChangedSinceReadIsRefused(t *testing.T) {
	ctx := context.Background()
	ref := claudeUser("mine")
	read, newer := header("mine"), "newer\n"
	for _, during := range []bool{false, true} {
		for _, change := range []string{"write", "delete"} {
			f := writeFixture(t)
			add(t, filepath.Join(f.at.Home, ".claude", "skills"), "mine")
			main := filepath.Join(f.at.Home, ".claude", "skills", "mine", skill.FileName)
			var before []string
			if during {
				ran := false
				f.service.beforeCommit = func() {
					ran = true
					write(t, main, newer)
				}
				t.Cleanup(func() {
					if !ran {
						t.Error("the check before the commit did not run")
					}
				})
			} else {
				write(t, main, newer)
				before = tree(t, filepath.Join(f.at.Home, ".claude"))
			}
			var err error
			if change == "write" {
				_, err = f.service.Write(ctx, ref, []byte("mine now\n"), WriteOptions{ExpectedDigest: digest(read)})
			} else {
				_, err = f.service.Delete(ctx, ref, digest(read), true)
			}
			if code(err) != CodeChanged {
				t.Errorf("%s during=%v: %v", change, during, err)
			}
			if got := readFile(t, main); got != newer {
				t.Errorf("%s during=%v: %q", change, during, got)
			}
			items, err := os.ReadDir(filepath.Dir(main))
			if err != nil || len(items) != 1 {
				t.Errorf("%s during=%v left %v %v", change, during, items, err)
			}
			if !during {
				unchangedTree(t, filepath.Join(f.at.Home, ".claude"), before)
			}
		}
	}
}

func TestReplacedFolderIsNotWritten(t *testing.T) {
	f := writeFixture(t)
	skills := filepath.Join(f.at.Home, ".claude", "skills")
	add(t, skills, "mine")
	aside := filepath.Join(f.root, "aside")
	f.service.beforeCommit = func() {
		if err := os.Rename(filepath.Join(skills, "mine"), aside); err != nil {
			t.Fatal(err)
		}
		add(t, skills, "mine")
	}
	_, err := f.service.Write(context.Background(), claudeUser("mine"), []byte("next\n"), WriteOptions{ExpectedDigest: digest(header("mine"))})
	if code(err) != CodeTargetOutsideRoot {
		t.Fatalf("write: %v", err)
	}
	for _, folder := range []string{aside, filepath.Join(skills, "mine")} {
		items, err := os.ReadDir(folder)
		if err != nil || len(items) != 1 || readFile(t, filepath.Join(folder, skill.FileName)) != header("mine") {
			t.Errorf("%s: %v %v", folder, items, err)
		}
	}
}

func TestCreateRaceIsRefused(t *testing.T) {
	f := writeFixture(t)
	main := filepath.Join(f.at.Home, ".claude", "skills", "mine", skill.FileName)
	// The hook runs after the last check, so only the publish itself can refuse.
	f.service.beforeCommit = func() { write(t, main, "theirs\n") }
	_, err := f.service.Write(context.Background(), claudeUser("mine"), []byte("ours\n"), WriteOptions{})
	if code(err) != CodeExists || !strings.Contains(err.Error(), "left in place") || readFile(t, main) != "theirs\n" {
		t.Fatalf("create: %v %q", err, readFile(t, main))
	}
	if items, err := os.ReadDir(filepath.Dir(main)); err != nil || len(items) != 1 {
		t.Errorf("left %v %v", items, err)
	}
}

// A link another writer puts at the entry is neither replaced nor followed.
func TestCreateDoesNotPublishOverALink(t *testing.T) {
	f := writeFixture(t)
	target := filepath.Join(f.other, "theirs.md")
	write(t, target, "theirs\n")
	main := filepath.Join(f.at.Home, ".claude", "skills", "mine", skill.FileName)
	f.service.beforeCommit = func() {
		if err := os.Symlink(target, main); err != nil {
			t.Fatal(err)
		}
	}
	_, err := f.service.Write(context.Background(), claudeUser("mine"), []byte("ours\n"), WriteOptions{})
	if code(err) != CodeExists || mode(t, main)&fs.ModeSymlink == 0 || readFile(t, target) != "theirs\n" {
		t.Fatalf("create: %v", err)
	}
}

// A failed create leaves what another writer put under a name it had made.
func TestFailedCreateKeepsReplacedEntries(t *testing.T) {
	f := writeFixture(t)
	skills := filepath.Join(f.at.Home, ".claude", "skills")
	mine := filepath.Join(skills, "mine")
	f.service.beforeCommit = func() {
		if err := os.Rename(mine, filepath.Join(f.root, "aside")); err != nil {
			t.Fatal(err)
		}
		write(t, mine, "theirs\n")
	}
	_, err := f.service.Write(context.Background(), claudeUser("mine"), []byte("ours\n"), WriteOptions{})
	if code(err) != CodeTargetOutsideRoot || !strings.Contains(err.Error(), fmt.Sprintf("%q was left in place", mine)) {
		t.Fatalf("create: %v", err)
	}
	if got := readFile(t, mine); got != "theirs\n" {
		t.Errorf("%q", got)
	}
}

// A failed create takes back the empty folders it made, parents included.
func TestFailedCreateRemovesItsOwnFolders(t *testing.T) {
	f := writeFixture(t)
	first, second := filepath.Join(f.other, "first"), filepath.Join(f.other, "second")
	for _, dir := range []string{first, second} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	dotClaude := filepath.Join(f.at.Home, ".claude")
	link(t, first, dotClaude)
	f.service.beforeCommit = func() {
		if err := os.Remove(dotClaude); err != nil {
			t.Fatal(err)
		}
		link(t, second, dotClaude)
	}
	confirm := filepath.Join(first, "skills", "mine")
	_, err := f.service.Write(context.Background(), claudeUser("mine"), []byte("ours\n"), WriteOptions{ConfirmTarget: confirm})
	if code(err) != CodeTargetOutsideRoot || strings.Contains(err.Error(), "left in place") {
		t.Fatalf("create: %v", err)
	}
	for _, dir := range []string{first, second} {
		if items, err := os.ReadDir(dir); err != nil || len(items) != 0 {
			t.Errorf("%s: %v %v", dir, items, err)
		}
	}
}

// The folder a change writes in decides, not only what a link points at.
func TestReadOnlyParentsRefuseChanges(t *testing.T) {
	f := writeFixture(t)
	ctx := context.Background()
	// The user location is itself a link into a read-only place.
	add(t, f.other, "mine")
	link(t, filepath.Join(f.other, "mine"), filepath.Join(f.at.CodexAdmin, "mine"))
	link(t, f.at.CodexAdmin, filepath.Join(f.at.Home, ".agents", "skills"))
	before := tree(t, f.root)
	ref := Ref{Provider: ProviderCodex, Scope: ScopeUser, Name: "mine"}
	if _, err := f.service.Delete(ctx, ref, digest(header("mine")), true); code(err) != CodeReadOnly {
		t.Errorf("unlink: %v", err)
	}
	ref.Name = "fresh"
	if _, err := f.service.Write(ctx, ref, []byte("x\n"), WriteOptions{Confirm: true, ConfirmTarget: filepath.Join(f.at.CodexAdmin, "fresh")}); code(err) != CodeReadOnly {
		t.Errorf("create: %v", err)
	}
	unchangedTree(t, f.root, before)

	// The location lies in a read-only place with no link on the way.
	// The service reads the fixture's own locations, so a copy is handed to it.
	moved := f.at
	moved.ClaudeManaged = moved.Home
	f.service.Locations = func() (Locations, error) { return moved, nil }
	// The read-only place does not exist yet: a create would make it.
	before = tree(t, f.root)
	if _, err := f.service.Write(ctx, claudeUser("fresh"), []byte("x\n"), WriteOptions{}); code(err) != CodeReadOnly {
		t.Errorf("create of a missing read-only place: %v", err)
	}
	unchangedTree(t, f.root, before)

	// So does a broken link that points where the create would go.
	linked := moved
	linked.ClaudeManaged = filepath.Join(f.root, "managed-link")
	link(t, filepath.Join(f.at.Home, ".claude"), filepath.Join(linked.ClaudeManaged, ".claude"))
	f.service.Locations = func() (Locations, error) { return linked, nil }
	before = tree(t, f.root)
	if _, err := f.service.Write(ctx, claudeUser("fresh"), []byte("x\n"), WriteOptions{}); code(err) != CodeReadOnly {
		t.Errorf("create of a linked read-only place: %v", err)
	}
	unchangedTree(t, f.root, before)

	// A ".." in the broken link applies after the link before it, not before.
	if err := os.Mkdir(filepath.Join(f.at.Home, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	link(t, filepath.Join(f.at.Home, "sub"), filepath.Join(f.root, "hop"))
	hopped := moved
	hopped.ClaudeManaged = filepath.Join(f.root, "managed-hop")
	link(t, f.root+"/hop/../.claude", filepath.Join(hopped.ClaudeManaged, ".claude"))
	if got, err := settled(filepath.Join(hopped.ClaudeManaged, ".claude")); err != nil || got != filepath.Join(f.at.Home, ".claude") {
		t.Errorf("settled: %q %v, want %q", got, err, filepath.Join(f.at.Home, ".claude"))
	}
	f.service.Locations = func() (Locations, error) { return hopped, nil }
	before = tree(t, f.root)
	if _, err := f.service.Preview(ctx, claudeUser("fresh"), []byte("x\n"), ""); code(err) != CodeReadOnly {
		t.Errorf("preview past a hop: %v", err)
	}
	if _, err := f.service.Write(ctx, claudeUser("fresh"), []byte("x\n"), WriteOptions{}); code(err) != CodeReadOnly {
		t.Errorf("create past a hop: %v", err)
	}
	unchangedTree(t, f.root, before)

	f.service.Locations = func() (Locations, error) { return moved, nil }
	if err := os.Mkdir(filepath.Join(f.at.Home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	before = tree(t, f.root)
	if _, err := f.service.Write(ctx, claudeUser("fresh"), []byte("x\n"), WriteOptions{}); code(err) != CodeReadOnly {
		t.Errorf("create without a link: %v", err)
	}
	unchangedTree(t, f.root, before)
}

// A read-only location that cannot be resolved refuses writes and deletions.
func TestUnresolvedReadOnlyLocationRefusesChanges(t *testing.T) {
	for name, tc := range map[string]struct {
		links   int
		tail    string
		refused bool
	}{
		"forty links":     {links: 40},
		"forty one links": {links: 41, refused: true},
		"unreadable name": {tail: strings.Repeat("x", 300), refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := writeFixture(t)
			ctx := context.Background()
			add(t, filepath.Join(f.at.Home, ".claude", "skills"), "mine")
			// A temporary folder may itself lie behind a link.
			base, err := filepath.EvalSymlinks(f.root)
			if err != nil {
				t.Fatal(err)
			}
			chain := filepath.Join(base, "chain")
			if err := os.MkdirAll(filepath.Join(chain, "end"), 0o700); err != nil {
				t.Fatal(err)
			}
			head := filepath.Join(chain, "end")
			for i := range tc.links {
				next := filepath.Join(chain, fmt.Sprintf("link%d", i))
				link(t, head, next)
				head = next
			}
			// Claude changes do not list the Codex places, which are still compared.
			at := f.at
			at.CodexAdmin = filepath.Join(head, tc.tail)
			f.service.Locations = func() (Locations, error) { return at, nil }
			if _, err := settled(at.CodexAdmin); (err != nil) != tc.refused {
				t.Errorf("settled: %v", err)
			}
			want := ""
			if tc.refused {
				want = CodeTargetOutsideRoot
			}
			before := tree(t, f.root)
			if _, err := f.service.Write(ctx, claudeUser("fresh"), []byte("x\n"), WriteOptions{}); code(err) != want || (tc.refused && !strings.Contains(err.Error(), "cannot be resolved")) {
				t.Errorf("create: %v", err)
			}
			if tc.refused {
				unchangedTree(t, f.root, before)
			}
			if _, err := f.service.Delete(ctx, claudeUser("mine"), digest(header("mine")), true); code(err) != want {
				t.Errorf("delete: %v", err)
			}
			if tc.refused {
				unchangedTree(t, f.root, before)
			}
		})
	}
}

// A new folder replaced after its mode was set takes no SKILL.md.
func TestCreatePublishesOnlyInTheFolderItMade(t *testing.T) {
	f := writeFixture(t)
	skills := filepath.Join(f.at.Home, ".claude", "skills")
	if err := os.MkdirAll(skills, 0o700); err != nil {
		t.Fatal(err)
	}
	folder, made := filepath.Join(skills, "mine"), filepath.Join(f.root, "made")
	f.service.beforeCommit = func() {
		if err := os.Rename(folder, made); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.service.Write(context.Background(), claudeUser("mine"), []byte("ours\n"), WriteOptions{}); code(err) != CodeTargetOutsideRoot {
		t.Errorf("create: %v", err)
	}
	for _, dir := range []string{folder, made} {
		if items, err := os.ReadDir(dir); err != nil || len(items) != 0 {
			t.Errorf("%s: %v %v", dir, items, err)
		}
	}
}

// A trash that is a link or not a folder takes nothing.
func TestDeleteRefusesAnUnusableTrash(t *testing.T) {
	for name, prepare := range map[string]func(t *testing.T, f fixture, trash string){
		"link": func(t *testing.T, f fixture, trash string) {
			if err := os.MkdirAll(f.other, 0o700); err != nil {
				t.Fatal(err)
			}
			link(t, f.other, trash)
		},
		"file": func(t *testing.T, _ fixture, trash string) { write(t, trash, "x\n") },
	} {
		t.Run(name, func(t *testing.T) {
			f := writeFixture(t)
			add(t, filepath.Join(f.at.Home, ".claude", "skills"), "mine")
			paths, err := f.service.RegistryPaths()
			if err != nil {
				t.Fatal(err)
			}
			prepare(t, f, filepath.Join(paths.StateDir, trashFolder))
			before := tree(t, f.root)
			if _, err := f.service.Delete(context.Background(), claudeUser("mine"), digest(header("mine")), true); code(err) != CodeTrashUnavailable {
				t.Errorf("delete: %v", err)
			}
			unchangedTree(t, f.root, before)
		})
	}
}

// A trash replaced after it was opened takes nothing, and the skill stays.
func TestDeleteRefusesAReplacedTrash(t *testing.T) {
	for name, replace := range map[string]func(t *testing.T, f fixture, trash string){
		"folder": func(t *testing.T, _ fixture, trash string) {
			if err := os.Mkdir(trash, 0o700); err != nil {
				t.Fatal(err)
			}
		},
		"link to the moved trash": func(t *testing.T, _ fixture, trash string) { link(t, trash+"-moved", trash) },
		"nothing":                 func(*testing.T, fixture, string) {},
	} {
		t.Run(name, func(t *testing.T) {
			f := writeFixture(t)
			skills := filepath.Join(f.at.Home, ".claude", "skills")
			add(t, skills, "mine")
			paths, err := f.service.RegistryPaths()
			if err != nil {
				t.Fatal(err)
			}
			trash := filepath.Join(paths.StateDir, trashFolder)
			before := tree(t, filepath.Join(skills, "mine"))
			f.service.beforeCommit = func() {
				if err := os.Rename(trash, trash+"-moved"); err != nil {
					t.Fatal(err)
				}
				replace(t, f, trash)
			}
			if _, err := f.service.Delete(context.Background(), claudeUser("mine"), digest(header("mine")), true); code(err) != CodeTrashUnavailable {
				t.Errorf("delete: %v", err)
			}
			unchangedTree(t, filepath.Join(skills, "mine"), before)
			if items, err := os.ReadDir(trash + "-moved"); err != nil || len(items) != 0 {
				t.Errorf("moved trash: %v %v", items, err)
			}
		})
	}
}

// What takes the name of a folder a create made keeps its mode.
func TestCreateSetsNoModeOnAReplacement(t *testing.T) {
	for name, replace := range map[string]func(t *testing.T, f fixture, path string){
		"file": func(t *testing.T, _ fixture, path string) { write(t, path, "theirs\n") },
		"folder": func(t *testing.T, _ fixture, path string) {
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		},
		"link": func(t *testing.T, f fixture, path string) { link(t, f.other, path) },
	} {
		t.Run(name, func(t *testing.T) {
			f := writeFixture(t)
			skills := filepath.Join(f.at.Home, ".claude", "skills")
			if err := os.MkdirAll(skills, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(f.other, 0o700); err != nil {
				t.Fatal(err)
			}
			folder := filepath.Join(skills, "mine")
			var taken fs.FileMode
			f.service.beforeMode = func(string) {
				// The made folder is moved aside, so its identity stays in use.
				if err := os.Rename(folder, filepath.Join(f.root, "made")); err != nil {
					t.Fatal(err)
				}
				replace(t, f, folder)
				info, err := os.Lstat(folder)
				if err != nil {
					t.Fatal(err)
				}
				taken = info.Mode()
			}
			if _, err := f.service.Write(context.Background(), claudeUser("mine"), []byte("ours\n"), WriteOptions{}); code(err) != CodeTargetOutsideRoot {
				t.Errorf("create: %v", err)
			}
			if info, err := os.Lstat(folder); err != nil || info.Mode() != taken {
				t.Errorf("replacement: %v %v, want %v", info, err, taken)
			}
			if info, err := os.Stat(f.other); err != nil || info.Mode().Perm() != 0o700 {
				t.Errorf("link target: %v %v", info, err)
			}
		})
	}
}

func TestReadOnlyLocationsRefuseChanges(t *testing.T) {
	f := writeFixture(t)
	ctx := context.Background()
	claude := filepath.Join(f.at.Home, ".claude")
	add(t, filepath.Join(claude, "skills", "synced", "bucket"), "cloud")
	add(t, filepath.Join(claude, "plugins", "cache", "market", "tools", "1.0.0", "skills"), "lint")
	add(t, filepath.Join(f.at.ClaudeManaged, ".claude", "skills"), "policy")
	write(t, filepath.Join(claude, "commands", "ship.md"), "ship\n")
	add(t, filepath.Join(f.at.CodexHome, "skills", ".system"), "builtin")
	add(t, f.at.CodexAdmin, "managed")
	// Links from writable places into read-only ones are read-only too.
	link(t, filepath.Join(claude, "skills", "synced", "bucket", "cloud"), filepath.Join(claude, "skills", "borrowed"))
	link(t, filepath.Join(f.at.CodexHome, "skills", ".system", "builtin", skill.FileName), filepath.Join(f.at.CodexHome, "skills", "copied", skill.FileName))
	before := tree(t, f.root)
	for _, test := range []struct {
		ref     Ref
		content string
		reason  string
	}{
		{Ref{Provider: ProviderClaude, Scope: ScopeSynced, Name: "cloud"}, header("cloud"), "synced"},
		{Ref{Provider: ProviderClaude, Scope: ScopePlugin, Name: "tools:lint"}, header("lint"), "plugin"},
		{Ref{Provider: ProviderClaude, Scope: ScopeAdmin, Name: "policy"}, header("policy"), "admin"},
		{Ref{Provider: ProviderClaude, Scope: ScopeCommand, Name: "ship"}, "ship\n", "command"},
		{Ref{Provider: ProviderCodex, Scope: ScopeSystem, Name: "builtin"}, header("builtin"), "system"},
		{Ref{Provider: ProviderCodex, Scope: ScopeAdmin, Name: "managed"}, header("managed"), "admin"},
		{claudeUser("borrowed"), header("cloud"), "synced"},
		{Ref{Provider: ProviderCodex, Scope: ScopeCodexHome, Name: "copied"}, header("builtin"), "system"},
	} {
		_, err := f.service.Write(ctx, test.ref, []byte("next\n"), WriteOptions{ExpectedDigest: digest(test.content), Confirm: true})
		if code(err) != CodeReadOnly || !strings.Contains(err.Error(), test.reason) {
			t.Errorf("write %+v: %v", test.ref, err)
		}
		// Deleting "borrowed" or "copied" removes only what is in a writable
		// place, a link or a folder holding one.
		if test.ref.Name == "borrowed" || test.ref.Name == "copied" {
			continue
		}
		_, err = f.service.Delete(ctx, test.ref, digest(test.content), true)
		if code(err) != CodeReadOnly || !strings.Contains(err.Error(), test.reason) {
			t.Errorf("delete %+v: %v", test.ref, err)
		}
	}
	unchangedTree(t, f.root, before)
}

func TestWriteThroughLinks(t *testing.T) {
	ctx := context.Background()
	content, next := header("mine"), header("mine")+"next\n"
	for _, test := range []struct {
		name string
		// arrange builds the links and returns the real entry file and the
		// path a write has to confirm.
		arrange func(t *testing.T, f fixture) (main, confirm string)
		link    func(f fixture) string
	}{
		{"linked folder", func(t *testing.T, f fixture) (string, string) {
			add(t, f.other, "mine")
			link(t, filepath.Join(f.other, "mine"), filepath.Join(f.at.Home, ".claude", "skills", "mine"))
			return filepath.Join(f.other, "mine", skill.FileName), filepath.Join(f.other, "mine")
		}, func(f fixture) string { return filepath.Join(f.at.Home, ".claude", "skills", "mine") }},
		{"linked entry file", func(t *testing.T, f fixture) (string, string) {
			target := filepath.Join(f.other, "kept.md")
			write(t, target, content)
			link(t, target, filepath.Join(f.at.Home, ".claude", "skills", "mine", skill.FileName))
			return target, target
		}, func(f fixture) string { return filepath.Join(f.at.Home, ".claude", "skills", "mine", skill.FileName) }},
		{"linked location", func(t *testing.T, f fixture) (string, string) {
			add(t, f.other, "mine")
			link(t, f.other, filepath.Join(f.at.Home, ".claude", "skills"))
			return filepath.Join(f.other, "mine", skill.FileName), filepath.Join(f.other, "mine")
		}, func(f fixture) string { return filepath.Join(f.at.Home, ".claude", "skills") }},
	} {
		f := writeFixture(t)
		main, confirm := test.arrange(t, f)
		plan, err := f.service.Preview(ctx, claudeUser("mine"), []byte(next), digest(content))
		if err != nil || !plan.Symlink || !plan.TargetConfirmationRequired || plan.ResolvedPath != confirm {
			t.Fatalf("%s plan: %+v %v", test.name, plan, err)
		}
		before := tree(t, f.root)
		for _, target := range []string{"", filepath.Join(f.at.Home, ".claude", "skills", "mine")} {
			_, err := f.service.Write(ctx, claudeUser("mine"), []byte(next), WriteOptions{ExpectedDigest: digest(content), Confirm: true, ConfirmTarget: target})
			if code(err) != CodeConfirmationRequired || !strings.Contains(err.Error(), confirm) {
				t.Errorf("%s with target %q: %v", test.name, target, err)
			}
		}
		unchangedTree(t, f.root, before)
		result, err := f.service.Write(ctx, claudeUser("mine"), []byte(next), WriteOptions{ExpectedDigest: digest(content), ConfirmTarget: confirm})
		if err != nil || result.ResolvedPath != confirm || readFile(t, main) != next {
			t.Fatalf("%s write: %+v %v", test.name, result, err)
		}
		if mode(t, test.link(f))&fs.ModeSymlink == 0 {
			t.Errorf("%s: the link became %v", test.name, mode(t, test.link(f)))
		}
	}
}

func TestCreateThroughALinkedLocation(t *testing.T) {
	f := writeFixture(t)
	ctx := context.Background()
	if err := os.MkdirAll(f.other, 0o700); err != nil {
		t.Fatal(err)
	}
	link(t, f.other, filepath.Join(f.at.Home, ".claude", "skills"))
	confirm := filepath.Join(f.other, "fresh")
	if _, err := f.service.Write(ctx, claudeUser("fresh"), []byte("x\n"), WriteOptions{}); code(err) != CodeConfirmationRequired || !strings.Contains(err.Error(), confirm) {
		t.Fatalf("without a target: %v", err)
	}
	if _, err := os.Lstat(confirm); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("refusal created %s: %v", confirm, err)
	}
	if _, err := f.service.Write(ctx, claudeUser("fresh"), []byte("x\n"), WriteOptions{ConfirmTarget: confirm}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(confirm, skill.FileName)); got != "x\n" {
		t.Errorf("%q", got)
	}
}

func TestEscalationsNeedConfirmation(t *testing.T) {
	f := writeFixture(t)
	ctx := context.Background()
	add(t, filepath.Join(f.at.Home, ".claude", "skills"), "mine")
	next := "---\nname: mine\ndescription: fixture\nallowed-tools: Bash\n---\n!`date`\n"
	options := WriteOptions{ExpectedDigest: digest(header("mine"))}
	for _, test := range []struct {
		ref      Ref
		expected string
	}{{claudeUser("mine"), options.ExpectedDigest}, {claudeUser("fresh"), ""}} {
		plan, err := f.service.Preview(ctx, test.ref, []byte(next), test.expected)
		if err != nil || !plan.ConfirmationRequired || !slices.Equal(plan.Escalations, []string{"allowed-tools-added", "shell-command-added"}) || !plan.Frontmatter.AllowedTools {
			t.Fatalf("plan: %+v %v", plan, err)
		}
		before := tree(t, f.root)
		_, err = f.service.Write(ctx, test.ref, []byte(next), WriteOptions{ExpectedDigest: test.expected})
		if code(err) != CodeConfirmationRequired || !strings.Contains(err.Error(), "allowed-tools-added") {
			t.Errorf("%+v: %v", test.ref, err)
		}
		if strings.Contains(err.Error(), "date") {
			t.Errorf("the refusal quotes the content: %v", err)
		}
		unchangedTree(t, f.root, before)
		if _, err := f.service.Write(ctx, test.ref, []byte(next), WriteOptions{ExpectedDigest: test.expected, Confirm: true}); err != nil {
			t.Fatalf("confirmed %+v: %v", test.ref, err)
		}
	}
}

func TestDeleteMovesTheFolderToTheTrash(t *testing.T) {
	f := writeFixture(t)
	ctx := context.Background()
	skills := filepath.Join(f.at.Home, ".claude", "skills")
	folder := filepath.Join(skills, "mine")
	paths, err := f.service.RegistryPaths()
	if err != nil {
		t.Fatal(err)
	}
	trash := filepath.Join(paths.StateDir, "skill-trash")
	arrange := func() []string {
		add(t, skills, "mine")
		write(t, filepath.Join(folder, "scripts", "run.sh"), "#!/bin/sh\n")
		if err := os.Chmod(filepath.Join(folder, "scripts", "run.sh"), 0o755); err != nil {
			t.Fatal(err)
		}
		var relative []string
		for _, line := range tree(t, folder) {
			relative = append(relative, strings.TrimPrefix(line, folder))
		}
		return relative
	}
	want := arrange()
	expected := digest(header("mine"))
	before := tree(t, f.root)
	if _, err := f.service.Delete(ctx, claudeUser("mine"), expected, false); code(err) != CodeConfirmationRequired {
		t.Errorf("unconfirmed: %v", err)
	}
	if _, err := f.service.Delete(ctx, claudeUser("mine"), "", true); code(err) != CodeQueryInvalid {
		t.Errorf("without a digest: %v", err)
	}
	if _, err := f.service.Delete(ctx, claudeUser("mine"), digest("other"), true); code(err) != CodeChanged {
		t.Errorf("another digest: %v", err)
	}
	unchangedTree(t, f.root, before)

	// Another file system refuses the move; nothing is copied or removed.
	across := f.service
	across.rename = func(*os.File, string, *os.File, string) error { return syscall.EXDEV }
	kept := tree(t, skills)
	if _, err := across.Delete(ctx, claudeUser("mine"), expected, true); code(err) != CodeTrashUnavailable {
		t.Errorf("another file system: %v", err)
	}
	unchangedTree(t, skills, kept)
	if items, err := os.ReadDir(trash); err != nil || len(items) != 0 {
		t.Errorf("trash after a refusal: %v %v", items, err)
	}
	var moved []string
	for range 2 {
		result, err := f.service.Delete(ctx, claudeUser("mine"), expected, true)
		if err != nil {
			t.Fatal(err)
		}
		if result.LinkOnly || filepath.Dir(result.TrashPath) != trash || !strings.HasSuffix(result.TrashPath, "-claude-user-mine") || result.Path != folder {
			t.Errorf("result: %+v", result)
		}
		if _, err := os.Lstat(folder); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the skill folder stays: %v", err)
		}
		var got []string
		for _, line := range tree(t, result.TrashPath) {
			got = append(got, strings.TrimPrefix(line, result.TrashPath))
		}
		if !slices.Equal(got, want) {
			t.Errorf("trash holds %q, want %q", got, want)
		}
		moved = append(moved, result.TrashPath)
		arrange()
	}
	if moved[0] == moved[1] {
		t.Errorf("both deletions used %s", moved[0])
	}
}

func TestDeleteRemovesOnlyALink(t *testing.T) {
	f := writeFixture(t)
	ctx := context.Background()
	add(t, f.other, "mine")
	write(t, filepath.Join(f.other, "mine", "note.md"), "note\n")
	item := filepath.Join(f.at.Home, ".claude", "skills", "mine")
	link(t, filepath.Join(f.other, "mine"), item)
	target := tree(t, f.other)
	expected := digest(header("mine"))
	if _, err := f.service.Delete(ctx, claudeUser("mine"), expected, false); code(err) != CodeConfirmationRequired || !strings.Contains(err.Error(), "only the link") {
		t.Errorf("unconfirmed: %v", err)
	}
	result, err := f.service.Delete(ctx, claudeUser("mine"), expected, true)
	if err != nil || !result.LinkOnly || result.TrashPath != "" || result.ResolvedPath != filepath.Join(f.other, "mine") {
		t.Fatalf("delete: %+v %v", result, err)
	}
	if _, err := os.Lstat(item); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the link stays: %v", err)
	}
	unchangedTree(t, f.other, target)
}

// A real folder whose SKILL.md is a link moves as it is; the target stays.
func TestDeleteKeepsALinkedEntryTarget(t *testing.T) {
	f := writeFixture(t)
	target := filepath.Join(f.other, "kept.md")
	write(t, target, header("mine"))
	link(t, target, filepath.Join(f.at.Home, ".claude", "skills", "mine", skill.FileName))
	kept := tree(t, f.other)
	result, err := f.service.Delete(context.Background(), claudeUser("mine"), digest(header("mine")), true)
	if err != nil || result.LinkOnly {
		t.Fatalf("delete: %+v %v", result, err)
	}
	if mode(t, filepath.Join(result.TrashPath, skill.FileName))&fs.ModeSymlink == 0 {
		t.Error("the entry link was followed")
	}
	unchangedTree(t, f.other, kept)
}
