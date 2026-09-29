package flow

import (
	"crypto/sha256"
	"encoding/json"
	"slices"
	"strings"
)

// DevelopmentReviewSubmission is the typed Studio result consumed by the
// development workflow. Provider request and prompt details stay outside Flow.
type DevelopmentReviewSubmission struct {
	Contract          string
	Verdict           string
	Findings          []string
	LearningDecisions []LearningCandidateDecision
}

// DevelopmentPrepareEvidence is the validated Studio preparation result. Flow
// assigns its business outcome and output envelope from this typed evidence.
type DevelopmentPrepareEvidence struct {
	Candidate        *ReviewCandidateReference    `json:",omitempty"`
	Conflict         *ConflictReference           `json:",omitempty"`
	ConflictEvidence *IntegrationConflictEvidence `json:",omitempty"`
}

// DevelopmentFinalizationEvidence is normalized trusted executor evidence.
// Flow owns the workflow-specific output shape; Bridge only authenticates and
// converts the Studio receipt into these opaque immutable values.
type DevelopmentFinalizationEvidence struct {
	Implementation   DevelopmentImplementationReference
	Result           string
	SubmissionDigest [32]byte
}

type DevelopmentImplementationReference struct {
	Object string
	Digest [32]byte
}

type prerequisiteResolution struct {
	Implementation   DevelopmentImplementationReference
	Result           string
	SubmissionDigest [32]byte
}

// CompleteDevelopmentSubmissionResult accepts the Studio-sealed model submission.
// It is not an implementation Artifact; only the deterministic finalizer emits one.
func CompleteDevelopmentSubmissionResult(base SettleCommand, q ExecutionRequest, stage DevelopmentStage, value any) (SettleCommand, error) {
	switch stage {
	case DevelopmentImplement:
	case DevelopmentFix:
	default:
		return base, ErrDevelopmentContract
	}
	return completeDevelopmentResult(base, q, stage, DevelopmentSubmitted, value)
}

func CompleteDevelopmentFinalizationResult(base SettleCommand, q ExecutionRequest, node WorkUnit, evidence DevelopmentFinalizationEvidence) (SettleCommand, error) {
	if blank(evidence.Implementation.Object) || evidence.Implementation.Digest == [32]byte{} {
		return base, ErrInvalidResult
	}
	var value any = evidence.Implementation
	if node.PrerequisiteWork != nil {
		if blank(evidence.Result) || evidence.SubmissionDigest == [32]byte{} {
			return base, ErrInvalidResult
		}
		value = prerequisiteResolution{
			Implementation:   evidence.Implementation,
			Result:           evidence.Result,
			SubmissionDigest: evidence.SubmissionDigest,
		}
	}
	return completeDevelopmentResult(base, q, DevelopmentFinalize, DevelopmentFinalized, value)
}

// CompleteDevelopmentPrepareResult owns clean/conflict interpretation. The
// Bridge supplies only normalized evidence from the Studio executor.
func CompleteDevelopmentPrepareResult(base SettleCommand, q ExecutionRequest, evidence DevelopmentPrepareEvidence) (SettleCommand, error) {
	var outcome DevelopmentOutcome
	switch {
	case evidence.Candidate != nil && evidence.Conflict == nil && evidence.ConflictEvidence == nil:
		if blank(evidence.Candidate.Object) || evidence.Candidate.Digest == [32]byte{} {
			return base, ErrInvalidResult
		}
		outcome = DevelopmentClean
	case evidence.Candidate == nil && evidence.Conflict != nil && evidence.ConflictEvidence != nil:
		if evidence.ConflictEvidence.Reference != *evidence.Conflict || evidence.ConflictEvidence.PreparationRun != q.RunID || !validConflictEvidence(*evidence.ConflictEvidence) {
			return base, ErrInvalidResult
		}
		outcome = DevelopmentConflict
	default:
		return base, ErrInvalidResult
	}
	return completeDevelopmentResult(base, q, DevelopmentPrepare, outcome, evidence)
}

// CompleteDevelopmentHeadChangeResult accepts only original dispatch evidence
// that proves publication did not start. Durable intent binding is rechecked by
// settlement before any result or graph revision is written.
func CompleteDevelopmentHeadChangeResult(base SettleCommand, q ExecutionRequest, evidence IntegrationHeadChangeEvidence) (SettleCommand, error) {
	if !evidence.NotStarted {
		return base, ErrIntegrationReconciliationRequired
	}
	if blank(evidence.Intent) || blank(evidence.Reservation) || blank(evidence.IntegrationGitTargetKey) || !strings.HasPrefix(evidence.IntegrationBranchRef, "refs/heads/") || !reviewObjectID(evidence.ObservedHead) || evidence.ObservedHead == evidence.Binding.Head || !validReviewBinding(evidence.Binding) {
		return base, ErrInvalidResult
	}
	base.Completion = &CompletionEvidence{Commit: evidence.Binding.Commit, Tree: evidence.Binding.Tree, Evidence: []string{evidence.Intent}}
	return completeDevelopmentResult(base, q, DevelopmentPublish, DevelopmentHeadChanged, evidence)
}

// CompleteDevelopmentGateResult interprets a verified gate receipt. Operational
// failure is not a business outcome and remains on the ordinary failure path.
func CompleteDevelopmentGateResult(base SettleCommand, q ExecutionRequest, evidence ReviewGateEvidence) (SettleCommand, error) {
	base.Completion = &CompletionEvidence{Commit: evidence.Binding.Commit, Tree: evidence.Binding.Tree, Evidence: []string{evidence.Binding.Gate.Path}}
	var outcome DevelopmentOutcome
	switch evidence.Outcome {
	case "pass":
		outcome = DevelopmentGatePassed
	case "hard_violation":
		outcome = DevelopmentGateViolation
	default:
		return base, ErrInvalidResult
	}
	return completeDevelopmentResult(base, q, DevelopmentGate, outcome, evidence)
}

