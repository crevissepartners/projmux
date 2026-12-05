package skills

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/crevissepartners/projmux/internal/config"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/skill"
	storemetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
)

type fixture struct {
	service                          Service
	at                               Locations
	root, project, projectUID, other string
}

// newFixture builds every location under one temporary directory and registers
// one Project. Nothing outside it is read.
func newFixture(t *testing.T) fixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{root: base, project: filepath.Join(base, "project"), other: filepath.Join(base, "elsewhere")}
	f.at = Locations{Home: filepath.Join(base, "home"), CodexHome: filepath.Join(base, "codex"), ClaudeManaged: filepath.Join(base, "managed"), CodexAdmin: filepath.Join(base, "codex-admin")}
	if err := os.MkdirAll(f.project, 0o700); err != nil {
		t.Fatal(err)
	}
	paths := config.Paths{ConfigDir: filepath.Join(base, "config"), StateDir: filepath.Join(base, "state")}
	_, err = storemetadata.NewDefaultStore(paths).Update(func(reg *metadata.Registry) error {
		p, err := (metadata.Mutator{DirExists: func(string) (bool, error) { return true, nil }}).RegisterProject(reg, metadata.RegisterProjectOptions{Root: f.project, Name: "sample"})
		f.projectUID = p.Project.Metadata.UID
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	f.service = Service{
		Locations:     func() (Locations, error) { return f.at, nil },
		RegistryPaths: func() (config.Paths, error) { return paths, nil },
	}
	return f
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func header(name string) string {
	return "---\nname: " + name + "\ndescription: fixture\n---\nbody of " + name + "\n"
}

// add writes <dir>/<name>/SKILL.md.
func add(t *testing.T, dir, name string) {
	t.Helper()
	write(t, filepath.Join(dir, name, skill.FileName), header(name))
}

func list(t *testing.T, f fixture, query Query) map[string]Info {
	t.Helper()
	items, err := f.service.List(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Info{}
	for _, item := range items {
		if _, twice := out[item.Key]; twice {
			t.Fatalf("key %s listed twice", item.Key)
		}
		out[item.Key] = item
	}
	return out
}

func code(err error) string {
	var refusal *Refusal
	if errors.As(err, &refusal) {
		return refusal.Code
	}
	return ""
}

func TestListEveryScope(t *testing.T) {
	f := newFixture(t)
	claude := filepath.Join(f.at.Home, ".claude")
	add(t, filepath.Join(claude, "skills"), "mine")
	add(t, filepath.Join(claude, "skills", "synced", "bucket"), "cloud")
	add(t, filepath.Join(claude, "plugins", "cache", "market", "tools", "1.0.0", "skills"), "lint")
	add(t, filepath.Join(f.at.ClaudeManaged, ".claude", "skills"), "policy")
	write(t, filepath.Join(claude, "commands", "ship.md"), "ship it\n")
	add(t, filepath.Join(f.project, ".claude", "skills"), "local")
	write(t, filepath.Join(f.project, ".claude", "commands", "deploy.md"), "deploy\n")
	add(t, filepath.Join(f.at.Home, ".agents", "skills"), "agents")
	add(t, filepath.Join(f.at.CodexHome, "skills"), "home")
	add(t, filepath.Join(f.at.CodexHome, "skills", ".system"), "builtin")
	add(t, filepath.Join(f.at.CodexHome, "plugins", "cache", "market", "kit", "abc", "skills"), "review")
	add(t, f.at.CodexAdmin, "managed")
	add(t, filepath.Join(f.project, ".agents", "skills"), "repo")
	// Neither a stray file, a folder without SKILL.md nor a hidden folder is a skill.
	write(t, filepath.Join(claude, "skills", "notes.txt"), "x")
	write(t, filepath.Join(claude, "skills", "empty", "other.md"), "x")
	add(t, filepath.Join(claude, "skills", ".trash"), "old")

	got := list(t, f, Query{Project: "uid:" + f.projectUID})
	uid := f.projectUID
	want := map[string]string{
		"claude/user/mine":                  "",
		"claude/synced/cloud":               "synced",
		"claude/plugin/tools:lint":          "plugin",
		"claude/admin/policy":               "admin",
		"claude/command/ship":               "command",
		"claude/command/" + uid + "/deploy": "command",
		"claude/project/" + uid + "/local":  "",
		"codex/user/agents":                 "",
		"codex/codexHome/home":              "",
		"codex/system/builtin":              "system",
		"codex/plugin/kit:review":           "plugin",
		"codex/admin/managed":               "admin",
		"codex/project/" + uid + "/repo":    "",
	}
	if len(got) != len(want) {
		t.Errorf("listed %d skills, want %d: %v", len(got), len(want), got)
	}
	for key, reason := range want {
		item, ok := got[key]
		if !ok {
			t.Errorf("%s is missing", key)
			continue
		}
		content, err := os.ReadFile(item.ResolvedFile)
		if err != nil {
			t.Fatal(err)
		}
		if item.ReadOnlyReason != reason || item.Writable != (reason == "") || item.Digest != skill.Digest(content) || item.Size != int64(len(content)) || item.Symlink || len(item.Errors) != 0 {
			t.Errorf("%s: %+v", key, item)
		}
	}
	// Without a Project nothing of the Project is listed.
	if without := list(t, f, Query{}); len(without) != len(want)-3 {
		t.Errorf("without a Project: %d skills", len(without))
	}
	if only := list(t, f, Query{Provider: ProviderCodex, Scope: ScopeUser}); len(only) != 1 {
		t.Errorf("filtered: %v", only)
	}
	if byName := list(t, f, Query{Scope: ScopeProject, Project: "sample"}); len(byName) != 2 {
		t.Errorf("project scope: %v", byName)
	}
}

func TestLocationThatIsAFile(t *testing.T) {
	f := newFixture(t)
	add(t, filepath.Join(f.at.Home, ".claude", "skills"), "mine")
	write(t, filepath.Join(f.at.Home, ".claude", "commands"), "x")
	write(t, filepath.Join(f.at.Home, ".agents", "skills"), "x")
	write(t, filepath.Join(f.at.CodexHome, "plugins", "cache"), "x")
	if got := list(t, f, Query{}); len(got) != 1 {
		t.Errorf("listed %v, want only claude/user/mine", got)
	}
}

func TestQueryAndRefRefusals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, query := range []Query{{Provider: "other"}, {Scope: "other"}, {Scope: ScopeProject}} {
		if _, err := f.service.List(ctx, query); code(err) != CodeQueryInvalid {
			t.Errorf("%+v: %v", query, err)
		}
	}
	var project *ProjectError
	if _, err := f.service.List(ctx, Query{Project: "absent"}); !errors.As(err, &project) {
		t.Errorf("unknown Project: %v", err)
	}
	for _, test := range []struct {
		ref  Ref
		want string
	}{
		{Ref{Scope: ScopeUser, Name: "a"}, CodeQueryInvalid},
		{Ref{Provider: ProviderClaude, Name: "a"}, CodeQueryInvalid},
		{Ref{Provider: ProviderClaude, Scope: ScopeProject, Name: "a"}, CodeQueryInvalid},
		{Ref{Provider: ProviderClaude, Scope: ScopeUser, Project: "sample", Name: "a"}, CodeQueryInvalid},
		{Ref{Provider: ProviderClaude, Scope: ScopeUser, Name: ".."}, CodeNameInvalid},
		{Ref{Provider: ProviderClaude, Scope: ScopeUser, Name: "."}, CodeNameInvalid},
		{Ref{Provider: ProviderClaude, Scope: ScopeUser, Name: "a/b"}, CodeNameInvalid},
		{Ref{Provider: ProviderClaude, Scope: ScopeUser, Name: "a\x00"}, CodeNameInvalid},
		{Ref{Provider: ProviderClaude, Scope: ScopeUser, Name: "absent"}, CodeNotFound},
	} {
		if _, err := f.service.Read(ctx, test.ref); code(err) != test.want {
			t.Errorf("%+v: %v, want %s", test.ref, err, test.want)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.service.List(cancelled, Query{}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestSymlinkedSkills(t *testing.T) {
	f := newFixture(t)
	skills := filepath.Join(f.at.Home, ".claude", "skills")
	add(t, f.other, "shared")
	target := filepath.Join(f.other, "shared")
	link(t, target, filepath.Join(skills, "one"))
	link(t, target, filepath.Join(skills, "two"))
	write(t, filepath.Join(f.other, "entry.md"), header("file-link"))
	link(t, filepath.Join(f.other, "entry.md"), filepath.Join(skills, "file-link", skill.FileName))
	link(t, filepath.Join(f.other, "absent"), filepath.Join(skills, "gone"))
	link(t, filepath.Join(f.other, "absent.md"), filepath.Join(skills, "gone-file", skill.FileName))
	link(t, filepath.Join(f.other, "entry.md"), filepath.Join(f.at.Home, ".claude", "commands", "linked.md"))

	got := list(t, f, Query{Provider: ProviderClaude})
	one, two := got["claude/user/one"], got["claude/user/two"]
	if !one.Symlink || !two.Symlink || one.ResolvedPath != target || two.ResolvedPath != target || one.Path == two.Path || one.Path != filepath.Join(skills, "one") {
		t.Errorf("folder links: %+v %+v", one, two)
	}
	fileLink := got["claude/user/file-link"]
	if !fileLink.Symlink || fileLink.ResolvedPath != filepath.Join(skills, "file-link") || fileLink.ResolvedFile != filepath.Join(f.other, "entry.md") {
		t.Errorf("entry file link: %+v", fileLink)
	}
	if command := got["claude/command/linked"]; !command.Symlink || command.ResolvedPath != filepath.Join(f.other, "entry.md") {
		t.Errorf("command link: %+v", command)
	}
	for _, name := range []string{"gone", "gone-file"} {
		item := got["claude/user/"+name]
		if !item.Symlink || !slices.Contains(item.Errors, ErrorLinkBroken) || item.Digest != "" {
			t.Errorf("%s: %+v", name, item)
		}
		ref := Ref{Provider: ProviderClaude, Scope: ScopeUser, Name: name}
		if _, err := f.service.Read(context.Background(), ref); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("read %s: %v", name, err)
		}
		if _, err := f.service.ReadFile(context.Background(), ref, "x.md"); err == nil {
			t.Errorf("read a file of %s", name)
		}
	}
}

func TestNameCollisions(t *testing.T) {
	f := newFixture(t)
	claude := filepath.Join(f.at.Home, ".claude")
	admin := filepath.Join(f.at.ClaudeManaged, ".claude", "skills")
	user := filepath.Join(claude, "skills")
	project := filepath.Join(f.project, ".claude", "skills")
	for _, dir := range []string{admin, user, project} {
		add(t, dir, "everywhere")
	}
	add(t, user, "two")
	add(t, project, "two")
	write(t, filepath.Join(claude, "commands", "two.md"), "x")
	write(t, filepath.Join(claude, "commands", "cmd.md"), "x")
	write(t, filepath.Join(f.project, ".claude", "commands", "cmd.md"), "x")
	add(t, user, "same")
	add(t, filepath.Join(f.at.Home, ".agents", "skills"), "same")
	add(t, filepath.Join(f.at.CodexHome, "skills"), "same")
	// Codex lists a skill under its front matter name, not its folder name.
	write(t, filepath.Join(f.project, ".agents", "skills", "renamed", skill.FileName), header("same"))

	got := list(t, f, Query{Project: "sample"})
	uid := f.projectUID
	shadowed := map[string]string{
		"claude/admin/everywhere":               "",
		"claude/user/everywhere":                "claude/admin/everywhere",
		"claude/project/" + uid + "/everywhere": "claude/admin/everywhere",
		"claude/user/two":                       "",
		"claude/project/" + uid + "/two":        "claude/user/two",
		"claude/command/two":                    "claude/user/two",
		"claude/command/cmd":                    "",
		"claude/command/" + uid + "/cmd":        "claude/command/cmd",
		"claude/user/same":                      "",
		"codex/user/same":                       "",
		"codex/codexHome/same":                  "",
		"codex/project/" + uid + "/renamed":     "",
	}
	for key, want := range shadowed {
		item, ok := got[key]
		if !ok || item.ShadowedBy != want {
			t.Errorf("%s: found=%v shadowedBy=%q, want %q", key, ok, item.ShadowedBy, want)
		}
		wantSame := 0
		if item.Provider == ProviderCodex {
			wantSame = 3
		}
		if item.SameName != wantSame {
			t.Errorf("%s: sameName=%d, want %d", key, item.SameName, wantSame)
		}
	}
	// A filtered listing keeps the marks decided over every location.
	only := list(t, f, Query{Provider: ProviderClaude, Scope: ScopeProject, Project: "sample"})
	if only["claude/project/"+uid+"/two"].ShadowedBy != "claude/user/two" {
		t.Errorf("filtered marks: %v", only)
	}
}

func TestQualifiedNamesAndPluginVersions(t *testing.T) {
	f := newFixture(t)
	cache := filepath.Join(f.at.Home, ".claude", "plugins", "cache")
	add(t, filepath.Join(cache, "first", "tools", "1.0.0", "skills"), "lint")
	add(t, filepath.Join(cache, "first", "tools", "2.0.0", "skills"), "format")
	add(t, filepath.Join(cache, "second", "tools", "1.0.0", "skills"), "format")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(cache, "first", "tools", "1.0.0"), old, old); err != nil {
		t.Fatal(err)
	}
	synced := filepath.Join(f.at.Home, ".claude", "skills", "synced")
	add(t, filepath.Join(synced, "a"), "doc")
	add(t, filepath.Join(synced, "b"), "doc")
	write(t, filepath.Join(synced, "a", "manifest.json"), "{}")

	got := list(t, f, Query{})
	var keys []string
	for key := range got {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	want := []string{"claude/plugin/tools@first:format", "claude/plugin/tools@second:format", "claude/synced/doc@a", "claude/synced/doc@b"}
	if !slices.Equal(keys, want) {
		t.Errorf("keys = %v, want %v", keys, want)
	}
	for _, key := range want {
		if slices.Contains(got[key].Errors, ErrorNameInvalid) {
			t.Errorf("%s: the folder name is valid: %v", key, got[key].Errors)
		}
	}
}

func TestBrokenItemsStayListed(t *testing.T) {
	f := newFixture(t)
	claude := filepath.Join(f.at.Home, ".claude", "skills")
	codex := filepath.Join(f.at.CodexHome, "skills")
	write(t, filepath.Join(claude, "unclosed", skill.FileName), "---\nname: secret-body\n")
	write(t, filepath.Join(claude, "bare", skill.FileName), "no header\n")
	write(t, filepath.Join(claude, "Bad_Name", skill.FileName), header("x"))
	write(t, filepath.Join(claude, "huge", skill.FileName), strings.Repeat("a", skill.MaxFileSize+1))
	if err := os.MkdirAll(filepath.Join(claude, "pipe"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(claude, "pipe", skill.FileName), 0o600); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(codex, "bare", skill.FileName), "no header\n")
	write(t, filepath.Join(codex, "partial", skill.FileName), "---\nlicense: x\n---\n")

	got := list(t, f, Query{})
	for key, want := range map[string]string{
		"claude/user/unclosed":    ErrorFrontmatterInvalid + ": line 1: front matter is not closed",
		"claude/user/bare":        "",
		"claude/user/Bad_Name":    ErrorNameInvalid,
		"claude/user/huge":        ErrorTooLarge,
		"claude/user/pipe":        ErrorUnreadable,
		"codex/codexHome/bare":    ErrorFrontmatterMissing,
		"codex/codexHome/partial": ErrorNameMissing + "," + ErrorDescriptionMissing,
	} {
		item, ok := got[key]
		if !ok || strings.Join(item.Errors, ",") != want {
			t.Errorf("%s: found=%v errors=%q, want %q", key, ok, item.Errors, want)
		}
	}
	ctx := context.Background()
	huge := Ref{Provider: ProviderClaude, Scope: ScopeUser, Name: "huge"}
	if _, err := f.service.Read(ctx, huge); code(err) != CodeTooLarge {
		t.Errorf("read huge: %v", err)
	}
	if _, err := f.service.ReadFile(ctx, huge, skill.FileName); code(err) != CodeTooLarge {
		t.Errorf("read huge entry file: %v", err)
	}
	if got := got["claude/user/huge"]; got.Digest != "" || got.Size != skill.MaxFileSize+1 {
		t.Errorf("huge: %+v", got)
	}
	// A name outside the projmux rule stays readable.
	if detail, err := f.service.Read(ctx, Ref{Provider: ProviderClaude, Scope: ScopeUser, Name: "Bad_Name"}); err != nil || string(detail.Content) != header("x") {
		t.Errorf("read Bad_Name: %+v %v", detail, err)
	}
}

func TestReadAndAuxiliaryFiles(t *testing.T) {
	f := newFixture(t)
	skills := filepath.Join(f.at.Home, ".claude", "skills")
	folder := filepath.Join(f.other, "real")
	write(t, filepath.Join(folder, skill.FileName), header("real"))
	write(t, filepath.Join(folder, "notes", "a.md"), "note\n")
	write(t, filepath.Join(folder, "big.txt"), strings.Repeat("a", skill.MaxFileSize+1))
	write(t, filepath.Join(folder, "data.bin"), "a\x00b")
	write(t, filepath.Join(f.other, "secret.txt"), "outside\n")
	link(t, filepath.Join("notes", "a.md"), filepath.Join(folder, "inside.md"))
	link(t, filepath.Join(f.other, "secret.txt"), filepath.Join(folder, "escape.txt"))
	link(t, f.other, filepath.Join(folder, "escape-dir"))
	link(t, folder, filepath.Join(skills, "real"))
	ref := Ref{Provider: ProviderClaude, Scope: ScopeUser, Name: "real"}
	ctx := context.Background()

	detail, err := f.service.Read(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if string(detail.Content) != header("real") || detail.Digest != skill.Digest(detail.Content) || detail.FilesTruncated {
		t.Errorf("detail: %+v", detail)
	}
	want := []File{
		{Path: "big.txt", Size: skill.MaxFileSize + 1},
		{Path: "data.bin", Size: 3},
		{Path: "escape-dir", Symlink: true, Outside: true},
		{Path: "escape.txt", Symlink: true, Outside: true},
		{Path: "inside.md", Size: 5, Symlink: true},
		{Path: "notes/a.md", Size: 5},
	}
	if !slices.Equal(detail.Files, want) {
		t.Errorf("files = %+v", detail.Files)
	}
	for path, content := range map[string]string{"notes/a.md": "note\n", "./notes/a.md": "note\n", "inside.md": "note\n", skill.FileName: header("real")} {
		got, err := f.service.ReadFile(ctx, ref, path)
		if err != nil || string(got.Content) != content || got.Digest != skill.Digest([]byte(content)) || got.Size != int64(len(content)) || got.Key != "claude/user/real" {
			t.Errorf("%s: %+v %v", path, got, err)
		}
	}
	for path, want := range map[string]string{
		"":                                   CodeTargetOutsideRoot,
		"..":                                 CodeTargetOutsideRoot,
		"../secret.txt":                      CodeTargetOutsideRoot,
		"notes/../../secret.txt":             CodeTargetOutsideRoot,
		"notes/../SKILL.md":                  CodeTargetOutsideRoot,
		filepath.Join(f.other, "secret.txt"): CodeTargetOutsideRoot,
		"escape.txt":                         CodeTargetOutsideRoot,
		"escape-dir/secret.txt":              CodeTargetOutsideRoot,
		"absent.md":                          CodeFileNotFound,
		"notes":                              CodeFileNotFound,
		".":                                  CodeFileNotFound,
		"notes/a.md/x":                       CodeFileNotFound,
		"big.txt":                            CodeTooLarge,
		"data.bin":                           CodeFileNotText,
	} {
		got, err := f.service.ReadFile(ctx, ref, path)
		if code(err) != want || got.Content != nil {
			t.Errorf("%q: %v, want %s", path, err, want)
		}
	}
	write(t, filepath.Join(f.at.Home, ".claude", "commands", "ship.md"), "ship\n")
	command := Ref{Provider: ProviderClaude, Scope: ScopeCommand, Name: "ship"}
	if got, err := f.service.Read(ctx, command); err != nil || string(got.Content) != "ship\n" || len(got.Files) != 0 {
		t.Errorf("command: %+v %v", got, err)
	}
	if _, err := f.service.ReadFile(ctx, command, "ship.md"); code(err) != CodeFileNotFound {
		t.Errorf("command file: %v", err)
	}
}

// A folder swapped in after the skill was selected is refused, not read.
func TestReplacedSkillFolderIsNotRead(t *testing.T) {
	f := newFixture(t)
	skills := filepath.Join(f.at.Home, ".claude", "skills")
	add(t, skills, "mine")
	dir := filepath.Join(skills, "mine")
	write(t, filepath.Join(dir, "notes.md"), "selected\n")
	selected, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if content, err := readInside(dir, selected, "mine", "notes.md"); err != nil || string(content) != "selected\n" {
		t.Fatalf("unchanged folder: %q %v", content, err)
	}
	if err := os.Rename(dir, filepath.Join(f.root, "moved")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(f.other, "notes.md"), "other\n")
	link(t, f.other, dir)
	if content, err := readInside(dir, selected, "mine", "notes.md"); code(err) != CodeTargetOutsideRoot || content != nil {
		t.Errorf("folder replaced by a link: %q %v", content, err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "notes.md"), "other\n")
	if content, err := readInside(dir, selected, "mine", "notes.md"); code(err) != CodeTargetOutsideRoot || content != nil {
		t.Errorf("folder replaced by a folder: %q %v", content, err)
	}
}

// A location of one provider that cannot be listed does not stop a request for
// the other. A link to itself fails to list for every user.
func TestOtherProviderLocationErrorIsNotRead(t *testing.T) {
	for _, tc := range []struct {
		broken, wanted string
		location       func(Locations) string
	}{
		{ProviderClaude, ProviderCodex, func(at Locations) string { return filepath.Join(at.Home, ".claude", "skills") }},
		{ProviderCodex, ProviderClaude, func(at Locations) string { return filepath.Join(at.Home, ".agents", "skills") }},
	} {
		t.Run(tc.broken, func(t *testing.T) {
			f := newFixture(t)
			add(t, filepath.Join(f.at.Home, ".claude", "skills"), "mine")
			add(t, filepath.Join(f.at.Home, ".agents", "skills"), "mine")
			location := tc.location(f.at)
			if err := os.RemoveAll(location); err != nil {
				t.Fatal(err)
			}
			link(t, location, location)

			if got := list(t, f, Query{Provider: tc.wanted}); len(got) != 1 {
				t.Errorf("list %s: %v", tc.wanted, got)
			}
			if _, err := f.service.Read(context.Background(), Ref{Provider: tc.wanted, Scope: ScopeUser, Name: "mine"}); err != nil {
				t.Errorf("read %s: %v", tc.wanted, err)
			}
			for _, provider := range []string{tc.broken, ""} {
				if _, err := f.service.List(context.Background(), Query{Provider: provider}); !errors.Is(err, syscall.ELOOP) {
					t.Errorf("list %q: %v", provider, err)
				}
			}
		})
	}
}

// A broken skill folder link stays listed under synced and plugin too, and a
// stray file beside it is still not a skill.
func TestBrokenBucketAndPluginLinksStayListed(t *testing.T) {
	f := newFixture(t)
	claude := filepath.Join(f.at.Home, ".claude")
	bucket := filepath.Join(claude, "skills", "synced", "bucket")
	plugin := filepath.Join(claude, "plugins", "cache", "market", "tools", "1.0.0", "skills")
	for _, dir := range []string{bucket, plugin} {
		link(t, filepath.Join(f.other, "absent"), filepath.Join(dir, "gone"))
		write(t, filepath.Join(dir, "notes.txt"), "x")
	}

	got := list(t, f, Query{Provider: ProviderClaude})
	if len(got) != 2 {
		t.Errorf("items: %v", got)
	}
	for _, key := range []string{"claude/synced/gone", "claude/plugin/tools:gone"} {
		item := got[key]
		if !item.Symlink || !slices.Contains(item.Errors, ErrorLinkBroken) || item.Digest != "" {
			t.Errorf("%s: %+v", key, item)
		}
	}
}

func TestDefaultLocations(t *testing.T) {
	got, err := DefaultLocations("/h", "")
	if err != nil || got.CodexHome != filepath.Join("/h", ".codex") || got.CodexAdmin != "/etc/codex/skills" || got.ClaudeManaged == "" {
		t.Errorf("defaults: %+v %v", got, err)
	}
	if got, err = DefaultLocations("/h", "/c"); err != nil || got.CodexHome != "/c" {
		t.Errorf("CODEX_HOME: %+v %v", got, err)
	}
	if _, err = DefaultLocations("", ""); !errors.Is(err, config.ErrHomeDirRequired) {
		t.Errorf("no home: %v", err)
	}
	if _, err = DefaultLocations("/h", "relative"); err == nil {
		t.Error("a relative CODEX_HOME was accepted")
	}
}
