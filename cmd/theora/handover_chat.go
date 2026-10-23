package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const handoverRequest = "첨부의 넘김을 분석해 원인과 Maestro에게 보낼 지시 답안을 쓰고, 보내지는 말고 사람의 답을 기다린다."

func (b *telegramBot) checkNotices(ctx context.Context, s *store.Store) error {
	// A chat admission failure must not delay the original Task notice.
	chatErr := b.openHandoverChats(ctx, s)
	return errors.Join(chatErr, b.notify(ctx, s))
}

func (b *telegramBot) openHandoverChats(ctx context.Context, s *store.Store) error {
	goals, err := s.Goals(ctx)
	if err != nil {
		return err
	}
	for _, goal := range goals {
		tasks, err := s.Tasks(ctx, goal.ID)
		if err != nil {
			return err
		}
		if graph.GoalStatus(tasks) == "closed" {
			continue
		}
		for _, task := range tasks {
			if err := b.openHandoverChat(ctx, s, task); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *telegramBot) openHandoverChat(ctx context.Context, s *store.Store, task graph.Task) error {
	run, err := engine.TaskHandover(ctx, s, task)
	if err != nil || run == 0 {
		return err
	}
	key := fmt.Sprintf("handover:%s/%s:%d", task.GoalID, task.ID, run)
	exists, err := s.HasTelegramMessage(ctx, key)
	if err != nil || exists {
		return err
	}
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, nil)
	if err != nil {
		return err
	}
	var result struct{ Reason string }
	for _, r := range runs {
		if r.ID == run {
			if err := json.Unmarshal([]byte(r.Result), &result); err != nil {
				return err
			}
			break
		}
	}
	attachment := store.DesignAttachment{Name: "handover.md", Mime: "text/plain", Data: []byte(fmt.Sprintf(
		"# T-%d | %s\n\nTask: %s/%s\nMaestro run: %d\n\n## 막힘 사유\n%s\n\n## Maestro 넘김 사유\n%s\n",
		task.Seq, task.Title, task.GoalID, task.ID, run, task.BlockedReason, result.Reason))}
	b.chatMu.Lock()
	defer b.chatMu.Unlock()
	cfg, err := config.Load(projectConfigPath(b.project))
	if err != nil {
		return err
	}
	defaults := cfg.Assistant
	if defaults == nil {
		defaults = config.DefaultAssistant()
	}
	model, _, err := designInitialModel(b.project)
	if err != nil {
		return err
	}
	text := fmt.Sprintf("T-%d 넘김 분석\n%s", task.Seq, handoverRequest)
	id, err := s.AddHandoverChat(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, run, key, text, attachment, model, defaults.Mode, defaults.Folders, time.Now())
	if err != nil {
		return err
	}
	if id != 0 {
		connectProjectWake(b.project, b.wake)
		b.signals.publish(1)
	}
	return nil
}
