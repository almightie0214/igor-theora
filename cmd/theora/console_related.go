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
	tasks, err := s.Tasks(ctx, ref.GoalID)
	if err != nil {
		return nil, err
	}
	byID := map[string]graph.Task{}
	for _, task := range tasks {
		byID[task.ID] = task
	}
	rows := []consoleRow{}
	for _, edge := range edges {
		id := ""
		if edge.To == ref.ID {
			id = edge.From
		} else if edge.From == ref.ID {
			id = edge.To
		}
		if task, ok := byID[id]; ok {
			rows = append(rows, consoleRow{"goal": task.GoalID, "id": task.ID, "seq": task.Seq, "title": task.Title, "status": task.Status})
		}
	}
	return rows, nil
}
