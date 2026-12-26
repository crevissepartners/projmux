package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/crevissepartners/projmux/internal/cli"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/core/selector"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

func (c *agentCommand) runProcessResumeCLI(agent coremetadata.Agent, flags resourceQueryFlags, model, effort string, prompt []string, stdout, stderr io.Writer, notices ...agentLifecycleNotices) error {
	mode, err := resolveLifecycleProjection("agent resume", flags.output)
	if err != nil {
		return usageError(err.Error())
	}
	if mode == cli.OutputModePaneID {
		return usageError("agent resume: process agents do not have a pane-id output")
	}
	paneCandidate, err := c.processResumeCandidate(processAgentResumeRequest{options: processAgentResumeOptions{Agent: selector.Ref{Kind: coremetadata.KindAgent, UID: agent.Metadata.UID}, allowHostLost: true}})
	if err != nil {
		return err
	}
	if paneCandidate.Record.Provider == aiModeClaude && strings.TrimSpace(strings.Join(prompt, " ")) == "" {
		return usageError("agent resume: process Claude requires -- <prompt>; stream-json emits init only after the first user frame")
	}
	options := processAgentResumeOptions{Agent: selector.Ref{Kind: coremetadata.KindAgent, UID: agent.Metadata.UID}, Model: model, Effort: effort, allowHostLost: true}
	if len(prompt) > 0 {
		options.Prompt = processResumeFirstFrame{Kind: "user", Text: strings.Join(prompt, " ")}
	}
	request, err := newProcessAgentResumeRequest(options)
	if err != nil {
		return err
	}
	ctx, cancel := processForegroundLifetime()
	defer cancel()
	result, err := c.resumeProcessAgent(ctx, request)
	if err != nil {
		return result.fail(err)
	}
	creator := c.rebind.create
	syncChanged, syncControls, syncAttention, err := result.resumeSynchronization(creator)
	if err != nil {
		return result.fail(err)
	}
	if err = result.writeResumeResult(creator, stdout, stderr, mode); err != nil {
		return result.fail(err)
	}
	if mode != cli.OutputModeNone && result.Previous.MayBeTruncated {
		if _, err = fmt.Fprintln(stderr, "previous generation: reconcile/unknown; last turn may have been truncated"); err != nil {
			return result.fail(err)
		}
	}
	if mode != cli.OutputModeNone && (result.Previous.InterruptedTurn != "" || len(result.Previous.Expired) > 0) {
		if _, err = fmt.Fprintf(stderr, "previous generation: interruptedTurn=%s expiredControls=%d\n", result.Previous.InterruptedTurn, len(result.Previous.Expired)); err != nil {
			return result.fail(err)
		}
	}
	for _, notice := range notices {
		notice.writeForMode(stderr, mode)
	}
	c.recoverQuestionOwner()
	return result.ownedWait(syncChanged, syncControls, syncAttention).run(ctx, cancel, processStdinEOFTrigger, stderr)
}

// ownedWait keeps resume's failure guidance: the recorded conversation is
// preserved unless another process already took this generation over.
func (r *processAgentResumeResult) ownedWait(changed func(processhost.Snapshot) error, controls func(context.Context) error, attention func() error) processOwnedWait {
	return processOwnedWait{owner: &r.owner, binding: r.Binding, changed: changed, controls: controls, attention: attention,
		endedElsewhere: true, fail: func(err error) error { return processResumeFailure(r.Binding, err) }}
}

// Failed resume preserves the Agent and its recorded conversation. Cleanup
// retires only the new owned generation; it never applies create's deletion.
func (r *processAgentResumeResult) fail(cause error) error {
	if r.hasNoChild() {
		cause = errors.Join(cause, r.restoreReservation())
	} else if r.Handle != nil {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := r.owner.waitProcessAgent(ctx, nil)
		cause = errors.Join(cause, err)
		cause = errors.Join(cause, r.restoreFailedStartSettings())
	}
	if r.Binding.Agent == "" {
		return cause
	}
	return processResumeFailure(r.Binding, cause)
}

