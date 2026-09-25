package flow

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ReviewCandidateReference and ReviewGateReference carry external immutable
// references, not Flow Artifact Sources. Trusted executor composition resolves
// them before producing the fixed preparation/gate inputs; Flow never does I/O
// against caller-supplied paths during result acceptance.
type ReviewCandidateReference struct {
	Object string
	Digest [32]byte
}

type ReviewGateReference struct {
	Path   string
	Digest [32]byte
}

type ReviewBinding struct {
	Candidate          ReviewCandidateReference
	Head, Commit, Tree string
	Gate               ReviewGateReference
}

// ReviewGateEvidence is the gate_report payload produced by a trusted executor
// after authenticating the exact Studio gate receipt, including report/exit
// consistency. An operational failure must not produce this successful output.
type ReviewGateEvidence struct {
	Binding            ReviewBinding
	Outcome            string
	PolicyDigest       string                       `json:",omitempty"`
	LearningCandidates []LearningCandidateReference `json:",omitempty"`
}

type LearningCandidateReference struct {
	ID                    string
	CandidateDigest       [32]byte
	EvidenceDigest        [32]byte
	Visibility            string
	Candidate             []byte
	PublicationAuthorized bool
}

type LearningDecision string

const (
	LearningAccepted      LearningDecision = "accept"
	LearningRejected      LearningDecision = "reject"
	LearningNeedsEvidence LearningDecision = "needs_evidence"
)

type LearningCandidateDecision struct {
	ID              string
	CandidateDigest [32]byte
	EvidenceDigest  [32]byte
	PolicyDigest    string
	Decision        LearningDecision
	Candidate       []byte
	Visibility      string
}

type ReviewFinding struct {
	ID        string
	Severity  string
	Path      string
	StartLine int
	EndLine   int
	Summary   string
	Detail    string
}

// ReviewVerdict is the review_result payload. Pass has no unresolved
// findings; changes_requested has at least one source-linked actionable finding.
// Review execution success never asserts publication or Task completion.
type ReviewVerdict struct {
	Binding           ReviewBinding
	Verdict           DevelopmentOutcome
	Findings          []ReviewFinding
	LearningDecisions []LearningCandidateDecision `json:",omitempty"`
}

// DecodeReviewFinding preserves strict wire validation at executor composition;
// decoding permissively and re-encoding must not erase duplicate/unknown fields.
func DecodeReviewFinding(raw []byte) (ReviewFinding, error) {
	var finding ReviewFinding
	if err := decodeReviewJSON(raw, &finding); err != nil {
		return finding, err
	}
	if !validReviewFinding(finding) {
		return ReviewFinding{}, ErrInvalidResult
	}
	return finding, nil
}

func validateReviewVerdict(raw []byte, outcome string, gate ReviewGateEvidence) error {
	var verdict ReviewVerdict
	if err := decodeReviewJSON(raw, &verdict); err != nil {
		return err
	}
	if string(verdict.Verdict) != outcome || verdict.Binding != gate.Binding || verdict.Findings == nil {
		return ErrInvalidResult
	}
	switch verdict.Verdict {
	case DevelopmentReviewPassed:
		if gate.Outcome != "pass" || len(verdict.Findings) != 0 {
			return ErrInvalidResult
		}
	case DevelopmentChangesRequested:
		if len(verdict.Findings) == 0 {
			return ErrInvalidResult
		}
	default:
		return ErrInvalidResult
	}
	seen := make(map[string]bool)
	for _, finding := range verdict.Findings {
		if seen[finding.ID] || !validReviewFinding(finding) {
			return ErrInvalidResult
		}
		seen[finding.ID] = true
	}
	return validateLearningDecisions(verdict.LearningDecisions, gate)
}

func validateLearningDecisions(decisions []LearningCandidateDecision, gate ReviewGateEvidence) error {
	expected, err := validateLearningCandidates(gate.LearningCandidates)
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(decisions))
	for _, decision := range decisions {
		if err := validateLearningDecision(decision, gate.PolicyDigest, expected, seen); err != nil {
			return err
		}
		seen[decision.ID] = true
	}
	return nil
}

