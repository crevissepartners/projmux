package projmux

import (
	"context"
	"errors"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/services/skills"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// Skill refusal codes.
const (
	CodeSkillNotFound          Code = "skill-not-found"
	CodeSkillNameInvalid       Code = "skill-name-invalid"
	CodeSkillTooLarge          Code = "skill-too-large"
	CodeSkillTargetOutsideRoot Code = "skill-target-outside-root"
	CodeSkillFileNotFound      Code = "skill-file-not-found"
	CodeSkillFileNotText       Code = "skill-file-not-text"
	CodeSkillQueryInvalid      Code = "skill-query-invalid"
	CodeSkillAmbiguous         Code = "skill-ambiguous"
)

func (c *Client) skillService() skills.Service {
	return skills.Service{
		Locations: func() (skills.Locations, error) {
			return skills.DefaultLocations(c.discoveryHome, c.agentEnvironment["CODEX_HOME"])
		},
		RegistryPaths: func() (config.Paths, error) { return c.paths, c.pathsErr },
	}
}

// ListSkills lists the Claude and Codex skills in their standard locations
// under the Client's home, CODEX_HOME and the system folders, plus one
// Project's when query.Project names it. It only reads files: no provider
// process runs. Items with broken headers or links stay listed with Errors.
func (c *Client) ListSkills(ctx context.Context, query core.SkillQuery) ([]core.SkillInfo, error) {
	items, err := c.skillService().List(ctx, skills.Query(query))
	if err != nil {
		return nil, skillRefusal(err, "ListSkills query.Project")
	}
	out := make([]core.SkillInfo, len(items))
	for i, item := range items {
		out[i] = publicSkill(item)
	}
	return out, nil
}

// ReadSkill returns one skill with its entry file, at most 64 KiB, and the
// paths and sizes of its auxiliary files.
func (c *Client) ReadSkill(ctx context.Context, ref core.SkillRef) (core.SkillDetail, error) {
	detail, err := c.skillService().Read(ctx, skills.Ref(ref))
	if err != nil {
		return core.SkillDetail{}, skillRefusal(err, "ReadSkill ref.Project")
	}
	files := make([]core.SkillFile, len(detail.Files))
	for i, file := range detail.Files {
		files[i] = core.SkillFile(file)
	}
	return core.SkillDetail{SkillInfo: publicSkill(detail.Info), Content: detail.Content, Files: files, FilesTruncated: detail.FilesTruncated}, nil
}

// ReadSkillFile returns one UTF-8 text file of a skill, at most 64 KiB, by its
// path relative to the skill folder. Absolute paths, ".." and links that leave
// the folder are refused; SKILL.md follows its own link.
func (c *Client) ReadSkillFile(ctx context.Context, ref core.SkillRef, path string) (core.SkillFileContent, error) {
	file, err := c.skillService().ReadFile(ctx, skills.Ref(ref), path)
	if err != nil {
		return core.SkillFileContent{}, skillRefusal(err, "ReadSkillFile ref.Project")
	}
	return core.SkillFileContent(file), nil
}

func publicSkill(info skills.Info) core.SkillInfo {
	return core.SkillInfo{
		Key: info.Key, Provider: info.Provider, Scope: info.Scope, Project: info.Project, Name: info.Name,
		Path: info.Path, ResolvedPath: info.ResolvedPath, ResolvedFile: info.ResolvedFile, Symlink: info.Symlink,
		Writable: info.Writable, ReadOnlyReason: info.ReadOnlyReason, Digest: info.Digest, Size: info.Size,
		Frontmatter: core.SkillFrontmatter(info.Frontmatter), ShadowedBy: info.ShadowedBy, SameName: info.SameName,
		Errors: info.Errors,
	}
}

func skillRefusal(err error, field string) error {
	var refusal *skills.Refusal
	if errors.As(err, &refusal) {
		return &Refusal{Code: Code(refusal.Code), Name: refusal.Name, message: refusal.Error(), cause: err}
	}
	var project *skills.ProjectError
	if errors.As(err, &project) {
		return resourceRefusal(selectorInputError(project.Err, field))
	}
	return err
}
