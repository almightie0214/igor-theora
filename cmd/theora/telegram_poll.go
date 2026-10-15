package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

type telegramMessage struct {
	ID    int64        `json:"message_id"`
	Chat  telegramChat `json:"chat"`
	Text  string       `json:"text"`
	Reply *struct {
		ID int64 `json:"message_id"`
	} `json:"reply_to_message"`
}

type telegramUpdate struct {
	ID      int64            `json:"update_id"`
	Message *telegramMessage `json:"message"`
}

func telegramDelay(previous time.Duration) time.Duration {
	if previous == 0 {
		return 5 * time.Second
	}
	if previous >= 150*time.Second {
		return 5 * time.Minute
	}
	return previous * 2
}

func (b *telegramBot) apiFailure(err error) {
	var api *telegramAPIError
	previous := b.problem
	b.problem = err.Error() // Only locally constructed, credential-free API errors.
	if errors.As(err, &api) && api.status == 401 {
		b.rejected = true
		b.problem = "토큰 거부"
	}
	if previous != b.problem {
		b.signals.publish(1)
	}
}

func (b *telegramBot) poll(ctx context.Context, s *store.Store, wait func(context.Context, time.Duration) error) {
	var offset int64
	var delay time.Duration
	var prior context.Context
	for ctx.Err() == nil {
		b.mu.Lock()
		token, session, changed, paused := b.cfg.Token, b.session, b.changed, b.rejected
		b.mu.Unlock()
		if session != prior {
			offset = 0
			delay = 0
			prior = session
		}
		if token == "" || paused {
			select {
			case <-ctx.Done():
				return
			case <-changed:
				continue
			}
		}
		var updates []telegramUpdate
		err := b.call(session, token, "getUpdates", consoleRow{"timeout": 50, "offset": offset, "allowed_updates": []string{"message"}}, &updates)
		if session.Err() != nil {
			continue
		}
		if err != nil {
			b.mu.Lock()
			if session == b.session {
				b.apiFailure(err)
			}
			paused = b.rejected
			b.mu.Unlock()
			if paused {
				continue
			}
			delay = telegramDelay(delay)
			_ = wait(session, delay)
			continue
		}
		delay = 0
		for _, u := range updates {
			if u.ID < offset {
				continue
			}
			b.accept(ctx, s, session, u)
			offset = u.ID + 1
		}
	}
}

func (b *telegramBot) accept(ctx context.Context, s *store.Store, session context.Context, u telegramUpdate) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if session != b.session || b.rejected || u.Message == nil {
		return
	}
	m := u.Message
	if b.cfg.ChatID == 0 {
		if m.Chat.Type == "private" && m.Chat.ID != 0 {
			chat := m.Chat
			b.pending = &chat
			b.signals.publish(1)
		}
		return
	}
	if m.Chat.ID != b.cfg.ChatID {
		return
	}
	var text string
	switch {
	case m.Text == "/status":
		var err error
		text, err = telegramStatus(ctx, s, b.project, time.Now())
		if err != nil {
			text = "상태 조회 실패"
		}
	case map[string]bool{"/run": true, "/stop": true, "/halt": true}[m.Text]:
		text = b.control(ctx, s, m.Text)
	case m.Text == "/help":
		text = "/status: 엔진·Task·한도 상태 조회\n/run: 실행 시작\n/stop: 진행 중 attempt 뒤 종료\n/halt: 긴급종료\n질문(❓) 메시지에 답장하면 Task 답변으로 기록됩니다\n그 밖의 텍스트는 담당자에게 브리핑을 요청합니다"
	default:
		text = b.briefRequest(ctx, s, m, time.Now())
	}
	if text == "" {
		return
	}
	if _, err := b.send(ctx, text, false); err != nil {
		b.apiFailure(err)
	}
}

func (b *telegramBot) control(ctx context.Context, s *store.Store, command string) string {
	action := map[string]string{"/run": "start", "/stop": "stop", "/halt": "halt"}[command]
	result, err := controlRun(ctx, s, b.project, b.wake, action, "")
	if err != nil {
		return b.clean(strings.NewReplacer("\n", " ", "\r", " ").Replace(err.Error()))
	}
	b.signals.publish(1)
	return controlLine(result.Control)
}

func (b *telegramBot) answer(ctx context.Context, s *store.Store, m *telegramMessage) string {
	ref, found, err := s.TelegramQuestion(ctx, m.Chat.ID, m.Reply.ID)
	if err != nil {
		return "질문 조회 실패"
	}
	if !found {
		return "질문(❓) 메시지에 답장하세요"
	}
	err = s.Answer(ctx, ref, b.clean(m.Text), "human")
	if err != nil {
		return "이미 처리됨: " + b.clean(strings.NewReplacer("\n", " ", "\r", " ").Replace(err.Error()))
	}
	connectProjectWake(b.project, b.wake)
	b.signals.publish(1)
	return "답변을 기록했습니다"
}
