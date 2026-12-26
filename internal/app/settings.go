package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/crevissepartners/projmux/internal/app/setupcmd"
	"github.com/crevissepartners/projmux/internal/app/updatecmd"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/i18n"
	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
	inttmux "github.com/crevissepartners/projmux/internal/integrations/tmux"
	"github.com/crevissepartners/projmux/internal/integrations/tmuxexec"
	"github.com/crevissepartners/projmux/internal/platformkeys"
	intpicker "github.com/crevissepartners/projmux/internal/ui/picker"
	intpickercompat "github.com/crevissepartners/projmux/internal/ui/pickercompat"
	"github.com/crevissepartners/projmux/internal/version"
)

type settingsCommand struct {
	ai           settingsAI
	switcher     settingsSwitcher
	update       updateRunner
	quit         quitRunner
	newAI        func() aiHookSettingsReader
	runner       intpickercompat.Runner
	nativePicker intpicker.Runner
	homeDir      func() (string, error)
	lookupEnv    func(string) string
	osStat       func(string) (os.FileInfo, error)
	runCommand   func(name string, args ...string) error
	runOutput    func(name string, args ...string) ([]byte, error)
	tmuxRunner   tmuxRunner
	// reloadAppServer lets a caller that runs outside tmux, a long-lived server,
	// reload the app server after a save. The route is then resolved from the
	// app-owned logical socket, never from an inherited TMUX.
	reloadAppServer          bool
	probeKeybinding          func(setupcmd.ProbeKey, time.Duration) (setupcmd.ProbeResult, error)
	nativeKeyCapture         func(context.Context) (string, bool, error)
	preferNativeKeyCapture   func() bool
	nativeKeyCaptureGrace    time.Duration
	physicalCaptureAvailable func() bool
	aiNotifyDiagnostics      func() []doctorAINotifyIntegration
	appServerHealth          func(hookAvailable bool) codexappserver.Health
	brokerDiagnostic         codexBrokerDiagnosticLookup
	// resourceRegistry is the read-only Registry projection the Project surfaces
	// display. It is a seam so a fixture can declare one instead of reaching for
	// whatever Registry the host machine has.
	resourceRegistry func() (coremetadata.Registry, error)
	feedback         *settingsFeedback

	// pendingNavigation and pendingFocus are the landing a Settings-root search
	// result asks for. Settings has no navigation state machine: descent is a
	// plain recursive Go call per View and every View funnels through runPicker,
	// so the landing is scripted input at that one funnel rather than a focus
	// argument threaded through the twelve section loops.
	//
	// pendingNavigation is the remaining chain of picker Values; runPicker pops
	// its head and answers Enter with it instead of rendering, and the owning
	// loop descends on its own. pendingFocus is the target row, applied as a
	// `start:pos` binding on the first frame that renders once the chain is
	// spent. Both are cleared together the moment a frame does not carry the
	// value the chain expects, so a landing never presses Enter on a row it did
	// not mean to.
	pendingNavigation []string
	pendingFocus      string
	// pendingFocusLabel is the same target named a second way: the localized
	// text the row renders in its name column. Rows whose picker Value is the
	// shared no-op sentinel, or is only assembled at render time from a saved
	// path, a resolved hex or a present/absent hook, have no value to match; the
	// name they display is the name the user searched for, so that is what the
	// landing matches when the value target finds nothing.
	pendingFocusLabel string
}

type settingsFeedback struct {
	Summary string
	Detail  string
}

var errSettingsClosed = errors.New("settings closed")

func newSettingsCommand(ai *aiCommand, switcher *switchCommand, update *updatecmd.Command, quit *quitCommand) *settingsCommand {
	c := &settingsCommand{
		nativePicker: intpicker.NativeRunner{In: os.Stdin, Out: os.Stdout},
		homeDir:      os.UserHomeDir,
		lookupEnv:    os.Getenv,
		osStat:       os.Stat,
		runCommand: func(name string, args ...string) error {
			return tmuxexec.Command(name, args...).Run()
		},
		runOutput: func(name string, args ...string) ([]byte, error) {
			return tmuxexec.Command(name, args...).Output()
		},
		tmuxRunner:             inttmux.ExecRunner{},
		nativeKeyCapture:       platformkeys.CaptureModifiedChord,
		preferNativeKeyCapture: platformkeys.Available,
		nativeKeyCaptureGrace:  100 * time.Millisecond,
		appServerHealth: func(hookAvailable bool) codexappserver.Health {
			health, _ := codexappserver.EnsureDefaultProxyReady(context.Background(), codexappserver.TriggerSettings, version.String(), hookAvailable)
			return health
		},
		brokerDiagnostic: defaultCodexBrokerDiagnosticLookup(),
	}
	// The concrete commands satisfy the settings role interfaces structurally.
	// Guard the nil pointers so the `c.<dep> == nil` checks keep their
	// pre-interface semantics (a nil *T stored in an interface is non-nil).
	if ai != nil {
		c.ai = ai
	}
	if switcher != nil {
		c.switcher = switcher
	}
	if update != nil {
		c.update = update
	}
	if quit != nil {
		c.quit = quit
	}
	c.newAI = func() aiHookSettingsReader {
		return newSettingsAIFallback(c.homeDir, c.lookupEnv)
	}
	return c
}

