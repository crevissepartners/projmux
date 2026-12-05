package skill

import (
	"slices"
	"testing"
)

func TestEscalations(t *testing.T) {
	const plain = "---\nname: a\ndescription: d\n---\nbody\n"
	header := func(extra string) string { return "---\nname: a\ndescription: d\n" + extra + "---\nbody\n" }
	tools := header("allowed-tools: Read\n")
	for _, test := range []struct {
		name          string
		before, after string
		want          []string
	}{
		{"new plain skill", "", plain, nil},
		{"new skill without a header", "", "just text\n", nil},
		{"new skill with tools", "", tools, []string{"allowed-tools-added"}},
		{"new skill with every key and a command", "", header("allowed-tools: Read\nhooks:\n  Stop: []\nshell: bash\n") + "!`date`\n",
			[]string{"allowed-tools-added", "hooks-added", "shell-added", "shell-command-added"}},
		{"unchanged bytes", tools, tools, nil},
		{"description only", tools, "---\nname: a\ndescription: other\nallowed-tools: Read\n---\nbody\n", nil},
		{"comment after the value", tools, header("allowed-tools: Read\n\n# note\n"), nil},
		{"tools added", plain, tools, []string{"allowed-tools-added"}},
		{"tools changed", tools, header("allowed-tools: Read, Bash\n"), []string{"allowed-tools-changed"}},
		{"tools removed", tools, plain, nil},
		{"list item added", header("allowed-tools:\n- Read\n"), header("allowed-tools:\n- Read\n- Bash\n"), []string{"allowed-tools-changed"}},
		{"nested hook changed", header("hooks:\n  Stop:\n    - run: a\n"), header("hooks:\n  Stop:\n    - run: b\n"), []string{"hooks-changed"}},
		{"indented hash line in a script", header("hooks: |\n  x\n  # a\n"), header("hooks: |\n  x\n  # b\n"), []string{"hooks-changed"}},
		{"alias target changed", header("x: &t Read\nallowed-tools: *t\n"), header("x: &t Bash\nallowed-tools: *t\n"), []string{"allowed-tools-changed"}},
		{"glob is not an alias", header("allowed-tools: Bash(git *)\n"), "---\nname: b\ndescription: d\nallowed-tools: Bash(git *)\n---\n", nil},
		{"shell changed", header("shell: bash\n"), header("shell: powershell\n"), []string{"shell-changed"}},
		{"command line added", plain, plain + "Date: !`date`\n", []string{"shell-command-added"}},
		{"command changed", plain + "!`date`\n", plain + "!`rm x`\n", []string{"shell-command-added"}},
		{"command repeated", plain + "!`date`\n", plain + "!`date`\n!`date`\n", []string{"shell-command-added"}},
		{"command kept and moved within the body", plain + "!`date`\ntext\n", plain + "text\n!`date`\n", nil},
		{"command removed", plain + "!`date`\n", plain, nil},
		{"header text becomes a command", header("note: |\n  !`date`\n"), plain + "  !`date`\n", []string{"shell-command-added"}},
		{"header text kept", header("note: |\n  !`date`\n"), header("note: |\n  !`date`\n") + "more\n", nil},
		{"example becomes a command", plain + "````md\n```!\ndate\n```\n````\n", plain + "```!\ndate\n```\n", []string{"shell-command-added"}},
		{"example line becomes a command", plain + "```md\n!`date`\n```\n", plain + "!`date`\n", []string{"shell-command-added"}},
		{"command after a kept example", plain + "```md\nx\n```\n!`date`\n", plain + "!`date`\n", nil},
		{"an example showing only an opening fence approves nothing after it", plain + "````md\n```!\n````\n```md\n!`date`\n```\n", plain + "````md\n```!\n````\n!`date`\n", []string{"shell-command-added"}},
		{"command after a nested fence is asked again", plain + "````md\n```!\n````\n!`date`\n", plain + "````md\n```!\n````\n!`date`\nmore\n", []string{"shell-command-added"}},
		{"command in an unclosed fence is asked again", plain + "```md\n!`date`\n", plain + "```md\n!`date`\nmore\n", []string{"shell-command-added"}},
		{"command after a deeply indented fence is asked again", plain + "    ```\n!`date`\n", plain + "    ```\n!`date`\nmore\n", []string{"shell-command-added"}},
		{"command after backticks used as inline code is asked again", plain + "```a```\n!`date`\n", plain + "```a```\n!`date`\nmore\n", []string{"shell-command-added"}},
		{"command before an unclosed fence is kept", plain + "!`date`\n```\n", plain + "!`date`\n```\nmore\n", nil},
		{"command after a longer closing fence is kept", plain + "```md\nx\n````\n!`date`\n", plain + "!`date`\n", nil},
		{"command of an unreadable file is not approved", "---\nbroken\n---\n!`date`\n", plain + "!`date`\n", []string{"shell-command-added"}},
		{"command fence added", plain, plain + "```!\ndate\n```\n", []string{"shell-command-added"}},
		{"command fence changed", plain + "```!\ndate\n```\n", plain + "```!\nrm x\n```\n", []string{"shell-command-added"}},
		{"ordinary fence", plain, plain + "```sh\ndate\n```\n", nil},
		{"unclosed header", plain, "---\nname: a\nallowed-tools: Bash\n", []string{"frontmatter-unreadable"}},
		{"quoted key", plain, header("\"allowed-tools\": Bash\n"), []string{"frontmatter-unreadable"}},
		{"header after blank lines", "", "\n---\nallowed-tools: Bash\n---\n", []string{"frontmatter-unreadable"}},
		{"tools after an unreadable header", "---\nbroken\n---\n", tools, []string{"allowed-tools-added"}},
	} {
		var before []byte
		if test.before != "" {
			before = []byte(test.before)
		}
		got := Escalations(before, []byte(test.after))
		if got == nil || !slices.Equal(got, test.want) {
			t.Errorf("%s: %v, want %v", test.name, got, test.want)
		}
	}
}
