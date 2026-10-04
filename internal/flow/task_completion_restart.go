package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

var ErrTaskCompletionStageUnsupported = errors.New("task_completion_stage_requires_owner_recovery")

// WorkRecoveryBinding carries Flow-issued accounting provenance independently
// of workspace or checkpoint continuity. It never contains an account ID.
type WorkRecoveryBinding struct {
	Project, Goal, Task   string
	SourceWork, SourceRun string
	DecisionID            string
	Sources               []WorkRecoverySource
}

type WorkRecoverySource struct {
	WorkUnit string
	Runs     []string
}

// TaskCompletionOwnerEvidence is trusted owner composition, never API input.
// Studio has verified accounting and Crew has verified current authority.
type TaskCompletionOwnerEvidence struct {
	StoppedProcess    *StoppedProcessContinuationEvidence
	PreflightStop     *TaskCompletionPreflightStop
	FreshEligible     bool
	ContinuationReady bool
	Sources           []WorkRecoverySource
}

// Studio supplies this owner fact only after checking the current invocation
// journal. It authorizes no retry or budget allocation by itself.
type TaskCompletionPreflightStop struct {
	SourceRun, AgentRun, TokenAssessment string
	ManifestDigest                       [32]byte
}

type TaskCompletionRecoveryCommand struct {
	Project                       ProjectKey
	Goal                          GoalID
	Task                          TaskID
	CommandID, PathReference      string
	ExpectedWorkflowRun           string
	IntentDigest                  [32]byte
	ScopeRevision, HoldGeneration uint64
	SourceWork                    WorkID
	Stage                         DevelopmentStage
	SourceRun                     string
	ResultDigest                  [32]byte
	OwnerEvidence                 *TaskCompletionOwnerEvidence `json:"-"`
}

type TaskCompletionRecoveryReceipt struct {
	Command              TaskCompletionRecoveryCommand
	Kind, Reference      string
	Continued            bool
	SourceRun            string
	WorkflowRun          string
	WorkUnit             WorkID
	Stage                DevelopmentStage
	Recovery             WorkRecoveryBinding
	SubmissionNotStarted bool `json:",omitempty"`
}

func (r Root) recoverTaskCompletions(ctx context.Context, project ProjectKey, evidence func(context.Context, TaskCompletionRecoveryCommand) (TaskCompletionOwnerEvidence, error)) error {
	paths, err := r.QueryTaskCompletionPaths(ctx, project)
	if err != nil {
		return err
	}
	scope, err := r.QueryExecutionScope(ctx, project)
	if err != nil {
		return err
	}
	for _, observation := range paths {
		if observation.Kind != CompletionRecovery {
			continue
		}
		command, commandErr := r.taskCompletionRecoveryCommand(ctx, project, scope.Revision, observation)
		if commandErr != nil {
			continue
		}
		waiting, waitErr := r.taskCompletionAwaitsInvestigation(ctx, command)
		if waitErr != nil {
			return waitErr
		}
		if waiting {
			continue
		}
		owner, ownerErr := evidence(ctx, command)
		if ownerErr != nil {
			continue
		}
		command.OwnerEvidence = &owner
		if _, err = r.RecoverTaskCompletion(ctx, command); err != nil && !errors.Is(err, ErrResumeDenied) && !errors.Is(err, ErrExecutionResumeBlocked) && !errors.Is(err, ErrIntegrationReconciliationRequired) {
			return err
		}
	}
	return nil
}

func (r Root) taskCompletionAwaitsInvestigation(ctx context.Context, command TaskCompletionRecoveryCommand) (waiting bool, err error) {
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		item, readErr := readInvestigation(ctx, tx, command.Project, command.SourceRun)
		if errors.Is(readErr, sql.ErrNoRows) {
			return nil
		}
		if readErr != nil {
			return readErr
		}
		waiting = !item.AnalysisLimitReached
		return nil
	})
	return waiting, err
}

func (r Root) taskCompletionRecoveryCommand(ctx context.Context, project ProjectKey, scope uint64, observation TaskCompletionObservation) (TaskCompletionRecoveryCommand, error) {
	path := observation.Path
	c := TaskCompletionRecoveryCommand{Project: project, Goal: path.Ref.Goal, Task: path.Ref.Task, PathReference: path.Reference, ExpectedWorkflowRun: observation.WorkflowRun, IntentDigest: path.IntentDigest, ScopeRevision: scope, HoldGeneration: path.HoldGeneration}
	bundle, err := r.QueryBundle(ctx, project, c.Goal, 0)
	if err != nil {
		return c, err
	}
	var source TaskCompletionRun
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var readErr error
		source, readErr = currentCompletionSource(ctx, tx, bundle, c.Task)
		return readErr
	})
	if err != nil {
		return c, err
	}
	c.Stage = source.Stage
	return newTaskCompletionRecoveryCommand(c, source.WorkUnit, source.Run, source.ResultDigest)
}

