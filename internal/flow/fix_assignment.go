package flow

import "encoding/json"

type FixMode string

const (
	OriginalImplementerResume FixMode = "original_implementer_resume"
	IsolatedFixer             FixMode = "isolated_fixer"
)

type FixLineage struct {
	Project, Goal, Task  string
	SourceRun            string
	PreviousRun          string // Studio implementation/Fix Run, never the Reviewer Run.
	PreviousNodeRun      string // Source model NodeRun that authored the implementation.
	FinalizationNodeRun  string // Flow producer of the accepted implementation Artifact.
	ImplementationDigest [32]byte
}

// FixAssignment is the current fix_assignment Artifact payload. An assignment
// producer seals it through ordinary Flow result acceptance before Fix can claim
// it. Source Review must already be accepted; this pure constructor grants no
// execution authority and must not be exposed as a model Tool.
type FixAssignment struct {
	Mode         FixMode
	Round        uint32
	Lineage      FixLineage
	Review       ReviewVerdict
	Verification string
}

func NewFixAssignment(v ReviewVerdict, lineage FixLineage, round uint32) (FixAssignment, error) {
	a := FixAssignment{Round: round, Lineage: lineage, Review: v, Verification: "required", Mode: OriginalImplementerResume}
	if !validReviewBinding(v.Binding) || v.Verdict != DevelopmentChangesRequested || round < 2 || !validFixLineage(lineage) {
		return FixAssignment{}, ErrInvalidResult
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return FixAssignment{}, err
	}
	if err = validateReviewVerdict(raw, string(v.Verdict), ReviewGateEvidence{Binding: v.Binding, Outcome: "pass"}); err != nil {
		return FixAssignment{}, err
	}
	// Detach caller slices; later triage mutation cannot change the returned value.
	a.Review.Findings = append([]ReviewFinding(nil), v.Findings...)
	return a, nil
}

func validFixLineage(l FixLineage) bool {
	for _, id := range []string{l.Project, l.Goal, l.Task, l.SourceRun, l.PreviousRun, l.PreviousNodeRun, l.FinalizationNodeRun} {
		if blank(id) {
			return false
		}
	}
	return l.SourceRun != l.PreviousNodeRun && l.SourceRun != l.PreviousRun && l.ImplementationDigest != [32]byte{}
}

// DecodeFixAssignment verifies stored payloads using the same strict JSON rules
// as verdict acceptance; Mode is derived, never a caller override.
func DecodeFixAssignment(raw []byte) (FixAssignment, error) {
	var a FixAssignment
	if err := decodeReviewJSON(raw, &a); err != nil {
		return a, err
	}
	expected, err := NewFixAssignment(a.Review, a.Lineage, a.Round)
	if err != nil || a.Mode != expected.Mode || a.Verification != "required" {
		return FixAssignment{}, ErrInvalidResult
	}
	return expected, nil
}
