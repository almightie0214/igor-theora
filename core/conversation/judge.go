package conversation

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// recordRuling keeps the decision for the work log. A denial is final for this attempt.
func (l *live) recordRuling(p Pending, r judge.Ruling) {
	if r.Effect == "deny" && r.Scores == nil {
		r.Scores = map[string]float64{}
	}
	l.step.ruled(r)
	if r.Effect == "deny" && !l.alone() {
		l.step.Scope = p.Scope
		l.step.describeBlocked(p)
	}
}

func (l *live) reviewDecision(ctx context.Context, p Pending, d permission.Decision, mode string) (permission.Decision, error) {
	if d.Effect != "judge" {
		return d, nil
	}
	r := l.judgeAction(ctx, p, d)
	l.recordRuling(p, r)
	if err := ctx.Err(); err != nil {
		return d, err
	}
	if r.Effect == "deny" {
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
	action.Home, action.Recoverable = l.Home, p.Action == "write" && !p.at.none()
	if p.Action == "shell" {
		action.Repositories, action.Copies, action.Unkept = p.at.repositories, p.at.files, !p.whole
	}
	if p.Action == "write" {
		action.Path, action.Arguments = d.Path, json.RawMessage(p.arguments)
		_, err := os.Stat(action.Path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return judge.Ruling{Effect: "ask", Reason: lang.Errorf("허락 판단 실패: 대상 파일의 상태를 확인할 수 없음")}
		}
		action.Exists = new(err == nil)
	}
	action.Project = l.c.Project
	words, err := l.recentJudgeWords(ctx, true)
	if err != nil {
		return judge.Ruling{Effect: "ask", Reason: lang.Errorf("허락 판단 실패: 최근 대화를 읽을 수 없음 · %w", err)}
	}
	action.Conversation = p.withDecline(words)
	action.Attempts, err = l.attempts()
	if err != nil {
		return judge.Ruling{Effect: "ask", Reason: lang.Errorf("허락 판단 실패: 최근 대화를 읽을 수 없음 · %w", err)}
	}
	return checker.ReviewAction(ctx, action)
}

// keepFirst keeps what an allowed call may change, and asks the person where that fails: nothing would bring it back.
func (l *live) keepFirst(ctx context.Context, p Pending) (string, error) {
	failed := l.keep(ctx, p)
	if failed == nil || ctx.Err() != nil {
		return "", ctx.Err()
	}
	p.Kind, p.ID, p.Judge, p.why = "permission", rand.Text(), nil, lang.Errorf("실행 전 백업 실패: %w", failed)
	p.fixed, p.unkept = true, true
	out, err := l.ask(ctx, &p)
	if errors.Is(err, errWords) || errors.Is(err, errAlone) {
		return "error: " + err.Error(), nil
	}
	return out, err
}

// locate tells where the file is that a tool writes, and that it is to be kept before when it lies outside the folder of the
// conversation.
func (l *live) locate(p *Pending, d permission.Decision) {
	if p.Action != "write" {
		return
	}
	p.place, p.beyond = filepath.Join(onDisk(filepath.Dir(d.Path)), filepath.Base(d.Path)), d.Outside
	if entry, err := turnFilePath(l.c.Folder, p.Target); err == nil {
		p.place = entry // A link is replaced itself.
	}
	if p.beyond && keepable(p.place) {
		p.at = places{files: []string{p.place}}
	}
}

func (l *live) recentJudgeWords(ctx context.Context, replies bool) ([]judge.Word, error) {
	rows, err := l.Store.RecentConversationWords(l.c.ID, l.humanTurn(), replies)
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
				words = append(words, judge.Word{Role: "human", ThisTurn: row.ThisTurn, Choice: choice})
			}
			continue
		}
		const wordLimit = 1000
		body := row.Body
		if row.Role == "assistant" {
			var data struct{ Offset int64 }
			if err := json.Unmarshal(row.Data, &data); err != nil {
				return nil, err
			}
			item, err := session.ReadItemAt(ctx, path, data.Offset)
			if err != nil {
				return nil, err
			}
			body = store.Cut(store.HideKeys(item.Text), wordLimit)
		} else if !row.ThisTurn && utf8.RuneCountInString(body) > wordLimit {
			// Never revive an instruction across a missing correction.
			words = nil
			continue
		} else {
			body = store.HideKeys(body)
		}
		if body != "" {
			words = append(words, judge.Word{Role: row.Role, ThisTurn: row.ThisTurn, Text: body})
		}
	}
	return words, nil
}