// statFile checks paths via the injected osStat seam, falling back to os.Stat
// for struct-literal constructions that leave the field nil.
func (c *settingsCommand) statFile(path string) (os.FileInfo, error) {
	if c.osStat != nil {
		return c.osStat(path)
	}
	return os.Stat(path)
}

// HomeDir reads the currently injected home directory provider.
// Callers retain responsibility for checking whether the provider is configured.
func (c *settingsCommand) HomeDir() (string, error) {
	return c.homeDir()
}

// LookupEnv reads the currently injected environment provider without fallback.
// Callers retain responsibility for checking whether the provider is configured.
func (c *settingsCommand) LookupEnv(key string) string {
	return c.lookupEnv(key)
}

func (c *settingsCommand) Run(args []string, stdout, stderr io.Writer) error {
	if len(args) != 0 {
		printRouteUsage(stderr, "settings")
		return NewUsageError("settings does not accept positional arguments")
	}
	if c.nativePicker == nil {
		return errors.New("native picker is not configured")
	}
	defer applyNativeUIThemeFromConfig(c.homeDir, c.lookupEnv, c.resolveSettingsProjectContext().Path)()

	tab := settingsRootTabGlobal
	for {
		result, err := c.runPicker(c.rootOptions(tab))
		if err != nil {
			if errors.Is(err, errSettingsClosed) {
				return nil
			}
			return err
		}
		if next, ok := settingsRootTabFromResultWithCurrent(result, tab); ok {
			ctx := c.resolveSettingsProjectContext()
			if next == settingsRootTabProject && !ctx.hasProject() {
				// Single-tab environment (no project context): the Project
				// chip renders disabled and Alt-Shift-Left/Alt-Shift-Right
				// (or a chip click) is a no-op. We stay on the current tab
				// rather than navigating into an empty Project scope.
				tab = settingsRootTabGlobal
				continue
			}
			tab = next
			continue
		}
		section := strings.TrimSpace(result.Value)
		if result.Key != "enter" || section == "" {
			return nil
		}
		if section == settingsNoopValue {
			continue
		}
		if _, _, isResult := parseSettingsRootResultValue(section); isResult {
			// A result row is a destination, never a control: the chain below
			// contains only View rows and the last step is a focus. A row the
			// walk could not give a chain stays inert rather than falling
			// through to runSection with a value no loop owns.
			landing, ok := c.settingsRootResultLanding(tab, section)
			if !ok || len(landing.Navigation) == 0 {
				continue
			}
			// The root frame has already been answered, so its own chain step
			// is entered here; runPicker replays the rest.
			c.pendingNavigation = landing.Navigation[1:]
			c.pendingFocus = landing.Focus
			c.pendingFocusLabel = landing.FocusLabel
			if err := c.runSection(landing.Navigation[0], stdout, stderr); err != nil {
				c.clearSettingsLanding()
				if errors.Is(err, errSettingsClosed) {
					return nil
				}
				return err
			}
			c.clearSettingsLanding()
			continue
		}

		if err := c.runSection(section, stdout, stderr); err != nil {
			if errors.Is(err, errSettingsClosed) {
				return nil
			}
			return err
		}
	}
}

func (c *settingsCommand) runSection(section string, stdout, stderr io.Writer) error {
	if section == settingsSectionProject {
		return c.runProjectPickerSection(stdout, stderr)
	}
	if section == settingsSectionAutomation {
		return c.runAutomationSection(stdout, stderr)
	}
	if section == settingsSectionProjectAutomation {
		return c.runProjectAutomationSection(stdout, stderr)
	}
	if section == settingsSectionProjectHooks {
		return c.runProjectHooksSection(stdout, stderr)
	}
	if section == settingsSectionProjectTrust {
		return c.runProjectTrustSection(stdout, stderr)
	}
	if section == settingsSectionAI {
		return c.runAISection(stdout, stderr)
	}
	if section == settingsSectionNotifications {
		return c.runNotificationsSection(stdout, stderr)
	}
	if section == settingsSectionKeybindings {
		return c.runKeybindingsSection(stdout, stderr)
	}
	if section == settingsSectionStatusbar {
		return c.runAppearanceSection(stdout, stderr)
	}
	if section == settingsSectionAbout {
		return c.runAboutSection(stdout, stderr)
	}

	for {
		options, err := c.sectionOptions(section)
		if err != nil {
			printRouteUsage(stderr, "settings")
			return err
		}
		result, err := c.runPicker(options)
		if err != nil {
			return err
		}
		action := strings.TrimSpace(result.Value)
		if result.Key != "enter" || action == "" {
			return errSettingsClosed
		}
		if action == settingsBackValue {
			return nil
		}
		if action == settingsNoopValue {
			continue
		}
		if err := c.executeWithFeedback(action, stdout, stderr); err != nil {
			return err
		}
	}
}

