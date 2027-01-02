package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/crevissepartners/projmux/internal/aiprovider"
	"github.com/crevissepartners/projmux/internal/services/approvals"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
)

// Refusal reason tokens of `agent approval list|answer`. Like the question
// tokens they are stable strings, carried verbatim in the error text of a
// usage error.
const (
	// permissionReasonNotFound: no request with that id belongs to the Agent.
	permissionReasonNotFound = "permission-not-found"
	// permissionReasonNotPending: the request was already answered, and the
	// first answer wins. That is an allow or deny from projmux, and equally a
	// request closed because it was answered in Claude Code's own prompt (or
	// its hook was canceled) before a projmux answer arrived.
	permissionReasonNotPending = "permission-not-pending"
	// permissionReasonExpired: the answer window ended.
	permissionReasonExpired = approvals.ReasonExpired
	// permissionReasonAnsweringOff: agent-approval-answering is not projmux.
	permissionReasonAnsweringOff = "permission-answering-off"
	// permissionReasonProviderUnsupported: the Agent is not Claude, Codex
	// or a process ACP Agent (Antigravity or Grok).
	permissionReasonProviderUnsupported = "permission-provider-unsupported"
	// permissionReasonDecisionUnavailable: the requested one-time decision is not
	// offered by Codex or the process ACP Agent.
	permissionReasonDecisionUnavailable = "permission-decision-unavailable"
)

// agentApprovalActions are the `agent approval` subcommands in help order.
var agentApprovalActions = []string{"review", "list", "answer"}

// agentPermissionRequest is one parsed `agent approval list|answer` argv.
type agentPermissionRequest struct {
	action    string
	spelling  string
	flags     resourceQueryFlags
	requestID string
	json      bool
	allow     bool
	via       string
}

// runPermissionApproval lists and answers one Agent's waiting permission
// requests without a picker.
//
// For a Claude Agent they are the requests the PermissionRequest hook `agent
// integrate claude` installs holds open while the central
// agent-approval-answering setting is `projmux`. An answer allows or denies
// that one tool call once. It never changes a permission rule, and the
// operator may already have answered the same request in Claude Code's own
// prompt, which stays usable: the first answer wins, and a later one is
// refused as permission-not-pending.
//
// For a Codex Agent they are the pending app-server approvals its exact native
// control binding reports, the same list `agent approval review` offers (see
// codexPermissionApproval). list works in either answering way; answer needs
// `projmux` and sends exactly one decision: accept for --allow, and for --deny
// decline when offered, otherwise cancel, which also interrupts the turn.
// grant-turn and exec-policy amendments are never sent; they stay with review.
// A process ACP Agent uses the saved one-time options of the owning host.
func (c *agentCommand) runPermissionApproval(args []string, stdout, stderr io.Writer) error {
	request, err := parseAgentPermissionArgs(args, stderr)
	if err != nil {
		return err
	}
	registry, err := c.loadRegistry()
	if err != nil {
		return MapMetadataError(err)
	}
	resolution, err := request.flags.resolve(selector.VerbTopic, false, registry)
	if err != nil {
		return MapMetadataError(err)
	}
	found, ok := registry.Agent(resolution.Matches[0].UID)
	if !ok {
		return fmt.Errorf("%s: resolved uid %q is no longer in the registry", request.spelling, resolution.Matches[0].UID)
	}
	agent := found.Clone()
	refuse := func(reason, detail string) error {
		return usageError(fmt.Sprintf("%s: agent/%s %s (%s); nothing was changed", request.spelling, agent.Metadata.Name, detail, reason))
	}
	if err := approvals.ValidateProvider(request.spelling, registry, agent); err != nil {
		return MapMetadataError(err)
	}
	switch provider := coremetadata.NormalizeProvider(agent.Spec.Provider); provider {
	case aiModeClaude, aiModeAntigravity, providerGrok:
	case aiModeCodex:
		if !approvals.Process(registry, agent) {
			return c.codexPermissionApproval(request, registry, agent, refuse, stdout)
		}
	default:
		return refuse(permissionReasonProviderUnsupported, fmt.Sprintf("is a %q Agent; permission requests apply only to --provider %s or %s", agent.Spec.Provider, aiModeClaude, aiModeCodex))
	}
	answering := c.permissionAnswering()
	if request.action == "list" {
		return c.listPermissionRequests(request, agent, answering, stdout)
	}
	if !approvals.Process(registry, agent) && answering != config.AgentApprovalAnsweringProjmux {
		return refuse(permissionReasonAnsweringOff, "has no captured permission requests while agent-approval-answering is claude; run `projmux config agent-approvals --answering projmux` first")
	}
	return c.answerPermissionRequest(request, agent, refuse, stdout, stderr)
}

