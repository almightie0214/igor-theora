package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func caseConsoleDesignAttachment(t *testing.T) {
	_, s, _, h := writeConsole(t)
	files := []store.DesignAttachment{{Name: "i.png", Mime: "image/png", Data: designImage(t)}, {Name: "n.md", Mime: "text/plain", Data: []byte("한글 <b>text</b>")}}
	chat, _, err := s.AddDesignTurn(context.Background(), 0, store.DesignTurnInput{Text: "files", Attachments: files}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	stored, err := s.DesignAttachments(context.Background(), chat)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range stored {
		path := fmt.Sprintf("http://localhost:1234/api/design/attachment/%d", a.ID)
		for _, site := range []string{"", "same-origin", "none", "cross-site", "same-site"} {
			req := httptest.NewRequest("GET", path, nil)
			req.Header.Set("Sec-Fetch-Site", site)
			r := httptest.NewRecorder()
			h.ServeHTTP(r, req)
			if site == "cross-site" || site == "same-site" {
				designStatus(t, r, 403, "forbidden")
				continue
			}
			mime := a.Mime
			if mime == "text/plain" {
				mime += "; charset=utf-8"
			}
			if r.Code != 200 || !bytes.Equal(r.Body.Bytes(), a.Data) || r.Header().Get("Content-Type") != mime || r.Header().Get("Content-Disposition") != "inline" || r.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatal(r.Code, r.Header(), r.Body)
			}
		}
	}
	for _, id := range []string{"999", "0", "bad"} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest("GET", "http://localhost:1234/api/design/attachment/"+id, nil))
		designStatus(t, r, 404, "")
	}
}

func caseConsoleDesignRegisterLocks(t *testing.T) {
	t.Run("in progress", func(t *testing.T) {
		_, s, _, h := writeConsole(t)
		chat := designProposed(t, s, issueSpec, "register", "answered")
		designStatus(t, designPost(h, "/design/send", chat, 0, "등록 g r1"), 200, `"turn":`)
		for _, text := range []string{"while locked", "등록 g r1", "초안삭제 r1"} {
			designRefused(t, h, s, chat, fmt.Sprintf(`{"chat":%d,"text":%q}`, chat, text), 409)
		}
		if _, err := s.BeginDesignRegistration(context.Background(), chat, 1); !errors.Is(err, store.ErrDesignTurnPending) {
			t.Fatal(err)
		}
	})
	t.Run("stale without goal", func(t *testing.T) {
		dir, s, _, _ := writeConsole(t)
		chat := designProposed(t, s, issueSpec, "register", "answered")
		designOldDecision(t, dir, s, chat)
		designStatus(t, designPost(designFresh(dir, s), "/design/send", chat, 0, "등록 g r1"), 200, `"turn":`)
		stored, turns := designDecisionChat(t, s, chat)
		if stored.GoalID != "" || stored.RegisteringRevision != nil || len(turns) != 3 || turns[1].Answer == "Goal 등록을 처리하고 있습니다." {
			t.Fatal(stored, turns)
		}
		if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
			t.Fatal(err)
		}
	})
	for _, same := range []bool{true, false} {
		t.Run(fmt.Sprintf("stale duplicate same=%t", same), func(t *testing.T) {
			dir, s, _, h := writeConsole(t)
			card := issueSpec
			if !same {
				card = strings.Replace(card, "Design", "different", 1)
			}
			designStatus(t, consolePost(h, "/goal/add", card), 200, "")
			chat := designProposed(t, s, issueSpec, "register", "answered")
			designOldDecision(t, dir, s, chat)
			designStatus(t, designPost(designFresh(dir, s), "/design/send", chat, 0, "등록 g r1"), 200, `"turn":`)
			stored, _ := designDecisionChat(t, s, chat)
			if stored.GoalID != "" || stored.RegisteringRevision != nil {
				t.Fatal(stored)
			}
			assertDesignGoal(t, s, card)
		})
	}
	t.Run("stale send", func(t *testing.T) {
		dir, s, _, _ := writeConsole(t)
		chat := designDraft(t, s, issueSpec)
		if _, err := s.BeginDesignRegistration(context.Background(), chat, 1); err != nil {
			t.Fatal(err)
		}
		designStatus(t, designPost(designFresh(dir, s), "/design/send", chat, 0, "new message"), 200, "")
		designUnlocked(t, s, chat)
	})
}

