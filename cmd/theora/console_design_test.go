package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func designPost(h http.Handler, path string, chat, revision int64, text string) *httptest.ResponseRecorder {
	var body []byte
	if path == "/design/send" {
		body, _ = json.Marshal(map[string]any{"chat": chat, "text": text})
	} else {
		body, _ = json.Marshal(map[string]any{"chat": chat, "revision": revision})
	}
	return consolePost(h, path, string(body))
}
func designStatus(t *testing.T, r *httptest.ResponseRecorder, code int, text string) {
	if r.Code != code || !strings.Contains(r.Body.String(), text) {
		t.Fatalf("got %d %s; want %d %q", r.Code, r.Body, code, text)
	}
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
func designOffer(t *testing.T, s *store.Store, chat int64) {
	ctx, at := context.Background(), time.Now()
	_, turn, err := s.AddDesignTurn(ctx, chat, store.DesignTurnInput{Text: "등록 제안 요청"}, at)
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := s.DesignChat(ctx, chat)
	if err != nil {
		t.Fatal(err)
	}
	result := fmt.Sprintf(`{"action":"reply","text":"제안","draft_action":{"action":"register","revision":%d,"goal":%q}}`, c.Revision, c.DraftID)
	if err := s.FinishRun(ctx, run, "succeeded", "", result, store.Usage{}, at); err != nil {
		t.Fatal(err)
	}
	if err := s.AnswerDesignTurn(ctx, turn, run, "제안", store.DesignTurnMeta{}, at); err != nil {
		t.Fatal(err)
	}
}

func designUnlocked(t *testing.T, s *store.Store, chat int64) {
	c, _, err := s.DesignChat(context.Background(), chat)
	if err != nil || c.GoalID != "" || c.RegisteringRevision != nil {
		t.Fatal(c, err)
	}
}

func TestConsoleDesignSend(t *testing.T) {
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

func TestConsoleDesignModelLookupFailure(t *testing.T) {
	_, s, c, h := writeConsole(t)
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{IDs: []string{"listed-only"}, Catalog: map[string]int{"listed-only": 500000}}, nil
	}
	choices, err := c.settingsModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fmt.Sprint(choices["codex"]), "listed-only") || c.catalog["listed-only"] != 500000 {
		t.Fatal(choices, c.catalog)
	}
	wakes := 0
	c.wakeSettings = func(string) { wakes++ }
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{}, context.DeadlineExceeded
	}
	body := `{"text":"chosen model","model":{"provider":"codex","model":"listed-only","effort":"high"}}`
	r := consolePost(h, "/design/send", body)
	designStatus(t, r, 500, "모델 목록을 조회하지 못했습니다: context deadline exceeded")
	if strings.Contains(r.Body.String(), "목록에 없는 모델") {
		t.Fatal(r.Body)
	}
	chats, err := s.DesignChats(context.Background())
	if err != nil || len(chats) != 0 || wakes != 0 {
		t.Fatal(chats, wakes, err)
	}
	// A successful list without this model is an argument error, not a lookup failure.
	c.models = func(context.Context, string, string) (consoleModelList, error) { return consoleModelList{}, nil }
	designStatus(t, consolePost(h, "/design/send", body), 400, "목록에 없는 모델입니다")
}

