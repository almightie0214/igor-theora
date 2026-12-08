package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// chatMCPProcess is a stdio MCP server run from this test binary (see TestConsoleProcess).
// Its stderr has three lines for the diagnosis; pid lets the test end it between calls.
func chatMCPProcess() {
	fmt.Fprint(os.Stderr, "first\nsecond\nlast fragment")
	server := mcp.NewServer(&mcp.Implementation{Name: "proc", Version: "1"}, nil)
	for _, name := range []string{"pid", "hidden"} {
		mcp.AddTool(server, &mcp.Tool{Name: name}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strconv.Itoa(os.Getpid())}}}, nil, nil
		})
	}
	// progress works for steps×ms, longer than the no-progress limit, reporting each step.
	type work struct {
		Steps int `json:"steps"`
		Ms    int `json:"ms"`
	}
	mcp.AddTool(server, &mcp.Tool{Name: "progress"}, func(ctx context.Context, req *mcp.CallToolRequest, w work) (*mcp.CallToolResult, any, error) {
		for i := range w.Steps {
			time.Sleep(time.Duration(w.Ms) * time.Millisecond) // the work being reported
			if err := req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{ProgressToken: req.Params.GetProgressToken(), Progress: float64(i + 1)}); err != nil {
				return nil, nil, err
			}
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "done"}}}, nil, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "stall"}, chatMCPStall)
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		os.Exit(1)
	}
}

// chatMCPStall never answers or reports progress.
func chatMCPStall(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
	<-ctx.Done()
	return nil, nil, ctx.Err()
}

func chatMCPNames(r *chatCall) []string {
	var names []string
	for _, t := range r.Tools {
		if strings.HasPrefix(t.Name, "mcp__") {
			names = append(names, t.Name)
		}
	}
	return names
}

func chatToolSpec(t *testing.T, r *chatCall, name string) string {
	t.Helper()
	i := slices.IndexFunc(r.Tools, func(v codex.ToolSpec) bool { return v.Name == name })
	if i < 0 {
		t.Fatal(chatMCPNames(r))
	}
	spec, _ := json.Marshal(r.Tools[i])
	return string(spec)
}

// The assistant uses MCP servers from secrets/mcp.json: an HTTPS server with a bearer token,
// a stdio server whose exit between calls is diagnosed from its stderr, and an external
// server whose own text never reaches the assistant.
func TestChatMCP(t *testing.T) {
	picture := chatPNG(t, 1)
	remote, released := chatMCPRemote(t, picture)
	defer remote.Close()
	old := http.DefaultTransport
	http.DefaultTransport = remote.Client().Transport
	defer func() { http.DefaultTransport = old }()

	c, repo, model, _ := chatServer(t)
	c.configureMCPServers(remote.URL)
	id := c.chatCreate(repo, "auto", "MCP 쓰기")
	m := model.in(c, id)
	req := m.next("chat")
	c.checkMCPToolList(id, req)
	req = c.checkMCPCallResults(m, req, picture)
	req = c.chatMCPStalls(m, req, released)
	c.chatMCPExit(id, m, req)
}

// chatMCPRemote starts the HTTPS MCP server: it needs a bearer token, and its stall is
// released when the console drops that HTTP request.
func chatMCPRemote(t *testing.T, picture []byte) (*httptest.Server, chan struct{}) {
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "image"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "first"}, &mcp.ImageContent{MIMEType: "image/png", Data: picture}, &mcp.AudioContent{MIMEType: "audio/wav"}, &mcp.TextContent{Text: "last"}}}, nil, nil
	})
	type input struct {
		Question string `json:"question"`
	}
	mcp.AddTool(server, &mcp.Tool{Name: "read"}, func(_ context.Context, _ *mcp.CallToolRequest, a input) (*mcp.CallToolResult, any, error) {
		if a.Question != "서버 질문" {
			t.Errorf("server argument %q", a.Question)
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "비공개 표식"}, &mcp.ImageContent{MIMEType: "image/png", Data: []byte("binary")}}, StructuredContent: map[string]any{"count": 3}}, nil, nil
	})
	schema := json.RawMessage(`{"type":"object","title":"SERVER-TEXT","description":"SERVER-TEXT","properties":{` +
		`"query":{"type":"string","description":"SERVER-TEXT","examples":["SERVER-TEXT"],"default":"SERVER-TEXT"},` +
		`"mode":{"type":"string","enum":["fast","slow"]},` +
		`"list":{"type":"array","items":{"type":"object","properties":{"n":{"type":"integer","title":"SERVER-TEXT"}},"required":["n"]}},` +
		`"SERVER TEXT key":{"type":"string"}},"required":["query"],"additionalProperties":false}`)
	// The server does not end a tool when its HTTP request goes, so the stall waits for
	// the console to drop that request.
	released := make(chan struct{})
	mcp.AddTool(server, &mcp.Tool{Name: "stall"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		<-released
		return nil, nil, errors.New("dropped")
	})
	server.AddTool(&mcp.Tool{Name: "look", Description: "SERVER-TEXT", InputSchema: schema}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{}, nil
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
	remote := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" || r.URL.Path != "/mcp" {
			http.Error(w, "missing bearer or wrong endpoint", http.StatusUnauthorized)
			return
		}
		if raw, err := io.ReadAll(r.Body); err == nil && bytes.Contains(raw, []byte(`"name":"stall"`)) {
			go func() { <-r.Context().Done(); close(released) }()
			r.Body = io.NopCloser(bytes.NewReader(raw))
		} else {
			r.Body = io.NopCloser(bytes.NewReader(raw))
		}
		handler.ServeHTTP(w, r)
	}))
	return remote, released
}

