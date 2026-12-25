package conversation

import (
	"bytes"
	"cmp"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// Progress lives only for the current turn. WorkingSince excludes waits for a human answer.
type Progress struct {
	WorkingSince time.Time `json:"working_since,omitzero"`
	// Tokens are what the turn took so far: the input no cache held and the output.
	Tokens int `json:"tokens,omitzero"`
	// Activity says what the tools are at, and Kind which kind of tool they are, as in Step.
	Activity   string       `json:"activity,omitempty"`
	Kind       string       `json:"kind,omitempty"`
	Command    *Command     `json:"command,omitempty"`
	Retry      *codex.Retry `json:"retry,omitempty"`
	Thinking   *Thinking    `json:"thinking,omitempty"`
	Compacting bool         `json:"compacting,omitzero"`
}

// Thinking says the model thinks now. Title is the last heading of its summary, from a model that sends one meanwhile.
type Thinking struct {
	Title string `json:"title,omitempty"`
}

// Command is the shell command the turn waits for. N numbers its output once it runs, and Last is the last line it printed.
type Command struct {
	N    uint64 `json:"n,omitzero"`
	Line string `json:"line"`
	Last string `json:"last,omitempty"`
}

func (l *live) resumeWork() {
	if !l.pausedAt.IsZero() && !l.progress.WorkingSince.IsZero() {
		l.progress.WorkingSince = l.progress.WorkingSince.Add(time.Since(l.pausedAt))
	}
	l.pausedAt = time.Time{}
}

func (l *live) progressChanged() {
	if l.ProgressChanged != nil {
		l.ProgressChanged(l.c.ID)
	}
}

// working tells what the tools of a turn are at, none for an empty list.
func (l *live) working(calls []codex.Item) {
	var now Progress
	if len(calls) == 1 && calls[0].Name == "shell" {
		now.Command = &Command{Line: store.Line(stepTarget("shell", calls[0]), 300)}
	} else if len(calls) > 0 {
		now.Activity, now.Kind = toolActivity(l.language(), calls), stepKind(calls[0].Name)
	}
	l.mu.Lock()
	printed := l.progress.Command != nil && l.progress.Command.Last != ""
	l.progress.Activity, l.progress.Kind, l.progress.Command = now.Activity, now.Kind, now.Command
	l.mu.Unlock()
	if printed && l.CommandOutput != nil {
		l.CommandOutput(l.c.ID, "")
	}
	l.progressChanged()
}

// retrying tells of a wait before a request is sent again, or with none that it was sent.
func (l *live) retrying(wait *codex.Retry) {
	l.mu.Lock()
	changed := wait != nil || l.progress.Retry != nil
	l.progress.Retry = wait
	l.mu.Unlock()
	if changed {
		l.progressChanged()
	}
}

// Render only a short plain-text line, not terminal controls or binary data.
var terminalEscape = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\|$))|[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]`)

// lastPrinted tells the last line of a command's output.
func (l *live) lastPrinted(data []byte) {
	if bytes.IndexByte(data, 0) >= 0 {
		return
	}
	line := strings.TrimSpace(terminalEscape.ReplaceAllString(string(data), ""))
	line = line[strings.LastIndexAny(line, "\r\n")+1:]
	if line == "" || !utf8.ValidString(line) {
		return
	}
	line = store.Line(line, 140)
	l.mu.Lock()
	c := l.progress.Command
	changed := c != nil && c.Last != line
	if changed {
		c.Last = line
	}
	l.mu.Unlock()
	if changed && l.CommandOutput != nil {
		l.CommandOutput(l.c.ID, line)
	}
}

var toolActions = map[string]*lang.Text{
	"read": lang.Textf("파일 읽는 중"), "edit": lang.Textf("파일 편집 중"), "write": lang.Textf("파일 쓰는 중"), "search": lang.Textf("검색 중"),
	"shell_output": lang.Textf("명령 출력 확인 중"), "shell_stop": lang.Textf("명령 중지 중"),
	browserTool: lang.Textf("브라우저 쓰는 중"), "web_search": lang.Textf("웹 검색 중"), "web_read": lang.Textf("웹 페이지 읽는 중"), "recall": lang.Textf("대화 기록 찾는 중"), "past": lang.Textf("지난 대화 찾는 중"),
	"task_add": lang.Textf("Task 등록 중"), "task_status": lang.Textf("Task 확인 중"), "task_record": lang.Textf("Task 기록 읽는 중"),
	"schedule_add": lang.Textf("예약 만드는 중"),
	"task_run":     lang.Textf("Task 실행 중"), "task_stop": lang.Textf("Task 중지 중"), "tell": lang.Textf("Task에 말 전하는 중"),
	"ask_human": lang.Textf("답변 기다리는 중"), "plan": lang.Textf("계획 승인 기다리는 중"), "todo": lang.Textf("할 일 정리 중"), "show_visual": lang.Textf("그림 표시 중"),
	pushTool: lang.Textf("원격에 올리는 중"), fetchTool: lang.Textf("원격의 커밋 읽는 중"),
	"canvas_put": lang.Textf("캔버스에 화면 넣는 중"), "canvas_remove": lang.Textf("캔버스에서 화면 빼는 중"),
}

func toolActivity(l lang.Language, calls []codex.Item) string {
	if len(calls) > 1 {
		// Only read and search can run together.
		return l.Say("파일 읽기·검색 %d건 진행 중", len(calls))
	}
	call := calls[0]
	text := cmp.Or(toolActions[call.Name], lang.Textf("도구 실행 중")).In(l)
	switch call.Name {
	case "read", "edit", "write", "search", "web_search", "web_read":
		if target := stepTarget(stepKind(call.Name), call); target != "" {
			return store.Line(text+" · "+target, 80)
		}
	}
	return text
}
