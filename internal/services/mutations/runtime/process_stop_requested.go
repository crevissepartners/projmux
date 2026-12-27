package runtime

import (
	"context"
	"errors"
	"reflect"
	"time"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	intmetadata "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

// caller is the context whose deadline the caller of the Stop set.
func (s *ProcessAgentStopper) caller(admission context.Context) context.Context {
	if s.RetirementContext != nil {
		return s.RetirementContext
	}
	return admission
}

// afterProvider bounds the work left once the provider has ended. Cancellation
// no longer reaches it; the deadline of the caller does.
func (s *ProcessAgentStopper) afterProvider(admission context.Context) (context.Context, context.CancelFunc) {
	caller := s.caller(admission)
	limit := time.Now().Add(ProcessStopRecordTimeout)
	if deadline, ok := caller.Deadline(); ok && deadline.Before(limit) {
		limit = deadline
	}
	return context.WithDeadline(context.WithoutCancel(caller), limit)
}

// markStopRequested leaves the explicit request mark on a generation that has
// ended. The Agent is stopped whether or not the mark is written, so only a
// newer generation in its place is still an error.
func (s *ProcessAgentStopper) markStopRequested(admission context.Context, retired coremetadata.Pane) error {
	ctx, cancel := s.afterProvider(admission)
	defer cancel()
	err := s.recordStopRequested(ctx, retired)
	if errors.Is(err, processhost.ErrStale) {
		return err
	}
	s.StopRequestUnrecorded = err
	return nil
}

// recordStopRequested runs only after successful Stop/claim retirement. Its
// transaction cannot retarget a new generation or supply any termination proof.
func (s *ProcessAgentStopper) recordStopRequested(ctx context.Context, retired coremetadata.Pane) error {
	update := s.Update
	if update == nil {
		update = intmetadata.NewStore(s.RegistryPath).UpdateConvergentContext
	}
	_, _, err := update(ctx, func(reg *coremetadata.Registry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		record := retired.Status.ProcessSession
		current, ok := reg.Pane(retired.Metadata.UID)
		target, found := reg.Agent(retired.Metadata.OwnerUID())
		exact, ambiguous := ProcessAgentPane(*reg, retired.Metadata.OwnerUID())
		if record == nil || !ok || !found || ambiguous || exact == nil || exact.Metadata.UID != retired.Metadata.UID ||
			current.Metadata.OwnerUID() != retired.Metadata.OwnerUID() || target.Status.PaneRef != retired.Metadata.UID ||
			target.Status.Phase != coremetadata.PhaseOffline || !current.Status.Activation.IsZero() ||
			current.Status.ProcessSession == nil || current.Status.ProcessSession.Binding != record.Binding ||
			!reflect.DeepEqual(current.Status.LastTermination, retired.Status.LastTermination) ||
			!reflect.DeepEqual(target.Status.LastTermination, retired.Status.LastTermination) {
			return processhost.ErrStale
		}
		current.Status.ProcessSession.StopRequested = true
		return nil
	})
	return err
}
