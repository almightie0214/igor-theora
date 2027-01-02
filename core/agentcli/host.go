// Package agentcli connects external agents to a role-scoped Theora host.
package agentcli

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

type object = map[string]any

// ToolResult is what MCP carries back to an agent's model. A PDF is not among it: the agents keep one from their models.
type ToolResult struct {
	Failed bool
	Text   string
	Images []codex.Image
}

func (r ToolResult) mcp() object {
	content := []object{{"type": "text", "text": r.Text}}
	for _, img := range r.Images {
		content = append(content, object{"type": "image", "mimeType": img.Mime, "data": img.Data})
	}
	return object{"content": content, "isError": r.Failed}
}

type host struct {
	server                 *http.Server
	address, authorization string
	done                   chan error
	mu                     sync.Mutex
	active                 sync.WaitGroup
	closed                 bool
	// Only agy needs to continue a tool across multiple MCP requests.
	life    context.Context
	cancel  context.CancelFunc
	jobs    sync.WaitGroup
	last    <-chan struct{}
	next    int
	waiting map[int]*hostCall
	tools   []codex.ToolSpec
	invoke  func(context.Context, string, string) (ToolResult, error)
}

// Both stdio and HTTP invoke one tool at a time under callbacks.
func (c *client) invokeTool(ctx context.Context, call func(context.Context, string, string) (ToolResult, error), name, args string) (ToolResult, error) {
	if !c.active || c.ctx.Err() != nil || ctx.Err() != nil {
		return ToolResult{Failed: true, Text: "error: " + lang.Say("실행 중인 턴 없음")}, nil
	}
	if err := c.toolBegins(); err != nil {
		return ToolResult{}, err
	}
	c.busy.Store(true)
	defer c.busy.Store(false)
	var resume func()
	if c.agy {
		c.reached(name, args)
		resume = c.release()
	}
	result, err := call(ctx, name, args)
	if resume != nil {
		resume()
	}
	c.running()
	if err == nil {
		err = c.leaveForWords()
	}
	return result, err
}

func (c *client) host(call func(context.Context, string, string) (ToolResult, error)) (*host, error) {
	invoke := func(ctx context.Context, name, args string) (ToolResult, error) {
		c.callbacks.Lock()
		defer c.callbacks.Unlock()
		return c.invokeTool(ctx, call, name, args)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	h := &host{tools: c.turn.Tools, invoke: invoke, address: "http://" + ln.Addr().String() + "/mcp", authorization: "Bearer " + rand.Text(), done: make(chan error, 1)}
	if c.agy {
		c.agyHost = h
		h.life, h.cancel = context.WithCancel(c.alive)
		h.waiting = make(map[int]*hostCall)
		c.sequenceStream()
	}
	h.server = &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() { h.done <- h.server.Serve(ln) }()
	return h, nil
}

func (h *host) stop() error {
	if h.cancel != nil {
		h.endCalls()
	}
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	err := h.server.Close()
	if served := <-h.done; !errors.Is(served, http.ErrServerClosed) {
		err = errors.Join(err, served)
	}
	h.active.Wait()
	return err
}

func (h *host) descriptor(worker string, httpMCP bool) object {
	if httpMCP {
		return object{"name": "theora", "type": "http", "url": h.address, "headers": []object{{"name": "Authorization", "value": h.authorization}}}
	}
	return object{"name": "theora", "command": worker, "args": []string{"mcp-bridge"}, "env": []object{
		{"name": "THEORA_MCP_URL", "value": h.address}, {"name": "THEORA_MCP_AUTH", "value": h.authorization},
		{"name": "THEORA_WORKER_LANGUAGE", "value": string(lang.Current())},
	}}
}

func (h *host) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/mcp" || r.Header.Get("Origin") != "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte(h.authorization)) != 1 {
		w.WriteHeader(401)
		return
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		w.WriteHeader(410)
		return
	}
	h.active.Add(1)
	h.mu.Unlock()
	defer h.active.Done()
	var req packet
	body := http.MaxBytesReader(w, r.Body, 16<<20)
	if err := json.NewDecoder(body).Decode(&req); err != nil || req.JSONRPC != "2.0" {
		w.WriteHeader(400)
		return
	}
	// The server notices a closed connection, and ends the request's context, only after the body ends.
	if _, err := io.Copy(io.Discard, body); err != nil {
		w.WriteHeader(400)
		return
	}
	if len(req.ID) == 0 {
		w.WriteHeader(202)
		return
	}
	// Begin the reply before the work. MCP clients abandon a call whose response has not
	// started (Claude Code after 60 seconds), while a question card or a command can run far longer.
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(200)
	if http.NewResponseController(w).Flush() != nil {
		return
	}
	result, code := h.dispatch(r.Context(), req)
	h.reply(w, req.ID, result, code)
}

