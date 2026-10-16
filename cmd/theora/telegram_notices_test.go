package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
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

func TestTelegramSendsRunRequest(t *testing.T) {
	for _, long := range []bool{false, true} {
		t.Run(fmt.Sprint(long), func(t *testing.T) {
			b, s, api := newTelegramTest(t)
			ref, _ := telegramAsked(t, s)
			argv := []string{"curl", "-o", "file\nname", "https://host/" + strings.Repeat("x", 3600)}
			reason := "download asset"
			if long {
				reason = strings.Repeat("사", 1000)
			}
			request := newRunRequest(t, s, ref, argv, reason)
			// Binding must not seed requests as already sent.
			telegramBind(t, b, s)
			for range 2 {
				if err := b.notify(b.ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			key := fmt.Sprintf("request:g/t:%d", request.Seq)
			if yes, err := s.HasTelegramMessage(b.ctx, key); err != nil || !yes {
				t.Fatal(yes, err)
			}
			var text string
			count := 0
			for _, sent := range api.sends {
				if strings.HasPrefix(sent["text"].(string), "🔧") {
					text = sent["text"].(string)
					count++
				}
			}
			if count != 1 {
				t.Fatal(api.sends)
			}
			raw, _ := json.Marshal(argv)
			if long {
				if text != telegramRunConsole || strings.Contains(text, string(raw)) {
					t.Fatal(text)
				}
			} else if text != fmt.Sprintf("🔧 T-4 | task\n%s\n%s\n%s", raw, reason, telegramRunInstructions) {
				t.Fatal("request was altered or clipped", text)
			}
		})
	}
}

func TestTelegramNotificationKeysAndText(t *testing.T) {
	t.Parallel()
	ref := graph.TaskRef{GoalID: "g", ID: "t"}
	task := graph.Task{GoalID: "g", ID: "t", Title: "Title", Attempt: 3, Status: graph.Blocked, BlockedReason: "gate_failed: details", Seq: 4}
	n := telegramTaskNotice(task, nil, "")
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(task.BlockedReason)))
	if n.key != "blocked:g/t:3:"+digest[:12] || n.text != "⛔ T-4 | Title\ngate_failed: details" {
		t.Fatal(n)
	}
	t.Run("question body", func(t *testing.T) {
		task := task
		task.BlockedReason = "needs_input: " + strings.Repeat("질", 3600)
		n := telegramTaskNotice(task, []store.Run{{ID: 12}, {ID: 8}}, "")
		if n.key != "input:g/t:12" || !strings.HasSuffix(n.text, "이 메시지에 답장하면 답변으로 기록됩니다") {
			t.Fatal(n)
		}
		if question := strings.Split(n.text, "\n")[1]; !utf8.ValidString(question) || utf8.RuneCountInString(question) != 3500 {
			t.Fatal("question not clipped")
		}
		n = telegramTaskNotice(task, []store.Run{{ID: 12}}, "사유")
		if n.key != "input:g/t:12" || n.text != "❓ T-4 | Title\n사유\n이 메시지에 답장하면 답변으로 기록됩니다" {
			t.Fatal(n)
		}
		longReason := strings.Repeat("사", 3600)
		if n = telegramTaskNotice(task, nil, longReason); !strings.Contains(n.text, longReason) {
			t.Fatal("escalate reason clipped before sending")
		}
	})
	t.Run("maestro escalation and limit", func(t *testing.T) {
		task := task
		task.BlockedReason = "needs_input: question"
		maestro := store.MaestroNotice{Task: ref, Action: "escalate", Text: "Why", RunID: 25, Limit: true, LimitSeq: 109}
		ns := telegramMaestroNotices(maestro, task)
		if len(ns) != 1 || ns[0].key != "limit:g/t:109" || ns[0].text != "🧭 g/t Maestro 한도 도달" {
			t.Fatal(ns)
		}
		maestro.Limit = false
		if ns = telegramMaestroNotices(maestro, task); len(ns) != 0 {
			t.Fatal(ns)
		}
		task.BlockedReason = "gate_failed: details"
		maestro.Limit = true
		ns = telegramMaestroNotices(maestro, task)
		if len(ns) != 2 || ns[0].key != "maestro:g/t:25" || ns[0].text != "🧭 g/t\nWhy" || ns[1].key != "limit:g/t:109" || ns[1].text != "🧭 g/t Maestro 한도 도달" {
			t.Fatal(ns)
		}
	})
	task.BlockedReason = "needs_input: question"
	ns := telegramMaestroNotices(store.MaestroNotice{Task: ref, Action: "answer", Text: strings.Repeat("답", 1600), RunID: 26}, task)
	if len(ns) != 1 || ns[0].key != "decision:g/t:26" || utf8.RuneCountInString(strings.Split(ns[0].text, "\n")[1]) != 1500 {
		t.Fatal(ns)
	}
}

