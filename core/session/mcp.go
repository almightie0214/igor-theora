package session

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type MCPStatus struct {
	Name       string
	Tools      int
	Error      string
	Diagnostic string
}

func (s MCPStatus) String() string {
	if s.Error != "" {
		return fmt.Sprintf("MCP %s: %s", s.Name, strings.Join(strings.Fields(s.Error), " "))
	}
	return fmt.Sprintf("MCP %s: 연결됨 (도구 %d개)", s.Name, s.Tools)
}

func (s MCPStatus) Detail() string {
	if s.Diagnostic == "" {
		return s.String()
	}
	return s.String() + "\n" + s.Diagnostic
}

type mcpServer struct {
	name     string
	external bool
	ctx      context.Context
	watch    mcpWatch
	stderr   mcpStderr
	process  io.ReadWriteCloser
	client   *mcp.ClientSession
	tools    []HarnessTool
	err      error
	oauth    auth.OAuthHandler
}

func (s *conversation) startMCP(ctx context.Context) (string, func()) {
	var group sync.WaitGroup

	for _, name := range slices.Sorted(maps.Keys(s.Tools.MCP)) {
		life, cancel := context.WithCancelCause(ctx)
		c := &mcpServer{name: name, ctx: life, watch: mcpWatch{stall: cmp.Or(s.Tools.Stall, sandbox.DefaultStall), cancel: cancel}}
		external := s.Tools.MCP[name].External
		c.external = s.Role == "assistant" && (external == nil || *external)
		c.stderr.prefix = "[mcp " + name + "] "
		c.stderr.progress = s.Tools.MCPProgress
		s.mcpServers = append(s.mcpServers, c)
		group.Go(func() { c.err = c.connect(s, s.Tools.MCP[name]) })
	}
	group.Wait()
	var tools []HarnessTool
	var warnings []string
	for _, c := range s.mcpServers {
		status := MCPStatus{Name: c.name}
		if c.err != nil {
			status.Error, status.Diagnostic = c.err.Error(), c.stderr.diagnostic()
			if c.external {
				warnings = append(warnings, "MCP "+c.name+": 연결 실패")
			} else {
				warnings = append(warnings, status.Detail())
			}
		} else {
			tools = append(tools, c.tools...)
			status.Tools = len(c.tools)
		}
		s.record(Event{MCP: &status})
	}
	slices.SortFunc(tools, func(a, b HarnessTool) int { return cmp.Compare(a.Name, b.Name) })
	s.Tools.Harness = append(slices.Clip(s.Tools.Harness), tools...)
	return strings.Join(warnings, "\n"), func() {
		for _, c := range s.mcpServers {
			c.close()
		}
	}
}

func (c *mcpServer) close() error {
	var err error
	if c.process != nil {
		err = c.process.Close()
	}
	if c.client != nil {
		c.client.Close()
	}
	c.watch.cancel(nil)
	return err
}

func (c *mcpServer) connect(s *conversation, server config.MCPServer) error {
	return c.open(server, s.Tools.Executor, func() error { return c.listTools(s, server.Tools) })
}

