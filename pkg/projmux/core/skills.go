package core

// SkillQuery filters a skill listing; empty fields match everything. Provider
// is "claude" or "codex". Scope is "user", "codexHome", "project", "synced",
// "plugin", "system", "admin" or "command". Project is one exact Project ref
// (name or uid:) that adds that Project's skills.
type SkillQuery struct{ Provider, Scope, Project string }

// SkillRef selects one skill. Provider, Scope and Name are required. Project
// is required for scope "project", selects a Project's command for scope
// "command", and must be empty otherwise.
type SkillRef struct{ Provider, Scope, Project, Name string }

// SkillFrontmatter is the part of a skill header projmux reports. AllowedTools,
// Hooks and Shell say only that the permission-affecting key is present.
type SkillFrontmatter struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	AllowedTools bool   `json:"allowedTools"`
	Hooks        bool   `json:"hooks"`
	Shell        bool   `json:"shell"`
}

// SkillInfo is one provider skill read from its files; it is not a Registry
// resource. Key is <provider>/<scope>[/<project uid>]/<name>, where Name is the
// folder name (the file name of a legacy command). Plugin skills are named
// <plugin>:<name>. Path is the item (the link when it is a symlink),
// ResolvedPath its real path and ResolvedFile the real path of the bytes Digest
// and Size describe. ReadOnlyReason is "synced", "plugin", "system", "admin" or
// "command" when Writable is false. ShadowedBy is the key Claude loads instead.
// SameName counts the Codex skills listed under the same name, itself included,
// when more than one. Errors holds tokens ("frontmatter-missing",
// "frontmatter-invalid", "name-missing", "description-missing", "name-invalid",
// "too-large", "link-broken", "unreadable"), each optionally followed by ": "
// and a detail that never quotes the file.
type SkillInfo struct {
	Key            string           `json:"key"`
	Provider       string           `json:"provider"`
	Scope          string           `json:"scope"`
	Project        string           `json:"project,omitempty"`
	Name           string           `json:"name"`
	Path           string           `json:"path"`
	ResolvedPath   string           `json:"resolvedPath"`
	ResolvedFile   string           `json:"resolvedFile"`
	Symlink        bool             `json:"symlink"`
	Writable       bool             `json:"writable"`
	ReadOnlyReason string           `json:"readOnlyReason,omitempty"`
	Digest         string           `json:"digest"`
	Size           int64            `json:"size"`
	Frontmatter    SkillFrontmatter `json:"frontmatter"`
	ShadowedBy     string           `json:"shadowedBy,omitempty"`
	SameName       int              `json:"sameName,omitempty"`
	Errors         []string         `json:"errors"`
}

// SkillFile is one auxiliary file by slash-separated path relative to the skill
// folder. Outside marks a symlink that leaves the folder; it cannot be read.
type SkillFile struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Symlink bool   `json:"symlink"`
	Outside bool   `json:"outside,omitempty"`
}

// SkillDetail is one skill with the exact entry file bytes its Digest covers
// and its auxiliary files, at most 1000. Content belongs to the caller.
type SkillDetail struct {
	SkillInfo
	Content        []byte      `json:"content"`
	Files          []SkillFile `json:"files"`
	FilesTruncated bool        `json:"filesTruncated,omitempty"`
}

// SkillFileContent is one text file of a skill. Content belongs to the caller.
type SkillFileContent struct {
	Key     string `json:"key"`
	Path    string `json:"path"`
	Content []byte `json:"content"`
	Digest  string `json:"digest"`
	Size    int64  `json:"size"`
}

// SkillPlan is what WriteSkill would do with the same content. Action is
// "create" or "update". ResolvedPath is the real place of the write: the linked
// SKILL.md target file, or else the skill folder. Symlink reports that the
// write goes through a link, which WriteSkill accepts only with
// SkillWriteOptions.ConfirmTarget equal to ResolvedPath
// (TargetConfirmationRequired). Escalations names what the content adds that
// needs SkillWriteOptions.Confirm (ConfirmationRequired): "allowed-tools-added",
// "allowed-tools-changed", "hooks-added", "hooks-changed", "shell-added",
// "shell-changed", "shell-command-added" and "frontmatter-unreadable". Errors
// holds the SkillInfo error tokens the stored skill would carry.
type SkillPlan struct {
	Key                        string           `json:"key"`
	Provider                   string           `json:"provider"`
	Scope                      string           `json:"scope"`
	Project                    string           `json:"project,omitempty"`
	Name                       string           `json:"name"`
	Action                     string           `json:"action"`
	Path                       string           `json:"path"`
	ResolvedPath               string           `json:"resolvedPath"`
	Symlink                    bool             `json:"symlink"`
	CurrentDigest              string           `json:"currentDigest,omitempty"`
	Digest                     string           `json:"digest"`
	Size                       int64            `json:"size"`
	Frontmatter                SkillFrontmatter `json:"frontmatter"`
	Errors                     []string         `json:"errors"`
	Escalations                []string         `json:"escalations"`
	ConfirmationRequired       bool             `json:"confirmationRequired"`
	TargetConfirmationRequired bool             `json:"targetConfirmationRequired"`
}

// SkillWriteOptions guard one write. ExpectedDigest is empty to create a skill
// and the SKILL.md digest last read to update one. Confirm accepts the plan's
// Escalations and ConfirmTarget is the plan's ResolvedPath for a write through
// a link.
type SkillWriteOptions struct {
	ExpectedDigest string
	Confirm        bool
	ConfirmTarget  string
}

// SkillWriteResult describes the entry file WriteSkill stored.
type SkillWriteResult struct {
	Key          string `json:"key"`
	Action       string `json:"action"`
	Path         string `json:"path"`
	ResolvedPath string `json:"resolvedPath"`
	Digest       string `json:"digest"`
	Size         int64  `json:"size"`
}

// SkillDeleteResult describes one deletion. LinkOnly means the skill folder was
// a link: only the link was removed and ResolvedPath still holds the files.
// Otherwise the whole folder was moved to TrashPath.
type SkillDeleteResult struct {
	Key          string `json:"key"`
	Path         string `json:"path"`
	ResolvedPath string `json:"resolvedPath"`
	LinkOnly     bool   `json:"linkOnly"`
	TrashPath    string `json:"trashPath,omitempty"`
}
