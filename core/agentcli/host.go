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
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

type object = map[string]any

type ToolResult struct {
	Text   string
	Images []codex.Image
}

func (r ToolResult) mcp() object {
	content := []object{{"type": "text", "text": r.Text}}
	for _, img := range r.Images {
		content = append(content, object{"type": "image", "mimeType": img.Mime, "data": img.Data})
	}
	return object{"content": content, "isError": strings.HasPrefix(r.Text, "error:")}
}

type host struct {
	server                 *http.Server
	address, authorization string
	done                   chan error
	mu                     sync.Mutex
	active                 sync.WaitGroup
	closed                 bool
	tools                  []codex.ToolSpec
	invoke                 func(string, string) (ToolResult, error)
}

func (c *client) host(call func(string, string) (ToolResult, error)) (*host, error) {
	invoke := func(name, args string) (ToolResult, error) {
		c.callbacks.Lock()
		defer c.callbacks.Unlock()
		if !c.active || c.ctx.Err() != nil {
			return ToolResult{Text: "error: 실행 중인 턴 없음"}, nil
		}
		c.busy.Store(true)
		defer c.busy.Store(false)
		return call(name, args)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	h := &host{tools: c.turn.Tools, invoke: invoke, address: "http://" + ln.Addr().String() + "/mcp", authorization: "Bearer " + rand.Text(), done: make(chan error, 1)}
	h.server = &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() { h.done <- h.server.Serve(ln) }()
	return h, nil
}

func (h *host) stop() error {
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
	return object{"name": "theora", "command": worker, "args": []string{"mcp-bridge"}, "env": []object{{"name": "THEORA_MCP_URL", "value": h.address}, {"name": "THEORA_MCP_AUTH", "value": h.authorization}}}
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
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&req); err != nil || req.JSONRPC != "2.0" {
		w.WriteHeader(400)
		return
	}
	if len(req.ID) == 0 {
		w.WriteHeader(202)
		return
	}
	result, code := h.dispatch(req)
	body := object{"jsonrpc": "2.0", "id": req.ID}
	if code != 0 {
		body["error"] = object{"code": code, "message": result}
	} else {
		body["result"] = result
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(body)
}

func (h *host) dispatch(req packet) (any, int) {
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
			return "잘못된 도구 인자", -32602
		}
		for _, t := range h.tools {
			if t.Name == p.Name {
				if len(p.Arguments) == 0 {
					p.Arguments = json.RawMessage(`{}`)
				}
				result, err := h.invoke(t.Name, string(p.Arguments))
				if err != nil {
					result = ToolResult{Text: "error: 도구 실행 중단"}
				}
				return result.mcp(), 0
			}
		}
		return "허용되지 않은 도구", -32602
	}
	return "지원하지 않는 메서드", -32601
}

// Bridge passes newline-framed stdio MCP packets only to the owning loopback
// host. Never forward its authorization through a proxy or redirect.
func Bridge(ctx context.Context, in io.Reader, out io.Writer) error {
	u, err := url.Parse(os.Getenv("THEORA_MCP_URL"))
	auth := os.Getenv("THEORA_MCP_AUTH")
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "/mcp" || auth == "" {
		return errors.New("잘못된 MCP 중계 주소 또는 인증")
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
		data, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return err
		}
		if res.StatusCode == 202 {
			continue
		}
		if res.StatusCode != 200 {
			return fmt.Errorf("MCP 중계 실패: %d", res.StatusCode)
		}
		if _, err = out.Write(data); err != nil {
			return err
		}
	}
	return s.Err()
}
