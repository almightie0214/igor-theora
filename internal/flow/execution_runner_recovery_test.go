package flow

import "testing"

func TestRunnerQuiescenceRetainsPendingStartRecovery(t *testing.T) {
	r, c := quiescentRecoveryFixture(t)
	scope := mustExecutionScope(t, r, c.Project)
	runner := ExecutionRunner{ctx: t.Context(), root: r, project: c.Project}
	if err := runner.finishExecution(scope, "quiescent"); err != nil {
		t.Fatal(err)
	}
	current := mustExecutionScope(t, r, c.Project)
	if !current.Active || current.CommandID != scope.CommandID || current.Revision != scope.Revision {
		t.Fatal("pending recovery lost original Start", current)
	}
	if _, err := r.RecoverTaskCompletion(t.Context(), c); err != nil {
		t.Fatal("retained recovery cannot complete", err)
	}
	if err := runner.finishExecution(current, "quiescent"); err != nil {
		t.Fatal(err)
	}
	if current = mustExecutionScope(t, r, c.Project); current.Active || current.EndReason != "quiescent" {
		t.Fatal("completed recovery pinned Start", current)
	}
}

func quiescentRecoveryFixture(t *testing.T) (Root, TaskCompletionRecoveryCommand) {
	t.Helper()
	r := integrationRoot(t)
	b := prerequisiteBundle()
	integrationReadyBundle(t, r, b)
	q := claimOperation(t, r, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "source"})
	stop := successResult(q)
	stop.CommandID, stop.ResultID = "failed-source", "failed-source"
	stop.Class, stop.Reason, stop.Outcome, stop.Outputs = "fatal_failure", "portable_source_unavailable", "", nil
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	caller := ownerWakeCaller(q)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}, StartExact)
	startFromPreview(t, r, caller, preview, "recovery-start")
	paths, err := r.QueryTaskCompletionPaths(t.Context(), q.Project)
	if err != nil || len(paths) != 1 {
		t.Fatal(paths, err)
	}
	p := paths[0].Path
	lineage, err := r.QueryTaskCompletionLineage(t.Context(), q.Project, q.Goal, q.Task)
	if err != nil {
		t.Fatal(err)
	}
	c := TaskCompletionRecoveryCommand{Project: q.Project, Goal: q.Goal, Task: q.Task, CommandID: "recovery", PathReference: p.Reference, ExpectedWorkflowRun: lineage.WorkflowRun, IntentDigest: p.IntentDigest, ScopeRevision: p.ScopeRevision, HoldGeneration: p.HoldGeneration, SourceWork: q.WorkUnit, SourceRun: q.RunID, OwnerEvidence: &TaskCompletionOwnerEvidence{FreshEligible: true, Sources: []WorkRecoverySource{{WorkUnit: string(q.WorkUnit), Runs: []string{q.RunID}}}}}
	for _, run := range lineage.Runs {
		if run.Run == q.RunID {
			c.ResultDigest = run.ResultDigest
		}
	}
	return r, c
}

func TestRunnerPendingRecoveryDoesNotOverrideScopeTermination(t *testing.T) {
	for _, end := range []string{"aborted", "stopped", "preparation_failed", "replay_failed"} {
		t.Run(end, func(t *testing.T) {
			r, c := quiescentRecoveryFixture(t)
			scope := mustExecutionScope(t, r, c.Project)
			runner := ExecutionRunner{ctx: t.Context(), root: r, project: c.Project}
			switch end {
			case "aborted":
				if err := r.AbortExecutionStart(t.Context(), c.Project, scope.CommandID, nil); err != nil {
					t.Fatal(err)
				}
			case "stopped":
				_, err := r.StopExecution(t.Context(), ownerWakeCaller(ExecutionRequest{Project: c.Project}), StopExecutionCommand{Target: ExecutionTarget{Project: c.Project, Goal: c.Goal, Task: c.Task}, CommandID: "stop-pending", Reason: "operator_stop"})
				if err != nil {
					t.Fatal(err)
				}
			default:
				if err := runner.finishExecution(scope, end); err != nil {
					t.Fatal(err)
				}
			}
			before := mustExecutionScope(t, r, c.Project)
			if before.Active {
				t.Fatal("explicit termination retained recovery authority", end, before)
			}
			if err := runner.finishExecution(scope, "quiescent"); err != nil {
				t.Fatal(err)
			}
			after := mustExecutionScope(t, r, c.Project)
			if after.Active || after.Revision != before.Revision || after.EndReason != before.EndReason {
				t.Fatal("late quiescence changed ended scope", end, after)
			}
			if _, err := r.RecoverTaskCompletion(t.Context(), c); err == nil {
				t.Fatal("terminated Start still recovered", end)
			}
		})
	}
}

func TestRunnerOldQuiescenceCannotEndReplacementRecoveryStart(t *testing.T) {
	r, c := quiescentRecoveryFixture(t)
	old := mustExecutionScope(t, r, c.Project)
	if err := r.AbortExecutionStart(t.Context(), c.Project, old.CommandID, nil); err != nil {
		t.Fatal(err)
	}
	caller := ownerWakeCaller(ExecutionRequest{Project: c.Project})
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: c.Project, Goal: c.Goal, Task: c.Task}, StartExact)
	startFromPreview(t, r, caller, preview, "replacement-recovery-start")
	before := mustExecutionScope(t, r, c.Project)
	runner := ExecutionRunner{ctx: t.Context(), root: r, project: c.Project}
	if err := runner.finishExecution(old, "quiescent"); err != nil {
		t.Fatal(err)
	}
	after := mustExecutionScope(t, r, c.Project)
	if !after.Active || after.CommandID != before.CommandID || after.Revision != before.Revision {
		t.Fatal("stale runner changed replacement Start", after)
	}
}
