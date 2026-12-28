package agentguidance

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/crevissepartners/projmux/internal/state"
)

// FragmentsDirName holds app-managed guidance fragments below ConfigDir.
const FragmentsDirName = "agent-guidance.d"

func (s Store) load(process bool) (result Guidance, loadErr error) {
	notice, err := s.migrate()
	if err != nil {
		return Guidance{}, err
	}
	defer func() { result.MigrationNotice = notice }()
	return s.loadCurrent(process)
}

// CheckProcess reports why LoadProcess could not read the guidance now. Unlike
// LoadProcess it leaves a migration that is still to be done alone.
func (s Store) CheckProcess() error {
	if _, err := s.loadMigration(); err != nil {
		return err
	}
	_, err := s.loadCurrent(true)
	return err
}

func (s Store) loadCurrent(process bool) (Guidance, error) {
	settings, explicit, err := s.LoadSettings()
	if err != nil {
		return Guidance{}, err
	}
	if settings.Disabled {
		return Guidance{Source: SourceOff}, nil
	}
	root, err := os.OpenRoot(s.configDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Guidance{}, fmt.Errorf("read agent guidance: %w", err)
	}
	var user []byte
	var exists bool
	if root != nil {
		defer root.Close()
		user, exists, err = readGuidancePart(root, FileName)
		if err != nil {
			return Guidance{}, err
		}
	}
	return assembleGuidance(settings, explicit, user, exists, process, func(appendPart func([]byte) error) error {
		if root == nil {
			return nil
		}
		return appendFragments(root, settings, appendPart)
	})
}

// assembleGuidance is shared by launch assembly and side-effect-free candidate validation.
func assembleGuidance(settings Settings, explicit bool, user []byte, exists, process bool, fragments func(func([]byte) error) error) (Guidance, error) {
	if settings.Disabled {
		return Guidance{Source: SourceOff}, nil
	}
	if !explicit && exists && len(bytes.TrimSpace(user)) == 0 {
		return Guidance{Source: SourceOff}, nil
	}
	text := Default()
	if process {
		text = append(text, processText...)
	}
	source := SourceDefault
	appendPart := func(part []byte) error {
		if len(part) == 0 {
			return nil
		}
		if len(text)+2+len(part) > MaxSize {
			return fmt.Errorf("assembled agent guidance exceeds the limit of %d bytes", MaxSize)
		}
		text = append(text, '\n', '\n')
		text = append(text, part...)
		source = SourceFile
		return nil
	}
	if err := fragments(appendPart); err != nil {
		return Guidance{}, err
	}
	if len(bytes.TrimSpace(user)) != 0 {
		if err := appendPart(user); err != nil {
			return Guidance{}, err
		}
	}
	if len(text) > MaxSize {
		return Guidance{}, fmt.Errorf("assembled agent guidance exceeds the limit of %d bytes", MaxSize)
	}
	return Guidance{Text: text, Source: source, Digest: Digest(text)}, nil
}

func appendFragments(root *os.Root, settings Settings, appendPart func([]byte) error) error {
	info, err := root.Lstat(FragmentsDirName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read agent guidance fragments: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("agent guidance fragments %s is not a directory", FragmentsDirName)
	}
	dir, err := root.OpenRoot(FragmentsDirName)
	if err != nil {
		return fmt.Errorf("read agent guidance fragments: %w", err)
	}
	defer dir.Close()
	file, err := dir.Open(".")
	if err != nil {
		return fmt.Errorf("read agent guidance fragments: %w", err)
	}
	entries, err := file.ReadDir(-1)
	_ = file.Close()
	if err != nil {
		return fmt.Errorf("read agent guidance fragments: %w", err)
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".md") || slices.Contains(settings.DisabledFragments, name) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("read agent guidance fragment %s: %w", name, err)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		content, exists, err := readGuidancePart(dir, name)
		if err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("read agent guidance fragment %s: %w", name, fs.ErrNotExist)
		}
		if err := appendPart(content); err != nil {
			return err
		}
	}
	return nil
}

// readGuidancePart bounds reads as well as checking metadata: a file can grow
// after stat. os.Root confines any links in the existing user-file path.
func readGuidancePart(root *os.Root, name string) ([]byte, bool, error) {
	file, err := openRegular(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if errors.Is(err, state.ErrNotRegular) {
		return nil, false, fmt.Errorf("agent guidance %s is not a regular file", name)
	}
	if err != nil {
		return nil, false, fmt.Errorf("read agent guidance %s: %w", name, err)
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, MaxSize+1))
	if err != nil {
		return nil, false, fmt.Errorf("read agent guidance %s: %w", name, err)
	}
	if len(content) > MaxSize {
		return nil, false, fmt.Errorf("agent guidance %s exceeds the limit of %d bytes", name, MaxSize)
	}
	return content, true, nil
}

// openRegular opens name with state.OpenRegular after a Stat of its own, so a
// path that cannot be inspected keeps the Stat error guidance has always shown.
func openRegular(root *os.Root, name string) (*os.File, error) {
	if _, err := root.Stat(name); err != nil {
		return nil, err
	}
	file, _, err := state.OpenRegular(root, name)
	return file, err
}