func caseConsoleDesignSend(t *testing.T) {
	_, s, c, h := writeConsole(t)
	wakes := 0
	c.wakeSettings = func(string) { wakes++ }
	snapshot := designRead(t, h, "/api/snapshot")
	if snapshot["engine"].(map[string]any)["state"] != "stopped" {
		t.Fatal(snapshot)
	}
	r := designPost(h, "/design/send", 0, 0, "첫 메시지")
	designStatus(t, r, 200, "")
	var ids struct{ Chat, Turn int64 }
	if err := json.Unmarshal(r.Body.Bytes(), &ids); err != nil {
		t.Fatal(err)
	}
	if ids.Chat == 0 || ids.Turn == 0 || wakes != 1 {
		t.Fatal(ids, wakes)
	}
	stored, turns, err := s.DesignChat(context.Background(), ids.Chat)
	if err != nil || !stored.Pending || turns[0].Text != "첫 메시지" {
		t.Fatal(stored, turns, err)
	}
	designStatus(t, designPost(h, "/design/send", ids.Chat, 0, "again"), 409, "설계자가 답하는 중입니다")
	for _, text := range []string{"", "  ", strings.Repeat("x", 32769), strings.Repeat("가", 10923)} {
		designStatus(t, designPost(h, "/design/send", 0, 0, text), 400, "")
	}
	chat := designDraft(t, s, issueSpec)
	if _, err := s.BeginDesignRegistration(context.Background(), chat, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishDesignRegistration(context.Background(), chat, "g", time.Now()); err != nil {
		t.Fatal(err)
	}
	designStatus(t, designPost(h, "/design/send", chat, 0, "again"), 409, "이미 등록된 대화")
	if wakes != 1 {
		t.Fatal("rejected send woke engine", wakes)
	}
	req := httptest.NewRequest("POST", "http://localhost:1234/design/send", strings.NewReader(`{"chat":0,"text":"no"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	r = httptest.NewRecorder()
	h.ServeHTTP(r, req)
	designStatus(t, r, 403, "forbidden")
	designStatus(t, consolePost(h, "/design/send", `{"chat":0,"text":"x","extra":1}`), 400, "")
	t.Run("models", testDesignSendModels)
	t.Run("attachments", testDesignSendFiles)
}

func assertDesignGoal(t *testing.T, s *store.Store, card string) {
	goal, tasks, _, err := graph.ParseGoalSpec([]byte(card))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Goal(context.Background(), goal.ID)
	if err != nil || got.Design != goal.Design || got.Spec != goal.Spec {
		t.Fatal(got, err)
	}
	gotTasks, err := s.Tasks(context.Background(), goal.ID)
	if err != nil || len(gotTasks) != len(tasks) {
		t.Fatal(gotTasks, err)
	}
	if gotTasks[0].ID != tasks[0].ID || gotTasks[0].Title != tasks[0].Title || gotTasks[0].Spec != tasks[0].Spec || !reflect.DeepEqual(gotTasks[0].Touches, tasks[0].Touches) {
		t.Fatal(gotTasks, tasks)
	}
}

func designAnswered(t *testing.T, s *store.Store, turn int64, failed bool) int64 {
	ctx := context.Background()
	at := time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	status, failure := "succeeded", graph.Failure("")
	if failed {
		status, failure = "failed", graph.NoSubmit
	}
	if err = s.FinishRun(ctx, run, status, failure, "", store.Usage{Input: 100, CachedInput: 60, Output: 13}, at); err != nil {
		t.Fatal(err)
	}
	if failed {
		err = s.FailDesignTurn(ctx, turn, run, "설계자가 답하지 못했습니다 (no_submit).", store.DesignTurnMeta{})
	} else {
		err = s.AnswerDesignTurn(ctx, turn, run, "답과 **초안**", store.DesignTurnMeta{AnsweredModel: "codex/answer", ContextUsed: 100, ContextWindow: 200000}, at)
	}
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func designDraft(t *testing.T, s *store.Store, card string) int64 {
	ctx := context.Background()
	at := time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "새로운 설계"}, at)
	if err != nil {
		t.Fatal(err)
	}
	designAnswered(t, s, turn, false)
	r, err := s.SaveDesignDraft(ctx, chat, []byte(card), at)
	if err != nil || r != 1 {
		t.Fatal(r, err)
	}
	return chat
}

func designFresh(project string, s *store.Store) http.Handler {
	signals := newConsoleSignals()
	c := newConsoleControl(context.Background(), project, "127.0.0.1:1", signals)
	c.issues = testIssues()
	return uiHandlerControl(s, project, "127.0.0.1:1234", c.wake, signals, c)
}

func designImage(t *testing.T) []byte {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func designPost(h http.Handler, path string, chat, revision int64, text string) *httptest.ResponseRecorder {
	var body []byte
	if path == "/design/send" {
		body, _ = json.Marshal(map[string]any{"chat": chat, "text": text})
	} else {
		body, _ = json.Marshal(map[string]any{"chat": chat, "revision": revision})
	}
	return consolePost(h, path, string(body))
}

func designRead(t *testing.T, h http.Handler, path string) map[string]any {
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", "http://localhost:1234"+path, nil))
	designStatus(t, r, 200, "")
	var value map[string]any
	if err := json.Unmarshal(r.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func designStatus(t *testing.T, r *httptest.ResponseRecorder, code int, text string) {
	if r.Code != code || !strings.Contains(r.Body.String(), text) {
		t.Fatalf("got %d %s; want %d %q", r.Code, r.Body, code, text)
	}
}

func designUnlocked(t *testing.T, s *store.Store, chat int64) {
	c, _, err := s.DesignChat(context.Background(), chat)
	if err != nil || c.GoalID != "" || c.RegisteringRevision != nil {
		t.Fatal(c, err)
	}
}

func testDesignSendFiles(t *testing.T) {
	_, s, _, h := writeConsole(t)
	png := designImage(t)
	text := []byte(strings.Repeat("x", 70000))
	files := []map[string]any{{"name": "image.png", "mime": "image/png", "data": png}, {"name": "note.md", "mime": "text/plain", "data": text}}
	body, err := json.Marshal(map[string]any{"text": "files", "attachments": files})
	if err != nil {
		t.Fatal(err)
	}
	if len(body) <= 65536 {
		t.Fatal("fixture must exceed 64 KiB")
	}
	r := consolePost(h, "/design/send", string(body))
	designStatus(t, r, 200, "")
	var ids struct{ Chat, Turn int64 }
	if err := json.Unmarshal(r.Body.Bytes(), &ids); err != nil {
		t.Fatal(err)
	}
	stored, err := s.DesignAttachments(context.Background(), ids.Chat)
	if err != nil || len(stored) != 2 || !bytes.Equal(stored[0].Data, png) || !bytes.Equal(stored[1].Data, text) {
		t.Fatal(stored, err)
	}
	api := designRead(t, h, fmt.Sprintf("/api/design/%d", ids.Chat))["turns"].([]any)[0].(map[string]any)
	infos := api["attachments"].([]any)
	for i, raw := range infos {
		got := raw.(map[string]any)
		a := stored[i]
		want := map[string]any{"id": float64(a.ID), "name": a.Name, "mime": a.Mime, "size": float64(len(a.Data))}
		if !reflect.DeepEqual(got, want) {
			t.Fatal(got, want)
		}
	}
	if len(infos) != 2 {
		t.Fatal(infos)
	}
	for _, path := range []string{"/design/register", "/settings/limits", "/goal/add"} {
		designStatus(t, consolePost(h, path, string(body)), 400, "JSON body exceeds 64 KiB")
	}
	files[0]["mime"] = "image/jpeg"
	body, err = json.Marshal(map[string]any{"text": "mismatch", "attachments": files})
	if err != nil {
		t.Fatal(err)
	}
	designStatus(t, consolePost(h, "/design/send", string(body)), 400, "image MIME does not match data")
	designStatus(t, consolePost(h, "/design/send", `{"text":"bad","attachments":[{"name":"n","mime":"text/plain","data":"!"}]}`), 400, "")
	designStatus(t, consolePost(h, "/design/send", `{"text":"too big"}`+strings.Repeat(" ", 16*1024*1024)), 400, "JSON body exceeds 16384 KiB")
	chats, err := s.DesignChats(context.Background())
	if err != nil || len(chats) != 1 {
		t.Fatal(chats, err)
	}
}

func testDesignSendModels(t *testing.T) {
	entry := func(window int) string {
		return fmt.Sprintf(`{"provider":"codex","model":"chosen","effort":"high","context_tokens":%d}`, window)
	}
	for _, tc := range []struct {
		name, roles, model, effort string
		catalog, want, code        int
	}{
		{"catalog", `{}`, "chosen", "xhigh", 345678, 345678, 200},
		{"designer wins", `{"designer":[` + entry(234567) + `]}`, "chosen", "high", 345678, 234567, 200},
		{"other roles minimum", `{"designer":[{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}],"implementer":[` + entry(1000000) + `],"reviewer":[` + entry(200000) + `]}`, "chosen", "low", 0, 200000, 200},
		{"catalog before other roles", `{"reviewer":[` + entry(200000) + `]}`, "chosen", "medium", 345678, 345678, 200},
		{"built in", `{}`, "gpt-6.1-sol", "high", 0, 1050000, 200},
		{"unlisted", `{}`, "outside", "high", 345678, 0, 400},
		{"unknown window", `{}`, "chosen", "high", 0, 0, 400},
		{"invalid effort", `{}`, "chosen", "invalid", 345678, 0, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, s, c, h := writeConsole(t)
			writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `{"roles":`+tc.roles+`}`)
			c.models = func(context.Context, string, string) (consoleModelList, error) {
				caps := map[string]codex.ModelCapabilities{"chosen": {ReasoningEfforts: []string{"low", "medium", "high", "xhigh"}}}
				return consoleModelList{IDs: []string{"chosen"}, Catalog: map[string]int{"chosen": tc.catalog}, Capabilities: caps}, nil
			}
			body, err := json.Marshal(map[string]any{"text": "model test", "model": map[string]string{"provider": "codex", "model": tc.model, "effort": tc.effort}})
			if err != nil {
				t.Fatal(err)
			}
			r := consolePost(h, "/design/send", string(body))
			designStatus(t, r, tc.code, "")
			if tc.code == 400 {
				if tc.name == "unknown window" {
					designStatus(t, r, 400, "이 모델의 컨텍스트 창을 모릅니다. 설정에서 컨텍스트 창을 적으세요")
				}
				chats, err := s.DesignChats(context.Background())
				if err != nil || len(chats) != 0 {
					t.Fatal(chats, err)
				}
				return
			}
			var ids struct{ Chat, Turn int64 }
			if err := json.Unmarshal(r.Body.Bytes(), &ids); err != nil {
				t.Fatal(err)
			}
			_, turns, err := s.DesignChat(context.Background(), ids.Chat)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(turns[0].Model), &got); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{"provider": "codex", "model": tc.model, "effort": tc.effort, "context_tokens": float64(tc.want)}
			if !reflect.DeepEqual(got, want) {
				t.Fatal(got, want)
			}
			api := designRead(t, h, fmt.Sprintf("/api/design/%d", ids.Chat))["turns"].([]any)[0].(map[string]any)
			if !reflect.DeepEqual(api["model"], want) {
				t.Fatal(api)
			}
		})
	}
	_, _, c, h := writeConsole(t)
	c.models = func(_ context.Context, _, provider string) (consoleModelList, error) {
		model := map[string]string{"codex": "gpt-6.1-sol", "xai": "grok-4.7", "claude": "claude-opus-5"}[provider]
		return consoleModelList{IDs: []string{model}, Capabilities: map[string]codex.ModelCapabilities{model: {ReasoningEfforts: []string{"low", "high"}}}}, nil
	}
	for _, model := range []string{`{"provider":"codex","model":"gpt-6.1-sol","effort":"high","context_tokens":1}`, `{"provider":"xai","model":"grok-4.7","effort":"medium"}`, `{"provider":"claude","model":"claude-opus-5","effort":"xhigh"}`, `{"provider":"bad","model":"m","effort":"high"}`} {
		designStatus(t, consolePost(h, "/design/send", `{"text":"no","model":`+model+`}`), 400, "")
	}
}
