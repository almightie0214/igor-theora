package flow

import (
	"context"
	"database/sql"
	"encoding/hex"
	"strings"
	"unicode/utf8"
)

// IntegrationEntry is durable scheduling evidence, not publication authority.
// Identity binds one Prepare round; Reserved spans Prepare/Gate/Review/Publish.
// No expiry or Run settlement releases it: effect-aware release is a separate command.
type IntegrationEntry struct {
	Identity                string
	IntegrationGitTargetKey string
	Project                 ProjectKey
	Goal                    GoalID
	Task                    TaskID
	WorkflowRun             string
	Prepare                 WorkID
	BranchID                string
	Round                   uint32
	Priority                int
	ReadySequence           int64
	Reserved                bool
}

func validIntegrationKey(value string) bool {
	return !blank(value) && utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

// QueryIntegrationQueue exposes the accepted ordering across Projects sharing a
// trusted physical target key. Higher priority wins, then event sequence and identity.
func (r Root) QueryIntegrationQueue(ctx context.Context, integrationGitTargetKey string) ([]IntegrationEntry, error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	if !validIntegrationKey(integrationGitTargetKey) {
		return nil, invalid(InvalidScope, "integration_git_target_key", "required physical target identity")
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	rows, err := conn.QueryContext(ctx, `SELECT identity,integration_git_target_key,project,goal_id,task_id,workflow_id,prepare_work,branch_id,round,priority,ready_sequence,reserved FROM flow_integration_queue WHERE integration_git_target_key=? ORDER BY priority DESC,ready_sequence,identity`, integrationGitTargetKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []IntegrationEntry
	for rows.Next() {
		var e IntegrationEntry
		if err := rows.Scan(&e.Identity, &e.IntegrationGitTargetKey, &e.Project, &e.Goal, &e.Task, &e.WorkflowRun, &e.Prepare, &e.BranchID, &e.Round, &e.Priority, &e.ReadySequence, &e.Reserved); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// Readiness is captured in the same transaction as the accepted result/revision,
// ignoring capacity and retry clocks. Dependencies and required Artifacts still
// use the existing frontier owner. Claims never invent readiness timestamps.
func persistIntegrationReady(ctx context.Context, tx *sql.Tx, s DecisionSnapshot) error {
	if !hasIntegrationGitTargetKey(s.Bundle) {
		return nil
	}
	d, err := DecideFrontier(s.Bundle.Project, s.Bundle.ID, s, DecisionObservation{})
	if err != nil {
		return err
	}
	for _, ready := range d.Ready {
		t := lineageTask(s.Bundle, ready.Task)
		binding, ok := developmentBinding(t.Workflow, ready.WorkUnit)
		if !ok || binding.Stage != DevelopmentPrepare {
			continue
		}
		if err := insertIntegrationReady(ctx, tx, s.Bundle, t, binding); err != nil {
			return err
		}
	}
	return nil
}

func hasIntegrationGitTargetKey(b GoalBundle) bool {
	for _, t := range b.Tasks {
		if t.Workflow.Development != nil {
			return true
		}
	}
	return false
}

func insertIntegrationReady(ctx context.Context, tx *sql.Tx, b GoalBundle, t Task, n DevelopmentWorkBinding) error {
	digest := commandDigest("integration_queue", []string{string(b.Project), string(t.Workflow.WorkflowRun), string(n.ID)})
	e := IntegrationEntry{Identity: hex.EncodeToString(digest[:]), IntegrationGitTargetKey: t.Workflow.Development.IntegrationGitTargetKey, Project: b.Project, Goal: b.ID, Task: t.ID, WorkflowRun: t.Workflow.WorkflowRun, Prepare: n.ID, BranchID: n.BranchID, Round: n.Round, Priority: t.Priority}
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM flow_integration_queue WHERE identity=?)", e.Identity).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	result, err := tx.ExecContext(ctx, "INSERT INTO flow_events(project,entity_id,evidence) VALUES(?,?,?)", b.Project, e.Identity, canonicalJSON(e))
	if err != nil {
		return err
	}
	sequence, err := result.LastInsertId()
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_integration_queue(identity,integration_git_target_key,project,goal_id,task_id,workflow_id,prepare_work,branch_id,round,priority,ready_sequence) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, e.Identity, e.IntegrationGitTargetKey, e.Project, e.Goal, e.Task, e.WorkflowRun, e.Prepare, e.BranchID, e.Round, e.Priority, sequence)
	return err
}
