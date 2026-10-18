package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func newMCPTest(t *testing.T, entry MCPServer) (*MCPSession, []MCPServerStatus, chan string) {
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	calls := make(chan string, 20)
	for _, name := range []string{"look", "lookup", "write", strings.Repeat("x", 65), "bad.name"} {
		tool := &mcp.Tool{Name: name, Description: "read facts", InputSchema: json.RawMessage(`{"type":"object","properties":{"mode":{"type":"string"}}}`)}
		if name != "lookup" && name != "write" {
			tool.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: true}
		}
		server.AddTool(tool, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			calls <- req.Params.Name
			var args struct{ Mode string }
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return nil, err
			}
			text := "page text"
			switch args.Mode {
			case "long":
				text = strings.Repeat("界", 16001)
			case "secret", "error", "rpc":
				text = entry.Token + " " + entry.Env["KEY"]
			}
			if args.Mode == "rpc" {
				return nil, errors.New(text)
			}
			result := &mcp.CallToolResult{IsError: args.Mode == "error", Content: []mcp.Content{&mcp.TextContent{Text: text}}}
			if args.Mode == "image" {
				result.Content = append(result.Content, &mcp.ImageContent{MIMEType: "image/png", Data: []byte{1, 2}})
			}
			return result, nil
		})
	}
	session, statuses := openMCP(context.Background(), []MCPServer{entry}, func(MCPServer) mcp.Transport {
		clientTransport, serverTransport := mcp.NewInMemoryTransports()
		ss, err := server.Connect(context.Background(), serverTransport, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := ss.Close(); err != nil {
				t.Error(err)
			}
		})
		return clientTransport
	})
	t.Cleanup(func() {
		if err := session.Close(); err != nil {
			t.Error(err)
		}
	})
	return session, statuses, calls
}

func TestMCPSessionTools(t *testing.T) {
	t.Parallel()
	for _, explicit := range []bool{false, true} {
		t.Run(map[bool]string{false: "read hint", true: "explicit list"}[explicit], func(t *testing.T) {
			entry := MCPServer{Name: "srv"}
			want := "mcp__srv__look"
			if explicit {
				entry.Tools = []string{"lookup", strings.Repeat("x", 65)}
				want = "mcp__srv__lookup"
			}
			s, statuses, calls := newMCPTest(t, entry)
			tools := s.Tools()
			if len(tools) != 1 || tools[0].Name != want || tools[0].Description != "read facts" || !strings.Contains(string(tools[0].Parameters), `"properties"`) {
				t.Fatal(tools)
			}
			if len(statuses) != 1 || statuses[0].State != "connected" || statuses[0].Tools != 1 || !strings.Contains(statuses[0].Error, "omitted") {
				t.Fatal(statuses)
			}
			if out := s.Call(context.Background(), "mcp__srv__write", `{}`); out != "tool_error: unknown MCP tool" || len(calls) != 0 {
				t.Fatal(out, len(calls))
			}
			if out := s.Call(context.Background(), want, `{}`); out != "page text" {
				t.Fatal(out)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if s.Call(context.Background(), want, `{}`) != "tool_error: unknown MCP tool" {
				t.Fatal("closed session remains callable")
			}
		})
	}
}

func TestMCPSessionOutput(t *testing.T) {
	t.Parallel()
	s, _, _ := newMCPTest(t, MCPServer{Name: "srv"})
	if out := s.Call(context.Background(), "mcp__srv__look", `{"mode":"image"}`); out != "page text[image 생략]" {
		t.Fatal(out)
	}
	long := s.Call(context.Background(), "mcp__srv__look", `{"mode":"long"}`)
	if !utf8.ValidString(long) || !strings.HasSuffix(long, "\n[truncated]") || utf8.RuneCountInString(strings.TrimSuffix(long, "\n[truncated]")) != 16000 {
		t.Fatal("wrong character limit", len(long))
	}
	if out := s.Call(context.Background(), "mcp__srv__look", `{"mode":"error"}`); !strings.HasPrefix(out, "tool_error:") {
		t.Fatal(out)
	}
}

func TestMCPRemoteNoRedirect(t *testing.T) {
	t.Parallel()
	destinationCalls := make(chan struct{}, 20)
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { destinationCalls <- struct{}{}; w.WriteHeader(500) }))
	defer destination.Close()
	auth := make(chan string, 20)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth <- r.Header.Get("Authorization")
		http.Redirect(w, r, destination.URL, 307)
	}))
	defer origin.Close()
	s, statuses := OpenMCP(context.Background(), []MCPServer{{Name: "srv", URL: origin.URL, Token: "secret-token"}})
	defer func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}()
	if len(destinationCalls) != 0 || len(auth) == 0 {
		t.Fatal("redirect followed or no initial request", len(destinationCalls), len(auth))
	}
	for len(auth) > 0 {
		if got := <-auth; got != "Bearer secret-token" {
			t.Fatal(got)
		}
	}
	if len(statuses) != 1 || statuses[0].State != "error" || len(s.Tools()) != 0 {
		t.Fatal(statuses, s.Tools())
	}
}