func (c *settingsCommand) runPicker(options intpickercompat.Options) (intpickercompat.Result, error) {
	options = withSettingsRenderedLabelSearchText(options)
	options = c.withSettingsFeedback(options)
	options = c.withSettingsScopeTabs(options)
	options = c.withSettingsClosePolicy(options)
	options = c.localizeSettingsOptions(options)
	if err := validateSettingsEntryContracts(options); err != nil {
		return intpickercompat.Result{}, err
	}
	// A frame a landing answers is still contract-checked above, so scripting
	// the descent cannot hide a builder that breaks the entry contract.
	if result, ok := c.settingsLandingStep(options); ok {
		return result, nil
	}
	// The focus index is resolved here, after every decorator: withSettingsFeedback
	// inserts a row at index 0 (or 1 behind a Back row), so an index a section
	// loop computed over its own Entries would be off by one.
	options = c.withSettingsLandingFocus(options)
	if options.Theme == nil {
		if source, err := configRenderThemeSource(c.homeDir, c.lookupEnv, c.resolveSettingsProjectContext().Path); err == nil {
			options = source.pickerCompatOptions(options)
		}
	}
	result, err := runNativePickerOption(c.homeDir, c.lookupEnv, settingsDirectionalPickerRunner{next: c.nativePicker}, options)
	if err != nil {
		if isNoSelectionExit(err) {
			return intpickercompat.Result{}, errSettingsClosed
		}
		return intpickercompat.Result{}, fmt.Errorf("run settings picker: %w", err)
	}
	c.clearSettingsFeedbackFor(strings.TrimSpace(result.Value))
	return result, nil
}

// settingsLandingStep answers one frame of a pending Settings-root landing
// without rendering it, so the section loop that owns the frame descends on its
// own and no loop needs a focus argument.
//
// The guard is deliberately unforgiving: the expected value must be a row of
// this very frame. It cannot be, and never becomes, "press whatever looks
// close" — if the row is not here the whole landing is abandoned and the frame
// renders normally, which is the same outcome the user gets when a destination
// disappeared between the search and the press.
//
// Nothing here re-checks that the value is a navigation row, because nothing
// here could: settingsEntryMetaForValue classifies genuine View openers such as
// `theme:tokens` and `keymap:<action>` as Action,
// since they share a prefix with mutations. The proof is upstream instead —
// settingsRootResultLandings only ever appends a chain step for a catalog node
// whose Kind is View — so an Action, Confirm, Edit or Toggle value can never
// reach this function.
func (c *settingsCommand) settingsLandingStep(options intpickercompat.Options) (intpickercompat.Result, bool) {
	if c == nil || len(c.pendingNavigation) == 0 {
		return intpickercompat.Result{}, false
	}
	want := c.pendingNavigation[0]
	if want == "" || !settingsOptionsHaveValue(options, want) {
		c.clearSettingsLanding()
		return intpickercompat.Result{}, false
	}
	c.pendingNavigation = c.pendingNavigation[1:]
	return intpickercompat.Result{Key: "enter", Value: want}, true
}

// withSettingsLandingFocus puts the cursor on the row a search result named.
// A missing target appends nothing, so the View opens on its first row: a
// result row is a destination, and a destination that is no longer rendered is
// not an error.
func (c *settingsCommand) withSettingsLandingFocus(options intpickercompat.Options) intpickercompat.Options {
	if c == nil || len(c.pendingNavigation) > 0 || (c.pendingFocus == "" && c.pendingFocusLabel == "") {
		return options
	}
	focus, label := c.pendingFocus, c.pendingFocusLabel
	c.pendingFocus = ""
	c.pendingFocusLabel = ""
	index, ok := settingsOptionsFocusIndex(options, focus, label)
	if !ok {
		return options
	}
	// `start:pos(N)` is 1-based and indexes the filtered list; Settings Views
	// carry an empty InitialQuery, so the Entries order is the filtered order.
	options.Bindings = append(append([]string(nil), options.Bindings...), fmt.Sprintf("start:pos(%d)", index+1))
	return options
}

func (c *settingsCommand) clearSettingsLanding() {
	if c == nil {
		return
	}
	c.pendingNavigation = nil
	c.pendingFocus = ""
	c.pendingFocusLabel = ""
}

