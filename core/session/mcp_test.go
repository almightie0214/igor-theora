package session_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpWorker struct {
	worker
	spawn func([]string, map[string]string) (io.ReadWriteCloser, error)
}

func (w mcpWorker) Spawn(argv []string, env map[string]string, log string, stderr func([]byte)) (io.ReadWriteCloser, string, error) {
	p, err := w.spawn(argv, env)
	for _, part := range []string{"old line\nfir", "st\r", "\nsecond\nlast fragment"} {
		stderr([]byte(part))
	}
	return p, log, err
}

func mcpNames(r codex.Request) []string {
	var names []string
	for _, t := range r.Tools {
		if strings.HasPrefix(t.Name, "mcp__") {
			names = append(names, t.Name)
		}
	}
	return names
}

func TestMCPSession(t *testing.T) { synctest.Test(t, testMCPSession) }

func TestMCPExitBetweenCalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, server := net.Pipe()
		w := &mcpWorker{spawn: func([]string, map[string]string) (io.ReadWriteCloser, error) {
			go serveMCPFixture(server, "other", nil, 0)
			return client, nil
		}}
		p := &provider{replies: []codex.Response{reply(), reply(report("done"))}}
		p.onRequest = func(context.Context) {
			if len(p.requests) == 1 {
				server.Close()
				synctest.Wait()
			}
		}
		s := implementerSession(t, p, w)
		s.Tools.MCP = map[string]config.MCPServer{"idle": {Command: []string{"fixture"}}}
		var failures int
		s.Record = func(event session.Event) {
			if event.MCP != nil && event.MCP.Error != "" {
				failures++
			}
		}
		if _, err := session.Run(t.Context(), s); err != nil {
			t.Fatal(err)
		}
		if failures != 1 || !slices.ContainsFunc(p.requests[1].Items, func(item codex.Item) bool {
			return strings.Contains(item.Text, "mcp-idle-stderr.log\nfirst\nsecond\nlast fragment")
		}) {
			t.Fatal(failures, p.requests[1].Items)
		}
	})
}

func testMCPSession(t *testing.T) {
	const stall = 100 * time.Millisecond
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	var servers sync.WaitGroup
	w := &mcpWorker{spawn: func(argv []string, env map[string]string) (io.ReadWriteCloser, error) {
		if env["FIXTURE"] != argv[0] {
			return nil, errors.New("wrong environment")
		}
		local, server := net.Pipe()
		servers.Go(func() {
			defer server.Close()
			if argv[0] == "silent" {
				io.Copy(io.Discard, server)
				return
			}
			serveMCPFixture(server, argv[0], pic.Bytes(), stall)
		})
		return local, nil
	}}
	local := func(name string, tools ...string) config.MCPServer {
		return config.MCPServer{Command: []string{name}, Env: map[string]string{"FIXTURE": name}, Tools: tools}
	}
	p := &provider{replies: []codex.Response{
		reply(call("progress", "mcp__ready__long", "{}"), call("image", "mcp__ready__image", "{}"), call("absent", "mcp__ready__hidden", "{}")),
		reply(call("stall", "mcp__ready__stuck", "{}"), call("dead", "mcp__ready__long", "{}"), call("other", "mcp__other__hidden", "{}")),
		reply(report("done")),
	}}
	s := implementerSession(t, p, w)
	s.Tools.MCP = map[string]config.MCPServer{"ready": local("slow-list", "image", "long", "stuck"), "silent": local("silent"), "other": local("other")}
	s.Tools.Stall = stall
	var statuses []session.MCPStatus
	s.Record = func(e session.Event) {
		if e.MCP != nil {
			statuses = append(statuses, *e.MCP)
		}
	}
	if res, err := session.Run(t.Context(), s); err != nil || res.Reason != session.Reported {
		t.Fatal(res, err)
	}
	servers.Wait()
	checkMCPResults(t, p, statuses, pic.Bytes())
	checkMCPResume(t, s, p, local("other"))
}

func checkMCPResults(t *testing.T, p *provider, statuses []session.MCPStatus, picture []byte) {
	t.Helper()
	first := p.requests[0]
	if got := mcpNames(first); !slices.Equal(got, []string{"mcp__other__hidden", "mcp__ready__image", "mcp__ready__long", "mcp__ready__stuck"}) {
		t.Fatal(got, statuses)
	}
	checkMCPStalls(t, first.Items[len(first.Items)-1].Text, statuses, outputs(p.requests[2]))
	out := outputs(p.requests[1])
	if out["progress"] != "finished" || out["image"] != "error: first[audio omitted]last" || !strings.Contains(out["absent"], "unknown") {
		t.Fatal(out)
	}
	if !slices.ContainsFunc(p.requests[1].Items, func(i codex.Item) bool { return len(i.Images) == 1 && bytes.Equal(i.Images[0].Data, picture) }) {
		t.Fatal("missing image")
	}
}

func checkMCPStalls(t *testing.T, initial string, statuses []session.MCPStatus, out map[string]string) {
	t.Helper()
	const tail = "\nfirst\nsecond\nlast fragment"
	if len(statuses) != 4 || statuses[1].Tools != 3 || statuses[3].Name != "ready" || !strings.Contains(initial, "MCP silent: no MCP progress") {
		t.Fatal(initial, statuses)
	}
	if !strings.Contains(initial, "mcp-silent-stderr.log"+tail) || !strings.Contains(statuses[3].Detail(), "mcp-ready-stderr.log"+tail) {
		t.Fatal(initial, statuses)
	}
	if !strings.Contains(out["stall"], "error: mcp server ready exited: no MCP progress") || !strings.Contains(out["stall"], "mcp-ready-stderr.log"+tail) || out["stall"] != out["dead"] || !strings.HasPrefix(out["other"], "ok") {
		t.Fatal(out)
	}
}

