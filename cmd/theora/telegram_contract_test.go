package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func (b *telegramBot) notify(ctx context.Context, s *store.Store) error {
	if more, err := b.notifyHome(ctx, s); err != nil || !more {
		return err
	}
	_, err := b.notifyProject(ctx, s, telegramNoticeSource(b.project))
	return err
}

func caseTelegramBindOnlyPendingPrivateChat(t *testing.T) {
	testHome(t)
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

func caseTelegramConfigurationRoundTrip(t *testing.T) {
	testHome(t)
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

func caseTelegramIgnoresOtherChats(t *testing.T) {
	testHome(t)
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	for _, kind := range []string{"private", "group", "supergroup", "channel"} {
		for _, text := range []string{"/status", "/help", "answer"} {
			b.accept(context.Background(), s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 99, Type: kind}, Text: text, Reply: &telegramMessage{ID: 1}}})
		}
	}
	if len(api.sends) != 0 || b.public()["pending"] != nil {
		t.Fatal(api.sends, b.public())
	}
}

func caseTelegramNotifiesOnce(t *testing.T) {
	testHome(t)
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

	if _, err := s.CloseGoal(ctx, "g", "closed", "human"); err != nil {
		t.Fatal(err)
	}
	notices, err := telegramCandidates(ctx, s, b.project)
	if err != nil || len(notices) != 0 {
		t.Fatal(notices, err)
	}
}

func caseTelegramReplyAnswersTask(t *testing.T) {
	testHome(t)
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
	m := &telegramMessage{Chat: telegramChat{ID: 42}, Text: "A로 진행", Reply: &telegramMessage{ID: 1}}
	b.accept(ctx, s, b.session, telegramUpdate{Message: m})
	conn := acceptTestConnection(t, listener)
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
	if !strings.HasPrefix(api.sends[sent+2]["text"].(string), lang.Text(lang.Current(), "엔진이 꺼져 있어 보고자가 없습니다\n")) {
		t.Fatal(api.sends)
	}
}

// A held send runs outside the settings lock, so settings still answer and a reply waits for that record.
func caseTelegramSettingsDuringSend(t *testing.T) {
	testHome(t)
	t.Run("settings answer during a held send", telegramSettingsDuringSend)
	t.Run("reply waits for the record", telegramReplyWaitsForRecord)
	t.Run("unbind cancels the held send", telegramUnbindCancelsSend)
	t.Run("late failure keeps token rejection", telegramRejectedDuringSend)
}

type telegramHeld struct {
	t              *testing.T
	b              *telegramBot
	s              *store.Store
	api            *telegramFixture
	session, ctx   context.Context
	run            int64
	hold           *telegramHold
	done           chan error
	question, goal string
}

// A Goal finished after binding keeps its notice unseeded, so a cancelled pass still has a second candidate to leave alone.
func telegramHoldCandidate(t *testing.T, more bool) *telegramHeld {
	hello := telegramCandidate(t, more)
	hello.start()
	return hello
}

func telegramCandidate(t *testing.T, more bool) *telegramHeld {
	b, s, api := newTelegramTest(t)
	_, run := telegramAsked(t, s)
	maestro := telegramEscalate(t, s)
	telegramBind(t, b, s)
	if more {
		seedStatusFixGoal(t, s, "done")
	}
	hold := api.holdSends()
	_, session, _ := b.sendSession()
	return &telegramHeld{t: t, b: b, s: s, api: api, session: session, ctx: contractContext(t), run: run, hold: hold, done: make(chan error, 1), question: fmt.Sprintf("input:g/t:%d", maestro), goal: "goal:fix-7-1"}
}

func (hello *telegramHeld) start() {
	hello.t.Cleanup(func() {
		hello.api.releaseSends(hello.hold)
		for range hello.done {
		}
	})
	go func() {
		defer close(hello.done)
		hello.done <- hello.b.notify(hello.ctx, hello.s)
	}()
	telegramWait(hello.t, hello.ctx, hello.hold.entered, "the notification send")
}