func settingsOptionsHaveValue(options intpickercompat.Options, value string) bool {
	for _, entry := range options.Entries {
		if strings.TrimSpace(entry.Value) == value {
			return true
		}
	}
	return false
}

// settingsOptionsFocusIndex resolves a landing target to a row index. An exact
// value wins; otherwise the target is the stable leading segment of a row whose
// value carries the state Enter would apply, and the first row under it wins;
// otherwise the row is named by the text it renders.
//
// The order matters: a value is what the builder emits, so it identifies the
// row without reading anything the row displays. The label is the weaker of the
// two and is only reached when the value target named nothing or is not here.
func settingsOptionsFocusIndex(options intpickercompat.Options, focus, label string) (int, bool) {
	if focus != "" {
		for i, entry := range options.Entries {
			if strings.TrimSpace(entry.Value) == focus {
				return i, true
			}
		}
		for i, entry := range options.Entries {
			if strings.HasPrefix(strings.TrimSpace(entry.Value), focus+":") {
				return i, true
			}
		}
	}
	return settingsOptionsLabelFocusIndex(options, label)
}

// settingsOptionsLabelFocusIndex finds the row whose name column reads exactly
// like the target label.
//
// Only the name column counts, and only an exact match of it: a description is
// prose that neighbouring rows routinely repeat, and a containment test on the
// whole row would let "Storage" pick the row that merely mentions storage. Two
// rows with the same name focus neither — a wrong focus moves the user's cursor
// onto a control they did not search for, which is worse than opening on the
// View's first row, so an ambiguous target is dropped exactly like an unnamed
// one.
func settingsOptionsLabelFocusIndex(options intpickercompat.Options, label string) (int, bool) {
	label = strings.TrimSpace(label)
	if label == "" {
		return 0, false
	}
	found := -1
	for i, entry := range options.Entries {
		if settingsRowNameColumn(entry.Label) != label {
			continue
		}
		if found >= 0 {
			return 0, false
		}
		found = i
	}
	if found < 0 {
		return 0, false
	}
	return found, true
}

// settingsRowNameColumn is the name a rendered Settings row displays, with the
// escapes and the surrounding columns removed.
//
// Every row builder in settings_render.go writes the same shape: a one-cell
// glyph, the two-space gap, the name padded out to the name column, and — when
// the row has one — the two-space gap again and the description. So the name is
// what lies between the first and the second gap. This splits on that literal
// gap rather than measuring cells: the padding is already written into the
// string, and a second character-width table here would be a second authority
// on how wide a row is.
func settingsRowNameColumn(label string) string {
	plain := stripSettingsLabelANSI(label)
	if _, rest, ok := strings.Cut(plain, settingsLabelColumnGap); ok {
		plain = rest
	}
	name, _, _ := strings.Cut(plain, settingsLabelColumnGap)
	return strings.TrimSpace(name)
}

// settingsRootResultLanding resolves a rendered result row back to its
// destination. It replays the same walk that rendered the row, so the row and
// its destination cannot drift apart.
func (c *settingsCommand) settingsRootResultLanding(tab settingsRootTab, value string) (settingsRootResultLanding, bool) {
	_, landings := settingsRootResultLandings(tab, c.locale())
	landing, ok := landings[value]
	return landing, ok
}

// withSettingsClosePolicy makes the command's effective SettingsToggle alias
// authoritative at every depth, including older option builders that still
// carry the fallback close bindings. Non-close bindings remain untouched.
func (c *settingsCommand) withSettingsClosePolicy(options intpickercompat.Options) intpickercompat.Options {
	bindings := make([]string, 0, len(options.Bindings)+3)
	seen := map[string]bool{}
	for _, binding := range options.Bindings {
		_, action, ok := strings.Cut(strings.TrimSpace(binding), ":")
		if ok && strings.TrimSpace(action) == "abort" {
			continue
		}
		if binding = strings.TrimSpace(binding); binding != "" && !seen[binding] {
			bindings = append(bindings, binding)
			seen[binding] = true
		}
	}
	for _, binding := range c.settingsCloseBindings() {
		if binding = strings.TrimSpace(binding); binding != "" && !seen[binding] {
			bindings = append(bindings, binding)
			seen[binding] = true
		}
	}
	options.Bindings = bindings
	return options
}

// settingsDirectionalPickerRunner adds hierarchy navigation only at the
// Settings list boundary. Query forms, the key recorder, and the color grid
// retain their native Left/Right input semantics because they are transient
// input controls rather than catalogued Settings Views.
type settingsDirectionalPickerRunner struct {
	next intpicker.Runner
}

