package flow

import (
	"crypto/sha256"
	"encoding/json"
	"strings"
	"testing"
)

func TestInvestigationConflictReprepareApplyReplayUsesCommonReceipt(t *testing.T) {
	r, command, source, before := acceptedCommonConflictInvestigation(t, ConflictReprepare, []ConflictRepairAction{ConflictReprepare})
	// Reprepare may proceed after the target moved because the fresh Prepare must
	// observe the current head again. The owner proof still has to be a valid OID.
	command.Conflict.CurrentHead = strings.Repeat("d", 40)
	decision, err := r.ApplyInvestigation(t.Context(), command)
	if err != nil || !decision.Resumed || decision.Action != "continue_work" {
		t.Fatal(decision, err)
	}
	after, err := r.QueryBundle(t.Context(), command.Project, source.Goal, 0)
	if err != nil || len(after.Tasks[0].Workflow.Units) <= len(before.Tasks[0].Workflow.Units) || after.Tasks[0].Workflow.WorkflowRun != before.Tasks[0].Workflow.WorkflowRun {
		t.Fatal("conflict workflow revision", after.Tasks[0].Workflow.WorkflowRun, err)
	}
	assertCommonConflictStages(t, after.Tasks[0].Workflow, DevelopmentPrepare, 1)
	// External owner proof is intentionally excluded from the durable command
	// digest. Fresh application authenticated it above; receipt recovery must not
	// turn later mutable owner observations into a new effect or block replay.
	// Use a deliberately contradictory proof to make sure the durable receipt is
	// consulted before mutable owner observations are validated again.
	command.Conflict = &InvestigationConflictOwnerProof{CurrentHead: "not-a-git-object", Lineage: &FixLineage{Project: "foreign"}}
	if receipt, found, err := r.InvestigationReceiptFor(t.Context(), command); err != nil || !found || receipt != decision {
		t.Fatal("common conflict receipt lookup", receipt, found, err)
	}
	if replay, err := r.ApplyInvestigation(t.Context(), command); err != nil || replay != decision {
		t.Fatal("common apply replay", replay, err)
	}
	replayed, err := r.QueryBundle(t.Context(), command.Project, source.Goal, 0)
	if err != nil || !sameWorkflowSpecification(replayed.Tasks[0].Workflow, after.Tasks[0].Workflow) {
		t.Fatal("replay appended another round", replayed.Tasks[0].Workflow.WorkflowRun, err)
	}
	assertNoLegacyConflictRepairProgress(t, r)
}

func TestInvestigationConflictFixUsesCommonAnalysisAndOwnerLineage(t *testing.T) {
	r, command, source, before := acceptedCommonConflictInvestigation(t, ConflictIsolatedFixer, []ConflictRepairAction{ConflictIsolatedFixer})
	decision, err := r.ApplyInvestigation(t.Context(), command)
	if err != nil || !decision.Resumed {
		t.Fatal(decision, err)
	}
	triage, err := r.QueryBundle(t.Context(), command.Project, source.Goal, 0)
	if err != nil || len(triage.Tasks[0].Workflow.Units) != len(before.Tasks[0].Workflow.Units)+1 || triage.Tasks[0].Workflow.WorkflowRun != before.Tasks[0].Workflow.WorkflowRun {
		t.Fatal(triage.Tasks[0].Workflow.WorkflowRun, err)
	}
	assignment := claimCorrectionAssignment(t, r, command.Project, "conflict-triage", "conflict-assignment", "conflict-assignment")
	if _, err := r.SettleDevelopmentResult(t.Context(), assignment, ""); err != nil {
		t.Fatal("conflict triage assignment", err)
	}
	after, err := r.QueryBundle(t.Context(), command.Project, source.Goal, 0)
	if err != nil || len(after.Tasks[0].Workflow.Units) <= len(triage.Tasks[0].Workflow.Units) || after.Tasks[0].Workflow.WorkflowRun != before.Tasks[0].Workflow.WorkflowRun {
		t.Fatal(after.Tasks[0].Workflow.WorkflowRun, err)
	}
	fix := assertCommonConflictStages(t, after.Tasks[0].Workflow, DevelopmentFix, 2)
	assertCommonConflictFixAssignment(t, after.Tasks[0].Workflow, fix, command)
	assertNoLegacyConflictRepairProgress(t, r)
}

func assertCommonConflictFixAssignment(t *testing.T, graph WorkflowSpecification, fix WorkUnit, command InvestigationCommand) {
	t.Helper()
	assertFixAssignmentInput(t, fix)
	producer := conflictFixAssignmentProducer(t, graph, fix)
	if producer.ReviewTriage == nil || producer.ReviewTriage.Conflict == nil {
		t.Fatal("conflict Fix has no ordinary assignment producer", producer)
	}
	assertAcceptedConflictAssignment(t, producer.ReviewTriage.Conflict.Assignment, command)
}

