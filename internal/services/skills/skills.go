// Package skills reads and writes the provider skills of Claude and Codex in
// their standard locations for the CLI and the SDK. It writes only the entry
// file of a writable skill, never runs anything and never logs content.
package skills

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/crevissepartners/projmux/internal/config"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/core/skill"
	storemetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/services/resources"
)

// Providers.
const (
	ProviderClaude = "claude"
	ProviderCodex  = "codex"
)

// Scopes. The read-only ones double as read-only reason tokens.
const (
	ScopeUser      = "user"
	ScopeCodexHome = "codexHome"
	ScopeProject   = "project"
	ScopeSynced    = "synced"
	ScopePlugin    = "plugin"
	ScopeSystem    = "system"
	ScopeAdmin     = "admin"
	ScopeCommand   = "command"
)

var (
	providers = []string{ProviderClaude, ProviderCodex}
	scopes    = []string{ScopeAdmin, ScopeUser, ScopeCodexHome, ScopeProject, ScopeSynced, ScopePlugin, ScopeSystem, ScopeCommand}
)

// Item error tokens. An entry of Info.Errors is a token, optionally followed
// by ": " and a detail that never quotes file content.
const (
	ErrorFrontmatterMissing = "frontmatter-missing"
	ErrorFrontmatterInvalid = "frontmatter-invalid"
	ErrorNameMissing        = "name-missing"
	ErrorDescriptionMissing = "description-missing"
	ErrorNameInvalid        = "name-invalid"
	ErrorTooLarge           = "too-large"
	ErrorLinkBroken         = "link-broken"
	ErrorUnreadable         = "unreadable"
)

// Refusal codes.
const (
	CodeNotFound          = "skill-not-found"
	CodeNameInvalid       = "skill-name-invalid"
	CodeTooLarge          = "skill-too-large"
	CodeTargetOutsideRoot = "skill-target-outside-root"
	CodeFileNotFound      = "skill-file-not-found"
	CodeFileNotText       = "skill-file-not-text"
	CodeQueryInvalid      = "skill-query-invalid"
	CodeAmbiguous         = "skill-ambiguous"

	CodeChanged              = "skill-changed"
	CodeExists               = "skill-exists"
	CodeReadOnly             = "skill-read-only"
	CodeNameReserved         = "skill-name-reserved"
	CodeConfirmationRequired = "skill-confirmation-required"
	CodeTrashUnavailable     = "skill-trash-unavailable"
)

// Refusal is a rejected read or change.
type Refusal struct{ Code, Name, Detail string }

func (e *Refusal) Error() string { return e.Code + ": " + e.Detail }

// ProjectError distinguishes Registry/selector errors from file errors.
type ProjectError struct{ Err error }

func (e *ProjectError) Error() string { return e.Err.Error() }
func (e *ProjectError) Unwrap() error { return e.Err }

// Frontmatter is the part of the header projmux reports. The three booleans
// say only that the permission-affecting key is present.
type Frontmatter struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	AllowedTools bool   `json:"allowedTools"`
	Hooks        bool   `json:"hooks"`
	Shell        bool   `json:"shell"`
}

// Info is one skill. Name is the folder name, or the file name of a legacy
// command. Path is the item itself (the link when it is a symlink),
// ResolvedPath its real path and ResolvedFile the real path of the bytes that
// Digest and Size describe.
type Info struct {
	Key            string      `json:"key"`
	Provider       string      `json:"provider"`
	Scope          string      `json:"scope"`
	Project        string      `json:"project,omitempty"`
	Name           string      `json:"name"`
	Path           string      `json:"path"`
	ResolvedPath   string      `json:"resolvedPath"`
	ResolvedFile   string      `json:"resolvedFile"`
	Symlink        bool        `json:"symlink"`
	Writable       bool        `json:"writable"`
	ReadOnlyReason string      `json:"readOnlyReason,omitempty"`
	Digest         string      `json:"digest"`
	Size           int64       `json:"size"`
	Frontmatter    Frontmatter `json:"frontmatter"`
	ShadowedBy     string      `json:"shadowedBy,omitempty"`
	SameName       int         `json:"sameName,omitempty"`
	Errors         []string    `json:"errors"`
}

