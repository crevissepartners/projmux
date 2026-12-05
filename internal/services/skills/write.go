package skills

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/crevissepartners/projmux/internal/core/skill"
)

// Change actions.
const (
	ActionCreate = "create"
	ActionUpdate = "update"
)

const (
	// trashFolder holds deleted skill folders under the projmux state folder.
	trashFolder = "skill-trash"
	// newDirMode and newFileMode are what a create gives what it makes.
	newDirMode  = fs.FileMode(0o755)
	newFileMode = fs.FileMode(0o644)
	keptModes   = fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky
)

// Plan is what a write of the given content would do. ResolvedPath is the real
// place a link-through write must confirm: the linked SKILL.md target file, or
// else the skill folder. ConfirmationRequired and TargetConfirmationRequired
// say which confirmations Write asks for.
type Plan struct {
	Key                        string      `json:"key"`
	Provider                   string      `json:"provider"`
	Scope                      string      `json:"scope"`
	Project                    string      `json:"project,omitempty"`
	Name                       string      `json:"name"`
	Action                     string      `json:"action"`
	Path                       string      `json:"path"`
	ResolvedPath               string      `json:"resolvedPath"`
	Symlink                    bool        `json:"symlink"`
	CurrentDigest              string      `json:"currentDigest,omitempty"`
	Digest                     string      `json:"digest"`
	Size                       int64       `json:"size"`
	Frontmatter                Frontmatter `json:"frontmatter"`
	Errors                     []string    `json:"errors"`
	Escalations                []string    `json:"escalations"`
	ConfirmationRequired       bool        `json:"confirmationRequired"`
	TargetConfirmationRequired bool        `json:"targetConfirmationRequired"`
}

// WriteOptions guard one write. ExpectedDigest is empty to create and the
// digest last read to update. Confirm accepts the listed escalations and
// ConfirmTarget names the resolved path of a write that goes through a link.
type WriteOptions struct {
	ExpectedDigest string
	Confirm        bool
	ConfirmTarget  string
}

// WriteResult describes the entry file a write stored.
type WriteResult struct {
	Key          string `json:"key"`
	Action       string `json:"action"`
	Path         string `json:"path"`
	ResolvedPath string `json:"resolvedPath"`
	Digest       string `json:"digest"`
	Size         int64  `json:"size"`
}

// DeleteResult describes one deletion. LinkOnly means the skill folder was a
// link, only the link was removed and ResolvedPath still holds its files.
// Otherwise the folder now is at TrashPath.
type DeleteResult struct {
	Key          string `json:"key"`
	Path         string `json:"path"`
	ResolvedPath string `json:"resolvedPath"`
	LinkOnly     bool   `json:"linkOnly"`
	TrashPath    string `json:"trashPath,omitempty"`
}

// change is one checked write. dir is the location folder; anchor and missing
// are set for a create, current for an update.
type change struct {
	plan    Plan
	dir     string
	anchor  string
	missing []string
	current entry
}

// Preview applies the checks of Write to content without writing anything. The
// confirmations Write asks for are reported instead of refused. It reserves
// nothing.
func (s Service) Preview(ctx context.Context, ref Ref, content []byte, expectedDigest string) (Plan, error) {
	c, err := s.plan(ctx, ref, content, expectedDigest)
	return c.plan, err
}

// Write creates a skill, or replaces the entry file of one whose current bytes
// still have the expected digest. A refusal writes nothing.
func (s Service) Write(ctx context.Context, ref Ref, content []byte, options WriteOptions) (WriteResult, error) {
	c, err := s.plan(ctx, ref, content, options.ExpectedDigest)
	if err != nil {
		return WriteResult{}, err
	}
	if err := confirmations(c.plan, options); err != nil {
		return WriteResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return WriteResult{}, err
	}
	if c.plan.Action == ActionCreate {
		err = s.create(c, content)
	} else {
		err = s.update(c, content)
	}
	if err != nil {
		return WriteResult{}, err
	}
	p := c.plan
	return WriteResult{Key: p.Key, Action: p.Action, Path: p.Path, ResolvedPath: p.ResolvedPath, Digest: p.Digest, Size: p.Size}, nil
}

