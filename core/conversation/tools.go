package conversation

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

type taskArgs struct {
	taskloop.Task
	Words []int `json:"human_words"`
}

func parseTask(raw json.RawMessage) (taskArgs, error) {
	var a taskArgs
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	err := d.Decode(&a)
	return a, err
}

type toolArgs struct {
	ID, Reason, Text, Pattern, Path, Glob string
	Items                                 []store.Todo
}
type toolFunc func(context.Context, toolArgs) (string, error)

func harness(name, description string, properties map[string]any, required []string, run func(context.Context, json.RawMessage) (string, error)) session.HarnessTool {
	spec, _ := json.Marshal(map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false})
	return session.HarnessTool{ToolSpec: codex.ToolSpec{Name: name, Description: description, Parameters: spec}, Run: func(ctx context.Context, raw json.RawMessage) (session.ToolResult, error) {
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return session.ToolResult{Text: "error: 인자는 JSON 객체여야 함"}, nil
		}
		for key := range fields {
			if _, ok := properties[key]; !ok {
				return session.ToolResult{Text: "error: 알 수 없는 인자 " + key}, nil
			}
		}
		for _, key := range required {
			v := fields[key]
			if len(v) == 0 || bytes.Equal(v, []byte("null")) {
				return session.ToolResult{Text: "error: 필요한 인자 " + key}, nil
			}
		}
		if err := ctx.Err(); err != nil {
			return session.ToolResult{}, err
		}
		text, err := run(ctx, raw)
		if err != nil {
			return session.ToolResult{Text: "error: " + err.Error()}, nil
		}
		return session.ToolResult{Text: text}, nil
	}}
}
func array(items any) map[string]any { return map[string]any{"type": "array", "items": items} }
func object(props map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}
func (l *live) tools() []session.HarnessTool {
	str := map[string]string{"type": "string"}
	withID := map[string]any{"id": str}
	criterion := object(map[string]any{"text": str, "verify": map[string]any{"type": "string", "enum": []string{"auto", "review"}}}, "text", "verify")
	props := map[string]any{"title": map[string]any{"type": "string", "maxLength": 80, "description": "한 줄 제목"}, "outcome": str, "base": str, "criteria": array(criterion), "human_words": array(map[string]string{"type": "integer"})}
	props["repo"] = map[string]string{"type": "string", "description": "Task를 등록할 프로젝트의 폴더. 생략하면 대화의 시작 폴더다. 그 폴더가 속한 git 저장소에 등록한다. 상대 경로는 시작 폴더 기준이다."}
	for _, k := range []string{"out_of_scope", "constraints", "deny_read", "design"} {
		props[k] = array(str)
	}
	props["exclude"] = map[string]any{"type": "array", "items": str, "description": "작업 폴더 맨 위부터의 경로. `.gitignore`가 무시하는 경로는 이미 빠지므로 적지 않는다."}
	ts := []session.HarnessTool{l.questionTool(), harness("task_add", "확인한 명세와 사람 원문으로 Task를 등록하고 실행한다.\nGit 저장소가 아니면 base는 만들 브랜치 이름(보통 main)이다.", props, []string{"title", "outcome", "base", "criteria", "out_of_scope"}, l.addTask)}
	todo := object(map[string]any{"body": str, "status": map[string]any{"type": "string", "enum": []string{"todo", "doing", "done"}}, "source_seq": map[string]string{"type": "integer"}}, "body", "status")
	for _, t := range []struct {
		name, description string
		props             map[string]any
		required          []string
		run               toolFunc
	}{
		{"search", "파일에서 정규식을 검색한다.", map[string]any{"pattern": str, "path": str, "glob": str}, []string{"pattern"}, l.searchFiles},
		{"todo", "할 일 목록 전체를 바꾼다.", map[string]any{"items": array(todo)}, []string{"items"}, l.todo},
		{"task_status", "Task 진행 상태를 본다.", withID, []string{}, func(ctx context.Context, a toolArgs) (string, error) { return l.TaskStatus(ctx, a.ID) }},
		{"task_record", "Task 결정, 판정, 조각, 사람 원문과 전달 기록을 읽는다.", withID, []string{"id"}, l.taskRecord},
		{"tell", "Task 조율자에게 말을 보낸다.", map[string]any{"id": str, "text": str}, []string{"id", "text"}, l.tell},
		{"task_stop", "실행 중인 Task를 멈춘다.", map[string]any{"id": str, "reason": map[string]string{"type": "string", "description": "왜 멈추는지 사람 말 그대로 적는다."}}, []string{"id", "reason"}, func(_ context.Context, a toolArgs) (string, error) {
			if strings.TrimSpace(a.Reason) == "" {
				return "", errors.New("멈추는 이유를 적어 주세요.")
			}
			return "멈춤 신호를 보냄", l.StopTask(a.ID, a.Reason)
		}},
		{"task_run", "멈춘 Task를 다시 실행한다.", withID, []string{"id"}, func(ctx context.Context, a toolArgs) (string, error) { return "실행 시작", l.RunTask(ctx, a.ID) }},
	} {
		ts = append(ts, harness(t.name, t.description, t.props, t.required, func(ctx context.Context, raw json.RawMessage) (string, error) {
			var a toolArgs
			if err := json.Unmarshal(raw, &a); err != nil {
				return "", err
			}
			return t.run(ctx, a)
		}))
	}
	ts = append(ts, l.visualTools()...)
	ts = append(ts, l.terminalTools()...)
	return append(ts, l.webTool("web_read", "url", "주소와 질문을 읽는 모델에 보내 자료를 읽는다."), l.webTool("web_search", "query", "검색어와 질문으로 외부 자료를 찾는다."))
}

