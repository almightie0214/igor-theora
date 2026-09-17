package studio

import "context"

// CaptureAdmittedConflictImplementation binds production capture to the actual
// completed Studio Run; a caller cannot substitute a different manifest or use
// a proposal as a Review result. Git provenance and lease checks remain shared.
func (s *Store) CaptureAdmittedConflictImplementation(ctx context.Context, m RunManifest, w WorktreeReceipt, implementation ImplementationCommand, lease WorktreeLeasePort) (ImplementationReference, error) {
	current, err := s.Manifest(ctx, m.Admission.Lane, m.ID)
	if err != nil {
		return ImplementationReference{}, err
	}
	if current.Digest != m.Digest || current.Admission.Fix == nil || current.Admission.Origin.NodeRun == nil {
		return ImplementationReference{}, ErrConflict
	}
	q := *current.Admission.Origin.NodeRun
	assignment, _, err := conflictFixAssignment(q)
	if err != nil {
		return ImplementationReference{}, err
	}
	result, err := s.workSessionResult(ctx, current)
	if err != nil {
		return ImplementationReference{}, err
	}
	if result.Outcome != "completed" || result.Output == nil {
		return ImplementationReference{}, ErrConflict
	}
	previous, err := s.NodeRunManifest(ctx, q.Project, assignment.Lineage.PreviousNodeRun)
	if err != nil {
		return ImplementationReference{}, err
	}
	if string(previous.ID) != assignment.Lineage.PreviousRun {
		return ImplementationReference{}, ErrConflict
	}
	crew, err := CaptureCrewMaterial(current.Admission.Crew, current.Admission.CrewDigest)
	if err != nil {
		return ImplementationReference{}, err
	}
	command := ConflictFixCommand{Fix: FixCommand{Request: q, Crew: crew, Budget: current.Admission.Budget, Execution: current.Admission.Execution, PreviousLane: previous.Admission.Lane}, Workspace: w, Lease: lease, SourceAgentRun: implementation.SourceAgentRun, Finalization: implementation.Finalization}
	return captureConflictImplementation(ctx, command, implementation)
}
