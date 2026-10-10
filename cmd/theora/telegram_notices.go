package main

import (
	"context"
	"crypto/sha256"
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
	branch, releaseBranch, err := projectBranches(project)
	if err != nil {
		return nil, err
	}
	goals, err := s.Goals(ctx)
	if err != nil {
		return nil, err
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
			runs, err := s.Runs(ctx, graph.TaskRef{GoalID: g.ID, ID: t.ID}, nil)
			if err != nil {
				return nil, err
			}
			releases, err := telegramRunNotices(ctx, s, runs, branch, releaseBranch)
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
		result = append(result, telegramMaestroNotices(n, tasksByRef[n.Task.GoalID+"/"+n.Task.ID])...)
	}
	return result, nil
}

func telegramTaskNotices(ctx context.Context, s *store.Store, task graph.Task, runs []store.Run, closed bool) ([]telegramNotice, error) {
	if closed {
		return nil, nil
	}
	handed, err := engine.TaskHandedOver(ctx, s, task)
	if err != nil || !handed {
		return nil, err
	}
	return []telegramNotice{telegramTaskNotice(task, runs)}, nil
}

func telegramTaskNotice(t graph.Task, runs []store.Run) telegramNotice {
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
		n.text = "❓ " + label + "\n" + telegramClip(strings.TrimPrefix(t.BlockedReason, "needs_input: "), 3500) + "\n이 메시지에 답장하면 답변으로 기록됩니다"
	}
	return n
}

func telegramMaestroNotices(n store.MaestroNotice, task graph.Task) []telegramNotice {
	result := []telegramNotice{}
	name := n.Task.GoalID + "/" + n.Task.ID
	switch n.Action {
	case "escalate":
		result = append(result, telegramNotice{task: n.Task, key: fmt.Sprintf("maestro:%s:%d", name, n.RunID), text: "🧭 " + name + "\n" + n.Text})
	case "answer":
		result = append(result, telegramNotice{task: n.Task, key: fmt.Sprintf("decision:%s:%d", name, n.RunID), text: fmt.Sprintf("🧭 Maestro 결정 T-%d | %s", task.Seq, task.Title) + "\n" + telegramClip(n.Text, 1500) + "\n이의가 있으면 UI의 지시(tell)로 알려 주세요"})
	}
	if n.Limit {
		result = append(result, telegramNotice{task: n.Task, key: fmt.Sprintf("limit:%s:%d", name, n.LimitSeq), text: "🧭 " + name + " Maestro 한도 도달"})
	}
	return result
}

func telegramRunNotices(ctx context.Context, s *store.Store, runs []store.Run, branch, releaseBranch string) ([]telegramNotice, error) {
	result := []telegramNotice{}
	for _, r := range runs {
		notice, ok, err := telegramReleaseNotice(ctx, s, r, branch, releaseBranch)
		if r.Stage == "land" {
			notice, ok, err = telegramLandingNotice(ctx, s, r, branch)
		}
		if err != nil {
			return nil, err
		}
		if ok {
			result = append(result, notice)
		}
	}
	return result, nil
}

func telegramReleaseNotice(ctx context.Context, s *store.Store, run store.Run, branch, releaseBranch string) (telegramNotice, bool, error) {
	if run.Stage != "release" {
		return telegramNotice{}, false, nil
	}
	view, steps, err := releaseRunView(ctx, s, run)
	if err != nil {
		return telegramNotice{}, false, err
	}
	if run.Status == "running" {
		if !releaseListed(steps, "gate") {
			return telegramNotice{}, false, nil
		}
		return telegramNotice{key: fmt.Sprintf("release-start:%d", run.ID), text: telegramReleaseStart(branch, releaseBranch)}, true, nil
	}
	if run.Status == "interrupted" {
		return telegramNotice{}, false, nil
	}
	text := telegramReleaseSentence(run, view, releaseBranch)
	if view.URL != "" {
		text += "\n" + view.URL
	}
	return telegramNotice{key: fmt.Sprintf("release:%d", run.ID), text: text}, true, nil
}

func telegramReleaseStart(branch, releaseBranch string) string {
	return fmt.Sprintf("🚀 Release 시작 %s → %s\n진행은 콘솔 위쪽 막대와 프로젝트 화면에 보입니다", branch, releaseBranch)
}

func telegramReleaseSentence(run store.Run, view releaseView, releaseBranch string) string {
	switch {
	case run.Failure != "":
		return telegramReleaseFailure(run, view)
	case view.MergedCommit != "":
		return fmt.Sprintf("✅ %s %s에 병합 (%s)", telegramReleasePR(view.PR), releaseBranch, telegramReleaseCommit(view.MergedCommit))
	case view.FixGoal != "":
		return fmt.Sprintf("🔧 %s 리뷰 지적 — 수정 Goal %s 등록, 끝나면 다시 release", telegramReleasePR(view.PR), view.FixGoal)
	case view.FixLimit:
		return fmt.Sprintf("⛔ %s 수정 한도(3) 도달 — 사람 확인 필요", telegramReleasePR(view.PR))
	case view.HeadMoved:
		return fmt.Sprintf("↻ %s head가 바뀌어 병합하지 않음 — 다음 release가 다시 리뷰", telegramReleasePR(view.PR))
	case view.NothingToRelease:
		return "Release 보낼 변경 없음"
	default:
		return "⚠️ Release 실패 " + run.Status
	}
}

func telegramReleaseFailure(run store.Run, view releaseView) string {
	text := "⚠️ Release 실패 " + string(run.Failure)
	if view.PR > 0 {
		text += fmt.Sprintf(" PR #%d", view.PR)
	}
	return text
}

func telegramReleasePR(pr int) string {
	if pr > 0 {
		return fmt.Sprintf("Release PR #%d", pr)
	}
	return "Release"
}

func telegramReleaseCommit(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}

func releaseListed(steps []string, want string) bool {
	for _, step := range steps {
		if step == want {
			return true
		}
	}
	return false
}

func (b *telegramBot) seed(ctx context.Context, s *store.Store, chat int64) error {
	notices, err := telegramCandidates(ctx, s, b.project)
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
	notices, err := telegramCandidates(ctx, s, b.project)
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
