package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// delegateRecordTool reads the harness records of work handed to the work model in this conversation.
const delegateRecordTool = "delegate_record"

const (
	recordTextLimit  = 4000
	recordPatchLimit = 4000
	recordListLimit  = 60
)

// delegateRecordTool lets the conversation model read tool executions of its own handed-over work.
func (l *live) delegateRecordTool() session.HarnessTool {
	description := lang.Say("이 대화에서 작업 모델에 맡긴 일의 하네스 실행 기록을 읽는다. 작업 모델은 점검·사람의 말·중단으로 제어권이 대화 모델에 돌아온 동안에만 멈춰 있으므로, 실행 중에는 부를 수 없고 제어권이 온 뒤에 그때까지의 기록을 읽는다. work는 맡긴 일 번호다. step 없이 부르면 그 일의 도구 실행 목록(번호, 도구, 대상, 상태, 종료 코드, 읽기 위치, 바뀐 줄)을 최근 것부터 보여 준다. step에 목록의 번호를 주면 그 실행 하나의 입력, 출력, diff를 제한된 크기로 보여 준다. 다른 대화나 대화 모델의 기록, 도구가 아닌 기록은 보이지 않는다. 잘린 내용에는 표시가 붙는다.")
	properties := map[string]any{"work": map[string]any{"type": "integer", "minimum": 1}, "step": map[string]any{"type": "integer", "minimum": 1}}
	return showing(delegateRecordTool, description, properties, []string{"work"}, func(ctx context.Context, raw json.RawMessage) (session.ToolResult, error) {
		var a struct {
			Work int   `json:"work"`
			Step int64 `json:"step"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return session.ToolResult{}, err
		}
		if a.Work < 1 {
			return session.ToolResult{}, lang.Errorf("작업 번호가 필요함")
		}
		if a.Step == 0 {
			out, err := l.delegateRecordList(a.Work)
			return session.ToolResult{Text: out}, err
		}
		out, err := l.delegateRecordStep(ctx, a.Work, a.Step)
		return session.ToolResult{Text: out}, err
	})
}

// delegateRecords lists the tool steps of one work number in this conversation, newest first.
func (l *live) delegateRecords(work int) ([]store.Event, error) {
	rows, err := l.Store.ConversationToolSteps(l.c.ID, work, recordListLimit)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 || l.handovers[work] != nil {
		return rows, nil
	}
	if _, statErr := os.Stat(workPath(l.c.Dir, work)); statErr == nil {
		return rows, nil
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return nil, statErr
	}
	return nil, lang.Errorf("이 대화에 작업 %d의 기록이 없음", work)
}

func (l *live) delegateRecordList(work int) (string, error) {
	rows, err := l.delegateRecords(work)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return lang.Say("작업 %d의 도구 실행 기록이 아직 없다.", work), nil
	}
	lines := []string{lang.Say("작업 %d의 하네스 도구 실행 기록 · 최근 %d개", work, len(rows))}
	for _, row := range rows {
		var step Step
		if err := json.Unmarshal(row.Data, &step); err != nil {
			return "", err
		}
		line := fmt.Sprintf("#%d %s %s", row.ID, step.Name, store.Line(step.Target, 120))
		line += " — " + stepOutcome(step)
		if step.Change != nil {
			line += " " + lang.Say("+%d -%d줄", step.Change.Added, step.Change.Deleted)
		}
		if step.First > 0 || step.Last > 0 {
			line += " " + lang.Say("줄 %d~%d", step.First, step.Last)
		}
		if step.Found != nil {
			line += " " + lang.Say("찾은 줄 %d", *step.Found)
			if step.More {
				line += "+"
			}
		}
		lines = append(lines, line)
	}
	lines = append(lines, lang.Say("한 실행의 입력·출력·diff를 보려면 delegate_record에 work=%d와 step=번호를 준다.", work))
	return strings.Join(lines, "\n"), nil
}

func stepOutcome(step Step) string {
	switch {
	case step.Exit != nil:
		if *step.Exit == 0 {
			return lang.Say("성공 · 종료 코드 0")
		}
		return lang.Say("실패 · 종료 코드 %d", *step.Exit)
	case step.Job != 0:
		return lang.Say("뒤에서 실행 중 · 작업 %d", step.Job)
	case step.Status == "blocked":
		return lang.Say("실행 전 차단됨")
	case step.Status == "failed":
		return lang.Say("실패")
	case step.Status == "stopped":
		return lang.Say("중단됨")
	case step.Status == "taken":
		return lang.Say("사람이 이어받음")
	case step.Status == "running":
		return lang.Say("실행 중")
	}
	return lang.Say("성공")
}

func (l *live) delegateRecordStep(ctx context.Context, work int, event int64) (string, error) {
	path, step, err := l.Engine.step(l.c.ID, event)
	if err != nil || step.Work != work || step.Name == delegateTool || step.Kind == "think" {
		return "", lang.Errorf("이 대화의 작업 %d에 속한 도구 실행 기록이 아님", work)
	}
	call, err := session.ReadItemAt(ctx, path, step.Call)
	if err != nil {
		return "", err
	}
	out, change, err := session.ReadOutputAt(ctx, path, step.Output)
	if err != nil {
		return "", err
	}
	detail := detailOf(call, out, change)
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s %s\n%s\n", lang.Say("작업 %d 도구 실행 %d", work, event), step.Name, store.Line(step.Target, 160), stepOutcome(step))
	if detail.Input != nil {
		input, cut := limitedText(string(detail.Input), recordTextLimit)
		if cut {
			b.WriteString(lang.Say("입력(잘림):") + "\n" + input + "\n")
		} else {
			b.WriteString(lang.Say("입력:") + "\n" + input + "\n")
		}
	}
	output, cut := limitedText(detail.Output, recordTextLimit)
	if cut {
		b.WriteString(lang.Say("출력(잘림):") + "\n" + output + "\n")
	} else {
		b.WriteString(lang.Say("출력:") + "\n" + output + "\n")
	}
	if detail.Patch != "" {
		patch, cut := limitedText(detail.Patch, recordPatchLimit)
		if cut || detail.Truncated {
			b.WriteString(lang.Say("변경 diff(잘림):") + "\n" + patch + "\n")
		} else {
			b.WriteString(lang.Say("변경 diff:") + "\n" + patch + "\n")
		}
	} else if step.Change != nil {
		b.WriteString(lang.Say("바뀐 줄: +%d -%d (diff 없음)", step.Change.Added, step.Change.Deleted) + "\n")
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func limitedText(text string, limit int) (string, bool) {
	if len(text) <= limit {
		return text, false
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "\n" + lang.Say("… (앞 %d바이트만 표시, 줄임)", cut), true
}
