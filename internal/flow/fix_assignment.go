package flow

import "encoding/json"

type FixMode string

const (
	OriginalImplementerResume FixMode = "original_implementer_resume"
	IsolatedFixer             FixMode = "isolated_fixer"
)

type FixLineage struct {
	Project, Goal, Task   string
	SourceRun             string
	PreviousRun           string // Studio implementation/Fix Run, never the Reviewer Run.
	PreviousExecution     string // Source model execution that authored the implementation.
	FinalizationExecution string // Flow producer of the accepted implementation Artifact.
	ImplementationDigest  [32]byte
}

// FixAssignmentConflict identifies the common Investigation that authorized a
// conflict repair. It is not a ReviewVerdict: the accepted proposal remains
// analysis evidence and the repaired implementation still requires a fresh Gate
// and independent Review before publication.
type FixAssignmentConflict struct {
	Source, Incident, Notification, AnalysisRun, ProposalArtifact string
	ProposalDigest                                                [32]byte
}

// FixAssignment is the current fix_assignment Artifact payload. An assignment
// producer seals it through ordinary Flow result acceptance before Fix can claim
// it. Source Review must already be accepted; this pure constructor grants no
// execution authority and must not be exposed as a model Tool.
type FixAssignment struct {
	Mode         FixMode
	Round        uint32
	Lineage      FixLineage
	Review       *ReviewVerdict         `json:",omitempty"`
	Gate         *ReviewGateEvidence    `json:",omitempty"`
	Conflict     *FixAssignmentConflict `json:",omitempty"`
	Verification string                 `json:",omitempty"`
}

func NewGateFixAssignment(report ReviewGateEvidence, lineage FixLineage, round uint32) (FixAssignment, error) {
	gate := report
	a := FixAssignment{Round: round, Lineage: lineage, Gate: &gate, Verification: "required", Mode: OriginalImplementerResume}
	if report.Outcome != "hard_violation" || !validReviewBinding(report.Binding) || round < 2 || !validFixLineage(lineage) {
		return FixAssignment{}, ErrInvalidResult
	}
	return a, nil
}

func NewFixAssignment(v ReviewVerdict, lineage FixLineage, round uint32) (FixAssignment, error) {
	review := v
	a := FixAssignment{Round: round, Lineage: lineage, Review: &review, Verification: "required", Mode: OriginalImplementerResume}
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

func NewConflictFixAssignment(source FixAssignmentConflict, lineage FixLineage, round uint32, mode FixMode) (FixAssignment, error) {
	if round < 2 || !validFixLineage(lineage) || (mode != OriginalImplementerResume && mode != IsolatedFixer) {
		return FixAssignment{}, ErrInvalidResult
	}
	for _, id := range []string{source.Source, source.Incident, source.Notification, source.AnalysisRun, source.ProposalArtifact} {
		if blank(id) {
			return FixAssignment{}, ErrInvalidResult
		}
	}
	if source.ProposalDigest == [32]byte{} || lineage.SourceRun != source.AnalysisRun {
		return FixAssignment{}, ErrInvalidResult
	}
	copy := source
	return FixAssignment{Mode: mode, Round: round, Lineage: lineage, Conflict: &copy}, nil
}

func validFixLineage(l FixLineage) bool {
	for _, id := range []string{l.Project, l.Goal, l.Task, l.SourceRun, l.PreviousRun, l.PreviousExecution, l.FinalizationExecution} {
		if blank(id) {
			return false
		}
	}
	return l.SourceRun != l.PreviousExecution && l.SourceRun != l.PreviousRun && l.ImplementationDigest != [32]byte{}
}

// DecodeFixAssignment verifies stored payloads using the same strict JSON rules
// as verdict acceptance; Mode is derived, never a caller override.
func DecodeFixAssignment(raw []byte) (FixAssignment, error) {
	var a FixAssignment
	if err := decodeReviewJSON(raw, &a); err != nil {
		return a, err
	}
	if countFixAssignmentSources(a) != 1 {
		return FixAssignment{}, ErrInvalidResult
	}
	if a.Review != nil {
		expected, err := NewFixAssignment(*a.Review, a.Lineage, a.Round)
		if err != nil || a.Mode != expected.Mode || a.Verification != "required" {
			return FixAssignment{}, ErrInvalidResult
		}
		return expected, nil
	}
	if a.Gate != nil {
		expected, err := NewGateFixAssignment(*a.Gate, a.Lineage, a.Round)
		if err != nil || a.Mode != expected.Mode || a.Verification != "required" {
			return FixAssignment{}, ErrInvalidResult
		}
		return expected, nil
	}
	expected, err := NewConflictFixAssignment(*a.Conflict, a.Lineage, a.Round, a.Mode)
	if err != nil || a.Verification != "" {
		return FixAssignment{}, ErrInvalidResult
	}
	return expected, nil
}

func countFixAssignmentSources(a FixAssignment) int {
	count := 0
	for _, present := range []bool{a.Review != nil, a.Gate != nil, a.Conflict != nil} {
		if present {
			count++
		}
	}
	return count
}
