package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"reflect"
	"strings"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/localipc"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
	mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"
)

// Carry public argv and the exact read-only source proof, never planner pointers.
type processDetachedRelaunchRequest = mutationruntime.ProcessDetachedRelaunchRequest

type detachedRelaunchSessionKey struct{}
type processDetachedRelaunchSession struct {
	conn         net.Conn
	encoder      *json.Encoder
	decoder      *json.Decoder
	identity     coremetadata.ProcessIdentity
	registryPath string
	timer        *time.Timer
}

func detachedRelaunchSession(ctx context.Context) *processDetachedRelaunchSession {
	if ctx == nil {
		return nil
	}
	session, _ := ctx.Value(detachedRelaunchSessionKey{}).(*processDetachedRelaunchSession)
	return session
}

// previewRelaunch runs request as a dry run and returns the plan, or what it
// would refuse. It writes nothing.
func (c *agentCommand) previewRelaunch(reg coremetadata.Registry, target coremetadata.Agent, request agentRelaunchRequest) (agentHostTransferResult, error) {
	preview := request
	preview.dryRun = true
	var planned agentHostTransferResult
	planner := *c
	planner.hostTransferResult = &planned
	if err := planner.dispatchRelaunch(reg, target, preview, io.Discard, io.Discard); err != nil {
		return planned, err
	}
	if planned.Result.PromptRequired {
		return planned, usageError(fmt.Sprintf("agent relaunch: lost-host Claude requires an explicit first prompt; nothing was changed; recover with: %s", planned.Result.RelaunchCommand))
	}
	if planned.Result.ConfirmationRequired && !request.yes {
		return planned, usageError(fmt.Sprintf("agent relaunch: agent/%s is %s with interaction %s; restarting would cut that turn; re-run with --yes (%s); nothing was changed", target.Metadata.Name, target.Status.Phase, planned.Result.Interaction, relaunchReasonAgentBusy))
	}
	return planned, nil
}

func (c *agentCommand) runDetachedProcessRelaunch(reg coremetadata.Registry, target coremetadata.Agent, request agentRelaunchRequest, stdout, stderr io.Writer) error {
	// The public planner rejects unsupported destinations and validates the source
	// before a launcher exists. The owner repeats admission with the original caller.
	planned, err := c.previewRelaunch(reg, target, request)
	if err != nil {
		return err
	}
	if planned.Result.Unchanged {
		planned.Result.DryRun = false
		return writeAgentRelaunchResult(stdout, request, planned.Result)
	}
	if c.rebind == nil || c.rebind.create == nil {
		return errors.New("agent relaunch: process launcher unavailable")
	}
	args := []string{"uid:" + target.Metadata.UID, "--detach"}
	// Reparse the public request in the owner; no payload travels through argv.
	args = append(args, detachedRelaunchArgs(request)...)
	wire := processDetachedRelaunchRequest{Args: args, Source: target.Clone(), AllowHostLost: request.allowHostLost}
	if pane, found := reg.Pane(target.Status.PaneRef); found {
		clone := pane.Clone()
		wire.Pane = &clone
	}
	ctx, cancel := processForegroundLifetime()
	defer cancel()
	ctx, timeout := context.WithTimeout(ctx, processDetachedStartupTimeout)
	defer timeout()
	caller, _, err := localipc.Process(os.Getpid())
	if err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	_, err = mutationruntime.LaunchDetachedProcessRelaunch(ctx, executable, mutationruntime.ProcessDetachedRelaunchEnvelope{Relaunch: &wire, Caller: caller, RegistryPath: c.messagePaths.registryPath}, c.loadRegistry, stdout, stderr, nil, false)
	if err == nil {
		c.recoverQuestionOwner()
	}
	return c.detachedRelaunchFailure(reg, target, request, planned.processRecovery, err)
}

