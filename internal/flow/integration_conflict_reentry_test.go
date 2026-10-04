package flow

import (
	"context"
	"crypto/sha256"
	"reflect"
	"strings"
	"testing"
)

func conflictReentryFixture(t *testing.T) (Root, ReenterIntegrationCommand, WorkID) {
	t.Helper()
	r, command, source, _ := acceptedCommonConflictInvestigation(t, ConflictReprepare, []ConflictRepairAction{ConflictReprepare})
	if decision, err := r.ApplyInvestigation(context.Background(), command); err != nil || !decision.Resumed {
		t.Fatal(decision, err)
	}
	items, err := r.QueryInvestigations(context.Background(), command.Project)
	if err != nil || len(items) != 1 || items[0].Analysis == nil {
		t.Fatal(items, err)
	}
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: command.Project, Goal: source.Goal, CommandID: "repaired-prepare"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	binding, _ := developmentBinding(lineageTask(mustQueryBundle(t, r, command.Project, source.Goal), source.Task).Workflow, claim.Request.WorkUnit)
	if binding.Stage != DevelopmentPrepare || binding.Round != 1 {
		t.Fatal(binding)
	}
	return r, parkAndReleasePrepare(t, r, *claim.Request, "prepare-budget"), items[0].Analysis.WorkUnit
}

func mustQueryBundle(t *testing.T, r Root, project ProjectKey, goal GoalID) GoalBundle {
	t.Helper()
	b, err := r.QueryBundle(context.Background(), project, goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestIntegrationConflictReprepareBudgetReentry(t *testing.T) {
	r, c, analysis := conflictReentryFixture(t)
	out, err := r.ReenterIntegration(context.Background(), c)
	if err != nil {
		t.Fatalf("accepted conflict reprepare cannot reenter after settled budget park: %v", err)
	}
	r = reopenDevelopmentDatabase(t, r)
	replay, err := r.ReenterIntegration(context.Background(), c)
	if err != nil || !reflect.DeepEqual(out, replay) {
		t.Fatal(replay, err)
	}
	if err := r.Initialize(context.Background(), RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	assertConflictReentryTopology(t, r, out.Prepare, analysis, 1)
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "reentry-prepare"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != out.Prepare || claim.Request.Integration.Round != 1 {
		t.Fatal(claim, err)
	}
	// The prerequisite must survive more than one approved budget reentry.
	nextCommand := parkAndReleasePrepare(t, r, *claim.Request, "second-budget")
	second, err := r.ReenterIntegration(context.Background(), nextCommand)
	if err != nil {
		t.Fatal(err)
	}
	finishConflictReentryReview(t, r, second, analysis)
}

func TestConflictRepairBindingsIgnoreSameRoundSiblingReview(t *testing.T) {
	g := integrationBundle("p", "repo/main", 0).Tasks[0].Workflow
	appendSameRoundIntegrationAttempt(&g, "stale", 1)
	nodes, edges, err := developmentOperationalAttempt("fresh", 1, "main")
	if err != nil {
		t.Fatal(err)
	}
	bindings, err := developmentAttemptBindings(g, DevelopmentExpansionPlan{AddUnits: nodes, AddEdges: edges}, WorkID(DevelopmentPrepare))
	if err != nil {
		t.Fatal(err)
	}
	for _, edge := range bindings {
		if edge.Input == "specification" && edge.From != "seed" {
			t.Fatal("stale same-round review supplied specification", edge)
		}
	}
}

func finishConflictReentryReview(t *testing.T, r Root, reentry IntegrationReentryReceipt, analysis WorkID) {
	t.Helper()
	binding := reviewFixtureBinding()
	binding.Candidate = ReviewCandidateReference{Object: "fresh-candidate", Digest: sha256.Sum256([]byte("fresh-candidate"))}
	binding.Head, binding.Commit, binding.Tree = strings.Repeat("d", 40), strings.Repeat("e", 40), strings.Repeat("f", 40)
	binding.Gate = ReviewGateReference{Path: "fresh-gate", Digest: sha256.Sum256([]byte("fresh-gate"))}
	producers := make(map[string]string)
	for _, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview} {
		claim, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "fresh-" + string(stage)})
		if err != nil || claim.Request == nil || claim.Request.Integration.Round != 1 {
			t.Fatal(claim, err)
		}
		q := *claim.Request
		for port, run := range producers {
			if q.Inputs[port].ProducerRun != run {
				t.Fatal("stale binding", stage, port, q.Inputs)
			}
		}
		result := freshReentryStageResult(q, stage, binding)
		producers[result.Outputs[0].Port] = q.RunID
		joinExecutionFixture(t, r, result.Project, result.RunID)
		if _, err := r.SettleDevelopment(context.Background(), result, developmentApplication(t, r, result)); err != nil {
			t.Fatal(stage, err)
		}
	}
	assertConflictReentryTopology(t, r, reentry.Prepare, analysis, 1)
}

func assertConflictReentryTopology(t *testing.T, r Root, prepare, analysis WorkID, round uint32) {
	t.Helper()
	b, err := r.QueryBundle(context.Background(), "p", "goal-id", 0)
	if err != nil {
		t.Fatal(err)
	}
	var preserved bool
	for _, edge := range b.Tasks[0].Workflow.Requirements {
		if edge.From == analysis && edge.To == prepare && edge.Kind == RequiresSuccess {
			preserved = true
		}
		if edge.Input == "review" && edge.Kind == Consumes {
			to, _ := developmentBinding(b.Tasks[0].Workflow, edge.To)
			from, _ := developmentBinding(b.Tasks[0].Workflow, edge.From)
			if to.Round == round && from.Round != round {
				t.Fatal("stale review publication binding", edge)
			}
		}
	}
	if !preserved {
		t.Fatal("authenticated analysis prerequisite discarded")
	}
}

func freshReentryStageResult(q ExecutionRequest, stage DevelopmentStage, binding ReviewBinding) SettleCommand {
	outcome := map[DevelopmentStage]DevelopmentOutcome{DevelopmentPrepare: DevelopmentClean, DevelopmentGate: DevelopmentGatePassed, DevelopmentReview: DevelopmentReviewPassed}[stage]
	result := developmentStageResult(q, stage, outcome, "accepted-fresh-"+string(stage))
	result.Completion = &CompletionEvidence{Commit: binding.Commit, Tree: binding.Tree, Evidence: []string{binding.Candidate.Object}}
	switch stage {
	case DevelopmentPrepare:
		result.Outputs[0].Payload = canonicalJSON(struct{ Candidate ReviewCandidateReference }{binding.Candidate})
	case DevelopmentGate:
		result.Outputs[0].Payload = canonicalJSON(ReviewGateEvidence{Binding: binding, Outcome: "pass"})
	case DevelopmentReview:
		result.Outputs[0].Payload = canonicalJSON(ReviewVerdict{Binding: binding, Verdict: DevelopmentReviewPassed, Findings: []ReviewFinding{}})
		result.ReviewIntegration = reviewIntegrationFixture(q, binding)
	}
	result.Outputs[0].Digest = sha256.Sum256(result.Outputs[0].Payload)
	return result
}