func designImage(t *testing.T) []byte {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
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

func TestConsoleDesignAttachment(t *testing.T) {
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

func designFresh(project string, s *store.Store) http.Handler {
	signals := newConsoleSignals()
	c := newConsoleControl(context.Background(), project, "127.0.0.1:1", signals)
	c.issues = testIssues()
	return uiHandlerControl(s, project, "127.0.0.1:1234", c.wake, signals, c)
}

func TestConsoleDesignRegister(t *testing.T) {
	_, s, _, h := writeConsole(t)
	chat := designProposed(t, s, issueSpec, "register", "answered")
	before, turns := designDecisionChat(t, s, chat)
	for _, revision := range []int64{0, 1, 2} {
		designStatus(t, designPost(h, "/design/register", chat, revision, ""), 409, "등록은 대화에서 요청하면 설계 리뷰 PASS 뒤 진행됩니다")
	}
	after, now := designDecisionChat(t, s, chat)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) {
		t.Fatal("revision-only request changed chat", after, now)
	}
	if _, err := s.Goal(context.Background(), "g"); err == nil {
		t.Fatal("revision-only request registered Goal")
	}
}

func TestConsoleDesignConfirmedRegister(t *testing.T) {
	t.Run("revision and pending", func(t *testing.T) {
		_, s, _, h := writeConsole(t)
		chat := designDraft(t, s, issueSpec)
		designStatus(t, designPost(h, "/design/register", chat, 2, ""), 409, "설계 리뷰 PASS 뒤")
		_, turn, err := s.AddDesignTurn(context.Background(), chat, store.DesignTurnInput{Text: "more"}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		designStatus(t, designPost(h, "/design/send", chat, 0, "등록 g r1"), 409, "설계자가 답하는 중입니다")
		designAnswered(t, s, turn, false)
		designOffer(t, s, chat)
		designStatus(t, designPost(h, "/design/send", chat, 0, "등록 g r1"), 200, `"turn":`)
		stored, turns := designDecisionChat(t, s, chat)
		if stored.GoalID != "" || stored.RegisteringRevision != nil || !stored.Pending || turns[len(turns)-1].Answer != "" {
			t.Fatal(stored, turns)
		}
	})
	for _, outcome := range []string{"duplicate", "missing dependency", "issue unavailable"} {
		t.Run(outcome, func(t *testing.T) {
			_, s, c, h := writeConsole(t)
			card := issueSpec
			if outcome == "duplicate" {
				designStatus(t, consolePost(h, "/goal/add", issueSpec), 200, "")
			}
			if outcome == "missing dependency" {
				card = strings.Replace(card, `"touches"`, `"deps":["absent/t"],"touches"`, 1)
			}
			c.issues.host = &issueHost{onCreate: func() { t.Error("console registration called issue hosting") }}
			chat := designProposed(t, s, card, "register", "answered")
			designStatus(t, designPost(h, "/design/send", chat, 0, "등록 g r1"), 200, `"turn":`)
			stored, turns := designDecisionChat(t, s, chat)
			if stored.GoalID != "" || stored.RegisteringRevision != nil || !stored.Pending || turns[1].Answer != "" {
				t.Fatal(stored, turns)
			}
			if outcome == "duplicate" {
				assertDesignGoal(t, s, issueSpec)
			} else if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
				t.Fatal(err)
			}
		})
	}
}

func TestConsoleGoalAddSpecErrorStatus(t *testing.T) {
	_, _, _, h := writeConsole(t)
	card := strings.Replace(issueSpec, `"touches"`, `"deps":["absent/t"],"touches"`, 1)
	designStatus(t, consolePost(h, "/goal/add", card), 400, "missing_dependency")
}

func TestConsoleDesignRegisterLocks(t *testing.T) {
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

func TestConsoleDesignFlow(t *testing.T) {
	dir, s, c, h := writeConsole(t)
	r := designPost(h, "/design/send", 0, 0, "새 대화")
	designStatus(t, r, 200, "")
	var ids struct{ Chat, Turn int64 }
	if err := json.Unmarshal(r.Body.Bytes(), &ids); err != nil {
		t.Fatal(err)
	}
	designAnswered(t, s, ids.Turn, false)
	card := strings.Replace(issueSpec, `"design":"Design"`, `"design":"`+strings.Repeat("D", 70000)+`"`, 1)
	if _, err := s.SaveDesignDraft(context.Background(), ids.Chat, []byte(card), time.Now()); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/design/%d", ids.Chat)
	v := designRead(t, h, path)
	chat := v["chat"].(map[string]any)
	if chat["revision"] != float64(1) || v["draft"].(map[string]any)["design"] != strings.Repeat("D", 70000) || v["turns"].([]any)[0].(map[string]any)["answer"] != "답과 **초안**" {
		t.Fatal(v)
	}
	designEngineOffer(t, dir, s, c, ids.Chat)
	turns := designRead(t, h, path)["turns"].([]any)
	proposal := turns[1].(map[string]any)
	if strings.Contains(proposal["answer"].(string), "확인 문구") || !strings.Contains(proposal["answer"].(string), "r1 설계 리뷰를 시작합니다.") || len(turns) != 3 || !strings.Contains(turns[2].(map[string]any)["answer"].(string), "설계 리뷰 r1: PASS.") {
		t.Fatal(turns)
	}
	assertDesignGoal(t, s, card)
	for _, chat := range []map[string]any{designRead(t, h, path)["chat"].(map[string]any), designRead(t, h, "/api/design")["chats"].([]any)[0].(map[string]any)} {
		if chat["goal_id"] != "g" || chat["status"] != "등록됨" || chat["goal_seq"].(float64) <= 0 {
			t.Fatal(chat)
		}
	}
	designStatus(t, designPost(h, "/design/send", ids.Chat, 0, "again"), 409, "이미 등록된 대화")
}

// Run a real engine from a registration request through reviewer PASS.
func designEngineOffer(t *testing.T, dir string, s *store.Store, c *consoleControl, chat int64) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, turn, err := s.AddDesignTurn(ctx, chat, store.DesignTurnInput{Text: "등록하자"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	gitTest(t, dir, "init", "-b", "main")
	writeTestFile(t, filepath.Join(dir, ".gitignore"), ".theora/\n")
	gitTest(t, dir, "add", ".gitignore")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "--allow-empty", "-m", "fixture")
	remote := t.TempDir()
	gitTest(t, remote, "init", "--bare")
	gitTest(t, dir, "remote", "add", "fixture", remote)
	gitTest(t, dir, "push", "-u", "fixture", "main")
	repo, err := gitops.Open(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	roles := filepath.Join(dir, ".theora", "roles")
	writeTestFile(t, filepath.Join(roles, "designer", "agent.md"), strings.Repeat("Discuss and propose draft actions. ", 150))
	writeTestFile(t, filepath.Join(roles, "reviewer", "agent.md"), strings.Repeat("Review saved design independently. ", 150))
	writeDesignTools(t, roles)
	writeTestFile(t, filepath.Join(roles, "reviewer", "tools.md"), "Reviewer tool instructions.")
	provider := tellScript(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		if req.Model == "reviewer" {
			_, turns, err := s.DesignChat(ctx, chat)
			if err != nil || len(turns) != 3 || turns[2].Kind != "review" || turns[1].DraftAction == nil || strings.Contains(turns[1].Answer, "확인 문구") {
				t.Error("request did not create review", turns, err)
			}
			if _, err := s.Goal(ctx, "g"); !errors.Is(err, store.ErrGoalNotFound) {
				t.Error("registered before PASS", err)
			}
			if _, err := s.BeginDesignDecision(ctx, chat, store.DesignTurnInput{Text: "등록 g r1"}, time.Now()); !errors.Is(err, store.ErrDesignTurnPending) {
				t.Error("review did not block confirmation", err)
			}
			return codex.Response{Status: "completed", Items: []codex.Item{{Kind: "function_call", Name: "submit_review", CallID: "review", Arguments: `{"verdict":"pass","summary":"검증됨","findings":[],"prior":[]}`}}}, nil
		}
		return codex.Response{Status: "completed", Items: []codex.Item{{Kind: "function_call", Name: "reply", CallID: "proposal", Arguments: `{"text":"등록 제안","draft_action":{"action":"register","revision":1,"goal":"g"}}`}}}, nil
	})
	role := engine.Role{Provider: "codex", Model: "designer", ContextTokens: 166667}
	ticks := make(chan struct{}, 16)
	reviewer := role
	reviewer.Model = "reviewer"
	e := engine.New(engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: provider, Clock: wakeClock{}, Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: reviewer, Maestro: role, Designer: role}, ProjectPath: dir, Branch: "main", RoleContractsDir: roles, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Revision: func() string { return "" }, AfterTick: func() { ticks <- struct{}{} }, RegisterGoal: func(ctx context.Context, card []byte) (string, error) {
		warning, err := registerGoalCard(ctx, dir, c.issues, s, card)
		// Do not admit the new Goal's Tasks: this test ends at registration.
		cancel()
		return warning, err
	}})
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("designer engine did not stop")
		}
	}()
	for {
		awaitSignal(t, ticks)
		stored, turns, err := s.DesignChat(context.Background(), chat)
		if err != nil {
			t.Fatal(err)
		}
		if turns[1].ID != turn || turns[1].Error != "" || turns[len(turns)-1].Error != "" {
			t.Fatal(turns)
		}
		if stored.GoalID == "g" {
			return
		}
	}
}

