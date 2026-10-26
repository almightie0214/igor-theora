package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type MCPServer struct {
	Name       string
	Command    []string
	Env        map[string]string
	URL, Token string
	Tools      []string
}

type MCPServerStatus struct {
	Name  string `json:"-"`
	State string `json:"state"`
	Tools int    `json:"tools"`
	Error string `json:"error,omitempty"`
}

type mcpTool struct {
	spec        codex.ToolSpec
	name        string
	session     *mcp.ClientSession
	readOnly    bool
	reasonAdded bool
}

type MCPSession struct {
	connections []*mcp.ClientSession
	tools       map[string]mcpTool
	secrets     []string
}

func Run(ctx context.Context, spec Spec) (Result, error) {
	return runMCP(ctx, spec, OpenMCP)
}

func runMCP(ctx context.Context, spec Spec, open func(context.Context, []MCPServer, string, bool) (*MCPSession, []MCPServerStatus)) (result Result, runErr error) {
	statuses := spec.MCPInvalid
	if spec.MCP == nil && len(spec.MCPServers) > 0 {
		var opened []MCPServerStatus
		spec.MCP, opened = open(ctx, spec.MCPServers, spec.Worktree, true)
		statuses = append(statuses, opened...)
		defer func() {
			if err := spec.MCP.Close(); err != nil {
				runErr = errors.Join(runErr, &RunError{Failure: "internal_error", Cause: err})
			}
		}()
	}
	return runLoop(ctx, spec, statuses)
}

func (l *loop) mcpNotes(statuses []MCPServerStatus) error {
	for _, status := range statuses {
		if status.State != "error" {
			continue
		}
		if l.spec.MCP != nil {
			status.Name, status.Error = l.spec.MCP.redact(status.Name), l.spec.MCP.redact(status.Error)
		}
		if err := l.emit(Note, map[string]any{"mcp_error": map[string]string{"server": status.Name, "error": status.Error}}); err != nil {
			return err
		}
	}
	return nil
}

func OpenMCP(ctx context.Context, servers []MCPServer, worktree string, task bool) (*MCPSession, []MCPServerStatus) {
	return openMCP(ctx, servers, worktree, task, mcpTransport)
}

func openMCP(ctx context.Context, servers []MCPServer, worktree string, task bool, transport func(MCPServer) mcp.Transport) (*MCPSession, []MCPServerStatus) {
	s := &MCPSession{tools: map[string]mcpTool{}}
	servers = slices.Clone(servers)
	sort.Slice(servers, func(i, j int) bool { return servers[i].Name < servers[j].Name })
	var selected []MCPServer
	for _, original := range servers {
		server, usesWorktree := mcpWorktree(original, worktree)
		s.secrets = append(s.secrets, server.Token)
		for key, value := range original.Env {
			s.secrets = append(s.secrets, value, server.Env[key])
		}
		if !task || len(server.Command) > 0 && usesWorktree {
			selected = append(selected, server)
		}
	}
	sort.Slice(s.secrets, func(i, j int) bool { return len(s.secrets[i]) > len(s.secrets[j]) })
	var statuses []MCPServerStatus
	for _, server := range selected {
		status := s.connect(ctx, server, transport(server), task)
		status.Error = s.redact(status.Error)
		statuses = append(statuses, status)
	}
	return s, statuses
}

func mcpWorktree(server MCPServer, worktree string) (MCPServer, bool) {
	found := false
	replace := func(value string) string {
		found = found || strings.Contains(value, "{worktree}")
		return strings.ReplaceAll(value, "{worktree}", worktree)
	}
	server.Command = slices.Clone(server.Command)
	for i, value := range server.Command {
		server.Command[i] = replace(value)
	}
	env := make(map[string]string, len(server.Env))
	for key, value := range server.Env {
		env[key] = replace(value)
	}
	server.Env = env
	return server, found
}

