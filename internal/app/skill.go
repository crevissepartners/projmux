package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/terminaltext"
	"github.com/crevissepartners/projmux/internal/services/skills"
)

// skillCommand implements `projmux skill list|show`. A skill is a provider's
// file, not a Registry resource; the service owns every location and read
// decision and this command only parses argv and prints. It writes nothing.
type skillCommand struct {
	homeDir   func() (string, error)
	lookupEnv func(string) string
}

func newSkillCommand() *skillCommand {
	return &skillCommand{homeDir: os.UserHomeDir, lookupEnv: os.Getenv}
}

func (c *skillCommand) service() skills.Service {
	return skills.Service{
		Locations: func() (skills.Locations, error) {
			return skills.DefaultLocations(resolvedHome(c.homeDir), c.lookupEnv("CODEX_HOME"))
		},
		RegistryPaths: func() (config.Paths, error) { return configPaths(c.homeDir, c.lookupEnv) },
	}
}

// Run dispatches `projmux skill <verb>`.
func (c *skillCommand) Run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		printRouteUsage(stderr, "skill")
		return usageError("skill requires a subcommand")
	}
	switch args[0] {
	case "list":
		return c.runList(args[1:], stdout, stderr)
	case "show":
		return c.runShow(args[1:], stdout, stderr)
	default:
		printRouteUsage(stderr, "skill")
		return usageError("unknown skill subcommand: " + args[0])
	}
}

func (c *skillCommand) runList(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("skill list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	setRouteUsage(fs)
	var query skills.Query
	fs.StringVar(&query.Provider, "provider", "", "only claude or codex skills")
	fs.StringVar(&query.Scope, "scope", "", "only one scope")
	fs.StringVar(&query.Project, "project", "", "add this Project's skills")
	fs.StringVar(&query.Project, "p", "", "alias of --project")
	output := fs.String("o", "text", "output format: text or json")
	operands, err := parseWithPositionals(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return flagParseError(err)
	}
	if len(operands) != 0 {
		printRouteUsage(stderr, "skill list")
		return usageError("skill list does not accept positional arguments")
	}
	if *output != "text" && *output != "json" {
		return usageError("skill list: -o must be text or json")
	}
	items, err := c.service().List(context.Background(), query)
	if err != nil {
		return skillError("skill list", err)
	}
	if *output == "json" {
		return json.NewEncoder(stdout).Encode(items)
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "PROVIDER\tSCOPE\tNAME\tWRITABLE\tSYMLINK\tDIGEST\tNOTES\tPATH")
	for _, item := range items {
		writable, symlink, digest := "yes", "no", item.Digest
		if !item.Writable {
			writable = "no (" + item.ReadOnlyReason + ")"
		}
		if item.Symlink {
			symlink = "yes"
		}
		if digest == "" {
			digest = "-"
		}
		var notes []string
		if item.ShadowedBy != "" {
			notes = append(notes, "shadowed by "+item.ShadowedBy)
		}
		if item.SameName > 1 {
			notes = append(notes, fmt.Sprintf("same name %d", item.SameName))
		}
		notes = append(notes, item.Errors...)
		note := strings.Join(notes, "; ")
		if note == "" {
			note = "-"
		}
		// Names and paths come from the file system, so controls are escaped.
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", item.Provider, item.Scope, terminaltext.EscapeControls(item.Name),
			writable, symlink, digest, terminaltext.EscapeControls(note), terminaltext.EscapeControls(item.Path))
	}
	return tw.Flush()
}

func (c *skillCommand) runShow(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("skill show", flag.ContinueOnError)
	fs.SetOutput(stderr)
	setRouteUsage(fs)
	var ref skills.Ref
	fs.StringVar(&ref.Provider, "provider", "", "claude or codex (required)")
	fs.StringVar(&ref.Scope, "scope", "", "the scope skill list reports (required)")
	fs.StringVar(&ref.Project, "project", "", "the Project of a project skill or command")
	fs.StringVar(&ref.Project, "p", "", "alias of --project")
	path := fs.String("path", "", "print one file by its path relative to the skill folder")
	output := fs.String("o", "text", "output format: text or json")
	operands, err := parseWithPositionals(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return flagParseError(err)
	}
	// A bad value is reported before a missing name, as the flag's own refusal.
	if err := skills.CheckFilter(ref.Provider, ref.Scope); err != nil {
		return skillError("skill show", err)
	}
	if len(operands) != 1 {
		printRouteUsage(stderr, "skill show")
		return usageError("skill show requires exactly one <name>")
	}
	if *output != "text" && *output != "json" {
		return usageError("skill show: -o must be text or json")
	}
	ref.Name = operands[0]
	pathGiven := false
	fs.Visit(func(f *flag.Flag) { pathGiven = pathGiven || f.Name == "path" })
	var result any
	var content []byte
	if pathGiven {
		var file skills.FileContent
		file, err = c.service().ReadFile(context.Background(), ref, *path)
		result, content = file, file.Content
	} else {
		var detail skills.Detail
		detail, err = c.service().Read(context.Background(), ref)
		result, content = detail, detail.Content
	}
	if err != nil {
		return skillError("skill show", err)
	}
	if *output == "json" {
		return json.NewEncoder(stdout).Encode(result)
	}
	// The bytes exactly as stored: no trailing newline is added or removed.
	_, err = stdout.Write(content)
	return err
}

// skillError maps a missing skill or file to exit 1 and every other refusal to
// invalid input, exit 2. The reason token is in the text either way.
func skillError(spelling string, err error) error {
	var project *skills.ProjectError
	if errors.As(err, &project) {
		return MapMetadataError(project.Err)
	}
	var refusal *skills.Refusal
	if errors.As(err, &refusal) && refusal.Code != skills.CodeNotFound && refusal.Code != skills.CodeFileNotFound {
		return usageError(spelling + ": " + err.Error())
	}
	return fmt.Errorf("%s: %w", spelling, err)
}
