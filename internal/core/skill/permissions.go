package skill

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
)

// Escalation tokens name what new content adds to what a skill may do without
// asking. The key tokens are "<key>-added" and "<key>-changed" for the header
// keys allowed-tools, hooks and shell.
const (
	EscalationShellCommandAdded = "shell-command-added"
	EscalationHeaderUnreadable  = "frontmatter-unreadable"
)

var permissionKeys = []string{"allowed-tools", "hooks", "shell"}

var (
	// commandFence opens a fenced block Claude runs as shell commands.
	commandFence = regexp.MustCompile("^[ \t]*(```+|~~~+)[ \t]*!")
	// plainFence opens any other fenced block.
	plainFence = regexp.MustCompile("^[ \t]*(```+|~~~+)")
	// yamlAlias is a value taken from elsewhere in the header.
	yamlAlias = regexp.MustCompile(`(^|[\s\[{,])\*[A-Za-z0-9_-]+`)
)

// Escalations lists, in a fixed order, what after adds compared with before,
// which is nil for a new skill. It is empty when after adds nothing. A command
// counts as already there only when the same text stood in the same region:
// header, body, or a fenced example inside either. A header projmux cannot read
// is reported rather than assumed harmless.
func Escalations(before, after []byte) []string {
	out := []string{}
	if bytes.Equal(before, after) {
		return out
	}
	old, oldReadable := permissionBlocks(before)
	updated, readable := permissionBlocks(after)
	if !readable {
		out = append(out, EscalationHeaderUnreadable)
	}
	for _, key := range permissionKeys {
		value, present := updated[key]
		if !present {
			continue
		}
		previous, had := old[key]
		switch {
		case !oldReadable || !had:
			out = append(out, key+"-added")
		case previous != value:
			out = append(out, key+"-changed")
		}
	}
	existing := commandsByRegion(before)
	for _, command := range commandsByRegion(after) {
		i := slices.Index(existing, command)
		if i < 0 {
			return append(out, EscalationShellCommandAdded)
		}
		existing = slices.Delete(existing, i, i+1)
	}
	return out
}

// permissionBlocks returns the header lines of each permission key. A value
// that uses an alias is compared together with the whole header. readable is
// false when the content has a header projmux cannot parse.
func permissionBlocks(content []byte) (map[string]string, bool) {
	blocks := map[string]string{}
	if len(content) == 0 {
		return blocks, true
	}
	text := strings.TrimPrefix(string(content), "\ufeff")
	if _, err := ParseFrontmatter(content); err != nil {
		// Without a leading `---` there is no header at all.
		return blocks, !strings.HasPrefix(strings.TrimLeft(text, " \t\r\n\ufeff"), "---")
	}
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t\r")
	}
	if lines[0] != "---" {
		return blocks, true
	}
	end := slices.IndexFunc(lines[1:], func(line string) bool { return line == "---" || line == "..." }) + 1
	header := strings.Join(lines[1:end], "\n")
	for i := 1; i < end; {
		match := keyLine.FindStringSubmatch(lines[i])
		if match == nil {
			i++
			continue
		}
		rest := strings.TrimSpace(match[2])
		empty := rest == "" || strings.HasPrefix(rest, "#")
		next := i + 1
		for next < end && continuation(lines[next], empty) {
			next++
		}
		if slices.Contains(permissionKeys, match[1]) {
			// Blank lines and unindented comments after a value are not part
			// of it; anything indented may be.
			last := next
			for last > i+1 && (lines[last-1] == "" || strings.HasPrefix(lines[last-1], "#")) {
				last--
			}
			value := strings.Join(lines[i:last], "\n")
			if yamlAlias.MatchString(value) {
				value += "\n" + header
			}
			blocks[match[1]] = value
		}
		i = next
	}
	return blocks, true
}

// commandsByRegion lists the commands of content, each tagged with where it
// stands, so that text which did not run before is never taken for a command
// that already did. Content whose header cannot be read has no known regions:
// it is tagged apart from every readable one.
func commandsByRegion(content []byte) []string {
	if len(content) == 0 {
		return nil
	}
	if _, readable := permissionBlocks(content); !readable {
		return shellCommands(strings.Split(string(content), "\n"), "unreadable")
	}
	lines := strings.Split(strings.TrimPrefix(string(content), "\ufeff"), "\n")
	body := 0
	if _, err := ParseFrontmatter(content); err == nil {
		body = 2 + slices.IndexFunc(lines[1:], func(line string) bool {
			marker := strings.TrimRight(line, " \t\r")
			return marker == "---" || marker == "..."
		})
	}
	return append(shellCommands(lines[:body], "header"), shellCommands(lines[body:], "body")...)
}

// shellCommands lists every line with an inline !`command` and every fenced
// command block, as written. One inside another fenced block is tagged as an
// example of its region.
func shellCommands(lines []string, region string) []string {
	var out []string
	outer := ""
	tag := func(command string) string {
		if outer != "" {
			return region + " example\n" + command
		}
		return region + "\n" + command
	}
	for i := 0; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], " \t\r")
		if match := commandFence.FindStringSubmatch(line); match != nil {
			block := []string{strings.TrimSpace(line)}
			for i+1 < len(lines) {
				i++
				inner := strings.TrimRight(lines[i], " \t\r")
				if strings.HasPrefix(strings.TrimSpace(inner), match[1]) {
					break
				}
				block = append(block, inner)
			}
			out = append(out, tag(strings.Join(block, "\n")))
			continue
		}
		if match := plainFence.FindStringSubmatch(line); match != nil {
			switch trimmed := strings.TrimSpace(line); {
			case outer == "":
				outer = match[1]
			case strings.HasPrefix(trimmed, outer) && strings.Trim(trimmed, outer[:1]) == "":
				outer = ""
			}
		}
		if strings.Contains(line, "!`") {
			out = append(out, tag(strings.TrimSpace(line)))
		}
	}
	return out
}
