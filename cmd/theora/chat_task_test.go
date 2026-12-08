package main_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
)

const chatSpec = `{"outcome":"원문 보존","criteria":[{"text":"원문 일치","verify":"review"}],"out_of_scope":["번역"],"constraints":["줄바꿈 보존"],"base":"main","human_words":[]}`
const chatRules = "Go 코드는 core에 둔다. go build ./..., go test ./..., gofmt를 쓴다. 테스트는 사용자가 하는 일 하나 또는 보는 결과 하나를 그 입구(명령, HTTP API, 화면, 파일·프로세스 같은 바깥 결과)에서 확인한다."
const chatDesign = "설계 항목 하나\n설계 항목 둘"

// chatCacheKey is the request's prompt_cache_key, one per model session.
func chatCacheKey(t *testing.T, r *chatCall) string {
	t.Helper()
	raw, err := io.ReadAll(r.r.Body)
	var body struct {
		Key string `json:"prompt_cache_key"`
	}
	if err == nil {
		err = json.Unmarshal(raw, &body)
	}
	if err != nil || body.Key == "" {
		t.Fatal(string(raw), err)
	}
	return body.Key
}

func (c *consoleTest) chatNoTasks() {
	c.t.Helper()
	if tasks := strings.TrimSpace(c.check("GET", "/api/tasks", "", "", nil, 200)); tasks != "[]" {
		c.t.Fatal(tasks)
	}
}

// chatJudgeHead checks a judge request: only the verdict tool and the design brief.
func chatJudgeHead(t *testing.T, r *chatCall) {
	t.Helper()
	if len(r.Tools) != 1 || r.Tools[0].Name != "verdict" || len(r.Items) != 1 {
		t.Fatal(r.Tools, r.Items)
	}
}

// The assistant registers a Task from the conversation: the harness refuses incomplete
// registrations, the judge model asks for what the design lacks, and the person approves
// the card with the spec and the committed contract. The Task carries the words it came
// from, and its landing, stop and messages show in the conversation.
func TestChatTaskRegistration(t *testing.T) {
	t.Parallel()
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	c, repo, model, _ := chatServer(t)
	writeFile(t, filepath.Join(c.home, "task-listener"), listener.Addr().String())
	for _, args := range [][]string{{"rm", "-q", "CLAUDE.md"}, {"-c", "user.name=Fixture", "-c", "user.email=test@localhost", "commit", "-q", "-m", "no contract"}} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
	}
	writeFile(t, filepath.Join(repo, "CLAUDE.md"), "도우미 전용 지침")
	const first = "첫 말  그대로\n둘째 줄"
	id := c.chatCreate(repo, "default", first)
	m := model.in(c, id)
	req := m.next("chat")
	reject := func(call, spec, want string) {
		t.Helper()
		req = req.check(t, m, "chat", chatFn(call, "task_add", spec), want)
		c.chatNoTasks()
	}
	reject("no-contract", chatSpec, "base main에 프로젝트 계약(AGENTS.md 또는 CLAUDE.md)이 없음")
	req.reply(chatFn("write", "write", fmt.Sprintf(`{"path":"AGENTS.md","content":%q}`, chatRules)))
	c.chatAnswer(id, "write", "AGENTS.md", "allow_once")
	req = m.next("chat")
	reject("uncommitted", chatSpec, "AGENTS.md로 base에 커밋한 뒤 다시 등록")
	const commit = "git add AGENTS.md && git -c user.name=Fixture -c user.email=test@localhost commit -m contract"
	req.reply(chatFn("commit", "shell", fmt.Sprintf(`{"command":%q}`, commit)))
	c.chatAnswer(id, "shell", commit, "allow_once")
	req = m.next("chat")
	if out := req.output(t, "commit"); !strings.HasPrefix(out, "exit_code=0") {
		t.Fatal(out)
	}
	reject("no-scope", strings.Replace(chatSpec, `["번역"]`, `["  "]`, 1), "out_of_scope")
	reject("missing-design", chatDesignSpec("docs/missing.md"), `설계서 "docs/missing.md"`)
	reject("denied-design", chatDesignSpec(filepath.Join(c.home, "config", "console-token")), "권한 규칙으로 거부됨")
	writeFile(t, filepath.Join(repo, "docs", "design.md"), chatDesign)
	c.check("POST", "/api/permissions", fmt.Sprintf(`{"project":%q,"action":"read","target":"docs/design.md","effect":"ask"}`, repo), "", nil, 200)
	req = c.chatJudge(m, req, first)
	log := filepath.Join(c.home, "data", "run-logs", "T-1.log")
	writeFile(t, log, "prior\n")
	req = c.chatRegistration(id, m, req, first)
	verifyDetached(t, listener, func() {}, log, c.home)
	c.chatTaskNews(id, m, req)
}