func detachedRelaunchArgs(r agentRelaunchRequest) []string {
	var args []string
	add := func(flag, value string) { args = append(args, flag, value) }
	if r.host != "" {
		add("--host", r.host)
	}
	if r.model != "" {
		add("--model", r.model)
	}
	if r.effort != "" {
		add("--effort", r.effort)
	}
	if r.profile != nil {
		value := *r.profile
		if value == "" {
			value = relaunchNone
		}
		add("--profile", value)
	}
	if r.instructions != nil {
		value := *r.instructions
		if value == "" {
			value = relaunchNone
		}
		add("--instructions", value)
	}
	if len(r.reset) > 0 {
		var value strings.Builder
		for i, item := range r.reset {
			if i > 0 {
				value.WriteString(",")
			}
			value.WriteString(item)
		}
		add("--reset", value.String())
	}
	if r.yes {
		args = append(args, "--yes")
	}
	if r.json {
		add("-o", "json")
	}
	if r.socket.socket != "" {
		add("--socket", r.socket.socket)
	}
	if r.socket.socketPath != "" {
		add("--socket-path", r.socket.socketPath)
	}
	if len(r.prompt) > 0 {
		args = append(args, "--")
		args = append(args, r.prompt...)
	}
	return args
}

func runProcessDetachedRelaunchOwner(conn net.Conn, encoder *json.Encoder, decoder *json.Decoder, req processDetachedRequest, identity coremetadata.ProcessIdentity, creator *createCommand, command *agentCommand) error {
	wire := req.Relaunch
	request, err := parseAgentRelaunchArgs(wire.Args, io.Discard)
	if err != nil {
		return detachedOwnerRelaunchRequestInvalid.because(err)
	}
	if (req.RelaunchContext == nil && (!request.detach || request.dryRun)) || request.agentRef != "uid:"+wire.Source.Metadata.UID {
		return detachedOwnerRelaunchRequestInvalid
	}
	request.allowHostLost = wire.AllowHostLost
	request.prepare = wire.Prepare
	if request.dryRun {
		// The SDK previews a deleted headless Pane without writing it back.
		command = command.previewingDeletedProcessPane(wire.Source.Metadata.UID)
	}
	reg, err := command.loadRegistry()
	if err != nil {
		return detachedOwnerRegistryUnreadable.because(err)
	}
	target, found := reg.Agent(wire.Source.Metadata.UID)
	if !found || !detachedRelaunchSourceEqual(target, &wire.Source) {
		return encodeDetachedRelaunchError(encoder, identity, processhost.Binding{}, nil, processhost.ErrStale)
	}
	if wire.Pane != nil {
		pane, present := reg.Pane(wire.Pane.Metadata.UID)
		if !present || !reflect.DeepEqual(pane.Status.Activation, wire.Pane.Status.Activation) || !relaunchSourceRecordEqual(pane.Status.ProcessSession, wire.Pane.Status.ProcessSession, request.yes) {
			return encodeDetachedRelaunchError(encoder, identity, processhost.Binding{}, nil, processhost.ErrStale)
		}
	}
	life, cancel := processForegroundLifetime()
	defer cancel()
	life = newProcessIdleSleeper(command).withContext((processOwnerLifetime{}).withContext(life))
	session := &processDetachedRelaunchSession{conn: conn, encoder: encoder, decoder: decoder, identity: identity, registryPath: req.RegistryPath}
	session.timer = time.AfterFunc(processDetachedStartupTimeout, cancel)
	defer session.timer.Stop()
	life = context.WithValue(life, detachedRelaunchSessionKey{}, session)
	call := *command
	// The source cannot evade self-target admission by the detached session hop.
	call.processAncestors = creator.processAncestors
	call.hostTransferContext = life
	call.hostTransferResult = &agentHostTransferResult{}
	if req.RelaunchContext != nil {
		return call.runSDKProcessRelaunchOwner(life, cancel, session, reg, target.Clone(), request)
	}
	err = call.dispatchRelaunch(reg, target.Clone(), request, io.Discard, io.Discard)
	if err != nil {
		_ = encoder.Encode(processDetachedReply{Owner: identity, Error: err.Error()})
	}
	return err
}

