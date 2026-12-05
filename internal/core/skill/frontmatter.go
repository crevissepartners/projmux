package skill

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Frontmatter is what projmux reads from the leading `---` block of a skill.
// AllowedTools, Hooks and Shell report only that the key is present.
type Frontmatter struct {
	Name         string
	Description  string
	AllowedTools bool
	Hooks        bool
	Shell        bool
}

// ErrNoFrontmatter reports content that does not start with a `---` line.
var ErrNoFrontmatter = errors.New("no front matter")

var (
	keyLine     = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9_.-]*):(?:[ \t]+(.*))?$`)
	blockHeader = regexp.MustCompile(`^[|>][0-9+-]{0,2}[ \t]*(?:#.*)?$`)
)

// ParseFrontmatter reads the front matter of content. It understands the part
// of YAML that skill headers use: top-level `key: value` lines, quoted, plain
// and block scalars, and nested values it only records as present. It does not
// claim that a provider accepts what it accepts. Errors name a line and a
// fixed reason and never quote the content.
func ParseFrontmatter(content []byte) (Frontmatter, error) {
	var out Frontmatter
	if !utf8.Valid(content) {
		return out, errors.New("not valid UTF-8")
	}
	lines := strings.Split(strings.TrimPrefix(string(content), "\ufeff"), "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	if strings.TrimRight(lines[0], " \t") != "---" {
		return out, ErrNoFrontmatter
	}
	end := 0
	for i := 1; i < len(lines); i++ {
		if marker := strings.TrimRight(lines[i], " \t"); marker == "---" || marker == "..." {
			end = i
			break
		}
	}
	if end == 0 {
		return out, errors.New("line 1: front matter is not closed")
	}
	seen := map[string]bool{}
	for i := 1; i < end; {
		line := lines[i]
		at := i + 1
		if blankOrComment(line) {
			i++
			continue
		}
		match := keyLine.FindStringSubmatch(strings.TrimRight(line, " \t"))
		if match == nil {
			return Frontmatter{}, fmt.Errorf("line %d: expected \"key: value\"", at)
		}
		key, rest := match[1], strings.TrimSpace(match[2])
		if strings.HasPrefix(rest, "#") {
			rest = ""
		}
		if seen[key] {
			return Frontmatter{}, fmt.Errorf("line %d: duplicate key", at)
		}
		seen[key] = true
		next := i + 1
		for next < end && continuation(lines[next], rest == "") {
			next++
		}
		value, isString, err := scalar(rest, lines[i+1:next])
		if err != nil {
			return Frontmatter{}, fmt.Errorf("line %d: %w", at, err)
		}
		i = next
		switch key {
		case "name", "description":
			if !isString {
				return Frontmatter{}, fmt.Errorf("line %d: %s must be a string", at, key)
			}
			if key == "name" {
				out.Name = value
			} else {
				out.Description = value
			}
		case "allowed-tools":
			out.AllowedTools = true
		case "hooks":
			out.Hooks = true
		case "shell":
			out.Shell = true
		}
	}
	return out, nil
}

func blankOrComment(line string) bool {
	trimmed := strings.TrimSpace(line)
	return trimmed == "" || strings.HasPrefix(trimmed, "#")
}

// continuation reports whether line still belongs to the preceding key. A key
// with no value on its line may also own an unindented `-` sequence.
func continuation(line string, emptyValue bool) bool {
	switch {
	case blankOrComment(line), strings.HasPrefix(line, " "), strings.HasPrefix(line, "\t"):
		return true
	case emptyValue:
		return line == "-" || strings.HasPrefix(line, "- ")
	}
	return false
}

// scalar reads one value from the text after `key:` and its continuation
// lines. isString is false for a sequence or a mapping.
func scalar(rest string, block []string) (value string, isString bool, err error) {
	switch {
	case rest == "":
		var parts []string
		for _, line := range block {
			if blankOrComment(line) {
				continue
			}
			trimmed := strings.TrimSpace(line)
			if len(parts) == 0 && (trimmed == "-" || strings.HasPrefix(trimmed, "- ") || keyLine.MatchString(trimmed)) {
				return "", false, nil
			}
			parts = append(parts, trimmed)
		}
		if len(parts) == 0 {
			return "", true, nil
		}
		return scalar(parts[0], parts[1:])
	case rest[0] == '|' || rest[0] == '>':
		if !blockHeader.MatchString(rest) {
			return "", false, errors.New("invalid block scalar header")
		}
		return blockScalar(block, rest[0] == '>'), true, nil
	case rest[0] == '"' || rest[0] == '\'':
		value, err = quoted(joined(rest, block))
		return value, true, err
	case rest[0] == '[' || rest[0] == '{':
		if !balanced(joined(rest, block)) {
			return "", false, errors.New("unclosed bracket")
		}
		return "", false, nil
	case rest[0] == '@' || rest[0] == '`':
		return "", false, errors.New("a plain value cannot start with a reserved character")
	}
	parts := []string{stripComment(rest)}
	for _, line := range block {
		if !blankOrComment(line) {
			parts = append(parts, stripComment(strings.TrimSpace(line)))
		}
	}
	return strings.Join(parts, " "), true, nil
}

func joined(first string, block []string) string {
	parts := []string{first}
	for _, line := range block {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, " ")
}

func stripComment(value string) string {
	if i := strings.Index(value, " #"); i >= 0 {
		value = value[:i]
	}
	return strings.TrimSpace(value)
}

func blockScalar(block []string, folded bool) string {
	indent := -1
	for _, line := range block {
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if n := len(line) - len(strings.TrimLeft(line, " \t")); indent < 0 || n < indent {
			indent = n
		}
	}
	var out strings.Builder
	separator := ""
	for _, line := range block {
		// Block content is indented, so an unindented `#` line is a comment.
		if strings.HasPrefix(line, "#") {
			continue
		}
		if strings.TrimSpace(line) == "" {
			out.WriteString("\n")
			separator = ""
			continue
		}
		out.WriteString(separator)
		out.WriteString(line[max(indent, 0):])
		separator = "\n"
		if folded {
			separator = " "
		}
	}
	return strings.TrimRight(out.String(), "\n ")
}

// quoted reads one quoted scalar that may only be followed by a comment.
func quoted(text string) (string, error) {
	quote := text[0]
	var out strings.Builder
	for i := 1; i < len(text); i++ {
		c := text[i]
		switch {
		case quote == '"' && c == '\\' && i+1 < len(text):
			i++
			if decoded, err := strconv.Unquote(`"\` + text[i:i+1] + `"`); err == nil {
				out.WriteString(decoded)
			} else {
				out.WriteByte('\\')
				out.WriteByte(text[i])
			}
		case quote == '\'' && c == '\'' && i+1 < len(text) && text[i+1] == '\'':
			i++
			out.WriteByte('\'')
		case c == quote:
			if tail := strings.TrimSpace(text[i+1:]); tail != "" && !strings.HasPrefix(tail, "#") {
				return "", errors.New("unexpected text after a quoted value")
			}
			return out.String(), nil
		default:
			out.WriteByte(c)
		}
	}
	return "", errors.New("unclosed quoted value")
}

// balanced reports whether every bracket outside quotes is closed.
func balanced(text string) bool {
	depth := 0
	quote := byte(0)
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case quote != 0:
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
		case (c == '"' || c == '\'') && i > 0 && strings.ContainsRune("[{,: ", rune(text[i-1])):
			quote = c
		case c == '[' || c == '{':
			depth++
		case c == ']' || c == '}':
			depth--
		}
	}
	return depth == 0 && quote == 0
}
