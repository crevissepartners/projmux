package app

import mutationruntime "github.com/crevissepartners/projmux/internal/services/mutations/runtime"

func preparedResumeProjection(candidate processResumeCandidate, record *deferredLaunchRecord) mutationruntime.ProcessResumePreparation {
	return mutationruntime.PreparedResumeProjection(candidate, record)
}
