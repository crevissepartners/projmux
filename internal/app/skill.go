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

	"github.com/crevissepartners/projmux/internal/app/personacmd"
	"github.com/crevissepartners/projmux/internal/config"
	"github.com/crevissepartners/projmux/internal/core/skill"
	"github.com/crevissepartners/projmux/internal/core/terminaltext"
	"github.com/crevissepartners/projmux/internal/services/skills"
)

// skillCommand implements `projmux skill list|show|preview|set|delete`. A skill
// is a provider's file, not a Registry resource; the service owns every
// location, read and change decision and this command only parses argv, reads
// the given content and prints.
type skillCommand struct {
	homeDir   func() (string, error)
	lookupEnv func(string) string
	stdin     io.Reader
}

func newSkillCommand() *skillCommand {
	return &skillCommand{homeDir: os.UserHomeDir, lookupEnv: os.Getenv, stdin: os.Stdin}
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
	case "preview":
		return c.runPreview(args[1:], stdout, stderr)
	case "set":
		return c.runSet(args[1:], stdout, stderr)
	case "delete":
		return c.runDelete(args[1:], stdout, stderr)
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

// refFlags declares the flags that select the one skill a change names.
func refFlags(fs *flag.FlagSet, ref *skills.Ref) {
	fs.StringVar(&ref.Provider, "provider", "", "claude or codex (required)")
	fs.StringVar(&ref.Scope, "scope", "", "user, codexHome or project (required)")
	fs.StringVar(&ref.Project, "project", "", "the Project of a project skill")
	fs.StringVar(&ref.Project, "p", "", "alias of --project")
}

// content reads the new SKILL.md from a file, or from stdin when file is empty
// or "-". It reads at most one byte past the limit, which the service refuses.
func (c *skillCommand) content(spelling, file string) ([]byte, error) {
	source := c.stdin
	if source == nil {
		source = os.Stdin
	}
	if file != "" && file != "-" {
		opened, err := personacmd.OpenFileUnderParent(file)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", spelling, err)
		}
		defer opened.Close()
		source = opened
	}
	content, err := io.ReadAll(io.LimitReader(source, skill.MaxFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", spelling, err)
	}
	return content, nil
}

func (c *skillCommand) runPreview(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("skill preview", flag.ContinueOnError)
	fs.SetOutput(stderr)
	setRouteUsage(fs)
	var ref skills.Ref
	refFlags(fs, &ref)
	file := fs.String("file", "", "read the new SKILL.md from this file; - reads stdin")
	expected := fs.String("expect-digest", "", "the digest last read; omit to plan a create")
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
		return skillError("skill preview", err)
	}
	if len(operands) != 1 {
		printRouteUsage(stderr, "skill preview")
		return usageError("skill preview requires exactly one <name>")
	}
	ref.Name = operands[0]
	if *output != "text" && *output != "json" {
		return usageError("skill preview: -o must be text or json")
	}
	if err := skills.CheckChange(ref); err != nil {
		return skillError("skill preview", err)
	}
	content, err := c.content("skill preview", *file)
	if err != nil {
		return err
	}
	plan, err := c.service().Preview(context.Background(), ref, content, *expected)
	if err != nil {
		return skillError("skill preview", err)
	}
	if *output == "json" {
		return json.NewEncoder(stdout).Encode(plan)
	}
	list := func(values []string) string {
		if len(values) == 0 {
			return "-"
		}
		return terminaltext.EscapeControls(strings.Join(values, "; "))
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "action\t%s %s\n", plan.Action, terminaltext.EscapeControls(plan.Key))
	fmt.Fprintf(tw, "path\t%s\n", terminaltext.EscapeControls(plan.Path))
	fmt.Fprintf(tw, "resolved path\t%s\n", terminaltext.EscapeControls(plan.ResolvedPath))
	fmt.Fprintf(tw, "digest\t%s (%d bytes)\n", plan.Digest, plan.Size)
	fmt.Fprintf(tw, "errors\t%s\n", list(plan.Errors))
	fmt.Fprintf(tw, "escalations\t%s\n", list(plan.Escalations))
	var needed []string
	if plan.TargetConfirmationRequired {
		needed = append(needed, "--confirm-target "+plan.ResolvedPath)
	}
	if plan.ConfirmationRequired {
		needed = append(needed, "--yes")
	}
	fmt.Fprintf(tw, "set needs\t%s\n", list(needed))
	return tw.Flush()
}

func (c *skillCommand) runSet(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("skill set", flag.ContinueOnError)
	fs.SetOutput(stderr)
	setRouteUsage(fs)
	var ref skills.Ref
	var options skills.WriteOptions
	refFlags(fs, &ref)
	file := fs.String("file", "", "read the new SKILL.md from this file; - reads stdin")
	fs.StringVar(&options.ExpectedDigest, "expect-digest", "", "the digest last read; omit to create")
	fs.BoolVar(&options.Confirm, "yes", false, "confirm what the content adds")
	fs.StringVar(&options.ConfirmTarget, "confirm-target", "", "the resolved path of a write through a link")
	operands, err := parseWithPositionals(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return flagParseError(err)
	}
	// A bad value is reported before a missing name, as the flag's own refusal.
	if err := skills.CheckFilter(ref.Provider, ref.Scope); err != nil {
		return skillError("skill set", err)
	}
	if len(operands) != 1 {
		printRouteUsage(stderr, "skill set")
		return usageError("skill set requires exactly one <name>")
	}
	ref.Name = operands[0]
	if err := skills.CheckChange(ref); err != nil {
		return skillError("skill set", err)
	}
	content, err := c.content("skill set", *file)
	if err != nil {
		return err
	}
	result, err := c.service().Write(context.Background(), ref, content, options)
	if err != nil {
		return skillError("skill set", err)
	}
	verb := "updated"
	if result.Action == skills.ActionCreate {
		verb = "created"
	}
	_, err = fmt.Fprintf(stdout, "%s skill %s %s (%d bytes) at %s\n", verb, terminaltext.EscapeControls(result.Key),
		result.Digest, result.Size, terminaltext.EscapeControls(result.ResolvedPath))
	return err
}

func (c *skillCommand) runDelete(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("skill delete", flag.ContinueOnError)
	fs.SetOutput(stderr)
	setRouteUsage(fs)
	var ref skills.Ref
	refFlags(fs, &ref)
	expected := fs.String("expect-digest", "", "the digest last read (required)")
	yes := fs.Bool("yes", false, "confirm the deletion")
	operands, err := parseWithPositionals(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return flagParseError(err)
	}
	// A bad value is reported before a missing name, as the flag's own refusal.
	if err := skills.CheckFilter(ref.Provider, ref.Scope); err != nil {
		return skillError("skill delete", err)
	}
	if len(operands) != 1 {
		printRouteUsage(stderr, "skill delete")
		return usageError("skill delete requires exactly one <name>")
	}
	ref.Name = operands[0]
	result, err := c.service().Delete(context.Background(), ref, *expected, *yes)
	if err != nil {
		return skillError("skill delete", err)
	}
	if result.LinkOnly {
		_, err = fmt.Fprintf(stdout, "deleted skill %s: removed the link %s; %s is unchanged\n", terminaltext.EscapeControls(result.Key),
			terminaltext.EscapeControls(result.Path), terminaltext.EscapeControls(result.ResolvedPath))
		return err
	}
	_, err = fmt.Fprintf(stdout, "deleted skill %s: moved to %s\n", terminaltext.EscapeControls(result.Key), terminaltext.EscapeControls(result.TrashPath))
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
