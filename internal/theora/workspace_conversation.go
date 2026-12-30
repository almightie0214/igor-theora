package theora

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/lang"
)

func workspaceState(v conversation.View) string {
	pending := ""
	if v.Pending != nil {
		pending = v.Pending.ID
	}
	data, _ := json.Marshal([]any{v.ID, v.Project, v.Mode, v.Planning, pending})
	return string(data)
}
func (a *consoleAPI) workspaceConversation(ctx context.Context, name string, args workspaceArgs) (conversation.WorkspaceCall, error) {
	if !strings.HasPrefix(args.ID, "C-") {
		return conversation.WorkspaceCall{}, lang.Errorf("대화 번호가 필요합니다")
	}
	view, err := a.conversations.View(ctx, args.ID, 0, 1)
	if err != nil {
		return conversation.WorkspaceCall{}, err
	}
	if view.Archived {
		return conversation.WorkspaceCall{}, errArchived
	}
	if err := checkWorkspaceConversation(name, args, view); err != nil {
		return conversation.WorkspaceCall{}, err
	}
	state := workspaceState(view)
	summary := lang.Say("프로젝트: %s\n대화: %s · %s", view.Project, view.ID, view.Title)
	summary += "\n" + workspaceConversationDetail(name, args, view)
	return conversation.WorkspaceCall{Summary: summary, Run: func(ctx context.Context) (any, error) {
		now, err := a.conversations.View(ctx, args.ID, 0, 1)
		if err != nil {
			return nil, err
		}
		if now.Archived || workspaceState(now) != state {
			return nil, lang.Errorf("대상 상태가 바뀌었습니다. 다시 확인을 요청하세요")
		}
		return a.runWorkspaceConversation(ctx, name, args, now)
	}}, nil
}
func checkWorkspaceConversation(name string, args workspaceArgs, view conversation.View) error {
	switch name {
	case "conversation_send":
		if view.Pending != nil {
			return lang.Errorf("열린 확인 카드에는 conversation_reply_pending으로 답하세요")
		}
		if strings.TrimSpace(args.Text) == "" {
			return lang.Errorf("보낼 말을 적어 주세요")
		}
	case "conversation_reply_pending":
		if view.Pending == nil || args.Answer == nil {
			return lang.Errorf("열린 질문과 답을 확인하세요")
		}
	case "conversation_set_mode":
		switch args.Mode {
		case "ask", "auto", "full", "plan":
		default:
			return lang.Errorf("알 수 없는 권한 모드")
		}
	}
	return nil
}
func workspaceConversationDetail(name string, args workspaceArgs, view conversation.View) string {
	switch name {
	case "conversation_send":
		return lang.Say("전할 말: %s", args.Text)
	case "conversation_stop":
		return lang.Say("대화 실행을 멈춥니다")
	case "conversation_reply_pending":
		return lang.Say("질문: %s\n답: %s", view.Pending.Summary, workspaceAnswer(*args.Answer))
	default:
		return lang.Say("권한 모드: %s", workspaceMode(args.Mode))
	}
}
func (a *consoleAPI) runWorkspaceConversation(ctx context.Context, name string, args workspaceArgs, view conversation.View) (any, error) {
	switch name {
	case "conversation_send":
		return a.look(func(*http.Request) (any, error) {
			return okResult(a.conversations.SendAcross(args.ID, args.Text, view.Mode, view.Planning))
		})(workspaceRequest(ctx, args.ID, nil))
	case "conversation_stop":
		returned, err := a.conversations.Interrupt(ctx, args.ID)
		return map[string]bool{"returned": returned}, err
	case "conversation_reply_pending":
		return okResult(a.conversations.Reply(args.ID, view.Pending.ID, *args.Answer))
	default:
		mode := args.Mode
		if mode == "ask" {
			mode = "default"
		}
		return a.changeMode(workspaceRequest(ctx, args.ID, map[string]any{"mode": mode, "planning": mode == "plan"}))
	}
}
