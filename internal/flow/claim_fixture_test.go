package flow

import (
	"context"
	"database/sql"
	"strconv"
	"testing"
)

// Lifecycle fixtures explicitly start their published inventory before claim.
func approveClaimFixture(t *testing.T, r Root, project ProjectKey) {
	t.Helper()
	current, err := r.QueryExecutionScope(context.Background(), project)
	if err != nil {
		t.Fatal(err)
	}
	if current.Active {
		request := ScopePreviewRequest{Project: project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
		receipt, err := r.ApproveExecutionScope(context.Background(), scopeApprovalDraft(t, r, request, "fixture-replace-"+strconv.FormatUint(current.Revision, 10)))
		if err != nil {
			t.Fatal(err)
		}
		activateScopeFixture(t, r, receipt)
		return
	}
	caller := claimFixtureCaller(project)
	preview, err := r.PreviewExecutionStart(context.Background(), caller, ExecutionStartPreviewRequest{Target: ExecutionTarget{Kind: TargetProject, Project: project}})
	if err != nil {
		t.Fatal(err)
	}
	command := StartExecutionCommand{Target: preview.Target, CommandID: "fixture-start-" + strconv.FormatUint(preview.ScopeRevision, 10), Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.Digest, Reason: "explicit fixture start"}
	if _, err = r.StartExecution(context.Background(), caller, command); err != nil {
		t.Fatal(err)
	}
}

func activateScopeFixture(t *testing.T, r Root, receipt ExecutionScopeReceipt) ExecutionScopeReceipt {
	t.Helper()
	receipt.Epoch = r.store.runtime.epoch
	receipt.Active = true
	if err := r.store.write(context.Background(), func(tx *sql.Tx) error { return persistExecutionScope(context.Background(), tx, receipt) }); err != nil {
		t.Fatal(err)
	}
	return receipt
}

func claimFixtureCaller(project ProjectKey) ExecutionControlCaller {
	return ExecutionControlCaller{Project: project, Principal: "fixture", Operator: true, AuthorityRevision: "fixture"}
}

func assertFixtureAuthoredWork(t *testing.T, r Root, q ExecutionRequest, authored WorkID) {
	t.Helper()
	material, err := r.ReadClaimMaterial(t.Context(), q)
	if err != nil || material.WorkUnit.AuthoredWork != authored {
		t.Fatal("wrong authored fixture work", material.WorkUnit, err)
	}
}

func currentFixtureWork(t *testing.T, r Root, q ExecutionRequest, authored WorkID) WorkID {
	t.Helper()
	bundle, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, unit := range lineageTask(bundle, q.Task).Workflow.Units {
		if unit.AuthoredWork == authored {
			return unit.ID
		}
	}
	t.Fatalf("authored fixture work %s missing", authored)
	return ""
}

func sameWorkflowSpecification(a, b WorkflowSpecification) bool {
	return string(canonicalJSON(a)) == string(canonicalJSON(b))
}
