package flow

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"unicode/utf8"
)

// WorkAgent is immutable for an admitted attempt. New attempts may select a
// currently eligible worker while retaining the same portable Session.
type WorkAgent struct{ Agent, Role string }

type WorkAgentCandidate struct {
	WorkAgent
	Output string
	Skills string
	Tools  string
}

type WorkAgentRegistry struct {
	Project    ProjectKey
	Revision   uint64
	Digest     [32]byte
	Candidates []WorkAgentCandidate
}

type WorkAgentSelection struct {
	Goal       GoalID
	WorkUnit   WorkID
	WorkDigest [32]byte
	WorkAgent
	ProfileDigest [32]byte
}

type WorkAgentPlan struct {
	Registry   WorkAgentRegistry
	Selections []WorkAgentSelection
}

type WorkAgentJudge func(context.Context, WorkRequirement, []WorkAgentCandidate) (string, error)

const workAgentSchema = `
CREATE TABLE IF NOT EXISTS flow_work_agents (
 project TEXT NOT NULL, goal TEXT NOT NULL, task TEXT NOT NULL,
 graph_id TEXT NOT NULL, work_unit TEXT NOT NULL, agent TEXT NOT NULL, role TEXT NOT NULL,
 source_run TEXT NOT NULL, PRIMARY KEY(project,graph_id,work_unit)
);
CREATE TRIGGER IF NOT EXISTS flow_work_agents_no_update BEFORE UPDATE ON flow_work_agents
BEGIN SELECT RAISE(ABORT,'immutable work Agent'); END;
CREATE TRIGGER IF NOT EXISTS flow_work_agents_no_delete BEFORE DELETE ON flow_work_agents
BEGIN SELECT RAISE(ABORT,'immutable work Agent'); END;
CREATE TABLE IF NOT EXISTS flow_run_agents (
 project TEXT NOT NULL, run_id TEXT NOT NULL, goal TEXT NOT NULL, task TEXT NOT NULL,
 graph_id TEXT NOT NULL, work_unit TEXT NOT NULL, agent TEXT NOT NULL, role TEXT NOT NULL,
 crew_revision INTEGER NOT NULL CHECK(crew_revision>0),
 crew_digest BLOB NOT NULL CHECK(length(crew_digest)=32),
 profile_digest BLOB NOT NULL CHECK(length(profile_digest)=32),
 PRIMARY KEY(project,run_id)
);
CREATE TRIGGER IF NOT EXISTS flow_run_agents_no_update BEFORE UPDATE ON flow_run_agents
BEGIN SELECT RAISE(ABORT,'immutable Run Agent'); END;
CREATE TRIGGER IF NOT EXISTS flow_run_agents_no_delete BEFORE DELETE ON flow_run_agents
BEGIN SELECT RAISE(ABORT,'immutable Run Agent'); END;
`

// PlanProjectWorkAgents performs the read/select phase without creating Run
// authority. ClaimProjectWork later revalidates the exact Crew view and work.
func (r Root) PlanProjectWorkAgents(ctx context.Context, project ProjectKey, registry WorkAgentRegistry, judge WorkAgentJudge) (WorkAgentPlan, error) {
	return r.planProjectWorkAgents(ctx, project, registry, judge, false)
}

func (r Root) planProjectWorkAgents(ctx context.Context, project ProjectKey, registry WorkAgentRegistry, judge WorkAgentJudge, skipUnavailable bool) (WorkAgentPlan, error) {
	if registry.Project != project || registry.Revision == 0 || registry.Digest == ([32]byte{}) {
		return WorkAgentPlan{}, ErrInvalidResult
	}
	registry.Candidates = slices.Clone(registry.Candidates)
	slices.SortFunc(registry.Candidates, func(a, b WorkAgentCandidate) int { return cmp.Compare(a.Agent, b.Agent) })
	for i, candidate := range registry.Candidates {
		if err := validateWorkAgentCandidate(candidate); err != nil || i > 0 && registry.Candidates[i-1].Agent == candidate.Agent {
			return WorkAgentPlan{}, ErrInvalidResult
		}
	}
	work, err := r.QueryAdmissionWork(ctx, project)
	if err != nil {
		return WorkAgentPlan{}, err
	}
	plan := WorkAgentPlan{Registry: registry}
	for _, item := range work {
		if item.Work.Role == "" {
			continue
		}
		candidate, err := selectWorkAgent(ctx, item, registry.Candidates, judge)
		if err != nil {
			if skipUnavailable && errors.Is(err, ErrInvalidResult) {
				continue
			}
			return WorkAgentPlan{}, err
		}
		plan.Selections = append(plan.Selections, WorkAgentSelection{Goal: item.Request.Goal, WorkUnit: item.Request.WorkUnit, WorkDigest: item.Digest, WorkAgent: candidate.WorkAgent, ProfileDigest: workAgentProfileDigest(candidate)})
	}
	return plan, nil
}

