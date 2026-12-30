package theora

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/lang"
	"net/http"
)

func (a *consoleAPI) workspaceTask(ctx context.Context, args workspaceArgs) (conversation.WorkspaceCall, error) {
	if args.Action != "apply" && args.Action != "discard" {
		return conversation.WorkspaceCall{}, lang.Errorf("알 수 없는 작업 공간 동작입니다")
	}
	detail, err := a.db.ConsoleDetail(ctx, args.ID)
	if err != nil {
		return conversation.WorkspaceCall{}, err
	}
	var review struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(detail.Review, &review); err != nil {
		return conversation.WorkspaceCall{}, err
	}
	if !detail.Summary.NeedsApproval || review.ID == "" {
		return conversation.WorkspaceCall{}, lang.Errorf("검토 번호가 필요합니다")
	}
	action := lang.Say("반영")
	if args.Action == "discard" {
		action = lang.Say("버리기")
	}
	return conversation.WorkspaceCall{Summary: lang.Say("프로젝트: %s\nTask: %s · %s\n검토: %s\n동작: %s", detail.Summary.Repo, args.ID, detail.Summary.Title, review.ID, action), Run: func(ctx context.Context) (any, error) {
		r := workspaceRequest(ctx, args.ID, map[string]string{"review_id": review.ID})
		return a.whenReady(a.look(func(r *http.Request) (any, error) { return a.control(r, args.Action) }))(r)
	}}, nil
}
func (a *consoleAPI) workspaceArchive(ctx context.Context, args workspaceArgs) (conversation.WorkspaceCall, error) {
	if args.Action != "archive" && args.Action != "delete" {
		return conversation.WorkspaceCall{}, lang.Errorf("알 수 없는 작업 공간 동작입니다")
	}
	item, err := a.db.ArchiveItem(args.ID)
	if err != nil {
		return conversation.WorkspaceCall{}, err
	}
	if args.Action == "delete" && item.ArchivedAt == "" {
		return conversation.WorkspaceCall{}, lang.Errorf("보관한 항목만 삭제할 수 있습니다")
	}
	if args.Action == "archive" && item.ArchivedAt != "" {
		return conversation.WorkspaceCall{}, errArchived
	}
	action := lang.Say("보관")
	if args.Action == "delete" {
		action = lang.Say("영구 삭제")
	}
	return conversation.WorkspaceCall{Summary: lang.Say("프로젝트: %s\n항목: %s · %s\n동작: %s", item.Repo, item.ID, item.Title, action), Run: func(ctx context.Context) (any, error) {
		now, err := a.db.ArchiveItem(args.ID)
		if err != nil {
			return nil, err
		}
		if now.ArchivedAt != item.ArchivedAt {
			return nil, lang.Errorf("대상 상태가 바뀌었습니다. 다시 확인을 요청하세요")
		}
		if args.Action == "archive" {
			return a.whenReady(a.archiveRequest)(workspaceRequest(ctx, args.ID, nil))
		}
		err = a.deleteArchive(ctx, item)
		a.settingsChanged()
		return okResult(err)
	}}, nil
}
