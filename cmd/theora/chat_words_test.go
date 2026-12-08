package main_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
)

// chatPlaced checks the words drawn in the conversation, in delivery order, and those waiting.
func chatPlaced(t *testing.T, v conversation.View, delivered []int, waiting ...int) {
	t.Helper()
	var got, wait []int
	for _, it := range v.Items {
		if it.Kind == "human" {
			got = append(got, it.Seq)
		}
	}
	for _, w := range v.Waiting {
		wait = append(wait, w.Seq)
	}
	if !slices.Equal(got, delivered) || !slices.Equal(wait, waiting) {
		t.Fatal("delivered", got, "waiting", wait)
	}
}

// chatHumans checks which of words the request carries, in order.
func chatHumans(t *testing.T, req *chatCall, words []string, want ...string) {
	t.Helper()
	var got []string
	for _, w := range req.humans() {
		if slices.Contains(words, w) {
			got = append(got, w)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func (c *consoleTest) chatDelivery(id string, seq int, delivery string, status int) {
	c.t.Helper()
	c.check("PUT", fmt.Sprintf("/api/conversations/%s/words/%d", id, seq), `{"delivery":"`+delivery+`"}`, "", nil, status)
}

// Words sent while the assistant works go before its next model call or after its turn,
// as chosen; the choice can change or the word be withdrawn until it goes.
func TestChatWordsWhileWorking(t *testing.T) {
	t.Parallel()
	c, repo, model, _ := chatServer(t)
	writeFile(t, filepath.Join(repo, "note.txt"), "검색\n")
	const original = "초기 검색 지시 원문을 그대로 전달"
	id := c.chatCreate(repo, "auto", original)
	m := model.in(c, id)
	req := m.next("chat")
	// The call for 시작 is in flight: every word below arrives while the assistant works.
	for _, w := range []struct {
		text  string
		later bool
	}{{"끝나면 1", true}, {"바로", false}, {"끝나면 2", true}, {"바로 바꿈", true}, {"거둠", false}} {
		c.chatSend(id, w.text, w.later)
	}
	c.chatDelivery(id, 5, "now", 200)
	c.chatDelivery(id, 6, "withdrawn", 200)
	words := []string{original, "끝나면 1", "바로", "끝나면 2", "바로 바꿈", "거둠"}
	req.reply(chatFn("read", "read", `{"path":"note.txt"}`))
	req = m.next("chat")
	if out := req.output(t, "read"); !strings.Contains(out, "검색") {
		t.Fatal(out)
	}
	chatHumans(t, req, words, original, "바로", "바로 바꿈")
	chatPlaced(t, c.chatWait(id, "working"), []int{1, 3, 5}, 2, 4)
	c.chatDelivery(id, 3, "later", 400)
	c.chatDelivery(id, 6, "now", 400)
	req.reply(chatText("첫 답"))
	req = m.next("chat")
	chatHumans(t, req, words, original, "바로", "바로 바꿈", "끝나면 1", "끝나면 2")
	chatPlaced(t, c.chatWait(id, "working"), []int{1, 3, 5, 2, 4})
	req = c.chatWithdrawRace(id, m, req)
	c.checkCompactedChatWords(id, m, req, original)
	c.chatWordsWhilePreparing(repo)
}

// The completed word leaves the model request. A later word arriving at the
// compaction boundary and the other active directions reach the assistant.
func (c *consoleTest) checkCompactedChatWords(id string, m chatSession, req *chatCall, original string) {
	t := c.t
	t.Helper()
	req.answer <- chatAnswer{res: codex.Response{Items: []codex.Item{chatText("둘째 답")}, Usage: codex.Usage{Input: 81000, Output: 2}}}
	c.chatWait(id, "idle")
	const next = "이번 차례의 새 지시"
	c.chatSend(id, next, false)
	prefetch := m.next("chat")
	prompt := prefetch.Items[len(prefetch.Items)-1].Text
	_, ids, ok := strings.Cut(prompt, "지시 번호: [")
	var first int
	if !ok {
		t.Fatal("missing instruction numbers", prompt)
	}
	if _, err := fmt.Sscanf(ids, "%d", &first); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"plan": "새 지시 확인", "remaining": []string{"새 말에 답하기"}, "decisions": []string{}, "findings": []string{}, "blockers": []string{}, "discarded": []string{}, "title": "검색 완료", "decision": "출력 확인", "history": "검색 결과를 확인했다.", "instructions": []map[string]any{{"id": first, "status": "끝남"}}})
	prefetch.reply(chatText(string(data)))
	live := m.next("chat")
	raw, err := json.Marshal(live.Items)
	if err != nil || strings.Contains(string(raw), original) || !strings.Contains(string(raw), "# 지시 장부") {
		t.Fatal(err, string(raw))
	}
	chatHumans(t, live, []string{original, "바로", next}, "바로", next)
	live.reply(chatText("압축 뒤 답"))
	c.chatWait(id, "idle")
}

// chatWithdrawRace withdraws a word while the next model call takes it: either the
// withdrawal wins and the word never goes, or it is refused because the word went.
func (c *consoleTest) chatWithdrawRace(id string, m chatSession, req *chatCall) *chatCall {
	t := c.t
	t.Helper()
	cookie := &http.Cookie{Name: "theora_console", Value: readConsoleToken(t, c.home)}
	for i := range 8 {
		word := fmt.Sprint("경주 ", i)
		c.chatSend(id, word, false)
		var v conversation.View
		c.getJSON("/api/conversations/"+id, &v)
		seq := 0
		for _, w := range v.Waiting {
			if w.Body == word {
				seq = w.Seq
			}
		}
		if seq == 0 {
			t.Fatal(v.Waiting)
		}
		status := make(chan int, 1)
		go func() {
			r, err := http.NewRequest("PUT", fmt.Sprintf("%s/api/conversations/%s/words/%d", c.url, id, seq), strings.NewReader(`{"delivery":"withdrawn"}`))
			if err != nil {
				t.Error(err)
				status <- 0
				return
			}
			r.AddCookie(cookie)
			r.Header.Set("Sec-Fetch-Site", "same-origin")
			resp, err := http.DefaultClient.Do(r)
			if err != nil {
				t.Error(err)
				status <- 0
				return
			}
			resp.Body.Close()
			status <- resp.StatusCode
		}()
		call := fmt.Sprint("race", i)
		req.reply(chatFn(call, "read", `{"path":"note.txt"}`))
		req = m.next("chat")
		withdrawn := <-status == 200
		if withdrawn == slices.Contains(req.humans(), word) {
			t.Fatalf("withdrawn %t, request carries %q: %t", withdrawn, word, !withdrawn)
		}
	}
	return req
}

// Words sent while the session prepares read as sent: there is no turn to choose a timing against.
func (c *consoleTest) chatWordsWhilePreparing(repo string) {
	t := c.t
	t.Helper()
	dir, err := config.SecretsDir(c.profile)
	if err != nil {
		t.Fatal(err)
	}
	// sort answers only at the end of its input, so the session stays preparing.
	writeFile(t, filepath.Join(dir, "mcp.json"), `{"servers":{"hang":{"command":["sort"]}}}`)
	id := c.chatCreate(repo, "auto", "준비 중 시작")
	c.chatSend(id, "끝나면", true)
	v := c.chatWait(id, "preparing")
	var sent []int
	for _, it := range v.Sent {
		sent = append(sent, it.Seq)
	}
	if !slices.Equal(sent, []int{1, 2}) || len(v.Waiting) != 0 || v.Sent[0].Text != "준비 중 시작" {
		t.Fatal(v.Sent, v.Waiting)
	}
}

// Stopping the assistant cancels the model call in flight and the foreground command, keeps
// words held for the turn's end until the person sends them, and leaves a background
// command running for the next turn.
func TestChatStop(t *testing.T) {
	t.Parallel()
	c, repo, model, _ := chatServer(t)
	started := make(chan string, 2)
	hold := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- r.URL.Path
		<-r.Context().Done()
	}))
	defer hold.Close()
	defer hold.CloseClientConnections()
	id := c.chatCreate(repo, "auto", "길게 일하기")
	m := model.in(c, id)
	req := m.next("chat")
	c.chatSend(id, "멈춘 뒤에는 붙잡음", true)
	c.check("POST", "/api/conversations/"+id+"/interrupt", "", "", nil, 200)
	chatPlaced(t, c.chatWait(id, "idle"), []int{1}, 2)
	select {
	case <-req.r.Context().Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the model call in flight was not canceled")
	}
	// Still held: a delivered word could no longer change its timing.
	c.chatDelivery(id, 2, "now", 200)
	req = m.next("chat")
	if last := req.Items[len(req.Items)-1]; last.Text != "멈춘 뒤에는 붙잡음" || !slices.Contains(req.humans(), "길게 일하기") {
		t.Fatal(req.humans())
	}
	background := fmt.Sprintf("echo listening; curl -s %s/bg", hold.URL)
	if runtime.GOOS == "windows" {
		background = fmt.Sprintf("echo listening& curl -s %s/bg", hold.URL)
	}
	bg, _ := json.Marshal(map[string]any{"command": background, "background": true})
	fg, _ := json.Marshal(map[string]any{"command": "curl -s " + hold.URL + "/fg"})
	req.reply(chatFn("bg", "shell", string(bg)), chatFn("fg", "shell", string(fg)))
	// curl asks by a default rule; the person allows each once.
	for _, line := range []string{background, "curl -s " + hold.URL + "/fg"} {
		c.chatAnswer(id, "shell", line, "allow_once")
	}
	for range 2 {
		awaitChatSignal(c, id, "curl request", started)
	}
	c.check("POST", "/api/conversations/"+id+"/interrupt", "", "", nil, 200)
	c.chatWait(id, "idle")
	c.chatSend(id, "출력 읽기", false)
	req = m.next("chat")
	if out := req.output(t, "fg"); !strings.Contains(out, "멈") {
		t.Fatal(out)
	}
	n, ok := strings.CutPrefix(req.output(t, "bg"), "id=")
	if !ok {
		t.Fatal(req.output(t, "bg"))
	}
	for i := 0; ; i++ {
		req.reply(chatFn(fmt.Sprint("poll", i), "shell_output", `{"id":`+n+`}`))
		req = m.next("chat")
		out := req.output(t, fmt.Sprint("poll", i))
		if !strings.HasPrefix(out, "running") {
			t.Fatal(out)
		}
		if strings.Contains(out, "listening") {
			break
		}
	}
	req.reply(chatFn("stop", "shell_stop", `{"id":`+n+`}`))
	req = m.next("chat")
	if out := req.output(t, "stop"); out != "ok" {
		t.Fatal(out)
	}
	req.reply(chatText("끝"))
	c.chatWait(id, "idle")
}

