package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCPServer is the engine's snapshot of one server's credentials and allowlist.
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

// MCPSession owns connections and a fixed tool snapshot for a single chat turn.
type MCPSession struct {
	connections []*mcp.ClientSession
	tools       map[string]mcpTool
	secrets     []string
}

func OpenMCP(ctx context.Context, servers []MCPServer, all bool) (*MCPSession, []MCPServerStatus) {
	return openMCP(ctx, servers, all, mcpTransport)
}

func openMCP(ctx context.Context, servers []MCPServer, all bool, transport func(MCPServer) mcp.Transport) (*MCPSession, []MCPServerStatus) {
	s := &MCPSession{tools: map[string]mcpTool{}}
	servers = slices.Clone(servers)
	sort.Slice(servers, func(i, j int) bool { return servers[i].Name < servers[j].Name })
	for _, server := range servers {
		s.secrets = append(s.secrets, server.Token)
		for _, value := range server.Env {
			s.secrets = append(s.secrets, value)
		}
	}
	sort.Slice(s.secrets, func(i, j int) bool { return len(s.secrets[i]) > len(s.secrets[j]) })
	var statuses []MCPServerStatus
	for _, server := range servers {
		status := s.connect(ctx, server, transport(server), all)
		status.Error = s.redact(status.Error)
		statuses = append(statuses, status)
	}
	return s, statuses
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

func (s *MCPSession) connect(ctx context.Context, server MCPServer, transport mcp.Transport, all bool) MCPServerStatus {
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
		// The design chat sees only tools that are both listed and read-only.
		if !all && !mcpDesignTool(server, tool) {
			continue
		}
		// mcpToolEntry builds one exposed tool. An omitted tool still connects the
		// session; it just carries a status error like the checks below.
		entry, reason := s.mcpToolEntry(server, cs, tool, all)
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

// mcpDesignTool reports whether the design chat may expose this tool: it is
// listed (or read-only hinted when no list exists) and not write/destructive.
func mcpDesignTool(server MCPServer, tool *mcp.Tool) bool {
	listed := slices.Contains(server.Tools, tool.Name)
	if len(server.Tools) == 0 {
		listed = tool.Annotations != nil && tool.Annotations.ReadOnlyHint
	}
	return listed && mcpReadOnly(server, tool)
}

// mcpToolEntry prepares one exposed tool. A nonempty reason means the tool is
// omitted because its exposed name or metadata failed a check.
func (s *MCPSession) mcpToolEntry(server MCPServer, cs *mcp.ClientSession, tool *mcp.Tool, all bool) (mcpTool, string) {
	name := "mcp__" + server.Name + "__" + tool.Name
	if len(name) > 64 || !regexp.MustCompile(`^[a-zA-Z0-9_-]+$`).MatchString(name) {
		return mcpTool{}, "omitted MCP tool with invalid or overlong exposed name"
	}
	schema, err := json.Marshal(tool.InputSchema)
	reasonAdded := false
	if all {
		schema, reasonAdded = mcpReason(schema)
	}
	var metadata any
	description := s.redact(tool.Description)
	// Conservatively omit schemas containing credentials rather than changing
	// keys, constraints or references. Inspect decoded strings too so JSON
	// escaping cannot hide a credential. Keep safe schemas unchanged.
	if err != nil || json.Unmarshal(schema, &metadata) != nil || s.mcpMetadataSecret([]any{name, description, string(schema), metadata}) {
		return mcpTool{}, "omitted MCP tool with sensitive metadata"
	}
	return mcpTool{spec: codex.ToolSpec{Name: name, Description: description, Parameters: schema}, name: tool.Name, session: cs, readOnly: mcpReadOnly(server, tool), reasonAdded: reasonAdded}, ""
}

// mcpMetadataSecret inspects only metadata received from tools/list.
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

// The SDK's plain bool merges an omitted readOnlyHint with explicit false.
// With any annotations present, keep that ambiguity on the approval side: a
// title or destructiveHint:false (additive writes) is not itself a read claim.
// Falling back to tools here could silently allow an explicit write declaration.
// Only absent annotations use the user's tools list; a true read hint wins.
func mcpReadOnly(server MCPServer, tool *mcp.Tool) bool {
	if tool.Annotations != nil {
		return tool.Annotations.ReadOnlyHint
	}
	return slices.Contains(server.Tools, tool.Name)
}

// ReadOnly uses the server's read hint, or the user's read-tool declaration.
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
		text.WriteString("[" + kind.Type + " 생략]")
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