func (r *processAgentResumeResult) resumeSynchronization(creator *createCommand) (func(processhost.Snapshot) error, func(context.Context) error, func() error, error) {
	if sync := r.deferredSynchronization; sync != nil {
		return sync.changed, sync.controls, sync.attention, nil
	}
	if r.owner.Provider == aiModeCodex {
		if err := r.activateCodexResumeAttention(); err != nil {
			return nil, nil, nil, err
		}
	} else {
		attention := newProcessAttentionStore(filepath.Dir(filepath.Dir(r.owner.registryPath)))
		records, err := attention.read()
		if err != nil {
			return nil, nil, nil, err
		}
		previous := ""
		if old, ok := records[r.Binding.Pane]; ok {
			// An earlier try of this takeover may already have written the row.
			retried := old.Binding == r.Binding && old.Provider == r.owner.Provider
			if old.Binding != r.previousBinding && !retried && !r.newestOfPane(old.Binding) {
				return nil, nil, nil, processhost.ErrStale
			}
			previous = old.Binding.Generation
		}
		if err = attention.activate(r.Binding, r.owner.Provider, previous); err != nil {
			return nil, nil, nil, err
		}
	}

	control, err := creator.newProcessCreateControl(r.owner)
	if err != nil {
		return nil, nil, nil, err
	}
	return func(snapshot processhost.Snapshot) error {
		if err := r.owner.recordProcessSnapshot(snapshot); err != nil {
			return err
		}
		return control.syncControls(context.Background())
	}, control.syncControls, func() error { return control.attention.sync(r.Handle, r.Binding) }, nil
}

// newestOfPane reports that the attention row of old, a generation of the same
// Agent and Pane, is behind this one: the Registry names this generation as the
// Pane's newest. A provider that dies while it starts moves the Registry on and
// writes no row. A newer generation writes its row only after the Registry names
// it, and activate refuses a row that changed since it was read.
func (r *processAgentResumeResult) newestOfPane(old processhost.Binding) bool {
	if old.Agent != r.Binding.Agent || old.Pane != r.Binding.Pane {
		return false
	}
	registry, err := intmetadata.NewStore(r.owner.registryPath).LoadReadOnly()
	if err != nil {
		return false
	}
	pane, found := registry.Pane(r.Binding.Pane)
	return found && pane.Status.ProcessSession != nil && pane.Status.ProcessSession.Binding == metadataProcessBinding(r.Binding)
}

func (r *processAgentResumeResult) writeResumeResult(creator *createCommand, stdout, stderr io.Writer, mode cli.OutputMode, detached ...bool) error {
	ownershipMode := "owned"
	if len(detached) > 0 && detached[0] {
		ownershipMode = "detached"
	}
	if err := writeSplitCWDNotices(stderr, r.owner.Notices); err != nil {
		return err
	}
	if mode != cli.OutputModeNone {
		ownership := stderr
		if mode == cli.OutputModeDefault {
			ownership = stdout
		}
		if _, err := fmt.Fprintf(ownership, "agent uid:%s pane uid:%s runtime=process foreground=%s\n", r.Binding.Agent, r.Binding.Pane, ownershipMode); err != nil {
			return err
		}
	}
	result := r.owner.Created
	result.action = cli.ActionReused
	receipt := processResumeReceipt(r.Binding, result.name)
	if mode != cli.OutputModeNone {
		writeAgentSettingsNotice(stderr, r.settingsApplication)
	}
	if mode == cli.OutputModeJSON && r.settingsApplication != nil {
		var existing bytes.Buffer
		if err := creator.writeResultsWithReceipt(&existing, "agent resume", mode, coremetadata.KindAgent, []createResult{result}, receipt); err != nil {
			return err
		}
		// Preserve the existing Items as raw JSON; no resource or receipt is rebuilt.
		var projection struct {
			APIVersion          string                    `json:"apiVersion"`
			Kind                string                    `json:"kind"`
			Items               json.RawMessage           `json:"items"`
			SettingsApplication *agentSettingsApplication `json:"settingsApplication,omitempty"`
		}
		if err := json.Unmarshal(existing.Bytes(), &projection); err != nil {
			return err
		}
		projection.SettingsApplication = r.settingsApplication
		return writeJSON(stdout, projection)
	}
	return creator.writeResultsWithReceipt(stdout, "agent resume", mode, coremetadata.KindAgent, []createResult{result}, receipt)
}

func processResumeReceipt(binding processhost.Binding, name string) cli.OperationReceipt {
	receipt := cli.NewReceipt(cli.OperationResumeAgent, cli.ReceiptTarget{Kind: string(coremetadata.KindAgent), UID: binding.Agent, Name: name}, cli.ReceiptEffects{
		Identity: cli.IdentityReused, Address: cli.AddressUnchanged, Topology: cli.TopologyUnchanged, DesiredState: cli.DesiredStateUnchanged, Runtime: cli.RuntimeMaterialized, Focus: cli.FocusUnchanged,
	})
	receipt.Add(string(coremetadata.KindAgent), binding.Agent, name, cli.ActionReused)
	receipt.SelectWindows(binding.Window)
	return receipt
}

