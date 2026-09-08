package flow

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"
)

func seedProducer(t *testing.T, r Root, project ProjectKey) string {
	t.Helper()
	var id string
	if err := r.store.db.QueryRow(`SELECT producer_run_id FROM flow_artifacts WHERE project=? AND output_port='implementation'`, project).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func fixTriageBundle() GoalBundle {
	b := developmentSettlementBundle()
	g := &b.Tasks[0].Graph
	triage := g.Nodes[0]
	triage.ID, triage.Key = "triage", "triage"
	triage.Inputs = []Port{developmentPort("review", "review_result")}
	triage.Outputs = []Port{developmentPort("assignment", "fix_assignment"), developmentPort("gate", "gate_report")}
	for i := range g.Edges {
		if g.Edges[i].To == NodeID(DevelopmentPublish) && g.Edges[i].Input == "gate" {
			g.Edges[i].From = "triage"
		}
	}
	g.Nodes = append(g.Nodes, triage)
	g.Edges = append(g.Edges, Edge{From: NodeID(DevelopmentReview), To: "triage", Kind: Consumes, Output: "review", Input: "review"})
	return b
}

func TestFixClaimAuthenticatesAcceptedReviewAndNewRound(t *testing.T) {
	b := fixTriageBundle()
	r, c := startDevelopmentSettlement(t, b)
	ctx := context.Background()
	app := developmentApplication(t, r, c)
	for i := range app.Bindings {
		if app.Bindings[i].Input == "assignment" {
			app.Bindings[i].From = "triage"
		}
	}
	if _, err := r.SettleDevelopment(ctx, c, app); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: b.ID, CommandID: "triage"})
	if err != nil || claim.Request == nil || claim.Request.Node != "triage" {
		t.Fatal(claim, err)
	}
	var v ReviewVerdict
	if err := json.Unmarshal(c.Outputs[0].Payload, &v); err != nil {
		t.Fatal(err)
	}
	assignment, err := NewFixAssignment(v, []ConfirmedFinding{{ID: v.Findings[0].ID, Kind: "local"}}, FixLineage{Project: string(c.Project), Goal: string(b.ID), Task: string(b.Tasks[0].ID), SourceRun: c.RunID, PreviousRun: "studio-implementer", PreviousNodeRun: seedProducer(t, r, c.Project), ImplementationDigest: sha256.Sum256([]byte("implementation"))}, 2)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(assignment)
	result := successResult(*claim.Request)
	result.CommandID, result.ResultID = "triage-result", "triage-result"
	result.Outputs = []ArtifactOutput{{Port: "assignment", Type: "flow.development.fix_assignment", Version: 1, Payload: raw, Digest: sha256.Sum256(raw)}}
	gate := reviewFixturePayload("gate")
	result.Outputs = append(result.Outputs, ArtifactOutput{Port: "gate", Type: "flow.development.gate_report", Version: 1, Payload: gate, Digest: sha256.Sum256(gate)})
	if _, err := r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	fix, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: b.ID, CommandID: "fix"})
	if err != nil || fix.Request == nil {
		t.Fatal(fix, err)
	}
	got, err := r.ReadFixAssignment(ctx, *fix.Request)
	if err != nil || got.Mode != OriginalImplementerResume {
		t.Fatal(got, err)
	}
	assertFixSourceFence(t, r, c, *fix.Request)
}

func assertFixSourceFence(t *testing.T, r Root, c SettleCommand, q ExecutionRequest) {
	t.Helper()
	ctx := context.Background()
	if _, err := r.store.db.Exec(`UPDATE flow_runs SET fixed_inputs='{}' WHERE project=? AND id=?`, c.Project, c.RunID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReadFixAssignment(ctx, q); err == nil {
		t.Fatal("unrelated implementation accepted")
	}
	forged := q
	forged.RunID = c.RunID
	if _, err := r.ReadFixAssignment(ctx, forged); err == nil {
		t.Fatal("forged claim accepted")
	}
}
