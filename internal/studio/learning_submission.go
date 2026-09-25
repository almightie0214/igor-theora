package studio

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	MaxLearningCandidates     = 3
	MaxLearningCandidateBytes = 16 * 1024
	MaxLearningSidecarBytes   = 64 * 1024
	MaxLearningUseRefs        = 16
	MaxLearningDiagnostics    = MaxLearningCandidates + MaxLearningUseRefs + 2
)

type LearningCandidate struct {
	Lesson              string   `json:"lesson"`
	When                string   `json:"when"`
	Action              string   `json:"action"`
	Limits              string   `json:"limits"`
	EvidenceRefs        []string `json:"evidence_refs"`
	CounterevidenceRefs []string `json:"counterevidence_refs"`
}

type LearningReviewDecision struct {
	ID              string   `json:"id"`
	CandidateDigest [32]byte `json:"candidate_digest"`
	EvidenceDigest  [32]byte `json:"evidence_digest"`
	Decision        string   `json:"decision"`
}

var learningReviewDecisionSchema = []submissionField{
	{"id", "sealed learning candidate ID"}, {"candidate_digest", "exact candidate digest"},
	{"evidence_digest", "exact evidence-set digest"}, {"decision", "accept, reject, or needs_evidence"},
}

func validateLearningReviewDecisions(decisions []LearningReviewDecision) error {
	seen := make(map[string]bool, len(decisions))
	for i, decision := range decisions {
		path := fmt.Sprintf("$.learning_decisions[%d]", i)
		if !validKey(decision.ID) || decision.CandidateDigest == [32]byte{} || decision.EvidenceDigest == [32]byte{} || seen[decision.ID] {
			return invalidSubmission(path, "one exact sealed candidate binding", "candidate decision binding is missing, duplicated, or invalid")
		}
		if decision.Decision != "accept" && decision.Decision != "reject" && decision.Decision != "needs_evidence" {
			return invalidSubmission(path+".decision", "accept, reject, or needs_evidence", "unsupported learning decision")
		}
		seen[decision.ID] = true
	}
	return nil
}

// LearningSidecarDiagnostic records only a bounded reason and the exact response
// digest. Malformed optional payload bytes are not copied into the terminal result.
type LearningSidecarDiagnostic struct {
	Path           string
	Reason         string
	ResponseDigest [32]byte
}

type LearningCandidateBinding struct {
	ID                   string
	Digest               [32]byte
	SourceResponseDigest [32]byte
	Visibility           Visibility
}

type LearningUseBinding struct {
	ID                   string
	SourceResponseDigest [32]byte
	SourceReference      string
}

var learningCandidateSchema = []submissionField{
	{"lesson", "non-empty string"}, {"when", "non-empty string"},
	{"action", "non-empty string"}, {"limits", "non-empty string"},
	{"evidence_refs", "non-empty array of owner-issued source references"},
	{"counterevidence_refs", "array of owner-issued source references"},
}

func detachLearningSidecars(canonical []byte, contract string) ([]byte, []LearningCandidate, []string, []LearningReviewDecision, []LearningSidecarDiagnostic, error) {
	if contract != "implementation_result" && contract != "revised_artifact" && contract != "findings_and_verdict" {
		return canonical, nil, nil, nil, nil, nil
	}
	_, fields, err := decodeCanonicalSubmissionFields(canonical, "$", false, roleSubmissionSchema)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	responseDigest := sha256.Sum256(canonical)
	var candidates []LearningCandidate
	var useRefs []string
	var decisions []LearningReviewDecision
	var diagnostics []LearningSidecarDiagnostic
	if raw, ok := fields["learning_candidates"]; ok {
		delete(fields, "learning_candidates")
		candidates, diagnostics = decodeLearningCandidates(raw, responseDigest)
	}
	if raw, ok := fields["learning_use_refs"]; ok {
		delete(fields, "learning_use_refs")
		var issues []LearningSidecarDiagnostic
		useRefs, issues = decodeLearningUseRefs(raw, responseDigest)
		diagnostics = append(diagnostics, issues...)
	}
	if raw, ok := fields["learning_decisions"]; ok {
		delete(fields, "learning_decisions")
		var issues []LearningSidecarDiagnostic
		decisions, issues = decodeLearningReviewDecisions(raw, responseDigest)
		diagnostics = append(diagnostics, issues...)
	}
	core, err := json.Marshal(fields)
	return core, candidates, useRefs, decisions, diagnostics, err
}

