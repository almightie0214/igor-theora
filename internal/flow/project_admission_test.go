package flow

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"
)

func projectTwoGoals(t *testing.T) (Root, GoalBundle, GoalBundle) {
	t.Helper()
	r, b := previewFixture(t)
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(context.Background(), PublishCommand{Project: b.Project, CommandID: "other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	return r, b, other
}

func TestProjectAdmissionStableOrderResourcesAndDispatch(t *testing.T) {
	r, b, other := projectTwoGoals(t)
	ctx := context.Background()
	c := ProjectClaimCommand{Project: b.Project, CommandID: "wave", Resources: map[GoalID]map[NodeID]ExecutionResources{
		b.ID: {"a": {EffectKeys: []string{"shared"}}}, other.ID: {"other-node": {EffectKeys: []string{"shared"}}},
	}}
	preview, err := r.PreviewExecutionScope(ctx, ScopePreviewRequest{Project: b.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}, Resources: c.Resources})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := r.DispatchProjectReady(ctx, c, 4, func(ctx context.Context, q ExecutionRequest) (SettleReceipt, error) { return SettleReceipt{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	batch.Wait()
	for _, run := range batch.Runs {
		<-run.Done
	}
	if len(batch.Runs) != 1 || batch.Reason != "resource_wait" || batch.Runs[0].Request.Goal != preview.ClaimCandidates[0].Ref.Goal {
		t.Fatalf("batch: %+v", batch)
	}
	replay, err := r.DispatchProjectReady(ctx, c, 4, func(context.Context, ExecutionRequest) (SettleReceipt, error) {
		t.Error("replayed dispatch")
		return SettleReceipt{}, nil
	})
	replay.Wait()
	if err != nil || len(replay.Runs) != 0 || replay.Reason != "replayed" {
		t.Fatal(replay, err)
	}
}

func TestPreparedProjectDispatchConsumesEachCandidateOnce(t *testing.T) {
	r, project, _ := projectTwoGoals(t)
	ctx := context.Background()
	work, err := r.QueryAdmissionWork(ctx, project.Project)
	if err != nil || len(work) < 2 {
		t.Fatal("expected parallel prepared candidates", len(work), err)
	}
	command := ProjectClaimCommand{Project: project.Project, CommandID: "prepared-wave", ExpectedWork: expectedAdmissionWork(work)}
	batch, err := r.DispatchProjectReady(ctx, command, 2, func(context.Context, ExecutionRequest) (SettleReceipt, error) {
		return SettleReceipt{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	batch.Wait()
	for _, run := range batch.Runs {
		<-run.Done
	}
	if len(batch.Runs) != 2 || batch.Runs[0].Request.Node == batch.Runs[1].Request.Node && batch.Runs[0].Request.Goal == batch.Runs[1].Request.Goal {
		t.Fatal("prepared wave did not advance candidate evidence", batch.Runs)
	}
}

func TestProjectAdmissionAtomicSharedCapacity(t *testing.T) {
	r, b, _ := projectTwoGoals(t)
	r.store.runtime.policy.Capacity = 1
	var wg sync.WaitGroup
	results := make(chan ClaimReceipt, 8)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			receipt, err := r.ClaimProject(context.Background(), ProjectClaimCommand{Project: b.Project, CommandID: fmt.Sprint("race-", i)})
			if err != nil {
				t.Error(err)
			}
			results <- receipt
		}()
	}
	wg.Wait()
	close(results)
	winners := 0
	for receipt := range results {
		if receipt.Request != nil {
			winners++
		}
	}
	if winners != 1 {
		t.Fatal("overallocated capacity", winners)
	}
}

func TestProjectAdmissionIncompleteResourcesFailClosed(t *testing.T) {
	r, b, _ := projectTwoGoals(t)
	before := queryCounts(t, r)
	_, err := r.ClaimProject(context.Background(), ProjectClaimCommand{Project: b.Project, CommandID: "missing", Resources: map[GoalID]map[NodeID]ExecutionResources{b.ID: {"a": {}}}})
	if err == nil {
		t.Fatal("missing Goal authority accepted")
	}
	if after := queryCounts(t, r); after != before {
		t.Fatal(before, after)
	}
}

func assertQuarantinedScopeProgress(t *testing.T, p ExecutionScopeProgress, err error) {
	t.Helper()
	if err != nil || p.Complete || len(p.Remaining) != 0 || len(p.ExistingRuns) != 1 || p.ExistingRuns[0].SlotState != "quarantined" || p.Goals[0].State == GoalSucceeded || p.Goals[0].ExcludedRemainingTasks != 1 {
		t.Fatal(p, err)
	}
}

func TestProjectAdmissionScopeCompletionPreservesExcluded(t *testing.T) {
	r, c := confirmationFixture(t)
	ctx := context.Background()
	b, err := r.QueryBundle(ctx, c.Project, "goal-id", 0)
	if err != nil {
		t.Fatal(err)
	}
	approveUntil(t, r, b, "publish-only", "task-id")
	var excludedState string
	if err = r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE project=? AND id='downstream'", c.Project).Scan(&excludedState); err != nil {
		t.Fatal(err)
	}
	before, err := r.QueryExecutionScopeProgress(ctx, c.Project)
	if err != nil || before.Complete {
		t.Fatal(before, err)
	}
	if _, err = r.ConfirmIntegration(ctx, c); err != nil {
		t.Fatal(err)
	}
	counts := queryCounts(t, r)
	after, err := r.QueryExecutionScopeProgress(ctx, c.Project)
	assertQuarantinedScopeProgress(t, after, err)
	if got := queryCounts(t, r); got != counts {
		t.Fatal("progress wrote state")
	}
	claim, err := r.ClaimProject(ctx, ProjectClaimCommand{Project: c.Project, CommandID: "excluded"})
	if err != nil || claim.Request != nil {
		t.Fatal(claim, err)
	}
	var state string
	if err = r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE project=? AND id='downstream'", c.Project).Scan(&state); err != nil || state != excludedState {
		t.Fatal(state, err)
	}
	r = reopenDevelopmentDatabase(t, r)
	if err = r.Initialize(ctx, RuntimePolicy{Capacity: 4, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	reopened, err := r.QueryExecutionScopeProgress(ctx, c.Project)
	if err != nil || !reflect.DeepEqual(after, reopened) {
		t.Fatal(reopened, err)
	}
}

func TestProjectAdmissionExactIntegrationAdvancesWithoutSiblingBarrier(t *testing.T) {
	r, c := confirmationFixture(t)
	ctx := context.Background()
	other := otherScopeGoal().Bundle
	other.Project = c.Project
	if _, err := r.Publish(ctx, PublishCommand{Project: c.Project, CommandID: "sibling", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, c.Project)
	sibling, err := r.ClaimProject(ctx, ProjectClaimCommand{Project: c.Project, CommandID: "sibling-running"})
	if err != nil || sibling.Request == nil || sibling.Request.Goal != other.ID {
		t.Fatal(sibling, err)
	}
	before, err := r.ClaimProject(ctx, ProjectClaimCommand{Project: c.Project, CommandID: "before-confirm"})
	if err != nil || before.Request != nil {
		t.Fatal(before, err)
	}
	if _, err = r.ConfirmIntegration(ctx, c); err != nil {
		t.Fatal(err)
	}
	after, err := r.ClaimProject(ctx, ProjectClaimCommand{Project: c.Project, CommandID: "after-confirm"})
	if err != nil || after.Request == nil || after.Request.Task != "downstream" {
		t.Fatal(after, err)
	}
	progress, err := r.QueryExecutionScopeProgress(ctx, c.Project)
	if err != nil || progress.Complete || len(progress.ExistingRuns) != 3 {
		t.Fatal(progress, err)
	}
}

func TestProjectAdmissionPriorityAndSharedCapacity(t *testing.T) {
	r, b := previewFixture(t)
	other := otherScopeGoal().Bundle
	other.Tasks[0].Priority = 10
	ctx := context.Background()
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	c := ProjectClaimCommand{Project: b.Project, CommandID: "first"}
	first, err := r.ClaimProject(ctx, c)
	if err != nil || first.Request == nil || first.Request.Goal != other.ID {
		t.Fatalf("priority: %+v %v", first, err)
	}
	c.CommandID = "second"
	second, err := r.ClaimProject(ctx, c)
	if err != nil || second.Request == nil || second.Request.Goal != b.ID {
		t.Fatalf("second Goal: %+v %v", second, err)
	}
	c.CommandID = "full"
	full, err := r.ClaimProject(ctx, c)
	if err != nil || full.Request != nil || full.Reason != "capacity_wait" {
		t.Fatalf("shared capacity: %+v %v", full, err)
	}
	c.CommandID = "first"
	replay, err := r.ClaimProject(ctx, c)
	if err != nil || !replay.Replayed || replay.Request.RunID != first.Request.RunID {
		t.Fatal(replay, err)
	}
}
