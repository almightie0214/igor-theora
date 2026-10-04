package flow

import (
	"crypto/sha256"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestExecutionQuerySnapshotHistoryAndCursor(t *testing.T) {
	ctx := t.Context()
	r, b, first := executionQueryFixture(t)
	secretResource := `C:\private\execution\repository.git`
	work := currentFixtureWork(t, r, ExecutionRequest{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, "n-a")
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim", Resources: map[WorkID]ExecutionResources{work: {OperationKeys: []string{secretResource}}}})
	if err != nil {
		t.Fatal(err)
	}
	if ok, reserveErr := r.ReserveExecutionOperation(ctx, *claim.Request, "process-query-call", secretResource); !ok || reserveErr != nil {
		t.Fatal(ok, reserveErr)
	}
	before := queryCounts(t, r)
	next, err := r.QueryExecution(ctx, b.Project, b.ID, first.Next, 500)
	if err != nil || len(next.Runs) != 1 || next.Runs[0].Run != claim.Request.RunID || next.Revision == first.Revision {
		t.Fatalf("next: %+v %v", next, err)
	}
	assertExecutionReservation(t, next)

	assertExecutionCursor(t, r, b, first.Next, next)
	assertExecutionProjectionSafe(t, next, "ClaimToken", secretResource)
	if before != queryCounts(t, r) {
		t.Fatal("projection mutated lifecycle")
	}
}

func TestExecutionQueryBriefingPreservesStopAndOwnerReferences(t *testing.T) {
	ctx := t.Context()
	r, b, _ := executionQueryFixture(t)
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "briefing-claim"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	stop := &WorkStop{
		Reason:          "input unavailable",
		Completed:       []string{"inspected current source"},
		Remaining:       []string{"apply the verified change"},
		Evidence:        []string{"source:input"},
		ResumeCondition: "input receipt changes",
		NextAction:      "supply the missing input",
	}
	result := successResult(*claim.Request)
	result.CommandID, result.ResultID = "briefing-stop", "briefing-stop"
	result.Class, result.Reason, result.Outcome = "parked", "work_blocked", ""
	result.Outputs, result.Checkpoint, result.RemainingWork, result.Stop = nil, []byte("private checkpoint"), "apply the verified change", stop
	if _, err = r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}

	page, err := r.QueryExecution(ctx, b.Project, b.ID, 0, 100)
	if err != nil || len(page.Runs) != 1 {
		t.Fatal(page, err)
	}
	assertRunBriefingEvidence(t, page.Runs[0], result, stop)
	assertTaskStopBriefing(t, page, page.Runs[0].Task, result.RunID, stop)
	if page.ObservedAt.IsZero() {
		t.Fatal("owner observation time missing")
	}
}

func assertRunBriefingEvidence(t *testing.T, run RunHistory, result SettleCommand, stop *WorkStop) {
	t.Helper()
	if run.Stop == nil || run.Stop.NextAction != stop.NextAction || run.RemainingWork != result.RemainingWork {
		t.Fatal("stop evidence missing", run)
	}
	if run.Checkpoint == nil || run.Checkpoint.Digest != sha256.Sum256(result.Checkpoint) || run.Checkpoint.Available {
		t.Fatal("checkpoint reference missing or exposed", run.Checkpoint)
	}
}

func assertTaskStopBriefing(t *testing.T, page ExecutionQuery, task TaskID, run string, stop *WorkStop) {
	t.Helper()
	brief := page.Tasks[task]
	if brief.CurrentRun != run || len(brief.RunInterruptions[run]) == 0 {
		t.Fatal("task interruption missing", brief)
	}
	var interruption ExecutionInterruption
	for _, candidate := range brief.RunInterruptions[run] {
		if candidate.Cause == "work_blocked" {
			interruption = candidate
		}
	}
	if interruption.Cause != "work_blocked" || interruption.Owner != "unassigned" || interruption.Wake.Kind != "owner_evidence_changed" || !interruption.InvestigationRequired {
		t.Fatal("unverified stop became recovery authority", interruption)
	}
	if interruption.Reported == nil || interruption.Reported.NextAction != stop.NextAction {
		t.Fatal("worker-reported next action lost", interruption)
	}
	if interruption.Wake.Condition == stop.ResumeCondition {
		t.Fatal("worker resume text became owner wake authority", interruption)
	}
}

func TestExecutionInterruptionKindsStayDistinct(t *testing.T) {
	retry := flowInterruption("invoke", "retry_wait", time.Minute)
	investigate := flowInterruption("invoke", "unclassified_owner_failure", 0)
	decision := flowInterruption("admission", "execution_scope_required", 0)
	if retry.Wake.Kind != "scheduled_retry" || !retry.Wake.Automatic || retry.InvestigationRequired {
		t.Fatal("scheduled retry lost", retry)
	}
	if !investigate.InvestigationRequired || investigate.Wake.Automatic || investigate.Owner != "flow" {
		t.Fatal("investigation state lost", investigate)
	}
	if decision.Owner != "operator" || decision.Wake.Kind != "scope_changed" || decision.Wake.Automatic || decision.InvestigationRequired {
		t.Fatal("user decision state lost", decision)
	}
}

func TestExecutionOwnerStopsRequireTaskIntentAndPreserveUnknown(t *testing.T) {
	for _, cause := range []string{"cancelled", "gate_approval", "gate_not_started", "structural_gate_operational_failure"} {
		value := flowInterruption(string(DevelopmentGate), cause, 0)
		if value.Owner != "operator" || value.NextAction != "request_task_execution" || value.Wake.Automatic || value.Surface != "run" {
			t.Fatal("owner stop became automatic restart permission", cause, value)
		}
	}
	unknown := flowInterruption(string(DevelopmentGate), "effect_unknown", 0)
	if unknown.Owner != "studio_effect_owner" || unknown.NextAction != "confirm_exact_effect_receipt" || unknown.Wake.Automatic {
		t.Fatal("unknown effect stopped requiring physical evidence", unknown)
	}
	brief := TaskExecutionBriefing{CurrentRuns: []string{"source"}, RunInterruptions: make(map[string][]ExecutionInterruption)}
	run := RunHistory{Task: "task", Run: "source", Stage: string(DevelopmentGate), Result: &RunResultObservation{Class: "effect_unknown", EffectState: "unknown", Reason: "cancelled"}}
	projectRunInterruptions(&brief, "task", []RunHistory{run})
	values := brief.RunInterruptions["source"]
	if len(values) != 2 || values[0].NextAction != "request_task_execution" || values[1].NextAction != "confirm_exact_effect_receipt" {
		t.Fatal("cancellation or original unknown protection disappeared", values)
	}
	violation := flowInterruption(string(DevelopmentGate), "gate_repair_required", 0)
	if violation.NextAction != "review_gate_findings" || violation.Wake.Automatic {
		t.Fatal("semantic violation treated as operational retry", violation)
	}
}

func TestExecutionBriefingKeepsCausalFailedAndRunlessEvidence(t *testing.T) {
	bundle := validBundle()
	task := bundle.Tasks[0]
	runtime := RuntimeQuery{
		Snapshot: DecisionSnapshot{Bundle: bundle, Units: map[WorkID]WorkSnapshot{"n-a": {State: WorkFailed}, "n-b": {State: WorkSkipped}}},
		Tasks:    map[TaskID]TaskState{task.ID: TaskFailed},
		Units:    map[WorkID]WorkRuntimeEvidence{"n-a": {LatestRun: "failed-run", Reasons: []DecisionReason{{Code: "failed"}}}, "n-b": {LatestRun: "old-completion"}},
		Frontier: FrontierDecision{Units: map[WorkID]WorkDecision{"n-a": {Reasons: []DecisionReason{{Code: "failed"}}}}},
	}
	failed := taskExecutionBriefing(runtime, task, nil, nil, ExecutionScopeReceipt{}, ExecutionControlReceipt{})
	if failed.CurrentRun != "failed-run" || len(failed.RunInterruptions["failed-run"]) == 0 {
		t.Fatal("non-completion failure lost", failed)
	}
	runtime.Tasks[task.ID] = TaskPending
	runtime.Snapshot.Units["n-a"] = WorkSnapshot{State: WorkPending}
	runtime.Units["n-a"] = WorkRuntimeEvidence{}
	runtime.Frontier.Units["n-a"] = WorkDecision{Reasons: []DecisionReason{{Code: "waiting_dependency"}}}
	waiting := taskExecutionBriefing(runtime, task, nil, nil, ExecutionScopeReceipt{}, ExecutionControlReceipt{})
	if len(waiting.Interruptions) == 0 || waiting.Interruptions[0].Cause != "waiting_dependency" {
		t.Fatal("runless wait lost", waiting)
	}
}

func TestExecutionBriefingPrefersLatestSuspendedRunOverStructuralPark(t *testing.T) {
	task := Task{ID: "task", Workflow: WorkflowSpecification{Units: []WorkUnit{
		{ID: "implement", Key: "implement"},
		{ID: "fix", Key: "fix"},
		{ID: "publish", Key: "publish_integration"},
	}}}
	runtime := RuntimeQuery{
		Snapshot: DecisionSnapshot{Bundle: GoalBundle{Tasks: []Task{task}}, Units: map[WorkID]WorkSnapshot{
			"implement": {State: WorkPending}, "fix": {State: WorkPending}, "publish": {State: WorkParked},
		}},
		Tasks: map[TaskID]TaskState{task.ID: TaskActive},
		Units: map[WorkID]WorkRuntimeEvidence{
			"implement": {LatestRun: "source-a", Reasons: []DecisionReason{{Code: "resumed"}}},
			"fix":       {LatestRun: "source-b", Reasons: []DecisionReason{{Code: "resumed"}}},
			"publish":   {Reasons: []DecisionReason{{Code: ""}}},
		},
		Frontier: FrontierDecision{Units: map[WorkID]WorkDecision{
			"implement": {State: WorkPending},
			"fix":       {State: WorkPending},
			"publish":   {State: WorkParked, Reasons: []DecisionReason{{Code: "parked"}}},
		}},
	}
	runs := []RunHistory{
		{Task: task.ID, Run: "source-a", Stage: "implement", State: "suspended", Result: &RunResultObservation{Class: "parked", EffectState: "settled", Reason: "runtime_source_missing"}},
		{Task: task.ID, Run: "source-b", Stage: "fix", State: "suspended", Result: &RunResultObservation{Class: "parked", EffectState: "settled", Reason: "runtime_state_conflict"}},
	}
	brief := taskExecutionBriefing(runtime, task, runs, nil, ExecutionScopeReceipt{Revision: 1, Members: []ScopeTaskRef{{Task: task.ID}}}, ExecutionControlReceipt{})
	if brief.CurrentRun != "source-b" || !slices.Equal(brief.CurrentRuns, []string{"source-a", "source-b"}) {
		t.Fatal("latest suspended Run was not selected", brief)
	}
	if len(brief.Interruptions) != 0 {
		t.Fatal("structural parked leaf became a Task problem", brief.Interruptions)
	}
	values := brief.RunInterruptions["source-a"]
	if len(values) != 1 || values[0].Cause != "runtime_source_missing" || values[0].Title != "실행 준비 근거 누락" || values[0].Wake.Automatic {
		t.Fatal("runtime source failure was not explained", values)
	}
}

func TestExecutionEvidenceReferenceProvidesBoundedReadableInput(t *testing.T) {
	raw, err := json.Marshal(strings.Repeat("한글 exact input ", 200))
	if err != nil {
		t.Fatal(err)
	}
	reference := executionArtifactReference("input:specification", ClaimArtifact{Binding: ArtifactBinding{ID: "spec", ProducerRun: "source", Type: "flow.development.task_specification"}, Digest: sha256.Sum256(raw), Payload: raw})
	if reference.Reference != "flow-run:source/artifact:spec" || reference.Excerpt == "" || len(reference.Excerpt) > 1203 || !utf8.ValidString(reference.Excerpt) {
		t.Fatal(reference)
	}
	if reference.Available {
		t.Fatal("private raw input advertised as public")
	}
	private := executionArtifactReference("input:private", ClaimArtifact{Binding: ArtifactBinding{ID: "private", ProducerRun: "source", Type: "private.value"}, Payload: []byte("secret")})
	if !strings.Contains(private.Excerpt, "source redaction") || private.Available {
		t.Fatal("tool-less redaction fact missing", private)
	}
}

func TestExecutionBriefingScopeAndStopBounds(t *testing.T) {
	bundle := validBundle()
	task := bundle.Tasks[0]
	runtime := RuntimeQuery{Snapshot: DecisionSnapshot{Bundle: bundle, Units: make(map[WorkID]WorkSnapshot)}, Tasks: map[TaskID]TaskState{task.ID: TaskPending}, Units: make(map[WorkID]WorkRuntimeEvidence), Frontier: FrontierDecision{Units: make(map[WorkID]WorkDecision)}}
	for _, node := range task.Workflow.Units {
		runtime.Snapshot.Units[node.ID] = WorkSnapshot{State: WorkPending}
		runtime.Units[node.ID] = WorkRuntimeEvidence{}
		runtime.Frontier.Units[node.ID] = WorkDecision{Task: task.ID, WorkUnit: node.ID, State: WorkPending}
	}
	brief := executionTaskBriefings(runtime, nil, nil, ExecutionScopeReceipt{Revision: 1}, ExecutionControlReceipt{})[task.ID]
	if len(brief.Interruptions) != 1 || brief.Interruptions[0].Cause != "execution_scope_excluded" {
		t.Fatal("scope exclusion missing", brief)
	}
	stop := &WorkStop{Reason: strings.Repeat("r", 800), ResumeCondition: "condition", NextAction: "action", Completed: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}, Remaining: []string{"remaining"}, Evidence: []string{"evidence"}}
	public := publicWorkStop(stop)
	if len(public.Reason) > 403 || len(public.Completed) != 9 || public.Completed[8] != "…" {
		t.Fatal("work stop was not bounded", public)
	}
}