// CompleteDevelopmentReviewResult owns verdict meaning and finding validation.
// Bridge only converts the Studio response into this typed submission.
func CompleteDevelopmentReviewResult(base SettleCommand, q ExecutionRequest, gate ReviewGateEvidence, submission DevelopmentReviewSubmission) (SettleCommand, error) {
	if submission.Contract != "findings_and_verdict" || !validReviewBinding(gate.Binding) {
		return base, ErrInvalidResult
	}
	candidates, err := validateLearningCandidates(gate.LearningCandidates)
	if err != nil {
		return base, err
	}
	verdict := ReviewVerdict{Binding: gate.Binding, Findings: []ReviewFinding{}, LearningDecisions: bindLearningDecisions(candidates, submission.LearningDecisions, gate.PolicyDigest)}
	switch submission.Verdict {
	case "pass":
		if len(submission.Findings) != 0 {
			return base, ErrInvalidResult
		}
		verdict.Verdict = DevelopmentReviewPassed
	case "fail":
		if len(submission.Findings) == 0 {
			return base, ErrInvalidResult
		}
		verdict.Verdict = DevelopmentChangesRequested
		for _, raw := range submission.Findings {
			finding, err := DecodeReviewFinding([]byte(raw))
			if err != nil {
				return base, err
			}
			verdict.Findings = append(verdict.Findings, finding)
		}
	default:
		return base, ErrInvalidResult
	}
	raw, err := json.Marshal(verdict)
	if err != nil || validateReviewVerdict(raw, string(verdict.Verdict), gate) != nil {
		return base, ErrInvalidResult
	}
	return completeDevelopmentResult(base, q, DevelopmentReview, verdict.Verdict, verdict)
}

func bindLearningDecisions(candidates map[string]LearningCandidateReference, decisions []LearningCandidateDecision, policy string) []LearningCandidateDecision {
	bound := make([]LearningCandidateDecision, 0, len(decisions))
	seen := make(map[string]bool, len(decisions))
	for _, decision := range decisions {
		candidate, ok := candidates[decision.ID]
		if !ok || seen[decision.ID] || decision.CandidateDigest != candidate.CandidateDigest || decision.EvidenceDigest != candidate.EvidenceDigest {
			continue
		}
		seen[decision.ID] = true
		decision.PolicyDigest = policy
		decision.Candidate = slices.Clone(candidate.Candidate)
		decision.Visibility = candidate.Visibility
		if decision.Decision == LearningAccepted && !candidate.PublicationAuthorized {
			decision.Decision = LearningNeedsEvidence
		}
		bound = append(bound, decision)
	}
	return bound
}

func completeDevelopmentResult(base SettleCommand, q ExecutionRequest, stage DevelopmentStage, outcome DevelopmentOutcome, value any) (SettleCommand, error) {
	contract, err := DevelopmentContract(stage)
	if err != nil || len(contract.Outputs) != 1 || !slices.Contains(contract.Outcomes, outcome) {
		return base, ErrDevelopmentContract
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return base, err
	}
	sources := make([]string, 0, len(q.Inputs))
	for _, input := range q.Inputs {
		if input.Project != q.Project || input.ID == "" {
			return base, ErrInvalidResult
		}
		sources = append(sources, input.ID)
	}
	slices.Sort(sources)
	sources = slices.Compact(sources)
	base.Class, base.EffectState, base.Outcome = "success", "settled", string(outcome)
	port := contract.Outputs[0]
	base.Outputs = []ArtifactOutput{{Port: port.Name, Type: port.Type, Payload: raw, Digest: sha256.Sum256(raw), Sources: sources}}
	return base, nil
}

// DevelopmentWorkflowApplication binds a pure workflow plan to the current
// graph's immutable Artifact producers. It performs no lifecycle write.
func DevelopmentWorkflowApplication(g WorkflowSpecification, source WorkID, plan DevelopmentExpansionPlan, assignment WorkID) (DevelopmentExpansionApplication, error) {
	application := DevelopmentExpansionApplication{Plan: plan}
	if source != plan.Source {
		return application, ErrDevelopmentExpansion
	}
	producers := map[string]WorkID{"assignment": assignment}
	if plan.Triage != "" {
		producers["assignment"] = plan.Triage
	}
	for _, name := range []string{"specification", "target", "implementation"} {
		producers[name] = developmentArtifactProducer(g, source, name, map[WorkID]bool{})
	}
	for _, node := range plan.AddUnits {
		contract, err := DevelopmentContract(node.Stage)
		if err != nil {
			return application, err
		}
		for _, input := range contract.Inputs {
			from := producers[input.Name]
			if from == "" {
				return application, ErrDevelopmentExpansion
			}
			application.Bindings = append(application.Bindings, WorkDependency{From: from, To: node.ID, Kind: Consumes, Input: input.Name, Output: input.Name})
		}
		for _, output := range contract.Outputs {
			producers[output.Name] = node.ID
		}
	}
	return application, nil
}

func developmentArtifactProducer(g WorkflowSpecification, node WorkID, input string, seen map[WorkID]bool) WorkID {
	if seen[node] {
		return ""
	}
	seen[node] = true
	for _, edge := range g.Requirements {
		if edge.To == node && edge.Kind == Consumes && edge.Input == input {
			return edge.From
		}
	}
	for _, edge := range g.Requirements {
		if edge.To == node && edge.Kind == Consumes {
			if producer := developmentArtifactProducer(g, edge.From, input, seen); producer != "" {
				return producer
			}
		}
	}
	return ""
}
