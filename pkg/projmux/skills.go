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

	CodeSkillChanged              Code = "skill-changed"
	CodeSkillExists               Code = "skill-exists"
	CodeSkillReadOnly             Code = "skill-read-only"
	CodeSkillNameReserved         Code = "skill-name-reserved"
	CodeSkillConfirmationRequired Code = "skill-confirmation-required"
	CodeSkillTrashUnavailable     Code = "skill-trash-unavailable"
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

// PreviewSkill applies the checks of WriteSkill to content without writing
// anything: expectedDigest empty plans a create, otherwise an update of the
// SKILL.md that has that digest. The confirmations WriteSkill asks for are
// reported in the plan. It reserves nothing: WriteSkill checks again.
func (c *Client) PreviewSkill(ctx context.Context, ref core.SkillRef, content []byte, expectedDigest string) (core.SkillPlan, error) {
	plan, err := c.skillService().Preview(ctx, skills.Ref(ref), content, expectedDigest)
	if err != nil {
		return core.SkillPlan{}, skillRefusal(err, "PreviewSkill ref.Project")
	}
	return core.SkillPlan{
		Key: plan.Key, Provider: plan.Provider, Scope: plan.Scope, Project: plan.Project, Name: plan.Name,
		Action: plan.Action, Path: plan.Path, ResolvedPath: plan.ResolvedPath, Symlink: plan.Symlink,
		CurrentDigest: plan.CurrentDigest, Digest: plan.Digest, Size: plan.Size,
		Frontmatter: core.SkillFrontmatter(plan.Frontmatter), Errors: plan.Errors, Escalations: plan.Escalations,
		ConfirmationRequired: plan.ConfirmationRequired, TargetConfirmationRequired: plan.TargetConfirmationRequired,
	}, nil
}

// WriteSkill creates a skill (options.ExpectedDigest empty) or replaces the
// SKILL.md of one that still has that digest, with at most 64 KiB of UTF-8
// text. Only scopes user, codexHome (update only) and project are writable; new
// Codex user skills are created in <home>/.agents/skills. The file is replaced
// atomically and keeps its mode, and a linked SKILL.md stays a link. A create
// never replaces anything and needs a file system with hard links. A refusal
// writes no SKILL.md. A create that fails takes back the folders it made,
// removing only empty folders, and names in its refusal one it could not take
// back; an empty folder another writer puts under the same name between that
// check and the removal can be removed. The digest is checked again just before
// the replacement; a writer that changes the file in between that check and it
// is not detected.
func (c *Client) WriteSkill(ctx context.Context, ref core.SkillRef, content []byte, options core.SkillWriteOptions) (core.SkillWriteResult, error) {
	result, err := c.skillService().Write(ctx, skills.Ref(ref), content, skills.WriteOptions(options))
	if err != nil {
		return core.SkillWriteResult{}, skillRefusal(err, "WriteSkill ref.Project")
	}
	return core.SkillWriteResult(result), nil
}

// DeleteSkill deletes one skill whose SKILL.md still has expectedDigest.
// confirm must be true. A linked skill folder loses only the link; a real
// folder is renamed, with its auxiliary files, into skill-trash in the Client's
// state directory. It is refused rather than copied when that is on another
// file system, and when skill-trash is a link or not a folder, also when it
// became so during the call. A change of skill-trash between the last check and
// the move is not detected. Nothing empties or restores the trash.
func (c *Client) DeleteSkill(ctx context.Context, ref core.SkillRef, expectedDigest string, confirm bool) (core.SkillDeleteResult, error) {
	result, err := c.skillService().Delete(ctx, skills.Ref(ref), expectedDigest, confirm)
	if err != nil {
		return core.SkillDeleteResult{}, skillRefusal(err, "DeleteSkill ref.Project")
	}
	return core.SkillDeleteResult(result), nil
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
