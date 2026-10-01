package flow

import "testing"

func TestRunnerQuiescenceRetainsPendingCurrentJudgment(t *testing.T) {
	b := prerequisiteBundle()
	b.Tasks[0].Workflow.Development.ConflictAnalysis.InvestigateStops = true
	r, stop := prerequisiteBlockedBundle(t, b)
	stop.Prerequisite, stop.Stop.MissingPrerequisite = nil, nil
	stop.Reason = "work_blocked"
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	scope := mustExecutionScope(t, r, stop.Project)
	runner := ExecutionRunner{ctx: t.Context(), root: r, project: stop.Project}
	if err := runner.finishExecution(scope, "quiescent"); err != nil {
		t.Fatal(err)
	}
	if current := mustExecutionScope(t, r, stop.Project); !current.Active || current.CommandID != scope.CommandID {
		t.Fatal("pending judgment lost its original Start", current)
	}
	if _, err := r.RequestInvestigation(t.Context(), InvestigationRequest{Project: stop.Project, Source: stop.RunID, CommandID: "judge-after-quiescence"}); err != nil {
		t.Fatal(err)
	}
	if err := r.AbortExecutionStart(t.Context(), stop.Project, scope.CommandID, nil); err != nil {
		t.Fatal(err)
	}
	if err := runner.finishExecution(scope, "quiescent"); err != nil {
		t.Fatal(err)
	}
	if current := mustExecutionScope(t, r, stop.Project); current.Active {
		t.Fatal("quiescence restored explicitly ended authority", current)
	}
}

func TestRunnerQuiescenceEndsWorkWithoutPendingJudgment(t *testing.T) {
	r, bundle := previewFixture(t)
	approveClaimFixture(t, r, bundle.Project)
	scope := mustExecutionScope(t, r, bundle.Project)
	runner := ExecutionRunner{ctx: t.Context(), root: r, project: bundle.Project}
	if err := runner.finishExecution(scope, "quiescent"); err != nil {
		t.Fatal(err)
	}
	if current := mustExecutionScope(t, r, bundle.Project); current.Active || current.EndReason != "quiescent" {
		t.Fatal("ordinary quiescence no longer ends authority", current)
	}
}
