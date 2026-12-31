package conversation

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/session"
)

const judgeDenialLimit = 3

func (l *live) reviewDecision(ctx context.Context, p Pending, d permission.Decision, mode string) (permission.Decision, error) {
	if d.Effect != "judge" {
		return d, nil
	}
	r := l.review(fingerprint(p.Tool, d.Path, sameArguments(json.RawMessage(p.arguments))), func() judge.Ruling { return l.judgeAction(ctx, p, d) })
	if err := ctx.Err(); err != nil {
		return d, err
	}
	if r.Effect == "deny" {
		l.judgeDenials++
		l.judgeChanged = true
		return permission.Decision{Effect: "deny", Reason: lang.Errorf("도구 호출 막힘: %s — %w", p.Tool, r.Reason)}, nil
	}
	now, err := l.decision(p, mode)
	if err != nil {
		return d, err
	}
	if changedBoundary(d, now) {
		return permission.Decision{Effect: "deny", Reason: errBoundaryChanged}, nil
	}
	if now.Effect == "ask" {
		return now, nil
	}
	d.Effect, d.Reason = r.Effect, r.Reason
	return d, nil
}

func (l *live) judgeAction(ctx context.Context, p Pending, d permission.Decision) judge.Ruling {
	action := judge.Action{Tool: p.Tool, Dir: cmp.Or(p.Dir, l.c.Folder)}
	if p.Action == "shell" {
		action.Command, action.Stdin, action.Env, action.Scope = p.Target, p.Stdin, p.Env, p.Scope
		if p.agent.ID != "" {
			action.Arguments = json.RawMessage(p.arguments)
		}
	}
	checker := l.actionJudge(true)
	if d.Effect == "read_only" {
		return checker.ReadOnly(ctx, action)
	}
	if l.judgeDenials >= judgeDenialLimit {
		return judge.Ruling{Effect: "ask", Reason: lang.Errorf("판정 모델이 %d번 연달아 거부하여 확인이 필요함", judgeDenialLimit)}
	}
	if p.Action == "write" {
		action.Path, action.Arguments = d.Path, json.RawMessage(p.arguments)
		_, err := os.Stat(action.Path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return judge.Ruling{Effect: "ask", Reason: lang.Errorf("판정 실패: 대상 파일의 상태를 확인할 수 없음")}
		}
		action.Exists = new(err == nil)
	}
	action.Project = l.c.Project
	words, err := l.recentJudgeWords(ctx)
	if err != nil {
		return judge.Ruling{Effect: "ask", Reason: lang.Errorf("판정 실패: 최근 대화를 읽을 수 없음 · %w", err)}
	}
	action.Conversation = words
	return l.reviewKept(ctx, checker, p, action)
}

// reviewKept has the judge look at a call, and where it may lose something outside the project keeps that first: the turn
// has no backup of it. A command is looked at again once what it names is kept.
func (l *live) reviewKept(ctx context.Context, checker judge.Checker, p Pending, action judge.Action) judge.Ruling {
	k := &keeping{}
	var failed error
	if action.Exists != nil && *action.Exists {
		if action.Recoverable = l.recoverable(ctx, action.Path); !action.Recoverable {
			failed = l.keepFile(k, action.Path)
			action.Recoverable = failed == nil
		}
	}
	r := checker.ReviewAction(ctx, action)
	if r.LossAlone && p.Action == "shell" {
		if failed = l.keepNamed(ctx, k, p); len(k.repositories)+len(k.files) > 0 {
			action.Repositories, action.Copies = k.repositories, k.files
			r = checker.ReviewAction(ctx, action)
		}
	}
	if r.Effect == "deny" {
		if failed = errors.Join(failed, l.dropKept(ctx, k)); failed != nil {
			r.Reason = lang.Errorf("%w · 실행 전 백업 실패: %w", r.Reason, failed)
		}
		return r
	}
	if err := l.tellKept(k); err != nil {
		return judge.Ruling{Effect: "deny", Reason: errors.Join(err, l.dropKept(ctx, k))}
	}
	return r
}

func (l *live) recentJudgeWords(ctx context.Context) ([]judge.Word, error) {
	rows, err := l.Store.RecentConversationWords(l.c.ID)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(l.c.Dir, "transcript.jsonl")
	words := make([]judge.Word, 0, len(rows))
	for _, row := range rows {
		if row.Role == "answer" {
			if len(row.Card) == 0 {
				continue
			}
			choices, err := choicesOf(row.Card, row.Data)
			if err != nil {
				return nil, err
			}
			for _, choice := range choices {
				words = append(words, judge.Word{Role: "human", Choice: choice})
			}
			continue
		}
		var data struct {
			Offset int64
			Seq    int
		}
		if err := json.Unmarshal(row.Data, &data); err != nil {
			return nil, err
		}
		var body string
		if row.Role == "human" {
			word, err := l.Store.HumanWord(l.c.ID, data.Seq)
			if err != nil {
				return nil, err
			}
			body = word.Body
		} else {
			item, err := session.ReadItemAt(ctx, path, data.Offset)
			if err != nil {
				return nil, err
			}
			body = item.Text
		}
		const wordLimit = 1000
		count := 0
		for i := range body {
			if count == wordLimit {
				body = body[:i] + "…"
				break
			}
			count++
		}
		words = append(words, judge.Word{Role: row.Role, Text: body})
	}
	return words, nil
}
