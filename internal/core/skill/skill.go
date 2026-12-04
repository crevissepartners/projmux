// Package skill holds the file-system-free rules of provider skills: names,
// resource keys, the SKILL.md size limit, its digest and its front matter.
package skill

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// MaxFileSize bounds SKILL.md, a legacy command file and one auxiliary file.
const MaxFileSize = 64 * 1024

// MaxNameLength is the projmux limit on a skill name in bytes.
const MaxNameLength = 64

// FileName is the entry file of a skill folder.
const FileName = "SKILL.md"

var namePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ValidName reports whether name follows the projmux skill name rule:
// lowercase letters, digits and single hyphens, at most MaxNameLength bytes.
// Existing folders that do not follow it are still listed and read.
func ValidName(name string) bool {
	return len(name) <= MaxNameLength && namePattern.MatchString(name)
}

// ValidRefName reports whether name can select one skill: a single path
// element. It is wider than ValidName so that existing skills stay readable.
func ValidRefName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00")
}

// Key is the resource key <provider>/<scope>[/<project uid>]/<name>.
func Key(provider, scope, project, name string) string {
	if project != "" {
		return provider + "/" + scope + "/" + project + "/" + name
	}
	return provider + "/" + scope + "/" + name
}

// Digest returns sha256:<lowercase hex> over the exact bytes.
func Digest(content []byte) string {
	sum := sha256.Sum256(content)
	return "sha256:" + hex.EncodeToString(sum[:])
}
