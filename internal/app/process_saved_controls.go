package app

import (
	"errors"

	"github.com/crevissepartners/projmux/internal/integrations/agents/agentapproval"
)

// savedControlsRetry collects what one synchronization left for the next one.
// Questions and approvals are kept apart, so one never hides the other.
type savedControlsRetry struct{ questions, approvals error }

// add keeps err when it is savedControlsRetryable and reports whether it is.
func (r *savedControlsRetry) add(err error) bool {
	switch {
	case savedApprovalsUnreadable(err):
		r.approvals = err
	case savedQuestionsRetryable(err):
		r.questions = err
	default:
		return false
	}
	return true
}

func (r *savedControlsRetry) err() error { return errors.Join(r.questions, r.approvals) }

// savedApprovalsUnreadable reports that the saved approval file could not be
// read. A lock it could not take or a refused write is not one.
func savedApprovalsUnreadable(err error) bool {
	var unreadable *agentapproval.UnreadableError
	return errors.As(err, &unreadable)
}

// savedControlsRetryable reports a synchronization that left only saved
// questions or approvals for the next one. It is no reason to stop a provider.
func savedControlsRetryable(err error) bool {
	return savedQuestionsRetryable(err) || savedApprovalsUnreadable(err)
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