// Fails the case at the test deadline rather than waiting past it.
func telegramWait[T any](t *testing.T, ctx context.Context, ch <-chan T, what string) T {
	select {
	case value := <-ch:
		return value
	case <-ctx.Done():
		t.Fatalf("%s did not arrive before the test deadline", what)
		var none T
		return none
	}
}

func (hello *telegramHeld) finish() error {
	hello.api.releaseSends(hello.hold)
	return telegramWait(hello.t, hello.ctx, hello.done, "the notification pass")
}

func (hello *telegramHeld) recorded(key string) bool {
	yes, err := hello.s.HasTelegramMessage(hello.ctx, key)
	if err != nil {
		hello.t.Fatal(err)
	}
	return yes
}

func telegramSettingsDuringSend(t *testing.T) {
	testHome(t)
	hello := telegramHoldCandidate(t, false)
	public := make(chan consoleRow, 1)
	go func() { public <- hello.b.public() }()
	if row := telegramWait(t, hello.ctx, public, "the settings response"); row["chat_title"] != "Tester (@tester)" || row["configured"] != true {
		t.Fatal(row)
	}
	if err := hello.finish(); err != nil {
		t.Fatal(err)
	}
	if len(hello.api.sends) != 1 || !hello.recorded(hello.question) || hello.b.public()["error"] != "" {
		t.Fatal(hello.api.sends, hello.b.public())
	}
}

type telegramReplyLock struct {
	sync.Locker
	ctx     context.Context
	entered chan struct{}
}

func (lock *telegramReplyLock) Lock() {
	select {
	case lock.entered <- struct{}{}:
	case <-lock.ctx.Done():
	}
	lock.Locker.Lock()
}

func telegramReplyWaitsForRecord(t *testing.T) {
	testHome(t)
	hello := telegramCandidate(t, false)
	entered := make(chan struct{}, 1)
	hello.b.sendMu = &telegramReplyLock{Locker: hello.b.sendMu, ctx: hello.ctx, entered: entered}
	hello.start()
	telegramWait(t, hello.ctx, entered, "the notification lock")
	// Keep only the original request held, so an unordered reply can finish before its record exists.
	hello.api.mu.Lock()
	hello.api.hold = nil
	hello.api.mu.Unlock()
	accepted := make(chan struct{})
	ctx, cancel := context.WithCancel(hello.ctx)
	t.Cleanup(func() {
		cancel()
		hello.api.releaseSends(hello.hold)
		<-accepted
	})
	m := &telegramMessage{ID: 7, Chat: telegramChat{ID: 42}, Text: "A로 진행", Reply: &telegramMessage{ID: 1, Text: "❓ T-5 | task"}}
	go func() {
		hello.b.accept(ctx, hello.s, hello.session, telegramUpdate{Message: m})
		close(accepted)
	}()
	select {
	case <-entered:
	case <-accepted:
	case <-hello.ctx.Done():
		t.Fatal(hello.ctx.Err())
	}
	if err := hello.finish(); err != nil {
		t.Fatal(err)
	}
	telegramWait(t, hello.ctx, accepted, "the reply handler")
	telegramCheckHumanAnswer(t, hello.s, graph.TaskRef{GoalID: "g", ID: "t"}, hello.run)
	briefing, err := hello.s.HasBriefing(hello.ctx, 42, 7)
	if err != nil || briefing {
		t.Fatal(briefing, err)
	}
	if len(hello.api.sends) != 2 || hello.api.sends[1]["text"] != "답변을 기록했습니다" {
		t.Fatal(hello.api.sends)
	}
}

