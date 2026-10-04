package flow

import (
	"reflect"
	"testing"
)

func taskCompletionRestartFixture(t *testing.T, mutations ...func(*GoalBundle)) (Root, TaskCompletionRecoveryCommand, WorkID) {
	t.Helper()
	return taskCompletionRestartAnalysisFixture(t, "fatal_failure", mutations...)
}

// This fixture stops before a second Start. The pathless metadata identifies
// historical evidence; it is never submitted as recovery authority.
func taskCompletionRestartAnalysisFixture(t *testing.T, analysisClass string, mutations ...func(*GoalBundle)) (Root, TaskCompletionRecoveryCommand, WorkID) {
	t.Helper()
	b := prerequisiteBundle()
	b.Tasks[0].Workflow.Development.ConflictAnalysis.InvestigateStops = true
	for _, mutate := range mutations {
		mutate(&b)
	}
	r := integrationRoot(t)
	integrationReadyBundle(t, r, b)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "blocked-implementation"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	if q.WorkUnit != currentFixtureWork(t, r, q, "B") {
		t.Fatal("wrong authored implementation", q)
	}
	stop := successResult(q)
	stop.CommandID, stop.ResultID = "blocked-result", "blocked-result"
	stop.Class, stop.Reason, stop.Outcome, stop.Outputs = "parked", "work_blocked", "", nil
	stop.Checkpoint, stop.RemainingWork = []byte("retained implementation"), "continue implementation"
	stop.Stop = &WorkStop{Reason: "operator clarification required", Completed: []string{}, Remaining: []string{stop.RemainingWork}, Evidence: []string{"retained checkpoint"}, ResumeCondition: "clarification received", NextAction: "investigate"}
	if _, err = r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	a, err := r.RequestInvestigation(t.Context(), InvestigationRequest{Project: b.Project, Source: q.RunID, CommandID: "fresh-investigate"})
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "fresh-analysis"})
	if err != nil || analysis.Request == nil || analysis.Request.WorkUnit != a.WorkUnit {
		t.Fatal(analysis, err)
	}
	failed := successResult(*analysis.Request)
	failed.CommandID, failed.ResultID = "fresh-analysis-failed", "fresh-analysis-failed"
	failed.Class, failed.Outcome, failed.Outputs = analysisClass, "", nil
	if _, err = r.Settle(t.Context(), failed); err != nil {
		t.Fatal(err)
	}
	c := TaskCompletionRecoveryCommand{Project: b.Project, Goal: b.ID, Task: q.Task, ExpectedWorkflowRun: q.WorkflowRun, SourceWork: q.WorkUnit, SourceRun: q.RunID}
	lineage, err := r.QueryTaskCompletionLineage(t.Context(), c.Project, c.Goal, c.Task)
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range lineage.Runs {
		if run.Run == q.RunID {
			c.ResultDigest = run.ResultDigest
		}
	}
	return r, c, a.WorkUnit
}

func restartFixtureSource(c TaskCompletionRecoveryCommand) ExecutionRequest {
	return ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task, WorkflowRun: c.ExpectedWorkflowRun, WorkUnit: c.SourceWork, RunID: c.SourceRun}
}

func TestTaskCompletionNewStartPreservesFailedInvestigationAndClaimsFresh(t *testing.T) {
	r, c, analysis := taskCompletionRestartFixture(t)
	var before []byte
	if err := r.store.db.QueryRow("SELECT result FROM flow_execution_records WHERE project=? AND id=?", c.Project, c.SourceRun).Scan(&before); err != nil {
		t.Fatal(err)
	}
	prior, err := r.QueryCurrentWorkflow(t.Context(), c.Project, c.Task)
	if err != nil {
		t.Fatal(err)
	}
	source := restartFixtureSource(c)
	started := startFreshWorkflowRecovery(t, r, source)
	assertFreshWorkflowClaim(t, r, source, prior, started)
	var after []byte
	if err = r.store.db.QueryRow("SELECT result FROM flow_execution_records WHERE project=? AND id=?", c.Project, c.SourceRun).Scan(&after); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("old result rewritten", err)
	}
	var state WorkState
	if err = r.store.db.QueryRow("SELECT state FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?", c.Project, c.ExpectedWorkflowRun, analysis).Scan(&state); err != nil || state != WorkFailed {
		t.Fatal("old failed analysis rewritten", state, err)
	}
}

func TestTaskCompletionNewStartHasNoRecoveryPathsOrAccountingSources(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	started := startFreshWorkflowRecovery(t, r, restartFixtureSource(c))
	if len(started.Paths) != 0 || len(started.Sources) != 0 || len(started.Workflows) != 1 || started.Workflows[0].WorkflowRun == c.ExpectedWorkflowRun {
		t.Fatal(started)
	}
	state, err := r.QueryExecutionStartReplayState(t.Context(), c.Project, started.CommandID)
	if err != nil || !state.Scope.Active || len(state.PendingRecoveryPaths) != 0 {
		t.Fatal(state, err)
	}
}

func TestTaskCompletionNewStartLostResponseReplaysRegisteredWorkflow(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	source := restartFixtureSource(c)
	scope := mustExecutionScope(t, r, c.Project)
	if err := r.AbortExecutionStart(t.Context(), c.Project, scope.CommandID, nil); err != nil {
		t.Fatal(err)
	}
	caller := ownerWakeCaller(source)
	p := mustStartPreview(t, r, caller, ExecutionTarget{Project: c.Project, Goal: c.Goal, Task: c.Task}, StartExact)
	command := startCommand(p, "lost-start-response")
	first, err := r.StartExecution(t.Context(), caller, command)
	if err != nil {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	replay, err := r.StartExecution(t.Context(), caller, command)
	if err != nil || !reflect.DeepEqual(first, replay) {
		t.Fatal(first, replay, err)
	}
	current, err := r.QueryCurrentWorkflow(t.Context(), c.Project, c.Task)
	if err != nil || current.ID != first.Workflows[0].WorkflowRun {
		t.Fatal(current, err)
	}
}