func TestConsoleDesignAPI(t *testing.T) {
	t.Run("stopped linked run cleanup", testConsoleDesignStopping)
	t.Run("draft actions", testDesignDecisionAPI)
	_, s, _, h := writeConsole(t)
	ctx := context.Background()
	empty, _, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "아직 초안 없음"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	chat := designDraft(t, s, issueSpec)
	_, turn, err := s.AddDesignTurn(ctx, chat, store.DesignTurnInput{Text: "failure"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	failedRun := designAnswered(t, s, turn, true)
	t.Run("detail tokens", func(t *testing.T) {
		v := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
		c := v["chat"].(map[string]any)
		if c["uncached"] != float64(80) || c["cached"] != float64(120) || c["output"] != float64(26) || c["context_used"] != float64(100) || c["context_window"] != float64(200000) {
			t.Fatal(c)
		}
		turns := v["turns"].([]any)
		for _, row := range turns {
			tr := row.(map[string]any)
			if tr["uncached"] != float64(40) || tr["cached"] != float64(60) || tr["output"] != float64(13) || tr["run_id"].(float64) == 0 || tr["model"] != nil || len(tr["attachments"].([]any)) != 0 {
				t.Fatal(tr)
			}
		}
		failed := turns[1].(map[string]any)
		if failed["run_id"] != float64(failedRun) || failed["error"] == "" {
			t.Fatal(failed)
		}
	})
	t.Run("answered metadata", func(t *testing.T) {
		v := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
		answered := v["turns"].([]any)[0].(map[string]any)
		if answered["answered_model"] != "codex/answer" || answered["context_used"] != float64(100) || answered["context_window"] != float64(200000) {
			t.Fatal(answered)
		}
	})
	t.Run("list fields", func(t *testing.T) {
		list := designRead(t, h, "/api/design")["chats"].([]any)
		if len(list) != 2 {
			t.Fatal(list)
		}
		for _, row := range list {
			c := row.(map[string]any)
			for _, key := range []string{"id", "title", "draft_id", "draft_title", "revision", "pending", "error", "goal_id", "goal_seq", "updated_at"} {
				if _, ok := c[key]; !ok {
					t.Fatal(key, c)
				}
			}
			if c["id"] == float64(chat) && (c["draft_id"] != "g" || c["draft_title"] != "Goal" || c["error"] == "" || c["pending"] != false) {
				t.Fatal(c)
			}
		}
	})
	t.Run("pending retains last answered context", func(t *testing.T) {
		if _, _, err := s.AddDesignTurn(ctx, chat, store.DesignTurnInput{Text: "pending"}, time.Now()); err != nil {
			t.Fatal(err)
		}
		c := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))["chat"].(map[string]any)
		if c["pending"] != true || c["context_used"] != float64(100) || c["context_window"] != float64(200000) || c["cached"] != float64(120) {
			t.Fatal(c)
		}
	})
	if designRead(t, h, fmt.Sprintf("/api/design/%d", empty))["draft"] != nil {
		t.Fatal("empty draft is not null")
	}
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", "http://localhost:1234/api/design/999", nil))
	designStatus(t, r, 404, "")
}