// An in-flight unbind cancels the send; the cancellation is not an API failure.
func telegramUnbindCancelsSend(t *testing.T) {
	testHome(t)
	hello := telegramHoldCandidate(t, true)
	unbound := make(chan error, 1)
	go func() {
		_, code, err := hello.b.action(hello.ctx, "/telegram/unbind", []byte(`{}`), hello.s)
		if code != 200 && err == nil {
			err = fmt.Errorf("unbind status: %d", code)
		}
		unbound <- err
	}()
	if err := telegramWait(t, hello.ctx, unbound, "unbind"); err != nil {
		t.Fatal(err)
	}
	if err := telegramWait(t, hello.ctx, hello.done, "the notification pass"); err != nil {
		t.Fatal(err)
	}
	telegramWait(t, hello.ctx, hello.hold.cancelled, "request cancellation")
	if len(hello.api.sends) != 0 || hello.recorded(hello.goal) || hello.recorded(hello.question) || hello.b.public()["error"] != "" {
		t.Fatal(hello.api.sends, hello.b.public())
	}
}

// A late polling or send error must not replace the token-rejection problem.
func telegramRejectedDuringSend(t *testing.T) {
	testHome(t)
	hello := telegramHoldCandidate(t, true)
	hello.b.mu.Lock()
	hello.b.apiFailure(hello.session, &telegramAPIError{401})
	hello.b.apiFailure(hello.session, &telegramAPIError{500})
	hello.b.mu.Unlock()
	if err := hello.finish(); err != nil {
		t.Fatal(err)
	}
	if len(hello.api.sends) != 1 || !hello.recorded(hello.goal) || hello.recorded(hello.question) || hello.b.public()["error"] != "토큰 거부" {
		t.Fatal(hello.api.sends, hello.b.public())
	}
}

func caseTelegramSeedsWithoutSending(t *testing.T) {
	testHome(t)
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

func newTelegramTest(t *testing.T) (*telegramBot, *store.Store, *telegramFixture) {
	dir, s := projectStore(t)
	api := &telegramFixture{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api.mu.Lock()
		api.calls++
		status := api.status
		api.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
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
			if !api.holdSend(r.Context()) {
				return
			}
			api.mu.Lock()
			api.sends = append(api.sends, input)
			id := len(api.sends)
			api.mu.Unlock()
			fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d}}`, id)
		default:
			t.Errorf("unexpected Telegram path: %s", r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	b := newTelegram(ctx, dir, testWakeAddress(t), server.URL, newConsoleSignals(ctx))
	_, code, err := b.action(ctx, "/telegram/token", []byte(`{"token":"secret-test-token"}`), s)
	if code != 200 || err != nil {
		t.Fatal(code, err)
	}
	return b, s, api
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

func telegramBind(t *testing.T, b *telegramBot, s *store.Store) {
	b.accept(context.Background(), s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42, Type: "private", FirstName: "Tester", Username: "tester"}, Text: "hello"}})
	_, code, err := b.action(context.Background(), "/telegram/bind", []byte(`{"chat_id":42}`), s)
	if code != 200 || err != nil {
		t.Fatal(code, err)
	}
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

type telegramFixture struct {
	mu     sync.Mutex
	sends  []consoleRow
	status int
	calls  int
	hold   *telegramHold
}

type telegramHold struct {
	entered, release, cancelled chan struct{}
	enter, done, cancel         sync.Once
}

// holdSends pauses sendMessage until releaseSends or the end of the request.
func (api *telegramFixture) holdSends() *telegramHold {
	hold := &telegramHold{entered: make(chan struct{}), release: make(chan struct{}), cancelled: make(chan struct{})}
	api.mu.Lock()
	api.hold = hold
	api.mu.Unlock()
	return hold
}

func (api *telegramFixture) releaseSends(hold *telegramHold) {
	hold.done.Do(func() { close(hold.release) })
	api.mu.Lock()
	if api.hold == hold {
		api.hold = nil
	}
	api.mu.Unlock()
}

// The first send waits for release or the end of its request; one that ends is dropped.
func (api *telegramFixture) holdSend(ctx context.Context) bool {
	api.mu.Lock()
	hold := api.hold
	api.mu.Unlock()
	if hold == nil {
		return true
	}
	hold.enter.Do(func() { close(hold.entered) })
	select {
	case <-hold.release:
		return true
	case <-ctx.Done():
		hold.cancel.Do(func() { close(hold.cancelled) })
		return false
	}
}
