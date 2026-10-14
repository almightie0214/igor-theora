package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestTelegramBackoff(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	var offsets []int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Timeout int
			Offset  int64
			Allowed []string `json:"allowed_updates"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req.Timeout != 50 || !reflect.DeepEqual(req.Allowed, []string{"message"}) {
			t.Errorf("poll request: %+v", req)
		}
		calls++
		offsets = append(offsets, req.Offset)
		switch calls {
		case 9:
			fmt.Fprint(w, `{"ok":true,"result":[{"update_id":17,"message":{"chat":{"id":42,"type":"private","first_name":"Tester"},"text":"hello"}}]}`)
		case 11:
			w.WriteHeader(401)
		default:
			w.WriteHeader(502)
		}
	}))
	defer server.Close()
	b := newTelegram(ctx, dir, testWakeAddress(t), server.URL, newConsoleSignals())
	b.cfg.Token = "test"
	var delays []time.Duration
	ch, take, remove := b.signals.subscribe()
	defer remove()
	done := make(chan struct{})
	go func() {
		defer close(done)
		b.poll(ctx, s, func(_ context.Context, d time.Duration) error { delays = append(delays, d); return nil })
	}()
	for b.public()["error"] != "토큰 거부" {
		select {
		case <-ch:
			take()
		case <-time.After(3 * time.Second):
			t.Fatal("poll did not pause")
		}
	}
	cancel()
	<-done
	want := []time.Duration{5, 10, 20, 40, 80, 160, 300, 300, 5}
	for i := range want {
		want[i] *= time.Second
	}
	if !reflect.DeepEqual(delays, want) {
		t.Fatal(delays, want)
	}
	if offsets[9] != 18 || offsets[10] != 18 || b.public()["error"] != "토큰 거부" {
		t.Fatal(offsets, b.public())
	}
	if b.pending == nil || b.pending.ID != 42 {
		t.Fatal(b.public())
	}
	// A rejected token makes no further network requests until replacement.
	callsBefore := calls
	stopped, cancelStop := context.WithCancel(context.Background())
	cancelStop()
	b.poll(stopped, s, func(context.Context, time.Duration) error { t.Error("unexpected retry"); return nil })
	if calls != callsBefore {
		t.Fatal(calls)
	}
}

func TestTelegramPollingStopsAndReconfigures(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan string, 2)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/getMe") {
			fmt.Fprint(w, `{"ok":true,"result":{"id":1,"is_bot":true}}`)
			return
		}
		var body any
		_ = json.NewDecoder(r.Body).Decode(&body)
		entered <- r.URL.Path
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer func() { close(release); server.Close() }()
	b := newTelegram(ctx, dir, testWakeAddress(t), server.URL, newConsoleSignals())
	b.cfg.Token = "first"
	done := make(chan struct{})
	go func() { defer close(done); b.poll(ctx, s, (clock{}).Wait) }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("no long poll")
	}
	if _, _, err := b.action(ctx, "/telegram/token", []byte(`{"token":"second"}`), s); err != nil {
		t.Fatal(err)
	}
	select {
	case path := <-entered:
		if !strings.Contains(path, "second") {
			t.Fatal(path)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("old poll not canceled")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("poll not stopped")
	}
}

func TestTelegramRunControl(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	wake, accepted := quotaListener(t)
	b.wake = wake
	writeTestFile(t, filepath.Join(b.project, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	ctx := context.Background()
	for i, tc := range []struct{ command, mode, line string }{
		{"/run", store.ControlRunning, "실행 상태: 실행 중"},
		{"/stop", store.ControlDraining, "실행 상태: 종료 중"},
		{"/halt", store.ControlStopped, "실행 상태: 정지"},
	} {
		b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42}, Text: tc.command}})
		if len(api.sends) != i+1 || api.sends[i]["text"] != tc.line {
			t.Fatal(api.sends)
		}
		c, err := s.RunControl(ctx)
		if err != nil || c != (store.RunControl{Mode: tc.mode}) {
			t.Fatal(c, err)
		}
		awaitSignal(t, accepted)
	}
	if _, err := os.Stat(runtimePath(b.project, "halt")); err != nil {
		t.Fatal(err)
	}
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42}, Text: "/status"}})
	if !strings.HasPrefix(api.sends[3]["text"].(string), "실행 상태: 정지\n") {
		t.Fatal(api.sends[3])
	}
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42}, Text: "/help"}})
	for _, command := range []string{"/run:", "/stop:", "/halt:"} {
		if !strings.Contains(api.sends[4]["text"].(string), command) {
			t.Fatal(api.sends[4])
		}
	}
	checkTelegramControlErrors(t, b, s, api, accepted)
}

func checkTelegramControlErrors(t *testing.T, b *telegramBot, s *store.Store, api *telegramFixture, accepted <-chan struct{}) {
	ctx := context.Background()
	// Unauthorized chats cannot change persisted state or send a reply.
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 99}, Text: "/run"}})
	c, err := s.RunControl(ctx)
	if err != nil || c.Mode != store.ControlStopped || len(api.sends) != 5 {
		t.Fatal(c, err, api.sends)
	}
	if err := os.Remove(filepath.Join(b.project, ".theora", "data", "run.lock")); err != nil {
		t.Fatal(err)
	}
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42}, Text: "/run"}})
	if len(api.sends) != 6 || api.sends[5]["text"] != "엔진이 꺼져 있다" {
		t.Fatal(api.sends)
	}
	c, err = s.RunControl(ctx)
	if err != nil || c.Mode != store.ControlStopped {
		t.Fatal(c, err)
	}
	select {
	case <-accepted:
		t.Fatal("rejected Telegram command sent wake")
	default:
	}
}

func TestTelegramStatusMessage(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	telegramAsked(t, s)
	ctx := context.Background()
	now := time.Now()
	if err := s.SaveQuota(ctx, "codex", store.Quota{Windows: []store.QuotaWindow{{Label: "1주", UsedPercent: 88, ResetsAt: now.Add(time.Hour)}}}, now); err != nil {
		t.Fatal(err)
	}
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42}, Text: "/status"}})
	text := api.sends[0]["text"].(string)
	for _, part := range []string{"엔진 stopped", "받은편지함 1개", "T-5 어느 쪽?", "codex 1주 88.0%", "리셋", "관측"} {
		if !strings.Contains(text, part) {
			t.Fatal(part, text)
		}
	}
	for i := 0; i < 80; i++ {
		id := fmt.Sprintf("g%d", i)
		if err := s.AddGoal(ctx, graph.Goal{ID: id, Title: id}, []graph.Task{{GoalID: id, ID: "t", Title: "Task", Spec: "spec", Status: graph.ReadyStatus}}, nil); err != nil {
			t.Fatal(err)
		}
		ref := graph.TaskRef{GoalID: id, ID: "t"}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: strings.Repeat("한", 100), MaxAttempts: 1})
	}
	text, err := telegramStatus(ctx, s, b.project, now)
	if err != nil || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 4000 || !strings.Contains(text, "… 외 ") {
		t.Fatal(err, text)
	}
}

func TestTelegramTokenNeverLogged(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	var logs bytes.Buffer
	logger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(logger)
	token := "secret-test-token"
	api.status = 401
	_, code, err := b.action(context.Background(), "/telegram/token", []byte(`{"token":"secret-test-token"}`), s)
	if code != 400 || err == nil || strings.Contains(err.Error(), token) {
		t.Fatal(code, err)
	}
	control := newConsoleControl(b.ctx, b.project, b.wake, b.signals)
	control.telegram = b
	handler := uiHandlerControl(s, b.project, "127.0.0.1:1234", b.wake, b.signals, control)
	for _, body := range []string{`{"token":"secret-test-token"}`, `{"secret-test-token":true}`, `{"token":3}`, `{"token":"bad/secret-test-token"}`} {
		req := httptest.NewRequest("POST", "http://127.0.0.1:1234/telegram/token", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if strings.Contains(out.Body.String(), token) {
			t.Fatal(out.Body.String())
		}
	}
	// A transport error contains the full credential-bearing URL internally.
	b.base = "http://127.0.0.1:1"
	err = b.call(context.Background(), token, "getMe", consoleRow{}, nil)
	if err == nil || strings.Contains(err.Error(), token) {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(b.public())
	if strings.Contains(string(raw), token) || strings.Contains(logs.String(), token) {
		t.Fatal("credential exposed")
	}
}