// The model and the todo list a person changes mid-turn apply from the next model call.
func TestChatChangesWhileWorking(t *testing.T) {
	t.Parallel()
	c, repo, model, _ := chatServer(t)
	writeFile(t, filepath.Join(c.profile, ".theora", "secrets", "coral-auth.json"), `{"provider":"coral","api_key":"fixture"}`)
	writeFile(t, filepath.Join(repo, "note.txt"), "검색\n")
	id := c.chatCreate(repo, "auto", "첫 턴")
	path := "/api/conversations/" + id
	m := model.in(c, id)
	req := m.next("chat")
	c.check("PUT", path+"/model", `{"provider":"codex","model":"next","effort":"high"}`, "", nil, 200)
	c.check("PUT", path+"/todos", `{"items":[{"body":"확인할 일","status":"doing","source_seq":1}]}`, "", nil, 200)
	c.check("PUT", path+"/todos", `{"items":[{"body":"없는 원문","status":"done","source_seq":9}]}`, "", nil, 400)
	var v conversation.View
	c.getJSON(path, &v)
	if len(v.Todos) != 1 || v.Todos[0].Body != "확인할 일" {
		t.Fatal(v.Todos)
	}
	req.reply(chatFn("read", "read", `{"path":"note.txt"}`))
	req = m.next("next")
	if req.Effort != "high" || !strings.Contains(req.output(t, "read"), "검색") || !req.has(`사람이 바꾼 할 일 목록: [{"body":"확인할 일","status":"doing","source_seq":1}]`) {
		t.Fatalf("effort %s, items %+v", req.Effort, req.Items)
	}
	c.check("PUT", path+"/model", `{"provider":"coral","model":"other","effort":"high"}`, "", nil, 200)
	req.reply(chatFn("todo", "todo", `{"items":[{"body":"도우미가 정한 일","status":"todo"}]}`))
	req = m.next("other")
	if last := req.Items[len(req.Items)-1]; !strings.Contains(last.Text, "codex/next(high)에서 coral/other(high)로") || req.output(t, "todo") != "할 일 목록을 저장함" {
		t.Fatalf("provider change notice missing: %+v", req.Items)
	}
	req.reply(chatText("새 모델 답"))
	v = c.chatWait(id, "idle")
	if v.Model != (config.Target{Provider: "coral", Model: "other", Effort: "high"}) || len(v.Todos) != 1 || v.Todos[0].Body != "도우미가 정한 일" ||
		!slices.ContainsFunc(v.Items, func(it conversation.Item) bool {
			return it.Kind == "notice" && strings.Contains(it.Text, "추론 기록")
		}) {
		t.Fatalf("model %+v, todos %+v, items %+v", v.Model, v.Todos, v.Items)
	}
}
