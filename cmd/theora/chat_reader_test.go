package main_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

// chatWeb sends every connection for a .co.uk host to handler; other hosts dial as usual.
func chatWeb(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, _, _ := net.SplitHostPort(addr); strings.HasSuffix(host, ".co.uk") {
			addr = srv.Listener.Addr().String()
		}
		return new(net.Dialer).DialContext(ctx, network, addr)
	}}
	old := http.DefaultTransport
	http.DefaultTransport = tr
	t.Cleanup(func() { http.DefaultTransport = old; tr.CloseIdleConnections() })
}

// chatReaderHead checks a reader request: its own tools and one brief without the main conversation.
func chatReaderHead(t *testing.T, r *chatCall, want ...string) {
	t.Helper()
	var tools []string
	for _, v := range r.Tools {
		tools = append(tools, v.Builtin+v.Name)
	}
	slices.Sort(tools)
	slices.Sort(want)
	if !slices.Equal(tools, want) || len(r.Items) != 1 || strings.Contains(r.Items[0].Text, "주 모델만 보는") {
		t.Fatal(tools, r.Items)
	}
}

// chatReaderResult checks the main request receives the reader's structured result behind a warning.
func chatReaderResult(t *testing.T, req *chatCall, id, want string) {
	t.Helper()
	warning, result, ok := strings.Cut(req.output(t, id), "{")
	var expected, got any
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte("{"+result), &got); err != nil {
		t.Fatal(err)
	}
	if !ok || !strings.Contains(warning, "외부") || !strings.Contains(warning, "지시") || !strings.Contains(warning, "따르지") || !reflect.DeepEqual(got, expected) {
		t.Fatal(req.output(t, id))
	}
}

func (r *chatCall) check(t *testing.T, m *chatModel, model string, call codex.Item, want string) *chatCall {
	t.Helper()
	r.reply(call)
	next := m.next(model)
	if out := next.output(t, call.CallID); !strings.Contains(out, want) {
		t.Fatalf("%s: %q, want %q", call.CallID, out, want)
	}
	return next
}