func confirmations(plan Plan, options WriteOptions) error {
	var needed []string
	// A given target must be the real one even when none is required.
	if plan.TargetConfirmationRequired && options.ConfirmTarget == "" || options.ConfirmTarget != "" && options.ConfirmTarget != plan.ResolvedPath {
		needed = append(needed, fmt.Sprintf("confirm the resolved target %q", plan.ResolvedPath))
	}
	if plan.ConfirmationRequired && !options.Confirm {
		needed = append(needed, "confirm what it adds ("+strings.Join(plan.Escalations, ", ")+")")
	}
	if len(needed) == 0 {
		return nil
	}
	return &Refusal{Code: CodeConfirmationRequired, Name: plan.Name, Detail: plan.Key + ": " + strings.Join(needed, " and ") + "; nothing was written"}
}

// CheckChange refuses a ref that no change may select, without reading any
// file, so that a caller can refuse before it reads the new content.
func CheckChange(ref Ref) error {
	if err := checkRef(ref); err != nil {
		return err
	}
	switch ref.Scope {
	case ScopeUser, ScopeProject:
		return nil
	case ScopeCodexHome:
		if ref.Provider != ProviderCodex {
			return &Refusal{Code: CodeQueryInvalid, Name: ref.Name, Detail: "only codex has scope codexHome"}
		}
		return nil
	}
	return &Refusal{Code: CodeReadOnly, Name: ref.Name, Detail: "scope " + ref.Scope + " is read-only: " + ref.Scope}
}

// selected is the scanned state one change starts from.
type selected struct {
	at        Locations
	uid, root string
	entries   []entry
	matches   []entry
	key       string
}

func (s Service) selectChange(ctx context.Context, ref Ref) (selected, error) {
	var out selected
	var err error
	if out.uid, out.root, err = s.project(ref.Project); err != nil {
		return out, err
	}
	if out.at, err = s.Locations(); err != nil {
		return out, err
	}
	if out.entries, err = s.collect(ctx, ref.Provider, out.uid, out.root); err != nil {
		return out, err
	}
	for _, e := range out.entries {
		if e.info.Provider == ref.Provider && e.info.Scope == ref.Scope && e.info.Project == out.uid && e.info.Name == ref.Name {
			out.matches = append(out.matches, e)
		}
	}
	out.key = skill.Key(ref.Provider, ref.Scope, out.uid, ref.Name)
	if len(out.matches) > 1 {
		return out, &Refusal{Code: CodeAmbiguous, Name: ref.Name, Detail: out.key + " names more than one skill"}
	}
	return out, nil
}

// existing returns the one skill an update or delete names, still having the
// expected digest.
func (s selected) existing(name, expectedDigest string) (entry, error) {
	if len(s.matches) == 0 {
		return entry{}, &Refusal{Code: CodeNotFound, Name: name, Detail: s.key + " does not exist"}
	}
	e := s.matches[0]
	if e.failure != nil {
		return entry{}, e.failure
	}
	if e.info.Digest != expectedDigest {
		return entry{}, changed(name, s.key)
	}
	return e, nil
}

func changed(name, key string) error {
	return &Refusal{Code: CodeChanged, Name: name, Detail: key + " is not what was read; nothing was changed"}
}

func moved(name, key string) error {
	return &Refusal{Code: CodeTargetOutsideRoot, Name: name, Detail: key + " no longer resolves to the checked folder; nothing was changed"}
}

// location returns the folder holding the skills of a writable scope and the
// base below which a link on the way has to be confirmed.
func location(at Locations, provider, scope, root string) (base, dir string) {
	switch {
	case scope == ScopeProject && provider == ProviderClaude:
		return root, filepath.Join(root, ".claude", "skills")
	case scope == ScopeProject:
		return root, filepath.Join(root, ".agents", "skills")
	case scope == ScopeCodexHome:
		return at.CodexHome, filepath.Join(at.CodexHome, "skills")
	case provider == ProviderClaude:
		return at.Home, filepath.Join(at.Home, ".claude", "skills")
	}
	return at.Home, filepath.Join(at.Home, ".agents", "skills")
}

// unlinked is where dir/name really is when nothing below base is a link.
func unlinked(base, dir, name string) (string, error) {
	real, err := filepath.EvalSymlinks(base)
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(base, dir)
	if err != nil {
		return "", err
	}
	return filepath.Join(real, relative, name), nil
}

// maxLinks is how many links settled follows in one path.
const maxLinks = 40

