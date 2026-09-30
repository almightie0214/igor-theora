package flow

import (
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"
)

func expansionFixture(t *testing.T) DevelopmentExpansionRequest {
	t.Helper()
	result := developmentResult(t, DevelopmentReview, DevelopmentChangesRequested)
	result.Project, result.RunID, result.ResultID = "project", "run", "result"
	result.CommandID, result.ClaimToken, result.Epoch = "command", "claim", 1
	return DevelopmentExpansionRequest{
		Workflow: DevelopmentExpansionSnapshot{
			ReviewTriage: &DevelopmentTriagePolicy{ExecutorKey: "triage"},
			WorkflowRun:  "graph",
			Units: []DevelopmentExpansionWork{
				{ID: "review", Stage: DevelopmentReview, Round: 1, BranchID: "branch", State: WorkRunning, RunID: "run"},
				{ID: "publish", Stage: DevelopmentPublish, Round: 1, BranchID: "branch", State: WorkParked, EffectState: "settled"},
			},
			Requirements: []WorkDependency{{From: "review", To: "publish", Kind: OnOutcome, Outcome: "pass"}},
			Required:     []WorkID{"publish"},
		},
		Source: "review", Result: result,
	}
}

func TestDevelopmentExpansionDeterministicRound(t *testing.T) {
	request := expansionFixture(t)
	before := canonicalJSON(request)
	plan, err := planAcceptedDevelopmentCorrection(request)
	if err != nil {
		t.Fatal(err)
	}
	request.Result.CommandID = "redelivery"
	again, err := planAcceptedDevelopmentCorrection(request)
	if err != nil || !reflect.DeepEqual(plan, again) {
		t.Fatalf("redelivery changed plan: %+v %v", again, err)
	}
	request.Result.CommandID = "command"
	if !reflect.DeepEqual(before, canonicalJSON(request)) {
		t.Fatal("mutated input")
	}
	assertDevelopmentRepairRound(t, plan)
	if plan.ResultDigest != commandDigest("result", canonicalResult(request.Result)) {
		t.Fatal("wrong result digest")
	}
	if plan.WorkflowRun != request.Workflow.WorkflowRun || plan.Source != request.Source {
		t.Fatal("missing immutable work boundary")
	}
	// Returned slices do not alias the request, and replanning observes no global state.
	plan.Required[0] = "mutated"
	third, err := planAcceptedDevelopmentCorrection(request)
	if err != nil || !reflect.DeepEqual(third, again) {
		t.Fatal("shared plan storage")
	}
}

func assertDevelopmentRepairRound(t *testing.T, plan DevelopmentExpansionPlan) {
	t.Helper()
	stages := []DevelopmentStage{DevelopmentFix, DevelopmentFinalize, DevelopmentPrepare, DevelopmentGate, DevelopmentReview, DevelopmentPublish}
	if len(plan.AddUnits) != len(stages) || len(plan.AddEdges) != len(stages) {
		t.Fatalf("round: %+v", plan)
	}
	for i, n := range plan.AddUnits {
		if n.Stage != stages[i] || n.Round != 2 || n.BranchID != "branch" {
			t.Fatalf("node: %+v", n)
		}
	}
	if plan.AddUnits[5].State != WorkParked || plan.TaskState == TaskSucceeded {
		t.Fatal("publish activated")
	}
	if !reflect.DeepEqual(plan.ReplaceUnits, []WorkID{"publish"}) || plan.ReplaceReason != "template_replaced" {
		t.Fatalf("replacement: %+v", plan)
	}
	if !reflect.DeepEqual(plan.Required, []WorkID{plan.AddUnits[5].ID}) {
		t.Fatal("wrong completion leaf")
	}
}

