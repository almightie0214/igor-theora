package flow

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"
)

func TestWorkflowSameTreeReprepareRequiresExactResultSources(t *testing.T) {
	for _, scenario := range []string{"previous verdict", "previous candidate", "previous preparation", "fresh sources"} {
		t.Run(scenario, func(t *testing.T) {
			r, result, original, plan, fresh := sameTreeReprepareFixture(t, scenario)
			application := developmentApplication(t, r, result)
			before := captureWorkflowJoin(t, r, original.Request)
			sourceRun := original.Request.Inputs["review"].ProducerRun
			source := workflowAcceptedSourceBytes(t, r, result.Project, sourceRun)
			receipt, err := r.SettleDevelopment(t.Context(), result, application)
			if scenario == "fresh sources" {
				if err != nil || receipt.Readiness == nil || receipt.Readiness.Command.Candidate != fresh || receipt.Readiness.Command.WorkUnit != plan.Required[0] {
					t.Fatal("fresh exact sources did not open the new required publication", receipt, err)
				}
			} else {
				if !errors.Is(err, ErrInvalidResult) {
					t.Fatal("same-tree historical evidence accepted", receipt, err)
				}
				assertWorkflowJoinUnaccepted(t, r, result, original.Request, before)
			}
			if !bytes.Equal(source, workflowAcceptedSourceBytes(t, r, result.Project, sourceRun)) {
				t.Fatal("new candidate replaced original accepted source bytes")
			}
			state, err := r.QueryRuntime(t.Context(), result.Project, original.Request.Goal)
			if err != nil || state.Tasks[original.Request.Task] == TaskSucceeded || state.Tasks["downstream"] != TaskPending {
				t.Fatal("review readiness fabricated required publication completion", state, err)
			}
		})
	}
}

