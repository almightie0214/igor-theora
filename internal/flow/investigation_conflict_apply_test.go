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
	if err != nil || after.Tasks[0].Graph.Revision.Revision != before.Tasks[0].Graph.Revision.Revision+1 {
		t.Fatal("conflict workflow revision", after.Tasks[0].Graph.Revision, err)
	}
	assertCommonConflictStages(t, after.Tasks[0].Graph, DevelopmentPrepare, 1)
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
	if err != nil || replayed.Tasks[0].Graph.Revision != after.Tasks[0].Graph.Revision {
		t.Fatal("replay appended another round", replayed.Tasks[0].Graph.Revision, err)
	}
	assertNoLegacyConflictRepairProgress(t, r)
	facts, err := r.QueryConflictRepairFacts(t.Context(), command.Project, source.Conflict.Identity)
	if err != nil || facts.RemainingRepairs != 1 {
		t.Fatal("common repair budget not consumed", facts.RemainingRepairs, err)
	}
}

func TestInvestigationConflictFixUsesCommonAnalysisAndOwnerLineage(t *testing.T) {
	r, command, source, before := acceptedCommonConflictInvestigation(t, ConflictIsolatedFixer, []ConflictRepairAction{ConflictIsolatedFixer})
	decision, err := r.ApplyInvestigation(t.Context(), command)
	if err != nil || !decision.Resumed {
		t.Fatal(decision, err)
	}
	triage, err := r.QueryBundle(t.Context(), command.Project, source.Goal, 0)
	if err != nil || triage.Tasks[0].Graph.Revision.Revision != before.Tasks[0].Graph.Revision.Revision+1 {
		t.Fatal(triage.Tasks[0].Graph.Revision, err)
	}
	assignment := claimCorrectionAssignment(t, r, command.Project, "conflict-triage", "conflict-assignment", "conflict-assignment")
	if _, err := r.SettleDevelopmentResult(t.Context(), assignment, ""); err != nil {
		t.Fatal("conflict triage assignment", err)
	}
	after, err := r.QueryBundle(t.Context(), command.Project, source.Goal, 0)
	if err != nil || after.Tasks[0].Graph.Revision.Revision != before.Tasks[0].Graph.Revision.Revision+2 {
		t.Fatal(after.Tasks[0].Graph.Revision, err)
	}
	fix := assertCommonConflictStages(t, after.Tasks[0].Graph, DevelopmentFix, 2)
	assertCommonConflictFixAssignment(t, after.Tasks[0].Graph, fix, command)
	assertNoLegacyConflictRepairProgress(t, r)
}

func assertCommonConflictFixAssignment(t *testing.T, graph ExecutionGraph, fix Node, command InvestigationCommand) {
	t.Helper()
	assertFixAssignmentInput(t, fix)
	producer := conflictFixAssignmentProducer(t, graph, fix)
	if producer.ReviewTriage == nil || producer.ReviewTriage.Conflict == nil {
		t.Fatal("conflict Fix has no ordinary assignment producer", producer)
	}
	assertAcceptedConflictAssignment(t, producer.ReviewTriage.Conflict.Assignment, command)
}

