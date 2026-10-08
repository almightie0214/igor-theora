package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type telegramNotice struct {
	key, text string
	task      graph.TaskRef
}

func telegramClip(text string, limit int) string {
	if r := []rune(text); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return text
}

func telegramCandidates(ctx context.Context, s *store.Store) ([]telegramNotice, error) {
	goals, err := s.Goals(ctx)
	if err != nil {
		return nil, err
	}
	result := []telegramNotice{}
	titles := map[string]string{}
	closed := map[string]bool{}
	for _, g := range goals {
		tasks, err := s.Tasks(ctx, g.ID)
		if err != nil {
			return nil, err
		}
		closed[g.ID] = graph.GoalStatus(tasks) == "closed"
		if graph.GoalStatus(tasks) == "done" {
			result = append(result, telegramNotice{key: "goal:" + g.ID, text: fmt.Sprintf("✅ Goal %s %s 완료 (%d Tasks)", g.ID, g.Title, len(tasks))})
		}
		for _, t := range tasks {
			titles[g.ID+"/"+t.ID] = t.Title
			runs, err := s.Runs(ctx, graph.TaskRef{GoalID: g.ID, ID: t.ID}, nil)
			if err != nil {
				return nil, err
			}
			releases, err := telegramRunNotices(ctx, s, runs)
			if err != nil {
				return nil, err
			}
			result = append(result, releases...)
			taskNotices, err := telegramTaskNotices(ctx, s, t, runs, closed[g.ID])
			if err != nil {
				return nil, err
			}
			result = append(result, taskNotices...)
		}
	}
	notices, err := s.MaestroNotices(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, n := range notices {
		if closed[n.Task.GoalID] {
			continue
		}
		result = append(result, telegramMaestroNotices(n, titles[n.Task.GoalID+"/"+n.Task.ID])...)
	}
	return result, nil
}

func telegramTaskNotices(ctx context.Context, s *store.Store, task graph.Task, runs []store.Run, closed bool) ([]telegramNotice, error) {
	if closed || task.Status != graph.Blocked {
		return nil, nil
	}
	if handed, err := s.MaestroHandedOver(ctx, engine.MaestroBlockingRun(runs)); err != nil || !handed {
		return nil, err
	}
	return []telegramNotice{telegramTaskNotice(task, runs)}, nil
}

func telegramTaskNotice(t graph.Task, runs []store.Run) telegramNotice {
	name := t.GoalID + "/" + t.ID
	n := telegramNotice{task: graph.TaskRef{GoalID: t.GoalID, ID: t.ID}, key: fmt.Sprintf("blocked:%s:%d:%s", name, t.Attempt, fmt.Sprintf("%x", sha256.Sum256([]byte(t.BlockedReason)))[:12]), text: "⛔ " + name + " " + t.Title + "\n" + t.BlockedReason}
	if strings.HasPrefix(t.BlockedReason, "needs_input: ") {
		var last int64
		for _, r := range runs {
			if r.ID > last {
				last = r.ID
			}
		}
		n.key = fmt.Sprintf("input:%s:%d", name, last)
		n.text = "❓ " + name + " " + t.Title + "\n" + telegramClip(strings.TrimPrefix(t.BlockedReason, "needs_input: "), 3500) + "\n이 메시지에 답장하면 답변으로 기록됩니다"
	}
	return n
}

func telegramMaestroNotices(n store.MaestroNotice, title string) []telegramNotice {
	result := []telegramNotice{}
	name := n.Task.GoalID + "/" + n.Task.ID
	switch n.Action {
	case "escalate":
		result = append(result, telegramNotice{task: n.Task, key: fmt.Sprintf("maestro:%s:%d", name, n.RunID), text: "🧭 " + name + "\n" + n.Text})
	case "answer":
		result = append(result, telegramNotice{task: n.Task, key: fmt.Sprintf("decision:%s:%d", name, n.RunID), text: "🧭 Maestro 결정 " + name + " " + title + "\n" + telegramClip(n.Text, 1500) + "\n이의가 있으면 UI의 지시(tell)로 알려 주세요"})
	}
	if n.Limit {
		result = append(result, telegramNotice{task: n.Task, key: fmt.Sprintf("limit:%s:%d", name, n.LimitSeq), text: "🧭 " + name + " Maestro 한도 도달"})
	}
	return result
}

func telegramRunNotices(ctx context.Context, s *store.Store, runs []store.Run) ([]telegramNotice, error) {
	result := []telegramNotice{}
	for _, r := range runs {
		if r.Stage != "release" || r.Status == "running" {
			continue
		}
		var view releaseView
		if err := json.Unmarshal([]byte(r.Result), &view); r.Result != "" && err != nil {
			return nil, err
		}
		if view.PR == 0 {
			events, err := s.Events(ctx, r.ID)
			if err != nil {
				return nil, err
			}
			view.PR, view.URL = releasePRFromEvents(events)
		}
		// "#0" is a missing pull request, not a number.
		number := strings.TrimPrefix(fmt.Sprintf("#%d", view.PR), "#0")
		result = append(result, telegramNotice{key: fmt.Sprintf("release:%d", r.ID), text: fmt.Sprintf("PR %s %s  %s  %s", number, view.URL, releaseOutcome(r, view), r.FinishedAt.Format(time.RFC3339))})
	}
	return result, nil
}

func (b *telegramBot) seed(ctx context.Context, s *store.Store, chat int64) error {
	notices, err := telegramCandidates(ctx, s)
	if err != nil {
		return err
	}
	for _, n := range notices {
		if strings.HasPrefix(n.key, "input:") {
			continue
		}
		if err := s.SaveTelegramMessage(ctx, store.TelegramMessage{Key: n.key, ChatID: chat, Task: n.task, SentAt: time.Now()}); err != nil {
			return err
		}
	}
	return nil
}

func (b *telegramBot) notify(ctx context.Context, s *store.Store) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cfg.ChatID == 0 || b.rejected {
		return nil
	}
	if err := b.sendBriefings(ctx, s, time.Now()); err != nil {
		return err
	}
	notices, err := telegramCandidates(ctx, s)
	if err != nil {
		return err
	}
	for _, n := range notices {
		if exists, err := s.HasTelegramMessage(ctx, n.key); err != nil || exists {
			if err != nil {
				return err
			}
			continue
		}
		id, err := b.send(ctx, telegramClip(n.text, 4000), strings.HasPrefix(n.key, "input:"))
		if err != nil {
			b.apiFailure(err)
			return err
		}
		if err := s.SaveTelegramMessage(ctx, store.TelegramMessage{Key: n.key, ChatID: b.cfg.ChatID, MessageID: id, Task: n.task, SentAt: time.Now()}); err != nil {
			return err
		}
	}
	return nil
}

func (b *telegramBot) watch(ctx context.Context, s *store.Store) {
	ticks := time.NewTicker(60 * time.Second)
	defer ticks.Stop()
	ch, take, remove := b.signals.subscribe()
	defer remove()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks.C:
		case <-ch:
			take()
		}
		_ = b.notify(ctx, s)
	}
}
