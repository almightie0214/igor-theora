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

func (s *Store) verifyCorrectionSubmission(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string, turn *InvocationTurn) error {
	if turn.Output == nil {
		return nil
	}
	m, err := s.Manifest(ctx, lane, run)
	if err != nil {
		return err
	}
	if m.Admission.Fix == nil {
		return nil
	}
	q := *m.Admission.Origin.NodeRun
	if _, _, err := conflictFixAssignment(q); err == nil {
		return nil
	}
	a, err := fixAssignment(q)
	if err != nil {
		return err
	}
	if validateFindingDispositions(a.Review, turn.Output.Dispositions) == nil {
		return nil
	}
	turn.Output = nil
	turn.Content = append(turn.Content, InvocationContent{ID: dispatch + "-verify-findings", Kind: "text", Role: "user", Text: "Review corrections are not complete. Verify every source finding against the code and acceptance conditions. Submit dispositions with exactly one entry per source finding ID: finding, status (applied or rejected), and concrete evidence. Missing, duplicate, unknown or unresolved findings cannot complete this work. Continue within the existing budget and authority; preserve completed work."})
	return nil
}

func (s *Store) correctionEvidence(ctx context.Context, m RunManifest, a FixAssignmentMaterial) (*CorrectionEvidence, error) {
	result, err := s.workSessionResult(ctx, m)
	if err != nil {
		return nil, err
	}
	if result.Output == nil || validateFindingDispositions(a.Review, result.Output.Dispositions) != nil {
		return nil, ErrConflict
	}
	return &CorrectionEvidence{SourceReview: a.Lineage.SourceRun, AssignmentDigest: m.Admission.Fix.AssignmentDigest, Review: append(json.RawMessage(nil), a.Review...), Dispositions: append([]FindingDisposition(nil), result.Output.Dispositions...)}, nil
}