// parseAgentPermissionArgs parses one `agent approval list|answer` argv. The
// Agent reference is required: the command addresses another Agent's prompt,
// so it never falls back to the active Pane.
func parseAgentPermissionArgs(args []string, stderr io.Writer) (agentPermissionRequest, error) {
	if len(args) == 0 || !slices.Contains([]string{"list", "answer"}, args[0]) {
		return agentPermissionRequest{}, usageError("agent approval requires " + strings.Join(agentApprovalActions, ", "))
	}
	request := agentPermissionRequest{action: args[0], spelling: "agent approval " + args[0]}
	fs := flag.NewFlagSet(request.spelling, flag.ContinueOnError)
	fs.SetOutput(stderr)
	setRouteUsage(fs)
	request.flags = resourceQueryFlags{kind: coremetadata.KindAgent}
	request.flags.register(fs)
	var output string
	var allow, deny bool
	if request.action == "list" {
		fs.StringVar(&output, "output", "", "result projection: json")
		fs.StringVar(&output, "o", "", "result projection: json (alias of --output)")
	}
	if request.action == "answer" {
		fs.BoolVar(&allow, "allow", false, "allow this one tool call once")
		fs.BoolVar(&deny, "deny", false, "deny this one tool call")
		fs.StringVar(&request.via, "via", agentapproval.ViaCLI, "self-reported answer channel: popup, cli, or an operator client name (unverified)")
	}
	positionals, err := parseWithPositionals(fs, args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return agentPermissionRequest{}, err
		}
		return agentPermissionRequest{}, flagParseError(err)
	}
	want, shape := 1, "<agent-ref>"
	if request.action == "answer" {
		want, shape = 2, "<agent-ref> <request-id>"
	}
	if len(positionals) != want {
		return agentPermissionRequest{}, usageError(fmt.Sprintf("%s requires %s", request.spelling, shape))
	}
	if output != "" && output != "json" {
		return agentPermissionRequest{}, usageError(fmt.Sprintf("%s: unsupported output %q; want json", request.spelling, output))
	}
	request.json = output == "json"
	request.flags.addPositionalRef(positionals[0])
	if request.action == "answer" {
		request.requestID = strings.TrimSpace(positionals[1])
		if allow == deny {
			return agentPermissionRequest{}, usageError(request.spelling + " requires exactly one of --allow or --deny")
		}
		request.allow = allow
		if err := approvals.ValidateVia(request.spelling, request.via); err != nil {
			return agentPermissionRequest{}, MapMetadataError(err)
		}
	}
	return request, nil
}

func (c *agentCommand) openApprovalStore() (*agentapproval.Store, error) {
	if c.approvalStore == nil {
		return nil, errors.New("the agent approval store is not configured")
	}
	store, err := c.approvalStore()
	if err == nil && store == nil {
		return nil, errors.New("the agent approval store is not configured")
	}
	return store, err
}

func (c *agentCommand) permissionAnswering() config.AgentApprovalAnswering {
	if c.approvalAnswering == nil {
		return config.AgentApprovalAnsweringClaude
	}
	return c.approvalAnswering()
}

// agentPermissionList is the `agent approval list -o json` projection.
type agentPermissionList struct {
	// Provider is claude, codex, antigravity or grok; it tells which fields a record carries.
	Provider  string                  `json:"provider"`
	AgentUID  string                  `json:"agentUID"`
	AgentName string                  `json:"agentName"`
	Answering string                  `json:"answering"`
	Requests  []agentPermissionRecord `json:"requests"`
}

// agentPermissionRecord is one waiting request with its full tool input.
//
// A Claude record always carries createdAt and deadline and never answers or
// answerable. A Codex record is the reverse: the provider holds the request,
// so projmux knows no creation time or deadline, and toolName is the approval
// kind while toolInput holds its kind-specific details.
type agentPermissionRecord struct {
	ID        string              `json:"id"`
	State     agentapproval.State `json:"state"`
	ToolName  string              `json:"toolName"`
	AgentType string              `json:"agentType,omitempty"`
	ToolInput json.RawMessage     `json:"toolInput"`
	CreatedAt time.Time           `json:"createdAt,omitzero"`
	Deadline  time.Time           `json:"deadline,omitzero"`
	// Answers are the `agent approval answer` flags that can settle a Codex or process ACP
	// request: allow, deny, both, or none.
	Answers []string `json:"answers,omitempty"`
	// DenyDecision is reject_once for an offered ACP denial, or the Codex decision --deny would send: decline (deny,
	// the turn continues) or cancel (deny and interrupt the turn). It is
	// empty when --deny cannot answer the request.
	DenyDecision string `json:"denyDecision,omitempty"`
	// Answerable reports whether an ACP Agent offers a one-time decision.
	// For native Codex it is false when its id is
	// ambiguous across raw request ids or no answer flag applies, and
	// `agent approval review` must answer it instead.
	Answerable *bool `json:"answerable,omitempty"`
	// ambiguous marks an id that names more than one pending Codex request.
	ambiguous bool
}

