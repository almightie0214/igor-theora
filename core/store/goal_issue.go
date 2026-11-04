package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

type IssueCopy struct {
	Goal   graph.Goal
	Tasks  []graph.Task
	Card   string
	Closed int
	Noted  map[string]bool
}

// IssueCopies reads cards and delivery state from one snapshot, independent of Goal completion.
func (s *Store) IssueCopies(ctx context.Context) (copies []IssueCopy, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("begin issue copies: %w", err)
	}
	defer rollback(tx, &err)
	copies, err = readIssueCopies(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err = readIssueCopyTasks(ctx, tx, copies); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("finish issue copies snapshot: %w", err)
	}
	return copies, nil
}

const issueCopyWhere = "issue_closed<>1 AND id NOT IN " + reservedGoals

func readIssueCopies(ctx context.Context, tx *sql.Tx) ([]IssueCopy, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+goalColumns+",issue_card,issue_closed FROM goals WHERE "+issueCopyWhere+" ORDER BY seq,id")
	if err != nil {
		return nil, fmt.Errorf("query issue copies: %w", err)
	}
	defer rows.Close()
	var copies []IssueCopy
	for rows.Next() {
		copy := IssueCopy{Noted: map[string]bool{}}
		copy.Goal, err = scanGoal(issueCopyScan{rows, []any{&copy.Card, &copy.Closed}})
		if err != nil {
			return nil, err
		}
		copies = append(copies, copy)
	}
	return copies, rows.Err()
}

func readIssueCopyTasks(ctx context.Context, tx *sql.Tx, copies []IssueCopy) error {
	rows, err := tx.QueryContext(ctx, "SELECT "+taskColumns+",issue_noted FROM tasks WHERE goal_id IN (SELECT id FROM goals WHERE "+issueCopyWhere+") ORDER BY seq,id")
	if err != nil {
		return fmt.Errorf("query issue copy tasks: %w", err)
	}
	defer rows.Close()
	byGoal := make(map[string]int, len(copies))
	for i, copy := range copies {
		byGoal[copy.Goal.ID] = i
	}
	for rows.Next() {
		var noted bool
		task, err := scanTask(issueCopyScan{rows, []any{&noted}})
		if err != nil {
			return err
		}
		copy := &copies[byGoal[task.GoalID]]
		copy.Tasks = append(copy.Tasks, task)
		copy.Noted[task.ID] = noted
	}
	return rows.Err()
}

type issueCopyScan struct {
	rows  *sql.Rows
	extra []any
}

func (r issueCopyScan) Scan(dest ...any) error {
	return r.rows.Scan(append(dest, r.extra...)...)
}

func (s *Store) SetIssueCard(ctx context.Context, goal, card string) error {
	result, err := s.db.ExecContext(ctx, "UPDATE goals SET issue_card=? WHERE id=?", card, goal)
	return affected(result, err, "record issue card")
}

func (s *Store) SetIssueClosed(ctx context.Context, goal string, closed int) error {
	result, err := s.db.ExecContext(ctx, "UPDATE goals SET issue_closed=? WHERE id=?", closed, goal)
	return affected(result, err, "record issue closed")
}

func (s *Store) SetIssueNoted(ctx context.Context, ref graph.TaskRef) error {
	result, err := s.db.ExecContext(ctx, "UPDATE tasks SET issue_noted=1 WHERE goal_id=? AND id=?", ref.GoalID, ref.ID)
	return affected(result, err, "record issue review comment")
}
