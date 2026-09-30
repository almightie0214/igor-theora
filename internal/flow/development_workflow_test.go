package flow

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
)

func developmentWorkflowFixture() (ExecutionRequest, SettleCommand, ReviewBinding) {
	q := ExecutionRequest{Project: "project", RunID: "run", Epoch: 2, ClaimToken: "claim", Inputs: map[string]ArtifactBinding{
		"implementation": {Project: "project", ID: "implementation-artifact"},
		"gate":           {Project: "project", ID: "gate-artifact"},
	}}
	return q, SettleCommand{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}, reviewFixtureBinding()
}

func TestDevelopmentWorkflowInterpretsPrepareAndPublishResults(t *testing.T) {
	q, base, binding := developmentWorkflowFixture()
	prepare, err := CompleteDevelopmentPrepareResult(base, q, DevelopmentPrepareEvidence{Candidate: new(binding.Candidate)})
	if err != nil || prepare.Outcome != string(DevelopmentClean) {
		t.Fatalf("prepare result: %+v %v", prepare, err)
	}
	conflict := IntegrationConflictEvidence{PreparationRun: q.RunID, IntegrationBranchRef: "refs/heads/main", Head: binding.Head, ImplementationCommit: binding.Commit, MergeBases: []string{binding.Head}, Strategy: "ort", Effect: "quarantined", Reference: ConflictReference{Object: "conflict", Digest: [32]byte{1}}}
	prepare, err = CompleteDevelopmentPrepareResult(base, q, DevelopmentPrepareEvidence{Conflict: new(conflict.Reference), ConflictEvidence: &conflict})
	if err != nil || prepare.Outcome != string(DevelopmentConflict) {
		t.Fatalf("prepare conflict result: %+v %v", prepare, err)
	}
	headChange := IntegrationHeadChangeEvidence{Intent: "intent", Reservation: "reservation", Binding: binding, IntegrationGitTargetKey: "target", IntegrationBranchRef: "refs/heads/main", ObservedHead: binding.Commit, NotStarted: true}
	publish, err := CompleteDevelopmentHeadChangeResult(base, q, headChange)
	if err != nil || publish.Outcome != string(DevelopmentHeadChanged) {
		t.Fatalf("head change result: %+v %v", publish, err)
	}
}

func TestDevelopmentWorkflowInterpretsReviewAndGateResults(t *testing.T) {
	q, base, binding := developmentWorkflowFixture()
	finding := `{"ID":"finding","Severity":"P1","Path":"internal/flow/development.go","StartLine":1,"EndLine":1,"Summary":"wrong branch","Detail":"the result selects the wrong successor"}`
	review, err := CompleteDevelopmentReviewResult(base, q, ReviewGateEvidence{Binding: binding, Outcome: "pass"}, DevelopmentReviewSubmission{
		Contract: "findings_and_verdict", Verdict: "fail", Findings: []string{finding},
	})
	if err != nil || review.Outcome != string(DevelopmentChangesRequested) {
		t.Fatalf("review result: %+v %v", review, err)
	}
	var verdict ReviewVerdict
	if err := json.Unmarshal(review.Outputs[0].Payload, &verdict); err != nil || verdict.Verdict != DevelopmentChangesRequested || len(verdict.Findings) != 1 {
		t.Fatalf("review payload: %+v %v", verdict, err)
	}
	if got := review.Outputs[0].Sources; !reflect.DeepEqual(got, []string{"gate-artifact", "implementation-artifact"}) {
		t.Fatalf("review sources: %v", got)
	}

	gate, err := CompleteDevelopmentGateResult(base, q, ReviewGateEvidence{Binding: binding, Outcome: "hard_violation"})
	if err != nil || gate.Outcome != string(DevelopmentGateViolation) {
		t.Fatalf("gate result: %+v %v", gate, err)
	}
	if _, err := CompleteDevelopmentGateResult(base, q, ReviewGateEvidence{Binding: binding, Outcome: "operational_failure"}); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("operational gate became a workflow success: %v", err)
	}
}