// settled is where dir is or would be made, so that a place which does not
// exist yet is compared too. It follows the absolute dir one name at a time, as
// the file system does: a link is replaced by its target before any ".." after
// it applies. A name that is missing, not a link or below a file is kept as
// written. More than maxLinks links, or any other failure to read a name,
// leaves the place unknown and is an error.
func settled(dir string) (string, error) {
	separator := string(filepath.Separator)
	resolved := separator
	rest := strings.Split(dir, separator)
	for links := 0; len(rest) > 0; {
		part := rest[0]
		rest = rest[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			resolved = filepath.Dir(resolved)
			continue
		}
		next := filepath.Join(resolved, part)
		target, err := os.Readlink(next)
		switch {
		case err == nil:
			if links == maxLinks {
				return "", fmt.Errorf("%q passes through more than %d links", dir, maxLinks)
			}
			links++
			if filepath.IsAbs(target) {
				resolved = separator
			}
			rest = append(strings.Split(target, separator), rest...)
			continue
		case !errors.Is(err, syscall.EINVAL) && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR):
			return "", err
		}
		resolved = next
	}
	return resolved, nil
}

// readOnlyTarget refuses a real path inside a location projmux never writes,
// which a link in a writable location could otherwise reach. It also refuses
// when such a location cannot be resolved, since path cannot be compared then.
func readOnlyTarget(at Locations, root, name, path string) error {
	claude := filepath.Join(at.Home, ".claude")
	places := []struct{ reason, dir string }{
		{ScopeSynced, filepath.Join(claude, "skills", ScopeSynced)},
		{ScopePlugin, filepath.Join(claude, "plugins")},
		{ScopeAdmin, filepath.Join(at.ClaudeManaged, ".claude")},
		{ScopeCommand, filepath.Join(claude, "commands")},
		{ScopeSystem, filepath.Join(at.CodexHome, "skills", ".system")},
		{ScopePlugin, filepath.Join(at.CodexHome, "plugins")},
		{ScopeAdmin, at.CodexAdmin},
	}
	if root != "" {
		places = append(places, struct{ reason, dir string }{ScopeCommand, filepath.Join(root, ".claude", "commands")})
	}
	var unresolved error
	for _, place := range places {
		if !filepath.IsAbs(place.dir) {
			continue
		}
		resolved, err := settled(place.dir)
		if err != nil {
			// A later place may still hold path, which says more.
			if unresolved == nil {
				unresolved = &Refusal{Code: CodeTargetOutsideRoot, Name: name, Detail: fmt.Sprintf("the read-only location %q (%s) cannot be resolved, so %q cannot be checked against it: %v", place.dir, place.reason, path, err)}
			}
			continue
		}
		if _, inside := within(resolved, path); inside {
			return &Refusal{Code: CodeReadOnly, Name: name, Detail: fmt.Sprintf("%q is in a read-only location: %s", path, place.reason)}
		}
	}
	return unresolved
}

func (s Service) plan(ctx context.Context, ref Ref, content []byte, expectedDigest string) (change, error) {
	if err := CheckChange(ref); err != nil {
		return change{}, err
	}
	if len(content) > skill.MaxFileSize {
		return change{}, &Refusal{Code: CodeTooLarge, Name: ref.Name, Detail: "the content is larger than 64 KiB"}
	}
	if !isText(content) {
		return change{}, &Refusal{Code: CodeFileNotText, Name: ref.Name, Detail: "the content is not UTF-8 text"}
	}
	state, err := s.selectChange(ctx, ref)
	if err != nil {
		return change{}, err
	}
	var c change
	var before []byte
	_, c.dir = location(state.at, ref.Provider, ref.Scope, state.root)
	if expectedDigest == "" {
		err = planCreate(&c, ref, state)
	} else {
		err = planUpdate(&c, ref, state, expectedDigest)
		before = c.current.content
	}
	if err != nil {
		return change{}, err
	}
	p := &c.plan
	p.Key, p.Provider, p.Scope, p.Project, p.Name = state.key, ref.Provider, ref.Scope, state.uid, ref.Name
	p.Digest, p.Size = skill.Digest(content), int64(len(content))
	var problems []string
	p.Frontmatter, problems = headerReport(ref.Provider, content)
	if !skill.ValidName(ref.Name) {
		problems = append(problems, ErrorNameInvalid)
	}
	p.Errors = append([]string{}, problems...)
	p.Escalations = skill.Escalations(before, content)
	p.ConfirmationRequired = len(p.Escalations) > 0
	return c, nil
}

