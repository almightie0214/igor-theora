package studio

import (
	"context"
	"database/sql"
	"errors"
	"slices"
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
	if c.Lane != previous.Admission.Lane || !sameContinuationExecution(c.Execution, previous.Admission.Execution) {
		return RunManifest{}, ErrConflict
	}
	result, err := s.workSessionResult(ctx, previous)
	if err != nil {
		return RunManifest{}, err
	}
	if !continuationCrewAllowed(previous, result, c.Crew) {
		return RunManifest{}, ErrConflict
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

func (s *Store) CaptureContinuedImplementation(ctx context.Context, m RunManifest, w WorktreeReceipt, command ImplementationCommand, lease WorktreeLeasePort) (ImplementationReference, error) {
	current, err := s.Manifest(ctx, m.Admission.Lane, m.ID)
	if err != nil {
		return ImplementationReference{}, err
	}
	if current.Digest != m.Digest || m.Admission.Origin.NodeRun == nil {
		return ImplementationReference{}, ErrConflict
	}
	q := *m.Admission.Origin.NodeRun
	if err = s.validateContinuedCapture(ctx, q, m, w); err != nil {
		return ImplementationReference{}, err
	}
	if command.Worktree != w {
		return ImplementationReference{}, ErrConflict
	}
	artifact, err := implementationCaptureArtifact(ctx, command, lease)
	if err != nil {
		return ImplementationReference{}, err
	}
	artifact.Provenance = ImplementationProvenance{Project: q.Project, Goal: q.Goal, Task: q.Task, Node: q.Node, RunID: q.RunID, Epoch: q.Epoch, WorktreeOwner: w.Owner, SourceAgentRun: command.SourceAgentRun, FinalizationNode: command.Finalization.Node, FinalizationRunID: command.Finalization.RunID, FinalizationEpoch: command.Finalization.Epoch}
	return retainCapturedImplementation(ctx, command, artifact, lease)
}

func (s *Store) validateContinuedCapture(ctx context.Context, q NodeRunRequest, m RunManifest, w WorktreeReceipt) error {
	previous, err := s.implementationPredecessor(ctx, q)
	if errors.Is(err, sql.ErrNoRows) {
		// A recovered allocation can predate the very first Studio admission.
		// Flow seals its predecessor in the new claim and leases the old path;
		// there is no prior Lane, model invocation or budget to manufacture.
		if !slices.Contains(q.ReplacedRuns, w.Origin.RunID) || m.Admission.Execution.Workspace != w.Path {
			return ErrConflict
		}
	} else if err != nil {
		return err
	} else {
		result, resultErr := s.workSessionResult(ctx, previous)
		nextCrew, crewErr := CaptureCrewMaterial(m.Admission.Crew, m.Admission.CrewDigest)
		if resultErr != nil || crewErr != nil || previous.Admission.Execution.Workspace != w.Path || !sameContinuationExecution(m.Admission.Execution, previous.Admission.Execution) || !continuationCrewAllowed(previous, result, nextCrew) {
			return ErrConflict
		}
	}
	if w.Origin.Project != q.Project || w.Origin.Goal != q.Goal || w.Origin.Task != q.Task || w.Origin.Node != q.Node {
		return ErrConflict
	}
	return nil
}

func continuationCrewAllowed(previous RunManifest, result LoopResult, next CrewMaterial) bool {
	if next.digest == previous.Admission.CrewDigest {
		return true
	}
	prior, err := CaptureCrewMaterial(previous.Admission.Crew, previous.Admission.CrewDigest)
	if err != nil {
		return false
	}
	return result.Outcome == "model_capability_options_unavailable" && prior.sameAuthorityExceptRoute(next)
}

// ValidateWorkContinuationCrew checks the exact successor material without
// admitting a Run. Bridge uses it before waking a stopped Flow source.
func (s *Store) ValidateWorkContinuationCrew(ctx context.Context, project string, previous AgentRunID, next CrewMaterial) error {
	manifest, err := s.RunManifest(ctx, project, previous)
	if err != nil {
		return err
	}
	result, err := s.workSessionResult(ctx, manifest)
	if err != nil {
		return err
	}
	if !continuationCrewAllowed(manifest, result, next) {
		return ErrConflict
	}
	return nil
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