func TestDevelopmentExpansionRejectsUnsafeReplacement(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*DevelopmentExpansionRequest)
	}{
		{"running", func(r *DevelopmentExpansionRequest) { r.Workflow.Units[1].State = WorkRunning }},
		{"unknown effect", func(r *DevelopmentExpansionRequest) { r.Workflow.Units[1].EffectState = "unknown" }},
		{"missing effect", func(r *DevelopmentExpansionRequest) { r.Workflow.Units[1].EffectState = "" }},
		{"foreign owner", func(r *DevelopmentExpansionRequest) { r.Workflow.Units[1].BranchID = "foreign" }},
		{"terminal history", func(r *DevelopmentExpansionRequest) { r.Workflow.Units[1].State = WorkSucceeded }},
		{"wrong run", func(r *DevelopmentExpansionRequest) { r.Result.RunID = "other" }},
		{"wrong output", func(r *DevelopmentExpansionRequest) { r.Result.Outputs[0].Type = "other" }},
		{"wrong digest", func(r *DevelopmentExpansionRequest) { r.Result.Outputs[0].Digest = [32]byte{} }},
		{"operational failure", func(r *DevelopmentExpansionRequest) { r.Result.Class = "retryable_failure" }},
		{"source effect unknown", func(r *DevelopmentExpansionRequest) { r.Result.EffectState = "unknown" }},
		{"missing branch identity", func(r *DevelopmentExpansionRequest) { r.Workflow.Units[0].BranchID = "" }},
		{"zero round", func(r *DevelopmentExpansionRequest) { r.Workflow.Units[0].Round = 0 }},
		{"invalid identity", func(r *DevelopmentExpansionRequest) { r.Workflow.WorkflowRun = string([]byte{0xff}) }},
		{"missing workflow identity", func(r *DevelopmentExpansionRequest) { r.Workflow.WorkflowRun = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := expansionFixture(t)
			tc.mutate(&r)
			plan, err := planAcceptedDevelopmentCorrection(r)
			if err == nil || !reflect.DeepEqual(plan, DevelopmentExpansionPlan{}) {
				t.Fatalf("unsafe partial plan: %+v %v", plan, err)
			}
		})
	}
}

func TestDevelopmentExpansionRejectsCycle(t *testing.T) {
	r := expansionFixture(t)
	r.Workflow.Requirements = append(r.Workflow.Requirements, WorkDependency{From: "publish", To: "review", Kind: RequiresSuccess})
	_, err := planAcceptedDevelopmentCorrection(r)
	var validation *ValidationError
	if !errors.As(err, &validation) || validation.Code != CycleDetected {
		t.Fatalf("cycle: %v", err)
	}
}

func TestDevelopmentExpansionParkEvidence(t *testing.T) {
	cases := []struct {
		stage   DevelopmentStage
		outcome DevelopmentOutcome
		reason  string
	}{
		{DevelopmentPrepare, DevelopmentConflict, "integration_conflict"},
		{DevelopmentReview, DevelopmentReviewPassed, "integration_readiness_required"},
	}
	for _, tc := range cases {
		t.Run(string(tc.outcome), func(t *testing.T) {
			r := expansionFixture(t)
			r.Workflow.Units[0].Stage = tc.stage
			result := developmentResult(t, tc.stage, tc.outcome)
			r.Result.Outcome, r.Result.Outputs = result.Outcome, result.Outputs
			r.Workflow.Requirements[0].Kind, r.Workflow.Requirements[0].Outcome = RequiresSuccess, ""
			r.Result.Checkpoint = []byte("checkpoint")
			p, err := PlanDevelopmentExpansion(r)
			if err != nil {
				t.Fatal(err)
			}
			if p.ParkReason != tc.reason || p.TaskState != TaskParked || len(p.AddUnits) != 0 || len(p.ReplaceUnits) != 0 {
				t.Fatalf("park: %+v", p)
			}
			if p.ResultDigest == [32]byte{} || p.Source != r.Source || !reflect.DeepEqual(p.Required, r.Workflow.Required) {
				t.Fatal("lost evidence/completion")
			}
		})
	}
}

func TestDevelopmentExpansionAcceptsPositiveRoundWithoutCeiling(t *testing.T) {
	r := expansionFixture(t)
	for i := range r.Workflow.Units {
		r.Workflow.Units[i].Round = 16
	}
	p, err := planAcceptedDevelopmentCorrection(r)
	if err != nil || len(p.AddUnits) == 0 || p.AddUnits[0].Round != 17 {
		t.Fatalf("round 16 correction: %+v %v", p, err)
	}
}

