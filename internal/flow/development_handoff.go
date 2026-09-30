package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
)

func persistDevelopmentHandoff(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand) error {
	if c.Outcome != string(DevelopmentSubmitted) || len(c.Outputs) != 1 {
		return nil
	}
	graph, err := loadHandoffGraph(ctx, tx, q)
	if err != nil {
		return err
	}
	destination, err := developmentHandoffDestination(graph, q.WorkUnit)
	if err != nil {
		return err
	}
	resources, err := executionObservedResources(ctx, tx, q.Project, q.RunID)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_development_handoffs VALUES(?,?,?,?,?,?,?,NULL)`, q.Project, q.RunID, q.Task, q.WorkflowRun, destination, c.Outputs[0].Digest[:], canonicalJSON(resources))
	return err
}

func loadHandoffGraph(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (WorkflowSpecification, error) {
	return readWorkflowSpecification(ctx, tx, q.Project, q.WorkflowRun)
}

func developmentHandoffDestination(graph WorkflowSpecification, source WorkID) (WorkID, error) {
	binding, ok := developmentBinding(graph, source)
	if !ok || (binding.Stage != DevelopmentImplement && binding.Stage != DevelopmentFix) {
		return "", ErrDevelopmentContract
	}
	var destination WorkID
	for _, edge := range graph.Requirements {
		if edge.From == source && edge.Kind == OnOutcome && edge.Outcome == string(DevelopmentSubmitted) {
			binding, ok := developmentBinding(graph, edge.To)
			if !ok || binding.Retired || binding.Stage != DevelopmentFinalize || destination != "" {
				return "", ErrDevelopmentContract
			}
			destination = edge.To
		}
	}
	if destination == "" {
		return "", ErrDevelopmentContract
	}
	return destination, nil
}

func loadDevelopmentHandoff(ctx context.Context, tx *sql.Tx, project ProjectKey, task TaskID, node WorkID) (*ExecutionHandoff, ExecutionResources, bool, error) {
	var source string
	var digest, raw []byte
	err := tx.QueryRowContext(ctx, `SELECT source_run,submission_digest,resources FROM flow_development_handoffs WHERE project=? AND task_id=? AND destination_work=? AND claimed_run IS NULL`, project, task, node).Scan(&source, &digest, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ExecutionResources{}, false, nil
	}
	if err != nil {
		return nil, ExecutionResources{}, false, err
	}
	var scope ExecutionResources
	if len(digest) != 32 || json.Unmarshal(raw, &scope) != nil {
		return nil, ExecutionResources{}, false, ErrDevelopmentContract
	}
	handoff := &ExecutionHandoff{SourceRun: source, Resources: scope}
	copy(handoff.SubmissionDigest[:], digest)
	return handoff, scope, true, nil
}

func consumeDevelopmentHandoff(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	if q.Handoff == nil {
		return nil
	}
	if !reflect.DeepEqual(q.Resources, q.Handoff.Resources) {
		return ErrDevelopmentContract
	}
	input, ok := q.Inputs["submission"]
	if !ok || input.ProducerRun != q.Handoff.SourceRun {
		return ErrDevelopmentContract
	}
	var digest []byte
	if err := tx.QueryRowContext(ctx, `SELECT digest FROM flow_artifacts WHERE project=? AND id=? AND producer_run_id=?`, q.Project, input.ID, q.Handoff.SourceRun).Scan(&digest); err != nil || !equalDigest(digest, q.Handoff.SubmissionDigest) {
		if err != nil {
			return err
		}
		return ErrDevelopmentContract
	}
	result, err := tx.ExecContext(ctx, `UPDATE flow_development_handoffs SET claimed_run=? WHERE project=? AND source_run=? AND destination_work=? AND claimed_run IS NULL`, q.RunID, q.Project, q.Handoff.SourceRun, q.WorkUnit)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return errors.Join(ErrStaleRun, err)
	}
	return nil
}

func restoreDevelopmentHandoff(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	_, err := tx.ExecContext(ctx, `UPDATE flow_development_handoffs SET claimed_run=NULL WHERE project=? AND claimed_run=?`, q.Project, q.RunID)
	return err
}

func releaseDevelopmentHandoff(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM flow_development_handoffs WHERE project=? AND claimed_run=?`, q.Project, q.RunID)
	return err
}
