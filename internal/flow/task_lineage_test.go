package flow

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestTaskLineageReceiptIncludesCurrentGraphAttempts(t *testing.T) {
	r, b, first := taskLineageRetryFixture(t)
	before := assertInitialTaskLineage(t, r, b, first)
	retry := claimTaskLineageRetry(t, r, b, first)
	after := assertRetryTaskLineage(t, r, b, first, retry, before)
	if after.Revision == before.Revision {
		t.Fatal("retry did not change lineage revision")
	}
	assertForeignTaskLineageRejected(t, r, b, first)
}

func taskLineageRetryFixture(t *testing.T) (Root, GoalBundle, ExecutionRequest) {
	t.Helper()
	ctx := t.Context()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	b.Tasks[0].Workflow.Units[0].Policy = &RetryPolicy{Revision: 1, MaxRetries: 1, OnExhausted: ExhaustedPark}
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	first, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "first", ReplayClass: ReplaySideEffectFree})
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	return r, b, *first.Request
}

func assertInitialTaskLineage(t *testing.T, r Root, b GoalBundle, first ExecutionRequest) TaskLineageReceipt {
	t.Helper()
	before, err := r.QueryTaskLineage(t.Context(), b.Project, b.ID, first.Task)
	if err != nil {
		t.Fatal(err)
	}
	if before.Project != b.Project || before.Goal != b.ID || before.Task != first.Task || before.WorkflowRun != first.WorkflowRun {
		t.Fatal("lineage identity mismatch", before)
	}
	if !slices.Equal(taskLineageRunIDs(before), []string{first.RunID}) || before.HighWater == 0 || before.Revision == ([32]byte{}) {
		t.Fatal("first Run missing from lineage", before)
	}
	return before
}

func claimTaskLineageRetry(t *testing.T, r Root, b GoalBundle, first ExecutionRequest) ExecutionRequest {
	t.Helper()
	failure := successResult(first)
	failure.CommandID, failure.ResultID = "fail-first", "failed-first"
	failure.Class, failure.Outcome, failure.Outputs = "retryable_failure", "", nil
	failure.ReplayClass = ReplaySideEffectFree
	if _, err := r.Settle(t.Context(), failure); err != nil {
		t.Fatal(err)
	}
	retry, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "retry", ReplayClass: ReplaySideEffectFree})
	if err != nil || retry.Request == nil {
		t.Fatal(retry, err)
	}
	return *retry.Request
}

func assertRetryTaskLineage(t *testing.T, r Root, b GoalBundle, first, retry ExecutionRequest, before TaskLineageReceipt) TaskLineageReceipt {
	t.Helper()
	after, err := r.QueryTaskLineage(t.Context(), b.Project, b.ID, first.Task)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(taskLineageRunIDs(after), []string{first.RunID, retry.RunID}) || after.HighWater <= before.HighWater {
		t.Fatal("retry lineage did not advance", before, after)
	}
	return after
}

func assertForeignTaskLineageRejected(t *testing.T, r Root, b GoalBundle, first ExecutionRequest) {
	t.Helper()
	for _, foreign := range []struct {
		project ProjectKey
		goal    GoalID
		task    TaskID
	}{
		{"foreign", b.ID, first.Task},
		{b.Project, "foreign", first.Task},
		{b.Project, b.ID, "foreign"},
	} {
		if _, err := r.QueryTaskLineage(t.Context(), foreign.project, foreign.goal, foreign.task); err == nil {
			t.Fatal("foreign lineage accepted", foreign)
		}
	}
}

