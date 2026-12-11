package i18n

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestAuditGoStringsCatchesHardcodedKoreanCandidate(t *testing.T) {
	findings, err := AuditGoStrings([]AuditFile{{
		Path: "internal/app/synthetic.go",
		Source: []byte(`package app

func render() {
	println("설정 열기")
}
`),
	}}, AuditOptions{})
	if err != nil {
		t.Fatalf("AuditGoStrings returned error: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("findings = %+v, want one Korean candidate", findings)
	}
	finding := findings[0]
	if finding.Classification != StringAuditKoreanCandidate {
		t.Fatalf("classification = %q, want %q", finding.Classification, StringAuditKoreanCandidate)
	}
	if finding.Value != "설정 열기" {
		t.Fatalf("value = %q, want Korean candidate string", finding.Value)
	}
}

func TestAuditGoStringsReportsEnglishAndIgnoresLiteralsDataDebug(t *testing.T) {
	findings, err := AuditGoStrings([]AuditFile{{
		Path: "internal/app/synthetic.go",
		Source: []byte(`package app

func render(err error) {
	println("Open Settings")
	println("Enter: choose | Esc: cancel")
	println("Codex")
	println("tmux")
	println("PROJMUX_LOCALE")
	println("/tmp/projmux")
	println("debug: %s")
}
`),
	}}, AuditOptions{IncludeIgnored: true})
	if err != nil {
		t.Fatalf("AuditGoStrings returned error: %v", err)
	}

	byValue := map[string]StringAuditFinding{}
	for _, finding := range findings {
		byValue[finding.Value] = finding
	}
	if got := byValue["Open Settings"].Classification; got != StringAuditEnglishCandidate {
		t.Fatalf("Open Settings classification = %q, want %q", got, StringAuditEnglishCandidate)
	}
	if got := byValue["Enter: choose | Esc: cancel"].Classification; got != StringAuditEnglishCandidate {
		t.Fatalf("guide phrase classification = %q, want %q", got, StringAuditEnglishCandidate)
	}
	for _, value := range []string{"Codex", "tmux", "PROJMUX_LOCALE", "/tmp/projmux", "debug: %s"} {
		finding, ok := byValue[value]
		if !ok {
			t.Fatalf("missing finding for %q in %+v", value, findings)
		}
		if finding.IsCandidate() {
			t.Fatalf("%q classified as candidate: %+v", value, finding)
		}
	}
	if got := byValue["Codex"].Classification; got != StringAuditIgnoredLiteral {
		t.Fatalf("Codex classification = %q, want %q", got, StringAuditIgnoredLiteral)
	}
	if got := byValue["tmux"].Classification; got != StringAuditIgnoredLiteral {
		t.Fatalf("tmux classification = %q, want %q", got, StringAuditIgnoredLiteral)
	}
	if got := byValue["PROJMUX_LOCALE"].Classification; got != StringAuditIgnoredData {
		t.Fatalf("PROJMUX_LOCALE classification = %q, want %q", got, StringAuditIgnoredData)
	}
	if got := byValue["/tmp/projmux"].Classification; got != StringAuditIgnoredData {
		t.Fatalf("/tmp/projmux classification = %q, want %q", got, StringAuditIgnoredData)
	}
	if got := byValue["debug: %s"].Classification; got != StringAuditIgnoredDebug {
		t.Fatalf("debug classification = %q, want %q", got, StringAuditIgnoredDebug)
	}
}

func TestRuntimeGoFilesHaveNoUnapprovedKoreanStringCandidates(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	findings, err := AuditGoStringLiteralsInDir(root, RuntimeKoreanStringAuditOptions())
	if err != nil {
		t.Fatalf("AuditGoStringLiteralsInDir returned error: %v", err)
	}
	if len(findings) > 0 {
		t.Fatalf("unapproved Korean string candidates: %+v", findings)
	}
}

func TestRuntimeKoreanAuditAllowsEveryCatalogDataFileAndNothingElse(t *testing.T) {
	t.Parallel()

	filter := RuntimeKoreanStringAuditOptions().PathFilter
	for path, scanned := range map[string]bool{
		"internal/i18n/default_catalog.go":   false,
		"internal/i18n/extra_catalog.go":     false,
		"internal/i18n/formatter.go":         false,
		"internal/i18n/catalog.go":           true,
		"internal/i18n/catalog_fragments.go": true,
		"internal/i18n/sub/extra_catalog.go": true,
		"internal/app/extra_catalog.go":      true,
	} {
		if got := filter(path); got != scanned {
			t.Errorf("PathFilter(%q) = %v, want %v", path, got, scanned)
		}
	}
}

func TestAuditGoStringLiteralsInDirSkipsNestedGoModules(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	const source = `package probe

func render() {
	println("설정 열기")
}
`
	for name, content := range map[string]string{
		"go.mod":          "module example.com/root\n",
		"root.go":         source,
		"nested/go.mod":   "module example.com/nested\n",
		"nested/probe.go": source,
		"pkg/probe.go":    source,
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := AuditGoStringLiteralsInDir(root, RuntimeKoreanStringAuditOptions())
	if err != nil {
		t.Fatal(err)
	}
	want := []StringAuditFinding{
		{File: "pkg/probe.go", Line: 4, Column: 10, Value: "설정 열기", Classification: "korean-user-facing", Reason: "Korean user-facing candidate"},
		{File: "root.go", Line: 4, Column: 10, Value: "설정 열기", Classification: "korean-user-facing", Reason: "Korean user-facing candidate"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("audit findings = %+v, want %+v", got, want)
	}
}
