package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

const handoverRequest = "첨부의 넘김을 분석해 원인을 찾고, 조율자에게 지시를 보내 Task를 진행시킨 뒤 무엇이 있었고 어떻게 처리했는지 짧게 보고한다."

func (b *telegramBot) openHandoverChats(ctx context.Context, s *store.Store, project ...string) error {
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
			if err := b.openHandoverChat(ctx, s, task, project...); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *telegramBot) openHandoverChat(ctx context.Context, s *store.Store, task graph.Task, project ...string) error {
	target := b.project
	if len(project) > 0 {
		target = project[0]
	}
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
	code := lang.Current()
	attachment := store.DesignAttachment{Name: "handover.md", Mime: "text/plain", Data: []byte(fmt.Sprintf(
		"# T-%d | %s\n\nTask: %s/%s\n%s\n\n## 막힘 사유\n%s\n\n%s\n%s\n",
		task.Seq, task.Title, task.GoalID, task.ID, fmt.Sprintf(lang.Text(code, "조율자 run: %d"), run), task.BlockedReason, lang.Text(code, "## 조율자 넘김 사유"), result.Reason))}
	b.chatMu.Lock()
	defer b.chatMu.Unlock()
	cfg, err := config.Load(projectConfigPath(target))
	if err != nil {
		return err
	}
	defaults := cfg.Assistant
	if defaults == nil {
		defaults = config.DefaultAssistant()
	}
	model, _, err := designInitialModel(target)
	if err != nil {
		return err
	}
	text := fmt.Sprintf(lang.Text(code, "T-%d 넘김 분석"), task.Seq) + "\n" + lang.Text(code, handoverRequest)
	id, err := s.AddHandoverChat(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, run, key, text, attachment, model, defaults.Mode, defaults.Folders, time.Now())
	if err != nil {
		return err
	}
	if id != 0 {
		connectProjectWake(target, b.wake)
		b.signals.publish(1)
	}
	return nil
}