func TestDevelopmentExpansionGateAndSiblingIsolation(t *testing.T) {
	r := expansionFixture(t)
	r.Workflow.Units[0].Stage = DevelopmentGate
	r.Workflow.Requirements[0].Outcome = string(DevelopmentGatePassed)
	result := developmentResult(t, DevelopmentGate, DevelopmentGateViolation)
	r.Result.Outcome, r.Result.Outputs = result.Outcome, result.Outputs
	r.Workflow.Units = append(r.Workflow.Units, DevelopmentExpansionWork{ID: "sibling", Stage: DevelopmentPublish, Round: 1, BranchID: "branch", State: WorkRunning, EffectState: "unknown"})
	r.Workflow.Required = append(r.Workflow.Required, "sibling")
	p, err := planAcceptedDevelopmentCorrection(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.ReplaceUnits) != 1 || len(p.Required) != 2 {
		t.Fatalf("sibling changed: %+v", p)
	}
	// Set-like input ordering must not affect the plan or its snapshot digest.
	r.Workflow.Units[0], r.Workflow.Units[2] = r.Workflow.Units[2], r.Workflow.Units[0]
	r.Workflow.Required[0], r.Workflow.Required[1] = r.Workflow.Required[1], r.Workflow.Required[0]
	again, err := planAcceptedDevelopmentCorrection(r)
	if err != nil || !reflect.DeepEqual(p, again) {
		t.Fatalf("order-dependent: %v", err)
	}
	r.Workflow.Requirements = append(r.Workflow.Requirements, WorkDependency{From: "sibling", To: "publish", Kind: RequiresSuccess})
	r.Workflow.Required = []WorkID{"publish"}
	if _, err := planAcceptedDevelopmentCorrection(r); err == nil {
		t.Fatal("replaced shared AND branch")
	}
}

func TestDevelopmentExpansionFullGateBranch(t *testing.T) {
	r := expansionFixture(t)
	r.Workflow.Units[0].Stage = DevelopmentGate
	r.Workflow.Units = append(r.Workflow.Units, DevelopmentExpansionWork{ID: "pending-review", Stage: DevelopmentReview, Round: 1, BranchID: "branch", State: WorkPending, EffectState: "settled"})
	r.Workflow.Requirements = []WorkDependency{
		{From: "review", To: "pending-review", Kind: OnOutcome, Outcome: string(DevelopmentGatePassed)},
		{From: "pending-review", To: "publish", Kind: OnOutcome, Outcome: string(DevelopmentReviewPassed)},
	}
	result := developmentResult(t, DevelopmentGate, DevelopmentGateViolation)
	r.Result.Outcome, r.Result.Outputs = result.Outcome, result.Outputs
	p, err := planAcceptedDevelopmentCorrection(r)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.ReplaceUnits, []WorkID{"pending-review", "publish"}) {
		t.Fatalf("incomplete closure: %+v", p)
	}
	want := []DevelopmentOutcome{DevelopmentGateViolation, DevelopmentSubmitted, DevelopmentFinalized, DevelopmentClean, DevelopmentGatePassed, DevelopmentReviewPassed}
	for i, e := range p.AddEdges {
		if e.Kind != OnOutcome || e.Outcome != string(want[i]) {
			t.Fatalf("wrong AND control: %+v", e)
		}
	}
}

