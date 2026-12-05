package skills

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/crevissepartners/projmux/internal/core/skill"
)

// maxAuxiliaryFiles bounds the file listing of one skill folder.
const maxAuxiliaryFiles = 1000

// entry is one scanned skill. folder is false for a legacy command file.
// content holds the entry file bytes unless failure says why it was not read.
// dir identifies the resolved skill folder that was scanned.
type entry struct {
	info    Info
	folder  bool
	dir     fs.FileInfo
	content []byte
	failure error
}

// codexName is the name Codex lists a skill under: the front matter name, or
// the folder name when there is none.
func (e entry) codexName() string {
	if e.info.Frontmatter.Name != "" {
		return e.info.Frontmatter.Name
	}
	return e.info.Name
}

// place is one location being scanned.
type place struct{ provider, scope, project string }

// collect scans the locations of provider, or of every provider when it is
// empty, then marks collisions and sorts. Names collide only within one
// provider, so the other provider's locations are not touched. uid and root add
// one Project's locations and are empty without a Project.
func (s Service) collect(ctx context.Context, provider, uid, root string) ([]entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	at, err := s.Locations()
	if err != nil {
		return nil, err
	}
	scan := &scanner{ctx: ctx}
	if provider == "" || provider == ProviderClaude {
		scan.claude(at, uid, root)
	}
	if provider == "" || provider == ProviderCodex {
		scan.codex(at, uid, root)
	}
	if scan.err != nil {
		return nil, scan.err
	}
	markCollisions(scan.entries)
	slices.SortFunc(scan.entries, compare)
	return scan.entries, ctx.Err()
}

// scanner accumulates entries and keeps the first error.
type scanner struct {
	ctx     context.Context
	entries []entry
	err     error
}

func (s *scanner) claude(at Locations, uid, root string) {
	claude := filepath.Join(at.Home, ".claude")
	s.folders(place{ProviderClaude, ScopeAdmin, ""}, filepath.Join(at.ClaudeManaged, ".claude", "skills"), ScopeSynced)
	s.folders(place{ProviderClaude, ScopeUser, ""}, filepath.Join(claude, "skills"), ScopeSynced)
	s.synced(filepath.Join(claude, "skills", ScopeSynced))
	s.plugins(ProviderClaude, filepath.Join(claude, "plugins", "cache"))
	s.commands(place{ProviderClaude, ScopeCommand, ""}, filepath.Join(claude, "commands"))
	if uid != "" {
		s.folders(place{ProviderClaude, ScopeProject, uid}, filepath.Join(root, ".claude", "skills"), ScopeSynced)
		s.commands(place{ProviderClaude, ScopeCommand, uid}, filepath.Join(root, ".claude", "commands"))
	}
}

func (s *scanner) codex(at Locations, uid, root string) {
	s.folders(place{ProviderCodex, ScopeUser, ""}, filepath.Join(at.Home, ".agents", "skills"), "")
	s.folders(place{ProviderCodex, ScopeCodexHome, ""}, filepath.Join(at.CodexHome, "skills"), "")
	s.folders(place{ProviderCodex, ScopeSystem, ""}, filepath.Join(at.CodexHome, "skills", ".system"), "")
	s.folders(place{ProviderCodex, ScopeAdmin, ""}, at.CodexAdmin, "")
	s.plugins(ProviderCodex, filepath.Join(at.CodexHome, "plugins", "cache"))
	if uid != "" {
		s.folders(place{ProviderCodex, ScopeProject, uid}, filepath.Join(root, ".agents", "skills"), "")
	}
}

// children lists the visible names of dir. A missing location, or one that is
// not a folder, is empty.
func (s *scanner) children(dir string) []string {
	if s.err == nil {
		s.err = s.ctx.Err()
	}
	if s.err != nil {
		return nil
	}
	items, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			s.err = err
		}
		return nil
	}
	var out []string
	for _, item := range items {
		if !strings.HasPrefix(item.Name(), ".") {
			out = append(out, item.Name())
		}
	}
	return out
}