func (r settingsDirectionalPickerRunner) Run(options intpicker.Options) (intpicker.Result, error) {
	if r.next == nil {
		return intpicker.Result{}, errors.New("native picker is not configured")
	}
	if !settingsDirectionalListView(options) {
		return r.next.Run(options)
	}

	hasParent := false
	for _, item := range options.Items {
		if strings.TrimSpace(item.Value) == settingsBackValue {
			hasParent = true
			break
		}
	}
	options.Footer = settingsDirectionalFooter(options.Locale, options.Footer, hasParent)
	options.Actions = append(options.Actions,
		intpicker.Action{
			Key:    "right",
			Intent: intpicker.ActionCustom,
			Mutate: func(ctx intpicker.ActionContext) (intpicker.DeferredUpdate, error) {
				if settingsDirectionalIntentFor(ctx.Key, ctx.Value, hasParent) != settingsDirectionalForward {
					return intpicker.DeferredUpdate{}, nil
				}
				return intpicker.DeferredUpdate{Result: &intpicker.Result{Key: "enter", Value: ctx.Value, Query: ctx.Query}}, nil
			},
		},
		intpicker.Action{
			Key:    "left",
			Intent: intpicker.ActionCustom,
			Mutate: func(ctx intpicker.ActionContext) (intpicker.DeferredUpdate, error) {
				if settingsDirectionalIntentFor(ctx.Key, ctx.Value, hasParent) != settingsDirectionalBack {
					return intpicker.DeferredUpdate{}, nil
				}
				return intpicker.DeferredUpdate{Result: &intpicker.Result{Key: "enter", Value: settingsBackValue, Query: ctx.Query}}, nil
			},
		},
	)
	return r.next.Run(options)
}

func settingsDirectionalListView(options intpicker.Options) bool {
	return strings.HasPrefix(strings.TrimSpace(options.UI), "settings") &&
		len(options.Items) > 0 && options.Recorder == nil && !options.AcceptQuery && !options.ColorGrid
}

func settingsDirectionalFooter(locale i18n.Locale, footer string, hasParent bool) string {
	hint := settingsCatalogTextLocale(locale, "→: open row")
	if hasParent {
		hint += "  |  " + settingsCatalogTextLocale(locale, "←: back")
	}
	footer = strings.TrimSpace(footer)
	if footer == "" {
		return hint
	}
	return footer + "  |  " + hint
}

// withSettingsFeedback projects the most recent handled mutation result into
// the next Settings frame. The row deliberately reuses the Phase 0 passive
// entry contract: it cannot be selected as an action and cannot fall through
// to an unknown-action branch.
func (c *settingsCommand) withSettingsFeedback(options intpickercompat.Options) intpickercompat.Options {
	if c == nil || c.feedback == nil || !strings.HasPrefix(strings.TrimSpace(options.UI), "settings") {
		return options
	}
	entry := intpickercompat.Entry{
		Label:     settingsLabelInfoLocale(c.locale(), "Feedback", settingsFeedbackSummaryLocale(c.locale(), c.feedback.Summary), c.feedback.Detail),
		Value:     settingsNoopValue,
		SearchKey: "feedback mutation result success failure",
	}
	insertAt := 0
	if len(options.Entries) > 0 && options.Entries[0].Value == settingsBackValue {
		insertAt = 1
	}
	options.Entries = append(options.Entries, intpickercompat.Entry{})
	copy(options.Entries[insertAt+1:], options.Entries[insertAt:])
	options.Entries[insertAt] = entry
	return options
}

func settingsFeedbackSummaryLocale(locale i18n.Locale, summary string) string {
	for _, status := range []string{"complete", "failed"} {
		suffix := " " + status
		if label, ok := strings.CutSuffix(strings.TrimSpace(summary), suffix); ok {
			return settingsCatalogTextLocale(locale, label) + " " + settingsCatalogTextLocale(locale, status)
		}
	}
	return summary
}

func (c *settingsCommand) clearSettingsFeedbackFor(value string) {
	if c == nil || c.feedback == nil || value == "" || value == settingsNoopValue {
		return
	}
	c.feedback = nil
}

func (c *settingsCommand) setSettingsFeedback(summary, detail string) {
	if c == nil {
		return
	}
	c.feedback = &settingsFeedback{Summary: strings.TrimSpace(summary), Detail: strings.TrimSpace(detail)}
}

// runSettingsMutation is the common popup feedback boundary for Settings
// writes. Output remains mirrored to the command writers for CLI/test
// compatibility, while the last meaningful line is also made visible inside
// the alternate-screen picker. Mutation errors are handled here so the user
// can see and recover from them without losing the Settings popup.
func (c *settingsCommand) runSettingsMutation(label string, stdout, stderr io.Writer, mutate func(io.Writer, io.Writer) error) error {
	return c.runSettingsMutationResult(label, stdout, stderr, true, mutate)
}

func (c *settingsCommand) runObservedSettingsMutation(label string, stdout, stderr io.Writer, mutate func(io.Writer, io.Writer) error) error {
	return c.runSettingsMutationResult(label, stdout, stderr, false, mutate)
}