func TestDevelopmentWorkflowBindsLearningDecisionsIndependently(t *testing.T) {
	q, base, binding := developmentWorkflowFixture()
	candidate := LearningCandidateReference{ID: "learning-one", CandidateDigest: [32]byte{1}, EvidenceDigest: [32]byte{2}, Visibility: "shared", Candidate: []byte(`{"lesson":"one"}`), PublicationAuthorized: true}
	gate := ReviewGateEvidence{Binding: binding, Outcome: "pass", PolicyDigest: "policy", LearningCandidates: []LearningCandidateReference{candidate}}
	review, err := CompleteDevelopmentReviewResult(base, q, gate, DevelopmentReviewSubmission{
		Contract: "findings_and_verdict", Verdict: "pass", Findings: []string{},
		LearningDecisions: []LearningCandidateDecision{{ID: candidate.ID, CandidateDigest: candidate.CandidateDigest, EvidenceDigest: candidate.EvidenceDigest, Decision: LearningRejected}},
	})
	if err != nil || review.Outcome != string(DevelopmentReviewPassed) {
		t.Fatalf("review result: %+v %v", review, err)
	}
	var verdict ReviewVerdict
	if err = json.Unmarshal(review.Outputs[0].Payload, &verdict); err != nil || len(verdict.LearningDecisions) != 1 || verdict.LearningDecisions[0].PolicyDigest != gate.PolicyDigest {
		t.Fatalf("learning decision binding: %+v %v", verdict, err)
	}

	bad := candidate
	bad.EvidenceDigest[0]++
	dropped, err := CompleteDevelopmentReviewResult(base, q, gate, DevelopmentReviewSubmission{Contract: "findings_and_verdict", Verdict: "pass", Findings: []string{}, LearningDecisions: []LearningCandidateDecision{{ID: bad.ID, CandidateDigest: bad.CandidateDigest, EvidenceDigest: bad.EvidenceDigest, Decision: LearningAccepted}}})
	verdict = ReviewVerdict{}
	if err != nil || json.Unmarshal(dropped.Outputs[0].Payload, &verdict) != nil || len(verdict.LearningDecisions) != 0 {
		t.Fatalf("mutated optional evidence changed core verdict: %+v %v", verdict, err)
	}
}

func TestDevelopmentWorkflowDowngradesUnauthorizedLearningAccept(t *testing.T) {
	q, base, binding := developmentWorkflowFixture()
	candidate := LearningCandidateReference{ID: "learning-one", CandidateDigest: [32]byte{1}, EvidenceDigest: [32]byte{2}, Visibility: "private", Candidate: []byte(`{"lesson":"one"}`)}
	gate := ReviewGateEvidence{Binding: binding, Outcome: "pass", PolicyDigest: "policy", LearningCandidates: []LearningCandidateReference{candidate}}
	privateResult, err := CompleteDevelopmentReviewResult(base, q, gate, DevelopmentReviewSubmission{Contract: "findings_and_verdict", Verdict: "pass", Findings: []string{}, LearningDecisions: []LearningCandidateDecision{{ID: candidate.ID, CandidateDigest: candidate.CandidateDigest, EvidenceDigest: candidate.EvidenceDigest, Decision: LearningAccepted}}})
	var verdict ReviewVerdict
	if err != nil || json.Unmarshal(privateResult.Outputs[0].Payload, &verdict) != nil || len(verdict.LearningDecisions) != 1 || verdict.LearningDecisions[0].Decision != LearningNeedsEvidence {
		t.Fatalf("private candidate did not fail open as needs_evidence: %+v %v", verdict, err)
	}
	if _, err = CompleteDevelopmentReviewResult(base, q, gate, DevelopmentReviewSubmission{Contract: "findings_and_verdict", Verdict: "pass", Findings: []string{}, LearningDecisions: []LearningCandidateDecision{{ID: candidate.ID, CandidateDigest: candidate.CandidateDigest, EvidenceDigest: candidate.EvidenceDigest, Decision: LearningNeedsEvidence}}}); err != nil {
		t.Fatalf("needs-evidence decision changed code verdict: %v", err)
	}
}

