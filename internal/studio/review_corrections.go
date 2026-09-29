package studio

import (
	"context"
	"encoding/json"
	"strings"
)

type FindingDisposition struct {
	Finding  string `json:"finding"`
	Status   string `json:"status"`
	Evidence string `json:"evidence"`
}

// CorrectionEvidence belongs to the immutable implementation artifact consumed
// by the next independent Reviewer. These are worker claims, not review approval.
type CorrectionEvidence struct {
	SourceReview     string
	AssignmentDigest [32]byte
	Review           json.RawMessage
	Dispositions     []FindingDisposition
}

func validateFindingDispositions(review json.RawMessage, dispositions []FindingDisposition) error {
	var source struct{ Findings []struct{ ID string } }
	if json.Unmarshal(review, &source) != nil || len(source.Findings) == 0 || len(dispositions) != len(source.Findings) {
		return ErrConflict
	}
	ids := map[string]bool{}
	for _, f := range source.Findings {
		ids[f.ID] = true
	}
	for _, d := range dispositions {
		if !ids[d.Finding] || strings.TrimSpace(d.Evidence) == "" {
			return ErrConflict
		}
		delete(ids, d.Finding)
		if d.Status != "applied" && d.Status != "rejected" {
			return ErrConflict
		}
	}
	return nil
}

func (s *Store) validateCorrectionSubmission(ctx context.Context, lane LaneRef, run AgentRunID, output *LoopOutput) error {
	if output == nil || output.Stop != nil {
		return nil
	}
	m, err := s.Manifest(ctx, lane, run)
	if err != nil {
		return err
	}
	if m.Admission.Fix == nil {
		if len(output.Dispositions) != 0 {
			return findingCoverageError("this admission has no source findings")
		}
		return nil
	}
	q := *m.Admission.Origin.WorkExecution
	a, err := fixAssignment(q)
	if err != nil {
		return err
	}
	if a.Conflict != nil || (len(a.Gate) != 0 && string(a.Gate) != "null") {
		if len(output.Dispositions) != 0 {
			return findingCoverageError("conflict repair has no admitted Review finding set")
		}
		return nil
	}
	if validateFindingDispositions(a.Review, output.Dispositions) == nil {
		return nil
	}
	return findingCoverageError("missing, duplicate, unknown or unresolved finding disposition")
}

func (s *Store) correctionEvidence(ctx context.Context, m RunManifest, a FixAssignmentMaterial) (*CorrectionEvidence, error) {
	result, err := s.workSessionResult(ctx, m)
	if err != nil {
		return nil, err
	}
	if a.Conflict != nil || (len(a.Gate) != 0 && string(a.Gate) != "null") {
		if result.Output == nil || len(result.Output.Dispositions) != 0 {
			return nil, ErrConflict
		}
		return nil, nil
	}
	if result.Output == nil || validateFindingDispositions(a.Review, result.Output.Dispositions) != nil {
		return nil, ErrConflict
	}
	return &CorrectionEvidence{SourceReview: a.Lineage.SourceRun, AssignmentDigest: m.Admission.Fix.AssignmentDigest, Review: append(json.RawMessage(nil), a.Review...), Dispositions: append([]FindingDisposition(nil), result.Output.Dispositions...)}, nil
}