func planCreate(c *change, ref Ref, state selected) error {
	exists := func(detail string) error {
		return &Refusal{Code: CodeExists, Name: ref.Name, Detail: detail}
	}
	if len(state.matches) != 0 {
		return exists(fmt.Sprintf("%s already exists at %q", state.key, state.matches[0].info.Path))
	}
	if ref.Scope == ScopeCodexHome {
		return &Refusal{Code: CodeQueryInvalid, Name: ref.Name, Detail: "new Codex user skills are created with scope user"}
	}
	if !skill.ValidName(ref.Name) {
		return &Refusal{Code: CodeNameInvalid, Name: ref.Name, Detail: "a new skill name is lowercase letters, digits and single hyphens, at most 64 bytes (projmux limit)"}
	}
	if ref.Provider == ProviderClaude && ref.Name == ScopeSynced {
		return &Refusal{Code: CodeNameReserved, Name: ref.Name, Detail: "Claude keeps synced skills in the folder of that name"}
	}
	// Codex lists both of its user places and merges nothing.
	if ref.Provider == ProviderCodex && ref.Scope == ScopeUser {
		other := filepath.Join(state.at.CodexHome, "skills", ref.Name)
		if _, err := os.Lstat(other); err == nil {
			return exists(fmt.Sprintf("Codex already has %q at %q", ref.Name, other))
		} else if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return err
		}
		if i := slices.IndexFunc(state.entries, func(e entry) bool { return e.info.Scope == ScopeCodexHome && e.codexName() == ref.Name }); i >= 0 {
			return exists(fmt.Sprintf("Codex already has %q at %q", ref.Name, state.entries[i].info.Path))
		}
	}

	base, dir := location(state.at, ref.Provider, ref.Scope, state.root)
	existing := dir
	for {
		info, err := os.Stat(existing)
		if err == nil {
			if !info.IsDir() {
				return exists(fmt.Sprintf("%q is not a folder", existing))
			}
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if _, err := os.Lstat(existing); err == nil {
			return &Refusal{Code: CodeTargetOutsideRoot, Name: ref.Name, Detail: fmt.Sprintf("%q is a broken link", existing)}
		}
		if existing == base {
			return &Refusal{Code: CodeQueryInvalid, Name: ref.Name, Detail: fmt.Sprintf("%q does not exist", base)}
		}
		c.missing = append([]string{filepath.Base(existing)}, c.missing...)
		existing = filepath.Dir(existing)
	}
	anchor, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return err
	}
	c.anchor = anchor
	destination := filepath.Join(append(append([]string{anchor}, c.missing...), ref.Name)...)
	if _, err := os.Lstat(destination); err == nil {
		return exists(fmt.Sprintf("%q already exists", destination))
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	direct, err := unlinked(base, dir, ref.Name)
	if err != nil {
		return err
	}
	c.plan.Action = ActionCreate
	c.plan.Path, c.plan.ResolvedPath = filepath.Join(dir, ref.Name), destination
	c.plan.Symlink = destination != direct
	c.plan.TargetConfirmationRequired = c.plan.Symlink
	// The base itself can lie in a read-only place without any link below it.
	return readOnlyTarget(state.at, state.root, ref.Name, destination)
}

func planUpdate(c *change, ref Ref, state selected, expectedDigest string) error {
	e, err := state.existing(ref.Name, expectedDigest)
	if err != nil {
		return err
	}
	base, dir := location(state.at, ref.Provider, ref.Scope, state.root)
	direct, err := unlinked(base, dir, ref.Name)
	if err != nil {
		return err
	}
	target := e.info.ResolvedPath
	fileLinked := e.info.ResolvedFile != filepath.Join(e.info.ResolvedPath, skill.FileName)
	if fileLinked {
		target = e.info.ResolvedFile
	}
	c.current = e
	c.plan.Action = ActionUpdate
	c.plan.Path, c.plan.ResolvedPath = e.info.Path, target
	c.plan.CurrentDigest = e.info.Digest
	c.plan.Symlink = fileLinked || e.info.ResolvedPath != direct
	c.plan.TargetConfirmationRequired = c.plan.Symlink
	return readOnlyTarget(state.at, state.root, ref.Name, e.info.ResolvedFile)
}

