package theora

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
)

type workspaceArgs struct {
	ID       string               `json:"id"`
	Project  string               `json:"project"`
	Text     string               `json:"text"`
	Mode     string               `json:"mode"`
	Planning bool                 `json:"planning"`
	Action   string               `json:"action"`
	Answer   *conversation.Answer `json:"answer"`
}

func workspaceRequest(ctx context.Context, id string, body any) *http.Request {
	data, _ := json.Marshal(body)
	r, _ := http.NewRequestWithContext(ctx, http.MethodPost, "/api/"+archiveKind(id)+"s/"+id, bytes.NewReader(data))
	r.SetPathValue("id", id)
	return r
}
func (a *consoleAPI) prepareWorkspace(ctx context.Context, source, name string, raw json.RawMessage) (conversation.WorkspaceCall, error) {
	var args workspaceArgs
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&args); err != nil {
		return conversation.WorkspaceCall{}, err
	}
	if name != "workspace_status" && name != "conversation_start" && strings.TrimSpace(args.ID) == "" {
		return conversation.WorkspaceCall{}, lang.Errorf("항목 번호가 필요합니다")
	}
	if args.ID == source && name != "conversation_read" {
		return conversation.WorkspaceCall{}, lang.Errorf("현재 대화에는 이 도구를 사용할 수 없습니다")
	}
	switch name {
	case "workspace_status":
		return conversation.WorkspaceCall{Run: a.workspaceStatus}, nil
	case "conversation_read":
		return conversation.WorkspaceCall{Run: func(ctx context.Context) (any, error) { return a.conversations.View(ctx, args.ID, 0, 20) }}, nil
	case "conversation_start":
		return a.workspaceStart(ctx, args)
	case "conversation_send", "conversation_stop", "conversation_reply_pending", "conversation_set_mode":
		return a.workspaceConversation(ctx, name, args)
	case "task_finish":
		return a.workspaceTask(ctx, args)
	case "workspace_archive":
		return a.workspaceArchive(ctx, args)
	}
	return conversation.WorkspaceCall{}, lang.Errorf("알 수 없는 작업 공간 도구입니다")
}
func (a *consoleAPI) workspaceStatus(ctx context.Context) (any, error) {
	projects, err := a.projects(nil)
	if err != nil {
		return nil, err
	}
	conversations, err := a.conversations.List()
	if err != nil {
		return nil, err
	}
	chats := []map[string]any{}
	for _, c := range conversations {
		if !c.Archived {
			chats = append(chats, map[string]any{"id": c.ID, "title": c.Title, "project": c.Project, "playground": c.Playground, "mode": c.Mode, "planning": c.Planning, "status": c.Status, "pending_summary": c.Attention.Line})
		}
	}
	tasks, err := a.db.Tasks()
	if err != nil {
		return nil, err
	}
	work := []map[string]any{}
	for _, t := range tasks {
		if !t.Archived {
			work = append(work, map[string]any{"id": t.ID, "title": t.Title, "repo": t.Repo, "status": t.Status, "round": t.Round, "end_reason": t.Reason, "needs_approval": t.NeedsApproval})
		}
	}
	waiting := map[string]conversation.Attention{}
	for id, at := range a.conversations.Attentions() {
		if at.State == "wait" {
			waiting[id] = at
		}
	}
	return map[string]any{"projects": projects, "conversations": chats, "tasks": work, "attention": waiting}, ctx.Err()
}
func (a *consoleAPI) workspaceStart(ctx context.Context, args workspaceArgs) (conversation.WorkspaceCall, error) {
	if strings.TrimSpace(args.Text) == "" {
		return conversation.WorkspaceCall{}, lang.Errorf("보낼 말을 적어 주세요")
	}
	if args.Mode == "" {
		args.Mode = "default"
	}
	if !permission.ValidMode(args.Mode) {
		return conversation.WorkspaceCall{}, lang.Errorf("알 수 없는 권한 모드")
	}
	_, model, err := a.conversations.Defaults(ctx, args.Project)
	if err == nil {
		model, err = a.firstModel(ctx, model)
	}
	if err != nil {
		return conversation.WorkspaceCall{}, err
	}
	if model == nil {
		return conversation.WorkspaceCall{}, lang.Errorf("대화 모델을 고르세요")
	}
	project := args.Project
	if project == "" {
		project = lang.Say("플레이그라운드")
	}
	mode := workspaceMode(args.Mode)
	if args.Planning {
		mode = lang.Say("계획") + " · " + workspaceMode(args.Mode)
	}
	summary := lang.Say("프로젝트: %s\n권한 모드: %s\n전할 말: %s", project, mode, args.Text)
	return conversation.WorkspaceCall{Summary: summary, Run: func(ctx context.Context) (any, error) {
		out, err := a.createConversation(workspaceRequest(ctx, "", map[string]any{"project": args.Project, "text": args.Text, "mode": args.Mode, "planning": args.Planning, "model": model}))
		return out, err
	}}, nil
}
