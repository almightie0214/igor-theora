package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type retroNoticeCard struct{ Title, Problem, Improvement, Effect string }

func telegramRetroNotices(ctx context.Context, s *store.Store) ([]telegramNotice, error) {
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: store.RetroGoal, ID: store.RetroTask}, nil)
	if err != nil {
		return nil, err
	}
	var notices []telegramNotice
	for _, run := range runs {
		if run.Status != "succeeded" {
			continue
		}
		var result struct {
			Cards   []retroNoticeCard `json:"cards"`
			Metrics store.Metrics     `json:"metrics"`
		}
		if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
			return nil, fmt.Errorf("retro run %d: %w", run.ID, err)
		}
		if len(result.Cards) == 0 {
			notices = append(notices, telegramNotice{key: fmt.Sprintf("retro:%d", run.ID), text: fmt.Sprintf("🔁 자가개선: 이번 주기에는 제안 없음 (%s ~ %s)", result.Metrics.Since.Format("2006-01-02 15:04"), result.Metrics.Until.Format("2006-01-02 15:04"))})
		}
		for i, c := range result.Cards {
			id := fmt.Sprintf("R%d.%d", run.ID, i+1)
			notices = append(notices, telegramNotice{key: "retro:" + id, text: fmt.Sprintf("🔁 자가개선 %s %s\n문제: %s\n개선: %s\n효과: %s", id, c.Title, c.Problem, c.Improvement, c.Effect)})
		}
	}
	return notices, nil
}