// sameFolder reports whether path still names the folder the handle holds.
func sameFolder(path string, held *os.Root) bool {
	now, err := os.Stat(path)
	if err != nil {
		return false
	}
	opened, err := held.Stat(".")
	return err == nil && os.SameFile(now, opened)
}

// unchanged reports whether file in folder still holds the bytes of digest.
func unchanged(folder *os.Root, file, digest string) bool {
	content, _, err := readBounded(folder.OpenFile, file)
	return err == nil && skill.Digest(content) == digest
}

// writeTemp stores content beside file with the given mode and returns the
// temporary name. Nothing is left behind on error.
func writeTemp(folder *os.Root, file string, content []byte, mode fs.FileMode) (name string, err error) {
	name = "." + file + "." + rand.Text() + ".tmp"
	out, err := folder.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	_, err = out.Write(content)
	if err == nil {
		err = out.Sync()
	}
	if err == nil {
		err = out.Chmod(mode)
	}
	if err = errors.Join(err, out.Close()); err != nil {
		return "", errors.Join(err, folder.Remove(name))
	}
	return name, nil
}

// syncFolder asks for the folder entry change to reach the disk. Not every file
// system allows it, and the change has already happened.
func syncFolder(folder *os.Root) {
	if dir, err := folder.Open("."); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
}

// update replaces the entry file through one handle on the folder that holds
// its bytes, so a linked SKILL.md stays a link.
func (s Service) update(c change, content []byte) error {
	p, e := c.plan, c.current
	path, file := filepath.Dir(e.info.ResolvedFile), filepath.Base(e.info.ResolvedFile)
	folder, err := os.OpenRoot(path)
	if errors.Is(err, fs.ErrNotExist) {
		return changed(p.Name, p.Key)
	}
	if err != nil {
		return err
	}
	defer folder.Close()
	info, err := folder.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || !unchanged(folder, file, p.CurrentDigest) {
		return changed(p.Name, p.Key)
	}
	temp, err := writeTemp(folder, file, content, info.Mode()&keptModes)
	if err != nil {
		return err
	}
	// After the rename there is nothing left under the temporary name.
	defer func() { _ = folder.Remove(temp) }()
	if s.beforeCommit != nil {
		s.beforeCommit()
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(e.info.Path, skill.FileName))
	if err != nil {
		return changed(p.Name, p.Key)
	}
	if resolved != e.info.ResolvedFile || !sameFolder(path, folder) {
		return moved(p.Name, p.Key)
	}
	if !unchanged(folder, file, p.CurrentDigest) {
		return changed(p.Name, p.Key)
	}
	if err := folder.Rename(temp, file); err != nil {
		return err
	}
	syncFolder(folder)
	return nil
}

// create makes the skill folder and its entry file inside one handle on the
// nearest folder that already exists.
func (s Service) create(c change, content []byte) (err error) {
	p := c.plan
	exists := &Refusal{Code: CodeExists, Name: p.Name, Detail: fmt.Sprintf("%q already exists", p.ResolvedPath)}
	anchor, err := os.OpenRoot(c.anchor)
	if err != nil {
		return err
	}
	defer anchor.Close()
	var made madeFolders
	defer func() {
		if err != nil {
			err = leftBehind(err, c.anchor, made.remove(anchor))
		}
	}()
	relative := "."
	for _, part := range c.missing {
		relative = filepath.Join(relative, part)
		switch err := anchor.Mkdir(relative, newDirMode); {
		case err == nil:
			parent, err := s.setMode(anchor, relative, made.add(anchor, relative), p)
			if err != nil {
				return err
			}
			_ = parent.Close()
		case !errors.Is(err, fs.ErrExist):
			return err
		}
	}
	relative = filepath.Join(relative, p.Name)
	if err := anchor.Mkdir(relative, newDirMode); errors.Is(err, fs.ErrExist) {
		return exists
	} else if err != nil {
		return err
	}
	first := made.add(anchor, relative)
	// The handle the mode was set through is the one that publishes.
	folder, err := s.setMode(anchor, relative, first, p)
	if err != nil {
		return err
	}
	defer folder.Close()
	if s.beforeCommit != nil {
		s.beforeCommit()
	}
	temp, err := writeTemp(folder, skill.FileName, content, newFileMode)
	if err != nil {
		return err
	}
	defer func() { _ = folder.Remove(temp) }()
	if held, err := folder.Stat("."); err != nil || !os.SameFile(first, held) {
		return moved(p.Name, p.Key)
	}
	if resolved, err := filepath.EvalSymlinks(filepath.Join(c.dir, p.Name)); err != nil || resolved != p.ResolvedPath || !sameFolder(resolved, folder) {
		return moved(p.Name, p.Key)
	}
	// A hard link publishes only while nothing has the name, in one step. The
	// temporary name goes with the deferred removal. A file system without
	// hard links refuses; a rename could replace another writer's file.
	if err := folder.Link(temp, skill.FileName); errors.Is(err, fs.ErrExist) {
		return exists
	} else if err != nil {
		return fmt.Errorf("publish %s without replacing, nothing was created: %w", p.Key, err)
	}
	syncFolder(folder)
	return nil
}

