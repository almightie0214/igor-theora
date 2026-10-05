package flow

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// WorkRequirement is detached Flow owner material, not an admission record.
// A fresh preclaim Request has no RunID, epoch or token. A resumable owner keeps
// its RunID/ordinal but never receives a new token here. Material preserves the
// original inputs and sealed Review/Fix/conflict/prerequisite evidence.
type WorkRequirement struct {
	Request        ExecutionRequest
	Material       ClaimMaterial
	Work           WorkContract
	Assignment     *WorkAssignment
	ExcludedAgents []string
	Observation    WorkObservation
	Digest         [32]byte
}

type WorkContract struct {
	MainIntegration         bool `json:",omitempty"`
	Kind                    string
	Stage                   DevelopmentStage
	Agent                   string // Only an existing original-author identity, never a new selection.
	Role                    string
	Output                  string
	RoleSourceRun           string // Original-author correction requires this retained Role.
	IntegrationGitTargetKey string
	BudgetReference         string
}

type WorkAssignment struct {
	WorkAgent
	SourceRun     string
	CrewRevision  uint64
	CrewDigest    [32]byte
	ProfileDigest [32]byte
}

// Occupied resources and capacity are deliberately absent from the fingerprint.
// They remain claim-time waits, not a change to the prepared work.
type WorkObservation struct {
	Scope         ExecutionScopeReceipt
	Control       ExecutionControlReceipt
	State         WorkState
	RetryEligible bool
	// RetryAfter drives the caller's wake-up only. Elapsed wall observation is
	// not semantic preparation material and is excluded from Digest below.
	RetryAfter time.Duration
}

var ErrWorkRequirementStale = errors.New("work_requirement_stale: prepare again with a new command identity")

func buildWorkRequirement(ctx context.Context, tx *sql.Tx, q ExecutionRequest, observation WorkObservation) (out WorkRequirement, err error) {
	out.Request, out.Observation = q, observation
	out.Material, err = readClaimDefinition(ctx, tx, q)
	if err != nil {
		return out, fmt.Errorf("read work definition: %w", err)
	}
	out.Material, err = readClaimInputs(ctx, tx, q, out.Material)
	if err != nil {
		return out, err
	}
	out.Work, err = resolveWorkContract(ctx, tx, q, out.Material)
	if err != nil {
		return out, err
	}
	out.Material.Work = out.Work
	if out.Work.Stage == DevelopmentImplement || out.Work.Stage == DevelopmentFix {
		out.Material.SubmissionRecovery, err = readSubmissionRecoveryLineage(ctx, tx, q)
		if err != nil {
			return out, err
		}
	}
	out.Assignment, err = readWorkAssignment(ctx, tx, q)
	if err != nil {
		return out, err
	}
	out.ExcludedAgents, err = excludedWorkAgents(ctx, tx, q, out.Work.Role)
	if err != nil {
		return out, err
	}
	out.Digest = workRequirementDigest(out)
	return out, nil
}

func resolveWorkContract(ctx context.Context, tx *sql.Tx, q ExecutionRequest, m ClaimMaterial) (WorkContract, error) {
	w, err := materialWorkContract(m)
	if err != nil || w.RoleSourceRun == "" {
		return w, err
	}
	source := ExecutionRequest{Project: q.Project, RunID: w.RoleSourceRun}
	err = tx.QueryRowContext(ctx, `SELECT g.goal_id,g.task_id,r.workflow_id,r.work_unit FROM flow_execution_records r JOIN flow_workflows g ON g.project=r.project AND g.id=r.workflow_id WHERE r.project=? AND r.id=?`, q.Project, w.RoleSourceRun).Scan(&source.Goal, &source.Task, &source.WorkflowRun, &source.WorkUnit)
	if errors.Is(err, sql.ErrNoRows) {
		return w, ErrStaleRun
	}
	if err != nil {
		return w, err
	}
	if source.Goal != q.Goal || source.Task != q.Task {
		return w, ErrStaleRun
	}
	a, err := readWorkAssignment(ctx, tx, source)
	if err != nil {
		return w, err
	}
	// A Flow-only executor may have no employee assignment. The source reference
	// still requires exact Studio restoration; it is not a fresh-selection Role.
	if a == nil {
		return w, nil
	}
	w.Agent = a.Agent
	switch a.Role {
	case "implementer":
		w.Role, w.Output = a.Role, "implementation_result"
	case "fixer":
		w.Role, w.Output = a.Role, "revised_artifact"
	default:
		return w, ErrInvalidResult
	}
	return w, nil
}