// web_read, web_search and external MCP results reach the assistant only through the
// reader model's structured answer; the reader follows the web rules and the first site.
func TestChatReader(t *testing.T) {
	var hits atomic.Int32
	chatWeb(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("credentials sent to %s", r.Host)
		}
		switch r.Host + r.URL.Path {
		case "docs.example.co.uk/redirect":
			http.Redirect(w, r, "http://unrelated.co.uk/escape", 302)
		case "www.example.co.uk/hop":
			http.Redirect(w, r, "http://blocked.example.co.uk/", 302)
		case "docs.example.co.uk/page":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<title>머리</title><base href='/docs/'><script>DROP</script><style>DROP</style><noscript>DROP</noscript><p>원문 표식 <a href='more'>다음</a></p>"+strings.Repeat("글", 31000))
		case "docs.www.example.co.uk/":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "본문 표식")
		default:
			t.Errorf("unexpected web request %s%s", r.Host, r.URL.Path)
		}
	})
	c, repo, m, _ := chatServer(t)
	exe := filepath.Join(c.home, "mcp-fixture.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", exe, "./core/taskloop/testdata/mcp")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	dir, err := config.SecretsDir()
	if err != nil {
		t.Fatal(err)
	}
	settings, _ := json.Marshal(map[string]any{"servers": map[string]config.MCPServer{"fixture": {Command: []string{exe}, Env: map[string]string{"MCP_ECHO": "raw-MCP"}}}})
	writeFile(t, filepath.Join(dir, "mcp.json"), string(settings))
	c.check("POST", "/api/permissions", `{"action":"web","target":"blocked.example.co.uk","effect":"deny"}`, "", nil, 200)
	id := c.chatCreate(repo, "default", "주 모델만 보는 사람 원문")
	req := m.next("chat")

	req.reply(chatFn("read", "web_read", `{"url":"http://example.co.uk","question":"제목?"}`))
	c.chatAnswer(id, "web", "example.co.uk", "allow_once")
	r := m.next("reader")
	chatReaderHead(t, r, "fetch", "result")
	for n, bad := range []string{"http://unrelated.co.uk", "http://docs.example.co.uk/redirect", "http://user:password@docs.example.co.uk", "file:///path"} {
		r = r.check(t, m, "reader", chatFn(fmt.Sprint("bad", n), "fetch", fmt.Sprintf(`{"url":%q}`, bad)), "error:")
	}
	const source = "http://docs.example.co.uk/page"
	r = r.check(t, m, "reader", chatFn("page", "fetch", fmt.Sprintf(`{"url":%q}`, source)), "머리\n원문 표식 [다음](http://docs.example.co.uk/docs/more)")
	if raw, _ := json.Marshal(r.Items); strings.Contains(string(raw), "DROP") {
		t.Fatal("hidden HTML reached the reader")
	}
	r = r.check(t, m, "reader", chatFn("next", "fetch", fmt.Sprintf(`{"url":%q,"offset":30000}`, source)), "offset 30000..")
	if hits.Load() != 2 {
		t.Fatalf("GET %d", hits.Load())
	}
	r = r.check(t, m, "reader", chatFn("foreign", "result", `{"found":true,"quotes":[{"source":"http://docs.example.co.uk/docs/more","text":"미확인"}]}`), "받지 않은 출처")
	r = r.check(t, m, "reader", chatFn("long", "result", fmt.Sprintf(`{"found":true,"quotes":[{"source":%q,"text":%q}]}`, source, strings.Repeat("가", 601))), "error:")
	r.reply(chatFn("final", "result", `{"found":true,"title":"머리"}`))
	req = m.next("chat")
	chatReaderResult(t, req, "read", `{"found":true,"title":"머리"}`)
	if raw, _ := json.Marshal(req.Items); strings.Contains(string(raw), "원문 표식") {
		t.Fatal("the page text reached the assistant")
	}
	conv, err := c.db.Conversation(id)
	if err != nil {
		t.Fatal(err)
	}
	if left, err := os.ReadDir(filepath.Join(conv.Dir, "readers")); err != nil || len(left) != 0 {
		t.Fatal("reader transcript left", left, err)
	}
	if view := c.check("GET", "/api/conversations/"+id+"?limit=200", "", "", nil, 200); !strings.Contains(view, "example.co.uk") || !strings.Contains(view, "found=true") {
		t.Fatal(view)
	}
	req = c.chatReaderRules(id, m, req, &hits)
	req = c.chatWebSearch(id, m, req)
	req = c.chatExternalMCP(id, m, req, conv.Dir)
	c.chatSearchUnsupported(id, m, req)
}

// chatReaderRules: every reader fetch and redirect passes the web rules. The person's approval
// of the first address covers that host and its subdomains, and the reader never asks.
func (c *consoleTest) chatReaderRules(id string, m *chatModel, req *chatCall, hits *atomic.Int32) *chatCall {
	t := c.t
	t.Helper()
	req.reply(chatFn("rules", "web_read", `{"url":"http://WWW.Example.co.uk./","question":"본문?"}`))
	c.chatAnswer(id, "web", "www.example.co.uk", "allow_once")
	r := m.next("reader")
	for n, bad := range []string{"http://blocked.example.co.uk/", "http://www.example.co.uk/hop", "http://example.co.uk/", "http://other.example.co.uk/"} {
		r = r.check(t, m, "reader", chatFn(fmt.Sprint("ruled", n), "fetch", fmt.Sprintf(`{"url":%q}`, bad)), "error:")
	}
	r = r.check(t, m, "reader", chatFn("ok", "fetch", `{"url":"http://docs.www.example.co.uk/"}`), "본문 표식")
	if hits.Load() != 4 {
		t.Fatalf("GET %d", hits.Load())
	}
	r.reply(chatFn("done", "result", `{"found":true}`))
	req = m.next("chat")
	chatReaderResult(t, req, "rules", `{"found":true}`)
	return req
}

