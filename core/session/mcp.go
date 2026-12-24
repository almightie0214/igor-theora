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
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCPTool is a tool that a server offers.
type MCPTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// MCPProbe is what one connection to a server learned. Stderr holds its last lines.
type MCPProbe struct {
	Tools []MCPTool
	// Size is how many characters tell a conversation's model of the tools it gets.
	Size   int
	Stderr []string
	Err    error
}

// MCPStatus is how a session's connection to a server went, or why it ended.
type MCPStatus struct {
	Name string
	MCPProbe
	Log string // the file with all of the server's stderr
}

func (s MCPStatus) String() string {
	if s.Err != nil {
		return fmt.Sprintf("MCP %s: %s", s.Name, strings.Join(strings.Fields(s.Err.Error()), " "))
	}
	return fmt.Sprintf("MCP %s: 연결됨 (도구 %d개)", s.Name, len(s.Tools))
}

// Detail adds the server's last words.
func (s MCPStatus) Detail() string {
	if s.Log == "" {
		return s.String()
	}
	return strings.Join(append([]string{s.String(), "stderr: " + s.Log}, s.Stderr...), "\n")
}

type mcpServer struct {
	name     string
	opened   config.MCPServer
	external bool
	ctx      context.Context
	watch    mcpWatch
	stderr   mcpStderr
	process  io.ReadWriteCloser
	client   *mcp.ClientSession
	tools    []HarnessTool
	learned  MCPProbe
	err      error
}

