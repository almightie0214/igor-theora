package studio

import (
	"context"
)

// Explicit Flow continuation preserves the same implementation workspace/Lane
// and cumulative budget. It does not authorize replay of a crashed or unknown
// effect. The budget terminal fence is checked before admission and dispatch.
func (s *Store) AdmitWorkContinuation(ctx context.Context, c AdmissionCommand) (RunManifest, error) {
	q := c.Origin.NodeRun
	if q == nil || (q.ContinuationRun == "" && len(q.ReplacedRuns) == 0) {
		return RunManifest{}, ErrConflict
	}
	previous, err := s.implementationPredecessor(ctx, *q)
	if err != nil {
		return RunManifest{}, err
	}
	if c.Lane != previous.Admission.Lane || !sameContinuationExecution(c.Execution, previous.Admission.Execution) || c.Crew.digest != previous.Admission.CrewDigest {
		return RunManifest{}, ErrConflict
	}
	result, err := s.workSessionResult(ctx, previous)
	if err != nil {
		return RunManifest{}, err
	}
	c.Budget.PreviousRun = previous.ID
	if result.Run == "" {
		c.Budget.PreviousRun = previous.Admission.Budget.PreviousRun
	}
	if err := s.recoverWorkLane(ctx, &c, previous); err != nil {
		return RunManifest{}, err
	}
	return s.Admit(ctx, c)
}

func (s *Store) implementationPredecessor(ctx context.Context, q NodeRunRequest) (RunManifest, error) {
	m, err := s.WorkSession(ctx, q)
	if err == nil && (m.Admission.Fix != nil || m.Admission.Review != nil) {
		return RunManifest{}, ErrConflict
	}
	return m, err
}

func (s *Store) CaptureContinuedImplementation(ctx context.Context, m RunManifest, w WorktreeReceipt, commit string, lease WorktreeLeasePort) (ImplementationReference, error) {
	current, err := s.Manifest(ctx, m.Admission.Lane, m.ID)
	if err != nil {
		return ImplementationReference{}, err
	}
	if current.Digest != m.Digest || m.Admission.Origin.NodeRun == nil {
		return ImplementationReference{}, ErrConflict
	}
	q := *m.Admission.Origin.NodeRun
	previous, err := s.implementationPredecessor(ctx, q)
	if err != nil {
		return ImplementationReference{}, err
	}
	if previous.Admission.Execution.Workspace != w.Path || !sameContinuationExecution(m.Admission.Execution, previous.Admission.Execution) || m.Admission.CrewDigest != previous.Admission.CrewDigest {
		return ImplementationReference{}, ErrConflict
	}
	if w.Origin.Project != q.Project || w.Origin.Goal != q.Goal || w.Origin.Task != q.Task || w.Origin.Node != q.Node {
		return ImplementationReference{}, ErrConflict
	}
	ref, err := CaptureImplementation(ctx, ImplementationCommand{Worktree: w, Commit: commit}, lease)
	if err != nil {
		return ref, err
	}
	artifact, err := ReadImplementation(ctx, w.Repository, ref)
	if err != nil {
		return ref, err
	}
	artifact.Provenance = ImplementationProvenance{Project: q.Project, Goal: q.Goal, Task: q.Task, Node: q.Node, RunID: q.RunID, Epoch: q.Epoch, WorktreeOwner: w.Owner}
	return retainImplementation(ctx, w.Repository, artifact)
}

// A new Flow Run needs a new exact process receipt. The workspace, scratch and
// execution profile stay fixed; Admit validates the new receipt's Run and Crew.
func sameContinuationExecution(next, previous ExecutionScope) bool {
	if next == previous {
		return true
	}
	if next.Profile == "" || previous.Profile == "" {
		return false
	}
	next.ApprovalID, previous.ApprovalID = "", ""
	next.ScopeDigest, previous.ScopeDigest = [32]byte{}, [32]byte{}
	return next == previous
}