func TestTaskLineageReceiptKeepsScopeWhenOnlyCurrentGraphChanges(t *testing.T) {
	ctx := t.Context()
	r, b, _ := executionQueryFixture(t)
	before, err := r.QueryTaskLineage(ctx, b.Project, b.ID, b.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	b.Graph.Revision++
	b.Tasks[0].Workflow.WorkflowRun += "-replacement"
	b.Objective = "replacement"
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "replace", ExpectedCurrentRevision: 1, Bundle: b}); err != nil {
		t.Fatal(err)
	}
	after, err := r.QueryTaskLineage(ctx, b.Project, b.ID, b.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	workflow, err := r.QueryCurrentWorkflow(ctx, b.Project, b.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.WorkflowRun != workflow.ID || after.WorkflowRun == before.WorkflowRun || after.Revision != before.Revision || after.HighWater <= before.HighWater || len(after.AllowedExecutions) != 0 {
		t.Fatal("current Graph metadata changed the empty execution lineage", before, after)
	}
	if _, err = r.QueryTaskLineage(ctx, b.Project, b.ID, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatal("missing Task did not use owner not-found contract", err)
	}
}

func TestTaskLineageReceiptKeepsRunsAcrossDevelopmentExpansion(t *testing.T) {
	r, review := startDevelopmentSettlement(t, developmentSettlementBundle())
	before, err := r.QueryTaskLineage(t.Context(), review.Project, "goal-id", "task-id")
	if err != nil || len(before.AllowedExecutions) == 0 {
		t.Fatal("missing pre-expansion lineage", before, err)
	}
	if _, err = r.SettleDevelopmentResult(t.Context(), review, ""); err != nil {
		t.Fatal(err)
	}
	after, err := r.QueryTaskLineage(t.Context(), review.Project, "goal-id", "task-id")
	if err != nil || after.WorkflowRun != before.WorkflowRun || !slices.Equal(after.AllowedExecutions, before.AllowedExecutions) || after.Revision != before.Revision {
		t.Fatal("development expansion dropped the existing execution lineage", before, after, err)
	}
}

func TestTaskLineageReceiptIncludesCommittedContinuation(t *testing.T) {
	ctx := t.Context()
	r, first := settlementFixture(t)
	parked := successResult(first)
	parked.Class, parked.Outputs = "parked", nil
	parked.Checkpoint, parked.RemainingWork = []byte("checkpoint"), "continue"
	parked.ReplayClass = ReplaySideEffectFree
	if _, err := r.Settle(ctx, parked); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ResumeParked(ctx, ResumeParkedCommand{Project: first.Project, CommandID: "resume", ExpectedRun: first.RunID}); err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: first.Project, Goal: first.Goal, CommandID: "continued", ReplayClass: ReplaySideEffectFree})
	if err != nil || next.Request == nil || next.Request.ContinuationRun != first.RunID {
		t.Fatal(next, err)
	}
	receipt, err := r.QueryTaskLineage(ctx, first.Project, first.Goal, first.Task)
	if err != nil || receipt.WorkflowRun != first.WorkflowRun || !slices.Equal(taskLineageRunIDs(receipt), []string{first.RunID, next.Request.RunID}) {
		t.Fatal(receipt, err)
	}
}

func TestTaskLineageReceiptKeepsRecoveredRunIdentity(t *testing.T) {
	ctx := t.Context()
	r, first, db, policy := callWaitFixture(t)
	before, err := r.QueryTaskLineage(ctx, first.Project, first.Goal, first.Task)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err = reopened.Initialize(ctx, policy); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, reopened, first.Project)
	recovered, err := reopened.Claim(ctx, ClaimCommand{Project: first.Project, Goal: first.Goal, CommandID: "recovered"})
	if err != nil || recovered.Request == nil || !recovered.Request.ResumeExisting || recovered.Request.RunID != first.RunID {
		t.Fatal(recovered, err)
	}
	after, err := reopened.QueryTaskLineage(ctx, first.Project, first.Goal, first.Task)
	if err != nil || after.WorkflowRun != before.WorkflowRun || after.Revision != before.Revision || !slices.Equal(taskLineageRunIDs(after), []string{first.RunID}) || after.HighWater <= before.HighWater {
		t.Fatal(before, after, err)
	}
}

func taskLineageRunIDs(receipt TaskLineageReceipt) []string {
	out := make([]string, len(receipt.AllowedExecutions))
	for i, run := range receipt.AllowedExecutions {
		out[i] = run.Run
	}
	return out
}