// relaunchSourceRecordEqual compares the session record the owner reads with the
// one its caller read. A confirmed relaunch may cut the current turn, so the
// turn and its pending controls may have moved on. Without confirmation they may
// not: a turn can be recorded before the Agent's interaction says it is busy.
func relaunchSourceRecordEqual(current, planned *coremetadata.ProcessSessionRecord, confirmed bool) bool {
	if confirmed && current != nil && planned != nil {
		current, planned = current.Clone(), planned.Clone()
		current.TurnID, planned.TurnID = "", ""
		current.Pending, planned.Pending = nil, nil
	}
	return processResumeRecordEqual(current, planned)
}

func detachedRelaunchSourceEqual(a, b *coremetadata.Agent) bool {
	return mutationruntime.DetachedRelaunchSourceEqual(a, b)
}

func (s *processDetachedRelaunchSession) finishOwned(ctx context.Context, cancel context.CancelFunc, owned *processAgentResumeResult, sync processRelaunchSynchronization, result agentRelaunchResult, request agentRelaunchRequest, fail func(error) error, beforeOwned ...func() error) error {
	rollback := func(cause error) error {
		cancel()
		return encodeDetachedRelaunchError(s.encoder, s.identity, owned.Binding, &result, fail(cause))
	}
	if err := s.encoder.Encode(processDetachedReply{Owner: s.identity, Binding: owned.Binding, Phase: "starting"}); err != nil {
		return rollback(err)
	}
	var output bytes.Buffer
	if err := writeAgentRelaunchResult(&output, request, result); err != nil {
		return rollback(err)
	}
	raw, _ := json.Marshal(result)
	reply := processDetachedReply{Relaunch: raw, Owner: s.identity, Binding: owned.Binding, Stdout: output.String(), Stderr: fmt.Sprintf("agent uid:%s pane uid:%s runtime=process foreground=detached\n", owned.Binding.Agent, owned.Binding.Pane)}
	if owned.Previous.MayBeTruncated {
		reply.Stderr += processRelaunchHostLostNotice + "\n"
	}
	if err := s.encoder.Encode(reply); err != nil {
		return rollback(err)
	}
	if err := detachedResumeCommit(ctx, s.decoder, owned); err != nil {
		return rollback(err)
	}
	log, err := newProcessDetachedLog(s.registryPath, owned.Binding)
	if err != nil {
		return rollback(err)
	}
	defer log.file.Close()
	for _, finish := range beforeOwned {
		if err := finish(); err != nil {
			return rollback(err)
		}
	}
	if err := s.encoder.Encode("owned"); err != nil {
		return rollback(err)
	}
	s.timer.Stop()
	_ = s.conn.Close()
	return processRelaunchOwnedWait(owned, sync).run(ctx, cancel, nil, log)
}

func (s *processDetachedRelaunchSession) finishClaim(ctx context.Context, cancel context.CancelFunc, c *agentCommand, claim *deferredProcessClaim, record, previous *deferredLaunchRecord, result agentRelaunchResult, request agentRelaunchRequest) error {
	binding := processSchemaBinding(claim.record.Binding)
	fail := func(cause error) error {
		cancel()
		cause = errors.Join(cause, claim.Close())
		cause = errors.Join(cause, c.rollbackDetachedRelaunchClaim(record, previous))
		return encodeDetachedRelaunchError(s.encoder, s.identity, binding, &result, cause)
	}
	result.Phase = coremetadata.PhaseOffline
	result.NewPaneUID = binding.Pane
	result.Outcome = personaOutcomeResumed
	if result.Restart {
		result.Outcome = personaOutcomeRestarted
	}
	var output bytes.Buffer
	if err := writeAgentRelaunchResult(&output, request, result); err != nil {
		return fail(err)
	}
	raw, _ := json.Marshal(result)
	reply := processDetachedReply{Relaunch: raw, Owner: s.identity, Binding: binding, Claim: &claim.record, Stdout: output.String(), Stderr: fmt.Sprintf("agent uid:%s pane uid:%s runtime=process foreground=detached claim=waiting\n", binding.Agent, binding.Pane)}
	if err := s.encoder.Encode(reply); err != nil {
		return fail(err)
	}
	var commit string
	if err := s.decoder.Decode(&commit); err != nil {
		return fail(err)
	}
	if commit != "commit" || ctx.Err() != nil {
		return fail(errors.New("process-detached-commit-invalid"))
	}
	unlock, err := lockDeferredClaim(claim.path)
	if err != nil {
		return fail(err)
	}
	err = c.checkDeferredClaim(binding.Agent, claim)
	unlock()
	if err != nil {
		return fail(err)
	}
	logBinding := binding
	logBinding.Generation += "-claim-" + claim.record.Nonce
	log, err := newProcessDetachedLog(s.registryPath, logBinding)
	if err != nil {
		return fail(err)
	}
	defer log.file.Close()
	if err := s.encoder.Encode("owned"); err != nil {
		return fail(err)
	}
	s.timer.Stop()
	_ = s.conn.Close()
	claim.stderr = log
	owned, err := claim.WaitPeer(ctx)
	if err != nil {
		if owned.Handle == nil && (ctx.Err() != nil || deferredStopEnded(err)) {
			return nil
		}
		return err
	}
	changed, controls, attention, err := owned.resumeSynchronization(c.rebind.create)
	if err != nil {
		return owned.fail(err)
	}
	return owned.ownedWait(changed, controls, attention).run(ctx, cancel, nil, log)
}