// processResumeHasReference distinguishes a new turn after -- from the existing
// tmux spelling where -- introduces the Agent reference itself.
func processResumeHasReference(fs *flag.FlagSet, args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			return true
		}
		name, _, inline := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		registered := fs.Lookup(name)
		if registered == nil || inline {
			continue
		}
		boolean, ok := registered.Value.(interface{ IsBoolFlag() bool })
		if !ok || !boolean.IsBoolFlag() {
			i++
		}
	}
	return false
}

func processResumeFailure(binding processhost.Binding, cause error) error {
	var conflict *codexResumeAttentionConflict
	if errors.As(cause, &conflict) {
		return fmt.Errorf("agent resume: recorded conversation preserved for agent uid:%s pane uid:%s: %w", binding.Agent, binding.Pane, cause)
	}
	return fmt.Errorf("agent resume: recorded conversation preserved for agent uid:%s pane uid:%s; after this owned generation is retired, retry: projmux agent resume uid:%s -- <prompt>: %w", binding.Agent, binding.Pane, binding.Agent, cause)
}

const processResumeAttentionMismatch = "process-resume-attention-binding-mismatch"

// The attention record is an ownership fence, not proof of provider failure.
// A mismatched binding may be replaced only with exact child Wait evidence.
type codexResumeAttentionConflict struct {
	recorded, attention processhost.Binding
}

func (e *codexResumeAttentionConflict) Error() string {
	return fmt.Sprintf("%s: attention binding differs from the recorded process binding (recordedGeneration=%s attentionGeneration=%s); recorded conversation preserved for agent uid:%s pane uid:%s; inspect: projmux describe agent uid:%s; resolve the attention ownership conflict before retrying", processResumeAttentionMismatch, e.recorded.Generation, e.attention.Generation, e.recorded.Agent, e.recorded.Pane, e.recorded.Agent)
}

func (e *codexResumeAttentionConflict) Unwrap() error { return processhost.ErrResumeRefused }

func readCodexResumeAttention(registryPath string, recorded processhost.Binding) (*processAttentionRecord, error) {
	journal, err := terminationJournalForRegistryPath(registryPath)
	if err != nil {
		return nil, err
	}
	receipts, err := journal.read()
	if err != nil {
		return nil, err
	}
	return checkCodexResumeAttention(newProcessAttentionStore(filepath.Dir(filepath.Dir(registryPath))), recorded, receipts)
}

func checkCodexResumeAttention(store *processAttentionStore, recorded processhost.Binding, receipts []coremetadata.TerminationEvidence) (*processAttentionRecord, error) {
	records, err := store.read()
	if err != nil {
		return nil, err
	}
	old, ok := records[recorded.Pane]
	if !ok {
		return nil, nil
	}
	if old.Binding != recorded && !retiredCodexResumeAttention(old, recorded, receipts) {
		return nil, &codexResumeAttentionConflict{recorded: recorded, attention: old.Binding}
	}
	return &old, nil
}

func retiredCodexResumeAttention(old processAttentionRecord, recorded processhost.Binding, receipts []coremetadata.TerminationEvidence) bool {
	b := old.Binding
	if old.Provider != aiModeCodex || b.Project != recorded.Project || b.Window != recorded.Window || b.Agent != recorded.Agent || b.Pane != recorded.Pane || b.Generation == recorded.Generation || b.Operation == recorded.Operation || b.Host == "" {
		return false
	}
	for _, receipt := range receipts {
		if coremetadata.MatchesProcessWait(metadataProcessBinding(b), &receipt) {
			return true
		}
	}
	return false
}

// Recheck the whole preflight binding under the attention writer lock. A
// concurrent replacement cannot borrow retirement proof for another binding.
func (r *processAgentResumeResult) activateCodexResumeAttention() error {
	store := newProcessAttentionStore(filepath.Dir(filepath.Dir(r.owner.registryPath)))
	return store.update(func(records map[string]processAttentionRecord) error {
		old, exists := records[r.Binding.Pane]
		if exists && old.Binding == r.Binding && old.Provider == aiModeCodex {
			return nil
		}
		if (exists && (r.previousAttention == nil || old.Binding != r.previousAttention.Binding || old.Provider != r.previousAttention.Provider)) || (!exists && r.previousAttention != nil) {
			return &codexResumeAttentionConflict{recorded: r.previousBinding, attention: old.Binding}
		}
		records[r.Binding.Pane] = processAttentionRecord{Binding: r.Binding, Provider: aiModeCodex, Pending: map[string]processAttentionPending{}}
		return nil
	})
}
