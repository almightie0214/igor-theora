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
	WorkUnit               WorkID
	CommandID, Reservation string
	ExpectedWorkflowRun    string
	Candidate              IntegrationCandidateEvidence
}

type IntegrationReadinessReceipt struct {
	Command ReadyIntegrationCommand
	Inputs  map[string]ArtifactBinding
}

// persistReviewReadiness uses the result owner's transaction: there is no
// separately callable transition after Review acceptance.
func persistReviewReadiness(ctx context.Context, tx *sql.Tx, c ReadyIntegrationCommand, reviewRun string) (IntegrationReadinessReceipt, error) {
	var out IntegrationReadinessReceipt
	q, task, err := integrationReadinessRequest(ctx, tx, c)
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
	if _, err := tx.ExecContext(ctx, "UPDATE flow_work_progress SET state='pending',reason=? WHERE project=? AND workflow_id=?  AND id=?", integrationReadyReason(), c.Project, c.ExpectedWorkflowRun, c.WorkUnit); err != nil {
		return out, err
	}
	return out, persistCommand(ctx, tx, c.Project, c.CommandID, c.Reservation, "", commandDigest("integration_readiness", c), out)
}

func integrationReadyReason() []byte {
	return canonicalJSON([]DecisionReason{{Code: "integration_ready"}})
}

func integrationReadinessRequest(ctx context.Context, tx *sql.Tx, c ReadyIntegrationCommand) (ExecutionRequest, Task, error) {
	q := ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task, WorkUnit: c.WorkUnit}
	s, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: c.Project, Goal: c.Goal})
	if err != nil {
		return q, Task{}, err
	}
	task := lineageTask(s.Bundle, c.Task)
	if err := validateIntegrationReadinessLeaf(task.Workflow, s.Units[c.WorkUnit], c); err != nil {
		return q, task, err
	}
	entry, allowed, err := integrationClaimEntry(ctx, tx, task, c.Project, c.WorkUnit)
	if err != nil {
		return q, task, err
	}
	if !allowed || entry == nil || entry.Identity != c.Reservation {
		return q, task, ErrInvalidResult
	}
	var node WorkUnit
	for _, v := range task.Workflow.Units {
		if v.ID == c.WorkUnit {
			node = v
		}
	}
	d, err := incomingDecision(task.Workflow, node, s.Units, c.Project)
	if err != nil {
		return q, task, err
	}
	if len(d.Reasons) != 0 {
		return q, task, ErrInvalidResult
	}
	q.TaskGraph, q.WorkflowRun, q.ExecutorKey = s.Bundle.Graph, task.Workflow.WorkflowRun, node.ExecutorKey
	q.Inputs, q.Integration = d.Inputs, entry
	return q, task, nil
}

func validateIntegrationReadinessLeaf(g WorkflowSpecification, n WorkSnapshot, c ReadyIntegrationCommand) error {
	binding, ok := developmentBinding(g, c.WorkUnit)
	if !ok || binding.Retired || binding.Stage != DevelopmentPublish || !slices.Contains(g.Required, c.WorkUnit) {
		return ErrInvalidResult
	}
	if g.WorkflowRun != c.ExpectedWorkflowRun {
		return ErrRevisionConflict
	}
	if n.State != WorkParked || n.HasHistory {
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
		if r.Task == q.Task && r.WorkUnit == q.WorkUnit && r.Goal == q.Goal && r.Candidate == c.Candidate && reflect.DeepEqual(receipt.Inputs, q.Inputs) {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return ErrInvalidResult
}