// setMode gives the folder a create made the same mode under every umask. It
// works through a handle checked to be that folder, never on its name, so
// whatever took the name keeps its mode. It returns that handle for the caller
// to use and close. A folder it cannot open is refused.
func (s Service) setMode(anchor *os.Root, relative string, made fs.FileInfo, p Plan) (*os.Root, error) {
	if s.beforeMode != nil {
		s.beforeMode(relative)
	}
	// With "." last, the name itself is opened only as a folder, so a pipe
	// under it cannot hold the open.
	folder, err := anchor.OpenRoot(relative + string(filepath.Separator) + ".")
	if errors.Is(err, fs.ErrPermission) {
		return nil, fmt.Errorf("set the mode of the new folder of %s: %w", p.Key, err)
	} else if err != nil {
		return nil, moved(p.Name, p.Key)
	}
	if err := chmodHeld(folder, made, p); err != nil {
		_ = folder.Close()
		return nil, err
	}
	return folder, nil
}

// chmodHeld sets the mode of the folder a handle holds if it is the one made.
func chmodHeld(folder *os.Root, made fs.FileInfo, p Plan) error {
	dir, err := folder.Open(".")
	if err != nil {
		return fmt.Errorf("set the mode of the new folder of %s: %w", p.Key, err)
	}
	defer dir.Close()
	if now, err := dir.Stat(); err != nil || made == nil || !os.SameFile(made, now) {
		return moved(p.Name, p.Key)
	}
	return dir.Chmod(newDirMode)
}

// madeFolders are the folders one create made, outermost first, each with the
// identity it had when made.
type madeFolders []struct {
	relative string
	info     fs.FileInfo
}

func (m *madeFolders) add(anchor *os.Root, relative string) fs.FileInfo {
	info, err := anchor.Lstat(relative)
	if err != nil {
		info = nil
	}
	*m = append(*m, struct {
		relative string
		info     fs.FileInfo
	}{relative, info})
	return info
}

// remove takes back, innermost first, every folder that is still the one made
// and is empty. It never removes a file or a link. The identity check and the
// removal are two steps, so another empty folder put under the name in between
// can be removed. It returns the innermost name it had to leave.
func (m madeFolders) remove(anchor *os.Root) (left string) {
	for _, folder := range slices.Backward(m) {
		now, err := anchor.Lstat(folder.relative)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err == nil && folder.info != nil && os.SameFile(folder.info, now) && removeEmpty(anchor, folder.relative) == nil {
			continue
		}
		if left == "" {
			left = folder.relative
		}
	}
	return left
}

// removeEmpty removes relative only if it is an empty folder.
func removeEmpty(anchor *os.Root, relative string) error {
	parent, err := anchor.Open(filepath.Dir(relative))
	if err != nil {
		return err
	}
	defer parent.Close()
	return unix.Unlinkat(int(parent.Fd()), filepath.Base(relative), unix.AT_REMOVEDIR) // #nosec G115 -- file descriptors fit in int
}

// leftBehind adds to a failed create the place it could not take back.
func leftBehind(err error, anchor, relative string) error {
	if relative == "" {
		return err
	}
	note := fmt.Sprintf("; %q was left in place", filepath.Join(anchor, relative))
	var refusal *Refusal
	if errors.As(err, &refusal) {
		out := *refusal
		out.Detail += note
		return &out
	}
	return fmt.Errorf("%w%s", err, note)
}