func TestConsoleDesignProgressLog(t *testing.T) {
	_, s, _, h := writeConsole(t)
	ctx, at := context.Background(), time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC)
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "진행"}, at)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetDesignTurnRun(ctx, turn, id); err != nil {
		t.Fatal(err)
	}
	for _, e := range []struct{ kind, payload string }{
		{"tool_call", `{"name":"read_file","call_id":"a","arguments":"{\"path\":\"core/engine/designer.go\"}"}`},
		{"tool_result", `{"call_id":"a","output":"file contents"}`},
		{"model_request", `{"Model":"designer","Items":[]}`},
	} {
		if err := s.AppendEvent(ctx, id, e.kind, e.payload, at); err != nil {
			t.Fatal(err)
		}
	}
	type progressRun struct {
		Run    int64
		Open   bool
		Events []struct {
			Seq         int64
			Label, Kind string
		}
	}
	read := func(after int64) []progressRun {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest("GET", fmt.Sprintf("http://localhost:1234/api/log/theora-designer/designer?run=%d&after=%d", id, after), nil))
		designStatus(t, r, 200, "")
		var runs []progressRun
		if err := json.Unmarshal(r.Body.Bytes(), &runs); err != nil {
			t.Fatal(err)
		}
		return runs
	}
	runs := read(0)
	if len(runs) != 1 || runs[0].Run != id || !runs[0].Open || len(runs[0].Events) != 3 || runs[0].Events[0].Label != "read_file" {
		t.Fatal(runs)
	}
	for i, kind := range []string{"tool_call", "tool_result", "model_request"} {
		if runs[0].Events[i].Kind != kind {
			t.Fatal(runs)
		}
	}
	if next := read(runs[0].Events[2].Seq); len(next) != 1 || len(next[0].Events) != 0 {
		t.Fatal(next)
	}
	t.Run("pending turn", func(t *testing.T) {
		api := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
		if api["turns"].([]any)[0].(map[string]any)["run_id"] != float64(id) || !api["chat"].(map[string]any)["pending"].(bool) {
			t.Fatal(api)
		}
	})
	seedTask(t, s)
	other := seedRun(t, s, "implement", 1)
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", fmt.Sprintf("http://localhost:1234/api/log/theora-designer/designer?run=%d", other), nil))
	designStatus(t, r, 400, "run not found for selected task and attempt")
}