// folders adds one skill per child folder of dir, skipping a reserved name.
func (s *scanner) folders(at place, dir, reserved string) {
	for _, name := range s.children(dir) {
		if name != reserved {
			s.folder(at, name, name, filepath.Join(dir, name))
		}
	}
}

// folder adds the skill at path when it has an entry file or is a broken link.
func (s *scanner) folder(at place, name, base, path string) {
	linked, err := os.Lstat(path)
	if err != nil {
		return
	}
	itemLink := linked.Mode()&fs.ModeSymlink != 0
	if !itemLink && !linked.IsDir() {
		return
	}
	if itemLink {
		target, err := os.Stat(path)
		if err != nil {
			s.broken(at, name, path, err)
			return
		}
		if !target.IsDir() {
			return
		}
	}
	main := filepath.Join(path, skill.FileName)
	file, err := os.Lstat(main)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	e := newEntry(at, name, path)
	e.folder = true
	e.info.Symlink = itemLink || err == nil && file.Mode()&fs.ModeSymlink != 0
	s.read(&e, base, main)
}

func newEntry(at place, name, path string) entry {
	info := Info{Key: skill.Key(at.provider, at.scope, at.project, name), Provider: at.provider, Scope: at.scope, Project: at.project, Name: name, Path: path, Errors: []string{}}
	switch at.scope {
	case ScopeUser, ScopeCodexHome, ScopeProject:
		info.Writable = true
	default:
		info.ReadOnlyReason = at.scope
	}
	return entry{info: info}
}

// broken keeps an item whose link target cannot be reached in the listing.
func (s *scanner) broken(at place, name, path string, err error) {
	e := newEntry(at, name, path)
	e.info.Symlink = true
	e.info.Errors = append(e.info.Errors, ErrorLinkBroken)
	e.failure = err
	s.entries = append(s.entries, e)
}

// read resolves and reads one entry file and records what is wrong with it.
// base is the folder or file name the projmux name rule applies to.
func (s *scanner) read(e *entry, base, main string) {
	defer func() {
		if !skill.ValidName(base) {
			e.info.Errors = append(e.info.Errors, ErrorNameInvalid)
		}
		s.entries = append(s.entries, *e)
	}()
	resolved, err := filepath.EvalSymlinks(e.info.Path)
	if err == nil {
		e.info.ResolvedPath = resolved
		e.dir, err = os.Stat(resolved)
	}
	if err == nil {
		e.info.ResolvedFile, err = filepath.EvalSymlinks(main)
	}
	if err != nil {
		token := ErrorUnreadable
		if errors.Is(err, fs.ErrNotExist) {
			token = ErrorLinkBroken
		}
		e.info.Errors, e.failure = append(e.info.Errors, token), err
		return
	}
	content, size, err := readBounded(os.OpenFile, e.info.ResolvedFile)
	e.info.Size = size
	if err != nil {
		token := ErrorUnreadable
		if errors.Is(err, errTooLarge) {
			token = ErrorTooLarge
			err = &Refusal{Code: CodeTooLarge, Name: e.info.Name, Detail: e.info.Key + " is larger than 64 KiB"}
		}
		e.info.Errors, e.failure = append(e.info.Errors, token), err
		return
	}
	e.content, e.info.Digest = content, skill.Digest(content)
	header, problems := headerReport(e.info.Provider, content)
	e.info.Frontmatter = header
	e.info.Errors = append(e.info.Errors, problems...)
}

// headerReport reads the front matter of an entry file and lists what the
// provider would find wrong with it.
func headerReport(provider string, content []byte) (Frontmatter, []string) {
	var problems []string
	header, err := skill.ParseFrontmatter(content)
	switch {
	case errors.Is(err, skill.ErrNoFrontmatter):
		// Every Claude key is optional; Codex requires name and description.
		if provider == ProviderCodex {
			problems = append(problems, ErrorFrontmatterMissing)
		}
		return Frontmatter{}, problems
	case err != nil:
		return Frontmatter{}, append(problems, ErrorFrontmatterInvalid+": "+err.Error())
	}
	if provider == ProviderCodex {
		if header.Name == "" {
			problems = append(problems, ErrorNameMissing)
		}
		if header.Description == "" {
			problems = append(problems, ErrorDescriptionMissing)
		}
	}
	return Frontmatter(header), problems
}