func assertFixAssignmentInput(t *testing.T, fix WorkUnit) {
	t.Helper()
	assignmentPort := false
	for _, port := range fix.Inputs {
		if port.Name == "assignment" && port.Type == "flow.development.fix_assignment" {
			assignmentPort = true
		}
	}
	if !assignmentPort {
		t.Fatal("Fix did not retain the normal fix_assignment contract", fix.Inputs)
	}
}

func conflictFixAssignmentProducer(t *testing.T, graph WorkflowSpecification, fix WorkUnit) WorkUnit {
	t.Helper()
	var producer WorkUnit
	for _, edge := range graph.Requirements {
		if edge.To != fix.ID || edge.Kind != Consumes || edge.Input != "assignment" || edge.Output != "assignment" {
			continue
		}
		for _, node := range graph.Units {
			if node.ID == edge.From {
				producer = node
			}
		}
	}
	return producer
}

func assertAcceptedConflictAssignment(t *testing.T, a FixAssignment, command InvestigationCommand) {
	t.Helper()
	if a.Review != nil || a.Conflict == nil || a.Conflict.AnalysisRun != command.AnalysisRun || a.Conflict.ProposalArtifact != command.Artifact || a.Conflict.ProposalDigest != command.Digest || a.Lineage != *command.Conflict.Lineage {
		t.Fatal("assignment producer was not bound to the accepted common analysis", a)
	}
}

func TestInvestigationConflictUnsafeFixReplansWithoutGraphMutation(t *testing.T) {
	for name, mutate := range map[string]func(*InvestigationCommand){
		"moved head":                     func(c *InvestigationCommand) { c.Conflict.CurrentHead = strings.Repeat("d", 40) },
		"foreign implementation lineage": func(c *InvestigationCommand) { c.Conflict.Lineage.FinalizationExecution = "foreign-finalizer" },
		"missing owner lineage":          func(c *InvestigationCommand) { c.Conflict.Lineage = nil },
		"missing owner proof":            func(c *InvestigationCommand) { c.Conflict = nil },
	} {
		t.Run(name, func(t *testing.T) {
			r, command, source, before := acceptedCommonConflictInvestigation(t, ConflictOriginalImplementer, []ConflictRepairAction{ConflictOriginalImplementer})
			mutate(&command)
			decision, err := r.ApplyInvestigation(t.Context(), command)
			if err != nil || decision.Resumed || decision.Action != "revise_plan" {
				t.Fatal(decision, err)
			}
			after, err := r.QueryBundle(t.Context(), command.Project, source.Goal, 0)
			if err != nil || !sameWorkflowSpecification(after.Tasks[0].Workflow, before.Tasks[0].Workflow) {
				t.Fatal("unsafe plan mutated graph", after.Tasks[0].Workflow.WorkflowRun, before.Tasks[0].Workflow.WorkflowRun, err)
			}
			if replay, err := r.ApplyInvestigation(t.Context(), command); err != nil || replay != decision {
				t.Fatal("rejected plan replay", replay, err)
			}
			assertNoLegacyConflictRepairProgress(t, r)
		})
	}
}

func TestInvestigationConflictPolicyAndEffectFencesReplan(t *testing.T) {
	t.Run("policy denies action", func(t *testing.T) {
		r, command, source, before := acceptedCommonConflictInvestigation(t, ConflictIsolatedFixer, []ConflictRepairAction{ConflictReprepare})
		decision, err := r.ApplyInvestigation(t.Context(), command)
		if err != nil || decision.Resumed || decision.Action != "revise_plan" {
			t.Fatal(decision, err)
		}
		after, err := r.QueryBundle(t.Context(), command.Project, source.Goal, 0)
		if err != nil || !sameWorkflowSpecification(after.Tasks[0].Workflow, before.Tasks[0].Workflow) {
			t.Fatal("policy rejection mutated graph", after.Tasks[0].Workflow.WorkflowRun, err)
		}
	})
	t.Run("unknown conflict effect", func(t *testing.T) {
		r, command, source, before := acceptedCommonConflictInvestigation(t, ConflictReprepare, []ConflictRepairAction{ConflictReprepare}, commonConflictInvestigationOptions{unknown: true})
		decision, err := r.ApplyInvestigation(t.Context(), command)
		if err != nil || decision.Resumed || decision.Action != "revise_plan" {
			t.Fatal(decision, err)
		}
		after, err := r.QueryBundle(t.Context(), command.Project, source.Goal, 0)
		if err != nil || !sameWorkflowSpecification(after.Tasks[0].Workflow, before.Tasks[0].Workflow) {
			t.Fatal("unknown effect mutated graph", after.Tasks[0].Workflow.WorkflowRun, err)
		}
		queue, err := r.QueryIntegrationQueue(t.Context(), source.Conflict.IntegrationGitTargetKey)
		if err != nil || len(queue) != 1 || queue[0].Reserved {
			t.Fatal("joined unknown result retained scheduling ownership", queue, err)
		}
		assertDevelopmentRunSlot(t, r, source.Run, "ended_history")
	})
}

