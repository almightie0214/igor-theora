package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const issueSpec = `{"id":"g","title":"Goal","summary":"Summary","spec":"Specification","design":"Design","tasks":[{"id":"t","title":"Task","spec":"work","touches":["core/"]}]}`

func caseConsoleDesignAttachment(t *testing.T) {
	testHome(t)
	_, s, _, h := writeConsole(t)
	files := []store.DesignAttachment{{Name: "i.png", Mime: "image/png", Data: designImage(t)}, {Name: "n.md", Mime: "text/plain", Data: []byte("한글 <b>text</b>")}}
	chat, _, err := s.AddDesignTurn(context.Background(), 0, store.DesignTurnInput{Text: "files", Attachments: files}, time.Now())
	designOK(t, err)
	stored, err := s.DesignAttachments(context.Background(), chat)
	designOK(t, err)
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
	testHome(t)
	t.Run("ready registration", testConsoleDesignReadyRegistration)
	t.Run("registration input", testConsoleDesignRegisterInput)
	t.Run("register card", testConsoleDesignRegisterCard)
	t.Run("in progress", func(t *testing.T) {
		_, s, _, h := writeConsole(t)
		chat := designProposed(t, s, issueSpec, "register", "answered")
		designStatus(t, designPost(h, "/design/send", chat, 0, "등록 g r1"), 200, `"turn":`)
		for _, text := range []string{"while locked", "등록 g r1", "초안삭제 r1"} {
			designRefused(t, h, s, chat, fmt.Sprintf(`{"chat":%d,"text":%q}`, chat, text), 409)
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
		// An old in-progress marker has no live writer.
		compareSQL(t, compareDB(t, dir), `UPDATE design_chats SET registering_revision=1 WHERE id=?`, chat)
		designStatus(t, designPost(designFresh(dir, s), "/design/send", chat, 0, "new message"), 200, "")
		designUnlocked(t, s, chat)
	})
}

func testConsoleDesignReadyRegistration(t *testing.T) {
	testHome(t)
	// Registration is local even when neither Git nor gh is available.
	t.Setenv("PATH", t.TempDir())
	dir, s, c, h := writeConsole(t)
	wakes := 0
	c.wakeEngine = func(string, string) { wakes++ }
	ctx := context.Background()
	chat := consoleReadyDesign(t, s)
	path := fmt.Sprintf("/api/design/%d", chat)
	draft := designRead(t, h, path)["drafts"].([]any)[0].(map[string]any)
	if draft["ready"] != true {
		t.Fatal(draft)
	}
	body := fmt.Sprintf(`{"chat":%d,"draft":"D-1","revision":1}`, chat)
	gatePath := filepath.Join(dir, "theora.gate.json")
	writeTestFile(t, gatePath, `{"commands":[["theora-missing-gate-cmd"]]}`)
	designStatus(t, consolePost(h, "/design/register", body), 400, "theora-missing-gate-cmd")
	if _, err := s.Goal(ctx, "g"); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatal("refused registration stored Goal", err)
	}
	draft = designRead(t, h, path)["drafts"].([]any)[0].(map[string]any)
	if draft["ready"] != true || draft["goal_id"] != "" || wakes != 0 {
		t.Fatal("refused registration changed ready draft or woke engine", draft, wakes)
	}
	designOK(t, os.Remove(gatePath))
	r := consolePost(h, "/design/register", body)
	designStatus(t, r, 200, `"goal":"g"`)
	assertDesignGoal(t, s, issueSpec)
	goal, err := s.Goal(ctx, "g")
	if err != nil || goal.Issue != 0 {
		t.Fatal(goal, err)
	}
	draft = designRead(t, h, path)["drafts"].([]any)[0].(map[string]any)
	if draft["ready"] != false || draft["goal_id"] != "g" {
		t.Fatal(draft)
	}
	designStatus(t, consolePost(h, "/design/register", body), 409, "등록 준비가 된 판본이 아닙니다.")
	_, turns, err := s.DesignChat(ctx, chat)
	if err != nil || len(turns) != 2 {
		t.Fatal(turns, err)
	}
}