func TestConsoleDesignInlineClock(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	request := consoleTextSection(t, d, "function turnRequest(", "function thread(")
	requireConsoleText(t, request, `<div class="design-user-row">${clock}<p data-user class="design-message">${V.esc(t.text)}</p></div>`, `<p>${V.esc(label)} ${clock}</p>${details}`, `data-message="${t.id}:user"`, `data-message="${t.id}:system"`)
	thread := consoleTextSection(t, d, "function thread(", "function inputPanel(")
	requireConsoleText(t, thread, `<small>${answer.clock}${answer.clock?' · ':''}${V.esc(t.answered_model)}`, ":answer.clock?`<small>${answer.clock}</small>`", `data-message="${t.id}:answer"`, `${user.divider}`, `${answer.divider}`, `<time datetime="${V.esc(at)}" title="${V.esc(V.stamp(at))}">${local.clock}</time>`)
	for _, removed := range []string{"${answer.clock}<small>", "설계자 차례를 기다리는 중"} {
		if strings.Contains(d, removed) {
			t.Fatal("obsolete clock layout or progress text", removed)
		}
	}
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, css, "#design-thread time{color:var(--muted);font-size:11px;font-variant-numeric:tabular-nums}", ".design-user-row{display:flex;align-items:flex-end;justify-content:flex-end;gap:6px;max-width:min(100%,760px)}")
	if strings.Contains(css, "#design-thread time{display:block") {
		t.Fatal("clock occupies a separate row")
	}
}

