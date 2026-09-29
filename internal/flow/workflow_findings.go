package flow

import (
	"context"
	"database/sql"
	"errors"
)

// Dispositions are completion evidence, never an independent review verdict.
// The fixed assignment remains the authority for the required finding set.
type FindingDisposition struct {
	Finding  string
	Status   string
	Evidence string
}

type FindingsResolution struct {
	SourceReview string
	Dispositions []FindingDisposition
}

func workflowFixAssignment(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (*FixAssignment, error) {
	binding, ok := q.Inputs["assignment"]
	if !ok {
		return nil, nil
	}
	artifact, err := readClaimArtifact(ctx, tx, q.Project, binding)
	if err != nil {
		return nil, err
	}
	assignment, err := DecodeFixAssignment(artifact.Payload)
	if err != nil {
		return nil, err
	}
	if assignment.Review == nil {
		return nil, nil
	}
	return &assignment, nil
}

func registerWorkflowFindings(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	g, err := loadHandoffGraph(ctx, tx, q)
	if err != nil {
		return err
	}
	binding, _ := developmentBinding(g, q.WorkUnit)
	if binding.Stage != DevelopmentFix {
		return nil
	}
	assignment, err := workflowFixAssignment(ctx, tx, q)
	if err != nil || assignment == nil {
		return err
	}
	u := WorkUnit{ID: WorkID("findings:" + string(q.WorkUnit)), WorkflowRun: q.WorkflowRun, Parent: q.WorkUnit, Meaning: "findings resolved", SessionPurpose: q.SessionPurpose, ContextKey: q.ContextKey}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_work_units VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(project,workflow_id,id) DO NOTHING`, q.Project, q.WorkflowRun, u.ID, u.Parent, u.Meaning, u.SessionPurpose, canonicalJSON(u), []byte("[]"))
	return err
}

func persistWorkflowFindings(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand) error {
	unit, err := readWorkUnit(ctx, tx, q.Project, q.WorkflowRun, "findings:"+q.WorkUnit)
	if errors.Is(err, sql.ErrNoRows) {
		if c.FindingsResolved != nil {
			return ErrInvalidResult
		}
		return nil
	}
	if err != nil {
		return err
	}
	assignment, err := workflowFixAssignment(ctx, tx, q)
	if err != nil {
		return err
	}
	if err = validateWorkflowFindings(assignment, c.FindingsResolved); err != nil {
		return err
	}
	if c.Completion == nil || c.Completion.Commit == "" {
		return ErrInvalidResult
	}
	_, err = persistCompletion(ctx, tx, q, "findings:"+c.ResultID, unit.ID, "findings_resolved", *c.Completion)
	return err
}

func validateWorkflowFindings(assignment *FixAssignment, resolution *FindingsResolution) error {
	if assignment == nil || assignment.Review == nil || resolution == nil || resolution.SourceReview != assignment.Lineage.SourceRun || len(resolution.Dispositions) != len(assignment.Review.Findings) {
		return ErrInvalidResult
	}
	remaining := make(map[string]bool, len(assignment.Review.Findings))
	for _, finding := range assignment.Review.Findings {
		remaining[finding.ID] = true
	}
	for _, disposition := range resolution.Dispositions {
		if !remaining[disposition.Finding] || blank(disposition.Evidence) || disposition.Status != "applied" && disposition.Status != "rejected" {
			return ErrInvalidResult
		}
		delete(remaining, disposition.Finding)
	}
	return nil
}
