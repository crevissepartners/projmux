package terminaltext

import (
	"strings"
	"unicode"
)

// CommandWord spells value as one word of a command that is printed for a
// person to type. A value every shell reads as itself stays bare; any other is
// single-quoted. zsh is why a leading `=` (a command's path) and `^` (a
// pattern under extendedglob) are quoted.
func CommandWord(value string) string {
	if value != "" && value[0] != '=' && !strings.ContainsAny(value, " '\"\\$`;&|<>()*?[]{}~#!^") &&
		!strings.ContainsFunc(value, unicode.IsControl) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