// commands adds the legacy `<name>.md` command files of dir.
func (s *scanner) commands(at place, dir string) {
	for _, file := range s.children(dir) {
		name, ok := strings.CutSuffix(file, ".md")
		if !ok || name == "" {
			continue
		}
		path := filepath.Join(dir, file)
		linked, err := os.Lstat(path)
		if err != nil {
			continue
		}
		link := linked.Mode()&fs.ModeSymlink != 0
		if link {
			target, err := os.Stat(path)
			if err != nil {
				s.broken(at, name, path, err)
				continue
			}
			if !target.Mode().IsRegular() {
				continue
			}
		} else if !linked.Mode().IsRegular() {
			continue
		}
		e := newEntry(at, name, path)
		e.info.Symlink = link
		s.read(&e, name, path)
	}
}

// grouped is a skill found under a bucket or plugin: its own name and the two
// qualified names it may be listed as.
type grouped struct{ base, short, long, path string }

// qualified adds each group member under its short name, or under its long
// name when several share the short one.
func (s *scanner) qualified(at place, found []grouped) {
	count := map[string]int{}
	for _, g := range found {
		count[g.short]++
	}
	for _, g := range found {
		name := g.short
		if count[name] > 1 {
			name = g.long
		}
		s.folder(at, name, g.base, g.path)
	}
}

// synced adds <dir>/<account bucket>/<name>.
func (s *scanner) synced(dir string) {
	var found []grouped
	for _, bucket := range s.directories(dir) {
		for _, name := range s.candidates(filepath.Join(dir, bucket)) {
			found = append(found, grouped{base: name, short: name, long: name + "@" + bucket, path: filepath.Join(dir, bucket, name)})
		}
	}
	s.qualified(place{ProviderClaude, ScopeSynced, ""}, found)
}

// plugins adds <cache>/<marketplace>/<plugin>/<version>/skills/<name>, from
// the most recently changed version of each plugin, as <plugin>:<name>.
func (s *scanner) plugins(provider, cache string) {
	var found []grouped
	for _, marketplace := range s.directories(cache) {
		for _, plugin := range s.directories(filepath.Join(cache, marketplace)) {
			dir := filepath.Join(cache, marketplace, plugin)
			version := s.newest(dir)
			if version == "" {
				continue
			}
			skills := filepath.Join(dir, version, "skills")
			for _, name := range s.candidates(skills) {
				found = append(found, grouped{base: name, short: plugin + ":" + name, long: plugin + "@" + marketplace + ":" + name, path: filepath.Join(skills, name)})
			}
		}
	}
	s.qualified(place{provider, ScopePlugin, ""}, found)
}

// directories lists the visible children of dir that are, or link to, folders.
// A dir that is itself not a folder has none.
func (s *scanner) directories(dir string) []string {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil
	}
	return slices.DeleteFunc(s.children(dir), func(name string) bool {
		info, err := os.Stat(filepath.Join(dir, name))
		return err != nil || !info.IsDir()
	})
}

// candidates lists the visible children of dir that may be skill folders:
// folders and links to them, plus links whose target cannot be reached so that
// folder reports them as broken.
func (s *scanner) candidates(dir string) []string {
	return slices.DeleteFunc(s.children(dir), func(name string) bool {
		info, err := os.Stat(filepath.Join(dir, name))
		return err == nil && !info.IsDir()
	})
}

func (s *scanner) newest(dir string) string {
	var newest string
	var at int64
	for _, name := range s.directories(dir) {
		info, err := os.Stat(filepath.Join(dir, name))
		if err == nil && (newest == "" || info.ModTime().UnixNano() >= at) {
			newest, at = name, info.ModTime().UnixNano()
		}
	}
	return newest
}