// File is one auxiliary file of a skill folder, by slash-separated relative
// path. Outside marks a symlink that leaves the folder; it cannot be read.
type File struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Symlink bool   `json:"symlink"`
	Outside bool   `json:"outside,omitempty"`
}

// Detail is one skill with its entry file bytes and auxiliary files.
type Detail struct {
	Info
	Content        []byte `json:"content"`
	Files          []File `json:"files"`
	FilesTruncated bool   `json:"filesTruncated,omitempty"`
}

// FileContent is one text file of a skill.
type FileContent struct {
	Key     string `json:"key"`
	Path    string `json:"path"`
	Content []byte `json:"content"`
	Digest  string `json:"digest"`
	Size    int64  `json:"size"`
}

// Query filters a listing. Empty fields match everything. Project is one exact
// Project ref (name or uid:) and adds that Project's skills.
type Query struct{ Provider, Scope, Project string }

// Ref selects one skill. Project is required for scope project, selects a
// Project's command for scope command, and must be empty otherwise.
type Ref struct{ Provider, Scope, Project, Name string }

// Locations are the provider roots. All paths are absolute.
type Locations struct {
	Home      string
	CodexHome string
	// ClaudeManaged holds the managed (enterprise) .claude folder.
	ClaudeManaged string
	// CodexAdmin is the administrator skills folder.
	CodexAdmin string
}

// DefaultLocations builds the standard roots from a home directory and the
// CODEX_HOME value, empty meaning <home>/.codex.
func DefaultLocations(home, codexHome string) (Locations, error) {
	if home == "" {
		return Locations{}, config.ErrHomeDirRequired
	}
	if codexHome == "" {
		codexHome = filepath.Join(home, ".codex")
	}
	if !filepath.IsAbs(home) || !filepath.IsAbs(codexHome) {
		return Locations{}, errors.New("skills: HOME and CODEX_HOME must be absolute")
	}
	managed := "/etc/claude-code"
	if runtime.GOOS == "darwin" {
		managed = "/Library/Application Support/ClaudeCode"
	}
	return Locations{Home: home, CodexHome: codexHome, ClaudeManaged: managed, CodexAdmin: "/etc/codex/skills"}, nil
}

// Service resolves explicit paths per operation, without global state.
type Service struct {
	Locations     func() (Locations, error)
	RegistryPaths func() (config.Paths, error)

	// Test seams, nil outside tests: beforeCommit runs after the checks of a
	// change and before the final recheck, beforeMode runs after a create made
	// a folder and before it sets its mode, and rename moves a folder into the
	// trash.
	beforeCommit func()
	beforeMode   func(relative string)
	rename       func(from *os.File, name string, to *os.File, destination string) error
}

// project resolves one exact Project ref to its UID and root.
func (s Service) project(ref string) (uid, root string, err error) {
	if ref == "" {
		return "", "", nil
	}
	parsed, err := selector.ParseRef(metadata.KindProject, ref)
	if err != nil {
		return "", "", &ProjectError{err}
	}
	paths, err := s.RegistryPaths()
	if err != nil {
		return "", "", &ProjectError{err}
	}
	registry, err := storemetadata.NewDefaultStore(paths).LoadReadOnly()
	if err != nil {
		return "", "", &ProjectError{&resources.Failure{Code: "registry-unavailable", Cause: err}}
	}
	query := selector.Query{Project: &parsed}
	resolved, err := selector.New(registry).ResolveProjects(query)
	if err == nil {
		err = selector.Enforce(selector.Target{Verb: selector.VerbDescribe, Kind: metadata.KindProject}, selector.DescribeSelector(query), resolved)
	}
	if err != nil {
		return "", "", &ProjectError{err}
	}
	uid = resolved.Matches[0].UID
	if project, ok := registry.Project(uid); ok {
		root = project.Spec.Root
	}
	if !filepath.IsAbs(root) {
		return "", "", &Refusal{Code: CodeQueryInvalid, Name: ref, Detail: "the Project has no absolute root"}
	}
	return uid, root, nil
}

