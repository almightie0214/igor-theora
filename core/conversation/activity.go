package conversation

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// Progress lives only for the current turn. WorkingSince excludes waits for a human answer.
type Progress struct {
	tool, target string
	calls        int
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

// Thinking says the model thinks now. Title is the last heading or complete line of its summary.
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
	if i := slices.IndexFunc(calls, func(t codex.Item) bool { return stepKind(t.Name) == "shell" }); i >= 0 {
		now.Command = &Command{Line: store.Line(stepTarget("shell", calls[i]), 300)}
	} else if len(calls) > 0 {
		call := calls[0]
		now.tool, now.calls, now.Kind = call.Name, len(calls), stepKind(call.Name)
		if strings.HasPrefix(now.tool, "agent_") {
			now.tool = strings.TrimPrefix(now.tool, "agent_")
			if now.Kind == "edit" && now.tool != "write" {
				now.tool = "edit"
			}
		}
		if len(calls) == 1 || !fileQueries(calls) {
			now.calls = 1
			switch now.tool {
			case "read", "edit", "write", "search", "web_search", "web_read", "fetch", "mcp", delegateTool:
				now.target = stepTarget(now.Kind, call)
			}
		}
	}
	l.mu.Lock()
	printed := l.progress.Command != nil && l.progress.Command.Last != ""
	l.progress.tool, l.progress.calls, l.progress.target = now.tool, now.calls, now.target
	l.progress.Kind, l.progress.Command = now.Kind, now.Command
	l.mu.Unlock()
	if printed && l.CommandOutput != nil {
		l.CommandOutput(l.c.ID, "")
	}
	l.progressChanged()
}

func fileQueries(calls []codex.Item) bool {
	for _, call := range calls {
		if kind := stepKind(call.Name); kind != "read" && kind != "search" {
			return false
		}
	}
	return true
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

// lastPrinted tells the last line of the output of command n while the turn waits for it.
func (l *live) lastPrinted(n uint64, data []byte) {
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
	changed := c != nil && c.N == n && c.Last != line
	if changed {
		c.Last = line
	}
	l.mu.Unlock()
	if changed && l.CommandOutput != nil {
		l.CommandOutput(l.c.ID, line)
	}
}

func (p Progress) activity() string {
	if p.calls == 0 {
		return ""
	}
	if p.calls > 1 {
		return lang.Say("파일 읽기·검색 %d건 진행 중", p.calls)
	}
	action := toolActions[p.tool]
	if action == nil {
		return lang.Say("도구 실행 중")
	}
	text := action()
	if p.target != "" {
		return store.Line(text+" · "+p.target, 80)
	}
	return text
}

var toolActions = map[string]func() string{
	"mcp":           func() string { return lang.Say("도구 실행 중") },
	"fetch":         func() string { return lang.Say("웹 페이지 읽는 중") },
	"read":          func() string { return lang.Say("파일 읽는 중") },
	"edit":          func() string { return lang.Say("파일 편집 중") },
	"write":         func() string { return lang.Say("파일 쓰는 중") },
	"search":        func() string { return lang.Say("검색 중") },
	"shell_output":  func() string { return lang.Say("명령 출력 확인 중") },
	"shell_stop":    func() string { return lang.Say("명령 중지 중") },
	browserTool:     func() string { return lang.Say("브라우저 쓰는 중") },
	computerTool:    func() string { return lang.Say("PC의 앱 쓰는 중") },
	"web_search":    func() string { return lang.Say("웹 검색 중") },
	"web_read":      func() string { return lang.Say("웹 페이지 읽는 중") },
	delegateTool:    func() string { return lang.Say("작업 모델이 일하는 중") },
	"recall":        func() string { return lang.Say("대화 기록 찾는 중") },
	"past":          func() string { return lang.Say("지난 대화 찾는 중") },
	"task_add":      func() string { return lang.Say("Task 등록 중") },
	"task_status":   func() string { return lang.Say("Task 확인 중") },
	"task_record":   func() string { return lang.Say("Task 기록 읽는 중") },
	"schedule_add":  func() string { return lang.Say("예약 만드는 중") },
	"task_run":      func() string { return lang.Say("Task 실행 중") },
	"task_stop":     func() string { return lang.Say("Task 중지 중") },
	"tell":          func() string { return lang.Say("Task에 말 전하는 중") },
	"ask_human":     func() string { return lang.Say("답변 기다리는 중") },
	"plan":          func() string { return lang.Say("계획 승인 기다리는 중") },
	"todo":          func() string { return lang.Say("할 일 정리 중") },
	"show_visual":   func() string { return lang.Say("그림 표시 중") },
	pushTool:        func() string { return lang.Say("원격에 올리는 중") },
	fetchTool:       func() string { return lang.Say("원격의 커밋 읽는 중") },
	"canvas_put":    func() string { return lang.Say("캔버스에 화면 넣는 중") },
	"canvas_remove": func() string { return lang.Say("캔버스에서 화면 빼는 중") },
}
