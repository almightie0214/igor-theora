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

func telegramCandidates(ctx context.Context, s *store.Store, project string) ([]telegramNotice, error) {
	goals, err := s.Goals(ctx)
	if err != nil {
		return nil, err
	}
	notices, err := s.MaestroNotices(ctx, "")
	if err != nil {
		return nil, err
	}
	maestro := map[string]store.MaestroNotice{}
	for _, n := range notices {
		maestro[n.Task.GoalID+"/"+n.Task.ID] = n
	}
	result := []telegramNotice{}
	tasksByRef := map[string]graph.Task{}
	closed := map[string]bool{}
	for _, g := range goals {
		tasks, err := s.Tasks(ctx, g.ID)
		if err != nil {
			return nil, err
		}
		closed[g.ID] = graph.GoalStatus(tasks) == "closed"
		if graph.GoalStatus(tasks) == "done" {
			result = append(result, telegramNotice{key: "goal:" + g.ID, text: fmt.Sprintf("✅ G-%d | %s 완료 (%d Tasks)", g.Seq, g.Title, len(tasks))})
		}
		for _, t := range tasks {
			tasksByRef[g.ID+"/"+t.ID] = t
			taskNotices, err := telegramTaskCandidates(ctx, s, t, closed[g.ID], maestro[g.ID+"/"+t.ID])
			if err != nil {
				return nil, err
			}
			result = append(result, taskNotices...)
		}
	}
	for _, n := range notices {
		if closed[n.Task.GoalID] {
			continue
		}
		ns, err := telegramCurrentMaestro(ctx, s, n, tasksByRef[n.Task.GoalID+"/"+n.Task.ID])
		if err != nil {
			return nil, err
		}
		result = append(result, ns...)
	}
	consults, err := telegramConsultNotices(ctx, s, tasksByRef, closed)
	if err != nil {
		return nil, err
	}
	result = append(result, consults...)
	retro, err := telegramRetroNotices(ctx, s)
	if err != nil {
		return nil, err
	}
	result = append(result, retro...)
	system, err := telegramSystemNotices(ctx, s, project)
	return append(result, system...), err
}

func telegramTaskCandidates(ctx context.Context, s *store.Store, task graph.Task, closed bool, maestro store.MaestroNotice) ([]telegramNotice, error) {
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, nil)
	if err != nil {
		return nil, err
	}
	issues, err := issueCloseNotices(ctx, s, task, runs)
	if err != nil {
		return nil, err
	}
	notices, err := telegramTaskNotices(ctx, s, task, runs, closed, maestro)
	if err != nil {
		return nil, err
	}
	requests, err := telegramRunRequests(ctx, s, task, closed)
	return append(append(issues, notices...), requests...), err
}

const telegramRunInstructions = "이 메시지에 '승인' 또는 '거부'로 답장하세요"
const telegramRunConsole = "🔧 argv가 길어 콘솔에서 승인하세요"

func telegramRunRequests(ctx context.Context, s *store.Store, task graph.Task, closed bool) ([]telegramNotice, error) {
	if closed {
		return nil, nil
	}
	ref := graph.TaskRef{GoalID: task.GoalID, ID: task.ID}
	requests, err := s.RunRequests(ctx, ref)
	if err != nil {
		return nil, err
	}
	var result []telegramNotice
	for _, request := range requests {
		if request.Approval != nil || request.Result != nil {
			continue
		}
		argv, _ := json.Marshal(request.Argv)
		text := fmt.Sprintf("🔧 T-%d | %s\n%s\n%s\n%s", task.Seq, task.Title, argv, request.Reason, telegramRunInstructions)
		if len([]rune(text)) > 4000 {
			text = telegramRunConsole
		}
		result = append(result, telegramNotice{task: ref, key: fmt.Sprintf("request:%s/%s:%d", ref.GoalID, ref.ID, request.Seq), text: text})
	}
	return result, nil
}

