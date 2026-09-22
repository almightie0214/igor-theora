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
	r.Graph.Nodes[0].State, r.Graph.Nodes[0].ResultDigest = NodeSucceeded, p.ResultDigest
	r.Graph.Nodes[1].State = NodeSkipped
	r.Graph.Nodes = append(r.Graph.Nodes, p.AddNodes...)
	r.Graph.Edges = append(r.Graph.Edges, p.AddEdges...)
	r.Graph.CompletionNodes = p.CompletionNodes
	r.Graph.Revision.Revision = p.NextRevision
	r.Source = p.AddNodes[0].ID
	result := developmentResult(t, DevelopmentFix, DevelopmentSubmitted)
	r.Result.Outcome, r.Result.Outputs = result.Outcome, result.Outputs
	r.Result.RunID, r.Result.ResultID = "fix-run", "fix-result"
	r.Graph.Nodes[2].State, r.Graph.Nodes[2].RunID = NodeRunning, r.Result.RunID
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
	if len(p.AddNodes) != 0 || len(p.AddEdges) != 0 || len(p.ReplaceNodes) != 0 {
		t.Fatalf("duplicate round: %+v", p)
	}
	if !reflect.DeepEqual(p.CompletionNodes, r.Graph.CompletionNodes) || !reflect.DeepEqual(before, canonicalJSON(r)) {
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
			r.Graph.Edges[2].Kind, r.Graph.Edges[2].Outcome = OrdersAfter, ""
		}},
		{"wrong stage", func(r *DevelopmentExpansionRequest) {
			r.Graph.Nodes[3].Stage = DevelopmentImplement
			r.Graph.Edges[3].Outcome = string(DevelopmentSubmitted)
		}},
		{"wrong round", func(r *DevelopmentExpansionRequest) { r.Graph.Nodes[3].Round++ }},
		{"foreign branch", func(r *DevelopmentExpansionRequest) { r.Graph.Nodes[3].BranchID = "foreign" }},
		{"running successor", func(r *DevelopmentExpansionRequest) { r.Graph.Nodes[3].State = NodeRunning }},
		{"parked successor", func(r *DevelopmentExpansionRequest) { r.Graph.Nodes[3].State = NodeParked }},
		{"unknown effect", func(r *DevelopmentExpansionRequest) { r.Graph.Nodes[3].EffectState = "unknown" }},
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