func TestInvestigationConflictApplyRollsBackGraphWhenDecisionWriteFails(t *testing.T) {
	r, command, source, before := acceptedCommonConflictInvestigation(t, ConflictReprepare, []ConflictRepairAction{ConflictReprepare})
	if _, err := r.store.db.Exec(`CREATE TRIGGER reject_common_conflict_decision BEFORE UPDATE OF decision ON flow_investigations WHEN NEW.project='p' BEGIN SELECT RAISE(ABORT,'reject decision'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ApplyInvestigation(t.Context(), command); err == nil {
		t.Fatal("decision storage failure accepted")
	}
	afterFailure, err := r.QueryBundle(t.Context(), command.Project, source.Goal, 0)
	if err != nil || !sameWorkflowSpecification(afterFailure.Tasks[0].Workflow, before.Tasks[0].Workflow) {
		t.Fatal("graph escaped failed transaction", afterFailure.Tasks[0].Workflow.WorkflowRun, before.Tasks[0].Workflow.WorkflowRun, err)
	}
	assertNoLegacyConflictRepairProgress(t, r)
	if _, err = r.store.db.Exec(`DROP TRIGGER reject_common_conflict_decision`); err != nil {
		t.Fatal(err)
	}
	decision, err := r.ApplyInvestigation(t.Context(), command)
	if err != nil || !decision.Resumed {
		t.Fatal("retry after rollback", decision, err)
	}
}

type commonConflictInvestigationOptions struct {
	unknown bool
}

func acceptedCommonConflictInvestigation(t *testing.T, action ConflictRepairAction, allowed []ConflictRepairAction, options ...commonConflictInvestigationOptions) (Root, InvestigationCommand, InvestigationSource, GoalBundle) {
	t.Helper()
	option := commonConflictFixtureOption(t, options)
	r := integrationRoot(t)
	b := integrationBundle("p", "repo:refs/heads/main", 0)
	g := &b.Tasks[0].Workflow
	g.Development.ConflictAnalysis = &ConflictAnalysisPolicy{InvestigateStops: true, ExecutorKey: "maestro-conductor", BudgetReference: "conflict-investigation", MaxAnalyses: 4, Retry: RetryPolicy{Revision: 1, OnExhausted: ExhaustedPark}}
	g.Development.ConflictRepair = &ConflictRepairPolicy{PolicyReference: "policy", ScopeReference: "scope", AuthorityReference: "authority", BudgetReference: "repair-budget", Allowed: allowed}
	g.Development.ReviewTriage = &DevelopmentTriagePolicy{ExecutorKey: "development.triage", Policy: *g.Units[0].Policy}
	integrationReadyBundle(t, r, b)
	source, evidence := settleCommonConflictInvestigationSource(t, r, b, option)
	command := acceptCommonConflictAnalysis(t, r, b, source, evidence, action)
	before, err := r.QueryBundle(t.Context(), b.Project, b.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	return r, command, source, before
}

func commonConflictFixtureOption(t *testing.T, options []commonConflictInvestigationOptions) commonConflictInvestigationOptions {
	t.Helper()
	if len(options) > 1 {
		t.Fatal("too many common conflict fixture options")
	}
	if len(options) == 1 {
		return options[0]
	}
	return commonConflictInvestigationOptions{}
}

func settleCommonConflictInvestigationSource(t *testing.T, r Root, b GoalBundle, option commonConflictInvestigationOptions) (InvestigationSource, IntegrationConflictEvidence) {
	t.Helper()
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "prepare-conflict"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	assertFixtureAuthoredWork(t, r, *claim.Request, WorkID(DevelopmentPrepare))
	prepare := *claim.Request
	result := developmentStageResult(prepare, DevelopmentPrepare, DevelopmentConflict, "common-conflict")
	evidence := IntegrationConflictEvidence{
		PreparationRun: prepare.RunID, IntegrationBranchRef: "refs/heads/main", Head: strings.Repeat("a", 40),
		ImplementationCommit: strings.Repeat("b", 40), MergeBases: []string{strings.Repeat("c", 40)},
		Strategy: "git-merge-tree-v1", Effect: "quarantined",
		Reference: ConflictReference{Object: "common-conflict-evidence", Digest: sha256.Sum256([]byte("common-conflict-evidence"))},
	}
	result.Outputs[0].Payload = canonicalJSON(struct {
		Conflict         ConflictReference
		ConflictEvidence IntegrationConflictEvidence
	}{evidence.Reference, evidence})
	result.Outputs[0].Digest = sha256.Sum256(result.Outputs[0].Payload)
	result.Outputs[0].Sources = []string{prepare.Inputs["implementation"].ID, prepare.Inputs["target"].ID}
	joinExecutionFixture(t, r, prepare.Project, prepare.RunID)
	if option.unknown {
		result.Class, result.EffectState = "effect_unknown", "unknown"
		if _, err = r.Settle(t.Context(), result); err != nil {
			t.Fatal(err)
		}
	} else {
		plan, planErr := r.PlanDevelopment(t.Context(), result)
		if planErr != nil {
			t.Fatal(planErr)
		}
		if _, err = r.SettleDevelopment(t.Context(), result, DevelopmentExpansionApplication{Plan: plan}); err != nil {
			t.Fatal(err)
		}
	}
	items, err := r.QueryInvestigations(t.Context(), b.Project)
	if err != nil || len(items) != 1 || items[0].Source.Conflict == nil {
		t.Fatal(items, err)
	}
	return items[0].Source, evidence
}

func acceptCommonConflictAnalysis(t *testing.T, r Root, b GoalBundle, source InvestigationSource, evidence IntegrationConflictEvidence, action ConflictRepairAction) InvestigationCommand {
	t.Helper()
	analysis, err := r.RequestInvestigation(t.Context(), InvestigationRequest{Project: b.Project, Source: source.Run, CommandID: "common-analysis"})
	if err != nil {
		t.Fatal(err)
	}
	analysisClaim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: source.Goal, CommandID: "common-analysis-claim"})
	if err != nil || analysisClaim.Request == nil || analysisClaim.Request.WorkUnit != analysis.WorkUnit {
		t.Fatal(analysisClaim, err)
	}
	material, err := r.ReadClaimMaterial(t.Context(), *analysisClaim.Request)
	if err != nil {
		t.Fatal(err)
	}
	proposal := InvestigationPlan{
		Source: source.Run, ResultDigest: source.ResultDigest, ExpectedWorkflowRun: analysis.WorkflowRun,
		Guidance: "repair the authenticated integration conflict", Conflict: &InvestigationConflict{Action: action},
		Evidence: []string{analysisClaim.Request.Inputs["implementation"].ID, analysisClaim.Request.Inputs["target"].ID},
	}
	outerAction := "continue_work"
	if action == ConflictAbandon {
		outerAction = "abandon"
	}
	payload, _ := json.Marshal(struct {
		Action        string
		Investigation InvestigationPlan
	}{outerAction, proposal})
	analysisResult := successResult(*analysisClaim.Request)
	analysisResult.CommandID, analysisResult.ResultID, analysisResult.Outcome = "common-analysis-result", "common-analysis-result", "analyzed"
	analysisResult.Outputs = []ArtifactOutput{{Port: "repair_proposal", Type: "repair_proposal", Payload: payload, Digest: sha256.Sum256(payload)}}
	joinExecutionFixture(t, r, analysisResult.Project, analysisResult.RunID)
	accepted, err := r.Settle(t.Context(), analysisResult)
	if err != nil {
		t.Fatal(err)
	}
	command := InvestigationCommand{Project: b.Project, CommandID: "apply-common-conflict", Source: source.Run, AnalysisRun: analysisClaim.Request.RunID, Artifact: accepted.Artifacts["repair_proposal"].ID, Digest: sha256.Sum256(payload), Conflict: &InvestigationConflictOwnerProof{CurrentHead: evidence.Head}}
	if action != ConflictReprepare && action != ConflictAbandon {
		implementation := material.Inputs["implementation"]
		command.Conflict.Lineage = &FixLineage{
			Project: string(b.Project), Goal: string(source.Goal), Task: string(source.Task), SourceRun: analysisClaim.Request.RunID,
			PreviousRun: "studio-predecessor", PreviousExecution: "studio-node-run", FinalizationExecution: implementation.Binding.ProducerRun,
			ImplementationDigest: implementation.Digest,
		}
	}
	return command
}

func assertCommonConflictStages(t *testing.T, g WorkflowSpecification, first DevelopmentStage, round uint32) WorkUnit {
	t.Helper()
	var firstNode WorkUnit
	found := false
	for _, binding := range g.Development.Units {
		if binding.Retired || binding.Round != round {
			continue
		}
		if binding.Stage == first {
			for _, node := range g.Units {
				if node.ID == binding.ID {
					firstNode, found = node, true
				}
			}
		}
	}
	if !found {
		t.Fatal("fresh conflict workflow round missing", first)
	}
	return firstNode
}

func assertNoLegacyConflictRepairProgress(t *testing.T, r Root) {
	t.Helper()
	var count int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('flow_conflict_analyses','flow_conflict_repairs')`).Scan(&count); err != nil || count != 0 {
		t.Fatal("legacy conflict progress schema remains in current contract", count, err)
	}
}
