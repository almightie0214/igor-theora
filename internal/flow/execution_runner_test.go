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

func TestExecutionRunnerRestoresRetainedRunsConcurrently(t *testing.T) {
	root, err := Open(t.Context(), fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	if err = root.Initialize(t.Context(), RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	retained := []ExecutionRequest{{Project: "project", RunID: "retained-a", Epoch: 1, ClaimToken: "a"}, {Project: "project", RunID: "retained-b", Epoch: 1, ClaimToken: "b"}}
	started, release := make(chan string, len(retained)*2), make(chan struct{})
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
		Execute: func(ctx context.Context, q ExecutionRequest) (SettleCommand, error) {
			started <- q.RunID
			select {
			case <-release:
			case <-ctx.Done():
			}
			return SettleCommand{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	seen := map[string]bool{}
	for range retained {
		select {
		case run := <-started:
			seen[run] = true
		case <-time.After(time.Second):
			t.Fatal("retained Runs restored serially", seen)
		}
	}
	if len(seen) != len(retained) {
		t.Fatal("retained Runs did not start independently", seen)
	}
	runner.Wake()
	select {
	case run := <-started:
		t.Fatal("retained Run dispatched twice", run)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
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

func TestExecutionRunnerPrepareFailureDoesNotBlockSiblingsAcrossPages(t *testing.T) {
	r, project := executionRunnerProject(t, executionRunnerPageSize+2)
	work, err := r.QueryAdmissionWork(t.Context(), project)
	if err != nil || len(work) != executionRunnerPageSize+2 {
		t.Fatal(len(work), err)
	}
	failed := work[0]
	registry := runnerRegistry(project)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	var mu sync.Mutex
	executed := make(map[GoalID]int)
	var preparedAfterFailure atomic.Bool
	runner, err := StartExecutionRunner(ctx, r, project, ExecutionRunnerPorts{
		Registry: func(context.Context, ProjectKey) (WorkAgentRegistry, error) { return registry, nil },
		Prepare: func(_ context.Context, item WorkRequirement) (ExecutionResources, error) {
			if item.Digest == failed.Digest {
				return ExecutionResources{}, errors.New("prepare unavailable")
			}
			if item.Request.Goal != failed.Request.Goal {
				preparedAfterFailure.Store(true)
			}
			return ExecutionResources{}, nil
		},
		Execute: func(_ context.Context, q ExecutionRequest) (SettleCommand, error) {
			mu.Lock()
			executed[q.Goal]++
			mu.Unlock()
			return runnerParkedResult(q, "prepared-sibling-"+q.RunID), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	waitRunnerExecutions(t, ctx, executed, &mu, executionRunnerPageSize+1)
	mu.Lock()
	defer mu.Unlock()
	if !preparedAfterFailure.Load() || executed[failed.Request.Goal] != 0 || len(executed) != executionRunnerPageSize+1 {
		t.Fatal("prepare failure blocked or executed the wrong candidate", preparedAfterFailure.Load(), executed)
	}
}

func TestExecutionRunnerKeepsExcludedSiblingResourcesWhileClaimingPage(t *testing.T) {
	r, first := previewNodeKeyFixture(t)
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(t.Context(), PublishCommand{Project: first.Project, CommandID: "runner-other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, first.Project)
	work, err := r.QueryAdmissionWork(t.Context(), first.Project)
	if err != nil || len(work) != 3 {
		t.Fatal(work, err)
	}
	failed := WorkRequirement{}
	for _, item := range work {
		if item.Request.Goal == first.ID && item.Request.Node == "a" {
			failed = item
		}
	}
	if failed.Digest == ([32]byte{}) {
		t.Fatal("missing same-Goal failure candidate")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var mu sync.Mutex
	executed := make(map[GoalID]int)
	prepared := make(map[[32]byte]int)
	runner, err := StartExecutionRunner(ctx, r, first.Project, ExecutionRunnerPorts{
		Registry: func(context.Context, ProjectKey) (WorkAgentRegistry, error) {
			return runnerRegistry(first.Project), nil
		},
		Prepare: func(_ context.Context, item WorkRequirement) (ExecutionResources, error) {
			mu.Lock()
			prepared[item.Digest]++
			mu.Unlock()
			if item.Digest == failed.Digest {
				return ExecutionResources{}, errors.New("prepare unavailable")
			}
			return ExecutionResources{}, nil
		},
		Execute: func(_ context.Context, q ExecutionRequest) (SettleCommand, error) {
			mu.Lock()
			executed[q.Goal]++
			mu.Unlock()
			return runnerParkedResult(q, "same-goal-sibling-"+q.RunID), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	waitRunnerExecutions(t, ctx, executed, &mu, 2)
	mu.Lock()
	defer mu.Unlock()
	for _, item := range work {
		if item.Digest != failed.Digest && prepared[item.Digest] != 1 {
			t.Fatal("prepared sibling was needlessly rebuilt", item.Request, prepared[item.Digest])
		}
	}
}

func TestExecutionRunnerAcceptanceFailureDoesNotBlockReplayAdmissionOrRetry(t *testing.T) {
	r, project := executionRunnerProject(t, 3)
	first := runnerClaim(t, r, project, "observed-first")
	second := runnerClaim(t, r, project, "observed-second")
	firstResult := runnerParkedResult(first, "acceptance-fails")
	secondResult := runnerParkedResult(second, "acceptance-succeeds")
	if _, err := r.ObserveExecution(t.Context(), firstResult); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ObserveExecution(t.Context(), secondResult); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_runner_acceptance BEFORE INSERT ON flow_receipts WHEN NEW.command_id='runner-accept-acceptance-fails' BEGIN SELECT RAISE(ABORT,'acceptance fault'); END`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var executions atomic.Int32
	runner, err := StartExecutionRunner(ctx, r, project, ExecutionRunnerPorts{
		Registry: func(context.Context, ProjectKey) (WorkAgentRegistry, error) { return runnerRegistry(project), nil },
		Prepare:  func(context.Context, WorkRequirement) (ExecutionResources, error) { return ExecutionResources{}, nil },
		Execute: func(_ context.Context, q ExecutionRequest) (SettleCommand, error) {
			executions.Add(1)
			return runnerParkedResult(q, "fresh-admission-"+q.RunID), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	reported := waitRunnerAcceptedDespiteErrors(t, ctx, runner, r, second)
	for executions.Load() == 0 {
		select {
		case <-time.After(10 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal(ctx.Err(), " acceptance failure blocked fresh admission")
		}
	}
	if !reported {
		select {
		case <-runner.Errors():
			reported = true
		case <-ctx.Done():
			t.Fatal(ctx.Err(), " acceptance failure was not reported")
		}
	}
	for {
		if _, err = r.store.db.Exec(`DROP TRIGGER fail_runner_acceptance`); err == nil {
			break
		}
		select {
		case <-time.After(10 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal(err)
		}
	}
	waitRunnerAcceptedDespiteErrors(t, ctx, runner, r, first)
}

func TestExecutionRunnerRetriesTransientReplayPortsWithoutWake(t *testing.T) {
	for _, port := range []string{"reconcile", "results"} {
		t.Run(port, func(t *testing.T) {
			r, project := executionRunnerProject(t, 1)
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			var calls atomic.Int32
			ports := ExecutionRunnerPorts{
				Registry: func(context.Context, ProjectKey) (WorkAgentRegistry, error) { return runnerRegistry(project), nil },
				Prepare:  func(context.Context, WorkRequirement) (ExecutionResources, error) { return ExecutionResources{}, nil },
				Execute: func(ctx context.Context, _ ExecutionRequest) (SettleCommand, error) {
					<-ctx.Done()
					return SettleCommand{}, ctx.Err()
				},
			}
			transient := func() error {
				if calls.Add(1) == 1 {
					return errors.New("transient replay failure")
				}
				return nil
			}
			if port == "reconcile" {
				ports.Reconcile = func(context.Context, ProjectKey) error { return transient() }
			} else {
				ports.Results = func(context.Context, ProjectKey) ([]SettleCommand, error) { return nil, transient() }
			}
			runner, err := StartExecutionRunner(ctx, r, project, ports)
			if err != nil {
				t.Fatal(err)
			}
			defer runner.Close()
			select {
			case <-runner.Errors():
			case <-ctx.Done():
				t.Fatal(ctx.Err(), " transient error was not reported")
			}
			for calls.Load() < 2 {
				select {
				case <-time.After(10 * time.Millisecond):
				case <-ctx.Done():
					t.Fatal(ctx.Err(), " replay port required an external wake")
				}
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
		task.ID, task.Key, task.Graph.Revision.ID = TaskID(suffix+"-task"), TaskKey(suffix+"-task"), GraphID(suffix+"-task-graph")
		task.Graph.Nodes[0].ID, task.Graph.Nodes[0].Key = NodeID(suffix+"-node"), NodeKey(suffix+"-node")
		task.Graph.CompletionNodes = []NodeID{task.Graph.Nodes[0].ID}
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

func waitRunnerExecutions(t *testing.T, ctx context.Context, executed map[GoalID]int, mu *sync.Mutex, want int) {
	t.Helper()
	for {
		mu.Lock()
		got := len(executed)
		mu.Unlock()
		if got == want {
			return
		}
		select {
		case <-time.After(10 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal(ctx.Err(), " runner executions", got, "want", want)
		}
	}
}

func waitRunnerAcceptedDespiteErrors(t *testing.T, ctx context.Context, runner *ExecutionRunner, r Root, q ExecutionRequest) bool {
	t.Helper()
	reported := false
	for {
		page, err := r.QueryExecution(ctx, q.Project, q.Goal, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, run := range page.Runs {
			if run.Run == q.RunID && run.Result != nil && run.State != "observed" && run.State != "running" {
				return reported
			}
		}
		select {
		case <-runner.Errors():
			reported = true
		case <-time.After(10 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
