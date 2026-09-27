package incident

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type TaskCompletionFlow interface {
	QueryTaskCompletionRecovery(context.Context, flow.ProjectKey) ([]flow.TaskCompletionRecoveryItem, error)
	RecoverTaskCompletion(context.Context, flow.TaskCompletionRecoveryCommand) (flow.TaskCompletionRecoveryDelivery, error)
}

const taskCompletionSchema = `CREATE TABLE IF NOT EXISTS maestro_task_completion (
 project TEXT NOT NULL,goal TEXT NOT NULL,task TEXT NOT NULL,observation BLOB NOT NULL,
 PRIMARY KEY(project,goal,task));
 CREATE TABLE IF NOT EXISTS maestro_task_completion_commands (
 project TEXT NOT NULL,command_id TEXT NOT NULL,command BLOB NOT NULL,
 outcome BLOB,completed INTEGER NOT NULL DEFAULT 0,PRIMARY KEY(project,command_id));`

// Drain before polling: Flow may have committed and removed its notification
// before Maestro received the reply. No operator Start is synthesized here.
func (s *ConflictIncidents) ReconcileTaskCompletion(ctx context.Context, peer TaskCompletionFlow, project flow.ProjectKey) error {
	failures := []error{s.reconcilePendingTaskCompletion(ctx, peer, project)}
	items, err := peer.QueryTaskCompletionRecovery(ctx, project)
	if err != nil {
		return errors.Join(append(failures, err)...)
	}
	for _, item := range items {
		if err = s.reconcileTaskCompletion(ctx, peer, project, item); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (s *ConflictIncidents) reconcileTaskCompletion(ctx context.Context, peer TaskCompletionFlow, project flow.ProjectKey, item flow.TaskCompletionRecoveryItem) error {
	inserted := false
	err := s.write(ctx, func(tx *sql.Tx) error {
		ref := item.Observation.Path.Ref
		_, err := tx.ExecContext(ctx, `INSERT INTO maestro_task_completion(project,goal,task,observation) VALUES(?,?,?,?) ON CONFLICT(project,goal,task) DO UPDATE SET observation=excluded.observation WHERE maestro_task_completion.observation!=excluded.observation`, project, ref.Goal, ref.Task, mustInvestigationJSON(item))
		if err != nil || item.Command == nil {
			return err
		}
		if item.Command.Project != project || item.Command.Goal != ref.Goal || item.Command.Task != ref.Task || item.Command.CommandID == "" {
			return flow.ErrInvestigation
		}
		raw := mustInvestigationJSON(item.Command)
		result, err := tx.ExecContext(ctx, `INSERT INTO maestro_task_completion_commands(project,command_id,command) VALUES(?,?,?) ON CONFLICT(project,command_id) DO NOTHING`, project, item.Command.CommandID, raw)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		inserted = count == 1
		if err != nil {
			return err
		}
		var sealed []byte
		if err = tx.QueryRowContext(ctx, `SELECT command FROM maestro_task_completion_commands WHERE project=? AND command_id=?`, project, item.Command.CommandID).Scan(&sealed); err != nil {
			return err
		}
		if string(sealed) != string(raw) {
			return flow.ErrIdempotencyConflict
		}
		return nil
	})
	if err != nil || !inserted {
		return err
	}
	return s.deliverTaskCompletion(ctx, peer, *item.Command)
}

func (p *processFlowPeer) QueryTaskCompletionRecovery(ctx context.Context, project flow.ProjectKey) (out []flow.TaskCompletionRecoveryItem, err error) {
	err = p.call(ctx, "completion/query", struct{ Project flow.ProjectKey }{project}, &out)
	return
}

func (p *processFlowPeer) RecoverTaskCompletion(ctx context.Context, c flow.TaskCompletionRecoveryCommand) (out flow.TaskCompletionRecoveryDelivery, err error) {
	err = p.call(ctx, "completion/apply", c, &out)
	return
}

func (s *ConflictIncidents) pendingTaskCompletion(ctx context.Context, project flow.ProjectKey) ([]flow.TaskCompletionRecoveryCommand, error) {
	s.writer.Lock()
	defer s.writer.Unlock()
	rows, err := s.db.QueryContext(ctx, `SELECT command FROM maestro_task_completion_commands WHERE project=? AND completed=0 ORDER BY command_id`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var commands []flow.TaskCompletionRecoveryCommand
	for rows.Next() {
		var raw []byte
		var c flow.TaskCompletionRecoveryCommand
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &c); err != nil {
			return nil, err
		}
		commands = append(commands, c)
	}
	return commands, rows.Err()
}

func (s *ConflictIncidents) reconcilePendingTaskCompletion(ctx context.Context, peer TaskCompletionFlow, project flow.ProjectKey) error {
	commands, err := s.pendingTaskCompletion(ctx, project)
	if err != nil {
		return err
	}
	var failures []error
	for _, c := range commands {
		if err = s.deliverTaskCompletion(ctx, peer, c); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (s *ConflictIncidents) deliverTaskCompletion(ctx context.Context, peer TaskCompletionFlow, c flow.TaskCompletionRecoveryCommand) error {
	out, err := peer.RecoverTaskCompletion(ctx, c)
	if err != nil {
		return err
	}
	if out.Receipt != nil {
		if out.Obsolete || out.Receipt.Reference != c.PathReference || out.Receipt.SourceRun != c.SourceRun {
			return flow.ErrInvestigation
		}
	} else if out.Owner == "" || out.Reason == "" || out.WakeCondition == "" {
		return flow.ErrInvestigation
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		raw := mustInvestigationJSON(out)
		_, err := tx.ExecContext(ctx, `UPDATE maestro_task_completion_commands SET outcome=?,completed=? WHERE project=? AND command_id=? AND (outcome IS NULL OR outcome!=?)`, raw, out.Receipt != nil || out.Obsolete, c.Project, c.CommandID, raw)
		return err
	})
}