func selectWorkAgent(ctx context.Context, work WorkRequirement, candidates []WorkAgentCandidate, judge WorkAgentJudge) (WorkAgentCandidate, error) {
	eligible := eligibleWorkAgents(work, candidates)
	if len(eligible) == 0 {
		return WorkAgentCandidate{}, ErrInvalidResult
	}
	if work.Assignment != nil {
		if i := slices.IndexFunc(eligible, func(candidate WorkAgentCandidate) bool { return candidate.Agent == work.Assignment.Agent }); i >= 0 {
			return eligible[i], nil
		}
	}
	if len(eligible) == 1 || judge == nil || indistinguishableWorkAgents(eligible) {
		return eligible[0], nil
	}
	return selectAdvisedWorkAgent(ctx, work, eligible, judge)
}

func eligibleWorkAgents(work WorkRequirement, candidates []WorkAgentCandidate) []WorkAgentCandidate {
	excluded := make(map[string]bool, len(work.ExcludedAgents))
	for _, agent := range work.ExcludedAgents {
		excluded[agent] = true
	}
	forced := work.Work.Agent
	if work.Work.RoleSourceRun != "" {
		forced = ""
	}
	if work.Assignment != nil && work.Assignment.CrewRevision != 0 {
		forced = work.Assignment.Agent
	}
	eligible := make([]WorkAgentCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.Role == work.Work.Role && candidate.Output == work.Work.Output && !excluded[candidate.Agent] && (forced == "" || candidate.Agent == forced) {
			eligible = append(eligible, candidate)
		}
	}
	return eligible
}

func selectAdvisedWorkAgent(ctx context.Context, work WorkRequirement, eligible []WorkAgentCandidate, judge WorkAgentJudge) (WorkAgentCandidate, error) {
	selected, err := judge(ctx, work, slices.Clone(eligible))
	if contextErr := ctx.Err(); contextErr != nil {
		return WorkAgentCandidate{}, contextErr
	}
	if i := slices.IndexFunc(eligible, func(candidate WorkAgentCandidate) bool { return candidate.Agent == selected }); err == nil && i >= 0 {
		return eligible[i], nil
	}
	return eligible[0], nil
}

func indistinguishableWorkAgents(candidates []WorkAgentCandidate) bool {
	first := candidates[0]
	for _, candidate := range candidates[1:] {
		if candidate.Role != first.Role || candidate.Output != first.Output || candidate.Skills != first.Skills || candidate.Tools != first.Tools {
			return false
		}
	}
	return true
}

func validateWorkAgentCandidate(candidate WorkAgentCandidate) error {
	for _, value := range []string{candidate.Agent, candidate.Role, candidate.Output, candidate.Skills, candidate.Tools} {
		if value == "" || !utf8.ValidString(value) {
			return ErrInvalidResult
		}
	}
	return nil
}

func workAgentProfileDigest(candidate WorkAgentCandidate) [32]byte {
	return commandDigest("work_agent_profile", candidate)
}

