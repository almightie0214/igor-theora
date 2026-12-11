package conversation

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/session"
)

const judgeDenialLimit = 3

func (l *live) reviewDecision(ctx context.Context, p Pending, d permission.Decision, mode string) (permission.Decision, error) {
	if d.Effect != "judge" && d.Effect != "read_only" {
		return d, nil
	}
	effect, reason := l.judgeAction(ctx, p, d)
	if err := ctx.Err(); err != nil {
		return d, err
	}
	if effect == "deny" {
		l.judgeDenials++
		l.judgeChanged = true
		return permission.Decision{Effect: "deny", Reason: "도구 호출 막힘: " + p.Tool + " — " + reason}, nil
	}
	now, err := l.decision(p, mode)
	if err != nil {
		return d, err
	}
	if changedBoundary(d, now) {
		return permission.Decision{Effect: "deny", Reason: boundaryChanged}, nil
	}
	if now.Effect == "ask" {
		return now, nil
	}
	d.Effect, d.Reason = effect, reason
	return d, nil
}

func (l *live) judgeAction(ctx context.Context, p Pending, d permission.Decision) (string, string) {
	action := judge.Action{Tool: p.Tool, Dir: cmp.Or(p.Dir, l.c.Repo)}
	if p.Action == "shell" {
		action.Command, action.Env = p.Target, p.Env
	}
	if p.Tool == "terminal_run" {
		action.Terminal = "command는 사람이 쓰던 셸에 입력되어 그 셸의 지금 상태(dir의 폴더, 그 셸에서 정한 변수·별칭·함수)에서 실행된다. 셸 화면의 끝 줄:\n" + p.Screen
	}
	checker := l.actionJudge(true)
	if d.Effect == "read_only" {
		if ok, reason := checker.ReadOnly(ctx, action); !ok {
			return "ask", reason
		}
		return "allow", ""
	}
	if l.judgeDenials >= judgeDenialLimit {
		return "ask", "판정 모델이 3번 연달아 거부하여 확인이 필요함"
	}
	if p.Action == "write" {
		action.Path = d.Path
		_, err := os.Stat(action.Path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "ask", "판정 실패: 대상 파일의 상태를 확인할 수 없음"
		}
		action.Exists = new(err == nil)
	}
	action.Project = l.c.Repo
	words, err := l.recentJudgeWords(ctx)
	if err != nil {
		return "ask", "판정 실패: 최근 대화를 읽을 수 없음 · " + err.Error()
	}
	action.Conversation = words
	return checker.ReviewAction(ctx, action)
}

func (l *live) recentJudgeWords(ctx context.Context) ([]judge.Word, error) {
	rows, err := l.Store.RecentConversationWords(l.c.ID)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(l.c.Dir, "transcript.jsonl")
	words := make([]judge.Word, 0, len(rows))
	for _, row := range rows {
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
