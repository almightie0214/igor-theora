package conversation_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type assistant struct {
	requests chan codex.Request
	replies  chan codex.Response
}

func (*assistant) Window(context.Context, string, string) (int, error) { return 100000, nil }
func (*assistant) RefreshWindow(context.Context, string, string) (int, int, error) {
	return 100000, 100000, nil
}
func (a *assistant) Complete(ctx context.Context, r codex.Request) (codex.Response, error) {
	select {
	case a.requests <- r:
	case <-ctx.Done():
		return codex.Response{}, ctx.Err()
	}
	select {
	case res := <-a.replies:
		return res, nil
	case <-ctx.Done():
		return codex.Response{}, ctx.Err()
	}
}

type chat struct {
	t        *testing.T
	ctx      context.Context
	repo     string
	db       *store.Store
	opts     conversation.Options
	engine   *conversation.Engine
	provider *assistant
	judge    *chat
	launched chan string
	id       string
}

var testModel = config.Target{Provider: "test", Model: "a", Effort: "high"}

func setup(t *testing.T) *chat {
	t.Helper()
	home := testdir.Home(t)
	repo := testdir.New(t)
	for _, args := range [][]string{{"init", "-b", "main"}, {"-c", "user.name=Fixture", "-c", "user.email=test@localhost", "commit", "--allow-empty", "-m", "fixture"}} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "note.txt"), []byte("검색\n찾을 낱말\n"), 0600); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(home, "theora-worker.exe")
	testdir.Worker(t, exe)
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	c := &chat{t: t, ctx: ctx, repo: repo, db: db, provider: &assistant{make(chan codex.Request), make(chan codex.Response)}, launched: make(chan string, 2)}
	c.judge = &chat{t: t, ctx: ctx, provider: &assistant{make(chan codex.Request), make(chan codex.Response)}}
	p := c.provider
	c.opts = conversation.Options{Home: home, Worker: exe, Store: db, Chat: func(config.Target) session.Provider { return p }, Judge: c.judge.provider, RunTask: func(id string) error { c.launched <- id; return nil }}
	c.engine = conversation.New(ctx, c.opts)
	t.Cleanup(func() { c.engine.Close() })
	return c
}
func (c *chat) req() codex.Request {
	c.t.Helper()
	select {
	case req := <-c.provider.requests:
		return req
	case <-c.ctx.Done():
		c.t.Fatal(c.ctx.Err())
	}
	return codex.Request{}
}
func (c *chat) reply(i codex.Item) {
	c.t.Helper()
	c.respond(codex.Response{Provider: "test", Model: "test", Status: "completed", Items: []codex.Item{i}, Usage: codex.Usage{Input: 11, Output: 2}})
}
func (c *chat) respond(res codex.Response) {
	c.t.Helper()
	select {
	case c.provider.replies <- res:
	case <-c.ctx.Done():
		c.t.Fatal(c.ctx.Err())
	}
}
func (c *chat) wait(status string) conversation.View {
	c.t.Helper()
	for {
		v, err := c.engine.View(c.ctx, c.id, 0, 100)
		if err != nil {
			c.t.Fatal(err)
		}
		if v.Status == status {
			return v
		}
		if v.Status == "error" {
			events, _ := c.db.Events(0, 100)
			c.t.Fatalf("대화 오류: %+v", events)
		}
		if err := c.db.WaitChange(c.ctx); err != nil {
			c.t.Fatalf("상태 %s 대기: %v", status, err)
		}
	}
}
func call(id, name, args string) codex.Item {
	return codex.Item{Kind: "function_call", CallID: id, Name: name, Arguments: args}
}
func message(text string) codex.Item {
	return codex.Item{Kind: "message", Role: "assistant", Text: text}
}