// CheckFilter refuses a provider or scope outside the closed sets and names the
// given value. Empty values are accepted.
func CheckFilter(provider, scope string) error {
	if provider != "" && !slices.Contains(providers, provider) {
		return &Refusal{Code: CodeQueryInvalid, Detail: fmt.Sprintf("provider must be claude or codex, got %q", provider)}
	}
	if scope != "" && !slices.Contains(scopes, scope) {
		return &Refusal{Code: CodeQueryInvalid, Detail: fmt.Sprintf("scope must be user, codexHome, project, synced, plugin, system, admin or command, got %q", scope)}
	}
	return nil
}

// List returns matching skills sorted by provider, scope and name. Collision
// marks are computed over every location of a provider before filtering by
// scope; a provider filter scans only that provider's locations.
func (s Service) List(ctx context.Context, query Query) ([]Info, error) {
	if err := CheckFilter(query.Provider, query.Scope); err != nil {
		return nil, err
	}
	if query.Scope == ScopeProject && query.Project == "" {
		return nil, &Refusal{Code: CodeQueryInvalid, Detail: "scope project requires a Project"}
	}
	uid, root, err := s.project(query.Project)
	if err != nil {
		return nil, err
	}
	entries, err := s.collect(ctx, query.Provider, uid, root)
	if err != nil {
		return nil, err
	}
	out := []Info{}
	for _, e := range entries {
		if (query.Provider == "" || e.info.Provider == query.Provider) && (query.Scope == "" || e.info.Scope == query.Scope) {
			out = append(out, e.info)
		}
	}
	return out, nil
}

// checkRef refuses a ref that cannot name one skill.
func checkRef(ref Ref) error {
	if ref.Provider == "" || ref.Scope == "" {
		return &Refusal{Code: CodeQueryInvalid, Name: ref.Name, Detail: "a skill needs a provider and a scope"}
	}
	if err := CheckFilter(ref.Provider, ref.Scope); err != nil {
		return err
	}
	if !skill.ValidRefName(ref.Name) {
		return &Refusal{Code: CodeNameInvalid, Name: ref.Name, Detail: "a skill name is one path element"}
	}
	switch {
	case ref.Scope == ScopeProject && ref.Project == "":
		return &Refusal{Code: CodeQueryInvalid, Name: ref.Name, Detail: "scope project requires a Project"}
	case ref.Project != "" && ref.Scope != ScopeProject && ref.Scope != ScopeCommand:
		return &Refusal{Code: CodeQueryInvalid, Name: ref.Name, Detail: "only scope project and command take a Project"}
	}
	return nil
}

// find resolves one exact ref to one scanned entry.
func (s Service) find(ctx context.Context, ref Ref) (entry, error) {
	if err := checkRef(ref); err != nil {
		return entry{}, err
	}
	uid, root, err := s.project(ref.Project)
	if err != nil {
		return entry{}, err
	}
	entries, err := s.collect(ctx, ref.Provider, uid, root)
	if err != nil {
		return entry{}, err
	}
	var found []entry
	for _, e := range entries {
		if e.info.Provider == ref.Provider && e.info.Scope == ref.Scope && e.info.Project == uid && e.info.Name == ref.Name {
			found = append(found, e)
		}
	}
	key := skill.Key(ref.Provider, ref.Scope, uid, ref.Name)
	switch len(found) {
	case 0:
		return entry{}, &Refusal{Code: CodeNotFound, Name: ref.Name, Detail: key + " does not exist"}
	case 1:
		return found[0], nil
	}
	return entry{}, &Refusal{Code: CodeAmbiguous, Name: ref.Name, Detail: key + " names more than one skill"}
}

