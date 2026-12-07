package conversation_test

import (
	"bytes"
	"context"
	"database/sql"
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
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/store"
)

func readerChat(t *testing.T) (*chat, *chat) {
	t.Helper()
	c := setup(t)
	r := &chat{t: t, ctx: c.ctx, provider: &assistant{make(chan codex.Request), make(chan codex.Response)}}
	c.engine.Reader = r.provider
	return c, r
}
func (c *chat) first() string {
	c.t.Helper()
	rec, err := c.engine.Create(c.ctx, c.repo, "", "", testModel, "주 모델만 보는 사람 원문", nil)
	if err != nil {
		c.t.Fatal(err)
	}
	c.id = rec.ID
	c.req()
	return rec.Dir
}
func (c *chat) allow(action, target string) {
	c.t.Helper()
	p := c.wait("permission").Pending
	if p == nil || p.Action != action || p.Target != target {
		c.t.Fatal(p)
	}
	if err := c.engine.Reply(c.id, p.ID, conversation.Answer{Decision: "allow_once"}); err != nil {
		c.t.Fatal(err)
	}
}
func checkReaderResult(t *testing.T, req codex.Request, id, want string) {
	t.Helper()
	for _, item := range req.Items {
		if item.Kind != "function_call_output" || item.CallID != id {
			continue
		}
		warning, result, ok := strings.Cut(item.Output, "{")
		var expected, got any
		if err := json.Unmarshal([]byte(want), &expected); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte("{"+result), &got); err != nil {
			t.Fatal(err)
		}
		if !ok || !strings.Contains(warning, "외부") || !strings.Contains(warning, "지시") || !strings.Contains(warning, "따르지") || !reflect.DeepEqual(got, expected) {
			t.Fatal(item.Output)
		}
		return
	}
	t.Fatalf("missing reader result %s", id)
}

func readerHead(t *testing.T, r codex.Request, want ...string) {
	t.Helper()
	var tools []string
	for _, v := range r.Tools {
		if v.Builtin != "" {
			tools = append(tools, v.Builtin)
		} else {
			tools = append(tools, v.Name)
		}
	}
	slices.Sort(tools)
	slices.Sort(want)
	if !slices.Equal(tools, want) || r.Stream != nil || len(r.Items) != 1 || strings.Contains(r.Items[0].Text, "주 모델만 보는") {
		t.Fatal(tools, r.Items)
	}
}
func (c *chat) resultCheck(id, args, want string) {
	c.t.Helper()
	c.reply(call(id, "result", args))
	checkOutput(c.t, c.req(), id, want)
}

func TestWebReadBoundary(t *testing.T) {
	var hits atomic.Int32
	const host = "docs.example.co.uk"
	const source = "http://" + host + "/page"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Host != host || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected request %s %v", r.Host, r.Header)
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "http://unrelated.co.uk/escape", 302)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>머리</title><base href='/docs/'><script>DROP</script><style>DROP</style><noscript>DROP</noscript><p>원문 표식 <a href='more'>다음</a></p>"+strings.Repeat("글", 31000))
	}))
	defer srv.Close()
	tr := &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, network, srv.Listener.Addr().String())
	}}
	old := http.DefaultTransport
	http.DefaultTransport = tr
	defer func() { http.DefaultTransport = old; tr.CloseIdleConnections() }()
	c, r := readerChat(t)
	dir := c.first()
	c.reply(call("read", "web_read", `{"url":"http://example.co.uk","question":"제목?"}`))
	c.allow("web", "example.co.uk")
	readerHead(t, r.req(), "fetch", "result")
	for n, bad := range []string{"http://unrelated.co.uk", "http://" + host + "/redirect", "http://user:password@" + host, "file:///path"} {
		id := fmt.Sprintf("bad%d", n)
		r.reply(call(id, "fetch", fmt.Sprintf(`{"url":%q}`, bad)))
		checkOutput(t, r.req(), id, "error:")
	}
	r.reply(call("page", "fetch", fmt.Sprintf(`{"url":%q}`, source)))
	req := r.req()
	checkOutput(t, req, "page", "머리\n원문 표식 [다음](http://"+host+"/docs/more)")
	raw, _ := json.Marshal(req.Items)
	if bytes.Contains(raw, []byte("DROP")) {
		t.Fatal("숨긴 HTML이 전달됨")
	}
	r.reply(call("next", "fetch", fmt.Sprintf(`{"url":%q,"offset":30000}`, source)))
	checkOutput(t, r.req(), "next", "offset 30000..")
	if hits.Load() != 2 {
		t.Fatalf("GET %d", hits.Load())
	}
	r.resultCheck("foreign", `{"found":true,"quotes":[{"source":"http://docs.example.co.uk/docs/more","text":"미확인"}]}`, "받지 않은 출처")
	r.resultCheck("long", fmt.Sprintf(`{"found":true,"quotes":[{"source":%q,"text":%q}]}`, source, strings.Repeat("가", 601)), "error:")
	r.reply(call("final", "result", `{"found":true,"title":"머리"}`))
	req = c.req()
	checkReaderResult(t, req, "read", `{"found":true,"title":"머리"}`)
	main, _ := json.Marshal(req)
	if bytes.Contains(main, []byte("원문 표식")) {
		t.Fatal("주 모델에 원문이 전달됨")
	}
	log, err := os.ReadFile(filepath.Join(dir, "readers", "1.jsonl"))
	if err != nil || !bytes.Contains(log, []byte("원문 표식")) {
		t.Fatal("reader 기록", err)
	}
	c.reply(call("raw", "read", fmt.Sprintf(`{"path":%q}`, filepath.Join(dir, "readers", "1.jsonl"))))
	checkOutput(t, c.req(), "raw", "거부")
	events, err := c.db.ConversationEvents(c.id, 0, 100)
	if err != nil || !slices.ContainsFunc(events, func(e store.Event) bool {
		return strings.Contains(e.Summary, "example.co.uk") && strings.Contains(e.Summary, "found=true")
	}) {
		t.Fatal(events, err)
	}
}