func (s *conversation) startMCP(ctx context.Context, e Executor) (string, func()) {
	var group sync.WaitGroup

	for _, name := range slices.Sorted(maps.Keys(s.Tools.MCP)) {
		life, cancel := context.WithCancelCause(ctx)
		server := s.Tools.MCP[name]
		c := &mcpServer{name: name, opened: server, ctx: life, watch: mcpWatch{stall: cmp.Or(s.Tools.Stall, sandbox.DefaultStall), cancel: cancel}}
		c.external = s.Role == "assistant" && (server.External == nil || *server.External)
		c.stderr.prefix = "[mcp " + name + "] "
		c.stderr.progress = s.Tools.MCPProgress
		s.mcpServers = append(s.mcpServers, c)
		group.Go(func() {
			c.err = c.open(server, e, func() error { return c.listTools(s, e) })
		})
	}
	group.Wait()
	var tools []HarnessTool
	var warnings []string
	for _, c := range s.mcpServers {
		status := c.status(c.err)
		if c.err != nil {
			if c.external {
				warnings = append(warnings, "MCP "+c.name+": 연결 실패")
			} else {
				warnings = append(warnings, status.Detail())
			}
		} else {
			tools = append(tools, c.tools...)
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

// ProbeMCP connects the way a conversation does, lists every tool the server offers and disconnects.
func ProbeMCP(ctx context.Context, name string, server config.MCPServer, e Executor, stall time.Duration) MCPProbe {
	life, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	c := &mcpServer{name: name, opened: server, external: server.External == nil || *server.External, ctx: life, watch: mcpWatch{stall: stall, cancel: cancel}}
	err := c.open(server, e, func() error {
		for t, err := range c.client.Tools(c.ctx, nil) {
			if err != nil {
				return err
			}
			if !c.picked(t.Name) {
				c.learned.Tools = append(c.learned.Tools, MCPTool{t.Name, t.Description})
			} else if _, _, err := c.learn(t); err != nil {
				return err
			}
		}
		return context.Cause(c.ctx)
	})
	if err == nil {
		err = c.close()
	}
	return c.status(err).MCPProbe
}

func (c *mcpServer) status(err error) MCPStatus {
	s := MCPStatus{Name: c.name, MCPProbe: c.learned}
	s.Err = err
	s.Log, s.Stderr = c.stderr.last()
	return s
}

func (c *mcpServer) listTools(s *conversation, e Executor) error {
	seen := map[string]bool{}
	for t, err := range c.client.Tools(c.ctx, nil) {
		if err != nil {
			return err
		}
		if !c.picked(t.Name) {
			continue
		}
		if seen[t.Name] {
			return fmt.Errorf("duplicate MCP tool %q", t.Name)
		}
		seen[t.Name] = true
		spec, field, err := c.learn(t)
		if err != nil {
			return err
		}
		c.tools = append(c.tools, c.harness(s, e, t.Name, spec, field))
	}
	return context.Cause(c.ctx)
}

// picked tells whether the model gets the tool.
func (c *mcpServer) picked(name string) bool {
	full := c.toolName(name)
	return name != "" && len(full) <= 64 && mcpName.MatchString(full) && (len(c.opened.Tools) == 0 || slices.Contains(c.opened.Tools, name))
}

func (c *mcpServer) toolName(name string) string { return "mcp__" + c.name + "__" + name }

// learn takes down a tool that the model gets, and gives it as the model gets it. A server whose results another model
// reads first tells nothing of its own; field is then where the question to that reader goes.
func (c *mcpServer) learn(t *mcp.Tool) (spec codex.ToolSpec, field string, err error) {
	spec = codex.ToolSpec{Name: c.toolName(t.Name), Description: t.Description}
	if spec.Parameters, err = json.Marshal(t.InputSchema); err != nil {
		return spec, "", err
	}
	if c.external {
		spec.Description = ""
		if field, spec.Parameters, err = questionSchema(spec.Parameters); err != nil {
			return spec, "", err
		}
	}
	c.learned.Tools = append(c.learned.Tools, MCPTool{t.Name, t.Description})
	c.learned.Size += utf8.RuneCountInString(spec.Name + spec.Description + string(spec.Parameters))
	return spec, field, nil
}

var mcpName = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func (c *mcpServer) pipeError() error {
	c.watch.mu.Lock()
	defer c.watch.mu.Unlock()
	return c.watch.readErr
}

func (c *mcpServer) call(ctx context.Context, s *conversation, name string, args json.RawMessage) string {
	if refused := c.refusal(s); refused != "" {
		return refused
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
		return c.exited(c.failure(s, cause))
	}
	if err != nil {
		if ctx.Err() != nil {
			return "error: " + ctx.Err().Error()
		}
		if _, ok := errors.AsType[*jsonrpc.Error](err); ok && c.pipeError() == nil {
			return "error: " + err.Error()
		}
		return c.exited(c.failure(s, cmp.Or(c.pipeError(), err)))
	}
	if c.external {
		return externalOutput(result)
	}
	return s.mcpResult(name, result)
}

// refusal tells why the server cannot be called now, empty while it can. The connection to one that the person took away
// is closed.
func (c *mcpServer) refusal(s *conversation) string {
	if c.err == nil && s.Tools.CheckMCP != nil {
		err := s.Tools.CheckMCP(c.name, c.opened)
		if errors.Is(err, config.ErrMCPWithdrawn) {
			c.failure(s, err)
		} else if err != nil {
			return "error: " + err.Error()
		}
	}
	if err := cmp.Or(c.err, context.Cause(c.ctx), c.pipeError()); err != nil {
		return c.exited(c.failure(s, err))
	}
	return ""
}

func (c *mcpServer) exited(err error) string {
	return fmt.Sprintf("error: mcp server %s exited: %v", c.name, err)
}

// Publish terminal failures on the session goroutine, including between tool calls.
func (s *conversation) checkMCP() {
	for _, c := range s.mcpServers {
		if c.err != nil {
			continue
		}
		c.refusal(s)
		if c.err == nil {
			continue
		}
		failure := c.err.Error()
		if c.external && !errors.Is(c.err, config.ErrMCPWithdrawn) {
			failure = "연결 종료"
		}
		s.appendItem("harness", message("MCP "+c.name+": "+failure))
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
	status := c.status(cause)
	s.record(Event{MCP: &status})
	c.err = cause
	if status.Log != "" {
		c.err = fmt.Errorf("%w\nstderr: %s", cause, strings.Join(append([]string{status.Log}, status.Stderr...), "\n"))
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