func TestDevelopmentWorkflowLeavesMissingLearningDecisionUnreviewed(t *testing.T) {
	q, base, binding := developmentWorkflowFixture()
	candidate := LearningCandidateReference{ID: "learning-one", CandidateDigest: [32]byte{1}, EvidenceDigest: [32]byte{2}, Visibility: "shared", Candidate: []byte(`{"lesson":"one"}`), PublicationAuthorized: true}
	gate := ReviewGateEvidence{Binding: binding, Outcome: "pass", PolicyDigest: "policy", LearningCandidates: []LearningCandidateReference{candidate}}
	missing, err := CompleteDevelopmentReviewResult(base, q, gate, DevelopmentReviewSubmission{Contract: "findings_and_verdict", Verdict: "pass", Findings: []string{}, LearningDecisions: []LearningCandidateDecision{}})
	if err != nil {
		t.Fatal("missing decision should remain unreviewed", err)
	}
	var verdict ReviewVerdict
	if err = json.Unmarshal(missing.Outputs[0].Payload, &verdict); err != nil || len(verdict.LearningDecisions) != 0 {
		t.Fatalf("missing decision was invented: %+v %v", verdict, err)
	}
}

func TestDevelopmentWorkflowRejectsMalformedDeterministicEvidence(t *testing.T) {
	q := ExecutionRequest{Project: "project", RunID: "run"}
	binding := reviewFixtureBinding()
	if _, err := CompleteDevelopmentPrepareResult(SettleCommand{}, q, DevelopmentPrepareEvidence{}); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("accepted empty prepare evidence: %v", err)
	}
	if _, err := CompleteDevelopmentPrepareResult(SettleCommand{}, q, DevelopmentPrepareEvidence{Candidate: new(binding.Candidate), Conflict: new(ConflictReference{Object: "conflict", Digest: [32]byte{1}})}); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("accepted ambiguous prepare evidence: %v", err)
	}
	if _, err := CompleteDevelopmentHeadChangeResult(SettleCommand{}, q, IntegrationHeadChangeEvidence{NotStarted: false}); !errors.Is(err, ErrIntegrationReconciliationRequired) {
		t.Fatalf("accepted head change without not-started evidence: %v", err)
	}
}

func TestDevelopmentWorkflowRejectsMalformedReviewSubmission(t *testing.T) {
	q := ExecutionRequest{Project: "project", RunID: "run"}
	binding := reviewFixtureBinding()
	for _, submission := range []DevelopmentReviewSubmission{
		{Contract: "implementation_result", Verdict: "pass", Findings: []string{}},
		{Contract: "findings_and_verdict", Verdict: "pass", Findings: []string{`{"ID":"hidden"}`}},
		{Contract: "findings_and_verdict", Verdict: "fail", Findings: []string{}},
		{Contract: "findings_and_verdict", Verdict: "unknown", Findings: []string{}},
		{Contract: "findings_and_verdict", Verdict: "fail", Findings: []string{"unstructured finding"}},
		{Contract: "findings_and_verdict", Verdict: "fail", Findings: []string{`{"ID":"finding","ID":"duplicate","Severity":"P2","Path":"x.go","StartLine":1,"EndLine":1,"Summary":"bug","Detail":"fix"}`}},
		{Contract: "findings_and_verdict", Verdict: "fail", Findings: []string{`{"ID":"finding","Severity":"P2","Path":"../x.go","StartLine":1,"EndLine":1,"Summary":"bug","Detail":"fix"}`}},
	} {
		if _, err := CompleteDevelopmentReviewResult(SettleCommand{}, q, ReviewGateEvidence{Binding: binding, Outcome: "pass"}, submission); !errors.Is(err, ErrInvalidResult) {
			t.Fatalf("accepted malformed submission %+v: %v", submission, err)
		}
	}
}

func TestDevelopmentRepairRoundFollowsWorkflowDefinition(t *testing.T) {
	sources := []struct {
		stage   DevelopmentStage
		outcome DevelopmentOutcome
	}{
		{DevelopmentReview, DevelopmentChangesRequested},
		{DevelopmentGate, DevelopmentGateViolation},
	}
	for _, source := range sources {
		t.Run(string(source.stage), func(t *testing.T) {
			assertDevelopmentRoundFollowsDefinition(t, source.stage, source.outcome)
		})
	}
}