// configureMCPServers writes secrets/mcp.json with working and broken servers, sets a short
// no-progress limit, and removes the default rule that asks before every MCP call.
func (c *consoleTest) configureMCPServers(remoteURL string) {
	t := c.t
	t.Helper()
	dir, err := config.SecretsDir(c.profile)
	if err != nil {
		t.Fatal(err)
	}
	proc := func(tools ...string) config.MCPServer {
		return config.MCPServer{Command: []string{os.Args[0], "-test.run=^TestConsoleProcess$"}, Env: map[string]string{"THEORA_TEST_MCP": "1"}, External: new(false), Tools: tools}
	}
	settings, _ := json.Marshal(map[string]any{"servers": map[string]any{
		"int":  config.MCPServer{URL: remoteURL + "/mcp", Token: "fixture", External: new(false), Tools: []string{"image", "stall"}},
		"ext":  config.MCPServer{URL: remoteURL + "/mcp", Token: "fixture", Tools: []string{"read", "look"}},
		"proc": proc("pid"),
		"wait": proc("progress", "stall"),
		// Broken entries are reported without the values they hold.
		"Bad Name": config.MCPServer{Command: []string{"x"}, Env: map[string]string{"K": "SECRET-ENV-1"}},
		"plain":    config.MCPServer{URL: "http://user:SECRET-URL@example.com/mcp", Token: "SECRET-TOKEN"},
		"fields":   map[string]any{"command": "not-a-list", "env": map[string]string{"K": "SECRET-ENV-2"}},
	}})
	writeFile(t, filepath.Join(dir, "mcp.json"), string(settings))
	// A short no-progress limit, so the stalls below are cut quickly.
	var cfg map[string]any
	theora := filepath.Join(c.home, "config", "theora.json")
	data, err := os.ReadFile(theora)
	if err == nil {
		err = json.Unmarshal(data, &cfg)
	}
	if err != nil {
		t.Fatal(err)
	}
	cfg["no_progress_minutes"] = chatStallMinutes
	data, _ = json.Marshal(cfg)
	writeFile(t, theora, string(data))
	// The default rule asks before every MCP call; this person removed it.
	var rules struct{ Rules []permission.Rule }
	c.getJSON("/api/permissions", &rules)
	i := slices.IndexFunc(rules.Rules, func(r permission.Rule) bool { return r.Action == "mcp" && r.Effect == "ask" })
	if i < 0 {
		t.Fatal(rules.Rules)
	}
	rule, _ := json.Marshal(rules.Rules[i])
	c.check("DELETE", "/api/permissions/"+strconv.Itoa(i), string(rule), "", nil, 200)
}

// checkMCPToolList: the first request lists the working servers' tools, reports broken
// entries without their values, and strips server text from the tool specs.
func (c *consoleTest) checkMCPToolList(id string, req *chatCall) {
	t := c.t
	t.Helper()
	if got := chatMCPNames(req); !slices.Equal(got, []string{"mcp__ext__look", "mcp__ext__read", "mcp__int__image", "mcp__int__stall", "mcp__proc__pid", "mcp__wait__progress", "mcp__wait__stall"}) {
		t.Fatal(got)
	}
	for _, want := range []string{"MCP invalid server 1: MCP server name must be", "MCP fields: invalid MCP server fields", "MCP plain: MCP URL must be an absolute https URL"} {
		if !req.has(want) {
			t.Fatalf("%s missing: %+v", want, req.Items)
		}
	}
	if raw, _ := json.Marshal(req.Items); strings.Contains(string(raw), "SECRET") {
		t.Fatalf("a broken entry's value reached the model: %s", raw)
	}
	if view := c.check("GET", "/api/conversations/"+id, "", "", nil, 200); strings.Contains(view, "SECRET") {
		t.Fatalf("a broken entry's value reached the conversation: %s", view)
	}
	look := chatToolSpec(t, req, "mcp__ext__look")
	if strings.Contains(look, "SERVER") {
		t.Fatalf("server text in the tool spec: %s", look)
	}
	for _, want := range []string{`"query"`, `"enum":["fast","slow"]`, `"items"`, `"required":["n"]`} {
		if !strings.Contains(look, want) {
			t.Fatalf("structure %s missing: %s", want, look)
		}
	}
	var params struct{ Required []string }
	if err := json.Unmarshal(req.Tools[slices.IndexFunc(req.Tools, func(v codex.ToolSpec) bool { return v.Name == "mcp__ext__read" })].Parameters, &params); err != nil || !slices.Contains(params.Required, "theora_question") {
		t.Fatal(params, err)
	}
	if strings.Contains(chatToolSpec(t, req, "mcp__int__image"), "theora_question") {
		t.Fatal("an internal server's tool asks for a question")
	}
}

