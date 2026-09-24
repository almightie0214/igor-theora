package flow

import (
	"context"
	"database/sql"
	"errors"
	"unicode/utf8"
)

// WorkAgent is an immutable work assignment. Crew validates the Agent/Role;
// Flow pins the selected employee across retries and configuration changes.
type WorkAgent struct{ Agent, Role string }

const workAgentSchema = `
CREATE TABLE IF NOT EXISTS flow_work_agents (
 project TEXT NOT NULL, goal TEXT NOT NULL, task TEXT NOT NULL,
 graph_id TEXT NOT NULL, node_id TEXT NOT NULL, agent TEXT NOT NULL, role TEXT NOT NULL,
 source_run TEXT NOT NULL, PRIMARY KEY(project,graph_id,node_id)
);
CREATE TRIGGER IF NOT EXISTS flow_work_agents_no_update BEFORE UPDATE ON flow_work_agents
BEGIN SELECT RAISE(ABORT,'immutable work Agent'); END;
CREATE TRIGGER IF NOT EXISTS flow_work_agents_no_delete BEFORE DELETE ON flow_work_agents
BEGIN SELECT RAISE(ABORT,'immutable work Agent'); END;
`

// AssignWorkAgent returns the existing assignment or atomically records the
// Crew-selected proposal for new work. It never changes an existing employee.
// Caller must resolve the returned Agent through Crew before Studio admission.
func (r Root) AssignWorkAgent(ctx context.Context, q ExecutionRequest, proposed WorkAgent) (out WorkAgent, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	for _, id := range []string{proposed.Agent, proposed.Role} {
		if blank(id) || !utf8.ValidString(id) {
			return out, ErrInvalidResult
		}
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	if r.store.runtime.epoch == 0 || r.store.runtime.epoch != q.Epoch {
		return out, ErrStaleRun
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		held, err := effectiveExecutionHoldForRun(ctx, tx, q.Project, q.RunID)
		if err != nil {
			return err
		}
		if held {
			return ErrExecutionHeld
		}
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return err
		}
		if err := validateWorkAgent(ctx, tx, q, proposed); err != nil {
			return err
		}
		var goal GoalID
		var task TaskID
		err = tx.QueryRowContext(ctx, `SELECT goal,task,agent,role FROM flow_work_agents WHERE project=? AND graph_id=? AND node_id=?`, q.Project, q.ExecutionGraph.ID, q.Node).Scan(&goal, &task, &out.Agent, &out.Role)
		if err == nil {
			if goal != q.Goal || task != q.Task || out.Role != proposed.Role {
				return ErrInvalidResult
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := independentWorkAgent(ctx, tx, q, proposed); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO flow_work_agents VALUES(?,?,?,?,?,?,?,?)`, q.Project, q.Goal, q.Task, q.ExecutionGraph.ID, q.Node, proposed.Agent, proposed.Role, q.RunID)
		out = proposed
		return err
	})
	return
}

func validateWorkAgent(ctx context.Context, tx *sql.Tx, q ExecutionRequest, proposed WorkAgent) error {
	m, err := readClaimDefinition(ctx, tx, q)
	if err != nil {
		return err
	}
	m, err = readClaimInputs(ctx, tx, q, m)
	if err != nil {
		return err
	}
	w, err := resolveWorkContract(ctx, tx, q, m)
	if err != nil {
		return err
	}
	if w.Role != "" && w.Role != proposed.Role {
		return ErrInvalidResult
	}
	if w.Agent != "" && w.Agent != proposed.Agent {
		return ErrInvalidResult
	}
	return nil
}

func independentWorkAgent(ctx context.Context, tx *sql.Tx, q ExecutionRequest, a WorkAgent) error {
	var count int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_work_agents WHERE project=? AND goal=? AND task=? AND agent=? AND (role='reviewer') != (?='reviewer')`, q.Project, q.Goal, q.Task, a.Agent, a.Role).Scan(&count)
	if err != nil {
		return err
	}
	if count != 0 {
		return ErrInvalidResult
	}
	return nil
}
