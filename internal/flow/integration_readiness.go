package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"slices"
)

// ReadyIntegrationCommand is trusted composition evidence after authenticating
// Studio's retained candidate and operator-pinned target. It is not a model Tool.
// Readiness only opens a leaf; it never grants Git mutation authority.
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

// ReadyIntegration atomically validates the current parked completion leaf and
// seals its evidence before exposing it to ordinary scope/capacity-aware Claim.
// Replay returns evidence only and never reopens a consumed or retired leaf.
func (r Root) ReadyIntegration(ctx context.Context, c ReadyIntegrationCommand) (IntegrationReadinessReceipt, error) {
	var out IntegrationReadinessReceipt
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	digest := commandDigest("integration_readiness", c)
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		if r.store.runtime.epoch == 0 {
			return ErrRuntimeUnavailable
		}
		q, task, err := integrationReadinessRequest(ctx, tx, c, r.store.runtime.policy.Capacity)
		if err != nil {
			return err
		}
		material, err := readClaimDefinition(ctx, tx, q)
		if err != nil {
			return err
		}
		material, err = readClaimInputs(ctx, tx, q, material)
		if err != nil {
			return err
		}
		if err := validateIntegrationEvidence(c.Candidate, *q.Integration, material.Inputs); err != nil {
			return err
		}
		if err := validateIntegrationProducers(ctx, tx, q, task, material.Inputs); err != nil {
			return err
		}
		out = IntegrationReadinessReceipt{Command: c, Inputs: q.Inputs}
		if _, err := tx.ExecContext(ctx, "UPDATE flow_nodes SET state='pending',reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=?", integrationReadyReason(), c.Project, c.ExpectedRevision.ID, c.ExpectedRevision.Revision, c.Node); err != nil {
			return err
		}
		q.RunID = c.Candidate.PrepareRun // Projection audit refers to accepted provenance, not a new Run.
		if err := settleProjections(ctx, tx, q, r.store.runtime.policy.Capacity); err != nil {
			return err
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Reservation, "", digest, out)
	})
	if err != nil {
		return IntegrationReadinessReceipt{}, err
	}
	return out, nil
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
