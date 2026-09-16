package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

var ErrIntegrationReconciliationRequired = errors.New("integration_reconciliation_required")

// IntegrationHeadChangeEvidence is normalized trusted executor evidence, not a
// model assertion. NotStarted must come from the original one-shot dispatch;
// a different ref observed during reconciliation cannot prove absence of effect.
// Binding is the old reviewed H/M/tree, even when the next tree will be identical.
type IntegrationHeadChangeEvidence struct {
	Intent, Reservation                           string
	Binding                                       ReviewBinding
	IntegrationGitTargetKey, IntegrationBranchRef string
	ObservedHead                                  string
	NotStarted                                    bool
}

func planIntegrationHeadChange(r DevelopmentExpansionRequest, source DevelopmentExpansionNode, p DevelopmentExpansionPlan) (DevelopmentExpansionPlan, error) {
	if source.Round >= r.Graph.Template.MaxRounds {
		p.TaskState, p.ParkReason = TaskParked, "round_exhausted"
		return p, nil
	}
	// Reuse the template chain without a Fix: C has not changed. The old Publish
	// stays historical succeeded, but ceases to be a completion leaf.
	nodes, edges, err := developmentRound(p.Identity, source, DevelopmentPrepare)
	if err != nil {
		return DevelopmentExpansionPlan{}, err
	}
	entry, err := developmentOutcomeTo(source.Stage, DevelopmentPrepare)
	if err != nil {
		return DevelopmentExpansionPlan{}, err
	}
	p.AddNodes = nodes
	p.AddEdges = append([]Edge{{From: source.ID, To: nodes[0].ID, Kind: OnOutcome, Outcome: string(entry)}}, edges...)
	p.CompletionNodes = developmentCompletion(r.Graph.CompletionNodes, []NodeID{source.ID}, nodes[len(nodes)-1].ID)
	p.TaskState, p.ParkReason = TaskActive, ""
	if err := validateDevelopmentDelta(r.Graph, p); err != nil {
		return DevelopmentExpansionPlan{}, err
	}
	return p, nil
}

// This check runs inside normal settlement before any result or revision write.
// Generic SettleDevelopment cannot bypass the durable intent/effect boundary.
func validateIntegrationHeadChange(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand, g ExecutionGraph) error {
	if c.Outcome != string(DevelopmentHeadChanged) {
		return nil
	}
	if len(c.Outputs) != 1 {
		return ErrInvalidResult
	}
	var e IntegrationHeadChangeEvidence
	if err := decodeReviewJSON(c.Outputs[0].Payload, &e); err != nil {
		return err
	}
	if !e.NotStarted {
		return ErrIntegrationReconciliationRequired
	}
	if !reviewObjectID(e.ObservedHead) || e.ObservedHead == e.Binding.Head {
		return ErrInvalidResult
	}
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT evidence FROM flow_integration_intents WHERE project=? AND identity=? AND run_id=?", q.Project, e.Intent, q.RunID).Scan(&raw)
	if err != nil {
		return err
	}
	var i IntegrationIntent
	if err := json.Unmarshal(raw, &i); err != nil {
		return err
	}
	if err := validateHeadChangeIntentBinding(i, e, c); err != nil {
		return err
	}
	if err := validateIntegrationReservation(ctx, tx, i.Request, Task{ID: q.Task, Graph: g}); err != nil {
		return err
	}
	var settled bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM flow_integration_settlements WHERE intent=?)", e.Intent).Scan(&settled); err != nil {
		return err
	}
	if settled {
		return ErrIntegrationIntentExists
	}
	return nil
}

func validateHeadChangeIntentBinding(i IntegrationIntent, e IntegrationHeadChangeEvidence, c SettleCommand) error {
	if i.Reservation != e.Reservation || i.Candidate.Binding != e.Binding || i.Candidate.IntegrationGitTargetKey != e.IntegrationGitTargetKey || i.Candidate.IntegrationBranchRef != e.IntegrationBranchRef {
		return ErrInvalidResult
	}
	if i.Request.Epoch != c.Epoch || i.Request.ClaimToken != c.ClaimToken {
		return ErrStaleRun
	}
	return nil
}

// A separate append-only settlement preserves the original unknown intent and
// works for databases created before effect settlement existed.
func persistIntegrationHeadChange(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand, b GoalBundle, p DevelopmentExpansionPlan) error {
	if c.Outcome != string(DevelopmentHeadChanged) {
		return nil
	}
	var e IntegrationHeadChangeEvidence
	if err := json.Unmarshal(c.Outputs[0].Payload, &e); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO flow_integration_settlements(intent,outcome,evidence) VALUES(?,'head_changed',?)", e.Intent, canonicalJSON(e)); err != nil {
		return err
	}
	if p.TaskState == TaskParked {
		// Run success records the business result, not publication. A parked current
		// leaf prevents the generic completion reducer from treating exhaustion as success.
		_, err := tx.ExecContext(ctx, "UPDATE flow_nodes SET state='parked',reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=?", canonicalJSON([]DecisionReason{{Code: p.ParkReason, SourceNode: q.Node}}), q.Project, q.ExecutionGraph.ID, p.NextRevision, q.Node)
		return err
	}
	task := lineageTask(b, q.Task)
	prepare, _ := developmentBinding(task.Graph, p.AddNodes[0].ID)
	if err := insertIntegrationReady(ctx, tx, b, task, prepare); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE flow_integration_queue SET reserved=0 WHERE identity=?", e.Reservation); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE flow_integration_queue SET reserved=1 WHERE project=? AND graph_id=? AND prepare_node=?", q.Project, q.ExecutionGraph.ID, prepare.ID)
	return err
}
