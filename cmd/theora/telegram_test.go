package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type telegramFixture struct {
	mu     sync.Mutex
	sends  []consoleRow
	status int
	calls  int
}

func newTelegramTest(t *testing.T) (*telegramBot, *store.Store, *telegramFixture) {
	dir, s := projectStore(t)
	api := &telegramFixture{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api.mu.Lock()
		defer api.mu.Unlock()
		api.calls++
		if api.status != 0 {
			w.WriteHeader(api.status)
			fmt.Fprint(w, `{"description":"secret-test-token"}`)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			fmt.Fprint(w, `{"ok":true,"result":{"id":1,"is_bot":true}}`)
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			var input consoleRow
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
			}
			api.sends = append(api.sends, input)
			fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d}}`, len(api.sends))
		default:
			t.Errorf("unexpected Telegram path: %s", r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	b := newTelegram(ctx, dir, testWakeAddress(t), server.URL, newConsoleSignals())
	_, code, err := b.action(ctx, "/telegram/token", []byte(`{"token":"secret-test-token"}`), s)
	if code != 200 || err != nil {
		t.Fatal(code, err)
	}
	return b, s, api
}

func telegramBind(t *testing.T, b *telegramBot, s *store.Store) {
	b.accept(context.Background(), s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42, Type: "private", FirstName: "Tester", Username: "tester"}, Text: "hello"}})
	_, code, err := b.action(context.Background(), "/telegram/bind", []byte(`{"chat_id":42}`), s)
	if code != 200 || err != nil {
		t.Fatal(code, err)
	}
}

func telegramAsked(t *testing.T, s *store.Store) (graph.TaskRef, int64) {
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := seedRun(t, s, "implement", 1)
	if err := s.FinishRun(context.Background(), id, "failed", graph.NeedsInput, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "어느 쪽?\n질문 원문", MaxAttempts: 1})
	return ref, id
}

func telegramEscalate(t *testing.T, s *store.Store) int64 {
	id := seedRun(t, s, "maestro", 1)
	if err := s.FinishRun(context.Background(), id, "succeeded", "", `{"action":"escalate","reason":"사람 선택"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}

func telegramGateBlocked(t *testing.T, s *store.Store) (graph.TaskRef, int64) {
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := seedRun(t, s, "implement", 1)
	if err := s.FinishRun(context.Background(), id, "failed", graph.GateFailed, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
	return ref, id
}

func TestTelegramBindOnlyPendingPrivateChat(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	ctx := context.Background()
	for _, kind := range []string{"group", "supergroup", "channel"} {
		b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42, Type: kind}, Text: "hello"}})
		if b.public()["pending"] != nil {
			t.Fatal("non-private pending")
		}
	}
	for _, body := range []string{`{"chat_id":42}`, `{"chat_id":0}`} {
		if _, code, _ := b.action(ctx, "/telegram/bind", []byte(body), s); code != 409 {
			t.Fatal(code)
		}
	}
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42, Type: "private", FirstName: "Tester", Username: "tester"}}})
	if _, code, _ := b.action(ctx, "/telegram/bind", []byte(`{"chat_id":43}`), s); code != 409 {
		t.Fatal(code)
	}
	telegramBind(t, b, s)
	public := b.public()
	if public["chat_title"] != "Tester (@tester)" || public["pending"] != nil || len(api.sends) != 0 {
		t.Fatal(public, api.sends)
	}
}

