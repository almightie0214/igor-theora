package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestTelegramNotificationKeysAndText(t *testing.T) {
	t.Parallel()
	ref := graph.TaskRef{GoalID: "g", ID: "t"}
	task := graph.Task{GoalID: "g", ID: "t", Title: "Title", Attempt: 3, Status: graph.Blocked, BlockedReason: "gate_failed: details"}
	n := telegramTaskNotice(task, nil)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(task.BlockedReason)))
	if n.key != "blocked:g/t:3:"+digest[:12] || n.text != "⛔ g/t Title\ngate_failed: details" {
		t.Fatal(n)
	}
	task.BlockedReason = "needs_input: " + strings.Repeat("질", 3600)
	n = telegramTaskNotice(task, []store.Run{{ID: 12}, {ID: 8}})
	if n.key != "input:g/t:12" || !strings.HasSuffix(n.text, "이 메시지에 답장하면 답변으로 기록됩니다") {
		t.Fatal(n)
	}
	if question := strings.Split(n.text, "\n")[1]; !utf8.ValidString(question) || utf8.RuneCountInString(question) != 3500 {
		t.Fatal("question not clipped")
	}
	ns := telegramMaestroNotices(store.MaestroNotice{Task: ref, Action: "escalate", Text: "Why", RunID: 25, Limit: true, LimitSeq: 109}, task.Title)
	if len(ns) != 2 || ns[0].key != "maestro:g/t:25" || ns[0].text != "🧭 g/t\nWhy" || ns[1].key != "limit:g/t:109" || ns[1].text != "🧭 g/t Maestro 한도 도달" {
		t.Fatal(ns)
	}
	ns = telegramMaestroNotices(store.MaestroNotice{Task: ref, Action: "answer", Text: strings.Repeat("답", 1600), RunID: 26}, task.Title)
	if len(ns) != 1 || ns[0].key != "decision:g/t:26" || utf8.RuneCountInString(strings.Split(ns[0].text, "\n")[1]) != 1500 {
		t.Fatal(ns)
	}
}

func TestTelegramReleaseUsesRecordedPRAndSkipsOpenRun(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	seedTask(t, s)
	ctx := context.Background()
	id := seedRun(t, s, "release", 1)
	for _, event := range []struct{ kind, payload string }{
		{"tool_call", `{"argv":["gh","pr","create"]}`},
		{"tool_result", `{"argv":["gh","pr","create"],"stdout":"https://example.test/pull/7\n","exit_code":0}`},
	} {
		if err := s.AppendEvent(ctx, id, event.kind, event.payload, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.notify(ctx, s); err != nil || len(api.sends) != 0 {
		t.Fatal(err, api.sends)
	}
	if err := s.FinishRun(ctx, id, "failed", "release_failed", `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := b.notify(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if len(api.sends) != 1 || !strings.Contains(api.sends[0]["text"].(string), "PR #7 https://example.test/pull/7  release_failed") {
		t.Fatal(api.sends)
	}
	if yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("release:%d", id)); err != nil || !yes {
		t.Fatal(yes, err)
	}
}

func httptestRequest(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, "http://127.0.0.1:1234"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func telegramHTTP(handler http.Handler, req *http.Request) *httptest.ResponseRecorder {
	out := httptest.NewRecorder()
	handler.ServeHTTP(out, req)
	return out
}

func TestTelegramHTTPSettingsAndGuards(t *testing.T) {
	t.Parallel()
	b, s, _ := newTelegramTest(t)
	c := newConsoleControl(b.ctx, b.project, b.wake, b.signals)
	c.telegram = b
	handler := uiHandlerControl(s, b.project, "127.0.0.1:1234", b.wake, b.signals, c)
	for _, tc := range []struct {
		path, body, origin string
		code               int
	}{
		{"/telegram/test", `{}`, "", 409},
		{"/telegram/bind", `{"chat_id":42}`, "", 409},
		{"/telegram/token", `{"token":"ok","extra":1}`, "", 400},
		{"/telegram/unbind", `{} {}`, "", 400},
		{"/telegram/unbind", `{}`, "https://foreign.test", 403},
		{"/telegram/unbind", `{}`, "null", 403},
	} {
		req := httptestRequest("POST", tc.path, tc.body)
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		out := telegramHTTP(handler, req)
		if out.Code != tc.code {
			t.Fatal(tc, out.Code, out.Body.String())
		}
	}
	b.accept(context.Background(), s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42, Type: "private", FirstName: "Tester"}}})
	settings := telegramHTTP(handler, httptestRequest("GET", "/api/settings", ""))
	if settings.Code != 200 || !strings.Contains(settings.Body.String(), `"chat_id":42`) || strings.Contains(settings.Body.String(), b.cfg.Token) {
		t.Fatal(settings.Code, settings.Body.String())
	}
	foreign := httptestRequest("GET", "/api/settings", "")
	foreign.Header.Set("Sec-Fetch-Site", "cross-site")
	if out := telegramHTTP(handler, foreign); out.Code != 403 {
		t.Fatal(out.Code)
	}
	if out := telegramHTTP(handler, httptestRequest("GET", "/telegram/unbind", "")); out.Code != 405 {
		t.Fatal(out.Code)
	}
	telegramBind(t, b, s)
	for _, path := range []string{"/telegram/test", "/telegram/unbind"} {
		out := telegramHTTP(handler, httptestRequest("POST", path, `{}`))
		if out.Code != 200 {
			t.Fatal(out.Code, out.Body.String())
		}
	}
}
