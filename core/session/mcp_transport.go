package session

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpWatch ends the connection once a call on it, or the handshake, hears nothing for as long as stall.
type mcpWatch struct {
	mu      sync.Mutex
	stall   time.Duration
	waits   map[string]*mcpWait
	cancel  context.CancelCauseFunc
	readErr error
}

// mcpWait is one call under way. The handshake is the one without a token.
type mcpWait struct {
	deadline time.Time
	timer    *time.Timer
}

func (w *mcpWatch) start(token string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.waits == nil {
		w.waits = map[string]*mcpWait{}
	}
	wait := &mcpWait{deadline: time.Now().Add(w.stall)}
	wait.timer = time.AfterFunc(w.stall, func() { w.expire(token) })
	w.waits[token] = wait
}

func (w *mcpWatch) expire(token string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	wait := w.waits[token]
	if wait == nil {
		return
	}
	if left := time.Until(wait.deadline); left > 0 {
		wait.timer.Reset(left)
		return
	}
	w.cancel(lang.Errorf("no MCP progress for %s", w.stall))
}

func (w *mcpWatch) progress(token string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if wait := w.waits[token]; wait != nil {
		wait.deadline = time.Now().Add(w.stall)
	}
}

func (w *mcpWatch) stop(token string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.waits[token].timer.Stop()
	delete(w.waits, token)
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
	token, toolsets string
	watch           *mcpWatch
}

func (h mcpHTTP) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	if h.toolsets != "" {
		req.Header.Set("X-MCP-Toolsets", h.toolsets)
	}
	if h.token != "" {
		req.Header.Set("Authorization", "Bearer "+h.token)
	}
	res, err := config.MCPClient.Transport.RoundTrip(req)
	if err == nil && h.token != "" && res.StatusCode == http.StatusUnauthorized {
		return nil, errors.Join(res.Body.Close(), lang.Errorf("%w · 서버가 지금 토큰을 받지 않음", config.ErrMCPToken))
	}
	if err == nil {
		h.watch.progress("")
		res.Body = mcpReader{ReadCloser: res.Body, watch: h.watch}
	}
	return res, err
}

func (c *mcpServer) transport(server config.MCPServer, e Executor) (mcp.Transport, error) {
	if server.URL != "" {
		client := &http.Client{
			Transport:     mcpHTTP{server.Token, c.toolsets, &c.watch},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		// FormatOutput needs the entire result before it can archive the original.
		t := &mcp.StreamableClientTransport{
			Endpoint: server.URL, HTTPClient: client, DisableStandaloneSSE: true,
			MaxRetries: -1, MaxEventSize: -1,
		}
		if server.Token == "" {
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