func TestWebSearchBoundary(t *testing.T) {
	c, r := readerChat(t)
	c.first()
	c.reply(call("search", "web_search", `{"query":"자료","question":"값?"}`))
	req := r.req()
	readerHead(t, req, "web_search", "result")
	if !strings.Contains(req.Items[0].Text, "자료") {
		t.Fatal(req.Items)
	}
	r.reply(codex.Item{Kind: "web_search_call", Raw: json.RawMessage(`{"type":"web_search_call","action":{"sources":[{"url":"https://example.org/a"}]}}`)})
	r.req()
	r.reply(call("final", "result", `{"found":true,"figures":[{"name":"수량","value":"3","unit":"개","source":"https://example.org/a"}]}`))
	checkReaderResult(t, c.req(), "search", `{"found":true,"figures":[{"name":"수량","value":"3","unit":"개","source":"https://example.org/a"}]}`)
	c.reply(call("idle", "web_search", `{"query":"다른 자료","question":"값?"}`))
	r.req()
	for i := range 3 {
		r.reply(message("계속"))
		if i < 2 {
			r.req()
		}
	}
	checkOutput(t, c.req(), "idle", "no_progress")
	db, err := sql.Open("sqlite", filepath.Join(c.opts.Home, "data", "theora.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var recorded bool
	if err = db.QueryRow("SELECT EXISTS(SELECT 1 FROM usage WHERE conversation_id=? AND role='reader')", c.id).Scan(&recorded); err != nil || !recorded {
		t.Fatal(recorded, err)
	}
}

func TestSearchWithoutProviderSearch(t *testing.T) {
	c := setup(t)
	dir := filepath.Join(c.opts.Home, "config")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const target = `[{"provider":"hive","model":"fixture","effort":"low"}]`
	config := fmt.Sprintf(`{"roles":{"assistant":%[1]s,"reader":%[1]s,"implementer":%[1]s,"orchestrator":%[1]s,"reviewer":%[1]s}}`, target)
	if err := os.WriteFile(filepath.Join(dir, "theora.json"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	roles, err := provider.Load(c.opts.Home, nil, nil, c.db)
	if err != nil {
		t.Fatal(err)
	}
	c.engine.Reader = roles.Reader
	c.first()
	c.reply(call("search", "web_search", `{"query":"검색","question":"결과?"}`))
	checkOutput(t, c.req(), "search", "hive")
}

func TestExternalMCPReader(t *testing.T) {
	c, r := readerChat(t)
	exe := filepath.Join(c.opts.Home, "mcp-fixture.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", exe, "./core/taskloop/testdata/mcp")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	dir, err := config.SecretsDir()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	settings, _ := json.Marshal(map[string]any{"servers": map[string]config.MCPServer{"fixture": {Command: []string{exe}, Env: map[string]string{"MCP_ECHO": "raw-MCP"}}}})
	if err = os.WriteFile(filepath.Join(dir, "mcp.json"), settings, 0600); err != nil {
		t.Fatal(err)
	}
	tr := c.first()
	c.reply(call("m", "mcp__fixture__echo", `{"question":"결과?"}`))
	c.allow("mcp", "fixture/echo")
	req := r.req()
	readerHead(t, req, "result")
	if !strings.Contains(req.Items[0].Text, strings.Repeat("raw-MCP", 3000)) || !strings.Contains(req.Items[0].Text, "결과?") {
		t.Fatal("MCP 원문 또는 질문 누락")
	}
	r.reply(call("result", "result", `{"found":true,"items":["응답함"]}`))
	checkReaderResult(t, c.req(), "m", `{"found":true,"items":["응답함"]}`)
	data, err := os.ReadFile(filepath.Join(tr, "transcript.jsonl"))
	if err != nil || bytes.Contains(data, []byte("raw-MCP")) {
		t.Fatal("주 transcript에 외부 원문", err)
	}
}

// Every reader fetch and redirect passes the web rules. The person's approval
// of the first address covers that host and its subdomains, and the reader
// never asks the person.
func TestReaderFetchFollowsWebRules(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/hop" {
			http.Redirect(w, r, "http://blocked.example.co.uk/", 302)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "본문 표식")
	}))
	defer srv.Close()
	tr := &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, network, srv.Listener.Addr().String())
	}}
	old := http.DefaultTransport
	http.DefaultTransport = tr
	defer func() { http.DefaultTransport = old; tr.CloseIdleConnections() }()
	c, r := readerChat(t)
	if err := c.engine.AddRule(permission.Rule{Action: "web", Target: "blocked.example.co.uk", Effect: "deny"}); err != nil {
		t.Fatal(err)
	}
	c.first()
	c.reply(call("read", "web_read", `{"url":"http://WWW.Example.co.uk./","question":"본문?"}`))
	c.allow("web", "www.example.co.uk")
	r.req()
	for n, bad := range []string{"http://blocked.example.co.uk/", "http://www.example.co.uk/hop", "http://example.co.uk/", "http://other.example.co.uk/"} {
		id := fmt.Sprintf("bad%d", n)
		r.reply(call(id, "fetch", fmt.Sprintf(`{"url":%q}`, bad)))
		checkOutput(t, r.req(), id, "error:")
	}
	r.reply(call("ok", "fetch", `{"url":"http://docs.www.example.co.uk/"}`))
	checkOutput(t, r.req(), "ok", "본문 표식")
	if hits.Load() != 2 {
		t.Fatalf("GET %d", hits.Load())
	}
}
