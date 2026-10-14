package main

import (
	"context"

	"github.com/almightie0214/igor-theora/core/store"
)

func consoleStructureInbox(ctx context.Context, s *store.Store, d *consoleData) error {
	steps, err := s.LineSteps(ctx)
	if err != nil {
		return err
	}
	for _, step := range store.ActiveLineSteps(steps) {
		task, err := s.Task(ctx, step.Task)
		if err != nil {
			return err
		}
		d.Inbox = append(d.Inbox, consoleRow{"kind": "structure", "id": step.Key + ":" + step.Package, "goal": step.Task.GoalID, "task": step.Task.ID, "seq": step.TaskSeq, "task_title": task.Title, "title": "📐 구조 검토", "text": step.Text(), "at": step.At, "url": "", "run": 0})
	}
	return nil
}