func newTaskCompletionRecoveryCommand(c TaskCompletionRecoveryCommand, node WorkID, run string, result [32]byte) (TaskCompletionRecoveryCommand, error) {
	c.SourceWork, c.SourceRun, c.ResultDigest = node, run, result
	raw, err := json.Marshal(c)
	if err != nil {
		return c, err
	}
	c.CommandID = fmt.Sprintf("completion-recovery-%x", sha256.Sum256(raw))
	return c, nil
}

// PlanTaskCompletionRecovery returns Flow's current immutable recovery command
// for one Task. It grants no execution authority; Bridge must still compose
// current Crew and Studio owner evidence before RecoverTaskCompletion.
func (r Root) PlanTaskCompletionRecovery(ctx context.Context, project ProjectKey, goal GoalID, task TaskID) (TaskCompletionRecoveryCommand, error) {
	paths, err := r.QueryTaskCompletionPaths(ctx, project)
	if err != nil {
		return TaskCompletionRecoveryCommand{}, err
	}
	scope, err := r.QueryExecutionScope(ctx, project)
	if err != nil {
		return TaskCompletionRecoveryCommand{}, err
	}
	for _, observation := range paths {
		if observation.Path.Ref == (ScopeTaskRef{Goal: goal, Task: task}) && observation.Kind == CompletionRecovery {
			return r.taskCompletionRecoveryCommand(ctx, project, scope.Revision, observation)
		}
	}
	return TaskCompletionRecoveryCommand{}, ErrNotFound
}

