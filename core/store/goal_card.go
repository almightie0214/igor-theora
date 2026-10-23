package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

// GoalCard keeps a card's definitions and dependencies in the same committed snapshot.
func (s *Store) GoalCard(ctx context.Context, id string) (goal graph.Goal, tasks []graph.Task, edges []graph.Edge, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return graph.Goal{}, nil, nil, fmt.Errorf("begin goal card: %w", err)
	}
	defer rollback(tx, &err)
	goal, err = scanGoal(tx.QueryRowContext(ctx, "SELECT "+goalColumns+" FROM goals WHERE id=?", id))
	if err != nil {
		return graph.Goal{}, nil, nil, err
	}
	stored, err := readGoalUpdateTasks(ctx, tx, id)
	if err != nil {
		return graph.Goal{}, nil, nil, err
	}
	for _, task := range stored {
		tasks = append(tasks, task)
	}
	edges, err = readGoalCardEdges(ctx, tx, id)
	if err != nil {
		return graph.Goal{}, nil, nil, err
	}
	if err = tx.Commit(); err != nil {
		return graph.Goal{}, nil, nil, fmt.Errorf("finish goal card snapshot: %w", err)
	}
	return goal, tasks, edges, nil
}

func readGoalCardEdges(ctx context.Context, tx *sql.Tx, id string) ([]graph.Edge, error) {
	rows, err := tx.QueryContext(ctx, "SELECT goal_id,from_goal,from_task,to_task FROM task_edges WHERE goal_id=? ORDER BY goal_id,from_goal,from_task,to_task", id)
	if err != nil {
		return nil, fmt.Errorf("query goal card edges: %w", err)
	}
	defer rows.Close()
	var edges []graph.Edge
	for rows.Next() {
		var edge graph.Edge
		if err := rows.Scan(&edge.GoalID, &edge.FromGoal, &edge.From, &edge.To); err != nil {
			return nil, fmt.Errorf("read goal card edge: %w", err)
		}
		edges = append(edges, edge)
	}
	return edges, rows.Err()
}