func assertDevelopmentRoundFollowsDefinition(t *testing.T, source DevelopmentStage, expected DevelopmentOutcome) {
	t.Helper()
	entry, err := developmentOutcomeTo(source, DevelopmentFix)
	nodes, edges, roundErr := developmentRound("repair", DevelopmentExpansionWork{ID: "source", Stage: source, Round: 1, BranchID: "branch"}, DevelopmentFix)
	if err != nil || roundErr != nil || entry != expected || len(nodes) == 0 || len(edges) != len(nodes)-1 {
		t.Fatalf("%s entry: outcome=%s nodes=%+v edges=%+v errors=%v/%v", source, entry, nodes, edges, err, roundErr)
	}
	for i, edge := range edges {
		definition, err := developmentDefinition(nodes[i].Stage)
		decision, ok := definition.Decisions[DevelopmentOutcome(edge.Outcome)]
		if err != nil || !ok || decision.Next != nodes[i+1].Stage || edge.From != nodes[i].ID || edge.To != nodes[i+1].ID {
			t.Fatalf("edge %d diverged from %s definition: %+v %+v %v", i, nodes[i].Stage, edge, decision, err)
		}
	}
	last, err := developmentDefinition(nodes[len(nodes)-1].Stage)
	if err != nil || !last.Contract.CompletionLeaf {
		t.Fatalf("repair path did not end at completion leaf: %+v %v", nodes, err)
	}
}

func TestDevelopmentWorkflowBuildsExpansionBindings(t *testing.T) {
	r, c := developmentSettlementFixture(t)
	application := developmentApplication(t, r, c)
	if len(application.Bindings) == 0 {
		t.Fatalf("application: %+v", application)
	}
	for _, edge := range application.Bindings {
		if edge.Kind != Consumes || edge.To == "" || edge.From == "" || edge.Input == "" {
			t.Fatalf("unbound workflow input: %+v", edge)
		}
	}
}

func TestDevelopmentWorkflowDefinitionDrivesExecutionRequirements(t *testing.T) {
	want := map[DevelopmentStage]WorkContract{
		DevelopmentImplement: {Kind: "agent", Stage: DevelopmentImplement, Role: "implementer", Output: "implementation_result"},
		DevelopmentPrepare:   {Kind: "deterministic", Stage: DevelopmentPrepare},
		DevelopmentGate:      {Kind: "deterministic", Stage: DevelopmentGate},
		DevelopmentReview:    {Kind: "agent", Stage: DevelopmentReview, Role: "reviewer", Output: "findings_and_verdict"},
		DevelopmentFix:       {Kind: "agent", Stage: DevelopmentFix, Role: "fixer", Output: "revised_artifact"},
		DevelopmentPublish:   {Kind: "deterministic", Stage: DevelopmentPublish},
	}
	for stage, work := range want {
		definition, err := developmentDefinition(stage)
		contract, contractErr := DevelopmentContract(stage)
		if err != nil || contractErr != nil || definition.Work != work || !reflect.DeepEqual(definition.Contract, contract) {
			t.Fatalf("%s definition diverged: %+v %+v %v %v", stage, definition, contract, err, contractErr)
		}
		for _, outcome := range contract.Outcomes {
			if _, ok := definition.Decisions[outcome]; !ok {
				t.Fatalf("%s outcome %s has no workflow decision", stage, outcome)
			}
		}
		if !contract.CompletionLeaf && !slices.Contains(contract.Outcomes, definition.Advance) {
			t.Fatalf("%s has no declared advance outcome: %s", stage, definition.Advance)
		}
	}
}

func TestDevelopmentWorkflowSettlementReplayDoesNotConsumeAnotherRound(t *testing.T) {
	r, command := developmentSettlementFixture(t)
	first, err := r.SettleDevelopmentResult(t.Context(), command, "seed")
	if err != nil || first.Expansion == nil {
		t.Fatalf("fresh settlement: %+v %v", first, err)
	}
	r = reopenDevelopmentDatabase(t, r)
	command.CommandID = "review-result-replay"
	replay, err := r.SettleDevelopmentResult(t.Context(), command, "changed-assignment")
	if err != nil || !reflect.DeepEqual(first, replay) {
		t.Fatalf("replay replanned workflow: %+v %v", replay, err)
	}
	bundle, err := r.QueryBundle(t.Context(), command.Project, "goal-id", 0)
	if err != nil || bundle.Tasks[0].Workflow.WorkflowRun != first.Expansion.WorkflowRun {
		t.Fatalf("replay changed workflow identity: %+v %v", bundle.Tasks[0].Workflow.WorkflowRun, err)
	}
}
