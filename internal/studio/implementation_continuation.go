package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// Explicit Flow continuation preserves the same implementation workspace/Lane
// and cumulative budget. It does not authorize replay of a crashed or unknown
// effect. The budget terminal fence is checked before admission and dispatch.
func (s *Store) AdmitWorkContinuation(ctx context.Context, c AdmissionCommand) (RunManifest, error) {
	q := c.Origin.WorkExecution
	if q == nil || q.WorkspaceSourceRun == "" {
		return RunManifest{}, ErrConflict
	}
	if err := s.prepareWaitingWorkContinuation(ctx, c, *q); err != nil {
		return RunManifest{}, fmt.Errorf("continuation waiting source: %w", err)
	}
	previous, err := s.implementationPredecessor(ctx, *q)
	if err != nil {
		return RunManifest{}, fmt.Errorf("continuation workspace source: %w", err)
	}
	if c.Lane.Room.Project != previous.Admission.Lane.Room.Project || !sameContinuationExecution(c.Execution, previous.Admission.Execution) {
		return RunManifest{}, ErrConflict
	}
	result, err := s.workSourceResult(ctx, *q, previous)
	if err != nil {
		return RunManifest{}, err
	}
	if !continuationCrewAllowed(previous, result, c.Crew) {
		return RunManifest{}, ErrConflict
	}
	c.Budget.PreviousRun = previous.ID
	if result.Run == "" && !sameStartReplacement(*q, previous.Admission.Origin.WorkExecution) {
		c.Budget.PreviousRun = previous.Admission.Budget.PreviousRun
	}
	if previous.Admission.Recovery != nil {
		seal := *previous.Admission.Recovery
		c.recovery = &seal
	}
	if err := s.recoverWorkLane(ctx, &c, previous); err != nil {
		return RunManifest{}, err
	}
	return s.Admit(ctx, c)
}

func (s *Store) prepareWaitingWorkContinuation(ctx context.Context, c AdmissionCommand, q WorkExecutionRequest) error {
	if q.ContinuationRun == "" {
		return nil
	}
	if slices.Contains(q.ReplacedRuns, q.ContinuationRun) {
		return nil
	}
	previous, err := s.waitingWorkContinuationPredecessor(ctx, q)
	if err != nil {
		return err
	}
	if c.Lane.Room.Project != previous.Admission.Lane.Room.Project || !sameContinuationExecution(c.Execution, previous.Admission.Execution) {
		return ErrConflict
	}
	return s.sealWaitingWorkContinuation(ctx, previous)
}

// PrepareWaitingWorkContinuation makes an explicit Flow continuation readable
// to workspace planning without reopening the predecessor Agent Run.
func (s *Store) PrepareWaitingWorkContinuation(ctx context.Context, q WorkExecutionRequest) error {
	if q.ContinuationRun == "" {
		return nil
	}
	if slices.Contains(q.ReplacedRuns, q.ContinuationRun) {
		return nil
	}
	previous, err := s.waitingWorkContinuationPredecessor(ctx, q)
	if err != nil {
		return err
	}
	return s.sealWaitingWorkContinuation(ctx, previous)
}

func (s *Store) waitingWorkContinuationPredecessor(ctx context.Context, q WorkExecutionRequest) (RunManifest, error) {
	previous, err := s.WorkExecutionManifest(ctx, q.Project, q.ContinuationRun)
	if err != nil {
		return RunManifest{}, err
	}
	if validateWorkSession(q, previous, nil) != nil {
		return RunManifest{}, ErrConflict
	}
	return previous, nil
}

func (s *Store) implementationPredecessor(ctx context.Context, q WorkExecutionRequest) (RunManifest, error) {
	m, err := s.workSource(ctx, q, q.WorkspaceSourceRun, false)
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
	if current.Digest != m.Digest || m.Admission.Origin.WorkExecution == nil {
		return ImplementationReference{}, ErrConflict
	}
	q := *m.Admission.Origin.WorkExecution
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
	artifact.Provenance = ImplementationProvenance{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, RunID: q.RunID, WorktreeOwner: w.Owner, SourceAgentRun: command.SourceAgentRun, FinalizationWorkUnit: command.Finalization.WorkUnit, FinalizationRunID: command.Finalization.RunID}
	return retainCapturedImplementation(ctx, command, artifact, lease)
}

