package flow

import "encoding/json"

type FixMode string

const (
	OriginalImplementerResume FixMode = "original_implementer_resume"
	IsolatedFixer             FixMode = "isolated_fixer"
)

// ConfirmedFinding is trusted triage, not a reviewer-controlled role selection.
// Every unresolved finding must be confirmed. Structural/repeated/context findings
// require an independent perspective; severity alone does not determine routing.
type ConfirmedFinding struct{ ID, Kind string }

type FixLineage struct {
	Project, Goal, Task  string
	SourceRun            string
	PreviousRun          string // Studio implementation/Fix Run, never the Reviewer Run.
	PreviousNodeRun      string // Flow producer of the fixed implementation Artifact.
	ImplementationDigest [32]byte
}

// FixAssignment is the version-1 fix_assignment Artifact payload. An assignment
// producer seals it through ordinary Flow result acceptance before Fix can claim
// it. Source Review must already be accepted; this pure constructor grants no
// execution authority and must not be exposed as a model Tool.
type FixAssignment struct {
	Version   uint32
	Mode      FixMode
	Round     uint32
	Lineage   FixLineage
	Review    ReviewVerdict
	Confirmed []ConfirmedFinding
}

func NewFixAssignment(v ReviewVerdict, confirmed []ConfirmedFinding, lineage FixLineage, round uint32) (FixAssignment, error) {
	a := FixAssignment{Version: 1, Round: round, Lineage: lineage, Review: v, Confirmed: confirmed}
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
	mode, err := confirmedFixMode(v.Findings, confirmed)
	if err != nil {
		return FixAssignment{}, err
	}
	a.Mode = mode
	// Detach caller slices; later triage mutation cannot change the returned value.
	a.Review.Findings = append([]ReviewFinding(nil), v.Findings...)
	a.Confirmed = sortValues(confirmed)
	return a, nil
}

func validFixLineage(l FixLineage) bool {
	for _, id := range []string{l.Project, l.Goal, l.Task, l.SourceRun, l.PreviousRun, l.PreviousNodeRun} {
		if blank(id) {
			return false
		}
	}
	return l.SourceRun != l.PreviousNodeRun && l.SourceRun != l.PreviousRun && l.ImplementationDigest != [32]byte{}
}

func confirmedFixMode(findings []ReviewFinding, confirmed []ConfirmedFinding) (FixMode, error) {
	if len(confirmed) != len(findings) {
		return "", ErrInvalidResult
	}
	ids := make(map[string]bool)
	for _, f := range findings {
		ids[f.ID] = true
	}
	mode := OriginalImplementerResume
	for _, c := range confirmed {
		if !ids[c.ID] {
			return "", ErrInvalidResult
		}
		delete(ids, c.ID)
		switch c.Kind {
		case "local":
		case "structural", "repeated", "context":
			mode = IsolatedFixer
		default:
			return "", ErrInvalidResult
		}
	}
	return mode, nil
}

// DecodeFixAssignment verifies stored payloads using the same strict JSON rules
// as verdict acceptance; Mode is derived, never a caller override.
func DecodeFixAssignment(raw []byte) (FixAssignment, error) {
	var a FixAssignment
	if err := decodeReviewJSON(raw, &a); err != nil {
		return a, err
	}
	expected, err := NewFixAssignment(a.Review, a.Confirmed, a.Lineage, a.Round)
	if err != nil || a.Version != 1 || a.Mode != expected.Mode {
		return FixAssignment{}, ErrInvalidResult
	}
	return expected, nil
}