func mcpTransport(s MCPServer) mcp.Transport {
	if len(s.Command) > 0 {
		cmd := exec.Command(s.Command[0], s.Command[1:]...)
		cmd.Env = os.Environ()
		for key, value := range s.Env {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
		return &mcp.CommandTransport{Command: cmd}
	}
	return &mcp.StreamableClientTransport{Endpoint: s.URL, DisableStandaloneSSE: true,
		HTTPClient: &http.Client{Transport: mcpBearer{token: s.Token}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type mcpBearer struct{ token string }

func (b mcpBearer) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	if b.token != "" {
		req.Header.Set("Authorization", "Bearer "+b.token)
	}
	return http.DefaultTransport.RoundTrip(req)
}

func (s *MCPSession) connect(ctx context.Context, server MCPServer, transport mcp.Transport, task bool) MCPServerStatus {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	status := MCPServerStatus{Name: server.Name, State: "error"}
	client := mcp.NewClient(&mcp.Implementation{Name: "theora", Version: "1"}, nil)
	cs, err := client.Connect(ctx, transport, nil)
	if err != nil {
		status.Error = err.Error()
		return status
	}
	var tools []mcpTool
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			status.Error = errors.Join(err, cs.Close()).Error()
			return status
		}
		if task && !mcpReadOnly(server, tool) {
			continue
		}
		entry, reason := s.mcpToolEntry(server, cs, tool)
		if reason != "" {
			status.Error = reason
			continue
		}
		tools = append(tools, entry)
	}
	s.connections = append(s.connections, cs)
	for _, tool := range tools {
		s.tools[tool.spec.Name] = tool
	}
	status.State, status.Tools = "connected", len(tools)
	return status
}

func (s *MCPSession) mcpToolEntry(server MCPServer, cs *mcp.ClientSession, tool *mcp.Tool) (mcpTool, string) {
	name := "mcp__" + server.Name + "__" + tool.Name
	if len(name) > 64 || !regexp.MustCompile(`^[a-zA-Z0-9_-]+$`).MatchString(name) {
		return mcpTool{}, "omitted MCP tool with invalid or overlong exposed name"
	}
	schema, err := json.Marshal(tool.InputSchema)
	if err != nil {
		return mcpTool{}, "omitted MCP tool with sensitive metadata"
	}
	readOnly := mcpReadOnly(server, tool)
	reasonAdded := false
	if !readOnly {
		schema, reasonAdded = mcpReason(schema)
	}
	var metadata any
	description := s.redact(tool.Description)
	// Redacting schema keys or constraints would change their meaning; decode too so escaping cannot hide secrets.
	if json.Unmarshal(schema, &metadata) != nil || s.mcpMetadataSecret([]any{name, description, string(schema), metadata}) {
		return mcpTool{}, "omitted MCP tool with sensitive metadata"
	}
	return mcpTool{spec: codex.ToolSpec{Name: name, Description: description, Parameters: schema}, name: tool.Name, session: cs, readOnly: readOnly, reasonAdded: reasonAdded}, ""
}

func (s *MCPSession) mcpMetadataSecret(value any) bool {
	switch value := value.(type) {
	case string:
		for _, secret := range s.secrets {
			if secret != "" && strings.Contains(value, secret) {
				return true
			}
		}
	case map[string]any:
		for key, item := range value {
			if s.mcpMetadataSecret(key) || s.mcpMetadataSecret(item) {
				return true
			}
		}
	case []any:
		for _, item := range value {
			if s.mcpMetadataSecret(item) {
				return true
			}
		}
	}
	return false
}

// The SDK conflates absent readOnlyHint with false; falling back to the user's list
// when annotations exist could silently allow an explicit write declaration.
func mcpReadOnly(server MCPServer, tool *mcp.Tool) bool {
	if tool.Annotations != nil {
		return tool.Annotations.ReadOnlyHint
	}
	return slices.Contains(server.Tools, tool.Name)
}

func (s *MCPSession) ReadOnly(name string) bool { return s.tools[name].readOnly }

func mcpReason(schema []byte) ([]byte, bool) {
	var value map[string]any
	if json.Unmarshal(schema, &value) != nil || value == nil {
		return nil, false
	}
	properties, _ := value["properties"].(map[string]any)
	if properties == nil {
		properties = map[string]any{}
		value["properties"] = properties
	}
	if _, exists := properties["reason"]; exists {
		return schema, false
	}
	properties["reason"] = map[string]any{"type": "string", "description": "Reason for this action, displayed on an approval card."}
	data, err := json.Marshal(value)
	if err != nil {
		return schema, false
	}
	return data, true
}

func (s *MCPSession) assistantInput(name, arguments string) (string, string, error) {
	tool, ok := s.tools[name]
	if !ok {
		return "", "", errors.New("unknown MCP tool")
	}
	var value map[string]json.RawMessage
	if err := json.Unmarshal([]byte(arguments), &value); err != nil {
		return "", "", err
	}
	if value == nil {
		return "", "", errors.New("MCP arguments must be an object")
	}
	if !tool.reasonAdded {
		return arguments, "", nil
	}
	var reason string
	if raw, ok := value["reason"]; ok {
		if err := json.Unmarshal(raw, &reason); err != nil {
			return "", "", err
		}
	}
	delete(value, "reason")
	data, err := json.Marshal(value)
	return string(data), reason, err
}

func (s *MCPSession) redactJSON(arguments string) string {
	var value any
	if json.Unmarshal([]byte(arguments), &value) != nil {
		return "[invalid JSON]"
	}
	data, err := json.Marshal(s.mcpDisplay(value))
	if err != nil {
		return "[invalid JSON]"
	}
	return s.redact(string(data))
}

func (s *MCPSession) mcpDisplay(value any) any {
	switch v := value.(type) {
	case string:
		return s.redact(v)
	case map[string]any:
		result := map[string]any{}
		for k, item := range v {
			result[s.redact(k)] = s.mcpDisplay(item)
		}
		return result
	case []any:
		for i := range v {
			v[i] = s.mcpDisplay(v[i])
		}
	}
	return value
}

func (s *MCPSession) Tools() []codex.ToolSpec {
	var tools []codex.ToolSpec
	for _, tool := range s.tools {
		tools = append(tools, tool.spec)
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	return tools
}

func (s *MCPSession) Call(ctx context.Context, name, arguments string) string {
	tool, ok := s.tools[name]
	if !ok {
		return "tool_error: unknown MCP tool"
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	result, err := tool.session.CallTool(ctx, &mcp.CallToolParams{Name: tool.name, Arguments: json.RawMessage(arguments)})
	if err != nil {
		return s.output("tool_error: " + err.Error())
	}
	var text strings.Builder
	code := lang.Current()
	if result.IsError {
		text.WriteString("tool_error: ")
	}
	for _, content := range result.Content {
		if part, ok := content.(*mcp.TextContent); ok {
			text.WriteString(part.Text)
			continue
		}
		data, err := json.Marshal(content)
		if err != nil {
			return s.output("tool_error: " + err.Error())
		}
		var kind struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(data, &kind); err != nil {
			return s.output("tool_error: " + err.Error())
		}
		text.WriteString(fmt.Sprintf(lang.Text(code, "[%s 생략]"), kind.Type))
	}
	return s.output(text.String())
}

func (s *MCPSession) redact(text string) string {
	var pairs []string
	for _, value := range s.secrets {
		if value != "" {
			pairs = append(pairs, value, "[redacted]")
		}
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

func (s *MCPSession) output(text string) string {
	chars := []rune(s.redact(text))
	if len(chars) > 16000 {
		return string(chars[:16000]) + "\n[truncated]"
	}
	return string(chars)
}

func (s *MCPSession) Close() error {
	var err error
	for _, cs := range s.connections {
		err = errors.Join(err, cs.Close())
	}
	s.connections, s.tools = nil, nil
	if err != nil {
		return errors.New(s.redact(err.Error()))
	}
	return nil
}