func readWorkAssignment(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (*WorkAssignment, error) {
	if assigned, err := readRunWorkAssignment(ctx, tx, q); assigned != nil || err != nil {
		return assigned, err
	}
	var a WorkAssignment
	var goal GoalID
	var task TaskID
	err := tx.QueryRowContext(ctx, `SELECT goal,task,agent,role,source_run FROM flow_work_agents WHERE project=? AND graph_id=? AND work_unit=?`, q.Project, q.WorkflowRun, q.WorkUnit).Scan(&goal, &task, &a.Agent, &a.Role, &a.SourceRun)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if goal != q.Goal || task != q.Task || a.Agent == "" || a.Role == "" || a.SourceRun == "" {
		return nil, ErrStaleRun
	}
	return &a, nil
}

func readRunWorkAssignment(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (*WorkAssignment, error) {
	if q.RunID == "" {
		return nil, nil
	}
	var a WorkAssignment
	var crewDigest, profileDigest []byte
	err := tx.QueryRowContext(ctx, `SELECT agent,role,crew_revision,crew_digest,profile_digest FROM flow_run_agents WHERE project=? AND run_id=? AND goal=? AND task=? AND graph_id=? AND work_unit=?`, q.Project, q.RunID, q.Goal, q.Task, q.WorkflowRun, q.WorkUnit).Scan(&a.Agent, &a.Role, &a.CrewRevision, &crewDigest, &profileDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(crewDigest) != 32 || len(profileDigest) != 32 {
		return nil, ErrStaleRun
	}
	a.SourceRun = q.RunID
	copy(a.CrewDigest[:], crewDigest)
	copy(a.ProfileDigest[:], profileDigest)
	return &a, nil
}

func excludedWorkAgents(ctx context.Context, tx *sql.Tx, q ExecutionRequest, role string) ([]string, error) {
	if role == "" {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT agent FROM (SELECT project,goal,task,agent,role FROM flow_work_agents UNION SELECT project,goal,task,agent,role FROM flow_run_agents) WHERE project=? AND goal=? AND task=? AND (role='reviewer') != (?='reviewer') ORDER BY agent`, q.Project, q.Goal, q.Task, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var agent string
		if err := rows.Scan(&agent); err != nil {
			return nil, err
		}
		out = append(out, agent)
	}
	return out, rows.Err()
}

func readWorkObservation(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (out WorkObservation, err error) {
	out.Scope, err = loadExecutionScope(ctx, tx, q.Project)
	if err != nil {
		return out, err
	}
	out.Control, err = loadExecutionControl(ctx, tx, q.Project)
	if err != nil {
		return out, err
	}
	return out, nil
}

func workRequirementDigest(w WorkRequirement) [32]byte {
	w.Digest = [32]byte{}
	w.Observation.RetryAfter = 0
	q := &w.Request
	q.ReplayClass = ""
	q.RunID = ""
	q.Resources, q.Integration = ExecutionResources{}, nil
	return commandDigest("work_requirement", w)
}

// QueryWorkRequirement authenticates the complete current claim before using
// the same builder as QueryAdmissionWork and PlanWorkSession.
func (r Root) QueryWorkRequirement(ctx context.Context, q ExecutionRequest) (out WorkRequirement, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	s := r.store
	s.admission.Lock()
	defer s.admission.Unlock()
	err = s.write(ctx, func(tx *sql.Tx) error {
		if !s.runtime.initialized {
			return ErrStaleRun
		}
		if _, live := s.runtime.liveExecutions[ExecutionClaim{Project: q.Project, RunID: q.RunID}]; !live {
			return ErrStaleRun
		}
		held, err := effectiveExecutionHoldForRun(ctx, tx, q.Project, q.RunID)
		if err != nil {
			return err
		}
		if held {
			return ErrExecutionHeld
		}
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return fmt.Errorf("authenticate material: %w", err)
		}
		o, err := readWorkObservation(ctx, tx, q)
		if err != nil {
			return err
		}
		o.State, o.RetryEligible = WorkRunning, true
		out, err = buildWorkRequirement(ctx, tx, q, o)
		return err
	})
	return out, err
}