func telegramCurrentMaestro(ctx context.Context, s *store.Store, n store.MaestroNotice, task graph.Task) ([]telegramNotice, error) {
	if n.Action == "escalate" {
		if task.Status == graph.Blocked {
			handed, err := engine.TaskHandedOver(ctx, s, task)
			if err != nil || !handed {
				return nil, err
			}
		} else if n.To != "human" && n.To != "" {
			return nil, nil
		}
		current, err := telegramQuestionCurrent(ctx, s, task, nil, n)
		if err != nil || !current {
			return nil, err
		}
		sent, err := s.HasTelegramMessage(ctx, fmt.Sprintf("input:%s/%s:%d", n.Task.GoalID, n.Task.ID, n.RunID))
		if err != nil {
			return nil, err
		}
		if sent {
			n.Action = "" // Omit only the escalate; keep any limit notice.
		}
	}
	return telegramMaestroNotices(n, task), nil
}

func telegramConsultNotices(ctx context.Context, s *store.Store, tasks map[string]graph.Task, closed map[string]bool) ([]telegramNotice, error) {
	decisions, err := s.ConsultDecisions(ctx, "")
	if err != nil {
		return nil, err
	}
	result := []telegramNotice{}
	for _, decision := range decisions {
		if closed[decision.Task.GoalID] {
			continue
		}
		name := decision.Task.GoalID + "/" + decision.Task.ID
		task := tasks[name]
		result = append(result, telegramNotice{task: decision.Task,
			key:  fmt.Sprintf("consult:%s:%d", name, decision.RunID),
			text: fmt.Sprintf("🧭 설계자 결정 T-%d | %s\n%s\n이의가 있으면 UI의 지시(tell)로 알려 주세요", task.Seq, task.Title, telegramClip(decision.Text, 1500))})
	}
	return result, nil
}

func telegramSystemNotices(ctx context.Context, s *store.Store, project string) ([]telegramNotice, error) {
	row, err := consoleEngine(ctx, project)
	if err != nil {
		return nil, err
	}
	result := []telegramNotice{}
	if notice := consoleStopNotice(row); notice != nil {
		result = append(result, telegramNotice{key: notice["key"].(string), text: notice["title"].(string) + "\n" + notice["text"].(string)})
	}
	steps, err := s.LineSteps(ctx)
	if err != nil {
		return nil, err
	}
	for _, step := range steps {
		if step.To > step.From {
			result = append(result, telegramNotice{task: step.Task, key: "structure:" + step.Key + ":" + step.Commit, text: fmt.Sprintf("📐 구조 검토 %s (T-%d)", step.Text(), step.TaskSeq)})
		}
	}
	return result, nil
}

func telegramTaskNotices(ctx context.Context, s *store.Store, task graph.Task, runs []store.Run, closed bool, maestro store.MaestroNotice) ([]telegramNotice, error) {
	if closed {
		return nil, nil
	}
	handed, err := engine.TaskHandedOver(ctx, s, task)
	if err != nil || !handed {
		return nil, err
	}
	if strings.HasPrefix(task.BlockedReason, "needs_input: ") {
		current, err := telegramQuestionCurrent(ctx, s, task, runs, maestro)
		if err != nil || !current {
			return nil, err
		}
	}
	var last int64
	for _, r := range runs {
		if r.ID > last {
			last = r.ID
		}
	}
	var escalated string
	if maestro.Action == "escalate" && maestro.RunID == last {
		escalated = maestro.Text
	}
	return []telegramNotice{telegramTaskNotice(task, runs, escalated)}, nil
}