func (c *settingsCommand) runSettingsMutationResult(label string, stdout, stderr io.Writer, successIfSilent bool, mutate func(io.Writer, io.Writer) error) error {
	var out, errOut strings.Builder
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	outWriter := io.MultiWriter(stdout, &out)
	errWriter := io.MultiWriter(stderr, &errOut)
	if err := mutate(outWriter, errWriter); err != nil {
		c.setSettingsFeedback(label+" failed", err.Error())
		return nil
	}
	detail := lastSettingsFeedbackLine(errOut.String())
	if detail != "" {
		c.setSettingsFeedback(label+" failed", detail)
		return nil
	}
	detail = lastSettingsFeedbackLine(out.String())
	if detail == "" {
		if !successIfSilent {
			return nil
		}
		detail = "saved"
	}
	c.setSettingsFeedback(label+" complete", detail)
	return nil
}

func lastSettingsFeedbackLine(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}

// localizeSettingsOptions resolves the Settings-scoped locale (which honors the
// global config override via c.homeDir) and then delegates the field
// translation to the shared picker choke point. Because options.Locale is set
// here, the choke point reuses this locale rather than re-resolving from the
// environment, and translation is idempotent so there is no double-translation.
func (c *settingsCommand) localizeSettingsOptions(options intpickercompat.Options) intpickercompat.Options {
	options.Locale = c.locale()
	return localizePickerOptions(c.homeDir, c.lookupEnv, options)
}

func (c *settingsCommand) locale() i18n.Locale {
	return appLocale(c.homeDir, c.lookupEnv)
}

func (c *settingsCommand) backEntry() intpickercompat.Entry {
	return settingsBackEntryLocale(c.locale())
}

func (c *settingsCommand) navLabel(id string) string {
	return settingsNavLabelLocale(c.locale(), id)
}

func settingsNodeRowLabelLocale(locale i18n.Locale, id, glyph, color, description string) string {
	return settingsResolvedLabelLocale(locale, glyph, color, settingsNavLabelLocale(locale, id), description)
}

func settingsNodeRowLabelDimLocale(locale i18n.Locale, id, description string) string {
	return settingsResolvedLabelDimLocale(locale, settingsNavLabelLocale(locale, id), description)
}

func settingsNodeRowLabelInfoLocale(locale i18n.Locale, id, value, source string) string {
	return settingsResolvedLabelInfoLocale(locale, settingsNavLabelLocale(locale, id), value, source)
}

func (c *settingsCommand) nodeRowLabel(id, glyph, color, description string) string {
	return settingsNodeRowLabelLocale(c.locale(), id, glyph, color, description)
}

func (c *settingsCommand) nodeRowLabelDim(id, description string) string {
	return settingsNodeRowLabelDimLocale(c.locale(), id, description)
}

func (c *settingsCommand) nodeRowLabelInfo(id, value, source string) string {
	return settingsNodeRowLabelInfoLocale(c.locale(), id, value, source)
}

func (c *settingsCommand) rowLabel(glyph, color, name, description string) string {
	return settingsLabelLocale(c.locale(), glyph, color, name, description)
}

func (c *settingsCommand) rowLabelDim(name, description string) string {
	return settingsLabelDimLocale(c.locale(), name, description)
}

func (c *settingsCommand) rowLabelInfo(name, value, source string) string {
	return settingsLabelInfoLocale(c.locale(), name, value, source)
}

func (c *settingsCommand) withSettingsScopeTabs(options intpickercompat.Options) intpickercompat.Options {
	if !strings.HasPrefix(strings.TrimSpace(options.UI), "settings") || len(options.TitleChips) != 0 {
		return options
	}
	active := settingsRootTabGlobal
	if strings.HasPrefix(strings.TrimSpace(options.Prompt), "Settings > Project >") || strings.HasPrefix(strings.TrimSpace(options.UI), "settings-project") {
		active = settingsRootTabProject
	}
	options.TitleChips = settingsPassiveRootTabChipsLocale(active, c.resolveSettingsProjectContext().hasProject(), c.locale())
	return options
}

