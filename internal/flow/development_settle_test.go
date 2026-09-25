package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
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
	g.Development = &DevelopmentGraphTemplate{ReviewTriage: &DevelopmentTriagePolicy{ExecutorKey: "operator-triage", Policy: *seed.Policy}}
	for _, stage := range []DevelopmentStage{DevelopmentReview, DevelopmentPublish, DevelopmentFix, DevelopmentFinalize, DevelopmentPrepare, DevelopmentGate} {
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
	addFixtureIntegrationStages(g)
	return b
}

func developmentSettlementFixture(t *testing.T) (Root, SettleCommand) {
	t.Helper()
	r, review := startDevelopmentSettlement(t, developmentSettlementBundle())
	_, result := prepareCorrectionAssignment(t, r, review)
	return r, result
}

func prepareCorrectionAssignment(t *testing.T, r Root, source SettleCommand) (SettleReceipt, SettleCommand) {
	t.Helper()
	receipt, err := r.SettleDevelopmentResult(t.Context(), source, "")
	if err != nil || receipt.Expansion == nil || receipt.Expansion.Triage == "" {
		t.Fatal("review triage settlement", receipt, err)
	}
	result := claimCorrectionAssignment(t, r, source.Project, source.CommandID+"-triage", source.CommandID+"-assignment", source.ResultID+"-assignment")
	return receipt, result
}

func claimCorrectionAssignment(t *testing.T, r Root, project ProjectKey, claimID, commandID, resultID string) SettleCommand {
	t.Helper()
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: project, Goal: "goal-id", CommandID: claimID})
	if err != nil || claim.Request == nil {
		t.Fatal("triage claim", claim, err)
	}
	material, err := r.ReadClaimMaterial(t.Context(), *claim.Request)
	if err != nil || material.Node.ReviewTriage == nil {
		t.Fatal(err)
	}
	previousRun, previousNodeRun := "studio-implementer", seedProducer(t, r, project)
	if material.Node.ReviewTriage.Conflict != nil {
		previousRun = material.Node.ReviewTriage.Conflict.Assignment.Lineage.PreviousRun
		previousNodeRun = material.Node.ReviewTriage.Conflict.Assignment.Lineage.PreviousNodeRun
	}
	assignment, err := r.PrepareFixAssignment(t.Context(), *claim.Request, previousRun, previousNodeRun)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(assignment)
	result := successResult(*claim.Request)
	result.CommandID, result.ResultID, result.Outcome = commandID, resultID, "assigned"
	result.Outputs = []ArtifactOutput{{Port: "assignment", Type: "flow.development.fix_assignment", Payload: raw, Digest: sha256.Sum256(raw)}}
	for _, input := range claim.Request.Inputs {
		result.Outputs[0].Sources = append(result.Outputs[0].Sources, input.ID)
	}
	return result
}

func settleCorrectionAssignment(t *testing.T, r Root, source SettleCommand) SettleReceipt {
	t.Helper()
	_, result := prepareCorrectionAssignment(t, r, source)
	var err error
	receipt := SettleReceipt{}
	receipt, err = r.SettleDevelopmentResult(t.Context(), result, "")
	if err != nil {
		t.Fatal("correction assignment settlement", err)
	}
	return receipt
}

func startDevelopmentSettlement(t *testing.T, b GoalBundle) (Root, SettleCommand) {
	t.Helper()
	return startReviewSettlement(t, b, "pass")
}

func startReviewSettlement(t *testing.T, b GoalBundle, gateOutcome string) (Root, SettleCommand) {
	return startReviewSettlementWithGate(t, b, gateOutcome, nil)
}

func startReviewSettlementWithGate(t *testing.T, b GoalBundle, gateOutcome string, learning []LearningCandidateReference) (Root, SettleCommand) {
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
		c.Outputs = append(c.Outputs, ArtifactOutput{Port: port.Name, Type: port.Type, Payload: payload, Digest: sha256.Sum256(payload)})
	}
	if _, err = r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	settleInitialIntegrationStagesWithLearning(t, r, b, gateOutcome, learning)
	claim, err = r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "review"})
	if err != nil || claim.Request == nil || claim.Request.Node != NodeID(DevelopmentReview) {
		t.Fatalf("review: %+v %v", claim, err)
	}
	c = successResult(*claim.Request)
	c.CommandID, c.ResultID, c.Outcome = "review-result", "review-result", "changes_requested"
	port := developmentPort("review", "review_result")
	c.Outputs = []ArtifactOutput{{Port: port.Name, Type: port.Type, Payload: []byte("findings"), Digest: sha256.Sum256([]byte("findings"))}}
	setReviewFixtureVerdict(&c)
	return r, c
}

