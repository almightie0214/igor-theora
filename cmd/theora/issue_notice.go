package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func issueCloseNotices(ctx context.Context, s *store.Store, task graph.Task, runs []store.Run) ([]telegramNotice, error) {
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
			notices = append(notices, telegramNotice{key: fmt.Sprintf("issue-close:%d", event.Seq), text: fmt.Sprintf("⚠️ G-%d | %s: main 병합됨, issue #%d을 닫지 못함 — 직접 닫아 주세요", goal.Seq, task.GoalID, note.Number)})
		}
	}
	return notices, nil
}

func goalIssueCloseFailure(ctx context.Context, s *store.Store, tasks []graph.Task) (string, error) {
	for _, task := range tasks {
		runs, err := s.Runs(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, nil)
		if err != nil {
			return "", err
		}
		notices, err := issueCloseNotices(ctx, s, task, runs)
		if err != nil {
			return "", err
		}
		if len(notices) > 0 {
			return notices[len(notices)-1].text, nil
		}
	}
	return "", nil
}