func testConsoleDesignRegisterInput(t *testing.T) {
	testHome(t)
	_, s, _, h := writeConsole(t)
	chat := designDraft(t, s, issueSpec)
	for _, tc := range []struct {
		body string
		code int
	}{
		{fmt.Sprintf(`{"chat":%d,"draft":"D-1","revision":1}`, chat), 409},
		{fmt.Sprintf(`{"chat":%d,"draft":"D-1","revision":2}`, chat), 409},
		{`{"chat":99999,"draft":"D-1","revision":1}`, 404},
		{`{"chat":0,"draft":"D-1","revision":1}`, 400},
		{fmt.Sprintf(`{"chat":%d,"draft":"D-1","revision":0}`, chat), 400},
		{fmt.Sprintf(`{"chat":%d,"draft":"g","revision":1}`, chat), 400},
		{fmt.Sprintf(`{"chat":%d,"draft":"D-0","revision":1}`, chat), 400},
		{fmt.Sprintf(`{"chat":%d,"draft":"D-01","revision":1}`, chat), 400},
		{fmt.Sprintf(`{"chat":%d,"goal":"g","revision":1}`, chat), 400},
		{fmt.Sprintf(`{"chat":%d,"revision":1}`, chat), 400},
		{fmt.Sprintf(`{"chat":%d,"draft":"D-1","revision":1,"extra":true}`, chat), 400},
	} {
		designStatus(t, consolePost(h, "/design/register", tc.body), tc.code, "")
	}
	draft := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))["drafts"].([]any)[0].(map[string]any)
	if draft["ready"] != false {
		t.Fatal(draft)
	}
	if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatal(err)
	}
}

func consoleReadyDesign(t *testing.T, s *store.Store) int64 {
	return consoleReadyDesignDecision(t, s, nil)
}

func consoleReadyDesignDecision(t *testing.T, s *store.Store, decision json.RawMessage) int64 {
	ctx, at := context.Background(), time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	chat := designProposedInput(t, s, issueSpec, "review", "pending", decision != nil)
	_, turns := designDecisionChat(t, s, chat)
	source := turns[0]
	designOK(t, s.AnswerDesignTurnThen(ctx, source.ID, source.RunID, "review", store.DesignTurnMeta{}, at, &store.DesignTurnNext{Kind: "review", Text: "review D-1"}))
	pending, err := s.PendingDesignTurns(ctx)
	designOK(t, err)
	if len(pending) == 0 || pending[0].Kind != "review" {
		t.Fatal(pending)
	}
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design_review", StartedAt: at})
	designOK(t, err)
	_, err = s.ClaimDesignQueue(ctx, chat, pending[0].ID, 0, run, at)
	designOK(t, err)
	designOK(t, s.FinishRun(ctx, run, "succeeded", "", `{"revision":1,"draft":"D-1","review":{"verdict":"pass","summary":"ready"}}`, at))
	designOK(t, s.AnswerDesignTurn(ctx, pending[0].ID, run, "PASS", store.DesignTurnMeta{Decision: decision}, at))
	return chat
}