func TestTelegramNotifiesConsultDecision(t *testing.T) {
	t.Parallel()
	for _, order := range []string{"before next", "next running", "next finished"} {
		t.Run(order, func(t *testing.T) {
			t.Parallel()
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			telegramAsked(t, s)
			origin := noticeDesignerEscalate(t, s)
			id := startNoticeConsult(t, s, origin)
			finishNoticeConsult(t, s, id)
			if order != "before next" {
				next := seedRun(t, s, "maestro", 1)
				if order == "next finished" {
					if err := s.FinishRun(b.ctx, next, "succeeded", "", `{"action":"reply","text":"Applied"}`, store.Usage{}, time.Now()); err != nil {
						t.Fatal(err)
					}
				}
			}
			for range 2 {
				if err := b.notify(b.ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			if len(api.sends) != 1 || !strings.Contains(api.sends[0]["text"].(string), "🧭 설계자 결정 T-4 | task\n설계대로 경로 추가\n근거 §2\n이의가 있으면 UI의 지시(tell)로 알려 주세요") {
				t.Fatal(api.sends)
			}
			if yes, err := s.HasTelegramMessage(b.ctx, fmt.Sprintf("consult:g/t:%d", id)); err != nil || !yes {
				t.Fatal(yes, err)
			}
		})
	}
}

func TestTelegramWaitsForConsult(t *testing.T) {
	t.Parallel()
	for _, question := range []bool{false, true} {
		t.Run(fmt.Sprint(question), func(t *testing.T) {
			t.Parallel()
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			if question {
				telegramAsked(t, s)
			} else {
				telegramGateBlocked(t, s)
			}
			origin := noticeDesignerEscalate(t, s)
			if err := b.notify(b.ctx, s); err != nil || len(api.sends) != 0 {
				t.Fatal(err, api.sends)
			}
			id := startNoticeConsult(t, s, origin)
			if err := b.notify(b.ctx, s); err != nil || len(api.sends) != 0 {
				t.Fatal(err, api.sends)
			}
			if err := s.FinishRun(b.ctx, id, "succeeded", "", `{"action":"escalate","to":"human","reason":"User must choose"}`, store.Usage{}, time.Now()); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := b.notify(b.ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			checkTelegramConsultEscalate(t, b, s, api, id, question)
		})
	}
}

func checkTelegramConsultEscalate(t *testing.T, b *telegramBot, s *store.Store, api *telegramFixture, id int64, question bool) {
	key := fmt.Sprintf("maestro:g/t:%d", id)
	if question {
		key = fmt.Sprintf("input:g/t:%d", id)
		if len(api.sends) != 1 || !telegramSent(api, "❓ T-4 | task\nUser must choose") {
			t.Fatal(api.sends)
		}
	} else if len(api.sends) != 2 || !telegramSent(api, "🧭 g/t\nUser must choose") {
		t.Fatal(api.sends)
	}
	if telegramSent(api, "Design choice") {
		t.Fatal(api.sends)
	}
	if yes, err := s.HasTelegramMessage(b.ctx, key); err != nil || !yes {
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
