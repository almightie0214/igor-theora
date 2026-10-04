package flow

import (
	"errors"
	"testing"
)

func TestRunnerQuiescenceDoesNotInheritOldStartRecovery(t *testing.T) {
	r, c := quiescentRecoveryFixture(t)
	scope := mustExecutionScope(t, r, c.Project)
	runner := ExecutionRunner{ctx: t.Context(), root: r, project: c.Project}
	if err := runner.finishExecution(scope, "quiescent"); err != nil {
		t.Fatal(err)
	}
	current := mustExecutionScope(t, r, c.Project)
	if current.Active || current.EndReason != "quiescent" {
		t.Fatal("old recovery pinned fresh Start", current)
	}
	if _, err := r.PlanTaskCompletionRecovery(t.Context(), c.Project, c.Goal, c.Task); err == nil {
		t.Fatal("new Start inherited recovery authority")
	}
}

func quiescentRecoveryFixture(t *testing.T) (Root, ExecutionRequest) {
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
	start := startFromPreview(t, r, caller, preview, "recovery-start")
	if len(start.Workflows) != 1 || start.Workflows[0].WorkflowRun == q.WorkflowRun || len(start.Paths) != 0 {
		t.Fatal("new Start retained old workflow", start)
	}
	paths, err := r.QueryTaskCompletionPaths(t.Context(), q.Project)
	if err != nil || len(paths) != 0 {
		t.Fatal(paths, err)
	}
	return r, q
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
			if _, err := r.PlanTaskCompletionRecovery(t.Context(), c.Project, c.Goal, c.Task); err == nil {
				t.Fatal("terminated Start still recovered", end)
			}
		})
	}
}

func TestRunnerOldQuiescenceCannotEndReplacementRecoveryStart(t *testing.T) {
	r, c := quiescentRecoveryFixture(t)
	old := mustExecutionScope(t, r, c.Project)
	caller := ownerWakeCaller(ExecutionRequest{Project: c.Project})
	if _, err := r.StopExecution(t.Context(), caller, StopExecutionCommand{Target: ExecutionTarget{Project: c.Project, Goal: c.Goal, Task: c.Task}, CommandID: "stop-before-replacement", Reason: "new attempt"}); err != nil {
		t.Fatal(err)
	}
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: c.Project, Goal: c.Goal, Task: c.Task}, StartExact)
	startFromPreview(t, r, caller, preview, "replacement-recovery-start")
	before := mustExecutionScope(t, r, c.Project)
	runner := ExecutionRunner{ctx: t.Context(), root: r, project: c.Project}
	if err := runner.finishExecution(old, "quiescent"); err != nil && !errors.Is(err, ErrExecutionStartStale) {
		t.Fatal(err)
	}
	after := mustExecutionScope(t, r, c.Project)
	if !after.Active || after.CommandID != before.CommandID || after.Revision != before.Revision {
		t.Fatal("stale runner changed replacement Start", after)
	}
}
