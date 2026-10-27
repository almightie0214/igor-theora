package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type telegramConfig struct {
	Token     string `json:"token"`
	ChatID    int64  `json:"chat_id"`
	ChatTitle string `json:"chat_title"`
}

type telegramChat struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}

func (c telegramChat) title() string {
	title := strings.TrimSpace(c.FirstName + " " + c.LastName)
	if c.Username != "" {
		title += " (@" + c.Username + ")"
	}
	return title
}

type telegramBot struct {
	mu                  sync.Mutex  // Holds settings, the pending chat, the error and the session.
	sendMu              sync.Locker // Orders a notice send with its record and with reply handling.
	chatMu              sync.Mutex  // Shares scope admission and label updates with the console.
	cfg                 telegramConfig
	pending             *telegramChat
	problem             string
	project, wake, base string
	client              *http.Client
	signals             *consoleSignals
	ctx                 context.Context
	session             context.Context
	cancel              context.CancelFunc
	changed             chan struct{}
	rejected            bool
	noticeTicks         <-chan time.Time
	noticeObserved      func(project, event string)
}

func newTelegram(ctx context.Context, project, wake, base string, signals *consoleSignals) *telegramBot {
	code := lang.Current()
	b := &telegramBot{ctx: ctx, project: project, wake: wake, base: base, signals: signals, sendMu: &sync.Mutex{}, changed: make(chan struct{}), client: &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	b.session, b.cancel = context.WithCancel(ctx)
	raw, err := os.ReadFile(b.path())
	if err == nil {
		if json.Unmarshal(raw, &b.cfg) != nil || b.cfg.Token == "" {
			b.cfg = telegramConfig{}
			b.problem = lang.Text(code, "알림 파일 형식 오류")
		}
	} else if !os.IsNotExist(err) {
		b.problem = lang.Text(code, "알림 파일 읽기 실패")
	}
	return b
}

func (b *telegramBot) path() string {
	return settingsFileIn("telegram.json")
}

func (b *telegramBot) public() consoleRow {
	b.mu.Lock()
	defer b.mu.Unlock()
	var pending any
	if b.pending != nil {
		pending = consoleRow{"chat_id": b.pending.ID, "chat_title": b.clean(b.pending.title())}
	}
	return consoleRow{"configured": b.cfg.Token != "", "chat_title": b.clean(b.cfg.ChatTitle), "pending": pending, "error": b.problem}
}

func (b *telegramBot) clean(text string) string {
	return b.cleanToken(b.cfg.Token, text)
}

// A send uses the token it sampled, so masking never mixes two settings states.
func (b *telegramBot) cleanToken(token, text string) string {
	if token != "" {
		return strings.ReplaceAll(text, token, "<token>")
	}
	return text
}

func (b *telegramBot) sendSession() (telegramConfig, context.Context, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg, b.session, b.cfg.ChatID != 0 && !b.rejected
}

func (b *telegramBot) save(cfg telegramConfig) error {
	code := lang.Current()
	if err := os.MkdirAll(filepath.Dir(b.path()), 0700); err != nil {
		return errors.New(lang.Text(code, "Telegram 설정 저장 실패"))
	}
	file, err := os.CreateTemp(filepath.Dir(b.path()), "telegram-*")
	if err != nil {
		return errors.New(lang.Text(code, "Telegram 설정 저장 실패"))
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(cfg)
	err = errors.Join(err, file.Close())
	if err == nil {
		err = os.Rename(file.Name(), b.path())
	}
	if err != nil {
		return errors.New(lang.Text(code, "Telegram 설정 저장 실패"))
	}
	b.cfg = cfg
	return nil
}

func (b *telegramBot) reset() {
	b.cancel()
	b.session, b.cancel = context.WithCancel(b.ctx)
	close(b.changed)
	b.changed = make(chan struct{})
	b.pending, b.problem, b.rejected = nil, "", false
}

type telegramAPIError struct{ status int }

type telegramFormatError struct{ telegramAPIError }

func (e *telegramAPIError) Error() string {
	code := lang.Current()
	if e.status == 401 {
		return lang.Text(code, "토큰 거부")
	}
	return fmt.Sprintf(lang.Text(code, "Telegram 요청 실패 (HTTP %d)"), e.status)
}

// Never return URL, response description/body, or underlying transport errors:
// each may contain the credential, even on redirects and malformed responses.
func (b *telegramBot) call(ctx context.Context, token, method string, input, result any) error {
	code := lang.Current()
	raw, _ := json.Marshal(input)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.base+"/bot"+token+"/"+method, bytes.NewReader(raw))
	if err != nil {
		return errors.New(lang.Text(code, "Telegram 요청 주소 오류"))
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		return errors.New(lang.Text(code, "Telegram 네트워크 오류"))
	}
	defer resp.Body.Close()
	var envelope struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Code        int             `json:"error_code"`
		Description string          `json:"description"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&envelope)
	status := resp.StatusCode
	if status == 200 {
		status = envelope.Code
	}
	if decodeErr == nil && status == 400 && strings.Contains(envelope.Description, "can't parse entities") {
		return &telegramFormatError{telegramAPIError{400}}
	}
	if resp.StatusCode != 200 {
		return &telegramAPIError{resp.StatusCode}
	}
	if decodeErr != nil {
		return errors.New(lang.Text(code, "Telegram 응답 형식 오류"))
	}
	if !envelope.OK {
		return &telegramAPIError{envelope.Code}
	}
	if result != nil && json.Unmarshal(envelope.Result, result) != nil {
		return errors.New(lang.Text(code, "Telegram 결과 형식 오류"))
	}
	return nil
}

// send is for callers that already hold mu (update handling and /telegram/test).
func (b *telegramBot) send(ctx context.Context, text string, force bool) (int64, error) {
	return b.sendReply(ctx, text, force, 0)
}

func (b *telegramBot) sendReply(ctx context.Context, text string, force bool, reply int64) (int64, error) {
	return b.sendText(ctx, b.cfg.Token, b.cfg.ChatID, text, force, reply)
}

// Uses the sampled token and chat, so a send never reads settings that changed after the check.
func (b *telegramBot) sendText(ctx context.Context, token string, chat int64, text string, force bool, reply int64, formatted ...string) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	input := consoleRow{"chat_id": chat, "text": b.cleanToken(token, text)}
	if reply != 0 {
		input["reply_to_message_id"] = reply
	}
	if force {
		input["reply_markup"] = consoleRow{"force_reply": true}
	}
	if len(formatted) > 0 && formatted[0] != "" {
		input["text"], input["parse_mode"] = b.cleanToken(token, formatted[0]), "HTML"
	}
	var msg struct {
		ID int64 `json:"message_id"`
	}
	err := b.call(ctx, token, "sendMessage", input, &msg)
	var formatError *telegramFormatError
	if input["parse_mode"] == "HTML" && errors.As(err, &formatError) {
		delete(input, "parse_mode")
		input["text"] = b.cleanToken(token, text)
		err = b.call(ctx, token, "sendMessage", input, &msg)
	}
	if err == nil && msg.ID <= 0 {
		err = errors.New(lang.Text(lang.Current(), "Telegram 메시지 번호 없음"))
	}
	return msg.ID, err
}

type telegramSend struct {
	text, formatted string
	force           bool
	reply           int64
	current         func(context.Context) (bool, error)
	record          func(ctx context.Context, id int64) error
}

// Holds sendMu across current-state validation, send and record: neither a queued notice nor a reply may use a pre-lock observation.
// A changed session ends the pass without counting as this pass's failure.
func (b *telegramBot) sendOrdered(ctx context.Context, session context.Context, cfg telegramConfig, send telegramSend) (bool, error) {
	b.sendMu.Lock()
	defer b.sendMu.Unlock()
	b.mu.Lock()
	current, token, chat, paused := b.session, b.cfg.Token, b.cfg.ChatID, b.rejected
	b.mu.Unlock()
	if current != session || paused || chat != cfg.ChatID || session.Err() != nil {
		return false, nil
	}
	if send.current != nil {
		current, err := send.current(ctx)
		if err != nil || !current {
			return true, err
		}
	}
	id, err := b.sendText(session, token, chat, send.text, send.force, send.reply, send.formatted)
	if err != nil {
		if session.Err() != nil {
			return false, nil // The session ended mid-send; that is not this pass's failure.
		}
		b.mu.Lock()
		b.apiFailure(session, err)
		b.mu.Unlock()
		return false, err
	}
	if err := send.record(ctx, id); err != nil {
		return false, err
	}
	return true, nil
}

func (b *telegramBot) action(ctx context.Context, path string, data []byte, s *store.Store) (consoleRow, int, error) {
	code := lang.Current()
	b.mu.Lock()
	defer b.mu.Unlock()
	switch path {
	case "/telegram/token":
		return b.setToken(ctx, data)
	case "/telegram/bind":
		var input struct {
			ChatID int64 `json:"chat_id"`
		}
		if decodeConsole(data, &input) != nil {
			return nil, 400, errors.New(lang.Text(code, "chat_id 형식 오류"))
		}
		if b.pending == nil || b.cfg.ChatID != 0 || b.pending.ID != input.ChatID {
			return nil, 409, errors.New(lang.Text(code, "연결 대기 chat이 아니다"))
		}
		cfg := b.cfg
		cfg.ChatID = input.ChatID
		cfg.ChatTitle = b.clean(b.pending.title())
		if err := b.seed(ctx, s, cfg.ChatID); err != nil {
			return nil, 500, errors.New(lang.Text(code, "Telegram 알림 초기화 실패"))
		}
		if err := b.save(cfg); err != nil {
			return nil, 500, err
		}
		b.reset()
		connectProjectWake(b.project, b.wake)
	default:
		return b.simpleAction(ctx, path, data)
	}
	return consoleRow{}, 200, nil
}

func (b *telegramBot) setToken(ctx context.Context, data []byte) (consoleRow, int, error) {
	code := lang.Current()
	var input struct {
		Token string `json:"token"`
	}
	if decodeConsole(data, &input) != nil || strings.TrimSpace(input.Token) == "" {
		return nil, 400, errors.New(lang.Text(code, "봇 토큰 형식 오류"))
	}
	// Tokens are path components, not URLs; reject delimiters and whitespace.
	if strings.ContainsAny(input.Token, "/?#%\\ \t\r\n") {
		return nil, 400, errors.New(lang.Text(code, "봇 토큰 형식 오류"))
	}
	deadline, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var me struct {
		ID  int64 `json:"id"`
		Bot bool  `json:"is_bot"`
	}
	if err := b.call(deadline, input.Token, "getMe", consoleRow{}, &me); err != nil {
		return nil, 400, err
	}
	if me.ID <= 0 || !me.Bot {
		return nil, 400, errors.New(lang.Text(code, "Telegram 봇 확인 실패"))
	}
	if err := b.save(telegramConfig{Token: input.Token}); err != nil {
		return nil, 500, err
	}
	b.reset()
	return consoleRow{}, 200, nil
}

func (b *telegramBot) simpleAction(ctx context.Context, path string, data []byte) (consoleRow, int, error) {
	code := lang.Current()
	if decodeConsole(data, &struct{}{}) != nil {
		return nil, 400, errors.New(lang.Text(code, "Telegram 요청 형식 오류"))
	}
	switch path {
	case "/telegram/test":
		if b.cfg.ChatID == 0 {
			return nil, 409, errors.New(lang.Text(code, "연결된 chat 없음"))
		}
		_, err := b.send(ctx, lang.Text(code, "Theora 테스트"), false)
		return consoleRow{}, statusForError(err), err
	case "/telegram/unbind":
		if err := os.Remove(b.path()); err != nil && !os.IsNotExist(err) {
			return nil, 500, errors.New(lang.Text(code, "Telegram 설정 삭제 실패"))
		}
		b.cfg = telegramConfig{}
		b.reset()
	}
	return consoleRow{}, 200, nil
}