// A question key must not be sent with text from an earlier Maestro observation.
// In particular, an unfinished run can finish with escalate under the same key.
func telegramQuestionCurrent(ctx context.Context, s *store.Store, task graph.Task, runs []store.Run, maestro store.MaestroNotice) (bool, error) {
	var latest store.Run
	for _, r := range runs {
		if r.Stage == "maestro" && r.ID > latest.ID {
			latest = r
		}
	}
	if latest.Status == "running" {
		return false, nil
	}
	notices, err := s.MaestroNotices(ctx, task.GoalID)
	if err != nil {
		return false, err
	}
	for _, n := range notices {
		if n.Task.ID == task.ID {
			return n.RunID == maestro.RunID && n.Action == maestro.Action && n.Text == maestro.Text && n.To == maestro.To && n.Limit == maestro.Limit && n.LimitSeq == maestro.LimitSeq, nil
		}
	}
	return maestro.RunID == 0 && !maestro.Limit, nil
}

func telegramTaskNotice(t graph.Task, runs []store.Run, escalated string) telegramNotice {
	name := t.GoalID + "/" + t.ID
	label := fmt.Sprintf("T-%d | %s", t.Seq, t.Title)
	n := telegramNotice{task: graph.TaskRef{GoalID: t.GoalID, ID: t.ID}, key: fmt.Sprintf("blocked:%s:%d:%s", name, t.Attempt, fmt.Sprintf("%x", sha256.Sum256([]byte(t.BlockedReason)))[:12]), text: "⛔ " + label + "\n" + t.BlockedReason}
	if strings.HasPrefix(t.BlockedReason, "needs_input: ") {
		var last int64
		for _, r := range runs {
			if r.ID > last {
				last = r.ID
			}
		}
		n.key = fmt.Sprintf("input:%s:%d", name, last)
		if escalated == "" {
			escalated = telegramClip(strings.TrimPrefix(t.BlockedReason, "needs_input: "), 3500)
		}
		n.text = "❓ " + label + "\n" + escalated + "\n이 메시지에 답장하면 답변으로 기록됩니다"
	}
	return n
}

func telegramMaestroNotices(n store.MaestroNotice, task graph.Task) []telegramNotice {
	result := []telegramNotice{}
	name := n.Task.GoalID + "/" + n.Task.ID
	switch n.Action {
	case "escalate":
		if !strings.HasPrefix(task.BlockedReason, "needs_input: ") {
			result = append(result, telegramNotice{task: n.Task, key: fmt.Sprintf("maestro:%s:%d", name, n.RunID), text: "🧭 " + name + "\n" + n.Text})
		}
	case "answer":
		result = append(result, telegramNotice{task: n.Task, key: fmt.Sprintf("decision:%s:%d", name, n.RunID), text: fmt.Sprintf("🧭 Maestro 결정 T-%d | %s", task.Seq, task.Title) + "\n" + telegramClip(n.Text, 1500) + "\n이의가 있으면 UI의 지시(tell)로 알려 주세요"})
	}
	if n.Limit {
		result = append(result, telegramNotice{task: n.Task, key: fmt.Sprintf("limit:%s:%d", name, n.LimitSeq), text: "🧭 " + name + " Maestro 한도 도달"})
	}
	return result
}

func (b *telegramBot) seed(ctx context.Context, s *store.Store, chat int64) error {
	notices, err := telegramCandidates(ctx, s, b.project)
	if err != nil {
		return err
	}
	for _, n := range notices {
		if strings.HasPrefix(n.key, "input:") || strings.HasPrefix(n.key, "request:") {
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
	notices, err := telegramCandidates(ctx, s, b.project)
	if err != nil {
		return err
	}
	assistant, err := telegramAssistantNotices(ctx, s, b.cfg.ChatID, time.Now())
	if err != nil {
		return err
	}
	notices = append(notices, assistant...)
	for _, n := range notices {
		if exists, err := s.HasTelegramMessage(ctx, n.key); err != nil || exists {
			if err != nil {
				return err
			}
			continue
		}
		text := n.text
		request := strings.HasPrefix(n.key, "request:") || strings.HasPrefix(n.key, "assistant-ask:")
		if !request {
			text = telegramClip(text, 4000)
		}
		id, err := b.send(ctx, text, strings.HasPrefix(n.key, "input:") || request)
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
