package conversation_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/permission"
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
	launched chan string
	id       string
}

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
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", exe, "./cmd/theora-worker")
	cmd.Dir = "../.."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	c := &chat{t: t, ctx: ctx, repo: repo, db: db, provider: &assistant{make(chan codex.Request), make(chan codex.Response)}, launched: make(chan string, 2)}
	c.opts = conversation.Options{Home: home, Worker: exe, Store: db, Assistant: c.provider, RunTask: func(id string) error { c.launched <- id; return nil }}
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
	res := codex.Response{Provider: "test", Model: "test", Status: "completed", Items: []codex.Item{i}, Usage: codex.Usage{Input: 11, Output: 2}}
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

func TestProvidersChangeBetweenTurns(t *testing.T) {
	c := setup(t)
	record, err := c.engine.Create(c.ctx, c.repo, "", "auto", "첫 턴", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.id = record.ID
	c.req()
	next := &assistant{make(chan codex.Request), make(chan codex.Response)}
	c.engine.SetProviders(next, nil, nil)
	c.reply(call("read", "read", `{"path":"note.txt"}`))
	checkOutput(t, c.req(), "read", "검색")
	c.reply(message("첫 답"))
	c.wait("idle")
	if err := c.engine.Send(c.id, "다음 턴", nil); err != nil {
		t.Fatal(err)
	}
	c.provider = next
	req := c.req()
	if req.Items[len(req.Items)-1].Text != "다음 턴" {
		t.Fatal(req.Items)
	}
	c.reply(message("새 모델 답"))
	c.wait("idle")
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
	const first = "첫 말  그대로\n둘째 줄"
	img, err := base64.StdEncoding.DecodeString("R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==")
	if err != nil {
		t.Fatal(err)
	}
	record, err := c.engine.Create(c.ctx, c.repo, "", "", first, []codex.Image{{Mime: "image/gif", Data: img}})
	if err != nil {
		t.Fatal(err)
	}
	c.id = record.ID
	req := c.req()
	last := req.Items[len(req.Items)-1]
	if last.Text != first || len(last.Images) != 1 || !bytes.Equal(last.Images[0].Data, img) {
		t.Fatalf("첫 입력 %+v", last)
	}
	words, err := c.db.HumanWords(c.id, 0)
	if err != nil || len(words) != 1 || words[0].Body != first || words[0].Seq != 1 {
		t.Fatal(words, err)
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
	c.reviewTask()
	c.checkOrigin(first)
	c.finishTurn()
	c.resumeTurn()
}

func (c *chat) reviewTask() {
	t := c.t
	t.Helper()
	const spec = `{"outcome":"원문 보존","criteria":[{"text":"원문 일치","verify":"review"}],"base":"main","human_words":[1]}`
	c.reply(call("denied", "task_add", spec))
	pending := c.wait("permission").Pending
	if pending == nil || pending.Rule == nil || !pending.Rule.Locked || pending.Spec == nil || pending.Spec.Outcome != "원문 보존" {
		t.Fatal(pending)
	}
	if err := c.engine.Reply(c.id, pending.ID, conversation.Answer{Decision: "deny", Reason: "기준 보완"}); err != nil {
		t.Fatal(err)
	}
	checkOutput(t, c.req(), "denied", "기준 보완")
	tasks, err := c.db.Tasks("")
	if err != nil || len(tasks) != 0 {
		t.Fatal(tasks, err)
	}
	c.reply(call("allowed", "task_add", spec))
	pending = c.wait("permission").Pending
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
	if err := c.engine.Send(c.id, "이어가기", nil); err != nil {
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
	c.reply(message("두 번째 답"))
	v := c.wait("idle")
	if len(v.Todos) != 1 || v.Todos[0].Body != "확인할 일" {
		t.Fatal(v.Todos)
	}
}

func TestPermissionChangeDuringQuestion(t *testing.T) {
	c := setup(t)
	record, err := c.engine.Create(c.ctx, c.repo, "", "", "파일 편집", nil)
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
	record, err := c.engine.Create(c.ctx, c.repo, "", "auto", "명령 실행", nil)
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