// agentPermissionListNote is the caveat every text list ends with.
const agentPermissionListNote = "note: a request may already have been answered in Claude Code's own prompt; the first answer wins\n"

func (c *agentCommand) listPermissionRequests(request agentPermissionRequest, agent coremetadata.Agent, answering config.AgentApprovalAnswering, stdout io.Writer) error {
	result, err := c.approvalService().ListStore(context.Background(), agent)
	if err != nil {
		return err
	}
	return c.writePermissionServiceList(request, result, stdout)
}

func writeAgentPermissionList(out io.Writer, result agentPermissionList, now time.Time) error {
	var b strings.Builder
	fmt.Fprintf(&b, "agent/%s approvals answering %s\n", result.AgentName, result.Answering)
	if len(result.Requests) == 0 {
		b.WriteString("no waiting permission requests\n")
	}
	for _, view := range result.Requests {
		tool := view.ToolName
		if aiprovider.IsACP(result.Provider) {
			tool = fmt.Sprintf("%q", tool)
		}
		fmt.Fprintf(&b, "%s\t%s\ttool %s", view.ID, view.State, tool)
		if view.AgentType != "" {
			fmt.Fprintf(&b, "\tsubagent %s", view.AgentType)
		}
		if aiprovider.IsACP(result.Provider) {
			if len(view.Answers) == 0 {
				b.WriteString("\tno one-time decision available")
			} else {
				fmt.Fprintf(&b, "\tone-time answers: %s", strings.Join(view.Answers, ", "))
				if view.DenyDecision == "reject_once" {
					b.WriteString(" (deny: reject_once)")
				}
			}
		} else if view.Answerable != nil {
			b.WriteString(codexPermissionAnswersText(view))
		}
		if !view.CreatedAt.IsZero() {
			fmt.Fprintf(&b, "\tcreated %s\tdeadline %s (%s left)", view.CreatedAt.UTC().Format(time.RFC3339),
				view.Deadline.UTC().Format(time.RFC3339), view.Deadline.Sub(now).Round(time.Second))
		}
		if aiprovider.IsACP(result.Provider) {
			b.WriteString("\n  input: ")
			writeAntigravityInput(&b, view.ToolInput)
			b.WriteByte('\n')
		} else {
			fmt.Fprintf(&b, "\n  input: %s\n", view.ToolInput)
		}
	}
	if aiprovider.IsACP(result.Provider) {
		b.WriteString("note: only offered one-time decisions are accepted; the first saved answer wins\n")
	} else if result.Provider == aiModeCodex {
		b.WriteString(codexPermissionListNote)
	} else {
		b.WriteString(agentPermissionListNote)
	}
	_, err := io.WriteString(out, b.String())
	return err
}

// answerPermissionRequest settles one request under the store lock. The store
// judges the state again under its lock, so of two racing answers exactly one
// lands, and a refusal changes nothing. An answer whose record took effect
// but whose directory sync failed succeeds with one warning line on stderr.
func (c *agentCommand) answerPermissionRequest(request agentPermissionRequest, agent coremetadata.Agent, refuse func(string, string) error, stdout, stderr io.Writer) error {
	result, err := c.approvalService().AnswerStore(context.Background(), approvalRequest(request), agent)
	if err != nil {
		return err
	}
	return writePermissionServiceAnswer(request, result, stdout, stderr)
}

// permissionAnswerError spells a store failure of a Claude answer that is not
// a refusal. An ErrAudit answer wrote nothing. An ErrNotCommitted answer wrote
// its allowed or denied line, then did not take effect, and the store followed
// that line with an uncommitted line, unless ErrUncommittedAudit says it could
// not. Either way the request is still waiting.
func permissionAnswerError(request agentPermissionRequest, err error) error {
	return approvals.AnswerError(approvalRequest(request), err)
}

// permissionStoreRefusal maps a store refusal onto its reason token.
func permissionStoreRefusal(err error) (string, string) {
	if errors.Is(err, agentapproval.ErrExpired) {
		return permissionReasonExpired, "expired; Claude Code's own prompt decides it"
	}
	return approvals.StoreRefusal(err)
}

// Stored inputs are compact JSON. Escape invisible characters for the
// terminal without changing the tool arguments or the machine projection.
func writeAntigravityInput(b *strings.Builder, input json.RawMessage) {
	for _, r := range string(input) {
		switch {
		case unicode.IsPrint(r):
			b.WriteRune(r)
		case r <= 0xffff:
			fmt.Fprintf(b, `\u%04x`, r)
		default:
			hi, lo := utf16.EncodeRune(r)
			fmt.Fprintf(b, `\u%04x\u%04x`, hi, lo)
		}
	}
}