var errTooLarge = errors.New("larger than the size limit")

type opener func(string, int, os.FileMode) (*os.File, error)

// readBounded reads one regular file of at most skill.MaxFileSize bytes. It
// opens non-blocking so that a pipe left in a skill folder cannot hang it.
func readBounded(open opener, path string) ([]byte, int64, error) {
	file, err := open(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, &fs.PathError{Op: "read", Path: path, Err: errors.New("not a regular file")}
	}
	content, err := io.ReadAll(io.LimitReader(file, skill.MaxFileSize+1))
	if err != nil {
		return nil, 0, err
	}
	if len(content) > skill.MaxFileSize {
		return nil, max(info.Size(), int64(len(content))), errTooLarge
	}
	return content, int64(len(content)), nil
}

// within returns the path of target relative to root when it stays inside.
func within(root, target string) (string, bool) {
	relative, err := filepath.Rel(root, target)
	return relative, err == nil && filepath.IsLocal(relative)
}

func checkRelative(name, relative string) error {
	if relative == "" || strings.ContainsRune(relative, 0) || filepath.IsAbs(relative) ||
		slices.Contains(strings.Split(filepath.ToSlash(relative), "/"), "..") || !filepath.IsLocal(relative) {
		return &Refusal{Code: CodeTargetOutsideRoot, Name: name, Detail: "the file path must be relative to the skill folder, without .."}
	}
	return nil
}

// readInside reads root/relative only when root is still the folder that
// selected identifies and the file's real path stays inside it. The folder is
// opened once and the read goes through that handle, so neither a replaced
// folder nor a link swapped in afterwards can lead outside it.
func readInside(root string, selected fs.FileInfo, name, relative string) ([]byte, error) {
	missing := &Refusal{Code: CodeFileNotFound, Name: name, Detail: "the skill has no such file"}
	folder, err := os.OpenRoot(root)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil, missing
	}
	if err != nil {
		return nil, err
	}
	defer folder.Close()
	opened, err := folder.Stat(".")
	if err != nil {
		return nil, err
	}
	if !os.SameFile(selected, opened) {
		return nil, &Refusal{Code: CodeTargetOutsideRoot, Name: name, Detail: "the skill folder was replaced while it was read"}
	}
	target, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(relative)))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil, missing
	}
	if err != nil {
		return nil, err
	}
	local, ok := within(root, target)
	if !ok {
		return nil, &Refusal{Code: CodeTargetOutsideRoot, Name: name, Detail: "the file resolves outside the skill folder"}
	}
	if info, err := folder.Stat(local); err != nil || !info.Mode().IsRegular() {
		return nil, missing
	}
	content, _, err := readBounded(folder.OpenFile, local)
	if errors.Is(err, errTooLarge) {
		return nil, &Refusal{Code: CodeTooLarge, Name: name, Detail: "the file is larger than 64 KiB"}
	}
	return content, err
}

func isText(content []byte) bool {
	return utf8.Valid(content) && !slices.Contains(content, 0)
}

// auxiliaryFiles lists the files of a resolved skill folder except its entry
// file. It does not descend into linked folders.
func auxiliaryFiles(ctx context.Context, root string) ([]File, bool, error) {
	out := []File{}
	truncated := false
	err := filepath.WalkDir(root, func(path string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if item.IsDir() {
			if item.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		relative, ok := within(root, path)
		if !ok || relative == skill.FileName {
			return nil
		}
		if len(out) == maxAuxiliaryFiles {
			truncated = true
			return filepath.SkipAll
		}
		file := File{Path: filepath.ToSlash(relative), Symlink: item.Type()&fs.ModeSymlink != 0}
		if file.Symlink {
			target, err := filepath.EvalSymlinks(path)
			if err != nil {
				return nil
			}
			if _, inside := within(root, target); !inside {
				file.Outside = true
				out = append(out, file)
				return nil
			}
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			file.Size = info.Size()
			out = append(out, file)
		}
		return nil
	})
	return out, truncated, err
}
