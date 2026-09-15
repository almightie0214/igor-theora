package bridge

import (
	"context"
	"crypto/rand"
	"encoding/hex"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type authoringResult struct {
	RegistrationKey string
	Errors          []AuthoringFieldError
	Receipt         *flow.PublishReceipt `json:",omitempty"`
}

type authoringTemplate struct {
	ID                  string
	Label               string
	Description         string
	TaskContentTemplate string
}

func (h *LocalAPI) authoringRoutes(owner flow.Root) {
	target := ""
	if h.config.Development != nil {
		target = h.config.Development.IntegrationGitTarget.RepositoryRefKey
	}
	h.routes["/api/authoring/templates"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		var key [32]byte
		if _, err := rand.Read(key[:]); err != nil {
			return nil, err
		}
		return struct {
			RegistrationKey string
			Templates       []authoringTemplate
		}{hex.EncodeToString(key[:]), []authoringTemplate{{"development", "개발 작업", "구현 → 통합 준비 → 구조 검사 → 독립 리뷰 → 통합 확인. 실행 환경 설정과 실행 승인은 별도로 필요합니다.", developmentTaskContentTemplate}}}, nil
	})}
	h.routes["/api/authoring/preview"] = localRoute{execute: localCommand(func(ctx context.Context, c GoalDraft) (any, error) {
		_, fields := authorGoal(c, target, h.config.AuthorityRevision)
		return authoringResult{RegistrationKey: c.RegistrationKey, Errors: fields}, nil
	})}
	h.routes["/api/authoring/publish"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c GoalDraft) (any, error) {
		command, fields := authorGoal(c, target, h.config.AuthorityRevision)
		if len(fields) > 0 {
			return authoringResult{RegistrationKey: c.RegistrationKey, Errors: fields}, nil
		}
		receipt, err := owner.Publish(ctx, command)
		if err != nil {
			return nil, err
		}
		return authoringResult{RegistrationKey: c.RegistrationKey, Receipt: &receipt}, nil
	})}
}