func TestNodeRetryObservationKeepsPerRunDelay(t *testing.T) {
	now := time.Unix(100, 0)
	rt := runtimeState{policy: RuntimePolicy{Now: func() time.Time { return now }}, retries: map[string]time.Time{"early": now.Add(time.Minute), "late": now.Add(3 * time.Minute)}}
	query := RuntimeQuery{Snapshot: DecisionSnapshot{Units: map[WorkID]WorkSnapshot{"a": {State: WorkPending, RetryNotBefore: time.Nanosecond, retryRun: "early"}, "b": {State: WorkPending, RetryNotBefore: time.Nanosecond, retryRun: "late"}}}, Units: map[WorkID]WorkRuntimeEvidence{"a": {}, "b": {}}}
	rt.observeWorkRetryAfter(&query)
	if query.Units["a"].RetryAfter != time.Minute || query.Units["b"].RetryAfter != 3*time.Minute {
		t.Fatal(query.Units)
	}
}

func executionQueryFixture(t *testing.T) (Root, GoalBundle, ExecutionQuery) {
	t.Helper()
	ctx := t.Context()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	first, err := r.QueryExecution(ctx, b.Project, b.ID, 0, 1)
	if err != nil || len(first.Events) != 1 || len(first.Runs) != 0 {
		t.Fatalf("first: %+v %v", first, err)
	}
	return r, b, first
}