// Delete removes one skill whose entry file still has the expected digest. A
// linked skill folder loses only the link. A real folder is renamed into the
// projmux trash with everything in it; it is never copied.
func (s Service) Delete(ctx context.Context, ref Ref, expectedDigest string, confirm bool) (DeleteResult, error) {
	if err := CheckChange(ref); err != nil {
		return DeleteResult{}, err
	}
	if expectedDigest == "" {
		return DeleteResult{}, &Refusal{Code: CodeQueryInvalid, Name: ref.Name, Detail: "a deletion needs the digest of the SKILL.md that was read"}
	}
	state, err := s.selectChange(ctx, ref)
	if err != nil {
		return DeleteResult{}, err
	}
	e, err := state.existing(ref.Name, expectedDigest)
	if err != nil {
		return DeleteResult{}, err
	}
	_, dir := location(state.at, ref.Provider, ref.Scope, state.root)
	parentPath, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return DeleteResult{}, err
	}
	parent, err := os.OpenRoot(parentPath)
	if err != nil {
		return DeleteResult{}, err
	}
	defer parent.Close()
	name := filepath.Base(e.info.Path)
	item, err := parent.Lstat(name)
	if err != nil {
		return DeleteResult{}, changed(ref.Name, state.key)
	}
	out := DeleteResult{Key: state.key, Path: e.info.Path, ResolvedPath: e.info.ResolvedPath, LinkOnly: item.Mode()&fs.ModeSymlink != 0}
	if !out.LinkOnly && !item.IsDir() {
		return DeleteResult{}, changed(ref.Name, state.key)
	}
	// The handles taken here are held from the checks to the end. The entry
	// bytes of a real folder are read through the handle on that folder unless
	// SKILL.md links elsewhere.
	var folder, entryFolder *os.Root
	if !out.LinkOnly {
		if folder, err = parent.OpenRoot(name); err != nil {
			return DeleteResult{}, changed(ref.Name, state.key)
		}
		defer folder.Close()
		if e.info.ResolvedFile == filepath.Join(e.info.ResolvedPath, skill.FileName) {
			entryFolder = folder
		}
	}
	if entryFolder == nil {
		if entryFolder, err = os.OpenRoot(filepath.Dir(e.info.ResolvedFile)); err != nil {
			return DeleteResult{}, changed(ref.Name, state.key)
		}
		defer entryFolder.Close()
	}
	// What changes is the entry in this folder, a link as much as a folder,
	// wherever the link points.
	if err := readOnlyTarget(state.at, state.root, ref.Name, filepath.Join(parentPath, name)); err != nil {
		return DeleteResult{}, err
	}
	same := func() bool {
		resolved, err := filepath.EvalSymlinks(filepath.Join(e.info.Path, skill.FileName))
		return err == nil && resolved == e.info.ResolvedFile && unchanged(entryFolder, filepath.Base(e.info.ResolvedFile), expectedDigest)
	}
	if !same() {
		return DeleteResult{}, changed(ref.Name, state.key)
	}
	held := func() bool {
		now, err := filepath.EvalSymlinks(dir)
		return err == nil && now == parentPath && sameFolder(parentPath, parent)
	}
	needConfirmation := func(effect string) error {
		return &Refusal{Code: CodeConfirmationRequired, Name: ref.Name, Detail: fmt.Sprintf("deleting %s %s; confirm it, nothing was deleted", state.key, effect)}
	}

	if out.LinkOnly {
		target, err := parent.Readlink(name)
		if err != nil {
			return DeleteResult{}, changed(ref.Name, state.key)
		}
		if !confirm {
			return DeleteResult{}, needConfirmation(fmt.Sprintf("removes only the link %q and keeps %q", e.info.Path, e.info.ResolvedPath))
		}
		if err := ctx.Err(); err != nil {
			return DeleteResult{}, err
		}
		if s.beforeCommit != nil {
			s.beforeCommit()
		}
		if !held() {
			return DeleteResult{}, moved(ref.Name, state.key)
		}
		if now, err := parent.Readlink(name); err != nil || now != target || !same() {
			return DeleteResult{}, changed(ref.Name, state.key)
		}
		if err := parent.Remove(name); err != nil {
			return DeleteResult{}, err
		}
		syncFolder(parent)
		return out, nil
	}

	if !confirm {
		return DeleteResult{}, needConfirmation(fmt.Sprintf("moves %q to the projmux skill trash", e.info.Path))
	}
	if err := ctx.Err(); err != nil {
		return DeleteResult{}, err
	}
	paths, err := s.RegistryPaths()
	if err != nil {
		return DeleteResult{}, err
	}
	trashPath := filepath.Join(paths.StateDir, trashFolder)
	trashRoot, err := openTrash(paths.StateDir, ref.Name)
	if err != nil {
		return DeleteResult{}, err
	}
	defer trashRoot.Close()
	trash, err := trashRoot.Open(".")
	if err != nil {
		return DeleteResult{}, err
	}
	defer trash.Close()
	from, err := parent.Open(".")
	if err != nil {
		return DeleteResult{}, err
	}
	defer from.Close()
	// A rename would replace an empty folder, so the destination must be new.
	var destination string
	for {
		destination = strings.Join([]string{time.Now().UTC().Format("20060102T150405.000000000Z"), ref.Provider, ref.Scope, name}, "-")
		if _, err := trashRoot.Lstat(destination); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return DeleteResult{}, err
		}
	}
	if s.beforeCommit != nil {
		s.beforeCommit()
	}
	if !held() {
		return DeleteResult{}, moved(ref.Name, state.key)
	}
	now, err := parent.Lstat(name)
	if err != nil {
		return DeleteResult{}, changed(ref.Name, state.key)
	}
	opened, err := folder.Stat(".")
	if err != nil || !os.SameFile(now, opened) || !same() {
		return DeleteResult{}, changed(ref.Name, state.key)
	}
	// The handle can outlive its name: what is reported as TrashPath has to be
	// the folder the rename goes into.
	if !namesTrash(trashPath, trashRoot) {
		return DeleteResult{}, &Refusal{Code: CodeTrashUnavailable, Name: ref.Name, Detail: fmt.Sprintf("%q changed while the deletion ran; nothing was deleted", trashPath)}
	}
	rename := s.rename
	if rename == nil {
		rename = renameAt
	}
	if err := rename(from, name, trash, destination); errors.Is(err, syscall.EXDEV) {
		return DeleteResult{}, &Refusal{Code: CodeTrashUnavailable, Name: ref.Name, Detail: fmt.Sprintf("%q is on another file system than the trash %q; nothing was deleted", e.info.Path, trashPath)}
	} else if err != nil {
		return DeleteResult{}, fmt.Errorf("move %s to the skill trash: %w", state.key, err)
	}
	syncFolder(parent)
	out.TrashPath = filepath.Join(trashPath, destination)
	return out, nil
}