func validateCrewWorkRegistry(ctx context.Context, tx *sql.Tx, expected WorkAgentRegistry) error {
	rows, err := tx.QueryContext(ctx, `SELECT revision,digest,agent,role,output,skills,tools FROM crew_current_work_agents WHERE project=? ORDER BY agent`, expected.Project)
	if err != nil {
		return err
	}
	defer rows.Close()
	current := WorkAgentRegistry{Project: expected.Project}
	for rows.Next() {
		var revision uint64
		var digest []byte
		var candidate WorkAgentCandidate
		if err := rows.Scan(&revision, &digest, &candidate.Agent, &candidate.Role, &candidate.Output, &candidate.Skills, &candidate.Tools); err != nil {
			return err
		}
		if len(digest) != 32 || current.Revision != 0 && (current.Revision != revision || !equalDigest(digest, current.Digest)) {
			return ErrWorkRequirementStale
		}
		current.Revision = revision
		copy(current.Digest[:], digest)
		current.Candidates = append(current.Candidates, candidate)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if current.Revision != expected.Revision || current.Digest != expected.Digest || !slices.Equal(current.Candidates, expected.Candidates) {
		return ErrWorkRequirementStale
	}
	return nil
}

func recordWorkAgent(ctx context.Context, tx *sql.Tx, q ExecutionRequest, registry WorkAgentRegistry, selection WorkAgentSelection) error {
	i := slices.IndexFunc(registry.Candidates, func(candidate WorkAgentCandidate) bool {
		return candidate.Agent == selection.Agent && candidate.Role == selection.Role
	})
	if i < 0 || workAgentProfileDigest(registry.Candidates[i]) != selection.ProfileDigest {
		return ErrInvalidResult
	}
	if err := validateWorkAgent(ctx, tx, q, selection.WorkAgent); err != nil {
		return err
	}
	if err := recordNodeWorkAgent(ctx, tx, q, selection.WorkAgent); err != nil {
		return err
	}
	return recordRunWorkAgent(ctx, tx, q, registry, selection)
}

func recordNodeWorkAgent(ctx context.Context, tx *sql.Tx, q ExecutionRequest, selected WorkAgent) error {
	var goal GoalID
	var task TaskID
	var assigned WorkAgent
	err := tx.QueryRowContext(ctx, `SELECT goal,task,agent,role FROM flow_work_agents WHERE project=? AND graph_id=? AND work_unit=?`, q.Project, q.WorkflowRun, q.WorkUnit).Scan(&goal, &task, &assigned.Agent, &assigned.Role)
	if errors.Is(err, sql.ErrNoRows) {
		if err := independentWorkAgent(ctx, tx, q, selected); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO flow_work_agents VALUES(?,?,?,?,?,?,?,?)`, q.Project, q.Goal, q.Task, q.WorkflowRun, q.WorkUnit, selected.Agent, selected.Role, q.RunID)
	} else if err == nil && (goal != q.Goal || task != q.Task || assigned.Role != selected.Role) {
		return ErrInvalidResult
	}
	if err != nil {
		return err
	}
	return independentWorkAgent(ctx, tx, q, selected)
}

func recordRunWorkAgent(ctx context.Context, tx *sql.Tx, q ExecutionRequest, registry WorkAgentRegistry, selection WorkAgentSelection) error {
	var revision uint64
	var crewDigest, profileDigest []byte
	err := tx.QueryRowContext(ctx, `SELECT crew_revision,crew_digest,profile_digest FROM flow_run_agents WHERE project=? AND run_id=?`, q.Project, q.RunID).Scan(&revision, &crewDigest, &profileDigest)
	if err == nil {
		if revision != registry.Revision || !equalDigest(crewDigest, registry.Digest) || !equalDigest(profileDigest, selection.ProfileDigest) {
			return ErrInvalidResult
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_run_agents VALUES(?,?,?,?,?,?,?,?,?,?,?)`, q.Project, q.RunID, q.Goal, q.Task, q.WorkflowRun, q.WorkUnit, selection.Agent, selection.Role, registry.Revision, registry.Digest[:], selection.ProfileDigest[:])
	return err
}

// AssignWorkAgent returns the existing assignment or atomically records the
// Crew-selected proposal for new work. It never changes an existing employee.
// Caller must resolve the returned Agent through Crew before Studio admission.
func (r Root) AssignWorkAgent(ctx context.Context, q ExecutionRequest, proposed WorkAgent) (out WorkAgent, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	for _, id := range []string{proposed.Agent, proposed.Role} {
		if blank(id) || !utf8.ValidString(id) {
			return out, ErrInvalidResult
		}
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	if !r.store.runtime.initialized {
		return out, ErrStaleRun
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		if _, live := r.store.runtime.liveExecutions[ExecutionClaim{Project: q.Project, RunID: q.RunID}]; !live {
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
			return err
		}
		if err := validateWorkAgent(ctx, tx, q, proposed); err != nil {
			return err
		}
		if assigned, err := readRunWorkAssignment(ctx, tx, q); assigned != nil || err != nil {
			if assigned != nil {
				out = assigned.WorkAgent
			}
			return err
		}
		var goal GoalID
		var task TaskID
		err = tx.QueryRowContext(ctx, `SELECT goal,task,agent,role FROM flow_work_agents WHERE project=? AND graph_id=? AND work_unit=?`, q.Project, q.WorkflowRun, q.WorkUnit).Scan(&goal, &task, &out.Agent, &out.Role)
		if err == nil {
			if goal != q.Goal || task != q.Task || out.Role != proposed.Role {
				return ErrInvalidResult
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := independentWorkAgent(ctx, tx, q, proposed); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO flow_work_agents VALUES(?,?,?,?,?,?,?,?)`, q.Project, q.Goal, q.Task, q.WorkflowRun, q.WorkUnit, proposed.Agent, proposed.Role, q.RunID)
		out = proposed
		return err
	})
	return
}

func validateWorkAgent(ctx context.Context, tx *sql.Tx, q ExecutionRequest, proposed WorkAgent) error {
	m, err := readClaimDefinition(ctx, tx, q)
	if err != nil {
		return err
	}
	m, err = readClaimInputs(ctx, tx, q, m)
	if err != nil {
		return err
	}
	w, err := resolveWorkContract(ctx, tx, q, m)
	if err != nil {
		return err
	}
	if w.Role != "" && w.Role != proposed.Role {
		return ErrInvalidResult
	}
	if w.Agent != "" && w.RoleSourceRun == "" && w.Agent != proposed.Agent {
		return ErrInvalidResult
	}
	return nil
}

func independentWorkAgent(ctx context.Context, tx *sql.Tx, q ExecutionRequest, a WorkAgent) error {
	var count int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT project,goal,task,agent,role FROM flow_work_agents UNION SELECT project,goal,task,agent,role FROM flow_run_agents) WHERE project=? AND goal=? AND task=? AND agent=? AND (role='reviewer') != (?='reviewer')`, q.Project, q.Goal, q.Task, a.Agent, a.Role).Scan(&count)
	if err != nil {
		return err
	}
	if count != 0 {
		return ErrInvalidResult
	}
	return nil
}
