package session

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// One operation at a time per session. An empty token watches handshake bytes.
type mcpWatch struct {
	mu       sync.Mutex
	stall    time.Duration
	deadline time.Time
	token    string
	timer    *time.Timer
	cancel   context.CancelCauseFunc
	readErr  error
}

func (w *mcpWatch) start(token string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.token = token
	w.deadline = time.Now().Add(w.stall)
	w.timer = time.AfterFunc(w.stall, w.expire)
}

func (w *mcpWatch) expire() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.timer == nil {
		return
	}
	if left := time.Until(w.deadline); left > 0 {
		w.timer.Reset(left)
		return
	}
	w.cancel(fmt.Errorf("no MCP progress for %s", w.stall))
}

func (w *mcpWatch) progress(token string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.timer != nil && token == w.token {
		w.deadline = time.Now().Add(w.stall)
	}
}

func (w *mcpWatch) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.timer.Stop()
	w.timer = nil
}

type mcpReader struct {
	io.ReadCloser
	watch   *mcpWatch
	process bool
}

func (r mcpReader) Read(b []byte) (int, error) {
	n, err := r.ReadCloser.Read(b)
	if n > 0 {
		r.watch.progress("")
	}
	if r.process && err != nil {
		r.watch.mu.Lock()
		if r.watch.readErr == nil {
			r.watch.readErr = err
		}
		r.watch.mu.Unlock()
	}
	return n, err
}

type mcpHTTP struct {
	token string
	watch *mcpWatch
}

func (h mcpHTTP) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	if h.token != "" {
		req.Header.Set("Authorization", "Bearer "+h.token)
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	if err == nil {
		h.watch.progress("")
		res.Body = mcpReader{ReadCloser: res.Body, watch: h.watch}
	}
	return res, err
}

func (c *mcpServer) transport(server config.MCPServer, e Executor) (mcp.Transport, error) {
	if server.URL != "" {
		client := &http.Client{
			Transport:     mcpHTTP{server.Token, &c.watch},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		// FormatOutput needs the entire result before it can archive the original.
		t := &mcp.StreamableClientTransport{
			Endpoint: server.URL, HTTPClient: client, DisableStandaloneSSE: true,
			MaxRetries: -1, MaxEventSize: -1, OAuthHandler: c.oauth,
		}
		if t.OAuthHandler == nil && server.Token == "" {
			t.OAuthHandler = savedLogin{server.Login}
		}
		return t, nil
	}
	p, path, err := e.Spawn(server.Command, server.Env, "mcp-"+c.name+"-stderr.log", c.stderr.write)
	c.stderr.announce(path)
	if err != nil {
		return nil, err
	}
	c.process = p
	context.AfterFunc(c.ctx, func() { p.Close() })
	return &mcp.IOTransport{Reader: mcpReader{p, &c.watch, true}, Writer: p, MaxLineLength: -1}, nil
}