func TestMCPSessionRedacts(t *testing.T) {
	t.Parallel()
	entry := MCPServer{Name: "srv", Token: "secret-token", Env: map[string]string{"KEY": "secret-env"}}
	s, statuses, _ := newMCPTest(t, entry)
	for _, mode := range []string{"secret", "error", "rpc"} {
		out := s.Call(context.Background(), "mcp__srv__look", `{"mode":"`+mode+`"}`)
		if strings.Contains(out, entry.Token) || strings.Contains(out, entry.Env["KEY"]) || !strings.Contains(out, "[redacted]") {
			t.Fatal(out)
		}
		if mode != "secret" && !strings.HasPrefix(out, "tool_error:") {
			t.Fatal(out)
		}
	}
	if strings.Contains(statuses[0].Error, entry.Token) {
		t.Fatal(statuses)
	}
	failed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ID json.RawMessage `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32603, "message": entry.Token + " " + entry.Env["KEY"]}}); err != nil {
			t.Error(err)
		}
	}))
	defer failed.Close()
	remote, states := OpenMCP(context.Background(), []MCPServer{{Name: "srv", URL: failed.URL, Token: entry.Token, Env: entry.Env}})
	defer func() {
		if err := remote.Close(); err != nil {
			t.Error(err)
		}
	}()
	if states[0].State != "error" || strings.Contains(states[0].Error, entry.Token) || strings.Contains(states[0].Error, entry.Env["KEY"]) || !strings.Contains(states[0].Error, "[redacted]") {
		t.Fatal(states)
	}
}

func TestDesignerMCPCalls(t *testing.T) {
	t.Parallel()
	session, _, calls := newMCPTest(t, MCPServer{Name: "srv", Tools: []string{"lookup"}})
	spec, provider := testSpec(t, response(call("mcp__srv__write", `{}`)), response(call("mcp__srv__lookup", `{}`)), response(call("reply", `{"text":"source URL"}`)))
	spec.Role, spec.MCP = "designer", session
	result, err := Run(context.Background(), spec)
	if err != nil || result.Kind != "reply" || len(provider.requests) != 3 || len(calls) != 1 {
		t.Fatal(result.Kind, err, len(provider.requests), len(calls))
	}
	if got := skillOutput(t, provider.requests[1].Items, "mcp__srv__write"); got != "tool_error: unknown MCP tool" {
		t.Fatal(got)
	}
	if got := skillOutput(t, provider.requests[2].Items, "mcp__srv__lookup"); got != "page text" {
		t.Fatal(got)
	}
	var names []string
	for _, tool := range provider.requests[0].Tools {
		names = append(names, tool.Name)
	}
	if !reflect.DeepEqual(names, []string{"read_file", "list_dir", "search", "save_draft", "update_card", "reply", "mcp__srv__lookup"}) {
		t.Fatal(names)
	}
}
