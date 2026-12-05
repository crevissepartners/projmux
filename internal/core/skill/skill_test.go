package skill

import (
	"errors"
	"strings"
	"testing"
)

func TestNames(t *testing.T) {
	for _, test := range []struct {
		name       string
		valid, ref bool
	}{
		{"review", true, true},
		{"go-review-2", true, true},
		{strings.Repeat("a", MaxNameLength), true, true},
		{strings.Repeat("a", MaxNameLength+1), false, true},
		{"Review", false, true},
		{"a--b", false, true},
		{"-a", false, true},
		{"a_b", false, true},
		{"plugin:skill", false, true},
		{"", false, false},
		{".", false, false},
		{"..", false, false},
		{"a/b", false, false},
		{`a\b`, false, false},
		{"a\x00b", false, false},
	} {
		if got := ValidName(test.name); got != test.valid {
			t.Errorf("ValidName(%q) = %v, want %v", test.name, got, test.valid)
		}
		if got := ValidRefName(test.name); got != test.ref {
			t.Errorf("ValidRefName(%q) = %v, want %v", test.name, got, test.ref)
		}
	}
}

func TestKeyAndDigest(t *testing.T) {
	if got := Key("claude", "user", "", "a"); got != "claude/user/a" {
		t.Errorf("Key = %q", got)
	}
	if got := Key("codex", "project", "proj-x", "a"); got != "codex/project/proj-x/a" {
		t.Errorf("Key = %q", got)
	}
	if got, want := Digest([]byte("abc")), "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"; got != want {
		t.Errorf("Digest = %q", got)
	}
}

func TestParseFrontmatter(t *testing.T) {
	for _, test := range []struct {
		name    string
		content string
		want    Frontmatter
	}{
		{"plain", "---\nname: a\ndescription: Do one thing # note\n---\nbody\n", Frontmatter{Name: "a", Description: "Do one thing"}},
		{"quoted", "---\nname: \"a\"\ndescription: 'it''s: here'\n---\n", Frontmatter{Name: "a", Description: "it's: here"}},
		{"escapes", "---\ndescription: \"say \\\"hi\\\"\"\n---\n", Frontmatter{Description: `say "hi"`}},
		{"folded", "---\ndescription: >-\n  one\n  two\n---\n", Frontmatter{Description: "one two"}},
		{"literal", "---\ndescription: |\n  one\n  two\n---\n", Frontmatter{Description: "one\ntwo"}},
		{"comment after a block", "---\ndescription: |\n  one\n# note\nname: a\n---\n", Frontmatter{Name: "a", Description: "one"}},
		{"next line", "---\ndescription:\n  one\n  two\n---\n", Frontmatter{Description: "one two"}},
		{"crlf and bom", "\ufeff---\r\nname: a\r\n---\r\n", Frontmatter{Name: "a"}},
		{"permission keys", "---\nallowed-tools: Read, Grep\nhooks:\n  PreToolUse:\n    - matcher: Bash\nshell: bash\n---\n", Frontmatter{AllowedTools: true, Hooks: true, Shell: true}},
		{"nested and flow values", "---\nallowed-tools:\n- Read\nargument-hint: [issue] [branch]\nmetadata: {a: \"}\"}\n---\n", Frontmatter{AllowedTools: true}},
		{"empty", "---\n---\n", Frontmatter{}},
	} {
		got, err := ParseFrontmatter([]byte(test.content))
		if err != nil || got != test.want {
			t.Errorf("%s: got %+v, %v; want %+v", test.name, got, err, test.want)
		}
	}
}

func TestParseFrontmatterRefusals(t *testing.T) {
	if _, err := ParseFrontmatter([]byte("# title\n")); !errors.Is(err, ErrNoFrontmatter) {
		t.Errorf("missing front matter: %v", err)
	}
	for name, content := range map[string]string{
		"unclosed":         "---\nname: a\n",
		"not a key":        "---\nsecret-body-text\n---\n",
		"stray indent":     "---\n  name: a\n---\n",
		"duplicate":        "---\nname: a\nname: b\n---\n",
		"unclosed quote":   "---\nname: \"secret\n---\n",
		"text after quote": "---\nname: \"a\" secret\n---\n",
		"unclosed bracket": "---\nallowed-tools: [Read\n---\n",
		"name is a list":   "---\nname:\n  - a\n---\n",
		"reserved start":   "---\ndescription: @secret\n---\n",
		"bad block header": "---\ndescription: |secret\n---\n",
		"not utf-8":        "---\nname: \xff\n---\n",
	} {
		got, err := ParseFrontmatter([]byte(content))
		if err == nil || got != (Frontmatter{}) {
			t.Errorf("%s: got %+v, %v", name, got, err)
			continue
		}
		if strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: error quotes content: %v", name, err)
		}
	}
}
