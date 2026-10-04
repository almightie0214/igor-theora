package flow

import (
	"database/sql"
	"testing"
)

func TestStartUsesLatestPublishedDefinition(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	b.Graph.Revision++
	b.Tasks[0].Workflow.Units[0].ExecutorKey = "revised-executor"
	if _, err := r.Publish(t.Context(), PublishCommand{Project: b.Project, CommandID: "republish", ExpectedCurrentRevision: 1, Bundle: b}); err != nil {
		t.Fatal(err)
	}
	p := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, StartExact)
	s := startFromPreview(t, r, caller, p, "start-revised")
	var executor string
	err := r.store.db.QueryRow(`SELECT json_extract(definition,'$.ExecutorKey') FROM flow_work_units WHERE workflow_id=? AND json_extract(definition,'$.AuthoredWork')=?`, s.Workflows[0].WorkflowRun, b.Tasks[0].Workflow.Units[0].ID).Scan(&executor)
	if err != nil || executor != "revised-executor" {
		t.Fatal("old published work restored", executor, err)
	}
}

func TestNewWorkflowProjectionExcludesLateOldResult(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	target := ExecutionTarget{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}
	p := mustStartPreview(t, r, caller, target, StartExact)
	startFromPreview(t, r, caller, p, "original")
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim-original"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	if _, err = r.StopExecution(t.Context(), caller, StopExecutionCommand{Target: target, CommandID: "stop-original", ExpectedGeneration: p.HoldGeneration, Reason: "stop"}); err != nil {
		t.Fatal(err)
	}
	p = mustStartPreview(t, r, caller, target, StartExact)
	s := startFromPreview(t, r, caller, p, "replacement")
	err = r.store.write(t.Context(), func(tx *sql.Tx) error {
		if e := persistCurrentResult(t.Context(), tx, SettleCommand{Project: b.Project, RunID: claim.Request.RunID, Class: "parked", Reason: "old-budget-exhausted", EffectState: "unknown"}); e != nil {
			return e
		}
		scope, e := loadExecutionScope(t.Context(), tx, b.Project)
		if e != nil {
			return e
		}
		runs, _, e := loadCurrentExecutions(t.Context(), tx, b.Project, scope)
		if e != nil {
			return e
		}
		for _, run := range runs {
			if run.Ref.Task == target.Task && (run.Run != "" || run.Class != "" || run.Reason != "" || run.WorkflowRun != s.Workflows[0].WorkflowRun) {
				t.Errorf("old result contaminated new workflow: %+v", run)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDistinctStartAfterConcurrentAcceptanceIsAlreadyRunning(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	p := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, StartExact)
	first := startFromPreview(t, r, caller, p, "first")
	second, err := r.StartExecution(t.Context(), caller, startCommand(p, "second"))
	if err != nil || second.Disposition != StartAlreadyRunning || len(second.Workflows) != 0 {
		t.Fatal(second, err)
	}
	w, err := r.QueryCurrentWorkflow(t.Context(), b.Project, b.Tasks[0].ID)
	if err != nil || w.ID != first.Workflows[0].WorkflowRun {
		t.Fatal(w, err)
	}
}
