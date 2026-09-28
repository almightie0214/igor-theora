package flow

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestExecutionRunnerOwnsSelectionObservationAcceptanceAndFairPages(t *testing.T) {
	r, owner, command, work := workAgentReviewFixture(t)
	project := ProjectKey(command.Project)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	registry := flowWorkRegistryFixture(t, owner, command.Project)

	var mu sync.Mutex
	executions := map[string]int{}
	runner, err := StartExecutionRunner(ctx, r, project, ExecutionRunnerPorts{
		Registry: func(context.Context, ProjectKey) (WorkAgentRegistry, error) { return registry, nil },
		Prepare: func(_ context.Context, got WorkRequirement) (ExecutionResources, error) {
			if got.Digest != work.Digest {
				t.Fatal("runner prepared different work")
			}
			return ExecutionResources{}, nil
		},
		Execute: func(_ context.Context, q ExecutionRequest) (SettleCommand, error) {
			mu.Lock()
			executions[q.RunID]++
			mu.Unlock()
			result := SettleCommand{Project: q.Project, CommandID: "runner-observe-" + q.RunID, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, ResultID: "runner-result-" + q.RunID, Class: "parked", Reason: "admission_failed", EffectState: "settled", ReplayClass: q.ReplayClass, RemainingWork: "fixture stops after direct Studio handoff"}
			return result, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Close)
	runner.Wake()
	waitRunnerResult(t, ctx, runner, r, project, work.Request.Goal, executions, &mu)
	runner.Close()
	mu.Lock()
	defer mu.Unlock()
	if len(executions) != 1 {
		t.Fatal("runner did not execute each ready Run exactly once", executions)
	}
	var observations, assignments int
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_observations WHERE project=? AND result_id LIKE 'runner-result-%'`, project).Scan(&observations); err != nil || observations != 1 {
		t.Fatal("runner did not record observation before acceptance", observations, err)
	}
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_run_agents WHERE project=? AND agent='distinct'`, project).Scan(&assignments); err != nil || assignments != 1 {
		t.Fatal("runner did not atomically pin the Flow-selected Crew profile", assignments, err)
	}
}

func waitRunnerResult(t *testing.T, ctx context.Context, runner *ExecutionRunner, r Root, project ProjectKey, goal GoalID, executions map[string]int, mu *sync.Mutex) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		page, err := r.QueryExecution(ctx, project, goal, 0, 100)
		mu.Lock()
		accepted := 0
		for _, run := range page.Runs {
			if executions[run.Run] != 0 && run.Result != nil && run.State != "running" && run.State != "observed" {
				accepted++
			}
		}
		mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		if accepted == 1 {
			return
		}
		select {
		case err = <-runner.Errors():
			t.Fatal(err)
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal(ctx.Err(), " runner result not accepted")
		}
	}
}

func TestExecutionRunnerRestartReplaysTerminalEvidenceWithoutReexecution(t *testing.T) {
	for _, observed := range []bool{false, true} {
		t.Run(map[bool]string{false: "response_without_observation", true: "observation_without_acceptance"}[observed], func(t *testing.T) {
			testExecutionRunnerRestartReplay(t, observed)
		})
	}
}

func testExecutionRunnerRestartReplay(t *testing.T, observed bool) {
	t.Helper()
	r, owner, command, work := workAgentReviewFixture(t)
	project := ProjectKey(command.Project)
	registry := flowWorkRegistryFixture(t, owner, command.Project)
	plan, err := r.PlanProjectWorkAgents(t.Context(), project, registry, nil)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := r.ClaimProjectWork(t.Context(), ProjectClaimCommand{Project: project, CommandID: "restart-claim", ExpectedWork: expectedAdmissionWork([]WorkRequirement{work})}, plan)
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	result := SettleCommand{Project: project, CommandID: "restart-result", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, ResultID: "restart-result", Class: "parked", Reason: "admission_failed", EffectState: "settled", ReplayClass: q.ReplayClass, RemainingWork: "restart fixture"}
	if observed {
		if _, err = r.ObserveExecution(t.Context(), result); err != nil {
			t.Fatal(err)
		}
	}
	executions := 0
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	runner, err := StartExecutionRunner(ctx, r, project, ExecutionRunnerPorts{
		Registry: func(context.Context, ProjectKey) (WorkAgentRegistry, error) { return registry, nil },
		Prepare:  func(context.Context, WorkRequirement) (ExecutionResources, error) { return ExecutionResources{}, nil },
		Results:  func(context.Context, ProjectKey) ([]SettleCommand, error) { return []SettleCommand{result}, nil },
		Execute: func(context.Context, ExecutionRequest) (SettleCommand, error) {
			executions++
			return SettleCommand{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	waitRunnerAccepted(t, ctx, runner, r, q)
	if executions != 0 {
		t.Fatal("stored Studio terminal evidence was reexecuted", executions)
	}
}

func waitRunnerAccepted(t *testing.T, ctx context.Context, runner *ExecutionRunner, r Root, q ExecutionRequest) {
	t.Helper()
	for {
		page, err := r.QueryExecution(ctx, q.Project, q.Goal, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, run := range page.Runs {
			if run.Run == q.RunID && run.Result != nil && run.State != "observed" && run.State != "running" {
				return
			}
		}
		select {
		case err = <-runner.Errors():
			t.Fatal(err)
		case <-time.After(10 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func TestExecutionRunnerRecoversTaskCompletionBeforeFreshAdmission(t *testing.T) {
	r, command, _ := taskCompletionRestartFixture(t)
	called := false
	runner, err := StartExecutionRunner(t.Context(), r, command.Project, ExecutionRunnerPorts{
		Registry: func(context.Context, ProjectKey) (WorkAgentRegistry, error) {
			return WorkAgentRegistry{}, ErrRuntimeUnavailable
		},
		Prepare: func(context.Context, WorkRequirement) (ExecutionResources, error) {
			return ExecutionResources{}, nil
		},
		Recovery: func(_ context.Context, got TaskCompletionRecoveryCommand) (TaskCompletionOwnerEvidence, error) {
			called = true
			if got.Project != command.Project || got.Goal != command.Goal || got.Task != command.Task || got.SourceRun != command.SourceRun || got.ResultDigest != command.ResultDigest {
				t.Fatalf("runner changed completion identity: %+v", got)
			}
			return *command.OwnerEvidence, nil
		},
		Execute: func(context.Context, ExecutionRequest) (SettleCommand, error) {
			t.Fatal("fresh execution ran before recovery assertion")
			return SettleCommand{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if called && runnerRecoveredReady(t, r, command) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("stored terminal completion was not recovered by Flow")
}

func runnerRecoveredReady(t *testing.T, r Root, command TaskCompletionRecoveryCommand) bool {
	t.Helper()
	lineage, err := r.QueryTaskCompletionLineage(t.Context(), command.Project, command.Goal, command.Task)
	if err != nil || lineage.Graph.Revision != command.ExpectedRevision.Revision+1 {
		return false
	}
	ready, err := r.QueryAdmissionWork(t.Context(), command.Project)
	if err != nil {
		return false
	}
	for _, work := range ready {
		if work.Request.Node != command.SourceNode && work.Work.Stage == DevelopmentImplement {
			return true
		}
	}
	return false
}