// open starts the server, completes the handshake and runs list while the stall watch is armed.
func (c *mcpServer) open(server config.MCPServer, e Executor, list func() error) (err error) {
	c.watch.start("")
	defer func() {
		c.watch.stop()
		if err != nil {
			err = cmp.Or(context.Cause(c.ctx), errors.Join(err, c.pipeError()))
			err = errors.Join(err, c.close())
		}
		c.stderr.started()
	}()
	transport, err := c.transport(server, e)
	if err != nil {
		return err
	}
	opts := &mcp.ClientOptions{ProgressNotificationHandler: func(_ context.Context, r *mcp.ProgressNotificationClientRequest) {
		if token, ok := r.Params.ProgressToken.(string); ok && token != "" {
			c.watch.progress(token)
		}
	}}
	client := mcp.NewClient(&mcp.Implementation{Name: "theora", Version: "1"}, opts)
	c.client, err = client.Connect(c.ctx, transport, &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	if err != nil {
		return err
	}
	return list()
}

// MCPProbe is what one connection to a server learned. Stderr holds its last lines.
type MCPProbe struct {
	Tools  []string
	Stderr []string
	Err    error
}

// ProbeMCP connects the way a session does, lists every tool the server offers and disconnects.
// A non-nil oauth handler replaces the saved login while the console logs in.
func ProbeMCP(ctx context.Context, name string, server config.MCPServer, e Executor, stall time.Duration, oauth auth.OAuthHandler) MCPProbe {
	life, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	c := &mcpServer{name: name, ctx: life, watch: mcpWatch{stall: stall, cancel: cancel}, oauth: oauth}
	var p MCPProbe
	p.Err = c.open(server, e, func() error {
		for t, err := range c.client.Tools(c.ctx, nil) {
			if err != nil {
				return err
			}
			p.Tools = append(p.Tools, t.Name)
		}
		return context.Cause(c.ctx)
	})
	if p.Err == nil {
		p.Err = c.close()
	}
	p.Stderr = c.stderr.lines()
	return p
}

func (c *mcpServer) listTools(s *conversation, allowed []string) error {
	seen := map[string]bool{}
	for t, err := range c.client.Tools(c.ctx, nil) {
		if err != nil {
			return err
		}
		name := "mcp__" + c.name + "__" + t.Name
		if t.Name == "" || len(name) > 64 || !mcpName.MatchString(name) || len(allowed) > 0 && !slices.Contains(allowed, t.Name) {
			continue
		}
		if seen[name] {
			return fmt.Errorf("duplicate MCP tool %q", name)
		}
		seen[name] = true
		schema, err := json.Marshal(t.InputSchema)
		if err != nil {
			return err
		}
		spec := codex.ToolSpec{Name: name, Description: t.Description, Parameters: schema}
		h, err := c.harness(s, t.Name, spec)
		if err != nil {
			return err
		}
		c.tools = append(c.tools, h)
	}
	return context.Cause(c.ctx)
}

var mcpName = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func (c *mcpServer) pipeError() error {
	c.watch.mu.Lock()
	defer c.watch.mu.Unlock()
	return c.watch.readErr
}

func (c *mcpServer) call(ctx context.Context, s *conversation, name string, args json.RawMessage) string {
	exited := func(err error) string { return fmt.Sprintf("error: mcp server %s exited: %v", c.name, err) }
	if err := cmp.Or(context.Cause(c.ctx), c.pipeError()); err != nil {
		return exited(c.failure(s, err))
	}
	params := &mcp.CallToolParams{Name: name, Arguments: args}
	token := rand.Text()
	params.SetProgressToken(token)
	c.watch.start(token)
	op, cancel := context.WithCancel(c.ctx)
	stop := context.AfterFunc(ctx, cancel)
	result, err := c.client.CallTool(op, params)
	stop()
	cancel()
	c.watch.stop()
	if cause := context.Cause(c.ctx); cause != nil {
		return exited(c.failure(s, cause))
	}
	if err != nil {
		if ctx.Err() != nil {
			return "error: " + ctx.Err().Error()
		}
		if _, ok := errors.AsType[*jsonrpc.Error](err); ok && c.pipeError() == nil {
			return "error: " + err.Error()
		}
		return exited(c.failure(s, cmp.Or(c.pipeError(), err)))
	}
	if c.external {
		return externalOutput(result)
	}
	return s.mcpResult(name, result)
}

// Publish terminal failures on the session goroutine, including between tool calls.
func (s *conversation) checkMCP() {
	for _, c := range s.mcpServers {
		if err := c.pipeError(); c.err == nil && err != nil {
			failure := c.failure(s, err).Error()
			if c.external {
				failure = "연결 종료"
			}
			s.appendItem("harness", message("MCP "+c.name+": "+failure), nil)
		}
	}
}

func (c *mcpServer) failure(s *conversation, cause error) error {
	if c.err != nil {
		return c.err
	}
	c.watch.cancel(cause)
	if c.process != nil {
		cause = errors.Join(cause, c.process.Close())
	} else {
		go c.client.Close()
	}
	status := MCPStatus{Name: c.name, Error: cause.Error(), Diagnostic: c.stderr.diagnostic()}
	s.record(Event{MCP: &status})
	c.err = cause
	if status.Diagnostic != "" {
		c.err = fmt.Errorf("%w\n%s", cause, status.Diagnostic)
	}
	return c.err
}

func (s *conversation) mcpResult(name string, r *mcp.CallToolResult) string {
	var text strings.Builder
	if r.IsError {
		text.WriteString("error: ")
	}
	for _, part := range r.Content {
		switch p := part.(type) {
		case *mcp.TextContent:
			text.WriteString(p.Text)
		case *mcp.ImageContent:
			format, ok := strings.CutPrefix(p.MIMEType, "image/")
			if !ok {
				text.WriteString("[image omitted]")
				continue
			}
			if err := s.addImage(name, format, p.Data); err != nil {
				fmt.Fprintf(&text, "[image omitted] (%s)", err)
			}
		case *mcp.AudioContent:
			text.WriteString("[audio omitted]")
		default:
			data, _ := json.Marshal(p)
			var kind struct{ Type string }
			json.Unmarshal(data, &kind)
			fmt.Fprintf(&text, "[%s omitted]", kind.Type)
		}
	}
	return text.String()
}