func (c *settingsCommand) execute(value string, stdout, stderr io.Writer) error {
	switch {
	case strings.HasPrefix(value, settingsActionPrefixAgentHost):
		return c.setAgentHost(strings.TrimPrefix(value, settingsActionPrefixAgentHost), stdout)
	case strings.HasPrefix(value, settingsActionPrefixAgentIdleSleep):
		return c.setAgentIdleSleep(strings.TrimPrefix(value, settingsActionPrefixAgentIdleSleep), stdout)
	case strings.HasPrefix(value, settingsActionPrefixAI):
		mode := strings.TrimPrefix(value, settingsActionPrefixAI)
		if c.ai == nil {
			return errors.New("the AI split mode is not configured")
		}
		return c.ai.setMode(mode)
	case strings.HasPrefix(value, settingsActionPrefixDesktopNotifyMode):
		return c.setDesktopNotifyMode(strings.TrimPrefix(value, settingsActionPrefixDesktopNotifyMode))
	case strings.HasPrefix(value, settingsActionPrefixHooks):
		return c.setProjectHooksMode(strings.TrimPrefix(value, settingsActionPrefixHooks))
	case strings.HasPrefix(value, settingsActionPrefixLiveResources):
		return c.setLiveResourcesMode(strings.TrimPrefix(value, settingsActionPrefixLiveResources))
	case strings.HasPrefix(value, settingsActionPrefixHUDVisibility):
		raw := strings.TrimPrefix(value, settingsActionPrefixHUDVisibility)
		if leaf, mode, ok := parseAgentUsageVisibilityAction(raw); ok {
			return c.setAgentUsageVisibility(leaf, mode)
		}
		if component, mode, ok := parseStatusbarHUDVisibilityAction(raw); ok {
			return c.setStatusbarHUDVisibility(component, mode)
		}
		component, mode, ok := parseStatusbarRowOneVisibilityAction(raw)
		if !ok {
			return fmt.Errorf("unknown status bar visibility action: %s", value)
		}
		return c.setStatusbarRowOneVisibility(component, mode)
	case strings.HasPrefix(value, settingsActionPrefixProjdir):
		action := strings.TrimPrefix(value, settingsActionPrefixProjdir)
		if c.switcher == nil {
			return errors.New("project root settings are not configured")
		}
		return c.switcher.executeProjdirSettingsAction(action, stdout, stderr)
	case strings.HasPrefix(value, settingsActionPrefixRuntimeDiagnostics):
		return c.setRuntimeDiagnosticsVisibility(strings.TrimPrefix(value, settingsActionPrefixRuntimeDiagnostics))
	case strings.HasPrefix(value, settingsActionPrefixStatusbar):
		return c.setStatusbarDecoration(strings.TrimPrefix(value, settingsActionPrefixStatusbar))
	case strings.HasPrefix(value, settingsActionPrefixSwitch):
		action := strings.TrimPrefix(value, settingsActionPrefixSwitch)
		if c.switcher == nil {
			return errors.New("project picker settings are not configured")
		}
		return c.switcher.executeSettingsAction(action, stdout, stderr, func() { printRouteUsage(stderr, "settings") })
	case strings.HasPrefix(value, settingsActionPrefixUpdate):
		action := strings.TrimPrefix(value, settingsActionPrefixUpdate)
		// The release-channel opt-in is settled before the runner check: it
		// writes a stored setting the next judgment reads, so it stays usable
		// even where no update runner is wired.
		if action == "release-channel" {
			return c.toggleReleaseChannelSetting()
		}
		if c.update == nil {
			return errors.New("update settings are not configured")
		}
		switch action {
		case "apply":
			// Surface success/failure inline and keep Settings open rather
			// than closing the whole UI on a handled update error (e.g. a
			// source/unknown install that cannot auto-update). The Installer
			// row already carries the manual guidance.
			if err := c.update.Run([]string{"apply"}, stdout, stderr); err != nil {
				_, _ = fmt.Fprintf(stdout, "Update failed: %v\n", err)
				return err
			}
			_, _ = fmt.Fprintln(stdout, "Update complete. Restart projmux to run the new version.")
			return nil
		case "check":
			if err := c.update.Run([]string{"check"}, stdout, stderr); err != nil {
				_, _ = fmt.Fprintf(stdout, "Update check failed: %v\n", err)
				return err
			}
			return nil
		default:
			return fmt.Errorf("unknown update settings action: %s", action)
		}
	case strings.HasPrefix(value, settingsActionPrefixWelcome):
		switch strings.TrimPrefix(value, settingsActionPrefixWelcome) {
		case "show":
			return c.runWelcomeSettingsViewer()
		default:
			return fmt.Errorf("unknown welcome settings action: %s", value)
		}
	case strings.HasPrefix(value, settingsActionPrefixQuit):
		if c.quit == nil {
			return errors.New("quit settings are not configured")
		}
		switch strings.TrimPrefix(value, settingsActionPrefixQuit) {
		case "open":
			return c.quit.Run(nil, stdout, stderr)
		default:
			return fmt.Errorf("unknown quit settings action: %s", value)
		}
	case strings.HasPrefix(value, settingsActionPrefixWorkdir):
		action := strings.TrimPrefix(value, settingsActionPrefixWorkdir)
		if c.switcher == nil {
			return errors.New("project picker settings are not configured")
		}
		return c.switcher.executeWorkdirSettingsAction(action, stdout, stderr)
	default:
		printRouteUsage(stderr, "settings")
		return fmt.Errorf("unknown settings action: %s", value)
	}
}

