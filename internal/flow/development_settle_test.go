package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"testing"
)

func developmentSettlementBundle() GoalBundle {
	b := validBundle()
	g := &b.Tasks[0].Workflow
	seed := g.Units[0]
	seed.ID, seed.Key = "seed", "seed"
	seed.Outputs = nil
	for _, kind := range []string{"specification", "implementation", "preparation", "gate", "assignment", "target"} {
		types := map[string]string{"specification": "task_specification", "implementation": "implementation", "preparation": "preparation_result", "gate": "gate_report", "assignment": "fix_assignment", "target": "integration_target"}
		seed.Outputs = append(seed.Outputs, developmentPort(kind, types[kind]))
	}
	g.Units, g.Requirements = []WorkUnit{seed}, nil
	g.Development = &DevelopmentWorkflowTemplate{ReviewTriage: &DevelopmentTriagePolicy{ExecutorKey: "operator-triage", Policy: *seed.Policy}}
	for _, stage := range []DevelopmentStage{DevelopmentReview, DevelopmentPublish, DevelopmentFix, DevelopmentFinalize, DevelopmentPrepare, DevelopmentGate} {
		g.Development.Executors = append(g.Development.Executors, DevelopmentExecutor{Stage: stage, ExecutorKey: "opaque", Policy: *seed.Policy})
	}
	for _, stage := range []DevelopmentStage{DevelopmentReview, DevelopmentPublish} {
		contract, _ := DevelopmentContract(stage)
		n := WorkUnit{ID: WorkID(stage), Key: WorkKey(stage), ExecutorKey: "opaque", Policy: seed.Policy, Inputs: contract.Inputs, Outputs: contract.Outputs}
		for _, outcome := range contract.Outcomes {
			n.Outcomes = append(n.Outcomes, string(outcome))
		}
		g.Units = append(g.Units, n)
		g.Development.Units = append(g.Development.Units, DevelopmentWorkBinding{ID: n.ID, Stage: stage, Round: 1, BranchID: "main"})
		for _, port := range n.Inputs {
			from := seed.ID
			if port.Name == "review" {
				from = WorkID(DevelopmentReview)
			}
			g.Requirements = append(g.Requirements, WorkDependency{From: from, To: n.ID, Kind: Consumes, Output: port.Name, Input: port.Name})
		}
	}
	g.Requirements = append(g.Requirements, WorkDependency{From: WorkID(DevelopmentReview), To: WorkID(DevelopmentPublish), Kind: OnOutcome, Outcome: "pass"})
	g.Required = []WorkID{WorkID(DevelopmentPublish)}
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
	joinExecutionFixture(t, r, source.Project, source.RunID)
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
	if err != nil || material.WorkUnit.ReviewTriage == nil {
		t.Fatal(err)
	}
	previousRun, previousNodeRun := "studio-implementer", seedProducer(t, r, project)
	if material.WorkUnit.ReviewTriage.Conflict != nil {
		previousRun = material.WorkUnit.ReviewTriage.Conflict.Assignment.Lineage.PreviousRun
		previousNodeRun = material.WorkUnit.ReviewTriage.Conflict.Assignment.Lineage.PreviousExecution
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
	joinExecutionFixture(t, r, result.Project, result.RunID)
	return result
}

func settleCorrectionAssignment(t *testing.T, r Root, source SettleCommand) SettleReceipt {
	t.Helper()
	_, result := prepareCorrectionAssignment(t, r, source)
	joinExecutionFixture(t, r, result.Project, result.RunID)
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
	seed := b.Tasks[0].Workflow.Units[0]
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{}); err != nil {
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
	joinExecutionFixture(t, r, c.Project, c.RunID)
	if _, err = r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	settleInitialIntegrationStagesWithLearning(t, r, b, gateOutcome, learning)
	claim, err = r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "review"})
	if err != nil || claim.Request == nil {
		t.Fatalf("review: %+v %v", claim, err)
	}
	assertFixtureAuthoredWork(t, r, *claim.Request, WorkID(DevelopmentReview))
	c = successResult(*claim.Request)
	c.CommandID, c.ResultID, c.Outcome = "review-result", "review-result", "changes_requested"
	port := developmentPort("review", "review_result")
	c.Outputs = []ArtifactOutput{{Port: port.Name, Type: port.Type, Payload: []byte("findings"), Digest: sha256.Sum256([]byte("findings"))}}
	setReviewFixtureVerdict(&c)
	joinExecutionFixture(t, r, c.Project, c.RunID)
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
			application, err = planCorrectionAssignmentExpansion(t.Context(), tx, q, c)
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
	ids := make(map[DevelopmentStage]WorkID)
	for _, n := range p.AddUnits {
		ids[n.Stage] = n.ID
	}
	for _, n := range p.AddUnits {
		contract, _ := DevelopmentContract(n.Stage)
		for _, port := range contract.Inputs {
			from := WorkID("seed")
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
			a.Bindings = append(a.Bindings, WorkDependency{From: from, To: n.ID, Kind: Consumes, Output: port.Name, Input: port.Name})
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
	if err != nil || b.Graph.Revision != 1 || b.Tasks[0].Workflow.WorkflowRun != a.Plan.WorkflowRun {
		t.Fatalf("bundle: %+v %v", b, err)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: b.ID, CommandID: "fix"})
	if err != nil || next.Request == nil || next.Request.WorkUnit != a.Plan.AddUnits[0].ID || len(next.Request.Inputs) != 2 {
		t.Fatalf("next: %+v %v", next, err)
	}
	var state string
	if err = r.store.db.QueryRow("SELECT state FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?", c.Project, a.Plan.WorkflowRun, currentFixtureWork(t, r, *next.Request, WorkID(DevelopmentPublish))).Scan(&state); err != nil || state != "skipped" {
		t.Fatalf("replacement: %s %v", state, err)
	}
}