func checkMCPResume(t *testing.T, s session.Session, p *provider, replacement config.MCPServer) {
	t.Helper()
	s.Resume = true
	s.Tools.MCP = map[string]config.MCPServer{"new": replacement}
	p.replies = []codex.Response{reply(call("missing", "mcp__ready__long", "{}"), call("added", "mcp__new__hidden", "{}")), reply(report("done"))}
	if _, err := session.Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.requests[0].Tools, p.requests[3].Tools) {
		t.Fatal("resume changed tool specs")
	}
	for _, id := range []string{"missing", "added"} {
		if !strings.Contains(outputs(p.requests[4])[id], "unknown") {
			t.Fatal(outputs(p.requests[4]))
		}
	}
}

type fixtureRequest struct {
	ID     int
	Method string
	Params struct {
		Name string
		Meta struct {
			Token string `json:"progressToken"`
		} `json:"_meta"`
	}
}

func serveMCPFixture(conn net.Conn, mode string, pic []byte, stall time.Duration) {
	dec := json.NewDecoder(conn)
	enc := json.NewEncoder(conn)
	for {
		var req fixtureRequest
		if dec.Decode(&req) != nil {
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "fixture", "version": "1"}}
		case "tools/list":
			names := []string{"hidden", strings.Repeat("x", 65), "bad.name"}
			if mode == "slow-list" {
				names = append(names, "image", "long", "stuck")
			}
			var tools []map[string]any
			for _, n := range names {
				tools = append(tools, map[string]any{"name": n, "inputSchema": map[string]string{"type": "object"}})
			}
			result = map[string]any{"tools": tools}
			if mode == "slow-list" && !listProgress(conn, stall) {
				return
			}
		case "tools/call":
			result = fixtureResult(enc, req, pic, stall)
			if result == nil {
				continue
			}
		default:
			continue
		}
		if enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result}) != nil {
			return
		}
	}
}

func listProgress(conn net.Conn, stall time.Duration) bool {
	for range 4 {
		time.Sleep(stall / 3)
		if _, err := conn.Write([]byte(" ")); err != nil {
			return false
		}
	}
	return true
}

func fixtureResult(enc *json.Encoder, req fixtureRequest, pic []byte, stall time.Duration) any {
	if req.Params.Name == "image" {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "first"}, &mcp.ImageContent{MIMEType: "image/png", Data: pic}, &mcp.AudioContent{MIMEType: "audio/wav"}, &mcp.TextContent{Text: "last"}}}
	}
	text := "ok"
	if req.Params.Name == "long" || req.Params.Name == "stuck" {
		token := req.Params.Meta.Token
		if req.Params.Name == "stuck" {
			token = "another-call"
		}
		for i := range 6 {
			time.Sleep(stall / 3)
			if enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "notifications/progress", "params": map[string]any{"progressToken": token, "progress": i + 1}}) != nil {
				return nil
			}
		}
		text = "finished"
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func TestMCPStreamableHTTP(t *testing.T) {
	srv := mcp.NewServer(&mcp.Implementation{Name: "remote", Version: "1"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "remote"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "via TLS"}}}, nil, nil
	})
	release := make(chan struct{})
	mcp.AddTool(srv, &mcp.Tool{Name: "silent"}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		select {
		case <-ctx.Done():
		case <-release:
		}
		return nil, nil, ctx.Err()
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true})
	var requests atomic.Int32
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" || r.URL.Path != "/mcp" {
			http.Error(w, "missing bearer or wrong endpoint", http.StatusUnauthorized)
			return
		}
		requests.Add(1)
		handler.ServeHTTP(w, r)
	}))
	defer tls.Close()
	defer close(release)
	old := http.DefaultTransport
	http.DefaultTransport = tls.Client().Transport
	defer func() { http.DefaultTransport = old }()
	p := &provider{replies: []codex.Response{reply(call("r", "mcp__tls__remote", "{}"), call("s", "mcp__tls__silent", "{}"), call("again", "mcp__tls__remote", "{}")), reply(report("done"))}}
	s := implementerSession(t, p, new(worker))
	s.Tools.MCP = map[string]config.MCPServer{"tls": {URL: tls.URL + "/mcp", Token: "fixture"}}
	s.Tools.Stall = 300 * time.Millisecond
	if _, err := session.Run(t.Context(), s); err != nil || requests.Load() < 3 || !strings.HasPrefix(outputs(p.requests[1])["r"], "via TLS") {
		t.Fatalf("TLS calls %d: %v, %v", requests.Load(), err, p.requests)
	}
	for _, id := range []string{"s", "again"} {
		if !strings.HasPrefix(outputs(p.requests[1])[id], "error: mcp server tls exited: no MCP progress") {
			t.Fatal(outputs(p.requests[1]))
		}
	}
}

func TestMCPRoleRestriction(t *testing.T) {
	for _, role := range []string{"reviewer", "orchestrator"} {
		s := implementerSession(t, new(provider), new(worker))
		s.Role = role
		if role == "orchestrator" {
			s.Tools.Executor = nil
		}
		s.Tools.MCP = map[string]config.MCPServer{"server": {Command: []string{"unused"}}}
		if _, err := session.Run(t.Context(), s); err == nil || !strings.Contains(err.Error(), "MCP require") {
			t.Fatalf("%s: %v", role, err)
		}
	}
}