func validateLearningCandidates(candidates []LearningCandidateReference) (map[string]LearningCandidateReference, error) {
	expected := make(map[string]LearningCandidateReference, len(candidates))
	for _, candidate := range candidates {
		if blank(candidate.ID) || candidate.CandidateDigest == [32]byte{} || candidate.EvidenceDigest == [32]byte{} || len(candidate.Candidate) == 0 || (candidate.Visibility != "private" && candidate.Visibility != "shared") || expected[candidate.ID].ID != "" {
			return nil, ErrInvalidResult
		}
		expected[candidate.ID] = candidate
	}
	return expected, nil
}

func validateLearningDecision(decision LearningCandidateDecision, policy string, expected map[string]LearningCandidateReference, seen map[string]bool) error {
	candidate, ok := expected[decision.ID]
	if !ok || seen[decision.ID] || decision.CandidateDigest != candidate.CandidateDigest || decision.EvidenceDigest != candidate.EvidenceDigest || decision.PolicyDigest != policy || string(decision.Candidate) != string(candidate.Candidate) || decision.Visibility != candidate.Visibility {
		return ErrInvalidResult
	}
	if decision.Decision != LearningAccepted && decision.Decision != LearningRejected && decision.Decision != LearningNeedsEvidence {
		return ErrInvalidResult
	}
	if decision.Decision == LearningAccepted && !candidate.PublicationAuthorized {
		return ErrInvalidResult
	}
	return nil
}

func validReviewFinding(f ReviewFinding) bool {
	if blank(f.ID) || blank(f.Summary) || blank(f.Detail) || f.StartLine < 1 || f.EndLine < f.StartLine {
		return false
	}
	if f.Severity != "P0" && f.Severity != "P1" && f.Severity != "P2" && f.Severity != "P3" {
		return false
	}
	return validReviewPath(f.Path)
}

// Source references are literal repository-relative paths on every host.
func validReviewPath(path string) bool {
	if strings.ContainsAny(path, "\\:\x00\r\n") || strings.HasPrefix(path, "/") {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

func validReviewBinding(b ReviewBinding) bool {
	return !blank(b.Candidate.Object) && b.Candidate.Digest != [32]byte{} &&
		!blank(b.Gate.Path) && b.Gate.Digest != [32]byte{} &&
		reviewObjectID(b.Head) && reviewObjectID(b.Commit) && reviewObjectID(b.Tree)
}

func reviewObjectID(id string) bool {
	if len(id) != 40 && len(id) != 64 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Reject duplicate/aliased keys as well as unknown fields, trailing values and
// malformed UTF-8: encoding/json alone silently accepts ambiguous evidence.
func decodeReviewJSON(raw []byte, out any) error {
	if !utf8.Valid(raw) || len(raw) > 1048576 {
		return ErrInvalidResult
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := uniqueReviewJSON(d, 0); err != nil {
		return ErrInvalidResult
	}
	if _, err := d.Token(); err != io.EOF {
		return ErrInvalidResult
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return ErrInvalidResult
	}
	return nil
}

// encoding/json matches field names by Unicode simple folding, not lowercasing.
// Choose the smallest rune in each fold cycle so aliases such as long s collide
// with ASCII S before the decoder can overwrite an earlier field value.
func reviewJSONFoldRune(r rune) rune {
	for {
		next := unicode.SimpleFold(r)
		if next <= r {
			return next
		}
		r = next
	}
}

func uniqueReviewJSON(d *json.Decoder, depth int) error {
	if depth > 16 {
		return ErrInvalidResult
	}
	token, err := d.Token()
	if err != nil {
		return err
	}
	delimiter, container := token.(json.Delim)
	if !container {
		return nil
	}
	if delimiter != '{' && delimiter != '[' {
		return ErrInvalidResult
	}
	seen := make(map[string]bool)
	for d.More() {
		if delimiter == '{' {
			key, err := d.Token()
			if err != nil {
				return err
			}
			name, ok := key.(string)
			if !ok {
				return ErrInvalidResult
			}
			name = strings.Map(reviewJSONFoldRune, name)
			if seen[name] {
				return ErrInvalidResult
			}
			seen[name] = true
		}
		if err := uniqueReviewJSON(d, depth+1); err != nil {
			return err
		}
	}
	end, err := d.Token()
	if err != nil {
		return err
	}
	expected := json.Delim(']')
	if delimiter == '{' {
		expected = '}'
	}
	if end != expected {
		return ErrInvalidResult
	}
	return nil
}