func caseConsoleDesignSend(t *testing.T) {
	testHome(t)
	dir, s, c, h := writeConsole(t)
	wakes := 0
	c.wakeEngine = func(string, string) { wakes++ }
	snapshot := designRead(t, h, "/api/snapshot")
	if snapshot["engine"].(map[string]any)["state"] != "stopped" {
		t.Fatal(snapshot)
	}
	r := designPost(h, "/design/send", 0, 0, "첫 메시지")
	designStatus(t, r, 200, "")
	var ids struct{ Chat, Turn int64 }
	designOK(t, json.Unmarshal(r.Body.Bytes(), &ids))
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
	// Preserve a historical chat-level registration, which has no live writer.
	compareSQL(t, compareDB(t, dir), `UPDATE design_chats SET goal_id='g',registered_at=? WHERE id=?`, time.Now().UTC().Format(time.RFC3339), chat)
	designStatus(t, designPost(h, "/design/send", chat, 0, "again"), 200, "")
	if wakes != 2 {
		t.Fatal("accepted send did not wake the engine", wakes)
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
	t.Run("hold", testConsoleDesignHold)
}

func assertDesignGoal(t *testing.T, s *store.Store, card string) {
	goal, tasks, _, err := graph.ParseGoalSpec([]byte(card))
	designOK(t, err)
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
	designOK(t, err)
	status, failure := "succeeded", graph.Failure("")
	if failed {
		status, failure = "failed", graph.NoSubmit
	}
	appendUsageRow(t, s, run, at, store.Usage{Input: 100, CachedInput: 60, Output: 13})
	if err = s.FinishRun(ctx, run, status, failure, "", at); err != nil {
		t.Fatal(err)
	}
	if failed {
		err = s.FailDesignTurn(ctx, turn, run, "설계자가 답하지 못했습니다 (no_submit).", store.DesignTurnMeta{})
	} else {
		err = s.AnswerDesignTurn(ctx, turn, run, "답과 **초안**", store.DesignTurnMeta{AnsweredModel: "codex/answer", ContextUsed: 100, ContextWindow: 200000}, at)
	}
	designOK(t, err)
	return run
}

func designDraft(t *testing.T, s *store.Store, card string) int64 {
	ctx := context.Background()
	at := time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "새로운 설계"}, at)
	designOK(t, err)
	id, r, err := s.SaveDesignTurnDraft(ctx, chat, turn, "", []byte(card), at)
	if err != nil || id != "D-1" || r != 1 {
		t.Fatal(id, r, err)
	}
	designAnswered(t, s, turn, false)
	return chat
}

func designFresh(project string, s *store.Store) http.Handler {
	signals := newConsoleSignals(context.Background())
	c := newConsoleControl(context.Background(), project, "127.0.0.1:1", signals)
	return uiHandlerControl(s, project, "127.0.0.1:1234", "127.0.0.1:1", signals, c)
}

func designImage(t *testing.T) []byte {
	var data bytes.Buffer
	designOK(t, png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 1, 1))))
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