func (c *settingsCommand) executeWithFeedback(value string, stdout, stderr io.Writer) error {
	label, mutation := settingsMutationLabel(value)
	if !mutation {
		return c.execute(value, stdout, stderr)
	}
	return c.runSettingsMutation(label, stdout, stderr, func(out, errOut io.Writer) error {
		return c.execute(value, out, errOut)
	})
}

// settingsMutationLabel is the executable Settings mutation inventory. Keep
// this list closed: navigation/viewer values (Welcome, Quit, diagnostics and
// key capture/probe flows) must not be projected as generic mutation feedback.
func settingsMutationLabel(value string) (string, bool) {
	// The release channel toggle shares the `update:` prefix with check and
	// apply, but it installs nothing. Reporting it as "Update complete" one
	// row below "Update now" reads as if the binary had just been replaced,
	// so it names itself before the prefix scan can generalize it.
	if value == settingsUpdateReleaseChannel {
		return "Release channel", true
	}
	for _, candidate := range []struct {
		prefix string
		label  string
	}{
		{settingsActionPrefixAgentHost, "Default agent host"},
		{settingsActionPrefixAgentIdleSleep, "Idle agent sleep"},
		{settingsActionPrefixAI, "Default launch target"},
		{settingsActionPrefixDesktopNotifyMode, "Desktop delivery"},
		{settingsActionPrefixHooks, "Project automation policy"},
		{settingsActionPrefixLiveResources, "Resources"},
		{settingsActionPrefixHUDVisibility, "Status Bar visibility"},
		{settingsActionPrefixProjdir, "Primary discovery root"},
		{settingsActionPrefixStatusbar, "Status Bar"},
		{settingsActionPrefixSwitch, "Pinned Project"},
		{settingsActionPrefixUpdate, "Update"},
		{settingsActionPrefixWorkdir, "Discovery root"},
	} {
		if strings.HasPrefix(value, candidate.prefix) {
			return candidate.label, true
		}
	}
	return "", false
}

func (c *settingsCommand) runWelcomeSettingsViewer() error {
	for {
		result, err := c.runPicker(c.welcomeSettingsViewerOptions())
		if err != nil {
			return err
		}
		action := strings.TrimSpace(result.Value)
		if result.Key != "enter" || action == "" {
			return errSettingsClosed
		}
		switch action {
		case settingsBackValue:
			return nil
		case settingsNoopValue:
			continue
		default:
			return fmt.Errorf("unknown welcome viewer action: %s", action)
		}
	}
}

func (c *settingsCommand) welcomeSettingsViewerOptions() intpickercompat.Options {
	status, hasStatus := resolveWelcomeUpdateStatusFrom(c.update)
	var body strings.Builder
	locale := appLocale(c.homeDir, c.lookupEnv)
	_ = writeShellWelcome(&body, welcomeCurrentVersion(), status, hasStatus, false, false, false, welcomeWidthFromEnv(c.lookupEnv), locale)
	entries := []intpickercompat.Entry{c.backEntry()}
	for line := range strings.SplitSeq(strings.Trim(body.String(), "\n"), "\n") {
		entries = append(entries, intpickercompat.Entry{
			Label:     line,
			Value:     settingsNoopValue,
			SearchKey: "welcome shell bootstrap update skip",
		})
	}
	return intpickercompat.Options{
		UI:            "settings-about-welcome",
		Entries:       entries,
		Title:         settingsCatalogTextLocale(locale, "About") + " - " + settingsCatalogTextLocale(locale, "Welcome"),
		Prompt:        settingsCatalogTextLocale(locale, "Settings") + " > " + settingsCatalogTextLocale(locale, "About") + " > " + settingsCatalogTextLocale(locale, "Welcome") + " > ",
		Footer:        projmuxFooter("Back row: About  |  Esc: close settings"),
		DisableSearch: true,
		Bindings:      c.settingsCloseBindings(),
	}
}

func settingsBackEntry() intpickercompat.Entry {
	return settingsBackEntryLocale(settingsLocale())
}

func settingsBackEntryLocale(locale i18n.Locale) intpickercompat.Entry {
	return intpickercompat.Entry{
		Label: settingsNodeRowLabelLocale(locale, settingsNavInternalBack, settingsGlyphBack, settingsColorBack, ""),
		Value: settingsBackValue,
	}
}

func (c *settingsCommand) settingsCloseBindings() []string {
	if c == nil {
		return settingsCloseBindings()
	}
	return pickerCloseBindingsForPopupToggleMode(c.homeDir, c.lookupEnv, "ai-split-settings", "esc", "ctrl-c", "ctrl-alt-s")
}

func settingsCloseBindings() []string {
	return pickerCloseBindingsForPopupToggleMode(nil, nil, "ai-split-settings", "esc", "ctrl-c", "ctrl-alt-s")
}