func developmentApplication(t *testing.T, r Root, c SettleCommand) DevelopmentExpansionApplication {
	t.Helper()
	if c.Outcome == "assigned" {
		var application *DevelopmentExpansionApplication
		if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
			q, _, err := r.store.settlementRun(t.Context(), tx, c)
			if err != nil {
				return err
			}
			application, err = planCorrectionAssignmentExpansion(t.Context(), tx, q, c, r.store.runtime.policy.Capacity)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return *application
	}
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
					from = ids[DevelopmentFinalize]
				}
			case "submission":
				from = ids[DevelopmentFix]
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
	if err != nil || b.Graph.Revision != a.Plan.NextRevision || b.Tasks[0].Graph.Revision.Revision != a.Plan.NextRevision {
		t.Fatalf("bundle: %+v %v", b, err)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: b.ID, CommandID: "fix"})
	if err != nil || next.Request == nil || next.Request.Node != a.Plan.AddNodes[0].ID || len(next.Request.Inputs) != 2 {
		t.Fatalf("next: %+v %v", next, err)
	}
	var state string
	if err = r.store.db.QueryRow("SELECT state FROM flow_nodes WHERE project=? AND graph_revision=? AND id=?", c.Project, a.Plan.NextRevision, DevelopmentPublish).Scan(&state); err != nil || state != "skipped" {
		t.Fatalf("replacement: %s %v", state, err)
	}
}

// Keep the unit fixture's Review/Publish positions stable while requiring the
// current Prepare -> Gate -> Review reservation path through ordinary commands.
func addFixtureIntegrationStages(g *ExecutionGraph) {
	g.Development.IntegrationGitTargetKey = "repo/main"
	for _, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate} {
		id := NodeID(stage)
		g.Development.Nodes = append(g.Development.Nodes, DevelopmentNodeBinding{ID: id, Stage: stage, Round: 1, BranchID: "main"})
		n := developmentNodeFor(*g, DevelopmentExpansionNode{ID: id, Stage: stage})
		g.Nodes = append(g.Nodes, n)
		for _, port := range n.Inputs {
			g.Edges = append(g.Edges, Edge{From: "seed", To: id, Kind: Consumes, Output: port.Name, Input: port.Name})
		}
	}
	for i := range g.Edges {
		switch g.Edges[i].Input {
		case "preparation":
			g.Edges[i].From = NodeID(DevelopmentPrepare)
		case "gate":
			g.Edges[i].From = NodeID(DevelopmentGate)
		}
	}
	g.Edges = append(g.Edges, Edge{From: NodeID(DevelopmentPrepare), To: NodeID(DevelopmentGate), Kind: OnOutcome, Outcome: string(DevelopmentClean)}, Edge{From: NodeID(DevelopmentGate), To: NodeID(DevelopmentReview), Kind: OnOutcome, Outcome: string(DevelopmentGatePassed)})
}

func fixtureHasNode(g ExecutionGraph, id NodeID) bool {
	for _, n := range g.Nodes {
		if n.ID == id {
			return true
		}
	}
	return false
}

func settleInitialIntegrationStages(t *testing.T, r Root, b GoalBundle, gateOutcome string) {
	settleInitialIntegrationStagesWithLearning(t, r, b, gateOutcome, nil)
}

func settleInitialIntegrationStagesWithLearning(t *testing.T, r Root, b GoalBundle, gateOutcome string, learning []LearningCandidateReference) {
	t.Helper()
	ctx := context.Background()
	for _, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate} {
		if !fixtureHasNode(b.Tasks[0].Graph, NodeID(stage)) {
			continue
		}
		q, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "initial-" + string(stage)})
		if err != nil || q.Request == nil || q.Request.Node != NodeID(stage) {
			t.Fatalf("%s: %+v %v", stage, q, err)
		}
		outcome := DevelopmentClean
		if stage == DevelopmentGate {
			outcome = DevelopmentGatePassed
		}
		result := developmentStageResult(*q.Request, stage, outcome, "initial-result-"+string(stage))
		if stage == DevelopmentGate {
			var gate ReviewGateEvidence
			if err := json.Unmarshal(reviewFixtureGatePayload(gateOutcome), &gate); err != nil {
				t.Fatal(err)
			}
			gate.PolicyDigest, gate.LearningCandidates = "policy", learning
			result.Outputs[0].Payload = canonicalJSON(gate)
			result.Outputs[0].Digest = sha256.Sum256(result.Outputs[0].Payload)
		}
		if _, err := r.SettleDevelopment(ctx, result, developmentApplication(t, r, result)); err != nil {
			t.Fatal(err)
		}
	}
}
