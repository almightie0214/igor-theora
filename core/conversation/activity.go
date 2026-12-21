package conversation

import (
	"cmp"
	"fmt"

	"github.com/almightie0214/igor-theora/core/codex"
)

func (l *live) progressChanged() {
	if l.ProgressChanged != nil {
		l.ProgressChanged(l.c.ID)
	}
}

func (l *live) setActivity(text string) {
	l.mu.Lock()
	changed := l.activity != text
	l.activity = text
	l.mu.Unlock()
	if changed {
		l.progressChanged()
	}
}

var toolActions = map[string]string{
	"read": "파일 읽는 중", "edit": "파일 편집 중", "write": "파일 쓰는 중", "search": "검색 중",
	"shell": "명령 실행 중", "shell_output": "명령 출력 확인 중", "shell_stop": "명령 중지 중",
	"web_search": "웹 검색 중", "web_read": "웹 페이지 읽는 중", "recall": "대화 기록 찾는 중",
	"task_add": "Task 등록 중", "task_status": "Task 확인 중", "task_record": "Task 기록 읽는 중",
	"task_run": "Task 실행 중", "task_stop": "Task 중지 중", "tell": "Task에 말 전하는 중",
	"ask_human": "답변 기다리는 중", "todo": "할 일 정리 중", "show_visual": "그림 표시 중",
	"canvas_put": "캔버스에 화면 넣는 중", "canvas_remove": "캔버스에서 화면 빼는 중",
}

func toolActivity(calls []codex.Item) string {
	if len(calls) == 0 {
		return ""
	}
	if len(calls) > 1 {
		// Only read and search can run together.
		return fmt.Sprintf("파일 읽기·검색 %d건 진행 중", len(calls))
	}
	call := calls[0]
	text := cmp.Or(toolActions[call.Name], "도구 실행 중")
	switch call.Name {
	case "read", "edit", "write", "search", "shell":
		if target := callTarget(call); target != "" {
			return shortLine(text+" · "+target, 80)
		}
	}
	return text
}