func (s *Store) validateContinuedCapture(ctx context.Context, q WorkExecutionRequest, m RunManifest, w WorktreeReceipt) error {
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
	// Workspace ownership remains the original allocation across authenticated
	// source-linked work. The predecessor/path/Crew checks above bind this use.
	if [3]string{w.Origin.Project, w.Origin.Goal, w.Origin.Task} != [3]string{q.Project, q.Goal, q.Task} {
		return ErrConflict
	}
	return nil
}

func continuationCrewAllowed(previous RunManifest, _ LoopResult, next CrewMaterial) bool {
	// Current admission validates Crew/Role/Tool authority. Configuration changes
	// do not destroy a portable Session or require an account failure as permission.
	var before, after struct{ Role struct{ ID, Output string } }
	if json.Unmarshal(previous.Admission.Crew, &before) != nil || json.Unmarshal([]byte(next.content), &after) != nil {
		return false
	}
	return next.project == previous.Admission.Lane.Room.Project && before.Role == after.Role
}

// ValidateWorkContinuationCrew checks the exact successor material without
// admitting a Run. Bridge uses it before waking a stopped Flow source.
func (s *Store) ValidateWorkContinuationCrew(ctx context.Context, project string, previous AgentRunID, next CrewMaterial) error {
	manifest, err := s.RunManifest(ctx, project, previous)
	if err != nil {
		return err
	}
	result, err := s.workSessionResult(ctx, manifest)
	if err == nil {
		if !continuationCrewAllowed(manifest, result, next) {
			return ErrConflict
		}
		return nil
	}
	if next.digest != manifest.Admission.CrewDigest {
		return err
	}
	return s.validateWaitingWorkContinuation(ctx, manifest)
}

func (s *Store) sealWaitingWorkContinuation(ctx context.Context, manifest RunManifest) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		sealed, err := waitingWorkContinuationResult(ctx, tx, manifest)
		if err != nil || sealed == nil {
			return err
		}
		raw, err := json.Marshal(sealed)
		if err != nil {
			return err
		}
		updated, err := tx.ExecContext(ctx, `UPDATE studio_loops SET result=?,state='terminal',phase='terminal' WHERE run_id=? AND state='waiting' AND result IS NULL`, raw, manifest.ID)
		if err != nil {
			return err
		}
		count, err := updated.RowsAffected()
		if err != nil || count != 1 {
			return ErrConflict
		}
		_, err = tx.ExecContext(ctx, `UPDATE studio_lane_messages SET state='rejected',reason='run_closed' WHERE run_id=? AND state='waiting'`, manifest.ID)
		return err
	})
}

func (s *Store) validateWaitingWorkContinuation(ctx context.Context, manifest RunManifest) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		result, err := waitingWorkContinuationResult(ctx, tx, manifest)
		if err != nil || result == nil {
			return ErrConflict
		}
		return nil
	})
}

func waitingWorkContinuationResult(ctx context.Context, tx *sql.Tx, manifest RunManifest) (*LoopResult, error) {
	var result, reason, checkpointDigest []byte
	var state, checkpoint string
	if err := tx.QueryRowContext(ctx, `SELECT result,state,reason,checkpoint,checkpoint_digest FROM studio_loops WHERE run_id=?`, manifest.ID).Scan(&result, &state, &reason, &checkpoint, &checkpointDigest); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if len(result) != 0 {
		return nil, nil
	}
	if state != "waiting" || validateLoopCheckpoint(ctx, tx, manifest.ID, checkpoint, checkpointDigest) != nil {
		return nil, ErrConflict
	}
	budget, err := loadRunBudget(ctx, tx, manifest.ID)
	if err != nil || !runBudgetSettled(budget) {
		return nil, ErrConflict
	}
	var pending int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE json_extract(i.owner,'$.Studio.AgentRun')=? AND `+unresolvedCallIntentPredicate, manifest.ID).Scan(&pending); err != nil || pending != 0 {
		return nil, ErrConflict
	}
	var reasons []string
	if len(reason) != 0 && json.Unmarshal(reason, &reasons) != nil {
		return nil, ErrConflict
	}
	return &LoopResult{Run: manifest.ID, ManifestDigest: manifest.Digest, Outcome: "waiting", WaitReasons: reasons, Progress: budget.Checkpoint, Budget: &budget}, nil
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