// Keep the unit fixture's Review/Publish positions stable while requiring the
// current Prepare -> Gate -> Review reservation path through ordinary commands.
func addFixtureIntegrationStages(g *WorkflowSpecification) {
	g.Development.IntegrationGitTargetKey = "repo/main"
	for _, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate} {
		id := WorkID(stage)
		g.Development.Units = append(g.Development.Units, DevelopmentWorkBinding{ID: id, Stage: stage, Round: 1, BranchID: "main"})
		n := developmentNodeFor(*g, DevelopmentExpansionWork{ID: id, Stage: stage})
		g.Units = append(g.Units, n)
		for _, port := range n.Inputs {
			g.Requirements = append(g.Requirements, WorkDependency{From: "seed", To: id, Kind: Consumes, Output: port.Name, Input: port.Name})
		}
	}
	for i := range g.Requirements {
		switch g.Requirements[i].Input {
		case "preparation":
			g.Requirements[i].From = WorkID(DevelopmentPrepare)
		case "gate":
			g.Requirements[i].From = WorkID(DevelopmentGate)
		}
	}
	g.Requirements = append(g.Requirements, WorkDependency{From: WorkID(DevelopmentPrepare), To: WorkID(DevelopmentGate), Kind: OnOutcome, Outcome: string(DevelopmentClean)}, WorkDependency{From: WorkID(DevelopmentGate), To: WorkID(DevelopmentReview), Kind: OnOutcome, Outcome: string(DevelopmentGatePassed)})
}

func fixtureHasNode(g WorkflowSpecification, id WorkID) bool {
	for _, n := range g.Units {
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
		if !fixtureHasNode(b.Tasks[0].Workflow, WorkID(stage)) {
			continue
		}
		q, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "initial-" + string(stage)})
		if err != nil || q.Request == nil {
			t.Fatalf("%s: %+v %v", stage, q, err)
		}
		assertFixtureAuthoredWork(t, r, *q.Request, WorkID(stage))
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
		joinExecutionFixture(t, r, result.Project, result.RunID)
		if _, err := r.SettleDevelopment(ctx, result, developmentApplication(t, r, result)); err != nil {
			t.Fatal(err)
		}
	}
}