// visualTools draw in the chat and on the conversation's canvas. A drawing is HTML (SVG
// goes inside it) rendered in an isolated frame: no network, no console access.
func (l *live) visualTools() []session.HarnessTool {
	str := map[string]string{"type": "string"}
	var a struct{ Title, Name, HTML, Path string }
	parse := func(raw json.RawMessage) error {
		a.Title, a.Name, a.HTML, a.Path = "", "", "", ""
		return json.Unmarshal(raw, &a)
	}
	return []session.HarnessTool{
		harness("show_visual", "채팅 안에 그림을 보인다. title은 120자 이하 한 줄이다. html은 문서 조각(SVG 포함)이며 외부 주소·네트워크를 쓸 수 없다. 색은 var(--ink), var(--muted), var(--accent), var(--ok), var(--err), var(--line), var(--bg)를 쓴다.",
			map[string]any{"title": str, "html": str}, []string{"title", "html"}, func(_ context.Context, raw json.RawMessage) (string, error) {
				if err := parse(raw); err != nil {
					return "", err
				}
				// The title becomes the frame's name when the person puts the drawing on the canvas.
				if _, err := frameName(a.Title); err != nil {
					return "", fmt.Errorf("title은 캔버스에 넣을 때 화면 이름이 됨: %w", err)
				}
				if strings.TrimSpace(a.HTML) == "" {
					return "", errors.New("html이 필요함")
				}
				if len(a.HTML) > canvasLimit {
					return "", errors.New("html은 4MiB 이하여야 함")
				}
				return "채팅에 그림을 보임", nil
			}),
		harness("canvas_put", "대화 캔버스에 화면 하나를 넣는다. 같은 이름이면 그 화면을 고친다. html 또는 path(html·svg·png 파일) 중 하나를 준다. 저장된 파일 경로를 돌려주며 read로 다시 읽을 수 있다.",
			map[string]any{"name": str, "html": str, "path": str}, []string{"name"}, func(_ context.Context, raw json.RawMessage) (string, error) {
				if err := parse(raw); err != nil {
					return "", err
				}
				kind, data := "html", []byte(a.HTML)
				switch {
				case (a.HTML == "") == (a.Path == ""):
					return "", errors.New("html과 path 중 하나만 줌")
				case a.Path != "":
					var err error
					if kind, data, err = canvasSource(l.c.Repo, l.Profile, a.Path); err != nil {
						return "", err
					}
				}
				path, err := l.PutCanvas(l.c.ID, a.Name, kind, data)
				if err != nil {
					return "", err
				}
				return "캔버스에 넣음: " + path, nil
			}),
		harness("canvas_remove", "대화 캔버스에서 화면 하나를 뺀다.", map[string]any{"name": str}, []string{"name"}, func(_ context.Context, raw json.RawMessage) (string, error) {
			if err := parse(raw); err != nil {
				return "", err
			}
			return "캔버스에서 뺌", l.RemoveCanvas(l.c.ID, a.Name)
		}),
	}
}
func (l *live) todo(_ context.Context, a toolArgs) (string, error) {
	return "할 일 목록을 저장함", l.Store.SetTodos(l.c.ID, a.Items, false)
}
func (l *live) searchFiles(ctx context.Context, a toolArgs) (string, error) {
	return search(ctx, l.c.Repo, l.Profile, a.Pattern, a.Path, a.Glob, func(path string) (bool, error) {
		p := Pending{ID: rand.Text(), Action: "read", Tool: "search", Target: path, Summary: path}
		out, err := l.authorize(ctx, p)
		return out == "", err
	})
}
func (l *live) addTask(ctx context.Context, _ json.RawMessage) (string, error) {
	a := l.approvedTask
	l.approvedTask = nil
	if a == nil {
		return "", errors.New("승인된 Task가 없음")
	}
	id, err := l.Store.AddConversationTask(l.c.ID, a.Repo, a.Base, a.StoredSpec(), a.Words)
	if err != nil {
		return "", err
	}
	if err = l.RunTask(ctx, id); err != nil {
		return "", fmt.Errorf("%s 등록, 실행 실패: %w", id, err)
	}
	return id + " 등록, 실행 시작", nil
}
func (l *live) tell(_ context.Context, a toolArgs) (string, error) {
	if strings.TrimSpace(a.Text) == "" {
		return "", errors.New("전할 말이 비어 있음")
	}
	mid, err := l.Store.TellFrom(l.c.ID, a.ID, a.Text)
	return fmt.Sprintf("%s 메시지 %d 등록", a.ID, mid), err
}
func (l *live) taskRecord(ctx context.Context, a toolArgs) (string, error) {
	d, err := l.Store.TaskRecord(ctx, a.ID)
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(d)
	return string(out), err
}