func caseConsoleDesignSourceScope(t *testing.T) {
	testHome(t)
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	home := filepath.Join(a, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	writeTestFile(t, settingsPath(), `{"roles":{"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`)
	wakeA := readyConsoleExecution(t, a)
	wakeB := readyConsoleExecution(t, b)
	signals := newConsoleSignals(context.Background())
	c := newConsoleControl(context.Background(), a, "", signals)
	h := uiHandlerControl(sa, a, "127.0.0.1:1234", "", signals, c)
	id := consoleProjectSources(a).Sources[1].ID
	out := projectRequest(h, "POST", "/design/send?project="+id, "application/json", "{\"chat\":0,\"text\":\"sent to B\"}")
	if out.Code != 200 {
		t.Fatal("send", out.Code, out.Body)
	}
	awaitSignal(t, wakeB)
	select {
	case <-wakeA:
		t.Fatal("design send woke the console project")
	default:
	}
	chats, err := sb.DesignChats(context.Background())
	if err != nil || len(chats) != 1 {
		t.Fatal(chats, err)
	}
	if consoleChats, err := sa.DesignChats(context.Background()); err != nil || len(consoleChats) != 0 {
		t.Fatal("console project gained the chat", consoleChats, err)
	}
	_, turns, err := sb.DesignChat(context.Background(), chats[0].ID)
	if err != nil || len(turns) != 1 {
		t.Fatal(turns, err)
	}
	out = projectRequest(h, "POST", "/design/stop?project="+id, "application/json", fmt.Sprintf(`{"chat":%d,"turn":%d}`, chats[0].ID, turns[0].ID))
	if out.Code != 200 {
		t.Fatal("stop", out.Code, out.Body)
	}
	awaitSignal(t, wakeB)
	select {
	case <-wakeA:
		t.Fatal("design stop woke the console project")
	default:
	}
	for _, path := range []string{"/design/compact", "/design/reset"} {
		out = projectRequest(h, "POST", path+"?project="+id, "application/json", fmt.Sprintf(`{"chat":%d}`, chats[0].ID))
		if out.Code != 200 {
			t.Fatal(path, out.Code, out.Body)
		}
		awaitSignal(t, wakeB)
		select {
		case <-wakeA:
			t.Fatal(path, "woke the console project")
		default:
		}
	}
	decideConsoleSourceScope(t, h, sb, id, wakeA, wakeB)
	checkDesignScopeLabels(t, c, sa, chats[0].ID, id, b)
}

func caseConsoleDesignAllProjects(t *testing.T) {
	testHome(t)
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	home := filepath.Join(a, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Name: "Beta"}})
	ctx, at := contractContext(t), time.Now()
	for i, s := range []*store.Store{sa, sb} {
		file := store.DesignAttachment{Name: "note.txt", Mime: "text/plain", Data: []byte(fmt.Sprintf("source %d", i))}
		_, err := s.AcceptDesignTurn(ctx, 0, store.DesignTurnInput{Text: "same id", Attachments: []store.DesignAttachment{file}}, at)
		designOK(t, err)
	}
	h := designFresh(a, sa)
	out := consoleGetRequest(h, "/api/design")
	designStatus(t, out, 200, "")
	var list struct {
		Chats   []consoleRow `json:"chats"`
		Partial bool         `json:"partial"`
	}
	designOK(t, json.Unmarshal(out.Body.Bytes(), &list))
	sources := consoleProjectSources(a).Sources
	if len(list.Chats) != 2 || list.Partial {
		t.Fatalf("all chats: %s", out.Body)
	}
	for i, row := range list.Chats {
		if row["project"] != sources[i].ID || row["project_name"] != sources[i].Name || row["id"] != float64(1) {
			t.Fatal("chat source", row)
		}
	}
	id := sources[1].ID
	writeTestFile(t, settingsPath(), `{"roles":{"reviewer":[{"provider":"codex","model":"home-model","effort":"high"}]},"models":{"shown":["codex:home-model"],"capabilities":{"codex:home-model":{"context_tokens":123456}}}}`)
	out = consoleGetRequest(h, "/api/design/1?project="+id)
	designStatus(t, out, 200, `"project_name":"Beta"`)
	designStatus(t, out, 200, `"model":"home-model"`)
	out = consoleGetRequest(h, "/api/design/attachment/1?project="+id)
	if out.Code != 200 || out.Body.String() != "source 1" {
		t.Fatal("foreign attachment", out.Code, out.Body)
	}
	for _, query := range []string{"project=unknown", "project=" + id + "&project=" + id, "project=" + id + "&extra=1"} {
		designStatus(t, consoleGetRequest(h, "/api/design/1?"+query), 400, "")
	}
	t.Run("source stream", func(t *testing.T) { checkDesignSourceStream(t, a, b, sa, sb, id) })
}

