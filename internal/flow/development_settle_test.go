package flow

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"
)

func developmentSettlementBundle() GoalBundle {
	b := validBundle()
	g := &b.Tasks[0].Graph
	seed := g.Nodes[0]
	seed.ID, seed.Key = "seed", "seed"
	seed.Outputs = nil
	for _, kind := range []string{"specification", "implementation", "preparation", "gate", "assignment", "target"} {
		types := map[string]string{"specification": "task_specification", "implementation": "implementation", "preparation": "preparation_result", "gate": "gate_report", "assignment": "fix_assignment", "target": "integration_target"}
		seed.Outputs = append(seed.Outputs, developmentPort(kind, types[kind]))
	}
	g.Nodes, g.Edges = []Node{seed}, nil
	g.Development = &DevelopmentGraphTemplate{Policy: DevelopmentTemplatePolicy{MaxRounds: 3}}
	for _, stage := range []DevelopmentStage{DevelopmentReview, DevelopmentPublish, DevelopmentFix, DevelopmentPrepare, DevelopmentGate} {
		g.Development.Executors = append(g.Development.Executors, DevelopmentExecutor{Stage: stage, ExecutorKey: "opaque", Policy: *seed.Policy})
	}
	for _, stage := range []DevelopmentStage{DevelopmentReview, DevelopmentPublish} {
		contract, _ := DevelopmentContract(stage)
		n := Node{ID: NodeID(stage), Key: NodeKey(stage), ExecutorKey: "opaque", Policy: seed.Policy, Inputs: contract.Inputs, Outputs: contract.Outputs}
		for _, outcome := range contract.Outcomes {
			n.Outcomes = append(n.Outcomes, string(outcome))
		}
		g.Nodes = append(g.Nodes, n)
		g.Development.Nodes = append(g.Development.Nodes, DevelopmentNodeBinding{ID: n.ID, Stage: stage, Round: 1, BranchID: "main"})
		for _, port := range n.Inputs {
			from := seed.ID
			if port.Name == "review" {
				from = NodeID(DevelopmentReview)
			}
			g.Edges = append(g.Edges, Edge{From: from, To: n.ID, Kind: Consumes, Output: port.Name, Input: port.Name})
		}
	}
	g.Edges = append(g.Edges, Edge{From: NodeID(DevelopmentReview), To: NodeID(DevelopmentPublish), Kind: OnOutcome, Outcome: "pass"})
	g.CompletionNodes = []NodeID{NodeID(DevelopmentPublish)}
	return b
}

func developmentSettlementFixture(t *testing.T) (Root, SettleCommand) {
	t.Helper()
	return startDevelopmentSettlement(t, developmentSettlementBundle())
}

func startDevelopmentSettlement(t *testing.T, b GoalBundle) (Root, SettleCommand) {
	t.Helper()
	return startReviewSettlement(t, b, "pass")
}

func startReviewSettlement(t *testing.T, b GoalBundle, gateOutcome string) (Root, SettleCommand) {
	t.Helper()
	seed := b.Tasks[0].Graph.Nodes[0]
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{Capacity: 1, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "seed"})
	if err != nil || claim.Request == nil {
		t.Fatalf("seed: %+v %v", claim, err)
	}
	c := successResult(*claim.Request)
	c.Outputs = nil
	for _, port := range seed.Outputs {
		payload := reviewFixturePayload(port.Name)
		if port.Name == "gate" {
			payload = reviewFixtureGatePayload(gateOutcome)
		}
		c.Outputs = append(c.Outputs, ArtifactOutput{Port: port.Name, Type: port.Type, Version: port.Version, Payload: payload, Digest: sha256.Sum256(payload)})
	}
	if _, err = r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	claim, err = r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "review"})
	if err != nil || claim.Request == nil || claim.Request.Node != NodeID(DevelopmentReview) {
		t.Fatalf("review: %+v %v", claim, err)
	}
	c = successResult(*claim.Request)
	c.CommandID, c.ResultID, c.Outcome = "review-result", "review-result", "changes_requested"
	port := developmentPort("review", "review_result")
	c.Outputs = []ArtifactOutput{{Port: port.Name, Type: port.Type, Version: port.Version, Payload: []byte("findings"), Digest: sha256.Sum256([]byte("findings"))}}
	setReviewFixtureVerdict(&c)
	return r, c
}

func developmentApplication(t *testing.T, r Root, c SettleCommand) DevelopmentExpansionApplication {
	t.Helper()
	p, err := r.PlanDevelopment(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	a := DevelopmentExpansionApplication{Plan: p}
	ids := make(map[DevelopmentStage]NodeID)
	for _, n := range p.AddNodes {
		ids[n.Stage] = n.ID
	}
	for _, n := range p.AddNodes {
		contract, _ := DevelopmentContract(n.Stage)
		for _, port := range contract.Inputs {
			from := NodeID("seed")
			switch port.Name {
			case "implementation":
				if n.Stage != DevelopmentFix {
					from = ids[DevelopmentFix]
				}
			case "preparation":
				from = ids[DevelopmentPrepare]
			case "gate":
				from = ids[DevelopmentGate]
			case "review":
				from = ids[DevelopmentReview]
			}
			a.Bindings = append(a.Bindings, Edge{From: from, To: n.ID, Kind: Consumes, Output: port.Name, Input: port.Name})
		}
	}
	return a
}

func TestDevelopmentSettlementAtomicRound(t *testing.T) {
	r, c := developmentSettlementFixture(t)
	ctx := context.Background()
	a := developmentApplication(t, r, c)
	receipt, err := r.SettleDevelopment(ctx, c, a)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Expansion == nil || receipt.Expansion.Identity != a.Plan.Identity {
		t.Fatalf("receipt: %+v", receipt)
	}
	b, err := r.QueryBundle(ctx, c.Project, "goal-id", 0)
	if err != nil || b.Graph.Revision != 2 || b.Tasks[0].Graph.Revision.Revision != 2 {
		t.Fatalf("bundle: %+v %v", b, err)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: b.ID, CommandID: "fix"})
	if err != nil || next.Request == nil || next.Request.Node != a.Plan.AddNodes[0].ID || len(next.Request.Inputs) != 2 {
		t.Fatalf("next: %+v %v", next, err)
	}
	var state string
	if err = r.store.db.QueryRow("SELECT state FROM flow_nodes WHERE project=? AND graph_revision=2 AND id=?", c.Project, DevelopmentPublish).Scan(&state); err != nil || state != "skipped" {
		t.Fatalf("replacement: %s %v", state, err)
	}
}