// PlanInvestigationTaskCompletionRecovery reconstructs the exact recovery
// command after a lost response, even when its fresh Graph revision is already
// active. LookupTaskCompletionRecovery remains the only valid use in that case.
func (r Root) PlanInvestigationTaskCompletionRecovery(ctx context.Context, source InvestigationSource) (out TaskCompletionRecoveryCommand, err error) {
	_, err = r.queryRuntime(ctx, source.Project, source.Goal, func(tx *sql.Tx, runtime RuntimeQuery) error {
		var saved []byte
		readErr := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND json_extract(evidence,'$.Kind') IN ('task_completion_restart','task_completion_continue') ORDER BY sequence DESC LIMIT 1`, source.Project, source.Run).Scan(&saved)
		if readErr == nil {
			var receipt TaskCompletionRecoveryReceipt
			if json.Unmarshal(saved, &receipt) != nil || receipt.Command.SourceRun != source.Run {
				return ErrInvalidResult
			}
			out = receipt.Command
			return nil
		}
		if !errors.Is(readErr, sql.ErrNoRows) {
			return readErr
		}
		paths, loadErr := loadTaskCompletionPaths(ctx, tx, source.Project)
		if loadErr != nil {
			return loadErr
		}
		for _, path := range paths {
			if path.Ref != (ScopeTaskRef{Goal: source.Goal, Task: source.Task}) {
				continue
			}
			graph := lineageTask(runtime.Snapshot.Bundle, source.Task).Workflow
			binding, _ := developmentBinding(graph, source.WorkUnit)
			base := TaskCompletionRecoveryCommand{
				Project: source.Project, Goal: source.Goal, Task: source.Task, PathReference: path.Reference,
				ExpectedWorkflowRun: graph.WorkflowRun, IntentDigest: path.IntentDigest, ScopeRevision: path.ScopeRevision,
				HoldGeneration: path.HoldGeneration, Stage: binding.Stage,
			}
			out, loadErr = newTaskCompletionRecoveryCommand(base, source.WorkUnit, source.Run, source.ResultDigest)
			return loadErr
		}
		return ErrNotFound
	})
	return out, err
}

// LookupTaskCompletionRecovery resolves a lost response before reopening mutable
// owner observations. A stored receipt grants no new dispatch authority.
func (r Root) LookupTaskCompletionRecovery(ctx context.Context, c TaskCompletionRecoveryCommand) (out TaskCompletionRecoveryReceipt, found bool, err error) {
	if r.store == nil {
		return out, false, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, false, err
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var lookupErr error
		found, lookupErr = loadCommandReceipt(ctx, tx, c.Project, c.CommandID, commandDigest("task_completion_recovery", c), &out)
		return lookupErr
	})
	return
}

func (r Root) RecoverTaskCompletion(ctx context.Context, c TaskCompletionRecoveryCommand) (TaskCompletionRecoveryReceipt, error) {
	var out TaskCompletionRecoveryReceipt
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("task_completion_recovery", c)
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		if r.store.runtime.epoch == 0 {
			return ErrRuntimeUnavailable
		}
		q := ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task, WorkUnit: c.SourceWork, RunID: c.SourceRun}
		b, g, err := loadTaskRecoverySnapshot(ctx, tx, q)
		if err != nil {
			return err
		}
		q.WorkflowRun = g.WorkflowRun
		recovery, err := validateTaskCompletionRestart(ctx, tx, c, b, g)
		if err != nil {
			return err
		}
		out, err = applyTaskCompletionRecovery(ctx, tx, c, q, b, g, recovery, digest)
		if err != nil {
			return err
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.PathReference, c.SourceRun, digest, out)
	})
	if err != nil {
		return TaskCompletionRecoveryReceipt{}, err
	}
	return out, nil
}

func applyTaskCompletionRecovery(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, q ExecutionRequest, b GoalBundle, g WorkflowSpecification, recovery WorkRecoveryBinding, digest [32]byte) (TaskCompletionRecoveryReceipt, error) {
	bound := loadWorkflowAttempt(ctx, tx, &q)
	if bound != nil && !errors.Is(bound, ErrWorkflowHistory) {
		return TaskCompletionRecoveryReceipt{}, bound
	}
	if c.OwnerEvidence.ContinuationReady && bound == nil {
		resume, unsealed, err := selectTaskCompletionResume(ctx, tx, c, q, g)
		if err == nil {
			return continueTaskCompletion(ctx, tx, c, q, b, g, resume, unsealed)
		}
		if !errors.Is(err, ErrResumeDenied) || !c.OwnerEvidence.FreshEligible {
			return TaskCompletionRecoveryReceipt{}, err
		}
	}
	if !c.OwnerEvidence.FreshEligible {
		return TaskCompletionRecoveryReceipt{}, ErrExecutionResumeBlocked
	}
	noSend, err := reconcileTaskCompletionNoSendSource(ctx, tx, c, q)
	if err != nil {
		return TaskCompletionRecoveryReceipt{}, err
	}
	next, plan, err := buildTaskCompletionRestart(ctx, tx, q, b, g, digest, noSend)
	if err != nil {
		return TaskCompletionRecoveryReceipt{}, err
	}
	if err = persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
		return TaskCompletionRecoveryReceipt{}, err
	}
	recorded := c
	recorded.OwnerEvidence = nil
	out := TaskCompletionRecoveryReceipt{Command: recorded, Kind: "task_completion_restart", Reference: c.PathReference, SourceRun: c.SourceRun, WorkflowRun: lineageTask(next, c.Task).Workflow.WorkflowRun, WorkUnit: plan.AddUnits[0].ID, Stage: plan.AddUnits[0].Stage, Recovery: recovery}
	if err = persistTaskCompletionRestart(ctx, tx, q, out); err != nil {
		return out, err
	}
	return out, settleProjections(ctx, tx, q)
}

// Select the exact continuation authority before planning either a same-work
// transition or fresh work. Only an ordinary denial permits another owner path;
// stale evidence and operational failures retain their original protection.
func selectTaskCompletionResume(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, q ExecutionRequest, g WorkflowSpecification) (ResumeReceipt, bool, error) {
	resume := ResumeReceipt{Resumed: true, RunID: c.SourceRun}
	unsealed := false
	if c.OwnerEvidence.StoppedProcess != nil {
		return stoppedTaskCompletionResume(ctx, tx, c, q)
	}
	_, err := resumeTarget(ctx, tx, ResumeParkedCommand{Project: c.Project, ExpectedRun: c.SourceRun})
	if errors.Is(err, ErrResumeDenied) {
		resume, err = resumeUnsealedSubmission(ctx, tx, c, q)
		unsealed = err == nil
	}
	if errors.Is(err, ErrResumeDenied) {
		resume, err = resumeSubmissionAssessmentRecovery(ctx, tx, c, q)
	}
	if errors.Is(err, ErrResumeDenied) {
		resume, err = taskCompletionPendingResume(ctx, tx, q, g)
	}
	return resume, unsealed, err
}

// Studio's FreshEligible evidence is the trusted proof that no model, Tool,
// process, or accounting effect remains; Flow releases only its local occupancy.
func reconcileTaskCompletionNoSendSource(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, q ExecutionRequest) (bool, error) {
	if c.OwnerEvidence == nil || !c.OwnerEvidence.FreshEligible {
		return false, nil
	}
	epoch, claim, noSend, err := taskCompletionNoSendClaim(ctx, tx, c)
	if err != nil || !noSend {
		return false, err
	}
	if err = releaseTaskCompletionOccupancy(ctx, tx, c, epoch, claim); err != nil {
		return false, err
	}
	evidence := struct {
		Kind, SourceRun string
		Lineage         [32]byte
	}{"task_completion_no_send", c.SourceRun, sha256.Sum256(canonicalJSON(c.OwnerEvidence.Sources))}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, c.Project, q.WorkUnit, q.RunID, canonicalJSON(evidence))
	return err == nil, err
}

func taskCompletionNoSendClaim(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand) (epoch int64, claim string, noSend bool, err error) {
	var state string
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT state,epoch,claim_token,result FROM flow_execution_records WHERE project=? AND id=?`, c.Project, c.SourceRun).Scan(&state, &epoch, &claim, &raw)
	if err != nil {
		return 0, "", false, err
	}
	var result SettleCommand
	if json.Unmarshal(raw, &result) != nil {
		return 0, "", false, ErrInvalidResult
	}
	if result.Class != "effect_unknown" || result.EffectState != "unknown" {
		return epoch, claim, false, nil
	}
	if state != "suspended" || result.RunID != c.SourceRun {
		return 0, "", false, ErrIntegrationReconciliationRequired
	}
	var unsettled int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_execution_operations WHERE project=? AND run_id=? AND state!='settled'`, c.Project, c.SourceRun).Scan(&unsettled); err != nil || unsettled != 0 {
		return 0, "", false, errors.Join(ErrIntegrationReconciliationRequired, err)
	}
	return epoch, claim, true, nil
}

func releaseTaskCompletionOccupancy(ctx context.Context, tx *sql.Tx, c TaskCompletionRecoveryCommand, epoch int64, claim string) error {
	var heldClaims, heldResources int
	err := tx.QueryRowContext(ctx, `SELECT
(SELECT count(*) FROM flow_claims WHERE project=? AND run_id=? AND epoch=? AND claim_token=? AND state='quarantined'),
(SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?)`, c.Project, c.SourceRun, epoch, claim, c.Project, c.SourceRun).Scan(&heldClaims, &heldResources)
	if err != nil || heldClaims != 1 || heldResources != 1 {
		return errors.Join(ErrIntegrationReconciliationRequired, err)
	}
	claimResult, err := tx.ExecContext(ctx, `DELETE FROM flow_claims WHERE project=? AND run_id=? AND epoch=? AND claim_token=? AND state='quarantined'`, c.Project, c.SourceRun, epoch, claim)
	if err != nil {
		return err
	}
	resourcesResult, err := tx.ExecContext(ctx, `DELETE FROM flow_execution_resources WHERE project=? AND run_id=?`, c.Project, c.SourceRun)
	if err != nil {
		return err
	}
	claims, claimErr := claimResult.RowsAffected()
	resources, resourceErr := resourcesResult.RowsAffected()
	if claimErr != nil || resourceErr != nil || claims != 1 || resources > 1 {
		return errors.Join(ErrIntegrationReconciliationRequired, claimErr, resourceErr)
	}
	var retained int
	if err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM flow_claims WHERE project=? AND run_id=?)+(SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?)`, c.Project, c.SourceRun, c.Project, c.SourceRun).Scan(&retained); err != nil || retained != 0 {
		return errors.Join(ErrIntegrationReconciliationRequired, err)
	}
	return nil
}

func persistTaskCompletionRestart(ctx context.Context, tx *sql.Tx, q ExecutionRequest, receipt TaskCompletionRecoveryReceipt) error {
	// Operational recovery is new work, not a replenishment of retry authority.
	_, err := tx.ExecContext(ctx, `UPDATE flow_work_progress SET retry_count=(SELECT retry_count FROM flow_work_records WHERE project=? AND workflow_id=?  AND id=?) WHERE project=? AND workflow_id=?  AND id=?`, q.Project, q.WorkflowRun, q.WorkUnit, q.Project, receipt.WorkflowRun, receipt.WorkUnit)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, q.Project, receipt.WorkUnit, q.RunID, canonicalJSON(receipt))
	return err
}
