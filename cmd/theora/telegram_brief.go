package main

import (
	"context"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

// Called with the bot mutex held, like the existing question answer path.
func (b *telegramBot) briefRequest(ctx context.Context, s *store.Store, m *telegramMessage, now time.Time) string {
	if text, handled := b.assistantRequest(ctx, s, m, now); handled {
		return text
	}
	if m.Reply != nil {
		_, found, err := s.TelegramQuestion(ctx, m.Chat.ID, m.Reply.ID)
		if err != nil {
			return "질문 조회 실패"
		}
		if found {
			return b.answer(ctx, s, m)
		}
	}
	exists, err := s.HasBriefing(ctx, m.Chat.ID, m.ID)
	if err != nil {
		return "브리핑 조회 실패"
	}
	if exists {
		return ""
	}
	state, err := consoleEngine(ctx, b.project)
	if err != nil {
		return "엔진 상태 조회 실패"
	}
	if state["state"] == "stopped" {
		status, err := telegramStatus(ctx, s, b.project, now)
		if err != nil {
			status = "상태 조회 실패"
		}
		return telegramClip("엔진이 꺼져 있어 담당자가 없습니다\n"+status, 4000)
	}
	added, err := s.AddBriefing(ctx, m.Chat.ID, m.ID, b.clean(m.Text), now)
	if errors.Is(err, store.ErrBriefingFull) {
		return err.Error()
	}
	if err != nil {
		return "브리핑 저장 실패"
	}
	if added {
		connectProjectWake(b.project, b.wake)
		b.signals.publish(1)
	}
	return ""
}

// sendBriefings reads the unsent rows without the settings lock, and uses the
// notification pass's session for every send and record under sendMu.
func (b *telegramBot) sendBriefings(ctx context.Context, s *store.Store, now time.Time, cfg telegramConfig, session context.Context) (bool, error) {
	rows, err := s.UnsentBriefings(ctx, cfg.ChatID, now)
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		text := row.Answer
		timeout := text == "" && row.Error == ""
		if text == "" {
			text = row.Error
		}
		if timeout {
			text = "담당자가 답하지 못했습니다(시간 초과)"
		}
		more, err := b.sendOrdered(ctx, session, cfg, telegramSend{text: telegramClip(text, 4000), reply: row.MessageID, record: func(context.Context, int64) error {
			return s.MarkBriefingSent(ctx, row.ID, now, timeout)
		}})
		if err != nil || !more {
			return false, err
		}
	}
	return true, nil
}