// Read returns one skill with the exact entry file bytes its digest covers.
func (s Service) Read(ctx context.Context, ref Ref) (Detail, error) {
	e, err := s.find(ctx, ref)
	if err != nil {
		return Detail{}, err
	}
	if e.failure != nil {
		return Detail{}, e.failure
	}
	out := Detail{Info: e.info, Content: e.content, Files: []File{}}
	if e.folder {
		out.Files, out.FilesTruncated, err = auxiliaryFiles(ctx, e.info.ResolvedPath)
		if err != nil {
			return Detail{}, err
		}
	}
	return out, nil
}

// ReadFile returns one text file of a skill by its path relative to the skill
// folder. SKILL.md is the entry file, wherever its own link points; any other
// path must stay inside the folder after symlinks are resolved.
func (s Service) ReadFile(ctx context.Context, ref Ref, relative string) (FileContent, error) {
	if err := checkRelative(ref.Name, relative); err != nil {
		return FileContent{}, err
	}
	e, err := s.find(ctx, ref)
	if err != nil {
		return FileContent{}, err
	}
	relative = filepath.ToSlash(filepath.Clean(relative))
	var content []byte
	switch {
	// An item that could not be resolved has no folder to read from.
	case e.info.ResolvedPath == "" || e.folder && relative == skill.FileName:
		if e.failure != nil {
			return FileContent{}, e.failure
		}
		content = e.content
	case !e.folder:
		return FileContent{}, &Refusal{Code: CodeFileNotFound, Name: ref.Name, Detail: "a legacy command has no auxiliary files"}
	default:
		content, err = readInside(e.info.ResolvedPath, e.dir, ref.Name, relative)
		if err != nil {
			return FileContent{}, err
		}
	}
	if !isText(content) {
		return FileContent{}, &Refusal{Code: CodeFileNotText, Name: ref.Name, Detail: "the file is not UTF-8 text"}
	}
	return FileContent{Key: e.info.Key, Path: relative, Content: content, Digest: skill.Digest(content), Size: int64(len(content))}, nil
}

// markCollisions applies Claude's precedence and counts Codex's duplicates.
func markCollisions(entries []entry) {
	winners := map[string]int{}
	counts := map[string]int{}
	for i, e := range entries {
		if e.failure != nil {
			continue
		}
		switch e.info.Provider {
		case ProviderClaude:
			rank, ok := claudeRank(e.info)
			if !ok {
				continue
			}
			if j, taken := winners[e.info.Name]; taken {
				if previous, _ := claudeRank(entries[j].info); previous <= rank {
					continue
				}
			}
			winners[e.info.Name] = i
		case ProviderCodex:
			if e.info.Scope != ScopePlugin {
				counts[e.codexName()]++
			}
		}
	}
	for i := range entries {
		info := &entries[i].info
		switch info.Provider {
		case ProviderClaude:
			if _, ok := claudeRank(*info); !ok {
				continue
			}
			if j, taken := winners[info.Name]; taken && j != i {
				info.ShadowedBy = entries[j].info.Key
			}
		case ProviderCodex:
			if n := counts[entries[i].codexName()]; entries[i].failure == nil && info.Scope != ScopePlugin && n > 1 {
				info.SameName = n
			}
		}
	}
}

// claudeRank orders the places that share one name space: enterprise, user,
// project, and any skill before a legacy command. Plugin and synced skills are
// outside it.
func claudeRank(info Info) (int, bool) {
	switch info.Scope {
	case ScopeAdmin:
		return 0, true
	case ScopeUser:
		return 1, true
	case ScopeProject:
		return 2, true
	case ScopeCommand:
		if info.Project == "" {
			return 3, true
		}
		return 4, true
	}
	return 0, false
}

func compare(a, b entry) int {
	return cmp.Or(
		cmp.Compare(a.info.Provider, b.info.Provider),
		cmp.Compare(slices.Index(scopes, a.info.Scope), slices.Index(scopes, b.info.Scope)),
		cmp.Compare(a.info.Project, b.info.Project),
		cmp.Compare(a.info.Name, b.info.Name),
		cmp.Compare(a.info.Path, b.info.Path),
	)
}
