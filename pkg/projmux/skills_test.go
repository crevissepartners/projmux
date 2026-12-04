package projmux_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

func TestSkillsReadFromTheClientsHome(t *testing.T) {
	root := t.TempDir()
	home, codexHome := filepath.Join(root, "home"), filepath.Join(root, "codex")
	t.Setenv("CODEX_HOME", codexHome)
	for path, content := range map[string]string{
		filepath.Join(home, ".claude", "skills", "mine", "SKILL.md"): "---\nname: mine\nallowed-tools: Read\n---\n",
		filepath.Join(home, ".claude", "skills", "mine", "a.md"):     "note\n",
		filepath.Join(codexHome, "skills", "other", "SKILL.md"):      "---\nname: other\ndescription: d\n---\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	client, err := projmux.NewClient(projmux.Options{HomeDir: home, ConfigDir: filepath.Join(root, "config"), StateDir: filepath.Join(root, "state")})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	claude, err := client.ListSkills(ctx, core.SkillQuery{Provider: "claude", Scope: "user"})
	if err != nil || len(claude) != 1 || claude[0].Key != "claude/user/mine" || !claude[0].Writable || !claude[0].Frontmatter.AllowedTools || claude[0].Errors == nil {
		t.Fatalf("claude: %+v %v", claude, err)
	}
	codex, err := client.ListSkills(ctx, core.SkillQuery{Provider: "codex", Scope: "codexHome"})
	if err != nil || len(codex) != 1 || codex[0].Name != "other" {
		t.Fatalf("codex: %+v %v", codex, err)
	}
	ref := core.SkillRef{Provider: "claude", Scope: "user", Name: "mine"}
	detail, err := client.ReadSkill(ctx, ref)
	if err != nil || detail.Digest != claude[0].Digest || len(detail.Content) == 0 || len(detail.Files) != 1 || detail.Files[0].Path != "a.md" {
		t.Fatalf("detail: %+v %v", detail, err)
	}
	file, err := client.ReadSkillFile(ctx, ref, "a.md")
	if err != nil || string(file.Content) != "note\n" {
		t.Fatalf("file: %+v %v", file, err)
	}
	_, outside := client.ReadSkillFile(ctx, ref, "../other")
	_, absent := client.ReadSkill(ctx, core.SkillRef{Provider: "claude", Scope: "user", Name: "absent"})
	_, query := client.ListSkills(ctx, core.SkillQuery{Provider: "other"})
	_, project := client.ListSkills(ctx, core.SkillQuery{Project: "uid:"})
	for _, test := range []struct {
		err  error
		code projmux.Code
	}{
		{outside, projmux.CodeSkillTargetOutsideRoot},
		{absent, projmux.CodeSkillNotFound},
		{query, projmux.CodeSkillQueryInvalid},
	} {
		var refusal *projmux.Refusal
		if !errors.As(test.err, &refusal) || refusal.Code != test.code {
			t.Errorf("%v, want %s", test.err, test.code)
		}
	}
	if project == nil {
		t.Error("an empty Project uid was accepted")
	}
}