func TestConsoleDesignProgressScreen(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	requireConsoleText(t, d, "design-progress", "design-progress-head", "aria-expanded", "시작하는 중", "모델 응답을 기다리는 중", "파일을 읽는 중", "동안 작업", "/api/log/theora-designer/designer?run=", "},1000)", "},2000)")
	js := navScript(t)
	requireConsoleText(t, js, "D.create(get,post,navigate,fail,()=>view(++state.serial),drawLogRun)")
	draw := consoleTextSection(t, js, "function drawLogRun(", "function logPair(")
	requireConsoleText(t, draw, "return after", "after=Math.max(after,drawLogRun(nested,gate,key))")
	if strings.Contains(draw, "state.after") {
		t.Fatal("shared renderer changes Task cursor", draw)
	}
	requireConsoleText(t, js, "state.after=Math.max(state.after,drawLogRun(section,run,key))")
	requireConsoleText(t, mustConsoleAsset(t, "console.css"), ".design-progress-log{")
	mount := consoleTextSection(t, d, "function mountProgress(", "function elapsed(")
	requireConsoleSequence(t, mount, "progress.get(t.id)", "p.runID!==t.run_id", "progress.set(t.id,p)", "p.pending&&!pending", "slot.replaceWith(p.node)")
	requireConsoleText(t, mount, "p.open=!p.open", "if(p.open&&!p.loaded)loadProgress(t.id,p)")
	load := consoleTextSection(t, d, "async function loadProgress(", "function progressClocks(")
	requireConsoleSequence(t, load, "p.busy", "p.busy=true", "await get(", "progress.get(id)!==p", "progressActivity(p,run.events)", "drawLogRun(", "p.final=run.open", "paintProgress(p)", "p.busy=false")
	requireConsoleText(t, load, "로그를 불러오지 못했습니다:")
	requireConsoleText(t, d, "progress.clear()", "p.pending||p.final||(p.open&&!p.loaded)")
}

func TestConsoleDesignScreen(t *testing.T) {
	_, _, _, h := writeConsole(t)
	for _, path := range []string{"/design", "/design/123"} {
		html := servedConsoleText(t, h, path)
		requireConsoleText(t, html, `href="/design"`, `data-icon="chat"`, "설계")
	}
	js := servedConsoleText(t, h, "/static/design.js")
	badge := consoleTextSection(t, js, "function chatBadge(", "function chatList(")
	requireConsoleText(t, badge, "등록됨", "답하는 중", "오류", "${V.esc(label)}")
	requireConsoleText(t, js, "시작하는 중", "엔진이 꺼져 있습니다", "초안 r${c?.revision||0}")
	requireConsoleText(t, js, `id="design-draft-toggle"`, `id="design-attach"`, `id="design-model"`, `id="design-effort"`, `id="design-send" class="icon-btn btn-accent" aria-label="보내기 (Ctrl+Enter)"`, "theora.design.draft", "aria-expanded", "초안 열기", "초안 닫기")
	for _, removed := range []string{"비캐시 입력", "사용자 ·", "설계자 ·", ">보내기 (Ctrl+Enter)</button>"} {
		if strings.Contains(js, removed) {
			t.Fatal("obsolete screen text", removed)
		}
	}
	css := servedConsoleText(t, h, "/static/console.css")
	regions := consoleTextSection(t, css, ".design-layout>aside,.design-layout>section{", "}")
	if strings.Contains(regions, "border-radius") || strings.Contains(regions, "padding:") || strings.Contains(regions, "border:") {
		t.Fatal(regions)
	}
	requireConsoleText(t, css, "grid-template-columns:240px minmax(0,1fr) 305px", ".design-layout.draft-closed", "@media (width < 1000px)", ".design-message{", "max-width:760px", "border-radius:var(--r-lg)", "max-height:max(72px,40cqh)")
	for _, path := range []string{"/design/1", "/api/design/1", "/api/design/attachment/1", "/static/design.js", "/design/send", "/design/register"} {
		if !uiKnownPath(path) {
			t.Fatal(path)
		}
	}
}

