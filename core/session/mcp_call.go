package session

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCPHost connects to servers for the console itself, outside of any conversation. A command server runs in a worker of its
// own, as in a conversation, whose folder holds what the server says on stderr and goes when the connection ends.
type MCPHost struct {
	Worker string // the program of the worker
	Home   string
	Stall  time.Duration
}

// open connects to a server for as long as life goes on, and gives what ends the connection too.
func (h MCPHost) open(life context.Context, name string, server config.MCPServer, toolsets string, then func(*mcpServer) error) (*mcpServer, func() error, error) {
	life, cancel := context.WithCancelCause(life)
	c := &mcpServer{name: name, opened: server, toolsets: toolsets, external: server.External == nil || *server.External, ctx: life, watch: mcpWatch{stall: h.Stall, cancel: cancel}}
	end := func() error { cancel(nil); return nil }
	var worker Executor
	if server.URL == "" {
		state := filepath.Join(h.Home, config.MCPTests, rand.Text())
		started, err := sandbox.StartHost(life, h.Worker, h.Home, state, h.Stall)
		if err != nil {
			return c, end, errors.Join(err, fileio.RemoveAll(state))
		}
		worker = started
		end = func() error { cancel(nil); return errors.Join(started.Close(), fileio.RemoveAll(state)) }
	}
	return c, end, c.open(server, worker, func() error { return then(c) })
}

// Probe connects the way a conversation does, lists every tool the server offers and disconnects.
func (h MCPHost) Probe(ctx context.Context, name string, server config.MCPServer) (MCPProbe, error) {
	c, end, err := h.open(ctx, name, server, "", func(c *mcpServer) error {
		return c.listTools(nil, nil)
	})
	if err == nil {
		err = c.close()
	}
	return c.status(err).MCPProbe, end()
}

// MCPCalls is a connection over which the console calls tools without a model, any number at a time.
type MCPCalls struct {
	c   *mcpServer
	end func() error
}

func (h MCPHost) Open(life context.Context, name string, server config.MCPServer, toolsets string) (*MCPCalls, error) {
	c, end, err := h.open(life, name, server, toolsets, func(c *mcpServer) error { return context.Cause(c.ctx) })
	if err != nil {
		return nil, errors.Join(err, end())
	}
	return &MCPCalls{c, end}, nil
}

// Call gives the words that a tool answers with. Refused tells that they are why it did not do what it was asked.
func (m *MCPCalls) Call(ctx context.Context, tool string, args map[string]any) (words string, refused bool, err error) {
	result, err := m.c.ask(ctx, tool, args)
	if err != nil {
		return "", false, cmp.Or(context.Cause(m.c.ctx), m.c.pipeError(), ctx.Err(), err)
	}
	var text strings.Builder
	for _, part := range result.Content {
		if t, ok := part.(*mcp.TextContent); ok {
			text.WriteString(t.Text)
		}
	}
	return text.String(), result.IsError, nil
}

func (m *MCPCalls) Close() error { return errors.Join(m.c.close(), m.end()) }
