package flow

import (
	"context"
	"database/sql"
	"testing"
)

func TestRegisterStartWorkflowKeepsHistoryAndFreshInputs(t *testing.T) {
	r, b, _ := scopedControlFixture(t)
	before, err := r.QueryCurrentWorkflow(t.Context(), b.Project, b.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	c := StartExecutionCommand{Target: ExecutionTarget{Project: b.Project}, CommandID: "new-workflow", ResolvedCommits: map[TaskID]string{b.Tasks[0].ID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}
	var out ExecutionStartReceipt
	err = r.store.write(t.Context(), func(tx *sql.Tx) error {
		return registerExecutionStartWorkflows(context.Background(), tx, &r.store.runtime, c, []ScopeTaskRef{{Goal: b.ID, Task: b.Tasks[0].ID}}, &out)
	})
	if err != nil {
		t.Fatal(err)
	}
	after, err := r.QueryCurrentWorkflow(t.Context(), b.Project, b.Tasks[0].ID)
	if err != nil || len(out.Workflows) != 1 || after.ID == before.ID || after.StartCommit != c.ResolvedCommits[b.Tasks[0].ID] {
		t.Fatal(out, after, err)
	}
	var overlap, history, sources int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_work_units a JOIN flow_work_units b ON a.project=b.project AND a.id=b.id WHERE a.workflow_id=? AND b.workflow_id=?`, before.ID, after.ID).Scan(&overlap); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_workflows WHERE id=?`, before.ID).Scan(&history); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_workflow_session_sources WHERE workflow_id=?`, after.ID).Scan(&sources); err != nil {
		t.Fatal(err)
	}
	if overlap != 0 || history != 1 || sources != 0 {
		t.Fatal(overlap, history, sources)
	}
}

func TestStartRegistersIndependentWorkflow(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	before, err := r.QueryCurrentWorkflow(t.Context(), b.Project, b.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project}, StartExact)
	startFromPreview(t, r, caller, preview, "fresh-workflow")
	after, err := r.QueryCurrentWorkflow(t.Context(), b.Project, b.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.ID == before.ID {
		t.Fatal("Start retained previously registered workflow")
	}
	var overlap int
	err = r.store.db.QueryRow(`SELECT count(*) FROM flow_work_units a JOIN flow_work_units b ON a.project=b.project AND a.id=b.id WHERE a.workflow_id=? AND b.workflow_id=?`, before.ID, after.ID).Scan(&overlap)
	if err != nil || overlap != 0 {
		t.Fatal("Start reused WorkUnit identity", overlap, err)
	}
}