func decodeLearningReviewDecisions(raw json.RawMessage, digest [32]byte) ([]LearningReviewDecision, []LearningSidecarDiagnostic) {
	if len(raw) > MaxLearningSidecarBytes {
		return nil, learningDiagnostic("$.learning_decisions", "section exceeds 64 KiB", digest)
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil || items == nil || len(items) > MaxLearningCandidates {
		return nil, learningDiagnostic("$.learning_decisions", "section must contain at most three decisions", digest)
	}
	var out []LearningReviewDecision
	var diagnostics []LearningSidecarDiagnostic
	seen := make(map[string]bool, len(items))
	for i, item := range items {
		path := fmt.Sprintf("$.learning_decisions[%d]", i)
		_, fields, err := decodeCanonicalSubmissionFields(item, path, true, learningReviewDecisionSchema)
		if err == nil {
			err = validateSubmissionFields(fields, path, learningReviewDecisionSchema)
		}
		var decision LearningReviewDecision
		if err == nil {
			err = json.Unmarshal(item, &decision)
		}
		if err == nil {
			err = validateLearningReviewDecisions([]LearningReviewDecision{decision})
		}
		if err == nil && seen[decision.ID] {
			err = fmt.Errorf("candidate decision is duplicated")
		}
		if err != nil {
			diagnostics = append(diagnostics, LearningSidecarDiagnostic{Path: path, Reason: err.Error(), ResponseDigest: digest})
			continue
		}
		seen[decision.ID] = true
		out = append(out, decision)
	}
	return out, diagnostics
}

func decodeLearningCandidates(raw json.RawMessage, digest [32]byte) ([]LearningCandidate, []LearningSidecarDiagnostic) {
	if len(raw) > MaxLearningSidecarBytes {
		return nil, learningDiagnostic("$.learning_candidates", "section exceeds 64 KiB", digest)
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil || items == nil {
		return nil, learningDiagnostic("$.learning_candidates", "section must be an array", digest)
	}
	if len(items) > MaxLearningCandidates {
		return nil, learningDiagnostic("$.learning_candidates", "section contains more than three candidates", digest)
	}
	out := make([]LearningCandidate, 0, len(items))
	var diagnostics []LearningSidecarDiagnostic
	for i, item := range items {
		path := fmt.Sprintf("$.learning_candidates[%d]", i)
		candidate, err := decodeLearningCandidate(item, path)
		if err != nil {
			diagnostics = append(diagnostics, LearningSidecarDiagnostic{Path: path, Reason: err.Error(), ResponseDigest: digest})
			continue
		}
		out = append(out, candidate)
	}
	return out, diagnostics
}

func decodeLearningCandidate(raw json.RawMessage, path string) (LearningCandidate, error) {
	if len(raw) > MaxLearningCandidateBytes {
		return LearningCandidate{}, fmt.Errorf("candidate exceeds 16 KiB")
	}
	_, fields, err := decodeCanonicalSubmissionFields(raw, path, true, learningCandidateSchema)
	if err != nil {
		return LearningCandidate{}, err
	}
	if err = validateSubmissionFields(fields, path, learningCandidateSchema); err != nil {
		return LearningCandidate{}, err
	}
	var candidate LearningCandidate
	if err = json.Unmarshal(raw, &candidate); err != nil {
		return LearningCandidate{}, submissionTypeError(err, path)
	}
	for _, value := range []string{candidate.Lesson, candidate.When, candidate.Action, candidate.Limits} {
		if strings.TrimSpace(value) == "" || len(value) > 2048 {
			return LearningCandidate{}, fmt.Errorf("candidate text must be non-empty and at most 2048 bytes")
		}
	}
	if err = validateLearningRefs(candidate.EvidenceRefs, true); err != nil {
		return LearningCandidate{}, fmt.Errorf("evidence_refs: %w", err)
	}
	if err = validateLearningRefs(candidate.CounterevidenceRefs, false); err != nil {
		return LearningCandidate{}, fmt.Errorf("counterevidence_refs: %w", err)
	}
	return candidate, nil
}

func decodeLearningUseRefs(raw json.RawMessage, digest [32]byte) ([]string, []LearningSidecarDiagnostic) {
	if len(raw) > MaxLearningSidecarBytes {
		return nil, learningDiagnostic("$.learning_use_refs", "section exceeds 64 KiB", digest)
	}
	var refs []string
	if json.Unmarshal(raw, &refs) != nil || refs == nil || len(refs) > MaxLearningUseRefs {
		return nil, learningDiagnostic("$.learning_use_refs", "section must contain at most 16 source references", digest)
	}
	if err := validateLearningRefs(refs, false); err != nil {
		return nil, learningDiagnostic("$.learning_use_refs", err.Error(), digest)
	}
	return refs, nil
}

func validateLearningRefs(refs []string, required bool) error {
	if required && len(refs) == 0 {
		return fmt.Errorf("at least one reference is required")
	}
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		if !validKey(ref) {
			return fmt.Errorf("reference is invalid")
		}
		if seen[ref] {
			return fmt.Errorf("reference is duplicated")
		}
		seen[ref] = true
	}
	return nil
}

func learningDiagnostic(path, reason string, digest [32]byte) []LearningSidecarDiagnostic {
	return []LearningSidecarDiagnostic{{Path: path, Reason: reason, ResponseDigest: digest}}
}
