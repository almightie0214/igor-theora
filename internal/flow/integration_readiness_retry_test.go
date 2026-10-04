package flow

import (
	"context"
	"testing"
	"time"
)

func readinessRetryBundle() GoalBundle {
	b := integrationBundle("p", "repo/main", 0)
	g := &b.Tasks[0].Workflow
	g.Units[0].Outputs = append(g.Units[0].Outputs, developmentPort("workspace", "workspace_receipt"))
	g.Development.Executors = append(g.Development.Executors, DevelopmentExecutor{Stage: DevelopmentImplement, ExecutorKey: "sibling-implementer", Policy: *g.Units[0].Policy})
	for i := range g.Development.Executors {
		if g.Development.Executors[i].Stage == DevelopmentPublish {
			g.Development.Executors[i].Policy.MaxRetries = 1
			g.Development.Executors[i].Policy.RetryDelay = time.Second
		}
	}
	for i := range g.Units {
		if g.Units[i].ID == WorkID(DevelopmentPublish) {
			g.Units[i] = developmentNodeFor(*g, DevelopmentExpansionWork{ID: g.Units[i].ID, Stage: DevelopmentPublish})
		}
	}
	for _, original := range append([]DevelopmentWorkBinding{}, g.Development.Units...) {
		original.ID = WorkID("z-" + string(original.ID))
		original.BranchID = "sibling"
		g.Development.Units = append(g.Development.Units, original)
		g.Units = append(g.Units, developmentNodeFor(*g, DevelopmentExpansionWork{ID: original.ID, Stage: original.Stage}))
	}
	for _, edge := range append([]WorkDependency{}, g.Requirements...) {
		edge.To = WorkID("z-" + string(edge.To))
		if edge.From != "seed" {
			edge.From = WorkID("z-" + string(edge.From))
		}
		g.Requirements = append(g.Requirements, edge)
	}
	fix := developmentNodeFor(*g, DevelopmentExpansionWork{ID: "z-implement", Stage: DevelopmentImplement})
	finalizer := developmentNodeFor(*g, DevelopmentExpansionWork{ID: "z-finalize", Stage: DevelopmentFinalize})
	g.Units = append(g.Units, fix, finalizer)
	g.Development.Units = append(g.Development.Units, DevelopmentWorkBinding{ID: fix.ID, Stage: DevelopmentImplement, BranchID: "sibling", Round: 1})
	g.Development.Units = append(g.Development.Units, DevelopmentWorkBinding{ID: finalizer.ID, Stage: DevelopmentFinalize, BranchID: "sibling", Round: 1})
	for _, port := range fix.Inputs {
		g.Requirements = append(g.Requirements, WorkDependency{From: "seed", To: fix.ID, Kind: Consumes, Input: port.Name, Output: port.Name})
	}
	for i := range g.Requirements {
		if g.Requirements[i].To == "z-prepare_integration" && g.Requirements[i].Input == "implementation" {
			g.Requirements[i].From = finalizer.ID
		}
	}
	g.Requirements = append(g.Requirements,
		WorkDependency{From: fix.ID, To: finalizer.ID, Kind: Consumes, Input: "submission", Output: "submission"},
		WorkDependency{From: fix.ID, To: finalizer.ID, Kind: OnOutcome, Outcome: string(DevelopmentSubmitted)},
		WorkDependency{From: finalizer.ID, To: "z-prepare_integration", Kind: OnOutcome, Outcome: string(DevelopmentFinalized)},
	)
	g.Required = append(g.Required, "z-publish_integration")
	return b
}

func TestIntegrationReadinessRetrySurvivesSiblingProgress(t *testing.T) {
	for _, effect := range []string{"settled", "unknown"} {
		t.Run(effect, func(t *testing.T) {
			ctx := context.Background()
			r := integrationRoot(t)
			now := time.Now()
			r.store.runtime.policy.Now = func() time.Time { return now }
			r, ready := integrationReadinessBundleFixture(t, r, readinessRetryBundle(), reviewFixtureBinding())
			q := readinessRetryClaim(t, r, "publish-first", WorkID(DevelopmentPublish))
			failed := SettleCommand{Project: q.Project, CommandID: "safe-failure", RunID: q.RunID, ResultID: "safe-failure", Class: "retryable_failure", EffectState: effect, ReplayClass: ReplaySideEffectFree}
			joinExecutionFixture(t, r, q.Project, q.RunID)
			if _, err := r.Settle(ctx, failed); err != nil {
				t.Fatal(err)
			}
			sibling := readinessRetryClaim(t, r, "sibling", "z-implement")
			result := developmentStageResult(sibling, DevelopmentImplement, DevelopmentSubmitted, "sibling-result")
			if _, err := r.SettleDevelopment(ctx, result, developmentApplication(t, r, result)); err != nil {
				t.Fatal(err)
			}
			finalizer := readinessRetryClaim(t, r, "sibling-finalize", "z-finalize")
			finalized := developmentStageResult(finalizer, DevelopmentFinalize, DevelopmentFinalized, "sibling-finalized")
			if _, err := r.SettleDevelopment(ctx, finalized, developmentApplication(t, r, finalized)); err != nil {
				t.Fatal(err)
			}
			assertReadinessRetryProjection(t, r, effect)
			now = now.Add(2 * time.Second)
			if effect == "unknown" {
				claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "unknown-retry"})
				if err != nil || claim.Request != nil {
					t.Fatal(claim, err)
				}
				return
			}
			retry := readinessRetryClaim(t, r, "publish-retry", ready.WorkUnit)
			if retry.RunID == q.RunID || retry.WorkUnit != q.WorkUnit || retry.WorkflowRun != q.WorkflowRun {
				t.Fatal("retry lost immutable workflow/work or reused technical execution", retry)
			}
			admission, err := r.AdmitIntegration(ctx, AdmitIntegrationCommand{CommandID: "retry-intent", Request: retry, Candidate: ready.Candidate})
			if err != nil || !admission.MutationAllowed {
				t.Fatal(admission, err)
			}
		})
	}
}

func readinessRetryClaim(t *testing.T, r Root, id string, node WorkID) ExecutionRequest {
	t.Helper()
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: id, ReplayClass: ReplaySideEffectFree})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	if claim.Request.WorkUnit != node {
		assertFixtureAuthoredWork(t, r, *claim.Request, node)
	}
	return *claim.Request
}

func assertReadinessRetryProjection(t *testing.T, r Root, effect string) {
	t.Helper()
	var state string
	err := r.store.db.QueryRow(`SELECT n.state FROM flow_work_progress n JOIN flow_tasks t ON t.project=n.project AND t.workflow_id=n.workflow_id WHERE t.project='p' AND t.id='task-id' AND n.id=?`, currentFixtureWork(t, r, ExecutionRequest{Project: "p", Goal: "goal-id", Task: "task-id"}, WorkID(DevelopmentPublish))).Scan(&state)
	want := "pending"
	if effect == "unknown" {
		want = "parked"
	}
	if err != nil || state != want {
		t.Fatalf("Publish after sibling progress: state=%s want=%s err=%v", state, want, err)
	}
}
