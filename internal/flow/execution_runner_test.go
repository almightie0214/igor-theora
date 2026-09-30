package flow

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestExecutionRunnerDoesNotRestoreRetainedRunsOnStartup(t *testing.T) {
	root, err := Open(t.Context(), fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	if err = root.Initialize(t.Context(), RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	retained := []ExecutionRequest{{Project: "project", RunID: "retained-a", Epoch: 1, ClaimToken: "a"}, {Project: "project", RunID: "retained-b", Epoch: 1, ClaimToken: "b"}}
	started := make(chan string, len(retained)*2)
	var reads atomic.Int32
	runner, err := StartExecutionRunner(t.Context(), root, "project", ExecutionRunnerPorts{
		Registry: func(context.Context, ProjectKey) (WorkAgentRegistry, error) { return WorkAgentRegistry{}, nil },
		Prepare:  func(context.Context, WorkRequirement) (ExecutionResources, error) { return ExecutionResources{}, nil },
		Retained: func(context.Context, ProjectKey) ([]ExecutionRequest, error) {
			if reads.Add(1) <= 2 {
				return retained, nil
			}
			return nil, nil
		},
		Execute: func(_ context.Context, q ExecutionRequest) (SettleCommand, error) {
			started <- q.RunID
			return SettleCommand{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	select {
	case run := <-started:
		t.Fatal("startup restored retained Run without explicit Start", run)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestExecutionRunnerAdvancesDependencyAfterOneStart(t *testing.T) {
	root, bundle := previewFixture(t)
	approveClaimFixture(t, root, bundle.Project)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	executed := make(chan TaskID, 2)
	runner, err := StartExecutionRunner(ctx, root, bundle.Project, ExecutionRunnerPorts{
		Registry: func(context.Context, ProjectKey) (WorkAgentRegistry, error) {
			return WorkAgentRegistry{Project: bundle.Project, Revision: 1, Digest: [32]byte{1}}, nil
		},
		Prepare: func(context.Context, WorkRequirement) (ExecutionResources, error) { return ExecutionResources{}, nil },
		Execute: func(ctx context.Context, q ExecutionRequest) (SettleCommand, error) {
			material, err := root.ReadClaimMaterial(ctx, q)
			if err != nil {
				return SettleCommand{}, err
			}
			executed <- q.Task
			result := successResult(q)
			result.CommandID, result.ResultID = "runner-settle-"+q.RunID, "runner-result-"+q.RunID
			result.Outcome, result.Outputs = material.WorkUnit.Outcomes[0], nil
			return result, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	select {
	case got := <-executed:
		if got != "a" {
			t.Fatalf("first execution = %s, want a", got)
		}
	case err := <-runner.Errors():
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err(), "first task was not admitted")
	}
	for {
		select {
		case got := <-executed:
			if got == "b" {
				return
			}
		case err := <-runner.Errors():
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err(), "dependent task was not admitted automatically")
		}
	}
}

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
	result := SettleCommand{Project: project, CommandID: "restart-result", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, ResultID: "restart-result", AgentRun: "agent", AssignedAgent: "distinct", CrewRevision: registry.Revision, CrewDigest: registry.Digest, ManifestDigest: [32]byte{2}, Class: "parked", Reason: "admission_failed", EffectState: "settled", ReplayClass: q.ReplayClass, RemainingWork: "restart fixture", Calls: []ExecutionCallObservation{{AgentRun: "agent", Invocation: "invocation", Dispatch: "dispatch", Provider: "openai", Account: "account", Model: "model", Purpose: "worker", State: "terminated", Reference: "studio-response:dispatch/response", EvidenceDigest: [32]byte{1}}}}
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

func TestExecutionRunnerPreparationFailureEndsExecution(t *testing.T) {
	r, project := executionRunnerProject(t, executionRunnerPageSize+2)
	work, err := r.QueryAdmissionWork(t.Context(), project)
	if err != nil || len(work) != executionRunnerPageSize+2 {
		t.Fatal(len(work), err)
	}
	failed := work[0]
	registry := runnerRegistry(project)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	executed := atomic.Int32{}
	runner, err := StartExecutionRunner(ctx, r, project, ExecutionRunnerPorts{
		Registry: func(context.Context, ProjectKey) (WorkAgentRegistry, error) { return registry, nil },
		Prepare: func(_ context.Context, item WorkRequirement) (ExecutionResources, error) {
			if item.Digest == failed.Digest {
				return ExecutionResources{}, errors.New("prepare unavailable")
			}
			return ExecutionResources{}, nil
		},
		Execute: func(_ context.Context, q ExecutionRequest) (SettleCommand, error) {
			executed.Add(1)
			return runnerParkedResult(q, "prepared-sibling-"+q.RunID), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	select {
	case err = <-runner.Errors():
		if err == nil || err.Error() != "prepare unavailable" {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for ctx.Err() == nil {
		scope, queryErr := r.QueryExecutionScope(ctx, project)
		if queryErr != nil {
			t.Fatal(queryErr)
		}
		if !scope.Active {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if executed.Load() != 0 {
		t.Fatal("preparation failure dispatched sibling work", executed.Load())
	}
}

func TestExecutionRunnerAcceptanceFailureEndsExecution(t *testing.T) {
	r, project := executionRunnerProject(t, 1)
	request := runnerClaim(t, r, project, "observed")
	result := runnerParkedResult(request, "acceptance-fails")
	if _, err := r.ObserveExecution(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_runner_acceptance BEFORE INSERT ON flow_receipts WHEN NEW.command_id='runner-accept-acceptance-fails' BEGIN SELECT RAISE(ABORT,'acceptance fault'); END`); err != nil {
		t.Fatal(err)
	}
	runner, err := StartExecutionRunner(t.Context(), r, project, ExecutionRunnerPorts{
		Registry: func(context.Context, ProjectKey) (WorkAgentRegistry, error) { return runnerRegistry(project), nil },
		Prepare:  func(context.Context, WorkRequirement) (ExecutionResources, error) { return ExecutionResources{}, nil },
		Execute: func(context.Context, ExecutionRequest) (SettleCommand, error) {
			t.Fatal("acceptance failure dispatched new work")
			return SettleCommand{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	select {
	case <-runner.Errors():
	case <-time.After(time.Second):
		t.Fatal("acceptance failure was not reported")
	}
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		if scope := mustExecutionScope(t, r, project); !scope.Active {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("acceptance failure left current execution active")
}

func TestExecutionRunnerReplayFailureEndsExecutionWithoutRetryStorm(t *testing.T) {
	for _, port := range []string{"reconcile", "results"} {
		t.Run(port, func(t *testing.T) {
			r, project := executionRunnerProject(t, 1)
			var calls atomic.Int32
			ports := ExecutionRunnerPorts{
				Registry: func(context.Context, ProjectKey) (WorkAgentRegistry, error) { return runnerRegistry(project), nil },
				Prepare:  func(context.Context, WorkRequirement) (ExecutionResources, error) { return ExecutionResources{}, nil },
				Execute: func(context.Context, ExecutionRequest) (SettleCommand, error) {
					t.Fatal("replay failure dispatched work")
					return SettleCommand{}, nil
				},
			}
			failure := func() error { calls.Add(1); return errors.New("replay failure") }
			if port == "reconcile" {
				ports.Reconcile = func(context.Context, ProjectKey) error { return failure() }
			} else {
				ports.Results = func(context.Context, ProjectKey) ([]SettleCommand, error) { return nil, failure() }
			}
			runner, err := StartExecutionRunner(t.Context(), r, project, ports)
			if err != nil {
				t.Fatal(err)
			}
			defer runner.Close()
			select {
			case <-runner.Errors():
			case <-time.After(time.Second):
				t.Fatal("replay error was not reported")
			}
			time.Sleep(100 * time.Millisecond)
			if calls.Load() != 1 {
				t.Fatal("replay failure retried automatically", calls.Load())
			}
			if scope := mustExecutionScope(t, r, project); scope.Active {
				t.Fatal("replay failure left current execution active", scope)
			}
		})
	}
}

func TestExecutionRunnerKeepsSingleScheduledWake(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	runner := &ExecutionRunner{ctx: ctx, wake: make(chan struct{}, 1)}
	runner.scheduleWake(time.Hour)
	runner.mu.Lock()
	first := runner.timer
	runner.mu.Unlock()
	runner.scheduleWake(time.Hour)
	runner.mu.Lock()
	second := runner.timer
	runner.mu.Unlock()
	cancel()
	runner.cancelAll()
	if first == nil || second != first {
		t.Fatal("runner accumulated duplicate retry timers")
	}
}

func executionRunnerProject(t *testing.T, count int) (Root, ProjectKey) {
	t.Helper()
	r, first := previewFixture(t)
	for i := 1; i < count; i++ {
		bundle := otherScopeGoal().Bundle
		suffix := fmt.Sprintf("runner-%02d", i)
		bundle.ID, bundle.Key, bundle.Graph.ID = GoalID(suffix+"-goal"), GoalKey(suffix+"-goal"), GraphID(suffix+"-graph")
		task := &bundle.Tasks[0]
		task.ID, task.Key, task.Workflow.WorkflowRun = TaskID(suffix+"-task"), TaskKey(suffix+"-task"), suffix+"-task-graph"
		task.Workflow.Units[0].ID, task.Workflow.Units[0].Key = WorkID(suffix+"-node"), WorkKey(suffix+"-node")
		task.Workflow.Required = []WorkID{task.Workflow.Units[0].ID}
		if _, err := r.Publish(t.Context(), PublishCommand{Project: first.Project, CommandID: suffix, Bundle: bundle}); err != nil {
			t.Fatal(err)
		}
	}
	approveClaimFixture(t, r, first.Project)
	return r, first.Project
}

func runnerRegistry(project ProjectKey) WorkAgentRegistry {
	return WorkAgentRegistry{Project: project, Revision: 1, Digest: [32]byte{1}}
}

func runnerClaim(t *testing.T, r Root, project ProjectKey, command string) ExecutionRequest {
	t.Helper()
	receipt, err := r.ClaimProject(t.Context(), ProjectClaimCommand{Project: project, CommandID: command})
	if err != nil || receipt.Request == nil {
		t.Fatal(receipt, err)
	}
	return *receipt.Request
}

func runnerParkedResult(q ExecutionRequest, result string) SettleCommand {
	return SettleCommand{Project: q.Project, CommandID: "runner-observe-" + result, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, ResultID: result, Class: "parked", Reason: "admission_failed", EffectState: "settled", ReplayClass: q.ReplayClass, RemainingWork: "runner failure fixture"}
}
