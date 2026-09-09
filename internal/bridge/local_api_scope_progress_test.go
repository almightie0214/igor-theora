package bridge

import (
	"context"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestLocalAPIScopeProgressRetainsGoalLifecycleOnReconnect(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	ctx := context.Background()
	b := harnessBundle()
	// Keep one Node per Task so the failure exercises only scope exclusion.
	b.Tasks[0].Graph.Nodes = b.Tasks[0].Graph.Nodes[:1]
	b.Tasks[0].Graph.Edges = nil
	b.Tasks[0].Graph.CompletionNodes = []flow.NodeID{"produce"}
	localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", flow.PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b})
	localResult[flow.ExecutionPolicyReceipt](t, api, token, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: b.Project, CommandID: "policy", Limits: flow.ExecutionLimits{Concurrency: 1}, Reason: "operator approval"})
	preview := localResult[flow.ExecutionScopePreview](t, api, token, "/api/flow/scope/preview", localScopePreview{Project: b.Project, Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeThroughTasks, Endpoints: []flow.ScopeTaskRef{{Goal: b.ID, Task: "A"}}}})
	localResult[flow.ExecutionScopeReceipt](t, api, token, "/api/flow/scope/approve", localScopeApproval{Project: b.Project, CommandID: "only-a", Selection: preview.Selection, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest})
	claim, err := rt.root.flow.ClaimProject(ctx, flow.ProjectClaimCommand{Project: b.Project, CommandID: "claim-a"})
	if err != nil || claim.Request == nil || claim.Request.Task != "A" {
		t.Fatal(claim, err)
	}
	settle := fakeResult(*claim.Request)
	settle.Class, settle.Outcome, settle.Outputs = "fatal_failure", "", nil
	receipt, err := rt.root.flow.Settle(ctx, settle)
	if err != nil {
		t.Fatal(err)
	}
	request := ExecutionProjectionRequest{Project: b.Project, Goal: b.ID, Limit: 100}
	first := assertLocalScopeProgressLifecycle(t, api, token, request)
	api.Close()
	reconnected, bearer, err := rt.newLocalAPI(api.config, api.session.origin)
	if err != nil {
		t.Fatal(err)
	}
	defer reconnected.Close()
	request.Cursor = &first.Cursor
	again := assertLocalScopeProgressLifecycle(t, reconnected, bearer, request)
	if again.Flow.Changed || len(again.Flow.Data.Events) != 0 || again.Flow.Revision != first.Flow.Revision || !reflect.DeepEqual(again.Flow.Data.Runs, first.Flow.Data.Runs) {
		t.Fatal("reconnect changed settled observation", again.Flow)
	}
	replay, err := rt.root.flow.Settle(ctx, settle)
	if err != nil || !reflect.DeepEqual(receipt, replay) {
		t.Fatal("query changed settlement receipt", replay, err)
	}
}

func assertLocalScopeProgressLifecycle(t *testing.T, api *LocalAPI, token string, request ExecutionProjectionRequest) ExecutionProjection {
	t.Helper()
	query := localQuery{Project: request.Project, Goal: request.Goal}
	runtime := localResult[flow.RuntimeQuery](t, api, token, "/api/flow/runtime/query", query)
	progress := localResult[flow.ExecutionScopeProgress](t, api, token, "/api/flow/scope/progress", localQuery{Project: request.Project})
	execution := localResult[ExecutionProjection](t, api, token, "/api/execution/query", request)
	if execution.Flow.Status != "ok" || execution.Flow.Data == nil {
		t.Fatal(execution.Flow)
	}
	wantGoals := []flow.ScopeGoalProgress{{Goal: request.Goal, State: flow.GoalParked, RemainingTasks: 2, ExcludedRemainingTasks: 1}}
	if runtime.Goal != flow.GoalParked || execution.Flow.Data.Runtime.Goal != runtime.Goal || !reflect.DeepEqual(progress.Goals, wantGoals) {
		t.Fatalf("Goal lifecycle: runtime=%s execution=%s progress=%+v", runtime.Goal, execution.Flow.Data.Runtime.Goal, progress.Goals)
	}
	for _, observed := range []flow.RuntimeQuery{runtime, execution.Flow.Data.Runtime} {
		if observed.Tasks["B"] != flow.TaskPending || observed.Snapshot.Nodes["finish"].State != flow.NodePending {
			t.Fatal("excluded Task/Node lifecycle changed")
		}
	}
	if progress.Complete || !reflect.DeepEqual(progress.Remaining, []flow.ScopeTaskRef{{Goal: request.Goal, Task: "A"}}) {
		t.Fatal("invalid remaining work", progress)
	}
	if len(execution.Flow.Data.Runs) != 1 || execution.Flow.Data.Runs[0].State != "failed" {
		t.Fatal("lost failed Run", execution.Flow.Data.Runs)
	}
	return execution
}
