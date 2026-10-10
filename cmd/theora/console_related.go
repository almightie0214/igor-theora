package main

import (
	"context"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleRelated(ctx context.Context, s *store.Store, ref graph.TaskRef) ([]consoleRow, error) {
	edges, err := s.Edges(ctx, ref.GoalID)
	if err != nil {
		return nil, err
	}
	rows := []consoleRow{}
	for _, edge := range edges {
		var related graph.TaskRef
		if edge.GoalID == ref.GoalID && edge.To == ref.ID {
			related = graph.TaskRef{GoalID: edge.SourceGoal(), ID: edge.From}
		} else if edge.SourceGoal() == ref.GoalID && edge.From == ref.ID {
			related = graph.TaskRef{GoalID: edge.GoalID, ID: edge.To}
		} else {
			continue
		}
		task, err := s.Task(ctx, related)
		if err != nil {
			return nil, err
		}
		rows = append(rows, consoleRow{"goal": task.GoalID, "id": task.ID, "seq": task.Seq, "title": task.Title, "status": task.Status})
	}
	return rows, nil
}
