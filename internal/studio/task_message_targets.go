package studio

import (
	"context"
	"database/sql"
	"errors"
)

// Selection changes only pending delivery routing, never the original target,
// baseline or input. Bridge validates this exact target against current Flow.
type TaskMessageTargetCommand struct {
	Project, Goal, Task, Command, MessageCommand, Target, ExpectedSelection string
}
type TaskMessageTargetReceipt struct {
	MessageSequence                                    int64
	Command, MessageCommand, Target, ExpectedSelection string
}

func (s *Store) SelectTaskMessageTarget(ctx context.Context, c TaskMessageTargetCommand) (out TaskMessageTargetReceipt, err error) {
	if !validTaskMessageTarget(c) {
		return out, ErrConflict
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		messages, e := readTaskMessages(ctx, tx, c.Project, c.Goal, c.Task, " AND m.command=?", c.MessageCommand)
		if e != nil {
			return e
		}
		if len(messages) == 0 {
			return sql.ErrNoRows
		}
		m := messages[0]
		var found bool
		out, found, e = readTaskMessageTarget(ctx, tx, m.Sequence, c)
		if e != nil || found {
			return e
		}
		if m.State != "waiting" || m.SelectedTargetCommand != c.ExpectedSelection {
			return ErrConflict
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_message_targets(message_sequence,command,target,expected_selection) VALUES(?,?,?,?)`, m.Sequence, c.Command, c.Target, c.ExpectedSelection)
		return e
	})
	if err != nil {
		return TaskMessageTargetReceipt{}, err
	}
	return out, nil
}

func validTaskMessageTarget(c TaskMessageTargetCommand) bool {
	return validKey(c.Project) && validKey(c.Goal) && validKey(c.Task) && validKey(c.Command) && validKey(c.MessageCommand) && validKey(c.Target) && (c.ExpectedSelection == "" || validKey(c.ExpectedSelection))
}

// QueryTaskMessageTarget replays any exact selection command, including one
// superseded by a later user choice. Current eligibility is irrelevant to receipt lookup.
func (s *Store) QueryTaskMessageTarget(ctx context.Context, c TaskMessageTargetCommand) (out TaskMessageTargetReceipt, found bool, err error) {
	if !validTaskMessageTarget(c) {
		return out, false, ErrConflict
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var sequence int64
		e := tx.QueryRowContext(ctx, `SELECT sequence FROM studio_lane_messages WHERE project=? AND goal=? AND task=? AND command=?`, c.Project, c.Goal, c.Task, c.MessageCommand).Scan(&sequence)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		out, found, e = readTaskMessageTarget(ctx, tx, sequence, c)
		return e
	})
	if err != nil {
		return TaskMessageTargetReceipt{}, false, err
	}
	return
}

func readTaskMessageTarget(ctx context.Context, tx *sql.Tx, sequence int64, c TaskMessageTargetCommand) (out TaskMessageTargetReceipt, found bool, err error) {
	out = TaskMessageTargetReceipt{MessageSequence: sequence, Command: c.Command, MessageCommand: c.MessageCommand, Target: c.Target, ExpectedSelection: c.ExpectedSelection}
	var target, expected string
	err = tx.QueryRowContext(ctx, `SELECT target,expected_selection FROM studio_message_targets WHERE message_sequence=? AND command=?`, sequence, c.Command).Scan(&target, &expected)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if target != c.Target || expected != c.ExpectedSelection {
		return out, false, ErrConflict
	}
	return out, true, nil
}
