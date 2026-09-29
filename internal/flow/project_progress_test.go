package flow

import (
	"context"
	"testing"
)

func projectScopeClaim(t *testing.T, r Root, project ProjectKey, id string) ExecutionRequest {
	t.Helper()
	receipt, err := r.ClaimProject(context.Background(), ProjectClaimCommand{Project: project, CommandID: id})
	if err != nil || receipt.Request == nil {
		t.Fatal(receipt, err)
	}
	return *receipt.Request
}

func TestProjectAdmissionBranchRefillAndScopeComplete(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	approveClaimFixture(t, r, b.Project)
	approveUntil(t, r, b, "through-d-and-c", "d", "c")
	a := projectScopeClaim(t, r, b.Project, "a")
	settleScopeTask(t, r, a)
	bRun := projectScopeClaim(t, r, b.Project, "b")
	cRun := projectScopeClaim(t, r, b.Project, "c")
	if bRun.Task != "b" || cRun.Task != "c" {
		t.Fatal(bRun, cRun)
	}
	settleScopeTask(t, r, bRun)
	d := projectScopeClaim(t, r, b.Project, "d")
	if d.Task != "d" {
		t.Fatal("column barrier", d)
	}
	settleScopeTask(t, r, d)
	progress, err := r.QueryExecutionScopeProgress(ctx, b.Project)
	if err != nil || progress.Complete || len(progress.Remaining) != 1 || progress.Remaining[0].Task != "c" {
		t.Fatal(progress, err)
	}
	settleScopeTask(t, r, cRun)
	progress, err = r.QueryExecutionScopeProgress(ctx, b.Project)
	if err != nil || !progress.Complete || progress.Goals[0].State == GoalSucceeded || progress.Goals[0].ExcludedRemainingTasks != 3 {
		t.Fatal(progress, err)
	}
	receipt, err := r.ClaimProject(ctx, ProjectClaimCommand{Project: b.Project, CommandID: "finished"})
	if err != nil || receipt.Request != nil || receipt.Reason != "scope_complete" {
		t.Fatal(receipt, err)
	}
	assertExcludedTasksPending(t, r, b.Project, []string{"e", "f", "g"})
}

func assertExcludedTasksPending(t *testing.T, r Root, project ProjectKey, ids []string) {
	t.Helper()
	for _, id := range ids {
		var state string
		if err := r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE project=? AND id=?", project, id).Scan(&state); err != nil || state != "pending" {
			t.Fatal(id, state, err)
		}
	}
}

func TestProjectAdmissionNoReadyIsNotCompletion(t *testing.T) {
	for _, state := range []WorkState{WorkParked, WorkFailed} {
		t.Run(string(state), func(t *testing.T) {
			r, b := previewFixture(t)
			approveClaimFixture(t, r, b.Project)
			if _, err := r.store.db.Exec("UPDATE flow_work_progress SET state=? WHERE id='a'", state); err != nil {
				t.Fatal(err)
			}
			receipt, err := r.ClaimProject(context.Background(), ProjectClaimCommand{Project: b.Project, CommandID: "wait"})
			if err != nil || receipt.Request != nil || receipt.Reason == "scope_complete" {
				t.Fatal(receipt, err)
			}
			progress, err := r.QueryExecutionScopeProgress(context.Background(), b.Project)
			if err != nil || progress.Complete {
				t.Fatal(progress, err)
			}
		})
	}
}