func TestTelegramConfigurationRoundTrip(t *testing.T) {
	t.Parallel()
	b, s, _ := newTelegramTest(t)
	telegramBind(t, b, s)
	ctx := context.Background()
	raw, err := os.ReadFile(b.path())
	if err != nil {
		t.Fatal(err)
	}
	var cfg telegramConfig
	if json.Unmarshal(raw, &cfg) != nil || cfg.ChatID != 42 || cfg.Token != "secret-test-token" {
		t.Fatal("saved configuration mismatch")
	}
	info, err := os.Stat(b.path())
	if err != nil {
		t.Fatal(err)
	}
	// Windows reports writable files as 0666; the write uses a 0600 temp file.
	if info.Mode().Perm()&0111 != 0 {
		t.Fatal(info.Mode())
	}
	fresh := newTelegram(b.ctx, b.project, b.wake, b.base, b.signals)
	if fresh.cfg.ChatID != 42 || fresh.public()["pending"] != nil {
		t.Fatal("configuration not loaded")
	}
	fresh.cancel()
	if _, code, err := b.action(ctx, "/telegram/unbind", []byte(`{}`), s); code != 200 || err != nil {
		t.Fatal(code, err)
	}
	if _, err := os.Stat(b.path()); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestTelegramIgnoresOtherChats(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	for _, kind := range []string{"private", "group", "supergroup", "channel"} {
		for _, text := range []string{"/status", "/help", "answer"} {
			b.accept(context.Background(), s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 99, Type: kind}, Text: text, Reply: &struct {
				ID int64 `json:"message_id"`
			}{1}}})
		}
	}
	if len(api.sends) != 0 || b.public()["pending"] != nil {
		t.Fatal(api.sends, b.public())
	}
}

func TestTelegramSeedsWithoutSending(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramAsked(t, s)
	maestro := telegramEscalate(t, s)
	seedStatusFixGoal(t, s, "done")
	telegramBind(t, b, s)
	ctx := context.Background()
	if len(api.sends) != 0 {
		t.Fatal(api.sends)
	}
	if yes, err := s.HasTelegramMessage(ctx, "goal:fix-7-1"); err != nil || !yes {
		t.Fatal(yes, err)
	}
	key := fmt.Sprintf("input:g/t:%d", maestro)
	if yes, err := s.HasTelegramMessage(ctx, key); err != nil || yes {
		t.Fatal(yes, err)
	}
	if err := b.notify(ctx, s); err != nil {
		t.Fatal(err)
	}
	if len(api.sends) != 1 || !strings.HasPrefix(api.sends[0]["text"].(string), "❓ T-5 | task") || api.sends[0]["reply_markup"] == nil {
		t.Fatal(api.sends)
	}
	if yes, err := s.HasTelegramMessage(ctx, key); err != nil || !yes {
		t.Fatal(yes, err)
	}
}

func TestTelegramRebindKeepsIncidentKeys(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramAsked(t, s)
	telegramEscalate(t, s)
	telegramBind(t, b, s)
	ctx := context.Background()
	if err := b.notify(ctx, s); err != nil {
		t.Fatal(err)
	}
	// Rebinding another chat keeps incident rows and does not send old questions.
	if _, _, err := b.action(ctx, "/telegram/token", []byte(`{"token":"new-token"}`), s); err != nil {
		t.Fatal(err)
	}
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 77, Type: "private"}}})
	if _, _, err := b.action(ctx, "/telegram/bind", []byte(`{"chat_id":77}`), s); err != nil {
		t.Fatal(err)
	}
	if err := b.notify(ctx, s); err != nil || len(api.sends) != 1 {
		t.Fatal(err, api.sends)
	}
	if _, found, err := s.TelegramQuestion(ctx, 77, 1); err != nil || found {
		t.Fatal(found, err)
	}
}

