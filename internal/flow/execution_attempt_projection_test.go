package flow

import "testing"

func TestExecutionQuerySeparatesSameRoundWorkflowAttempts(t *testing.T) {
	r, result, _ := headChangeFixture(t)
	plan, err := r.PlanDevelopment(t.Context(), result)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.SettleDevelopment(t.Context(), result, DevelopmentExpansionApplication{Plan: plan}); err != nil {
		t.Fatal(err)
	}
	current, err := r.Claim(t.Context(), ClaimCommand{Project: result.Project, Goal: "goal-id", CommandID: "current-prepare"})
	if err != nil || current.Request == nil || current.Request.Node != plan.AddNodes[0].ID {
		t.Fatal(current, err)
	}

	projection, err := r.QueryExecution(t.Context(), result.Project, "goal-id", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	attempts := prepareAttemptHistory(projection.Runs)
	currentReference := assertAttemptProjection(t, attempts, current.Request.RunID)
	assertCurrentAttemptDetail(t, r, result.Project, current.Request.RunID, currentReference)
}

func prepareAttemptHistory(runs []RunHistory) []RunHistory {
	var attempts []RunHistory
	for _, run := range runs {
		if run.Stage == string(DevelopmentPrepare) {
			attempts = append(attempts, run)
		}
	}
	return attempts
}

func assertAttemptProjection(t *testing.T, attempts []RunHistory, currentRun string) string {
	t.Helper()
	if len(attempts) != 2 {
		t.Fatalf("prepare attempts: %+v", attempts)
	}
	currentCount := 0
	currentReference := ""
	references := make(map[string]bool)
	for _, run := range attempts {
		if run.Round != 1 || run.Ordinal != 1 || run.AttemptReference == "" {
			t.Fatalf("semantic round or attempt identity missing: %+v", run)
		}
		if run.AttemptState == "current" {
			currentCount++
			currentReference = run.AttemptReference
			if run.Run != currentRun {
				t.Fatalf("historical attempt marked current: %+v", run)
			}
		} else if run.AttemptState != "historical" {
			t.Fatalf("invalid attempt state: %+v", run)
		}
		references[run.AttemptReference] = true
	}
	if currentCount != 1 || len(references) != 2 {
		t.Fatalf("attempt references/states: %+v", attempts)
	}
	return currentReference
}

func assertCurrentAttemptDetail(t *testing.T, r Root, project ProjectKey, run, currentReference string) {
	t.Helper()
	detail, err := r.QueryRunDetail(t.Context(), project, "goal-id", run)
	if err != nil || detail.Round != 1 || detail.AttemptReference != currentReference || detail.AttemptState != "current" {
		t.Fatal(detail, err)
	}
}

func TestExecutionQueryProjectsCorrectionRoundBeforeIntegration(t *testing.T) {
	r, source := startDevelopmentSettlement(t, developmentSettlementBundle())
	accepted := settleCorrectionAssignment(t, r, source)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: source.Project, Goal: "goal-id", CommandID: "project-fix-round"})
	if err != nil || claim.Request == nil || claim.Request.Node != accepted.Expansion.AddNodes[0].ID {
		t.Fatal(claim, err)
	}
	projection, err := r.QueryExecution(t.Context(), source.Project, "goal-id", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range projection.Runs {
		if run.Run == claim.Request.RunID {
			if run.Round != 2 || run.AttemptReference != "" || run.AttemptState != "" {
				t.Fatal("Fix round projected as an operational attempt", run)
			}
			return
		}
	}
	t.Fatal("Fix Run missing from execution projection")
}

func TestRunDetailOperationsCarryWorkflowAttempt(t *testing.T) {
	r, q, _ := confirmationGateFixture(t)
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "gate", "gate-repository"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	detail, err := r.QueryRunDetail(t.Context(), q.Project, q.Goal, q.RunID)
	if err != nil || len(detail.Operations) != 1 {
		t.Fatal(detail, err)
	}
	operation := detail.Operations[0]
	if operation.Run != q.RunID || operation.Round != detail.Round || operation.Ordinal != detail.Run.Ordinal || operation.AttemptReference != detail.AttemptReference || operation.AttemptState != detail.AttemptState {
		t.Fatal("operation lost owning workflow attempt", operation, detail)
	}
}
