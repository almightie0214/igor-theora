package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func issueCloseNotices(ctx context.Context, s *store.Store, numbers goalNumberSet, task graph.Task, runs []store.Run) ([]telegramNotice, error) {
	var notices []telegramNotice
	for _, run := range runs {
		if run.Stage != "merge" && run.Stage != "goal_review" {
			continue
		}
		events, err := s.Events(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		for _, event := range events {
			var note struct {
				Number int `json:"issue_close_failed"`
			}
			if event.Kind != "note" || json.Unmarshal([]byte(event.Payload), &note) != nil || note.Number <= 0 {
				continue
			}
			goal, err := s.Goal(ctx, task.GoalID)
			if err != nil {
				return nil, err
			}
			notices = append(notices, telegramNotice{key: fmt.Sprintf("issue-close:%d", event.Seq), text: fmt.Sprintf("⚠️ %s | %s: main 병합됨, issue #%d을 닫지 못함 — 직접 닫아 주세요", numbers.Label(goal.Seq), task.GoalID, note.Number)})
		}
	}
	return notices, nil
}

func goalIssueCloseFailure(goal graph.Goal, tasks []graph.Task, notes map[string]int) string {
	for _, task := range tasks {
		if number := notes[task.GoalID+"/"+task.ID]; number > 0 {
			return fmt.Sprintf("⚠️ G-%d | %s: main 병합됨, issue #%d을 닫지 못함 — 직접 닫아 주세요", goal.Seq, goal.ID, number)
		}
	}
	return ""
}
