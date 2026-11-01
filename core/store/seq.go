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

func (s *Store) GoalBySeq(ctx context.Context, seq int) (graph.Goal, error) {
	return scanGoal(s.db.QueryRowContext(ctx, "SELECT "+goalColumns+" FROM goals WHERE seq=?", seq))
}

func (s *Store) TaskBySeq(ctx context.Context, seq int) (graph.Task, error) {
	return scanTask(s.db.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE seq=?", seq))
}

func scanGoal(row interface{ Scan(...any) error }) (graph.Goal, error) {
	var goal graph.Goal
	var related string
	err := row.Scan(&goal.ID, &goal.Title, &goal.Spec, &goal.Summary, &goal.DefectOf, &goal.Seq, &goal.Design, &goal.Issue, &goal.Stopped, &goal.Priority, &related)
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