// chatJudge: a failed or silent judge refuses the registration without its raw text, and a
// judge that finds gaps returns them as questions for the person. Each check is a new session.
func (c *consoleTest) chatJudge(m chatSession, req *chatCall, first string) *chatCall {
	t := c.t
	t.Helper()
	req.reply(chatFn("failed", "task_add", chatSpec))
	m.next("judge").answer <- chatAnswer{res: codex.Response{Status: "failed", Error: "요청에 포함된 원문 표식"}}
	req = m.next("chat")
	if out := req.output(t, "failed"); !strings.HasPrefix(out, "error: 설계 판정 실패") || strings.Contains(out, "원문 표식") {
		t.Fatal(out)
	}
	req.reply(chatFn("unreported", "task_add", chatSpec))
	for range 3 {
		m.next("judge").reply(chatText("판정 중"))
	}
	req = m.next("chat")
	if out := req.output(t, "unreported"); !strings.Contains(out, "보고 없이 종료") {
		t.Fatal(out)
	}
	req.reply(chatFn("incomplete", "task_add", strings.Replace(chatSpec, `"human_words":[]`, `"human_words":[1]`, 1)))
	judge := m.next("judge")
	chatJudgeHead(t, judge)
	var got, want map[string]any
	if err := json.Unmarshal([]byte(chatSpec), &want); err != nil {
		t.Fatal(err)
	}
	delete(want, "base")
	want["human_words"] = []any{first}
	if err := json.Unmarshal([]byte(judge.Items[0].Text), &got); err != nil || !reflect.DeepEqual(got, want) || strings.Contains(judge.Instructions, "도우미 전용 지침") {
		t.Fatal(got, err)
	}
	brief, key := judge.Items[0].Text, chatCacheKey(t, judge)
	judge = judge.check(t, m, "judge", chatFn("invalid", "verdict", `{"missing":null}`), "error:")
	const question = "1. 원문을 어디에서 확인하나요?"
	judge.reply(chatFn("missing", "verdict", fmt.Sprintf(`{"missing":[%q]}`, question)))
	req = m.next("chat")
	if out := req.output(t, "incomplete"); !strings.Contains(out, "설계 미완\n"+question+"\n사람에게 물어 정한 뒤 다시 등록") {
		t.Fatal(out)
	}
	c.chatNoTasks()
	req.reply(chatFn("denied", "task_add", chatSpec))
	judge = m.next("judge")
	chatJudgeHead(t, judge)
	if chatCacheKey(t, judge) == key || judge.Items[0].Text != brief {
		t.Fatal("a new check reuses the last session, or the default words differ")
	}
	judge.reply(chatFn("pass", "verdict", `{"missing":[]}`))
	return req
}

// chatRegistration: the card shows the spec and the contract; a denial returns its reason and
// an approval registers and starts the Task from the words the assistant had received.
func (c *consoleTest) chatRegistration(id string, m chatSession, req *chatCall, first string) *chatCall {
	t := c.t
	t.Helper()
	path := "/api/conversations/" + id
	pending := c.chatWait(id, "permission").Pending
	if pending == nil || pending.Rule == nil || !pending.Rule.Locked || pending.Spec == nil || pending.Spec.Outcome != "원문 보존" {
		t.Fatal(pending)
	}
	c.check("POST", path+"/permissions/"+pending.ID, `{"decision":"deny","reason":"기준 보완"}`, "", nil, 200)
	req = m.next("chat")
	if out := req.output(t, "denied"); !strings.Contains(out, "기준 보완") {
		t.Fatal(out)
	}
	c.chatNoTasks()
	return c.checkRegistrationApproved(id, m, req, first)
}

// checkRegistrationApproved: the card shows the contract and the words; an approval registers
// and starts the Task from the words the assistant had received.
func (c *consoleTest) checkRegistrationApproved(id string, m chatSession, req *chatCall, first string) *chatCall {
	t := c.t
	t.Helper()
	path := "/api/conversations/" + id
	c.reviewRegistrationDesign(id, m, req)
	pending := c.chatWait(id, "permission").Pending
	if pending == nil || pending.ContractName != "AGENTS.md" || pending.ContractText != chatRules || !slices.Equal(pending.Words, []int{1}) {
		t.Fatal(pending)
	}
	if pending.Spec == nil || !slices.Equal(pending.Spec.Design, []string{"docs/design.md"}) {
		t.Fatal("approval card lacks the referenced design", pending)
	}
	c.chatSend(id, "승인 대기 중에 보낸 새 말", false)
	c.check("POST", path+"/permissions/"+pending.ID, `{"decision":"allow_once"}`, "", nil, 200)
	req = m.next("chat")
	if out := req.output(t, "allowed"); !strings.Contains(out, "T-1") {
		t.Fatal(out)
	}
	var detail store.ConsoleDetail
	c.getJSON("/api/tasks/T-1", &detail)
	if o := detail.Origin; o == nil || o.Conversation != id || len(o.Words) != 1 || o.Words[0].Body != first || o.Words[0].Seq != 1 {
		t.Fatal(detail.Origin)
	}
	saved, err := c.db.TaskRun("T-1")
	if err != nil || saved == nil {
		t.Fatal(saved, err)
	}
	checkChatDesign(t, saved.Spec)
	return req
}

