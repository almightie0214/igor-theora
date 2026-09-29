//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func assertCurrentWorkflowBudgetAfterPublication(t *testing.T, rt *bridgeRuntime, publication flow.ExecutionRequest) {
	t.Helper()
	api, token, err := rt.newLocalAPI(LocalAPIConfig{Project: publication.Project, Principal: "operator", AuthorityRevision: "current-budget-test"}, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	defer api.Close()
	projection := localResult[ExecutionControlProjection](t, api, token, "/api/execution/control/query", localQuery{Project: publication.Project})
	target := flow.ExecutionTarget{Kind: flow.TargetTask, Project: publication.Project, Goal: publication.Goal, Task: publication.Task}
	item := findExecutionControlTarget(t, projection, target)
	var admissions int
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_runs WHERE project=? AND work_execution=?`, publication.Project, item.Current.Run).Scan(&admissions); err != nil || admissions != 0 {
		t.Fatal("current stage should be deterministic publication, without a Studio admission", admissions, err)
	}
	if item.Shape.Lifecycle != flow.TaskCompleted || item.Budget == nil || item.Usage.State != "confirmed" || item.BudgetReference == "" {
		t.Fatalf("completed deterministic stage lost cumulative model usage: current=%+v budget=%+v shape=%+v", item.Current, item.Budget, item.Shape)
	}
	assertNativeWorkflowUsage(t, rt, item)
	assertWorkflowBudgetDetail(t, api, token, publication.Project, item)
	assertCurrentBudgetHistoryIndependent(t, rt, api, token, projection)
}

func assertWorkflowBudgetDetail(t *testing.T, api *LocalAPI, token string, project flow.ProjectKey, item ExecutionTargetControl) {
	t.Helper()
	detail := localResult[studio.WorkflowBudgetDetails](t, api, token, "/api/run/workflow/budget/query", localWorkflowBudgetQuery{Project: project, Workflow: item.Current.WorkflowRun, Limit: 100})
	var input, output uint64
	for _, account := range detail.Accounts {
		input += account.Budget.InputTokens
		output += account.Budget.OutputTokens
	}
	if detail.More || len(detail.Accounts) != 2 || input != item.Budget.InputTokens || output != item.Budget.OutputTokens {
		t.Fatal("workflow totals disagree with distinct cumulative accounts", item.Budget, detail)
	}
}

func assertCurrentBudgetHistoryIndependent(t *testing.T, rt *bridgeRuntime, api *LocalAPI, token string, projection ExecutionControlProjection) {
	t.Helper()
	if _, err := rt.database.Exec(`DROP TRIGGER flow_execution_observations_no_update`); err != nil {
		t.Fatal(err)
	}
	large := strings.Repeat("not-json", 128*1024)
	for _, query := range []string{`UPDATE flow_execution_observations SET result=?`, `UPDATE studio_loops SET result=?`, `UPDATE studio_budget_accounts SET summary=?`} {
		if _, err := rt.database.Exec(query, large); err != nil {
			t.Fatal(err)
		}
	}
	rt.root.crew.Shutdown()
	after := localResult[ExecutionControlProjection](t, api, token, "/api/execution/control/query", localQuery{Project: projection.Project})
	if !reflect.DeepEqual(projection, after) {
		t.Fatal("current API read historical payloads or required Crew revalidation")
	}
}

func assertNativeWorkflowUsage(t *testing.T, rt *bridgeRuntime, item ExecutionTargetControl) {
	t.Helper()
	rows, err := rt.database.Query(`SELECT a.summary FROM studio_workflow_budget_accounts c JOIN studio_budget_accounts a ON a.identity=c.identity WHERE c.project=? AND c.workflow=?`, item.Target.Project, item.Current.WorkflowRun)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var input, output uint64
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var budget studio.BudgetSummary
		if err := json.Unmarshal(raw, &budget); err != nil {
			t.Fatal(err)
		}
		input += budget.InvocationMeterTotal("input").Known
		output += budget.InvocationMeterTotal("output").Known
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if input == 0 || output == 0 || item.Budget.InputTokens != input || item.Budget.OutputTokens != output {
		t.Fatalf("native actual usage lost: expected %d/%d got %d/%d", input, output, item.Budget.InputTokens, item.Budget.OutputTokens)
	}
	t.Logf("published current workflow retains actual native meters: input=%d output=%d", input, output)
}
