package app

import (
	"errors"
	"fmt"
	"slices"

	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// processRunEnded reports proof that this run is over: the Registry holds
// another one, its provider process is gone, or its control is closed. Only
// that is a reason to stop a provider. Every other failure judged nothing, and
// the same synchronization is tried again.
func processRunEnded(err error) bool {
	return !errors.Is(err, processhost.ErrNotJudged) &&
		(errors.Is(err, processhost.ErrStale) || errors.Is(err, processhost.ErrClosed))
}

// notJudged marks a failure that says nothing about the run it happened in.
func notJudged(err error) error {
	if err == nil || errors.Is(err, processhost.ErrNotJudged) {
		return err
	}
	return fmt.Errorf("%w: %w", processhost.ErrNotJudged, err)
}

// synchronizeProcessRun records a changed Snapshot and synchronizes its
// controls. A record that could not be written does not hold the controls up;
// proof that the run is over is returned alone, so nothing beside it hides it.
func synchronizeProcessRun(owner *processAgentCreateResult, snapshot processhost.Snapshot, controls func() error) error {
	recordErr := owner.recordProcessSnapshot(snapshot)
	if processRunEnded(recordErr) {
		return recordErr
	}
	controlErr := controls()
	if processRunEnded(controlErr) || recordErr == nil {
		return controlErr
	}
	return errors.Join(notJudged(recordErr), controlErr)
}

// savedControlsRetry collects what one synchronization left for the next one,
// after the run itself was proved current. Questions, approvals and everything
// else are kept apart, so one never hides the other.
type savedControlsRetry struct{ questions, approvals, others error }

// add keeps err for the next synchronization and reports whether there is one.
func (r *savedControlsRetry) add(err error) bool {
	switch {
	case err == nil:
		return false
	case savedApprovalsUnreadable(err):
		r.approvals = err
	case savedQuestionsRetryable(err):
		r.questions = err
	default:
		r.others = notJudged(err)
	}
	return true
}

func (r *savedControlsRetry) err() error { return errors.Join(r.questions, r.approvals, r.others) }

// savedApprovalsUnreadable reports that the saved approval file could not be
// read. A lock it could not take or a refused write is not one.
func savedApprovalsUnreadable(err error) bool {
	var unreadable *agentapproval.UnreadableError
	return errors.As(err, &unreadable)
}

// savedRecordGone reports that the store holds no record of a request that is
// still pending.
func savedRecordGone(err error) bool {
	return errors.Is(err, agentquestion.ErrNotFound) || errors.Is(err, agentapproval.ErrNotFound)
}

// createSavedQuestion saves a waiting question. An id names one exact request
// of one run, so a record already saved for it, as after a write that failed
// once it was in place, is that question.
func createSavedQuestion(store *agentquestion.Store, record agentquestion.Record) error {
	_, err := store.Create(record)
	if errors.Is(err, agentquestion.ErrInvalidRecord) {
		saved, found, readErr := store.Get(record.ID)
		if readErr == nil && found && saved.AgentUID == record.AgentUID && saved.PaneUID == record.PaneUID && saved.SessionID == record.SessionID && saved.Generation == record.Generation && saved.RequestID == record.RequestID {
			return nil
		}
	}
	return unreadableSaved(err)
}

// createSavedApproval is createSavedQuestion for a permission request.
func createSavedApproval(store *agentapproval.Store, record agentapproval.Record) error {
	_, err := store.Create(record)
	if errors.Is(err, agentapproval.ErrCommittedNotSynced) {
		return nil
	}
	if errors.Is(err, agentapproval.ErrInvalidRecord) {
		saved, found, readErr := store.Get(record.ID)
		if readErr == nil && found && saved.AgentUID == record.AgentUID && saved.PaneUID == record.PaneUID && saved.SessionID == record.SessionID && saved.ToolName == record.ToolName {
			return nil
		}
	}
	return err
}

// closeSavedApproval closes the record of an approval that is no longer
// pending. It returns only an unreadable file, for which the caller keeps the
// approval tracked so its record does not stay waiting unnoticed. Any other
// failure is dropped: the record then expires at its deadline.
func closeSavedApproval(store *agentapproval.Store, id string) error {
	if _, err := store.Close(id, agentapproval.CloseReasonCanceled); savedApprovalsUnreadable(err) {
		return err
	}
	return nil
}

// stillPending reports that the host holds request unanswered: a response that
// failed before the host consumed it reached nobody.
func stillPending(request processhost.Request, observe func() (processhost.Snapshot, error)) bool {
	snap, err := observe()
	return err == nil && slices.ContainsFunc(snap.Pending, func(pending processhost.Request) bool {
		return pending.ID == request.ID && pending.Turn == request.Turn
	})
}

// settleResponse reads a failed response. A request the host consumed for it is
// never answered again, so the control of a provider that waits for it is over.
func settleResponse(request processhost.Request, observe func() (processhost.Snapshot, error), err error) error {
	if err == nil || processRunEnded(err) || stillPending(request, observe) {
		return err
	}
	return fmt.Errorf("%w: %w", processhost.ErrClosed, err)
}

// settleDirect ends the claim of a direct answer. A request the host still
// holds was given no answer, so its question waits again.
func settleDirect(store *agentquestion.Store, receipt agentquestion.Record, request processhost.Request, observe func() (processhost.Snapshot, error), respondErr error) error {
	if respondErr != nil && stillPending(request, observe) {
		return store.ReopenDirect(receipt)
	}
	return store.FinishDirect(receipt, respondErr == nil)
}