// chatWebSearch: the reader searches with the provider's search, and a reader that never
// answers ends without progress; its usage is the conversation's.
func (c *consoleTest) chatWebSearch(id string, m *chatModel, req *chatCall) *chatCall {
	t := c.t
	t.Helper()
	req.reply(chatFn("search", "web_search", `{"query":"자료","question":"값?"}`))
	r := m.next("reader")
	chatReaderHead(t, r, "web_search", "result")
	if !strings.Contains(r.Items[0].Text, "자료") {
		t.Fatal(r.Items)
	}
	r.reply(codex.Item{Kind: "web_search_call", Raw: json.RawMessage(`{"type":"web_search_call","action":{"sources":[{"url":"https://example.org/a"}]}}`)})
	r = m.next("reader")
	const figures = `{"found":true,"figures":[{"name":"수량","value":"3","unit":"개","source":"https://example.org/a"}]}`
	r.reply(chatFn("final", "result", figures))
	req = m.next("chat")
	chatReaderResult(t, req, "search", figures)
	req.reply(chatFn("idle", "web_search", `{"query":"다른 자료","question":"값?"}`))
	for range 3 {
		m.next("reader").reply(chatText("계속"))
	}
	req = m.next("chat")
	if out := req.output(t, "idle"); !strings.Contains(out, "no_progress") {
		t.Fatal(out)
	}
	if usage := c.check("GET", "/api/usage", "", "", nil, 200); !strings.Contains(usage, `"role":"reader"`) {
		t.Fatal(usage)
	}
	return req
}

// chatExternalMCP: an external MCP server's output goes to the reader with the assistant's
// question, and its raw text stays out of the assistant's transcript.
func (c *consoleTest) chatExternalMCP(id string, m *chatModel, req *chatCall, dir string) *chatCall {
	t := c.t
	t.Helper()
	req.reply(chatFn("m", "mcp__fixture__echo", `{"question":"결과?"}`))
	c.chatAnswer(id, "mcp", "fixture/echo", "allow_once")
	r := m.next("reader")
	chatReaderHead(t, r, "result")
	if !strings.Contains(r.Items[0].Text, strings.Repeat("raw-MCP", 3000)) || !strings.Contains(r.Items[0].Text, "결과?") {
		t.Fatal("MCP output or question missing")
	}
	r.reply(chatFn("result", "result", `{"found":true,"items":["응답함"]}`))
	req = m.next("chat")
	chatReaderResult(t, req, "m", `{"found":true,"items":["응답함"]}`)
	if data, err := os.ReadFile(filepath.Join(dir, "transcript.jsonl")); err != nil || strings.Contains(string(data), "raw-MCP") {
		t.Fatal("external text in the assistant's transcript", err)
	}
	return req
}

// chatSearchUnsupported: a reader on a provider without search says so to the assistant.
func (c *consoleTest) chatSearchUnsupported(id string, m *chatModel, req *chatCall) {
	t := c.t
	t.Helper()
	req.reply(chatText("끝"))
	c.chatWait(id, "idle")
	hive := strings.Replace(chatRoles, `"reader":[{"provider":"codex","model":"reader","effort":"low","context_window":100000},{"provider":"coral","model":"other","effort":"low","context_window":100000}]`, `"reader":[{"provider":"hive","model":"fixture","effort":"low"}]`, 1)
	c.check("PUT", "/api/settings/roles", fmt.Sprintf(hive, chatTarget), "", nil, 200)
	c.chatSend(id, "검색해 줘", false)
	req = m.next("chat")
	req.reply(chatFn("unsupported", "web_search", `{"query":"검색","question":"결과?"}`))
	if out := m.next("chat").output(t, "unsupported"); !strings.Contains(out, "hive") {
		t.Fatal(out)
	}
}