// Only an exact child-free preparation can be restored. Another claimant,
// changed recipe, or provider birth fences rollback instead of stopping peers.
func (c *agentCommand) rollbackDetachedRelaunchClaim(record, previous *deferredLaunchRecord) error {
	unlock, err := lockDeferredClaim(c.deferredClaimPath(record.Agent))
	if err != nil {
		return err
	}
	defer unlock()
	if err = c.checkDeferredClaim(record.Agent, nil); err != nil {
		return err
	}
	current, err := c.readDeferredLaunch(record.Agent)
	if err != nil {
		return err
	}
	if deferredLaunchDigest(current) != deferredLaunchDigest(record) {
		return processhost.ErrStale
	}
	_, err = c.rebind.create.store.update(func(reg *coremetadata.Registry) error {
		agent, ok := reg.Agent(record.Agent)
		pane, ambiguous := processResumePane(*reg, record.Agent)
		if !ok || ambiguous || pane == nil || agent.Status.Phase != coremetadata.PhaseOffline || !pane.Status.Activation.IsZero() || !processResumeRecordEqual(pane.Status.ProcessSession, &record.Retired) || !(sameHostTransferSpec(agent.Spec, record.NewSpec) && reflect.DeepEqual(agent.Metadata.Annotations, record.NewAnnotations) || sameHostTransferSpec(agent.Spec, record.OldSpec) && reflect.DeepEqual(agent.Metadata.Annotations, record.OldAnnotations)) {
			return processhost.ErrStale
		}
		agent.Spec = record.OldSpec
		agent.Metadata.Annotations = record.OldAnnotations
		return nil
	})
	if err != nil {
		return err
	}
	path := c.deferredStatePath("deferred-launches", record.Agent)
	if previous != nil {
		return writeDeferredState(path, previous)
	}
	err = os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func awaitDetachedRelaunchCleanup(command *createCommand, req processDetachedRequest, owner coremetadata.ProcessIdentity, ready processDetachedReply) error {
	return mutationruntime.AwaitDetachedProcessRelaunchCleanup(command.store.snapshot, req.RegistryPath, *req.Relaunch, owner)
}

// The preview carries the exact recipe's command, never permission to recover.
// Recheck current ownership after failure using the existing recovery barrier.
func (c *agentCommand) detachedRelaunchFailure(reg coremetadata.Registry, target coremetadata.Agent, request agentRelaunchRequest, recovery string, cause error) error {
	if cause == nil || !request.allowHostLost || recovery == "" || strings.Contains(cause.Error(), "recover with:") {
		return cause
	}
	call := *c
	call.processResumeHostLost = true
	return fmt.Errorf("agent relaunch: recorded conversation retained; %s: %w", call.processRelaunchFailureRecovery(reg, target, request, recovery), cause)
}
