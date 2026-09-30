package flow

import (
	"reflect"
	"testing"
)

func repairFixFixture(t *testing.T) DevelopmentExpansionRequest {
	t.Helper()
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
	r.Source = p.AddUnits[0].ID
	result := developmentResult(t, DevelopmentFix, DevelopmentSubmitted)
	r.Result.Outcome, r.Result.Outputs = result.Outcome, result.Outputs
	r.Result.RunID, r.Result.ResultID = "fix-run", "fix-result"
	r.Workflow.Units[2].State, r.Workflow.Units[2].RunID = WorkRunning, r.Result.RunID
	return r
}

func TestDevelopmentExpansionFixedContinuesInstalledRound(t *testing.T) {
	r := repairFixFixture(t)
	before := canonicalJSON(r)
	p, err := PlanDevelopmentExpansion(r)
	if err != nil {
		t.Fatal(err)
	}
	if p.TaskState != TaskActive || p.ParkReason != "" {
		t.Fatalf("installed Fix successor parked: %+v", p)
	}
	if len(p.AddUnits) != 0 || len(p.AddEdges) != 0 || len(p.ReplaceUnits) != 0 {
		t.Fatalf("duplicate round: %+v", p)
	}
	if !reflect.DeepEqual(p.Required, r.Workflow.Required) || !reflect.DeepEqual(before, canonicalJSON(r)) {
		t.Fatal("changed completion/history")
	}
	decision, err := DecideDevelopmentResult(DevelopmentFix, r.Result)
	if err != nil || decision.Next != DevelopmentFinalize || decision.TaskState != TaskActive {
		t.Fatalf("stage boundary opened: %+v %v", decision, err)
	}
}

func TestDevelopmentExpansionFixedWithoutValidSuccessorStaysParked(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*DevelopmentExpansionRequest)
	}{
		{"no matching edge", func(r *DevelopmentExpansionRequest) {
			r.Workflow.Requirements[2].Kind, r.Workflow.Requirements[2].Outcome = OrdersAfter, ""
		}},
		{"wrong stage", func(r *DevelopmentExpansionRequest) {
			r.Workflow.Units[3].Stage = DevelopmentImplement
			r.Workflow.Requirements[3].Outcome = string(DevelopmentSubmitted)
		}},
		{"wrong round", func(r *DevelopmentExpansionRequest) { r.Workflow.Units[3].Round++ }},
		{"foreign branch", func(r *DevelopmentExpansionRequest) { r.Workflow.Units[3].BranchID = "foreign" }},
		{"running successor", func(r *DevelopmentExpansionRequest) { r.Workflow.Units[3].State = WorkRunning }},
		{"parked successor", func(r *DevelopmentExpansionRequest) { r.Workflow.Units[3].State = WorkParked }},
		{"unknown effect", func(r *DevelopmentExpansionRequest) { r.Workflow.Units[3].EffectState = "unknown" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := repairFixFixture(t)
			tc.mutate(&r)
			p, err := PlanDevelopmentExpansion(r)
			if err != nil {
				t.Fatal(err)
			}
			if p.TaskState != TaskParked || p.ParkReason != "expansion_unavailable" {
				t.Fatalf("invalid successor activated: %+v", p)
			}
		})
	}
}
