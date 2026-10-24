package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type telegramMessage struct {
	ID    int64            `json:"message_id"`
	Chat  telegramChat     `json:"chat"`
	Text  string           `json:"text"`
	Reply *telegramMessage `json:"reply_to_message"`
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

func (b *telegramBot) apiFailure(session context.Context, err error) {
	// A late failure from a superseded session, or one after token rejection, must not replace the recorded problem. Caller holds mu.
	if session != b.session || b.rejected {
		return
	}
	var api *telegramAPIError
	previous := b.problem
	b.problem = err.Error() // Only locally constructed, credential-free API errors.
	if errors.As(err, &api) && api.status == 401 {
		b.rejected = true
		b.problem = lang.Text(lang.Current(), "토큰 거부")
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
			b.apiFailure(session, err)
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
	// Held across handling, so a reply never looks up a message whose send has not recorded it yet.
	b.sendMu.Lock()
	defer b.sendMu.Unlock()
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
	text := b.messageText(ctx, s, m)
	if text == "" {
		return
	}
	if _, err := b.send(ctx, text, false); err != nil {
		b.apiFailure(b.session, err)
	}
}

func (b *telegramBot) messageText(ctx context.Context, s *store.Store, m *telegramMessage) string {
	text, handled := b.runReply(ctx, s, m)
	if !handled {
		text, handled = b.assistantChatReply(ctx, s, m, time.Now())
	}
	switch {
	case handled:
		// A command reply is not also a briefing, question answer, or control command.
	case m.Text == "/status":
		var err error
		text, err = telegramStatus(ctx, s, b.project, time.Now())
		if err != nil {
			text = lang.Text(lang.Current(), "상태 조회 실패")
		}
	case map[string]bool{"/run": true, "/stop": true, "/halt": true}[m.Text]:
		text = b.control(ctx, s, m.Text)
	case m.Text == "/compact":
		// Commands do not depend on the message being a reply.
		text, _ = b.assistantRequest(ctx, s, &telegramMessage{ID: m.ID, Chat: m.Chat, Text: m.Text}, time.Now())
	case m.Text == "/reset":
		text = b.resetChat(ctx, s, time.Now())
	case m.Text == "/help":
		text = telegramControlHelp(ctx, s)
	default:
		text = b.briefRequest(ctx, s, m, time.Now())
	}
	return text
}

func (b *telegramBot) runReply(ctx context.Context, s *store.Store, m *telegramMessage) (string, bool) {
	code := lang.Current()
	if strings.TrimSpace(m.Text) == "" {
		return lang.Text(code, "글로 보내 주세요"), true
	}
	if text, handled := b.assistantReply(ctx, s, m); handled {
		return text, true
	}
	if m.Reply == nil {
		return "", false
	}
	ref, seq, found, err := s.TelegramRunRequest(ctx, m.Chat.ID, m.Reply.ID)
	if err != nil {
		return lang.Text(code, "명령 요청 조회 실패"), true
	}
	if !found {
		return "", false
	}
	// Fail closed when the replied message is not the approval text: Telegram may omit it, or a restart or title edit may have changed it.
	if !strings.HasPrefix(m.Reply.Text, "🔧 T-") || !telegramCardText(m.Reply.Text, telegramRunInstructions, false) {
		return lang.Text(code, "argv가 길어 콘솔에서 승인하세요"), true
	}
	decision := telegramDecision(m.Text)
	if decision != "allow" && decision != "deny" {
		return lang.Text(code, "승인 또는 거부로 답장하세요"), true
	}
	err = s.ApproveRun(ctx, ref, seq, decision == "allow", "human")
	switch {
	case errors.Is(err, store.ErrRunRequestDecided):
		return lang.Text(code, "이미 처리됨"), true
	case errors.Is(err, store.ErrRunRequestExpired):
		return lang.Text(code, "만료됨"), true
	case err != nil:
		return lang.Text(code, "명령 결정 저장 실패"), true
	}
	connectProjectWake(b.project, b.wake)
	b.signals.publish(1)
	return fmt.Sprintf(lang.Text(code, "명령 %s을 기록했습니다"), m.Text), true
}

// Decisions and sent-card markers remain readable after a language change.
func telegramDecision(text string) string {
	for _, choice := range []struct{ id, value string }{{"승인", "allow"}, {"항상", "always"}, {"거부", "deny"}} {
		for _, word := range lang.All(choice.id) {
			if text == word {
				return choice.value
			}
		}
	}
	return ""
}

func telegramCardText(text, id string, prefix bool) bool {
	for _, marker := range lang.All(id) {
		if prefix && strings.HasPrefix(text, marker+"\n") || !prefix && strings.HasSuffix(text, "\n"+marker) {
			return true
		}
	}
	return false
}

func (b *telegramBot) control(ctx context.Context, s *store.Store, command string) string {
	action := map[string]string{"/run": "start", "/stop": "stop", "/halt": "halt"}[command]
	control, err := s.ExecutionControl(ctx)
	if err == nil && control.Contract == 1 {
		if command == "/halt" {
			return lang.Text(lang.Current(), "/halt는 제거되었습니다. /stop으로 연결 프로젝트의 Task를 종료하세요")
		}
		var out bytes.Buffer
		_, err = executionCommand(ctx, s, b.project, "project", action, "", &out)
		if err == nil {
			b.signals.publish(1)
			return strings.TrimSpace(out.String())
		}
	}
	if err != nil {
		return b.clean(strings.NewReplacer("\n", " ", "\r", " ").Replace(err.Error()))
	}
	result, err := controlRun(ctx, s, b.project, b.wake, action, "")
	if err != nil {
		return b.clean(strings.NewReplacer("\n", " ", "\r", " ").Replace(err.Error()))
	}
	b.signals.publish(1)
	return telegramControlText(result.Control)
}

func telegramControlHelp(ctx context.Context, s *store.Store) string {
	code := lang.Current()
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return lang.Text(code, "실행 계약 조회 실패")
	}
	commands := lang.Text(code, "/run: 실행 시작\n/stop: 진행 중 attempt 뒤 종료\n/halt: 긴급종료")
	if control.Contract == 1 {
		commands = lang.Text(code, "/run: 연결 프로젝트의 현재 Task 전체 시작\n/stop: 연결 프로젝트 Task 즉시 종료 요청\n/halt: 제거됨 — /stop 사용")
	}
	return lang.Text(code, "/status: 엔진·Task·한도 상태 조회\n") + commands + lang.Text(code, "\n/compact: Telegram 대화 압축\n/reset: Telegram 대화 문맥 초기화\n질문(❓) 메시지에 답장하면 Task 답변으로 기록됩니다\n비서 분석·비서 출력 메시지에 답장하면 해당 대화로 이어집니다\n일반 글은 Telegram 대화로, 그 밖의 답장·명령은 담당자 브리핑으로 보냅니다")
}

func (b *telegramBot) answer(ctx context.Context, s *store.Store, m *telegramMessage) string {
	code := lang.Current()
	ref, found, err := s.TelegramQuestion(ctx, m.Chat.ID, m.Reply.ID)
	if err != nil {
		return lang.Text(code, "질문 조회 실패")
	}
	if !found {
		return lang.Text(code, "질문(❓) 메시지에 답장하세요")
	}
	err = s.Answer(ctx, ref, b.clean(m.Text), "human")
	if err != nil {
		return lang.Text(code, "이미 처리됨: ") + b.clean(strings.NewReplacer("\n", " ", "\r", " ").Replace(err.Error()))
	}
	connectProjectWake(b.project, b.wake)
	b.signals.publish(1)
	return lang.Text(code, "답변을 기록했습니다")
}
