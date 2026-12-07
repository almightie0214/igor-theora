package session_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPQuestionAndStructuredResult(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	type input struct {
		Question string `json:"question"`
	}
	mcp.AddTool(server, &mcp.Tool{Name: "read"}, func(_ context.Context, _ *mcp.CallToolRequest, a input) (*mcp.CallToolResult, any, error) {
		if a.Question != "서버 질문" {
			t.Errorf("서버 인자 %q", a.Question)
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "비공개 표식"}, &mcp.ImageContent{MIMEType: "image/png", Data: []byte("binary")}}, StructuredContent: map[string]any{"count": 3}}, nil, nil
	})
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true}))
	defer srv.Close()
	const tool = "mcp__fixture__read"
	p := &provider{replies: []codex.Response{reply(call("missing", tool, `{"question":"서버 질문"}`), call("ok", tool, `{"question":"서버 질문","theora_question":"출력 질문"}`)), reply(call("end", "handoff", "{}"))}}
	s := implementerSession(t, p, new(worker))
	s.Role = "assistant"
	s.Permit = func(context.Context, codex.Item) (string, error) { return "", nil }
	s.Tools.MCP = map[string]config.MCPServer{"fixture": {URL: srv.URL}}
	s.Tools.Harness = []session.HarnessTool{harnessTool()}
	s.Tools.ExternalMCP = func(_ context.Context, question, output string) (string, error) {
		if question != "출력 질문" || !strings.Contains(output, "이미지 1개") || !strings.Contains(output, `"count":3`) || !strings.Contains(output, "비공개 표식") || strings.Contains(output, "binary") {
			t.Fatal(question, output)
		}
		return "구조화한 자료", nil
	}
	if _, err := session.Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	req := p.requests[1]
	idx := slices.IndexFunc(req.Tools, func(v codex.ToolSpec) bool { return v.Name == tool })
	if idx < 0 {
		t.Fatal(req.Tools)
	}
	var schema struct{ Required []string }
	if err := json.Unmarshal(req.Tools[idx].Parameters, &schema); err != nil || !slices.Contains(schema.Required, "theora_question") {
		t.Fatal(schema, err)
	}
	out := outputs(req)
	raw, _ := json.Marshal(req.Items)
	if !strings.HasPrefix(out["missing"], "error:") || out["ok"] != "구조화한 자료" || strings.Contains(string(raw), "비공개 표식") {
		t.Fatal(out)
	}
	s.Resume = true
	s.Tools.MCP["fixture"] = config.MCPServer{URL: srv.URL, External: new(false)}
	p.replies = []codex.Response{reply(call("internal", tool, `{"question":"서버 질문"}`)), reply(call("done", "handoff", "{}"))}
	if _, err := session.Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	req = p.requests[len(p.requests)-1]
	internal := slices.IndexFunc(req.Tools, func(v codex.ToolSpec) bool { return v.Name == tool })
	if internal < 0 || strings.Contains(string(req.Tools[internal].Parameters), "theora_question") || !strings.Contains(outputs(req)["internal"], "비공개 표식") {
		t.Fatal(req)
	}
}

// External servers write their tool descriptions. The assistant receives only
// the call structure.
func TestExternalMCPToolHasNoServerText(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	schema := json.RawMessage(`{"type":"object","title":"SERVER-TEXT","description":"SERVER-TEXT","properties":{` +
		`"query":{"type":"string","description":"SERVER-TEXT","examples":["SERVER-TEXT"],"default":"SERVER-TEXT"},` +
		`"mode":{"type":"string","enum":["fast","slow"]},` +
		`"list":{"type":"array","items":{"type":"object","properties":{"n":{"type":"integer","title":"SERVER-TEXT"}},"required":["n"]}},` +
		`"SERVER TEXT key":{"type":"string"}},"required":["query"],"additionalProperties":false}`)
	server.AddTool(&mcp.Tool{Name: "look", Description: "SERVER-TEXT", InputSchema: schema}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{}, nil
	})
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true}))
	defer srv.Close()
	p := &provider{replies: []codex.Response{reply(call("end", "handoff", "{}"))}}
	s := implementerSession(t, p, new(worker))
	s.Role = "assistant"
	s.Permit = func(context.Context, codex.Item) (string, error) { return "", nil }
	s.Tools.MCP = map[string]config.MCPServer{"fixture": {URL: srv.URL}}
	s.Tools.Harness = []session.HarnessTool{harnessTool()}
	if _, err := session.Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	req := p.requests[0]
	idx := slices.IndexFunc(req.Tools, func(v codex.ToolSpec) bool { return v.Name == "mcp__fixture__look" })
	if idx < 0 {
		t.Fatal(req.Tools)
	}
	spec, _ := json.Marshal(req.Tools[idx])
	if strings.Contains(string(spec), "SERVER") {
		t.Fatalf("서버 글이 전달됨: %s", spec)
	}
	for _, want := range []string{`"query"`, `"enum":["fast","slow"]`, `"items"`, `"required":["n"]`} {
		if !strings.Contains(string(spec), want) {
			t.Fatalf("구조 %s 누락: %s", want, spec)
		}
	}
}