func TestTelegramNotifiesOnce(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := seedRun(t, s, "implement", 1)
	if err := s.FinishRun(context.Background(), id, "failed", graph.GateFailed, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
	telegramEscalate(t, s)
	ctx := context.Background()
	candidates, err := telegramCandidates(ctx, s, b.project)
	if err != nil || len(candidates) != 2 {
		t.Fatal(candidates, err)
	}
	api.status = 500
	if err := b.notify(ctx, s); err == nil {
		t.Fatal("send failure accepted")
	}
	if yes, err := s.HasTelegramMessage(ctx, candidates[0].key); err != nil || yes {
		t.Fatal(yes, err)
	}
	api.status = 0
	for i := 0; i < 2; i++ {
		if err := b.notify(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if len(api.sends) != 2 || !strings.HasPrefix(api.sends[0]["text"].(string), "⛔ T-5 | task") {
		t.Fatal(api.sends)
	}
	// Closed goals cannot generate fresh task notifications.
	if _, err := s.CloseGoal(ctx, "g", "closed", "human"); err != nil {
		t.Fatal(err)
	}
	notices, err := telegramCandidates(ctx, s, b.project)
	if err != nil || len(notices) != 0 {
		t.Fatal(notices, err)
	}
}

func TestTelegramReplyAnswersTask(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ref, id := telegramAsked(t, s)
	telegramEscalate(t, s)
	ctx := context.Background()
	if err := b.notify(ctx, s); err != nil {
		t.Fatal(err)
	}
	sent := len(api.sends)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	b.wake = listener.Addr().String()
	m := &telegramMessage{Chat: telegramChat{ID: 42}, Text: "A로 진행", Reply: &struct {
		ID int64 `json:"message_id"`
	}{1}}
	b.accept(ctx, s, b.session, telegramUpdate{Message: m})
	_ = listener.(*net.TCPListener).SetDeadline(time.Now().Add(3 * time.Second))
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal("missing answer wake:", err)
	}
	conn.Close()
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != graph.ReadyStatus {
		t.Fatal(task, err)
	}
	events, err := s.Events(ctx, id)
	if err != nil || len(events) != 1 {
		t.Fatal(events, err)
	}
	if !strings.Contains(events[0].Payload, `"by":"human"`) || !strings.Contains(events[0].Payload, "A로 진행") {
		t.Fatal(events)
	}
	if api.sends[sent]["text"] != "답변을 기록했습니다" {
		t.Fatal(api.sends)
	}
	b.accept(ctx, s, b.session, telegramUpdate{Message: m})
	if !strings.HasPrefix(api.sends[sent+1]["text"].(string), "이미 처리됨:") {
		t.Fatal(api.sends)
	}
	events, _ = s.Events(ctx, id)
	if len(events) != 1 {
		t.Fatal(events)
	}
	m.Reply.ID = 999
	b.accept(ctx, s, b.session, telegramUpdate{Message: m})
	if !strings.HasPrefix(api.sends[sent+2]["text"].(string), "엔진이 꺼져 있어 담당자가 없습니다") {
		t.Fatal(api.sends)
	}
}

func TestTelegramNotifiesMaestroDecision(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"answer", "escalate", "retry"} {
		t.Run(action, func(t *testing.T) {
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			ref, _ := telegramAsked(t, s)
			id := seedRun(t, s, "maestro", 1)
			ctx := context.Background()
			if action == "answer" {
				if err := s.Answer(ctx, ref, "설계대로 진행\n결정 상세", "maestro"); err != nil {
					t.Fatal(err)
				}
			}
			raw := fmt.Sprintf(`{"action":%q,"text":"설계대로 진행\n결정 상세","reason":"사람 선택"}`, action)
			if err := s.FinishRun(ctx, id, "succeeded", "", raw, store.Usage{}, time.Now()); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				if err := b.notify(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			key := fmt.Sprintf("decision:g/t:%d", id)
			has, err := s.HasTelegramMessage(ctx, key)
			if err != nil || has != (action == "answer") {
				t.Fatal(has, err)
			}
			checkTelegramDecision(t, b, s, api, action, id)
		})
	}
}

func checkTelegramDecision(t *testing.T, b *telegramBot, s *store.Store, api *telegramFixture, action string, id int64) {
	ctx := context.Background()
	d, err := consoleSnapshot(ctx, s, b.project)
	if err != nil {
		t.Fatal(err)
	}
	decisions := 0
	for _, n := range d.Inbox {
		if n["kind"] == "decision" {
			decisions++
			if n["title"] != "🧭 Maestro 결정" || n["text"] != "설계대로 진행" {
				t.Fatal(n)
			}
		}
	}
	if action == "answer" {
		if decisions != 1 || len(api.sends) != 1 || !strings.Contains(api.sends[0]["text"].(string), "이의가 있으면 UI의 지시(tell)로 알려 주세요") {
			t.Fatal(d, api.sends)
		}
		notices, err := s.MaestroNotices(ctx, "")
		if err != nil || len(notices) != 1 || notices[0].RunID != id || notices[0].Text != "설계대로 진행\n결정 상세" {
			t.Fatal(notices, err)
		}
	} else if decisions != 0 {
		t.Fatal(d)
	}
}