func TestConsoleDesignNoRegisterButton(t *testing.T) {
	_, _, _, h := writeConsole(t)
	js := servedConsoleText(t, h, "/static/design.js")
	for _, removed := range []string{"design-register", "Goal로 등록", "design-confirm", "design-cancel", "design-dialog", "/design/register", "function confirm(", "function register(", "dialog", "showModal"} {
		if strings.Contains(js, removed) {
			t.Fatalf("registration wiring remains: %s", removed)
		}
	}
	requireConsoleText(t, js, "post('/design/send',request.payload)", "V.md(t.answer)")
}

func TestConsoleDesignReviewTurns(t *testing.T) {
	_, s, _, h := writeConsole(t)
	ctx, at := context.Background(), time.Now()
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "등록하자"}, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AnswerDesignTurnThen(ctx, turn, 0, "리뷰 요청", store.DesignTurnMeta{}, at, &store.DesignTurnNext{Kind: "review", Text: "설계 리뷰 · g r1"}); err != nil {
		t.Fatal(err)
	}
	review, err := s.PendingDesignTurn(ctx)
	if err != nil || review == nil {
		t.Fatal(review, err)
	}
	findings := "# Review findings\n설계 리뷰 r1 (run 42)의 지적을 반영한다.\n1. [blocking] <file> — 지적\n원인"
	if err := s.AnswerDesignTurnThen(ctx, review.ID, 0, "수정 요청", store.DesignTurnMeta{}, at, &store.DesignTurnNext{Kind: "revise", Text: findings}); err != nil {
		t.Fatal(err)
	}
	value := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
	rows := value["turns"].([]any)
	if len(rows) != 3 {
		t.Fatal(rows)
	}
	for i, kind := range []string{"", "review", "revise"} {
		if rows[i].(map[string]any)["kind"] != kind {
			t.Fatal(rows)
		}
	}
	if rows[1].(map[string]any)["text"] != "설계 리뷰 · g r1" || rows[2].(map[string]any)["text"] != findings {
		t.Fatal(rows)
	}
	d := mustConsoleAsset(t, "design.js")
	request := consoleTextSection(t, d, "function turnRequest(", "function thread(")
	system := consoleTextSection(t, request, "if(t.kind==='review'||t.kind==='revise')", "return `<div class=\"design-user\"")
	requireConsoleText(t, system, `t.text.match(/^설계 리뷰 (r\d+) \(run \d+\)/m)?.[1]`, "t.kind==='review'?t.text:", "리뷰 지적 반영 · ${revision}", "t.kind==='revise'?", `<details class="design-findings"><summary>리뷰 지적 보기</summary>${V.sourceBox(t.text,true,'text')}</details>`, `class="design-system"`, `${V.esc(label)}`, `data-message="${t.id}:system"`)
	if strings.Contains(system, "design-user") || strings.Contains(system, "design-message") || strings.Contains(system, "<details open") {
		t.Fatal("system turn shown as user or unfolded", system)
	}
	requireConsoleSequence(t, request, "if(t.kind==='review'||t.kind==='revise')", "return `<div class=\"design-system\"", "return `<div class=\"design-user\"")
	thread := consoleTextSection(t, d, "function thread(", "function draftPanel(")
	requireConsoleText(t, thread, "${turnRequest(t,user.clock)}", `class="design-answer"`, `data-progress="${t.id}"`)
	requireConsoleText(t, mustConsoleAsset(t, "console.css"), ".design-system{", ".design-findings .source-box{margin-top:6px}")
}