func TestDevelopmentExpansionMultipleRoundsPreserveHistory(t *testing.T) {
	r := expansionFixture(t)
	p, err := planAcceptedDevelopmentCorrection(r)
	if err != nil {
		t.Fatal(err)
	}
	r.Workflow.Units[0].State, r.Workflow.Units[0].ResultDigest = WorkSucceeded, p.ResultDigest
	r.Workflow.Units[1].State = WorkSkipped
	r.Workflow.Units = append(r.Workflow.Units, p.AddUnits...)
	r.Workflow.Requirements = append(r.Workflow.Requirements, p.AddEdges...)
	r.Workflow.Required = p.Required
	r.Source = p.AddUnits[4].ID
	r.Result.RunID, r.Result.ResultID = "round-two-run", "round-two-result"
	for i := 2; i < 6; i++ {
		r.Workflow.Units[i].State = WorkSucceeded
	}
	r.Workflow.Units[6].State, r.Workflow.Units[6].RunID = WorkRunning, r.Result.RunID
	before := canonicalJSON(r)
	next, err := planAcceptedDevelopmentCorrection(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(next.ReplaceUnits) != 1 || next.ReplaceUnits[0] != p.AddUnits[5].ID || next.AddUnits[0].Round != 3 {
		t.Fatalf("wrong next round: %+v", next)
	}
	if !reflect.DeepEqual(before, canonicalJSON(r)) {
		t.Fatal("terminal history changed")
	}
}

func TestDevelopmentExpansionRejectsTopologyAndIDCollisions(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*DevelopmentExpansionRequest)
	}{
		{"dangling edge", func(r *DevelopmentExpansionRequest) { r.Workflow.Requirements[0].To = "absent" }},
		{"duplicate edge", func(r *DevelopmentExpansionRequest) {
			r.Workflow.Requirements = append(r.Workflow.Requirements, r.Workflow.Requirements[0])
		}},
		{"missing completion", func(r *DevelopmentExpansionRequest) { r.Workflow.Required = nil }},
		{"nonleaf completion", func(r *DevelopmentExpansionRequest) { r.Workflow.Required = []WorkID{"review"} }},
		{"duplicate node", func(r *DevelopmentExpansionRequest) { r.Workflow.Units = append(r.Workflow.Units, r.Workflow.Units[0]) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := expansionFixture(t)
			tc.mutate(&r)
			if _, err := planAcceptedDevelopmentCorrection(r); err == nil {
				t.Fatal("invalid topology accepted")
			}
		})
	}
	r := expansionFixture(t)
	p, err := planAcceptedDevelopmentCorrection(r)
	if err != nil {
		t.Fatal(err)
	}
	collision := p.AddUnits[0]
	collision.State = WorkSkipped
	r.Workflow.Units = append(r.Workflow.Units, collision)
	if _, err := planAcceptedDevelopmentCorrection(r); err == nil {
		t.Fatal("overwrote installed node identity")
	}
}

func TestDevelopmentExpansionBranchIdentityIsNotContractVersion(t *testing.T) {
	r := expansionFixture(t)
	original, err := planAcceptedDevelopmentCorrection(r)
	if err != nil {
		t.Fatal(err)
	}
	for i := range r.Workflow.Units {
		r.Workflow.Units[i].BranchID = "another-task-branch"
	}
	p, err := planAcceptedDevelopmentCorrection(r)
	if err != nil {
		t.Fatal(err)
	}
	if p.Identity == original.Identity {
		t.Fatal("branch identity absent from expansion identity")
	}
	for _, n := range p.AddUnits {
		if n.BranchID != "another-task-branch" {
			t.Fatalf("lost branch ownership: %+v", n)
		}
	}
}

func TestDevelopmentExpansionIdentityAndAcceptedSource(t *testing.T) {
	r := expansionFixture(t)
	p, err := planAcceptedDevelopmentCorrection(r)
	if err != nil {
		t.Fatal(err)
	}
	r.Workflow.Units[0].State = WorkSucceeded
	r.Workflow.Units[0].ResultDigest = p.ResultDigest
	again, err := planAcceptedDevelopmentCorrection(r)
	if err != nil || p.Identity != again.Identity || !reflect.DeepEqual(p.AddUnits, again.AddUnits) {
		t.Fatalf("CAS replan changed identity: %v", err)
	}
	r.Workflow.Units[0].ResultDigest = [32]byte{}
	if _, err := planAcceptedDevelopmentCorrection(r); err == nil {
		t.Fatal("accepted different sealed result")
	}
	r = expansionFixture(t)
	r.Result.Outputs[0].Payload = []byte("new findings")
	r.Result.Outputs[0].Digest = sha256.Sum256(r.Result.Outputs[0].Payload)
	changed, err := planAcceptedDevelopmentCorrection(r)
	if err != nil || changed.Identity == p.Identity {
		t.Fatal("different evidence reused identity")
	}
}