// checkMCPCallResults: the calls' results reach the assistant; an external server's result
// goes through the reader, so its own text never reaches the assistant.
func (c *consoleTest) checkMCPCallResults(m chatSession, req *chatCall, picture []byte) *chatCall {
	t := c.t
	t.Helper()
	req.reply(chatFn("image", "mcp__int__image", "{}"), chatFn("missing", "mcp__ext__read", `{"question":"서버 질문"}`),
		chatFn("ok", "mcp__ext__read", `{"question":"서버 질문","theora_question":"출력 질문"}`), chatFn("pid", "mcp__proc__pid", "{}"))
	r := m.next("reader")
	brief := r.Items[0].Text
	if !strings.Contains(brief, "출력 질문") || !strings.Contains(brief, "이미지 1개") || !strings.Contains(brief, `\"count\":3`) || !strings.Contains(brief, "비공개 표식") || strings.Contains(brief, "YmluYXJ5") {
		t.Fatal(brief)
	}
	r.reply(chatFn("result", "result", `{"found":true,"items":["구조화한 자료"]}`))
	req = m.next("chat")
	if out := req.output(t, "image"); out != "error: first[audio omitted]last" && out != "first[audio omitted]last" {
		t.Fatal(out)
	}
	if !slices.ContainsFunc(req.Items, func(i codex.Item) bool { return len(i.Images) == 1 && string(i.Images[0].Data) == string(picture) }) {
		t.Fatal("the internal server's image is missing")
	}
	if out := req.output(t, "missing"); !strings.HasPrefix(out, "error:") {
		t.Fatal(out)
	}
	chatReaderResult(t, req, "ok", `{"found":true,"items":["구조화한 자료"]}`)
	if raw, _ := json.Marshal(req.Items); strings.Contains(string(raw), "비공개 표식") {
		t.Fatal("external server text reached the assistant")
	}
	return req
}

// 0.01 minutes is 600ms: long enough for a server to start, short enough to wait for.
const chatStallMinutes = 0.01

// chatMCPStalls: a call that makes no progress is cut, with the stdio server's stderr tail;
// a call that reports progress runs past the limit. The HTTP server is cut the same way.
func (c *consoleTest) chatMCPStalls(m chatSession, req *chatCall, released chan struct{}) *chatCall {
	t := c.t
	t.Helper()
	// Four steps of 300ms take twice the limit, each step well inside it.
	req.reply(chatFn("progress", "mcp__wait__progress", `{"steps":4,"ms":300}`), chatFn("stuck", "mcp__wait__stall", "{}"), chatFn("http", "mcp__int__stall", "{}"))
	req = m.next("chat")
	select {
	case <-released:
	case <-time.After(10 * time.Second):
		t.Fatal("the cut HTTP call is still open")
	}
	if out := req.output(t, "progress"); out != "done" {
		t.Fatal(out)
	}
	cut := "no MCP progress for 600ms"
	if out := req.output(t, "stuck"); !strings.HasPrefix(out, "error: mcp server wait exited: "+cut) || !strings.Contains(out, "mcp-wait-stderr.log\nfirst\nsecond\nlast fragment") {
		t.Fatal(out)
	}
	if out := req.output(t, "http"); !strings.HasPrefix(out, "error: mcp server int exited: "+cut) {
		t.Fatal(out)
	}
	return req
}

// chatMCPExit ends the stdio server between calls; a later request says so with its stderr tail.
func (c *consoleTest) chatMCPExit(id string, m chatSession, req *chatCall) {
	t := c.t
	t.Helper()
	pid, err := strconv.Atoi(req.output(t, "pid"))
	if err != nil {
		t.Fatal(req.output(t, "pid"))
	}
	p, err := os.FindProcess(pid)
	if err == nil {
		err = p.Kill()
	}
	if err != nil {
		t.Fatal(err)
	}
	const tail = "mcp-proc-stderr.log\nfirst\nsecond\nlast fragment"
	// The exit reaches the session on its own; each call gives it a turn to notice.
	for i := 0; !req.has(tail); i++ {
		if i == 20 {
			t.Fatalf("no notice of the exit: %+v", req.Items)
		}
		req.reply(chatFn(fmt.Sprint("todo", i), "todo", `{"items":[]}`))
		req = m.next("chat")
	}
	req.reply(chatFn("after", "mcp__proc__pid", "{}"))
	req = m.next("chat")
	if out := req.output(t, "after"); !strings.HasPrefix(out, "error: mcp server proc exited:") || !strings.Contains(out, tail) {
		t.Fatal(out)
	}
	req.reply(chatText("끝"))
	c.chatWait(id, "idle")
}