func caseConsoleDesignListPreview(t *testing.T) {
	testHome(t)
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	home := filepath.Join(a, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	ctx, at := contractContext(t), time.Now()
	for _, s := range []*store.Store{sa, sb} {
		_, err := s.AddDesignChat(ctx, "sandbox", nil, at)
		designOK(t, err)
		for _, answer := range []string{"# 제목\n\n본문", "\n```go\n> 1. **여러   단어**\n", strings.Repeat("가", 81), "error", "> ```go\n> fmt.Println(1)\n> ```", "> \u00a0- ~~~go\n  코드 본문\n  ~~~"} {
			_, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "질문"}, at)
			designOK(t, err)
			run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
			designOK(t, err)
			if answer == "error" {
				designOK(t, s.FailDesignTurn(ctx, turn, run, "실패 문구", store.DesignTurnMeta{}))
			} else {
				designOK(t, s.AnswerDesignTurn(ctx, turn, run, answer, store.DesignTurnMeta{}, at))
			}
		}
		chat, _, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "첫 글\n둘째 줄"}, at)
		designOK(t, err)
		queued, err := s.AcceptDesignTurn(ctx, chat, store.DesignTurnInput{Text: "취소 글", Mode: "queue", RequestID: "queued"}, at)
		designOK(t, err)
		_, err = s.CancelDesignQueue(ctx, chat, queued.ID, queued.EditVersion, at)
		designOK(t, err)
		_, _, err = s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: ">```go\n> 사용자 코드"}, at)
		designOK(t, err)
	}
	rows := designRead(t, designFresh(a, sa), "/api/design")["chats"].([]any)
	want := map[int]struct {
		text string
		mine bool
	}{
		1: {"", false}, 2: {"제목", false}, 3: {"여러 단어", false},
		4: {strings.Repeat("가", 80) + "…", false}, 5: {"실패 문구", false},
		6: {"fmt.Println(1)", false}, 7: {"코드 본문", false}, 8: {"첫 글", true}, 9: {"사용자 코드", true},
	}
	if len(rows) != len(want)*2 {
		t.Fatal(rows)
	}
	for _, raw := range rows {
		row := raw.(map[string]any)
		w, ok := want[int(row["id"].(float64))]
		if !ok || row["preview"] != w.text || row["preview_mine"] != w.mine {
			t.Fatalf("preview row=%v want=%+v", row, w)
		}
	}
	checkDesignListQueue(t, a, sa, sb)
}

func checkDesignListQueue(t *testing.T, project string, sa, sb *store.Store) {
	ctx, at := contractContext(t), time.Now()
	sources := consoleProjectSources(project).Sources
	if len(sources) != 2 || sources[0].ID == sources[1].ID {
		t.Fatal("queue fixture sources", sources)
	}
	chats := map[string]int64{}
	queued := make([]store.DesignDelivery, 0, 2)
	stores := []*store.Store{sa, sb}
	for i, s := range stores {
		chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "이전 질문"}, at)
		designOK(t, err)
		run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
		designOK(t, err)
		_, err = s.ClaimDesignQueue(ctx, chat, turn, 0, run, at)
		designOK(t, err)
		item, err := s.AcceptDesignTurn(ctx, chat, store.DesignTurnInput{Text: "대기 첫 줄\n대기 둘째 줄", Mode: "queue", RequestID: "latest"}, at)
		designOK(t, err)
		if item.Delivery != "queued" {
			t.Fatal("queue fixture", item)
		}
		designOK(t, s.AnswerDesignTurn(ctx, turn, run, "# 이전 답", store.DesignTurnMeta{}, at))
		chats[sources[i].ID], queued = chat, append(queued, item)
	}
	h := designFresh(project, sa)
	checkDesignListQueueRows(t, h, chats, "대기 첫 줄", true)
	for i, item := range queued {
		_, err := stores[i].CancelDesignQueue(ctx, item.ChatID, item.ID, item.EditVersion, at)
		designOK(t, err)
	}
	checkDesignListQueueRows(t, h, chats, "이전 답", false)
}

func checkDesignListQueueRows(t *testing.T, h http.Handler, chats map[string]int64, text string, mine bool) {
	rows := designRead(t, h, "/api/design")["chats"].([]any)
	found := map[string]bool{}
	for _, raw := range rows {
		row := raw.(map[string]any)
		project := row["project"].(string)
		if id, ok := chats[project]; ok && row["id"] == float64(id) {
			if row["preview"] != text || row["preview_mine"] != mine {
				t.Fatalf("queue preview row=%v want=%q mine=%v", row, text, mine)
			}
			found[project] = true
		}
	}
	if len(found) != len(chats) {
		t.Fatal("missing source rows", found, chats)
	}
}