func assertFixAssignmentInput(t *testing.T, fix Node) {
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

func conflictFixAssignmentProducer(t *testing.T, graph ExecutionGraph, fix Node) Node {
	t.Helper()
	var producer Node
	for _, edge := range graph.Edges {
		if edge.To != fix.ID || edge.Kind != Consumes || edge.Input != "assignment" || edge.Output != "assignment" {
			continue
		}
		for _, node := range graph.Nodes {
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
		"foreign implementation lineage": func(c *InvestigationCommand) { c.Conflict.Lineage.FinalizationNodeRun = "foreign-finalizer" },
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
			if err != nil || after.Tasks[0].Graph.Revision != before.Tasks[0].Graph.Revision {
				t.Fatal("unsafe plan mutated graph", after.Tasks[0].Graph.Revision, before.Tasks[0].Graph.Revision, err)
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
		if err != nil || after.Tasks[0].Graph.Revision != before.Tasks[0].Graph.Revision {
			t.Fatal("policy rejection mutated graph", after.Tasks[0].Graph.Revision, err)
		}
	})
	t.Run("unknown conflict effect", func(t *testing.T) {
		r, command, source, before := acceptedCommonConflictInvestigation(t, ConflictReprepare, []ConflictRepairAction{ConflictReprepare}, commonConflictInvestigationOptions{unknown: true})
		decision, err := r.ApplyInvestigation(t.Context(), command)
		if err != nil || decision.Resumed || decision.Action != "revise_plan" {
			t.Fatal(decision, err)
		}
		after, err := r.QueryBundle(t.Context(), command.Project, source.Goal, 0)
		if err != nil || after.Tasks[0].Graph.Revision != before.Tasks[0].Graph.Revision {
			t.Fatal("unknown effect mutated graph", after.Tasks[0].Graph.Revision, err)
		}
		queue, err := r.QueryIntegrationQueue(t.Context(), source.Conflict.IntegrationGitTargetKey)
		if err != nil || len(queue) != 1 || !queue[0].Reserved {
			t.Fatal("unknown target protection released", queue, err)
		}
	})
}

func TestInvestigationConflictRoundExhaustionAddsNoSuccessorAndKeepsSettledRelease(t *testing.T) {
	r, command, source, before := acceptedCommonConflictInvestigation(t, ConflictOriginalImplementer, []ConflictRepairAction{ConflictOriginalImplementer}, commonConflictInvestigationOptions{maxRounds: 1})
	facts, err := r.QueryConflictRepairFacts(t.Context(), command.Project, source.Conflict.Identity)
	if err != nil || facts.RemainingRepairs != 0 {
		t.Fatal("round-exhausted conflict still reported repair capacity", facts.RemainingRepairs, err)
	}
	decision, err := r.ApplyInvestigation(t.Context(), command)
	if err != nil || decision.Resumed || decision.Action != "revise_plan" {
		t.Fatal("round-exhausted conflict did not stay on the common replan path", decision, err)
	}
	after, err := r.QueryBundle(t.Context(), command.Project, source.Goal, 0)
	if err != nil || after.Tasks[0].Graph.Revision != before.Tasks[0].Graph.Revision {
		t.Fatal("round exhaustion created a successor graph", after.Tasks[0].Graph.Revision, before.Tasks[0].Graph.Revision, err)
	}
	assertNoSuccessorDevelopmentRound(t, after.Tasks[0].Graph)
	assertRoundExhaustedConflictState(t, r, command, source)
	if replay, err := r.ApplyInvestigation(t.Context(), command); err != nil || replay != decision {
		t.Fatal("round-exhaustion rejection did not replay", replay, err)
	}
}

func assertNoSuccessorDevelopmentRound(t *testing.T, graph ExecutionGraph) {
	t.Helper()
	for _, binding := range graph.Development.Nodes {
		if !binding.Retired && binding.Round > 1 {
			t.Fatal("round exhaustion created successor development work", binding)
		}
	}
}

func assertRoundExhaustedConflictState(t *testing.T, r Root, command InvestigationCommand, source InvestigationSource) {
	t.Helper()
	state, err := r.QueryRuntime(t.Context(), command.Project, source.Goal)
	if err != nil || state.Snapshot.Nodes[source.Node].State != NodeParked || state.Tasks[source.Task] == TaskSucceeded {
		t.Fatal("round-exhausted conflict source was completed", state, err)
	}
	queue, err := r.QueryIntegrationQueue(t.Context(), source.Conflict.IntegrationGitTargetKey)
	if err != nil || len(queue) != 1 || queue[0].Reserved {
		t.Fatal("settled conflict reservation leaked at round exhaustion", queue, err)
	}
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
	if err != nil || afterFailure.Tasks[0].Graph.Revision != before.Tasks[0].Graph.Revision {
		t.Fatal("graph escaped failed transaction", afterFailure.Tasks[0].Graph.Revision, before.Tasks[0].Graph.Revision, err)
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
	unknown   bool
	maxRounds uint32
}

func acceptedCommonConflictInvestigation(t *testing.T, action ConflictRepairAction, allowed []ConflictRepairAction, options ...commonConflictInvestigationOptions) (Root, InvestigationCommand, InvestigationSource, GoalBundle) {
	t.Helper()
	option := commonConflictFixtureOption(t, options)
	r := integrationRoot(t)
	b := integrationBundle("p", "repo:refs/heads/main", 0)
	g := &b.Tasks[0].Graph
	if option.maxRounds != 0 {
		g.Development.Policy.MaxRounds = option.maxRounds
	}
	g.Development.ConflictAnalysis = &ConflictAnalysisPolicy{InvestigateStops: true, ExecutorKey: "maestro-conductor", BudgetReference: "conflict-investigation", MaxAnalyses: 4, Retry: RetryPolicy{Revision: 1, OnExhausted: ExhaustedPark}}
	g.Development.ConflictRepair = &ConflictRepairPolicy{PolicyReference: "policy", ScopeReference: "scope", AuthorityReference: "authority", BudgetReference: "repair-budget", MaxRepairs: 2, Allowed: allowed}
	g.Development.ReviewTriage = &DevelopmentTriagePolicy{ExecutorKey: "development.triage", Policy: *g.Nodes[0].Policy}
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
	if err != nil || claim.Request == nil || claim.Request.Node != NodeID(DevelopmentPrepare) {
		t.Fatal(claim, err)
	}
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
	if err != nil || analysisClaim.Request == nil || analysisClaim.Request.Node != analysis.Node {
		t.Fatal(analysisClaim, err)
	}
	material, err := r.ReadClaimMaterial(t.Context(), *analysisClaim.Request)
	if err != nil {
		t.Fatal(err)
	}
	proposal := InvestigationPlan{
		Source: source.Run, ResultDigest: source.ResultDigest, ExpectedRevision: analysis.Revision,
		Guidance: "repair the authenticated integration conflict", Conflict: &InvestigationConflict{Action: action},
		Evidence: []string{analysisClaim.Request.Inputs["implementation"].ID, analysisClaim.Request.Inputs["target"].ID},
	}
	payload, _ := json.Marshal(struct {
		Action        string
		Investigation InvestigationPlan
	}{"continue_work", proposal})
	analysisResult := successResult(*analysisClaim.Request)
	analysisResult.CommandID, analysisResult.ResultID, analysisResult.Outcome = "common-analysis-result", "common-analysis-result", "analyzed"
	analysisResult.Outputs = []ArtifactOutput{{Port: "repair_proposal", Type: "repair_proposal", Payload: payload, Digest: sha256.Sum256(payload)}}
	accepted, err := r.Settle(t.Context(), analysisResult)
	if err != nil {
		t.Fatal(err)
	}
	command := InvestigationCommand{Project: b.Project, CommandID: "apply-common-conflict", Source: source.Run, AnalysisRun: analysisClaim.Request.RunID, Artifact: accepted.Artifacts["repair_proposal"].ID, Digest: sha256.Sum256(payload), Conflict: &InvestigationConflictOwnerProof{CurrentHead: evidence.Head}}
	if action != ConflictReprepare {
		implementation := material.Inputs["implementation"]
		command.Conflict.Lineage = &FixLineage{
			Project: string(b.Project), Goal: string(source.Goal), Task: string(source.Task), SourceRun: analysisClaim.Request.RunID,
			PreviousRun: "studio-predecessor", PreviousNodeRun: "studio-node-run", FinalizationNodeRun: implementation.Binding.ProducerRun,
			ImplementationDigest: implementation.Digest,
		}
	}
	return command
}

func assertCommonConflictStages(t *testing.T, g ExecutionGraph, first DevelopmentStage, round uint32) Node {
	t.Helper()
	var firstNode Node
	found := false
	for _, binding := range g.Development.Nodes {
		if binding.Retired || binding.Round != round {
			continue
		}
		if binding.Stage == first {
			for _, node := range g.Nodes {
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
