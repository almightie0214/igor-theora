package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"slices"
)

// ReadyIntegrationCommand records Flow's selected successor and authenticated
// Studio evidence in the Review settlement transaction. It is not an external
// command or a Git mutation capability.
type ReadyIntegrationCommand struct {
	Project                ProjectKey
	Goal                   GoalID
	Task                   TaskID
	Node                   NodeID
	CommandID, Reservation string
	ExpectedRevision       GraphRevision
	Candidate              IntegrationCandidateEvidence
}

type IntegrationReadinessReceipt struct {
	Command ReadyIntegrationCommand
	Inputs  map[string]ArtifactBinding
}

// persistReviewReadiness uses the result owner's transaction: there is no
// separately callable transition after Review acceptance.
func persistReviewReadiness(ctx context.Context, tx *sql.Tx, c ReadyIntegrationCommand, reviewRun string, capacity int) (IntegrationReadinessReceipt, error) {
	var out IntegrationReadinessReceipt
	q, task, err := integrationReadinessRequest(ctx, tx, c, capacity)
	if err != nil {
		return out, err
	}
	if q.Inputs["review"].ProducerRun != reviewRun {
		return out, ErrInvalidResult
	}
	material, err := readClaimDefinition(ctx, tx, q)
	if err != nil {
		return out, err
	}
	material, err = readClaimInputs(ctx, tx, q, material)
	if err != nil {
		return out, err
	}
	if err := validateIntegrationEvidence(c.Candidate, *q.Integration, material.Inputs); err != nil {
		return out, err
	}
	if err := validateIntegrationProducers(ctx, tx, q, task, material.Inputs); err != nil {
		return out, err
	}
	out = IntegrationReadinessReceipt{Command: c, Inputs: q.Inputs}
	if _, err := tx.ExecContext(ctx, "UPDATE flow_nodes SET state='pending',reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=?", integrationReadyReason(), c.Project, c.ExpectedRevision.ID, c.ExpectedRevision.Revision, c.Node); err != nil {
		return out, err
	}
	return out, persistCommand(ctx, tx, c.Project, c.CommandID, c.Reservation, "", commandDigest("integration_readiness", c), out)
}

func integrationReadyReason() []byte {
	return canonicalJSON([]DecisionReason{{Code: "integration_ready"}})
}

func integrationReadinessRequest(ctx context.Context, tx *sql.Tx, c ReadyIntegrationCommand, capacity int) (ExecutionRequest, Task, error) {
	q := ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task, Node: c.Node}
	s, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: c.Project, Goal: c.Goal}, capacity)
	if err != nil {
		return q, Task{}, err
	}
	task := lineageTask(s.Bundle, c.Task)
	if err := validateIntegrationReadinessLeaf(task.Graph, s.Nodes[c.Node], c); err != nil {
		return q, task, err
	}
	entry, allowed, err := integrationClaimEntry(ctx, tx, task, c.Project, c.Node)
	if err != nil {
		return q, task, err
	}
	if !allowed || entry == nil || entry.Identity != c.Reservation {
		return q, task, ErrInvalidResult
	}
	var node Node
	for _, v := range task.Graph.Nodes {
		if v.ID == c.Node {
			node = v
		}
	}
	d, err := incomingDecision(task.Graph, node, s.Nodes, c.Project)
	if err != nil {
		return q, task, err
	}
	if len(d.Reasons) != 0 {
		return q, task, ErrInvalidResult
	}
	q.TaskGraph, q.ExecutionGraph, q.ExecutorKey = s.Bundle.Graph, task.Graph.Revision, node.ExecutorKey
	q.Inputs, q.Integration = d.Inputs, entry
	return q, task, nil
}

func validateIntegrationReadinessLeaf(g ExecutionGraph, n NodeSnapshot, c ReadyIntegrationCommand) error {
	binding, ok := developmentBinding(g, c.Node)
	if !ok || binding.Retired || binding.Stage != DevelopmentPublish || !slices.Contains(g.CompletionNodes, c.Node) {
		return ErrInvalidResult
	}
	if g.Revision != c.ExpectedRevision {
		return ErrRevisionConflict
	}
	if n.State != NodeParked || n.HasHistory {
		return ErrStaleRun
	}
	return nil
}

// Admission must use exactly the evidence sealed by readiness, not another valid
// looking candidate/ref supplied after the leaf was opened.
func validateIntegrationReadiness(ctx context.Context, tx *sql.Tx, c AdmitIntegrationCommand) error {
	q := c.Request
	rows, err := tx.QueryContext(ctx, "SELECT evidence FROM flow_events WHERE project=? AND entity_id=? AND run_id IS NULL AND command_id IS NOT NULL", q.Project, q.Integration.Identity)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var receipt IntegrationReadinessReceipt
		if json.Unmarshal(raw, &receipt) != nil {
			continue
		}
		r := receipt.Command
		if r.Task == q.Task && r.Node == q.Node && r.Goal == q.Goal && r.Candidate == c.Candidate && reflect.DeepEqual(receipt.Inputs, q.Inputs) {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return ErrInvalidResult
}
