package conversation

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
)

// WorkspaceCall binds a preview to the exact target state that the person may approve.
type WorkspaceCall struct {
	Summary string
	Run     func(context.Context) (any, error)
}

func workspaceName(name string) string {
	switch name {
	case "workspace_status":
		return lang.Say("작업 공간 현황")
	case "conversation_read":
		return lang.Say("다른 대화 읽기")
	case "conversation_start":
		return lang.Say("다른 대화 시작")
	case "conversation_send":
		return lang.Say("다른 대화에 말 보내기")
	case "conversation_stop":
		return lang.Say("다른 대화 멈춤")
	case "conversation_reply_pending":
		return lang.Say("다른 대화의 확인 카드에 답하기")
	case "conversation_set_mode":
		return lang.Say("다른 대화의 권한 모드 변경")
	case "task_finish":
		return lang.Say("Task 결과 반영 또는 버리기")
	case "workspace_archive":
		return lang.Say("작업 공간 항목 보관 또는 삭제")
	}
	return ""
}
func workspaceControl(name string) bool {
	return workspaceName(name) != "" && name != "workspace_status" && name != "conversation_read"
}
func (l *live) workspaceTools() []session.HarnessTool {
	str := map[string]string{"type": "string"}
	schemas := []struct {
		name     string
		props    map[string]any
		required []string
	}{
		{"workspace_status", map[string]any{}, []string{}},
		{"conversation_read", map[string]any{"id": str}, []string{"id"}},
		{"conversation_start", map[string]any{"project": str, "text": str, "mode": map[string]any{"type": "string", "enum": []string{"default", "auto", "full"}}, "planning": map[string]string{"type": "boolean"}}, []string{"text"}},
		{"conversation_send", map[string]any{"id": str, "text": str}, []string{"id", "text"}},
		{"conversation_stop", map[string]any{"id": str}, []string{"id"}},
		{"conversation_reply_pending", map[string]any{"id": str, "answer": workspaceAnswerSchema()}, []string{"id", "answer"}},
		{"conversation_set_mode", map[string]any{"id": str, "mode": map[string]any{"type": "string", "enum": []string{"ask", "auto", "full", "plan"}}}, []string{"id", "mode"}},
		{"task_finish", map[string]any{"id": str, "action": map[string]any{"type": "string", "enum": []string{"apply", "discard"}}}, []string{"id", "action"}},
		{"workspace_archive", map[string]any{"id": str, "action": map[string]any{"type": "string", "enum": []string{"archive", "delete"}}}, []string{"id", "action"}},
	}
	tools := make([]session.HarnessTool, 0, len(schemas))
	for _, s := range schemas {
		tool := harness(s.name, workspaceName(s.name), s.props, s.required, func(ctx context.Context, raw json.RawMessage) (string, error) {
			return l.runWorkspace(ctx, s.name, raw)
		})
		tool.Verbatim = true
		tools = append(tools, tool)
	}
	return tools
}

func workspaceAnswerSchema() map[string]any {
	str := map[string]string{"type": "string"}
	return object(map[string]any{
		"decision": map[string]any{"type": "string", "enum": []string{"allow_once", "deny", "conversation", "rule", "answer", "approve"}, "description": lang.Say("권한·Task 등록은 allow_once 또는 deny, 질문은 answer 또는 deny, 계획은 approve 또는 deny. 더 오래 허용하는 답은 대상 카드가 허용할 때만 쓴다.")},
		"answers":  map[string]any{"type": "object", "additionalProperties": array(str), "description": lang.Say("질문 원문을 키로 하고 선택하거나 말한 답의 문자열 배열을 값으로 쓴다.")},
		"mode":     map[string]any{"type": "string", "enum": []string{"default", "auto", "full"}, "description": lang.Say("계획 승인에 사용할 권한 모드. 묻기는 default다.")},
		"reason":   str,
		"skip":     array(map[string]string{"type": "integer"}),
		"controls": map[string]string{"type": "object"},
		"rule":     object(map[string]any{"action": str, "target": str, "effect": str, "project": str}, "action", "target", "effect"),
		"comments": array(map[string]string{"type": "object"}),
	}, "decision")
}
func (l *live) prepareWorkspace(ctx context.Context, name string, raw json.RawMessage) (WorkspaceCall, error) {
	if l.Workspace == nil {
		return WorkspaceCall{}, lang.Errorf("작업 공간 도구를 사용할 수 없습니다")
	}
	return l.Workspace(ctx, l.c.ID, name, raw)
}
func (l *live) permitWorkspace(ctx context.Context, p Pending, raw json.RawMessage) (string, error) {
	l.workspaceCall = nil
	call, err := l.prepareWorkspace(ctx, p.Tool, raw)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	var args struct {
		ID, Mode, Project string
		Planning          bool
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return "error: " + err.Error(), nil
	}
	switch p.Tool {
	case "conversation_start":
		p.once = args.Mode == "full" && l.currentMode() != "full"
	case "conversation_send", "conversation_stop":
	default:
		p.once = true
	}
	p.does, p.arguments = call.Summary, ""
	p.Request = fingerprint(p.Tool, args.ID, args.Project, args.Mode, args.Planning)
	if out, err := l.permitCall(ctx, p); out != "" || err != nil {
		return out, err
	}
	l.workspaceCall = &call
	return "", nil
}
func (l *live) runWorkspace(ctx context.Context, name string, raw json.RawMessage) (string, error) {
	var call WorkspaceCall
	if workspaceControl(name) {
		approved := l.workspaceCall
		l.workspaceCall = nil
		if approved == nil {
			return "", lang.Errorf("승인된 작업 공간 동작이 없습니다")
		}
		if err := l.stillLet(); err != nil {
			return "", err
		}
		call = *approved
	} else {
		var err error
		call, err = l.prepareWorkspace(ctx, name, raw)
		if err != nil {
			return "", err
		}
	}
	value, err := call.Run(ctx)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(value)
	return string(data), err
}

// SendAcross never dismisses a question: approval must name that question separately.
func (e *Engine) SendAcross(id, text, mode string, planning bool) error {
	w, err := prepareWord(nil, text, "", nil)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	live := e.active[id]
	if live != nil {
		live.mu.Lock()
		defer live.mu.Unlock()
		if live.pending != nil {
			return lang.Errorf("열린 확인 카드에는 conversation_reply_pending으로 답하세요")
		}
		if live.mode != mode || live.planning != planning {
			return errBoundaryChanged
		}
	} else {
		c, err := e.Store.Conversation(id)
		if err != nil {
			return err
		}
		if c.Mode != mode || c.Planning != planning {
			return errBoundaryChanged
		}
	}
	c, _, err := e.queueWord(id, &w)
	if err == nil {
		e.wakeLocked(c)
	}
	return err
}