// A model chosen mid-turn answers the next call; another provider gets a notice of what does not carry over.
func TestModelChangeAppliesToNextCall(t *testing.T) {
	c := setup(t)
	record, err := c.engine.Create(c.ctx, c.repo, "", "auto", testModel, "첫 턴", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.id = record.ID
	first := c.provider
	c.req()
	next := &assistant{make(chan codex.Request), make(chan codex.Response)}
	c.engine.SetProviders(func(m config.Target) session.Provider {
		if m.Model == "b" {
			return next
		}
		return first
	}, nil, nil, nil)
	same := config.Target{Provider: testModel.Provider, Model: "b", Effort: "low"}
	if err := c.engine.SetModel(c.id, same); err != nil {
		t.Fatal(err)
	}
	c.reply(call("read", "read", `{"path":"note.txt"}`))
	c.provider = next
	checkOutput(t, c.req(), "read", "검색")
	other := config.Target{Provider: "other", Model: "b", Effort: "high"}
	if err := c.engine.SetModel(c.id, other); err != nil {
		t.Fatal(err)
	}
	c.reply(call("read2", "read", `{"path":"note.txt"}`))
	req := c.req()
	if last := req.Items[len(req.Items)-1]; !strings.Contains(last.Text, "test/b(low)에서 other/b(high)로") {
		t.Fatalf("provider 변경 알림 누락: %+v", last)
	}
	c.reply(message("새 모델 답"))
	v := c.wait("idle")
	if v.Model != other || !slices.ContainsFunc(v.Items, func(it conversation.Item) bool {
		return it.Kind == "notice" && strings.Contains(it.Text, "추론 기록")
	}) {
		t.Fatalf("대화 모델 또는 알림: %+v %+v", v.Model, v.Items)
	}
	if err := c.engine.SetModel(c.id, config.Target{Provider: "other"}); err == nil {
		t.Fatal("모델 없는 대상을 받아들임")
	}
}
func checkOutput(t *testing.T, req codex.Request, id, want string) {
	t.Helper()
	for _, item := range req.Items {
		if item.Kind == "function_call_output" && item.CallID == id && strings.Contains(item.Output, want) {
			return
		}
	}
	t.Fatalf("결과 %s %q 누락: %+v", id, want, req.Items)
}
func TestConversationTurn(t *testing.T) {
	c := setup(t)
	if err := os.WriteFile(filepath.Join(c.repo, "CLAUDE.md"), []byte("도우미 전용 지침"), 0600); err != nil {
		t.Fatal(err)
	}
	const first = "첫 말  그대로\n둘째 줄"
	img, err := base64.StdEncoding.DecodeString("R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==")
	if err != nil {
		t.Fatal(err)
	}
	record, err := c.engine.Create(c.ctx, c.repo, "", "", testModel, first, []codex.Image{{Mime: "image/gif", Data: img}})
	if err != nil {
		t.Fatal(err)
	}
	c.id = record.ID
	req := c.req()
	last := req.Items[len(req.Items)-1]
	if last.Text != first || len(last.Images) != 1 || !bytes.Equal(last.Images[0].Data, img) {
		t.Fatalf("첫 입력 %+v", last)
	}
	word, err := c.db.HumanWord(c.id, 1)
	if err != nil || word.Body != first || word.Delivery != "delivered" {
		t.Fatal(word, err)
	}
	if req.Stream == nil {
		t.Fatal("주 요청에 흘림 콜백 없음")
	}
	req.Stream(codex.StreamEvent{Text: "이전"})
	req.Stream(codex.StreamEvent{Restart: true})
	req.Stream(codex.StreamEvent{Text: "새 조각"})
	v := c.wait("working")
	if v.Stream != "새 조각" || len(v.Items) != 1 || len(v.Items[0].Images) != 1 {
		t.Fatal(v)
	}
	c.reply(call("s", "search", `{"pattern":"낱말","glob":"*.txt"}`))
	checkOutput(t, c.req(), "s", "note.txt:2:찾을 낱말")
	c.reviewTask(first)
	c.checkOrigin(first)
	c.finishTurn()
	c.resumeTurn()
}

const designSpec = `{"outcome":"원문 보존","criteria":[{"text":"원문 일치","verify":"review"}],"out_of_scope":["번역"],"constraints":["줄바꿈 보존"],"base":"main","human_words":[]}`
const projectRules = "Go 코드는 core에 둔다. go build ./..., go test ./..., gofmt를 쓰고 경계에서 테스트한다."

func (c *chat) rejectTask(id, spec, want string) {
	c.t.Helper()
	c.reply(call(id, "task_add", spec))
	checkOutput(c.t, c.req(), id, want)
	c.noTasks()
}

func (c *chat) noTasks() {
	c.t.Helper()
	tasks, err := c.db.Tasks()
	if err != nil || len(tasks) != 0 {
		c.t.Fatal(tasks, err)
	}
}

func (c *chat) commitContract() {
	c.t.Helper()
	c.reply(call("write", "write", fmt.Sprintf(`{"path":"AGENTS.md","content":%q}`, projectRules)))
	c.allow("write", "AGENTS.md")
	checkOutput(c.t, c.req(), "write", "ok")
	c.rejectTask("uncommitted", designSpec, "AGENTS.md로 base에 커밋한 뒤 다시 등록")
	const commit = "git add AGENTS.md CLAUDE.md && git -c user.name=Fixture -c user.email=test@localhost commit -m contract"
	c.reply(call("commit", "shell", fmt.Sprintf(`{"command":%q}`, commit)))
	c.allow("shell", commit)
	checkOutput(c.t, c.req(), "commit", "exit_code=0")
}

func (c *chat) reviewTask(first string) {
	t := c.t
	t.Helper()
	c.rejectTask("no-contract", designSpec, "base main에 프로젝트 계약(AGENTS.md 또는 CLAUDE.md)이 없음")
	c.commitContract()
	c.rejectTask("no-scope", strings.Replace(designSpec, `["번역"]`, `["  "]`, 1), "out_of_scope")
	c.checkJudgeFailures()
	req := c.checkIncompleteDesign(first)
	c.reply(call("denied", "task_add", designSpec))
	next := c.judge.req()
	readerHead(t, next, "verdict")
	if next.RunID == req.RunID || next.Items[0].Text != req.Items[0].Text {
		t.Fatal("새 판정의 맥락 또는 기본 사람 원문 범위가 잘못됨")
	}
	c.checkRegistration()
}

func (c *chat) checkJudgeFailures() {
	t := c.t
	t.Helper()
	c.engine.SetProviders(c.opts.Chat, nil, nil, nil)
	c.rejectTask("no-provider", designSpec, "provider: roles.reviewer 설정 없음")
	c.engine.SetProviders(c.opts.Chat, nil, c.opts.Judge, nil)
	c.reply(call("failed", "task_add", designSpec))
	c.judge.req()
	c.judge.respond(codex.Response{Status: "failed", Error: "요청에 포함된 원문 표식"})
	req := c.req()
	checkOutput(t, req, "failed", "error: 설계 판정 실패")
	for _, item := range req.Items {
		if strings.Contains(item.Output, "요청에 포함된 원문 표식") {
			t.Fatal(item.Output)
		}
	}
	c.reply(call("unreported", "task_add", designSpec))
	for range 3 {
		c.judge.req()
		c.judge.reply(message("판정 중"))
	}
	checkOutput(t, c.req(), "unreported", "보고 없이 종료")
}

func (c *chat) checkIncompleteDesign(first string) codex.Request {
	t := c.t
	t.Helper()
	c.reply(call("incomplete", "task_add", strings.Replace(designSpec, `"human_words":[]`, `"human_words":[1]`, 1)))
	req := c.judge.req()
	readerHead(t, req, "verdict")
	var got, want map[string]any
	if err := json.Unmarshal([]byte(designSpec), &want); err != nil {
		t.Fatal(err)
	}
	delete(want, "base")
	want["human_words"] = []any{first}
	if err := json.Unmarshal([]byte(req.Items[0].Text), &got); err != nil || !reflect.DeepEqual(got, want) || strings.Contains(req.Instructions, "도우미 전용 지침") {
		t.Fatal(got, err)
	}
	c.judge.reply(call("invalid", "verdict", `{"missing":null}`))
	checkOutput(t, c.judge.req(), "invalid", "error:")
	const question = "1. 원문을 어디에서 확인하나요?"
	c.judge.reply(call("missing", "verdict", fmt.Sprintf(`{"missing":[%q]}`, question)))
	checkOutput(t, c.req(), "incomplete", "설계 미완\n"+question+"\n사람에게 물어 정한 뒤 다시 등록")
	c.noTasks()
	return req
}

func (c *chat) checkRegistration() {
	t := c.t
	t.Helper()
	c.judge.reply(call("pass", "verdict", `{"missing":[]}`))
	pending := c.wait("permission").Pending
	if pending == nil || pending.Rule == nil || !pending.Rule.Locked || pending.Spec == nil || pending.Spec.Outcome != "원문 보존" {
		t.Fatal(pending)
	}
	if err := c.engine.Reply(c.id, pending.ID, conversation.Answer{Decision: "deny", Reason: "기준 보완"}); err != nil {
		t.Fatal(err)
	}
	checkOutput(t, c.req(), "denied", "기준 보완")
	c.noTasks()
	c.reply(call("allowed", "task_add", designSpec))
	c.judge.req()
	c.judge.reply(call("pass", "verdict", `{"missing":[]}`))
	pending = c.wait("permission").Pending
	if pending == nil || pending.ContractName != "AGENTS.md" || pending.ContractText != projectRules || !slices.Equal(pending.Words, []int{1}) {
		t.Fatal(pending)
	}
	if err := c.engine.Send(c.id, "승인 대기 중에 보낸 새 말", nil, false); err != nil {
		t.Fatal(err)
	}
	if err := c.engine.Reply(c.id, pending.ID, conversation.Answer{Decision: "allow_once"}); err != nil {
		t.Fatal(err)
	}
	checkOutput(t, c.req(), "allowed", "T-1")
}

func (c *chat) checkOrigin(first string) {
	t := c.t
	t.Helper()
	select {
	case id := <-c.launched:
		if id != "T-1" {
			t.Fatal(id)
		}
	default:
		t.Fatal("실행 요청 누락")
	}
	origin, err := c.db.Origin("T-1")
	if err != nil || origin == nil || origin.Conversation != c.id || len(origin.Words) != 1 || origin.Words[0].Body != first || origin.Words[0].Seq != 1 {
		t.Fatal(origin, err)
	}
}

func (c *chat) finishTurn() {
	t := c.t
	t.Helper()
	c.reply(message("등록했습니다"))
	v := c.wait("idle")
	if v.Stream != "" || v.Pending != nil || !v.Unread || v.Items[len(v.Items)-1].Text != "등록했습니다" {
		t.Fatal(v)
	}
	tail, err := c.engine.View(c.ctx, c.id, 0, 1)
	if err != nil || len(tail.Items) != 1 || tail.Items[0].Kind != "assistant" {
		t.Fatal(tail, err)
	}
	older, err := c.engine.View(c.ctx, c.id, tail.Items[0].ID, 1)
	if err != nil || len(older.Items) != 1 || older.Items[0].ID >= tail.Items[0].ID {
		t.Fatal(older, err)
	}
}

func (c *chat) resumeTurn() {
	t := c.t
	t.Helper()
	c.engine.Close()
	if err := c.db.SetTodos(c.id, []store.Todo{{Body: "확인할 일", Status: "doing"}}, true); err != nil {
		t.Fatal(err)
	}
	c.engine = conversation.New(c.ctx, c.opts)
	if err := c.engine.Send(c.id, "이어가기", nil, false); err != nil {
		t.Fatal(err)
	}
	req := c.req()
	count := 0
	for _, i := range req.Items {
		if i.Text == "이어가기" {
			count++
		}
	}
	has := func(text string) bool {
		return slices.ContainsFunc(req.Items, func(i codex.Item) bool { return strings.Contains(i.Text, text) })
	}
	if count != 1 || !has("확인할 일") || !has("등록했습니다") {
		t.Fatal(req.Items)
	}
	c.reply(call("resumed", "task_add", designSpec))
	brief := c.judge.req().Items[0].Text
	var evidence struct {
		Words []string `json:"human_words"`
	}
	if err := json.Unmarshal([]byte(brief), &evidence); err != nil || !slices.Equal(evidence.Words, []string{"승인 대기 중에 보낸 새 말", "이어가기"}) {
		t.Fatal(brief, err)
	}
	c.judge.reply(call("missing", "verdict", `{"missing":["1. 어떤 결과가 남아야 하나요?"]}`))
	checkOutput(t, c.req(), "resumed", "설계 미완")
	c.reply(message("두 번째 답"))
	v := c.wait("idle")
	if len(v.Todos) != 1 || v.Todos[0].Body != "확인할 일" {
		t.Fatal(v.Todos)
	}
}

func TestPermissionChangeDuringQuestion(t *testing.T) {
	c := setup(t)
	record, err := c.engine.Create(c.ctx, c.repo, "", "", testModel, "파일 편집", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.id = record.ID
	c.req()
	c.reply(call("w", "write", `{"path":"note.txt","content":"changed"}`))
	p := c.wait("permission").Pending
	if p == nil {
		t.Fatal("묻기 없음")
	}
	if err := c.engine.AddRule(permission.Rule{Action: "write", Target: "note.txt", Effect: "deny", Project: c.repo}); err != nil {
		t.Fatal(err)
	}
	if err := c.engine.Reply(c.id, p.ID, conversation.Answer{Decision: "allow_once"}); err != nil {
		t.Fatal(err)
	}
	checkOutput(t, c.req(), "w", "거부됨")
	data, err := os.ReadFile(filepath.Join(c.repo, "note.txt"))
	if err != nil || string(data) == "changed" {
		t.Fatalf("%q %v", data, err)
	}
}

// The rules judge the command line only. Model-supplied environment variables
// change what that line runs, so the person sees them in every mode.
func TestShellEnvironmentAsksInEveryMode(t *testing.T) {
	c := setup(t)
	record, err := c.engine.Create(c.ctx, c.repo, "", "auto", testModel, "명령 실행", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.id = record.ID
	c.req()
	c.reply(call("plain", "shell", `{"command":"git status"}`))
	checkOutput(t, c.req(), "plain", "exit")
	c.reply(call("env", "shell", `{"command":"git status %X%","env":{"X":"& echo injected"}}`))
	p := c.wait("permission").Pending
	if p == nil || p.Action != "shell" || p.Env["X"] != "& echo injected" || p.Rule != nil && !p.Rule.Locked {
		t.Fatalf("%+v", p)
	}
	if err := c.engine.Reply(c.id, p.ID, conversation.Answer{Decision: "rule", Rule: &permission.Rule{Action: "shell", Target: "git status", Effect: "allow"}}); err == nil {
		t.Fatal("규칙으로 환경 변수 호출을 허용함")
	}
	if err := c.engine.Reply(c.id, p.ID, conversation.Answer{Decision: "deny"}); err != nil {
		t.Fatal(err)
	}
	checkOutput(t, c.req(), "env", "사람이 거부함")
	c.reply(call("git", "shell", `{"command":"git status","env":{"GIT_CONFIG_COUNT":"1","GIT_CONFIG_KEY_0":"core.fsmonitor","GIT_CONFIG_VALUE_0":"echo"}}`))
	if p := c.wait("permission").Pending; p == nil || p.Env["GIT_CONFIG_COUNT"] != "1" {
		t.Fatalf("%+v", p)
	}
}

func TestDeliveryTiming(t *testing.T) {
	c := setup(t)
	record, err := c.engine.Create(c.ctx, c.repo, "", "auto", testModel, "시작", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.id = record.ID
	c.req()
	// The model call for 시작 is in flight: every word below arrives while the assistant works.
	c.send("끝나면 1", true)
	c.send("바로", false)
	c.send("끝나면 2", true)
	c.send("바로 바꿈", true)
	c.send("거둠", false)
	if err := c.engine.SetDelivery(c.id, 5, "now"); err != nil {
		t.Fatal(err)
	}
	if err := c.engine.SetDelivery(c.id, 6, "withdrawn"); err != nil {
		t.Fatal(err)
	}
	c.reply(call("read", "read", `{"path":"note.txt"}`))
	req := c.req()
	checkOutput(t, req, "read", "검색")
	humans(t, req, "시작", "바로", "바로 바꿈")
	c.placed(c.wait("working"), []int{1, 3, 5}, 2, 4)
	for seq, delivery := range map[int]string{3: "later", 6: "now"} {
		if err := c.engine.SetDelivery(c.id, seq, delivery); err == nil {
			t.Fatal("전달했거나 거둔 말의 시점이 바뀜", seq)
		}
	}
	c.reply(message("첫 답"))
	humans(t, c.req(), "시작", "바로", "바로 바꿈", "끝나면 1", "끝나면 2")
	c.placed(c.wait("working"), []int{1, 3, 5, 2, 4})
	c.reply(message("둘째 답"))
	c.wait("idle")
	c.stopHoldsLater()
}

// stopHoldsLater checks that a stopped turn keeps words held for its end until the human sends them.
func (c *chat) stopHoldsLater() {
	t := c.t
	t.Helper()
	c.send("길게 일하기", false)
	c.req()
	c.send("멈춘 뒤에는 붙잡음", true)
	if err := c.engine.Interrupt(c.id); err != nil {
		t.Fatal(err)
	}
	c.placed(c.wait("idle"), []int{1, 3, 5, 2, 4, 7}, 8)
	select {
	case req := <-c.provider.requests:
		t.Fatal("멈춘 뒤 끝나면 말이 전달됨", req.Items)
	case <-time.After(500 * time.Millisecond):
	}
	if err := c.engine.SetDelivery(c.id, 8, "now"); err != nil {
		t.Fatal(err)
	}
	if req := c.req(); req.Items[len(req.Items)-1].Text != "멈춘 뒤에는 붙잡음" {
		t.Fatal(req.Items)
	}
	c.reply(message("받음"))
	c.wait("idle")
}

func (c *chat) send(text string, later bool) {
	c.t.Helper()
	if err := c.engine.Send(c.id, text, nil, later); err != nil {
		c.t.Fatal(err)
	}
}

// placed checks the words drawn in the conversation, in delivery order, and those waiting.
func (c *chat) placed(v conversation.View, delivered []int, waiting ...int) {
	c.t.Helper()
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
		c.t.Fatal(got, wait)
	}
}

// humans checks the human words a request carries, in order.
func humans(t *testing.T, req codex.Request, want ...string) {
	t.Helper()
	var got []string
	for _, item := range req.Items {
		if item.Kind == "message" && item.Role != "assistant" && slices.Contains([]string{"시작", "끝나면 1", "바로", "끝나면 2", "바로 바꿈", "거둠"}, item.Text) {
			got = append(got, item.Text)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

// Words sent while the session prepares read as sent: there is no turn to choose a timing against.
func TestWordsWhilePreparing(t *testing.T) {
	profile := testdir.New(t)
	t.Setenv("USERPROFILE", profile)
	t.Setenv("HOME", profile)
	secrets := filepath.Join(profile, ".theora", "secrets")
	if err := os.MkdirAll(secrets, 0700); err != nil {
		t.Fatal(err)
	}
	// sort answers only at the end of its input, so the session stays preparing.
	if err := os.WriteFile(filepath.Join(secrets, "mcp.json"), []byte(`{"servers":{"hang":{"command":["sort"]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	c := setup(t)
	record, err := c.engine.Create(c.ctx, c.repo, "", "auto", testModel, "시작", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.id = record.ID
	c.send("끝나면", true)
	v := c.wait("preparing")
	var sent []int
	for _, it := range v.Sent {
		sent = append(sent, it.Seq)
	}
	if !slices.Equal(sent, []int{1, 2}) || len(v.Waiting) != 0 || v.Sent[0].Text != "시작" {
		t.Fatal(v.Sent, v.Waiting)
	}
}