func checkDesignSourceStream(t *testing.T, a, b string, sa, sb *store.Store, source string) {
	ctx, at := contractContext(t), time.Now()
	for _, s := range []*store.Store{sa, sb} {
		run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
		designOK(t, err)
		_, err = s.ClaimDesignQueue(ctx, 1, 1, 0, run, at)
		designOK(t, err)
	}
	signals := newConsoleSignals(t.Context())
	h := uiHandlerSignals(sa, a, "127.0.0.1:1234", "", signals)
	server := httptest.NewServer(h)
	defer server.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/api/design/stream/1?turn=1&run=1&project="+source, nil)
	designOK(t, err)
	req.Host = "localhost:1234"
	response, err := server.Client().Do(req)
	designOK(t, err)
	defer response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal(response.Status)
	}
	scanner := bufio.NewScanner(response.Body)
	if event := designNextEvent(t, scanner); event.event != "snapshot" {
		t.Fatal(event)
	}
	for i, s := range []*store.Store{sa, sb} {
		text := []string{"Alpha only", "Beta only"}[i]
		data, err := json.Marshal(map[string]any{"design_stream": store.DesignStreamEvent{Request: 1, Attempt: 1, Kind: "reply", Op: "append", Text: text}})
		designOK(t, err)
		designOK(t, s.AppendEvent(ctx, 1, "note", string(data), at))
	}
	signals.change(b, []string{"events"})
	event := designNextEvent(t, scanner)
	if event.event != "update" || !strings.Contains(event.raw, "Beta only") || strings.Contains(event.raw, "Alpha only") {
		t.Fatal(event)
	}
	designOK(t, sb.AnswerDesignTurn(ctx, 1, 1, "Beta answer", store.DesignTurnMeta{}, at))
	designOK(t, sb.FinishRun(ctx, 1, "succeeded", "", `{}`, at))
	signals.change(b, []string{"design_turns", "runs"})
	event = designNextEvent(t, scanner)
	if event.event != "terminal" || !strings.Contains(event.raw, "Beta answer") {
		t.Fatal(event)
	}
	_, turns, err := sa.DesignChat(ctx, 1)
	designOK(t, err)
	if turns[0].Complete() {
		t.Fatal("foreign stream changed the startup chat", turns)
	}
}

func designNextEvent(t *testing.T, scanner *bufio.Scanner) screenWire {
	t.Helper()
	event := screenWire{}
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			event.event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			event.raw = strings.TrimPrefix(line, "data: ")
		case line == "" && event.event != "":
			return event
		}
	}
	t.Fatalf("design stream ended: %v", scanner.Err())
	return event
}

