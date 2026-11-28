package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

func (s *Store) Goal(ctx context.Context, id string) (graph.Goal, error) {
	return scanGoal(s.db.QueryRowContext(ctx, "SELECT "+goalColumns+" FROM goals WHERE id=?", id))
}

// GoalHeading reads only the heading and summary of one registered Goal.
func (s *Store) GoalHeading(ctx context.Context, id string) (graph.Goal, error) {
	goal := graph.Goal{ID: id}
	err := s.db.QueryRowContext(ctx, `SELECT seq,title,summary FROM goals WHERE id=?`, id).Scan(&goal.Seq, &goal.Title, &goal.Summary)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrGoalNotFound
	}
	if err != nil {
		return graph.Goal{}, fmt.Errorf("read goal heading %s: %w", id, err)
	}
	return goal, nil
}

func (s *Store) GoalBySeq(ctx context.Context, seq int) (graph.Goal, error) {
	return scanGoal(s.db.QueryRowContext(ctx, "SELECT "+goalColumns+" FROM goals WHERE seq=?", seq))
}

func (s *Store) TaskBySeq(ctx context.Context, seq int) (graph.Task, error) {
	return scanTask(s.db.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE seq=?", seq))
}

type RevertGoalExistsError struct {
	GoalID string
}

func (e *RevertGoalExistsError) Error() string {
	return "revert goal already exists: " + e.GoalID
}

func (s *Store) RevertGoal(ctx context.Context, goalID string) (string, bool, error) {
	return revertGoalRow(ctx, s.db, goalID)
}

func (s *Store) RegisterRevertGoal(ctx context.Context, targetGoalID string, goal graph.Goal, tasks []graph.Task, edges []graph.Edge) (created graph.Goal, assigned []graph.Task, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return graph.Goal{}, nil, fmt.Errorf("begin revert goal: %w", err)
	}
	defer rollback(tx, &err)
	if existing, found, err := revertGoalRow(ctx, tx, targetGoalID); err != nil {
		return graph.Goal{}, nil, err
	} else if found {
		return graph.Goal{}, nil, &RevertGoalExistsError{GoalID: existing}
	}
	created, assigned, err = addGoalTx(ctx, tx, goal, tasks, edges, true)
	if err != nil {
		return graph.Goal{}, nil, err
	}
	if err = tx.Commit(); err != nil {
		return graph.Goal{}, nil, fmt.Errorf("commit revert goal: %w", err)
	}
	return created, assigned, nil
}

func revertGoalRow(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, goalID string) (string, bool, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT t.goal_id FROM tasks t JOIN goals g ON g.id=t.goal_id WHERE g.compare=0 AND substr(t.reverts,1,length(?1)+1)=?1||'/' ORDER BY t.seq LIMIT 1`, goalID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read revert goal: %w", err)
	}
	return id, true, nil
}

func scanGoal(row interface{ Scan(...any) error }) (graph.Goal, error) {
	var goal graph.Goal
	var related string
	err := row.Scan(&goal.ID, &goal.Title, &goal.Spec, &goal.Summary, &goal.DefectOf, &goal.Seq, &goal.Design, &goal.Issue, &goal.Stopped, &goal.Priority, &related, &goal.Compare)
	if errors.Is(err, sql.ErrNoRows) {
		return graph.Goal{}, fmt.Errorf("read goal: %w", ErrGoalNotFound)
	}
	if err != nil {
		return graph.Goal{}, fmt.Errorf("read goal: %w", err)
	}
	goal.RelatedGoals, err = parseGoalRelated(goal.ID, related)
	if err != nil {
		return graph.Goal{}, err
	}
	return goal, nil
}
