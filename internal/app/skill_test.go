package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/skill"
	storemetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestSkillCLIAndSDKParity(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, codexHome, project := filepath.Join(root, "home"), filepath.Join(root, "codex"), filepath.Join(root, "project")
	t.Setenv("CODEX_HOME", codexHome)
	for path, content := range map[string]string{
		filepath.Join(home, ".claude", "skills", "mine", "SKILL.md"):    "---\nname: mine\n---\nbody\n",
		filepath.Join(home, ".claude", "skills", "mine", "a.md"):        "note\n",
		filepath.Join(home, ".claude", "commands", "ship.md"):           "ship\n",
		filepath.Join(codexHome, "skills", "other", "SKILL.md"):         "no header\n",
		filepath.Join(project, ".claude", "skills", "mine", "SKILL.md"): "---\nname: mine\n---\nproject\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	paths, err := config.Homes{HomeDir: home}.Paths()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storemetadata.NewDefaultStore(paths).Update(func(reg *coremetadata.Registry) error {
		_, err := (coremetadata.Mutator{DirExists: func(string) (bool, error) { return true, nil }}).RegisterProject(reg, coremetadata.RegisterProjectOptions{Root: project, Name: "sample"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	cmd := &skillCommand{
		homeDir: func() (string, error) { return home, nil },
		lookupEnv: func(key string) string {
			if key == "CODEX_HOME" {
				return codexHome
			}
			return ""
		},
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: home, ConfigDir: paths.ConfigDir, StateDir: paths.StateDir})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	run := func(args ...string) (string, error) {
		stdout, _, err := runRoute(t, cmd, args...)
		return stdout, err
	}
	same := func(output string, value any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		want, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(output) != string(want) {
			t.Errorf("CLI %s\nSDK %s", output, want)
		}
	}

	output, err := run("list", "--scope", "user", "-p", "sample", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	listed, err := client.ListSkills(ctx, core.SkillQuery{Scope: "user", Project: "sample"})
	same(output, listed, err)
	output, err = run("list", "--provider", "codex", "--scope", "codexHome", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	listed, err = client.ListSkills(ctx, core.SkillQuery{Provider: "codex", Scope: "codexHome"})
	same(output, listed, err)

	text, err := run("list", "-p", "sample")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"PROVIDER", "shadowed by claude/user/mine", "no (command)", "frontmatter-missing"} {
		if !strings.Contains(text, want) {
			t.Errorf("list text lacks %q:\n%s", want, text)
		}
	}

	ref := core.SkillRef{Provider: "claude", Scope: "user", Name: "mine"}
	if got, err := run("show", "mine", "--provider", "claude", "--scope", "user"); err != nil || got != "---\nname: mine\n---\nbody\n" {
		t.Errorf("show: %q %v", got, err)
	}
	if got, err := run("show", "--provider", "claude", "--scope", "user", "mine", "--path", "a.md"); err != nil || got != "note\n" {
		t.Errorf("show --path: %q %v", got, err)
	}
	output, err = run("show", "mine", "--provider", "claude", "--scope", "user", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	detail, err := client.ReadSkill(ctx, ref)
	same(output, detail, err)
	output, err = run("show", "mine", "--provider", "claude", "--scope", "user", "--path", "a.md", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	file, err := client.ReadSkillFile(ctx, ref, "a.md")
	same(output, file, err)

	for _, test := range []struct {
		args  []string
		token string
		exit  int
	}{
		{[]string{"show", "absent", "--provider", "claude", "--scope", "user"}, "skill-not-found", 1},
		{[]string{"show", "mine", "--provider", "claude", "--scope", "user", "--path", "absent"}, "skill-file-not-found", 1},
		{[]string{"show", "mine", "--provider", "claude", "--scope", "user", "--path", "../x"}, "skill-target-outside-root", 2},
		{[]string{"show", "mine", "--provider", "claude", "--scope", "user", "--path", ""}, "skill-target-outside-root", 2},
		{[]string{"show", "..", "--provider", "claude", "--scope", "user"}, "skill-name-invalid", 2},
		{[]string{"show", "mine"}, "skill-query-invalid", 2},
		{[]string{"list", "--provider", "other"}, "skill-query-invalid", 2},
		{[]string{"list", "-o", "yaml"}, "-o must be", 2},
		{[]string{"list", "extra"}, "positional", 2},
		{[]string{"remove"}, "unknown skill subcommand", 2},
		{nil, "requires a subcommand", 2},
	} {
		got, err := run(test.args...)
		if err == nil || !strings.Contains(err.Error(), test.token) || exitCodeOf(err) != test.exit || got != "" {
			t.Errorf("%q: stdout %q, error %v", test.args, got, err)
		}
	}
}

func TestSkillCLIPreviewSetDelete(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cmd := &skillCommand{homeDir: func() (string, error) { return home, nil }, lookupEnv: func(string) string { return "" }}
	ref := []string{"made", "--provider", "claude", "--scope", "user"}
	run := func(stdin, verb string, extra ...string) (string, error) {
		cmd.stdin = strings.NewReader(stdin)
		stdout, _, err := runRoute(t, cmd, append(append([]string{verb}, ref...), extra...)...)
		return stdout, err
	}
	content := "---\nname: made\nallowed-tools: Read\n---\nfirst\n"
	main := filepath.Join(home, ".claude", "skills", "made", "SKILL.md")

	text, err := run(content, "preview")
	for _, want := range []string{"create claude/user/made", main[:len(main)-len("/SKILL.md")], "allowed-tools-added", "--yes"} {
		if err != nil || !strings.Contains(text, want) {
			t.Errorf("preview lacks %q: %v\n%s", want, err, text)
		}
	}
	if got, err := run(content, "set"); err == nil || !strings.Contains(err.Error(), "skill-confirmation-required") || exitCodeOf(err) != 2 || got != "" {
		t.Errorf("unconfirmed set: %q %v", got, err)
	}
	if got, err := run(content, "set", "--yes"); err != nil || !strings.HasPrefix(got, "created skill claude/user/made sha256:") {
		t.Fatalf("create: %q %v", got, err)
	}
	output, err := run("", "preview", "--expect-digest", "sha256:0", "-o", "json")
	if err == nil || !strings.Contains(err.Error(), "skill-changed") || output != "" {
		t.Errorf("stale preview: %q %v", output, err)
	}
	digest := skill.Digest([]byte(content))
	next := content + "second\n"
	file := filepath.Join(home, "next.md")
	if err := os.WriteFile(file, []byte(next), 0o600); err != nil {
		t.Fatal(err)
	}
	output, err = run("", "preview", "--expect-digest", digest, "--file", file, "-o", "json")
	var plan core.SkillPlan
	if err != nil || json.Unmarshal([]byte(output), &plan) != nil || plan.Action != "update" || plan.CurrentDigest != digest || plan.ConfirmationRequired {
		t.Errorf("update preview: %q %v", output, err)
	}
	if got, err := run("", "set", "--expect-digest", digest, "--file", file); err != nil || !strings.HasPrefix(got, "updated skill ") {
		t.Fatalf("update: %q %v", got, err)
	}
	if stored, err := os.ReadFile(main); err != nil || string(stored) != next {
		t.Fatalf("stored: %q %v", stored, err)
	}
	digest = skill.Digest([]byte(next))
	if _, err := run("", "delete", "--expect-digest", digest); err == nil || !strings.Contains(err.Error(), "skill-confirmation-required") {
		t.Errorf("unconfirmed delete: %v", err)
	}
	got, err := run("", "delete", "--expect-digest", digest, "--yes")
	trash := filepath.Join(home, ".local", "state", "projmux", "skill-trash")
	if err != nil || !strings.Contains(got, "moved to "+trash) {
		t.Fatalf("delete: %q %v", got, err)
	}
	if _, err := run("", "delete", "--expect-digest", digest, "--yes"); err == nil || !strings.Contains(err.Error(), "skill-not-found") || exitCodeOf(err) != 1 {
		t.Errorf("second delete: %v", err)
	}
}