func (h *host) reply(w http.ResponseWriter, id json.RawMessage, result any, code int) {
	continued, _ := result.(*hostCall)
	if continued != nil {
		result = continued.notice().mcp()
	}
	reply := object{"jsonrpc": "2.0", "id": id}
	if code != 0 {
		reply["error"] = object{"code": code, "message": result}
	} else {
		reply["result"] = result
	}
	data, err := json.Marshal(reply)
	if err != nil {
		data, _ = json.Marshal(object{"jsonrpc": "2.0", "id": id, "error": object{"code": -32603, "message": err.Error()}})
	}
	_, err = fmt.Fprintf(w, "event: message\ndata: %s\n\n", data)
	if continued != nil && (err != nil || http.NewResponseController(w).Flush() != nil) {
		h.mu.Lock()
		delete(h.waiting, continued.id)
		h.mu.Unlock()
		continued.cancel()
	}
}

func (h *host) dispatch(ctx context.Context, req packet) (any, int) {
	switch req.Method {
	case "initialize":
		var p struct{ ProtocolVersion string }
		json.Unmarshal(req.Params, &p)
		switch p.ProtocolVersion {
		case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
		default:
			p.ProtocolVersion = "2025-11-25"
		}
		return object{"protocolVersion": p.ProtocolVersion, "capabilities": object{"tools": object{}}, "serverInfo": object{"name": "theora", "version": "1"}}, 0
	case "ping":
		return object{}, 0
	case "tools/list":
		list := []object{}
		for _, t := range h.tools {
			list = append(list, object{"name": t.Name, "description": t.Description, "inputSchema": t.Parameters})
		}
		return object{"tools": list}, 0
	case "tools/call":
		var p struct {
			Name      string
			Arguments json.RawMessage
		}
		if json.Unmarshal(req.Params, &p) != nil {
			return lang.Say("잘못된 도구 인자"), -32602
		}
		for _, t := range h.tools {
			if t.Name == p.Name {
				if len(p.Arguments) == 0 {
					p.Arguments = json.RawMessage(`{}`)
				}
				return h.call(ctx, t.Name, string(p.Arguments)), 0
			}
		}
		return lang.Say("허용되지 않은 도구"), -32602
	}
	return lang.Say("지원하지 않는 메서드"), -32601
}

// Bridge passes newline-framed stdio MCP packets only to the owning loopback
// host. Never forward its authorization through a proxy or redirect.
func Bridge(ctx context.Context, in io.Reader, out io.Writer) error {
	u, err := url.Parse(os.Getenv("THEORA_MCP_URL"))
	auth := os.Getenv("THEORA_MCP_AUTH")
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "/mcp" || auth == "" {
		return lang.Errorf("잘못된 MCP 중계 주소 또는 인증")
	}
	client := http.Client{Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	s := bufio.NewScanner(in)
	s.Buffer(nil, 16<<20)
	for s.Scan() {
		req, err := http.NewRequestWithContext(ctx, "POST", u.String(), bytes.NewReader(s.Bytes()))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", auth)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		res, err := client.Do(req)
		if err != nil {
			return err
		}
		err = relay(res, out)
		res.Body.Close()
		if err != nil {
			return err
		}
	}
	return s.Err()
}

// relay writes each JSON-RPC message of the host's event stream as one stdio line.
func relay(res *http.Response, out io.Writer) error {
	switch res.StatusCode {
	case 202:
		return nil
	case 200:
	default:
		return lang.Errorf("MCP 중계 실패: %d", res.StatusCode)
	}
	s := bufio.NewScanner(res.Body)
	s.Buffer(nil, 32<<20)
	var data []byte
	for s.Scan() {
		line := s.Bytes()
		if after, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if data != nil {
				data = append(data, '\n')
			}
			data = append(data, bytes.TrimPrefix(after, []byte(" "))...)
			continue
		}
		if len(line) == 0 && len(data) > 0 {
			if _, err := out.Write(append(data, '\n')); err != nil {
				return err
			}
			data = nil
		}
	}
	if err := s.Err(); err != nil {
		return err
	}
	if len(data) > 0 {
		return lang.Errorf("MCP 중계 실패: 응답이 끝나지 않음")
	}
	return nil
}