func checkDesignStartPathScope(t *testing.T) {
	testHome(t)
	a, sa := executionTestProject(t)
	start := a + string(filepath.Separator) + "."
	labels := map[string]bool{}
	signals := newConsoleSignals(context.Background())
	c := newConsoleControl(context.Background(), start, "", signals)
	c.labelLow = func(path string) error { labels[path] = true; return nil }
	c.unlabelLow = func(path string) error { delete(labels, path); return nil }
	h := uiHandlerControl(sa, start, "127.0.0.1:1234", "", signals, c)
	folder := t.TempDir()
	ctx, at := context.Background(), time.Now()
	chat, err := sa.AddDesignChat(ctx, "sandbox", []string{folder}, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.labelLow(folder); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"chat":%d,"mode":"sandbox","folders":[]}`, chat)
	if out := consolePost(h, "/design/scope", body); out.Code != 200 {
		t.Fatal("scope", out.Code, out.Body)
	}
	if labels[folder] {
		t.Fatal("the console's own dropped folder kept its Low label", labels)
	}
}

func checkDesignScopeLabels(t *testing.T, c *consoleControl, sa *store.Store, chat int64, id, b string) {
	labels := map[string]bool{}
	c.labelLow = func(path string) error { labels[path] = true; return nil }
	c.unlabelLow = func(path string) error { delete(labels, path); return nil }
	folder := t.TempDir()
	ctx, at := context.Background(), time.Now()
	if _, err := sa.AddDesignChat(ctx, "sandbox", []string{folder}, at); err != nil {
		t.Fatal(err)
	}
	if err := c.labelLow(folder); err != nil {
		t.Fatal(err)
	}
	h := uiHandlerControl(sa, c.home, "127.0.0.1:1234", "", c.signals, c)
	for _, folders := range []string{fmt.Sprintf(`[%q]`, folder), `[]`} {
		body := fmt.Sprintf(`{"chat":%d,"mode":"sandbox","folders":%s}`, chat, folders)
		if out := projectRequest(h, "POST", "/design/scope?project="+id, "application/json", body); out.Code != 200 {
			t.Fatal("scope", out.Code, out.Body)
		}
	}
	if !labels[folder] {
		t.Fatal("another project's scope change released a folder its peer still uses", labels)
	}
}

func decideConsoleSourceScope(t *testing.T, h http.Handler, sb *store.Store, id string, wakeA, wakeB <-chan struct{}) {
	ctx, at := context.Background(), time.Now()
	chat, err := sb.AddDesignChat(ctx, "sandbox", nil, at)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := sb.AcceptDesignTurn(ctx, chat, store.DesignTurnInput{Text: "decide"}, at)
	if err != nil {
		t.Fatal(err)
	}
	run, err := sb.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sb.ClaimDesignQueue(ctx, chat, turn.ID, turn.EditVersion, run, at); err != nil {
		t.Fatal(err)
	}
	note, err := json.Marshal(map[string]any{"assistant_ask": store.AssistantAsk{Seq: 1, At: at, Kind: "run", Argv: []string{"echo"}, Cwd: "C:\\work", Reason: "decision"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := sb.AppendEvent(ctx, run, "note", string(note), at); err != nil {
		t.Fatal(err)
	}
	out := projectRequest(h, "POST", "/design/decide?project="+id, "application/json", fmt.Sprintf(`{"run":%d,"seq":1,"decision":"allow"}`, run))
	if out.Code != 200 {
		t.Fatal("decide", out.Code, out.Body)
	}
	awaitSignal(t, wakeB)
	select {
	case <-wakeA:
		t.Fatal("design decide woke the console project")
	default:
	}
	if decision, err := sb.AssistantDecision(ctx, run, 1); err != nil || decision != "allow" {
		t.Fatal(decision, err)
	}
}

func designRead(t *testing.T, h http.Handler, path string) map[string]any {
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", "http://localhost:1234"+path, nil))
	designStatus(t, r, 200, "")
	var value map[string]any
	designOK(t, json.Unmarshal(r.Body.Bytes(), &value))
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
	testHome(t)
	_, s, _, h := writeConsole(t)
	png := designImage(t)
	text := []byte(strings.Repeat("x", 70000))
	files := []map[string]any{{"name": "image.png", "mime": "image/png", "data": png}, {"name": "note.md", "mime": "text/plain", "data": text}}
	body, err := json.Marshal(map[string]any{"text": "files", "attachments": files})
	designOK(t, err)
	if len(body) <= 65536 {
		t.Fatal("fixture must exceed 64 KiB")
	}
	r := consolePost(h, "/design/send", string(body))
	designStatus(t, r, 200, "")
	var ids struct{ Chat, Turn int64 }
	designOK(t, json.Unmarshal(r.Body.Bytes(), &ids))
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
	for _, path := range []string{"/design/register", "/settings/limits"} {
		designStatus(t, consolePost(h, path, string(body)), 400, "JSON body exceeds 64 KiB")
	}
	files[0]["mime"] = "image/jpeg"
	body, err = json.Marshal(map[string]any{"text": "mismatch", "attachments": files})
	designOK(t, err)
	designStatus(t, consolePost(h, "/design/send", string(body)), 400, "image MIME does not match data")
	designStatus(t, consolePost(h, "/design/send", `{"text":"bad","attachments":[{"name":"n","mime":"text/plain","data":"!"}]}`), 400, "")
	designStatus(t, consolePost(h, "/design/send", `{"text":"too big"}`+strings.Repeat(" ", 16*1024*1024)), 400, "JSON body exceeds 16384 KiB")
	designStatus(t, consolePost(h, "/goal/add", issueSpec+strings.Repeat(" ", 16*1024*1024)), 400, "JSON body exceeds 16384 KiB")
	chats, err := s.DesignChats(context.Background())
	if err != nil || len(chats) != 1 {
		t.Fatal(chats, err)
	}
}

func testDesignSendModels(t *testing.T) {
	testHome(t)
	_, s, c, h := writeConsole(t)
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		t.Error("send queried provider")
		return consoleModelList{}, nil
	}
	for _, tc := range []struct {
		name, roles, model, effort string
		catalog, want, code        int
	}{
		{"catalog", `{}`, "chosen", "xhigh", 345678, 345678, 200},
		{"built in", `{}`, "gpt-6.1-sol", "high", 0, 1050000, 200},
		{"unlisted", `{}`, "outside", "high", 345678, 0, 400},
		{"unknown window", `{}`, "chosen", "high", 0, 0, 400},
		{"invalid effort", `{}`, "chosen", "invalid", 345678, 0, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeTestFile(t, settingsFileIn("theora.json"), fmt.Sprintf(`{"roles":%s,"models":{"shown":["codex:chosen","codex:gpt-6.1-sol"],"capabilities":{"codex:chosen":{"context_tokens":%d,"reasoning_efforts":["low","medium","high","xhigh"]}}}}`, tc.roles, tc.catalog))
			before, err := s.DesignChats(t.Context())
			designOK(t, err)
			body, err := json.Marshal(map[string]any{"text": "model test", "model": map[string]string{"provider": "codex", "model": tc.model, "effort": tc.effort}})
			designOK(t, err)
			r := consolePost(h, "/design/send", string(body))
			designStatus(t, r, tc.code, "")
			if tc.code == 400 {
				if tc.name == "unknown window" {
					designStatus(t, r, 400, "이 모델의 컨텍스트 창을 모릅니다. 설정에서 컨텍스트 창을 적으세요")
				}
				chats, err := s.DesignChats(context.Background())
				if err != nil || !reflect.DeepEqual(chats, before) {
					t.Fatal("rejected model changed chats", chats, before, err)
				}
				return
			}
			var ids struct{ Chat, Turn int64 }
			designOK(t, json.Unmarshal(r.Body.Bytes(), &ids))
			_, turns, err := s.DesignChat(context.Background(), ids.Chat)
			designOK(t, err)
			var got map[string]any
			designOK(t, json.Unmarshal([]byte(turns[0].Model), &got))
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
	writeTestFile(t, settingsFileIn("theora.json"), `{"models":{"shown":["codex:gpt-6.1-sol","xai:grok-4.7","claude:claude-opus-5"],"capabilities":{"xai:grok-4.7":{"reasoning_efforts":["low","high"]},"claude:claude-opus-5":{"reasoning_efforts":["low","high"]}}}}`)
	for _, model := range []string{`{"provider":"codex","model":"gpt-6.1-sol","effort":"high","context_tokens":1}`, `{"provider":"xai","model":"grok-4.7","effort":"medium"}`, `{"provider":"claude","model":"claude-opus-5","effort":"xhigh"}`, `{"provider":"bad","model":"m","effort":"high"}`} {
		designStatus(t, consolePost(h, "/design/send", `{"text":"no","model":`+model+`}`), 400, "")
	}
}

func designOK(t *testing.T, err error) {
	if err != nil {
		t.Fatal(err)
	}
}