func assertExecutionProjectionSafe(t *testing.T, next ExecutionQuery, claimToken, secretResource string) {
	t.Helper()
	raw, _ := json.Marshal(next)
	if strings.Contains(string(raw), claimToken) || strings.Contains(string(raw), secretResource) || len(next.Runs[0].Operations) != 1 {
		t.Fatal("claim authority exposed")
	}
}

func assertExecutionReservation(t *testing.T, next ExecutionQuery) {
	t.Helper()
	if next.Runs[0].SlotState != "active" {
		t.Fatal("lost reservation", next)
	}
}

func assertExecutionCursor(t *testing.T, r Root, b GoalBundle, after int64, next ExecutionQuery) {
	t.Helper()
	ctx := t.Context()
	replay, err := r.QueryExecution(ctx, b.Project, b.ID, after, 500)
	if err != nil || replay.Next != next.Next || replay.Revision != next.Revision {
		t.Fatalf("unstable replay: %+v %v", replay, err)
	}
	caught, err := r.QueryExecution(ctx, b.Project, b.ID, next.Next, 500)
	if err != nil || len(caught.Events) != 0 || caught.Revision != next.Revision {
		t.Fatal("acknowledged event replay", caught, err)
	}
	reset, err := r.QueryExecution(ctx, b.Project, b.ID, next.HighWater+100, 500)
	if err != nil || !reset.Reset || len(reset.Events) == 0 {
		t.Fatal("future cursor", reset, err)
	}
	if _, err := r.QueryExecution(ctx, "other", b.ID, 0, 10); err == nil {
		t.Fatal("cross Project query succeeded")
	}
}