func sameTreeReprepareFixture(t *testing.T, scenario string) (Root, SettleCommand, IntegrationIntent, DevelopmentExpansionPlan, IntegrationCandidateEvidence) {
	t.Helper()
	r, changed, original := headChangeFixture(t)
	plan, err := r.PlanDevelopment(t.Context(), changed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.SettleDevelopment(t.Context(), changed, DevelopmentExpansionApplication{Plan: plan}); err != nil {
		t.Fatal(err)
	}
	binding := original.Candidate.Binding
	if scenario != "previous preparation" {
		binding.Candidate.Object = "same-tree-new-candidate"
		binding.Candidate.Digest = sha256.Sum256([]byte(binding.Candidate.Object))
	}
	result, _ := settleReadinessReprepareRound(t, r, binding)
	fresh := *result.ReviewIntegration
	if fresh.Binding.Tree != original.Candidate.Binding.Tree || fresh.PrepareRun == original.Candidate.PrepareRun {
		t.Fatal("fixture did not preserve tree with a new preparation", fresh)
	}
	switch scenario {
	case "previous verdict":
		setRoundPayload(t, &result, ReviewVerdict{Binding: original.Candidate.Binding, Verdict: DevelopmentReviewPassed, Findings: []ReviewFinding{}})
	case "previous candidate":
		old := original.Candidate
		old.PrepareRun = fresh.PrepareRun
		result.ReviewIntegration = &old
	case "previous preparation":
		old := original.Candidate
		result.ReviewIntegration = &old
	}
	return r, result, original, plan, fresh
}

type workflowJoinSnapshot struct {
	bundle      GoalBundle
	workflow    WorkflowRun
	counts      []int
	checkpoints int
}

func captureWorkflowJoin(t *testing.T, r Root, q ExecutionRequest) workflowJoinSnapshot {
	t.Helper()
	var out workflowJoinSnapshot
	var err error
	out.bundle, err = r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	out.workflow, err = r.QueryCurrentWorkflow(t.Context(), q.Project, q.Task)
	if err != nil {
		t.Fatal(err)
	}
	out.counts = developmentCounts(t, r)
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_completion_checkpoints`).Scan(&out.checkpoints); err != nil {
		t.Fatal(err)
	}
	return out
}

func assertWorkflowJoinUnaccepted(t *testing.T, r Root, result SettleCommand, q ExecutionRequest, before workflowJoinSnapshot) {
	t.Helper()
	assertDevelopmentObservationDelta(t, r, result, before.counts)
	after := captureWorkflowJoin(t, r, q)
	if !reflect.DeepEqual(before.bundle, after.bundle) {
		t.Fatal("unaccepted result changed registered work or required results", after.bundle)
	}
	if !reflect.DeepEqual(before.workflow, after.workflow) {
		t.Fatal("unaccepted result changed completion checkpoint", after.workflow)
	}
	if before.checkpoints != after.checkpoints {
		t.Fatal("unaccepted result retained orphan completion checkpoint", after.checkpoints)
	}
}

func TestWorkflowResultRollbackPreservesRequiredSetAndCheckpoint(t *testing.T) {
	r, result, original := headChangeFixture(t)
	plan, err := r.PlanDevelopment(t.Context(), result)
	if err != nil {
		t.Fatal(err)
	}
	before := captureWorkflowJoin(t, r, original.Request)
	if _, err = r.store.db.Exec(`CREATE TRIGGER join_result_fail BEFORE INSERT ON flow_receipts WHEN NEW.command_id='head-change' BEGIN SELECT RAISE(ABORT,'before final receipt'); END`); err != nil {
		t.Fatal(err)
	}
	application := DevelopmentExpansionApplication{Plan: plan}
	if _, err = r.SettleDevelopment(t.Context(), result, application); err == nil {
		t.Fatal("receipt failure did not roll back acceptance")
	}
	assertWorkflowJoinUnaccepted(t, r, result, original.Request, before)
	if _, err = r.store.db.Exec(`DROP TRIGGER join_result_fail`); err != nil {
		t.Fatal(err)
	}
	receipt, err := r.SettleDevelopment(t.Context(), result, application)
	if err != nil || receipt.Expansion == nil || !reflect.DeepEqual(receipt.Expansion.Required, plan.Required) {
		t.Fatal("accept-only retry did not register exact required successors", receipt, err)
	}
	installed, err := r.QueryBundle(t.Context(), result.Project, original.Request.Goal, 0)
	if err != nil || !reflect.DeepEqual(lineageTask(installed, original.Request.Task).Workflow.Required, plan.Required) {
		t.Fatal("accepted receipt differs from current required set", installed, err)
	}
}

func TestWorkflowParallelRequiredResultsRetryOnlyIncompleteWork(t *testing.T) {
	r, b, firstReview, check := parallelRequiredResultFixture(t)
	passed := successResult(check)
	passed.CommandID, passed.ResultID, passed.Outcome, passed.Outputs = "test-pass", "test-pass", "done", nil
	if _, err := r.Settle(t.Context(), passed); err != nil {
		t.Fatal(err)
	}
	failed := successResult(firstReview)
	failed.CommandID, failed.ResultID = "review-interrupted", "review-interrupted"
	failed.Class, failed.Outcome, failed.Outputs, failed.ReplayClass = "retryable_failure", "", nil, ReplaySideEffectFree
	if _, err := r.Settle(t.Context(), failed); err != nil {
		t.Fatal(err)
	}
	state, err := r.QueryRuntime(t.Context(), b.Project, b.ID)
	if err != nil || state.Tasks[b.Tasks[0].ID] == TaskSucceeded || state.Snapshot.Units["test"].AcceptedRun != check.RunID {
		t.Fatal("incomplete review lost sibling pass or completed Task", state, err)
	}
	retry := claimParallelRequiredWork(t, r, b, "review-retry", "review")
	if retry.RunID == firstReview.RunID || retry.WorkflowRun != firstReview.WorkflowRun || !reflect.DeepEqual(retry.Inputs, firstReview.Inputs) {
		t.Fatal("retry changed immutable work inputs or Task Run", retry)
	}
	reviewed := successResult(retry)
	reviewed.CommandID, reviewed.ResultID, reviewed.Outcome, reviewed.Outputs = "review-pass", "review-pass", "done", nil
	if _, err = r.Settle(t.Context(), reviewed); err != nil {
		t.Fatal(err)
	}
	state, err = r.QueryRuntime(t.Context(), b.Project, b.ID)
	if err != nil || state.Tasks[b.Tasks[0].ID] != TaskSucceeded || state.Snapshot.Units["test"].AcceptedRun != check.RunID || state.Snapshot.Units["review"].AcceptedRun != retry.RunID {
		t.Fatal("exact required result join did not preserve both accepted executions", state, err)
	}
}

func parallelRequiredResultFixture(t *testing.T) (Root, GoalBundle, ExecutionRequest, ExecutionRequest) {
	t.Helper()
	b := validBundle()
	g := &b.Tasks[0].Workflow
	g.Units[1].ID, g.Units[1].Key = "test", "test"
	review := g.Units[1]
	review.ID, review.Key = "review", "review"
	review.Meaning = "parallel candidate evidence"
	policy := *review.Policy
	policy.MaxRetries = 1
	review.Policy = &policy
	g.Units = append(g.Units, review)
	g.Requirements[0].To = "test"
	dependency := g.Requirements[0]
	dependency.To = "review"
	g.Requirements = append(g.Requirements, dependency)
	g.Required = []WorkID{"test", "review"}
	r := integrationRoot(t)
	if _, err := r.Publish(t.Context(), PublishCommand{Project: b.Project, CommandID: "parallel-publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	source := claimParallelRequiredWork(t, r, b, "candidate-source", "n-a")
	if _, err := r.Settle(t.Context(), successResult(source)); err != nil {
		t.Fatal(err)
	}
	firstReview := claimParallelRequiredWork(t, r, b, "review-first", "review")
	check := claimParallelRequiredWork(t, r, b, "test-first", "test")
	if !reflect.DeepEqual(firstReview.Inputs, check.Inputs) || firstReview.Inputs["in"].ProducerRun != source.RunID {
		t.Fatal("parallel required work did not consume the exact same accepted candidate")
	}
	return r, b, firstReview, check
}

func claimParallelRequiredWork(t *testing.T, r Root, b GoalBundle, id string, expected WorkID) ExecutionRequest {
	t.Helper()
	claimed, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: id, ReplayClass: ReplaySideEffectFree})
	if err != nil || claimed.Request == nil || claimed.Request.WorkUnit != expected {
		t.Fatal("wrong parallel work selected", claimed, err)
	}
	return *claimed.Request
}

func workflowAcceptedSourceBytes(t *testing.T, r Root, project ProjectKey, run string) []byte {
	t.Helper()
	var raw []byte
	if err := r.store.db.QueryRow(`SELECT o.result FROM flow_execution_observations o JOIN flow_work_results a ON a.project=o.project AND a.execution_id=o.run_id AND a.observation_digest=o.result_digest WHERE o.project=? AND o.run_id=?`, project, run).Scan(&raw); err != nil {
		t.Fatal("source is not an authentic accepted observation", err)
	}
	return raw
}