func TestConsoleDesignWiring(t *testing.T) {
	js := navScript(t)
	d := mustConsoleAsset(t, "design.js")
	paths := consoleTextSection(t, js, "function consolePath(", "try { document.documentElement")
	requireConsoleText(t, paths, "'/design'", `^\/design\/[1-9]\d*$`)
	apply := consoleTextSection(t, js, "function applyRoute(", "async function leaveSettings(")
	requireConsoleText(t, apply, "screen==='design'", "titles[screen]")
	link := consoleTextSection(t, js, "const link=event.target.closest('a[href]')", "if(!event.target.closest('.model-pick")
	requireConsoleSequence(t, link, "link.dataset.designGoal", "link.closest('dialog')?.close()", "state.projectOpen=true;state.projectTab='goals'", "navigate(url.pathname+url.search)", "'project-goal-'+link.dataset.designGoal", "scrollIntoView")
	requireConsoleText(t, d, `data-design-goal="${V.esc(id)}"`)
	requireConsoleText(t, mustConsoleAsset(t, "views.js"), `id="project-goal-${esc(g.id)}"`)
	view := consoleTextSection(t, js, "async function view(", "function paintSettings(")
	requireConsoleSequence(t, view, "if(screen==='design')", "await design.draw(", "serial===state.serial")
	send := consoleTextSection(t, d, "async function send()", "return {draw}")
	requireConsoleSequence(t, send, "post('/design/send'", "result.status!==200", "input.value=''", "await reload()", "navigate('/design/'+result.chat,{chat:result.chat,current:active,adopt:()=>{chatID=result.chat;}})")
	refresh := consoleTextSection(t, js, "async function refreshOnce()", "function revealDetail()")
	requireConsoleSequence(t, js, "base:screenBase,rows:screenRows,log:screenLog,tables:readPanels")
	requireConsoleSequence(t, refresh, "if(!state.snapshot)return", "await readPanels(null,true)")
	draw := consoleTextSection(t, d, "async function draw(", "async function send()")
	requireConsoleSequence(t, draw, "get('/api/design')", "get('/api/design/'+id)", "if(!valid())return", "captureReading($('design-thread'))", "if(!sameChat) {\n   readingClose()", "root.innerHTML=", "bindEditor()", "updateContents(root,list,id,engine,valid,position,sameChat)", "watchReading(root,position)")
	requireConsoleText(t, draw, "event.key==='Enter'&&event.ctrlKey", "event.preventDefault();send()", "onpaste=", "queueFiles(images)", "paintFiles();resizeText()", "paintModels();loadModels()")
	requireConsoleText(t, d, "get('/api/settings/models')", "get('/api/settings')", "settings.models_shown", "models||settings.models", "data?.turns?.at(-1)?.model", "select.disabled=!selected", "localStorage.getItem('theora.design.draft')", "localStorage.setItem('theora.design.draft'", "Math.max(image.width,image.height)", "longest>2000", "canvas.toBlob", "mime,0.9", "new TextDecoder('utf-8',{fatal:true})", "files.length>=5", "total>10*1048576||text>256*1024", "blob.size>5*1048576")
	requireConsoleSequence(t, send, "const choice=$('design-model').value,chosenEffort=$('design-effort').value", "const payload={chat,text,mode:", "payload.model=", "effort:chosenEffort", "await adding", "payload.attachments=files.map(({name,mime,data})=>({name,mime,data}))", "post('/design/send',request.payload)")
	waiting := consoleTextSection(t, send, "await adding", "post('/design/send',request.payload)")
	if strings.Contains(waiting, "$('design-model')") || strings.Contains(waiting, "$('design-effort')") {
		t.Fatal("waiting send reads replaced controls", waiting)
	}
	refreshModels := consoleTextSection(t, d, "async function loadModels()", "function paintFiles()")
	requireConsoleSequence(t, draw, "const entering=!root.querySelector('.design-layout')", "get('/api/settings')", "if(!valid())return", "if(config)settings=config", "if(entering){models=null;modelsRequested=false;modelRound++;}", "if(!sameChat)", "selected=last?", "paintFiles();resizeText()", "paintModels();loadModels()")
	entry := consoleTextSection(t, draw, "if(entering){", "if(!sameChat)")
	if strings.Contains(entry, "selected=") || strings.Contains(entry, "effort=") {
		t.Fatal("reentry discards an explicit selection", entry)
	}
	requireConsoleSequence(t, refreshModels, "const round=modelRound", "get('/api/settings/models')", "if(round!==modelRound)return", "models=fresh;paintModels()")
}
