package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Use the card parser so stored and direct writer values follow the same format rules.
func parseGoalRelated(id, raw string) ([]string, error) {
	if ReservedGoal(id) && raw == "[]" {
		return []string{}, nil
	}
	card := map[string]any{"title": "Related goals", "spec": "Related goals", "related_goals": json.RawMessage(raw)}
	if id != "" {
		card["id"] = id
	}
	data, err := json.Marshal(card)
	if err != nil {
		return nil, fmt.Errorf("decode related goals: %w", err)
	}
	goal, _, _, err := graph.ParseGoalSpec(data)
	if err != nil {
		return nil, fmt.Errorf("decode related goals: %w", err)
	}
	return goal.RelatedGoals, nil
}

func checkGoalRelated(ctx context.Context, tx *sql.Tx, goal graph.Goal) (string, error) {
	data, err := encodeTaskPaths(goal.RelatedGoals)
	if err != nil {
		return "", err
	}
	if len(goal.RelatedGoals) > 0 {
		if _, err := parseGoalRelated(goal.ID, string(data)); err != nil {
			return "", err
		}
	}
	for i, id := range goal.RelatedGoals {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM goals WHERE id=? AND id NOT IN `+reservedGoals+`)`, id).Scan(&exists); err != nil {
			return "", fmt.Errorf("check related goal: %w", err)
		}
		if !exists {
			return "", &graph.SpecError{Rule: "related_goals_unknown", Path: fmt.Sprintf("$.related_goals[%d]", i), Detail: id + " is not a registered non-reserved Goal"}
		}
	}
	return string(data), nil
}
