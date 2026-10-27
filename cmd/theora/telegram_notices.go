package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type telegramNotice struct {
	key, text, formatted string
	project              string
	task                 graph.TaskRef
	told                 bool
}

func telegramNoticeSources(project string) []consoleProjectSource {
	registry, _ := projectRegistryRead() // A broken registry must not hide the startup project.
	entries := append([]projectEntry{{Path: project, Prefix: "G"}}, registry.Projects...)
	var sources []consoleProjectSource
	seen := map[string]int{}
	for _, entry := range entries {
		path, _ := consoleProjectPath(entry.Path)
		key := noticeProjectKey(path)
		source := consoleProjectSource{Path: path, Name: entry.Name, Prefix: entry.Prefix}
		if index, ok := seen[key]; ok {
			sources[index] = source
		} else {
			seen[key] = len(sources)
			sources = append(sources, source)
		}
	}
	return sources
}

func telegramNoticeSource(project string) consoleProjectSource {
	return telegramNoticeSources(project)[0]
}

func telegramClip(text string, limit int) string {
	if r := []rune(text); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return text
}

func telegramCandidates(ctx context.Context, s *store.Store, project string) ([]telegramNotice, error) {
	notices, err := telegramProjectCandidates(ctx, s, telegramNoticeSource(project), 0, time.Now())
	if err != nil {
		return nil, err
	}
	system, err := telegramSystemNotices(ctx, s, project)
	return append(notices, system...), err
}