func (c *consoleTest) reviewRegistrationDesign(id string, m chatSession, req *chatCall) {
	c.t.Helper()
	req.reply(chatFn("allowed", "task_add", chatDesignSpec("docs/design.md")))
	read := c.chatWait(id, "permission").Pending
	if read == nil || read.Action != "read" || read.Tool != "read" || filepath.Base(read.Target) != "design.md" {
		c.t.Fatal("expected a separate read permission for the design", read)
	}
	c.check("POST", "/api/conversations/"+id+"/permissions/"+read.ID, `{"decision":"allow_once"}`, "", nil, 200)
	judge := m.next("judge")
	checkChatDesign(c.t, []byte(judge.Items[0].Text))
	judge.reply(chatFn("pass", "verdict", `{"missing":[]}`))
}

func checkChatDesign(t *testing.T, data []byte) {
	t.Helper()
	var spec struct {
		Design []struct{ Path, Content string }
	}
	if err := json.Unmarshal(data, &spec); err != nil || len(spec.Design) != 1 || spec.Design[0].Path != "docs/design.md" || spec.Design[0].Content != chatDesign {
		t.Fatal("expected registered design and its contents", string(data), err)
	}
}

func chatDesignSpec(name string) string {
	return strings.TrimSuffix(chatSpec, "}") + fmt.Sprintf(`,"design":[%q]}`, name)
}

// chatTaskNews: a tell the assistant sends shows until delivered and cannot be withdrawn after;
// the Task's landing and stop reach the conversation and the next model call. A word held for
// the turn's end keeps the words after it for the next Task.
func (c *consoleTest) chatTaskNews(id string, m chatSession, req *chatCall) {
	t := c.t
	t.Helper()
	req = req.check(t, m, "chat", chatFn("tell", "tell", `{"id":"T-1","text":"전할 말"}`), "T-1 메시지")
	var v conversation.View
	c.getJSON("/api/conversations/"+id+"?limit=200", &v)
	i := slices.IndexFunc(v.Items, func(it conversation.Item) bool { return it.Kind == "tell" })
	if i < 0 || v.Items[i].Task != "T-1" || v.Items[i].Delivered != nil {
		t.Fatal(v.Items)
	}
	_, commit, err := c.db.BeginDelivery(t.Context(), "T-1")
	if err == nil {
		err = commit(true)
	}
	if err != nil {
		t.Fatal(err)
	}
	c.check("DELETE", fmt.Sprintf("/api/tasks/T-1/messages/%d", v.Items[i].MessageID), "", "", nil, 400)
	for _, d := range []store.Decision{{Kind: "landing", Actor: "harness", Choice: "main 123", Reason: "push 성공"}, {Kind: "stop", Actor: "harness", Choice: "canceled", Reason: "사람이 멈춤"}} {
		if err := c.db.Decision("T-1", d); err != nil {
			t.Fatal(err)
		}
	}
	req.reply(chatFn("note", "read", `{"path":"AGENTS.md"}`))
	req = m.next("chat")
	if !req.has("T-1 착륙: main 123 · push 성공") || !req.has("T-1 멈춤: canceled · 사람이 멈춤") {
		t.Fatal(req.Items)
	}
	c.getJSON("/api/conversations/"+id+"?limit=200", &v)
	if !slices.ContainsFunc(v.Items, func(it conversation.Item) bool { return it.Kind == "notice" && strings.Contains(it.Text, "T-1 착륙") }) ||
		!slices.ContainsFunc(v.Items, func(it conversation.Item) bool { return it.Kind == "tell" && it.Delivered != nil }) {
		t.Fatal(v.Items)
	}
	// Held words: 끝나면 (later) waits for the turn's end; 다음 Task goes now but stays with it.
	c.chatSend(id, "끝나면", true)
	c.chatSend(id, "다음 Task", false)
	req = c.chatOrigin(id, m, req, "early", "승인 대기 중에 보낸 새 말")
	req.reply(chatText("등록했습니다"))
	req = m.next("chat")
	req = c.chatOrigin(id, m, req, "late", "승인 대기 중에 보낸 새 말", "끝나면", "다음 Task")
	req.reply(chatText("끝"))
	c.chatWait(id, "idle")
}

// chatOrigin registers a Task and checks the words the judge and the card show for it.
func (c *consoleTest) chatOrigin(id string, m chatSession, req *chatCall, call string, words ...string) *chatCall {
	t := c.t
	t.Helper()
	req.reply(chatFn(call, "task_add", strings.Replace(chatSpec, `,"human_words":[]`, "", 1)))
	judge := m.next("judge")
	var brief struct {
		Words []string `json:"human_words"`
	}
	if err := json.Unmarshal([]byte(judge.Items[0].Text), &brief); err != nil || !slices.Equal(brief.Words, words) {
		t.Fatal(judge.Items[0].Text, err)
	}
	judge.reply(chatFn("pass", "verdict", `{"missing":[]}`))
	pending := c.chatWait(id, "permission").Pending
	if pending == nil || len(pending.Words) != len(words) {
		t.Fatal(pending)
	}
	c.check("POST", "/api/conversations/"+id+"/permissions/"+pending.ID, `{"decision":"deny"}`, "", nil, 200)
	return m.next("chat")
}
