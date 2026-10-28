package main

import (
	"context"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleGoal(ctx context.Context, s *store.Store, id string) (consoleRow, error) {
	goal, err := s.Goal(ctx, id)
	if err != nil {
		return nil, err
	}
	tasks, err := s.Tasks(ctx, id)
	if err != nil {
		return nil, err
	}
	view, err := consoleExecutionSnapshot(ctx, s, "")
	if err != nil {
		return nil, err
	}
	rows := []consoleRow{}
	if view["execution"].(consoleRow)["available"] == true {
		for _, task := range view["tasks"].([]consoleRow) {
			if task["goal"] == id {
				task["execution_control"] = view["execution"]
				rows = append(rows, task)
			}
		}
	} else {
		for _, task := range tasks {
			rows = append(rows, consoleRow{"id": task.ID, "title": task.Title, "status": task.Status, "seq": task.Seq})
		}
	}
	return consoleRow{"id": goal.ID, "title": goal.Title, "summary": goal.Summary, "spec": goal.Spec, "design": goal.Design, "issue": goal.Issue, "seq": goal.Seq, "status": graph.GoalStatus(tasks), "execution": view["execution"], "tasks": rows}, nil
}
