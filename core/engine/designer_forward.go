package engine

import (
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func (a designActions) ForwardChat(target, text string) (string, error) {
	if a.e.deps.ForwardChat == nil {
		return "tool_error: " + lang.Text(lang.Current(), "대화를 열지 못했습니다"), nil
	}
	opened, err := a.e.deps.ForwardChat(a.ctx, a.chat, a.turn, target, text)
	if err == nil {
		return fmt.Sprintf(lang.Text(lang.Current(), "대화 %d를 열었습니다"), opened.Chat), nil
	}
	a.e.deps.Logger.Warn("forward chat failed", "chat", a.chat, "turn", a.turn, "error", err)
	cause := "대화를 열지 못했습니다"
	if errors.Is(err, store.ErrForwardDeleted) {
		cause = "열었던 대화가 삭제됨"
	} else {
		// The host owns these private errors; inspect only their fixed root, never its variable context.
		for errors.Unwrap(err) != nil {
			err = errors.Unwrap(err)
		}
		switch err.Error() {
		case lang.Text(lang.Current(), "목록에 없는 프로젝트"):
			cause = "알 수 없는 프로젝트"
		case "forward target is not running":
			cause = "실행 중이 아닌 프로젝트"
		}
	}
	return "tool_error: " + lang.Text(lang.Current(), cause), nil
}