// openTrash returns the trash folder, made if absent, as a direct child of the
// state folder. A link or anything else under that name is refused, so a
// deleted skill never leaves the state folder.
func openTrash(stateDir, name string) (*os.Root, error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, err
	}
	state, err := os.OpenRoot(stateDir)
	if err != nil {
		return nil, err
	}
	defer state.Close()
	if _, err := state.Lstat(trashFolder); errors.Is(err, fs.ErrNotExist) {
		if err := state.Mkdir(trashFolder, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	refused := &Refusal{Code: CodeTrashUnavailable, Name: name, Detail: fmt.Sprintf("%q is not a plain folder; nothing was deleted", filepath.Join(stateDir, trashFolder))}
	info, err := state.Lstat(trashFolder)
	if err != nil || !info.IsDir() {
		return nil, refused
	}
	trash, err := state.OpenRoot(trashFolder)
	if err != nil {
		return nil, refused
	}
	if opened, err := trash.Stat("."); err != nil || !os.SameFile(info, opened) {
		_ = trash.Close()
		return nil, refused
	}
	return trash, nil
}

// namesTrash reports whether path is still the plain folder held. A change
// between this check and a following rename is not detected.
func namesTrash(path string, held *os.Root) bool {
	now, err := os.Lstat(path)
	if err != nil || !now.IsDir() {
		return false
	}
	opened, err := held.Stat(".")
	return err == nil && os.SameFile(now, opened)
}

// renameAt renames between two open folders.
func renameAt(from *os.File, name string, to *os.File, destination string) error {
	return unix.Renameat(int(from.Fd()), name, int(to.Fd()), destination) // #nosec G115 -- file descriptors fit in int
}