func telegramProjectCandidates(ctx context.Context, s *store.Store, source consoleProjectSource, chat int64, now time.Time) ([]telegramNotice, error) {
	code := lang.Current()
	goals, err := s.Goals(ctx)
	if err != nil {
		return nil, err
	}
	notices, err := s.HumanMaestroNotices(ctx, "")
	if err != nil {
		return nil, err
	}
	requests, err := runRequestsByTask(ctx, s)
	if err != nil {
		return nil, err
	}
	maestro := map[string]store.MaestroNotice{}
	for _, n := range notices {
		maestro[n.Task.GoalID+"/"+n.Task.ID] = n
	}
	numbers := goalNumberSet{prefix: source.Prefix}
	result := []telegramNotice{}
	var analyses []telegramNotice
	tasksByRef := map[string]graph.Task{}
	closed := map[string]bool{}
	for _, g := range goals {
		tasks, err := s.Tasks(ctx, g.ID)
		if err != nil {
			return nil, err
		}
		closed[g.ID] = graph.GoalStatus(tasks) == "closed"
		if graph.GoalStatus(tasks) == "done" {
			result = append(result, telegramNotice{key: "goal:" + g.ID, text: fmt.Sprintf(lang.Text(code, "✅ %s | %s 완료 (%d Tasks)"), numbers.Label(g.Seq), g.Title, len(tasks))})
		}
		for _, t := range tasks {
			if source.Name != "" {
				t.Title += " · " + source.Name
			}
			tasksByRef[g.ID+"/"+t.ID] = t
			taskNotices, err := telegramTaskCandidates(ctx, s, numbers, t, closed[g.ID], maestro[g.ID+"/"+t.ID], requests[g.ID+"/"+t.ID])
			if err != nil {
				return nil, err
			}
			result = append(result, taskNotices...)
			analysis, err := telegramHandoverNotice(ctx, s, t, closed[g.ID], source.Path)
			if err != nil {
				return nil, err
			}
			analyses = append(analyses, analysis...)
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
	result = append(result, analyses...)
	assistant, err := telegramAssistantNotices(ctx, s, source.Path, chat, now)
	return append(result, assistant...), err
}

func telegramTaskCandidates(ctx context.Context, s *store.Store, numbers goalNumberSet, task graph.Task, closed bool, maestro store.MaestroNotice, requests []store.RunRequest) ([]telegramNotice, error) {
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, nil)
	if err != nil {
		return nil, err
	}
	issues, err := issueCloseNotices(ctx, s, numbers, task, runs)
	if err != nil {
		return nil, err
	}
	notices, err := telegramTaskNotices(ctx, s, task, runs, closed, maestro)
	if err != nil {
		return nil, err
	}
	return append(append(issues, notices...), telegramRunRequests(task, closed, requests)...), nil
}

const telegramRunInstructions = "이 메시지에 '승인' 또는 '거부'로 답장하세요"
const telegramRunConsole = "🔧 argv가 길어 콘솔에서 승인하세요"

func telegramRunRequests(task graph.Task, closed bool, requests []store.RunRequest) []telegramNotice {
	code := lang.Current()
	if closed {
		return nil
	}
	ref := graph.TaskRef{GoalID: task.GoalID, ID: task.ID}
	var result []telegramNotice
	for _, request := range requests {
		argv, _ := json.Marshal(request.Argv)
		text := fmt.Sprintf("🔧 T-%d | %s\n%s\n%s\n%s", task.Seq, task.Title, argv, request.Reason, lang.Text(code, telegramRunInstructions))
		if len([]rune(text)) > 4000 {
			text = lang.Text(code, telegramRunConsole)
		}
		result = append(result, telegramNotice{task: ref, key: fmt.Sprintf("request:%s/%s:%d", ref.GoalID, ref.ID, request.Seq), text: text})
	}
	return result
}

func telegramCurrentMaestro(ctx context.Context, s *store.Store, n store.MaestroNotice, task graph.Task) ([]telegramNotice, error) {
	opened, err := telegramHandoverOpened(ctx, s, task)
	if err != nil {
		return nil, err
	}
	if opened {
		n.Action = ""
	}
	if n.Action == "escalate" {
		if task.Status == graph.Blocked {
			handed, err := engine.TaskHandedOver(ctx, s, task)
			if err != nil || !handed {
				return nil, err
			}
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

func telegramSystemNotices(ctx context.Context, s *store.Store, project string) ([]telegramNotice, error) {
	row, err := consoleEngine(ctx, project)
	if err != nil {
		return nil, err
	}
	result := []telegramNotice{}
	if notice := consoleRestartNotice(row); notice != nil {
		result = append(result, telegramNotice{key: notice["key"].(string), text: notice["title"].(string) + "\n" + notice["text"].(string)})
	}
	if at, _ := row["restart_steady"].(string); at != "" {
		result = append(result, telegramNotice{key: "restart-steady:" + at, text: lang.Text(lang.Current(), "엔진이 다시 정상으로 돕니다")})
	}
	if notice := consoleStopNotice(row); notice != nil {
		result = append(result, telegramNotice{key: notice["key"].(string), text: notice["title"].(string) + "\n" + notice["text"].(string)})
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
	opened, err := telegramHandoverOpened(ctx, s, task)
	if err != nil || opened {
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

func telegramHandoverOpened(ctx context.Context, s *store.Store, task graph.Task) (bool, error) {
	run, err := engine.TaskHandover(ctx, s, task)
	if err != nil || run == 0 {
		return false, err
	}
	return s.HasTelegramMessage(ctx, fmt.Sprintf("handover:%s/%s:%d", task.GoalID, task.ID, run))
}

// A question key must not go out with an earlier Maestro observation: an unfinished run can escalate under the same key.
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
	notices, err := s.HumanMaestroNotices(ctx, task.GoalID)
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
		n.text = "❓ " + label + "\n" + escalated + lang.Text(lang.Current(), "\n이 메시지에 답장하면 답변으로 기록됩니다")
	}
	return n
}

func telegramMaestroNotices(n store.MaestroNotice, task graph.Task) []telegramNotice {
	result := []telegramNotice{}
	name := n.Task.GoalID + "/" + n.Task.ID
	if n.Action == "escalate" && !strings.HasPrefix(task.BlockedReason, "needs_input: ") {
		result = append(result, telegramNotice{task: n.Task, key: fmt.Sprintf("maestro:%s:%d", name, n.RunID), text: fmt.Sprintf("🧭 T-%d | %s\n%s", task.Seq, task.Title, n.Text)})
	}
	if n.Limit {
		result = append(result, telegramNotice{task: n.Task, key: fmt.Sprintf("limit:%s:%d", name, n.LimitSeq), text: fmt.Sprintf("🧭 T-%d | %s", task.Seq, task.Title) + lang.Text(lang.Current(), " Maestro 한도 도달")})
	}
	return result
}

func (b *telegramBot) seed(ctx context.Context, s *store.Store, chat int64) error {
	registry, err := projectRegistryRead()
	if err != nil {
		return err
	}
	notices, err := telegramCandidates(ctx, s, b.project)
	if err != nil {
		return err
	}
	if err := telegramSeed(ctx, s, notices, chat); err != nil {
		return err
	}
	for _, entry := range registry.Projects {
		if sameProjectPath(b.project, entry.Path) {
			continue
		}
		target, err := consoleTargetOpen(b.project, consoleProjectSource{Path: entry.Path})
		if err != nil {
			return err
		}
		err = telegramSeedProject(ctx, target.Store, entry.Path, chat)
		if err = errors.Join(err, target.Store.Close()); err != nil {
			return err
		}
	}
	return nil
}

func telegramSeedProject(ctx context.Context, s *store.Store, project string, chat int64) error {
	// Event keys outlive a connection: seed outputs from every Telegram input chat.
	notices, err := telegramProjectCandidates(ctx, s, telegramNoticeSource(project), 0, time.Now())
	if err != nil {
		return err
	}
	return telegramSeed(ctx, s, notices, chat)
}

func telegramSeed(ctx context.Context, s *store.Store, notices []telegramNotice, chat int64) error {
	for _, n := range notices {
		if strings.HasPrefix(n.key, "input:") || strings.HasPrefix(n.key, "request:") || strings.HasPrefix(n.key, "assistant-ask:") {
			continue
		}
		if err := s.SaveTelegramMessage(ctx, store.TelegramMessage{Key: n.key, ChatID: chat, Task: n.task, SentAt: time.Now()}); err != nil {
			return err
		}
	}
	return nil
}

func (b *telegramBot) sendNotice(ctx context.Context, s *store.Store, n telegramNotice, cfg telegramConfig, session context.Context) (bool, error) {
	exists, err := s.HasTelegramMessage(ctx, n.key)
	if err != nil || exists {
		return true, err
	}
	text := n.text
	request := strings.HasPrefix(n.key, "request:") || strings.HasPrefix(n.key, "assistant-ask:")
	if !request {
		text = telegramClip(text, 4000)
	}
	send := telegramSend{text: text, formatted: n.formatted, force: strings.HasPrefix(n.key, "input:") || request, record: func(ctx context.Context, id int64) error {
		return s.SaveTelegramMessage(ctx, store.TelegramMessage{Key: n.key, ChatID: cfg.ChatID, MessageID: id, Task: n.task, SentAt: time.Now()})
	}}
	if strings.HasPrefix(n.key, "handover-sent:") || strings.HasPrefix(n.key, "handover-paused:") {
		send.current = func(ctx context.Context) (bool, error) { return telegramHandoverCurrent(ctx, s, n) }
	}
	return b.sendOrdered(ctx, session, cfg, send)
}

func (b *telegramBot) notifyProject(ctx context.Context, s *store.Store, source consoleProjectSource) (bool, error) {
	cfg, session, ok := b.sendSession()
	if !ok {
		return cfg.ChatID == 0, nil
	}
	notices, err := telegramProjectCandidates(ctx, s, source, cfg.ChatID, time.Now())
	if err != nil {
		return false, err
	}
	for _, n := range notices {
		if more, err := b.sendNotice(ctx, s, n, cfg, session); err != nil || !more {
			return false, err
		}
	}
	return true, nil
}

func (b *telegramBot) notifyHome(ctx context.Context, s *store.Store) (bool, error) {
	cfg, session, ok := b.sendSession()
	if !ok {
		return true, nil
	}
	if more, err := b.sendBriefings(ctx, s, time.Now(), cfg, session); err != nil || !more {
		return false, err
	}
	notices, err := telegramSystemNotices(ctx, s, b.project)
	if err != nil {
		return false, err
	}
	for _, n := range notices {
		if more, err := b.sendNotice(ctx, s, n, cfg, session); err != nil || !more {
			return false, err
		}
	}
	return true, nil
}
