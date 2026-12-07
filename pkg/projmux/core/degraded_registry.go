package core

// DegradedRegistrySnapshot is one read-only Registry read that does not refuse a
// Registry whose rows decode but fail the Registry's structural validation.
//
// Snapshot holds the stored rows exactly as RegistrySnapshot does. Degraded
// reports that the rows fail validation, and Reason is that validation error's
// text; both are zero for a valid Registry. Ordinary mutations stay disabled
// for a degraded Registry; this read only reports it.
type DegradedRegistrySnapshot struct {
	Snapshot RegistrySnapshot
	Degraded bool
	Reason   string
}
