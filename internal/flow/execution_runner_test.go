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
	defer runner.Close()
	runner.Wake()

	deadline := time.NewTicker(10 * time.Millisecond)
	defer deadline.Stop()
	for {
		var accepted int
		err = r.store.db.QueryRow(`SELECT count(*) FROM flow_runs WHERE project=? AND result_id LIKE 'runner-result-%'`, project).Scan(&accepted)
		if err == nil && accepted == 1 {
			break
		}
		select {
		case err = <-runner.Errors():
			t.Fatal(err)
		case <-deadline.C:
		case <-ctx.Done():
			var state string
			var runs, observations int
			_ = r.store.db.QueryRow(`SELECT count(*) FROM flow_runs WHERE project=?`, project).Scan(&runs)
			_ = r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_observations WHERE project=?`, project).Scan(&observations)
			_ = r.store.db.QueryRow(`SELECT coalesce(max(state),'') FROM flow_runs WHERE project=?`, project).Scan(&state)
			rows, _ := r.store.db.Query(`SELECT id,state,coalesce(result_id,'') FROM flow_runs WHERE project=? ORDER BY ordinal`, project)
			var details []string
			if rows != nil {
				for rows.Next() {
					var id, gotState, result string
					_ = rows.Scan(&id, &gotState, &result)
					details = append(details, id+":"+gotState+":"+result)
				}
				rows.Close()
			}
			mu.Lock()
			gotExecutions := len(executions)
			mu.Unlock()
			t.Fatal(ctx.Err(), " runs=", runs, " observations=", observations, " state=", state, " executions=", gotExecutions, " details=", details)
		}
	}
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
