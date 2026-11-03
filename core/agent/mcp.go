package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type MCPServer struct {
	Name       string
	Command    []string
	Env        map[string]string
	URL, Token string
	Tools      []string
	Transport  http.RoundTripper
}

type MCPScope struct {
	Worktree, Serve, Required string
	ReadOnly, Approval        bool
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

type mcpConnection struct {
	session *mcp.ClientSession
	stop    func() error
}

type MCPSession struct {
	connections []mcpConnection
	tools       map[string]mcpTool
	secrets     []string
}

func Run(ctx context.Context, spec Spec) (Result, error) {
	return runMCP(ctx, spec, func(ctx context.Context, servers []MCPServer, scope MCPScope) (*MCPSession, []MCPServerStatus) {
		return openMCPStarted(ctx, servers, scope, spec.StartMCPCommand)
	})
}

func runMCP(ctx context.Context, spec Spec, open func(context.Context, []MCPServer, MCPScope) (*MCPSession, []MCPServerStatus)) (result Result, runErr error) {
	statuses := spec.MCPInvalid
	if spec.MCP == nil && len(spec.MCPServers) > 0 {
		var opened []MCPServerStatus
		spec.MCP, opened = open(ctx, spec.MCPServers, spec.MCPScope)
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

func OpenMCP(ctx context.Context, servers []MCPServer, scope MCPScope) (*MCPSession, []MCPServerStatus) {
	return openMCPStarted(ctx, servers, scope, StartMCPCommand)
}

type mcpStart func(context.Context, []string, []string) (io.WriteCloser, io.ReadCloser, func() error, error)

func openMCPStarted(ctx context.Context, servers []MCPServer, scope MCPScope, start mcpStart) (*MCPSession, []MCPServerStatus) {
	if start == nil {
		start = StartMCPCommand
	}
	return openMCP(ctx, servers, scope, func(server MCPServer) mcp.Transport { return mcpTransport(ctx, server, start) })
}

func openMCP(ctx context.Context, servers []MCPServer, scope MCPScope, transport func(MCPServer) mcp.Transport) (*MCPSession, []MCPServerStatus) {
	s := &MCPSession{tools: map[string]mcpTool{}}
	servers = slices.Clone(servers)
	sort.Slice(servers, func(i, j int) bool { return servers[i].Name < servers[j].Name })
	var selected []MCPServer
	for _, original := range servers {
		server, selectedServer := mcpScoped(original, scope)
		s.secrets = append(s.secrets, server.Token)
		for key, value := range original.Env {
			s.secrets = append(s.secrets, value, server.Env[key])
		}
		if selectedServer {
			selected = append(selected, server)
		}
	}
	sort.Slice(s.secrets, func(i, j int) bool { return len(s.secrets[i]) > len(s.secrets[j]) })
	var statuses []MCPServerStatus
	for _, server := range selected {
		status := s.connect(ctx, server, transport(server), scope)
		status.Error = s.redact(status.Error)
		statuses = append(statuses, status)
	}
	return s, statuses
}

func mcpScoped(server MCPServer, scope MCPScope) (MCPServer, bool) {
	found, available := false, true
	replacer := strings.NewReplacer("{worktree}", scope.Worktree, "{serve}", scope.Serve)
	replace := func(value string) string {
		found = found || scope.Required != "" && strings.Contains(value, scope.Required)
		available = available && (!strings.Contains(value, "{worktree}") || scope.Worktree != "") && (!strings.Contains(value, "{serve}") || scope.Serve != "")
		return replacer.Replace(value)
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
	return server, available && (scope.Required == "" || len(server.Command) > 0 && found)
}

// StartMCPCommand keeps the process tree under the same lifetime boundary as gate.
func StartMCPCommand(ctx context.Context, argv, env []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	process, input, output, err := gate.StartPipe(ctx, "", argv, env, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	return input, output, process.Stop, nil
}

func mcpTransport(ctx context.Context, s MCPServer, start mcpStart) mcp.Transport {
	if len(s.Command) > 0 {
		return &mcpCommand{ctx: ctx, server: s, start: start}
	}
	return &mcp.StreamableClientTransport{Endpoint: s.URL, DisableStandaloneSSE: true,
		HTTPClient: &http.Client{Transport: mcpBearer{token: s.Token, transport: s.Transport}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type mcpCommand struct {
	ctx    context.Context
	server MCPServer
	start  mcpStart
	stop   func() error
}

func (c *mcpCommand) Connect(ctx context.Context) (mcp.Connection, error) {
	env := os.Environ()
	for key, value := range c.server.Env {
		env = append(env, key+"="+value)
	}
	input, output, stop, err := c.start(c.ctx, c.server.Command, env)
	c.stop = stop
	if err == nil {
		var connection mcp.Connection
		connection, err = (&mcp.IOTransport{Reader: output, Writer: input}).Connect(ctx)
		if err == nil {
			return connection, nil
		}
	}
	if input != nil {
		err = errors.Join(err, input.Close())
	}
	if output != nil {
		err = errors.Join(err, output.Close())
	}
	return nil, err
}

type mcpBearer struct {
	token     string
	transport http.RoundTripper
}

func (b mcpBearer) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	if b.token != "" {
		req.Header.Set("Authorization", "Bearer "+b.token)
	}
	transport := b.transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	return transport.RoundTrip(req)
}

func (s *MCPSession) connect(ctx context.Context, server MCPServer, transport mcp.Transport, scope MCPScope) MCPServerStatus {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	status := MCPServerStatus{Name: server.Name, State: "error"}
	client := mcp.NewClient(&mcp.Implementation{Name: "theora", Version: "1"}, nil)
	cs, err := client.Connect(ctx, transport, nil)
	var stop func() error
	if command, ok := transport.(*mcpCommand); ok {
		stop = command.stop
	}
	if err != nil {
		status.Error = errors.Join(err, stopMCPProcess(stop)).Error()
		return status
	}
	var tools []mcpTool
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			status.Error = errors.Join(err, cs.Close(), stopMCPProcess(stop)).Error()
			return status
		}
		if scope.ReadOnly && !mcpReadOnly(server, tool) {
			continue
		}
		entry, reason := s.mcpToolEntry(server, cs, tool, scope.Approval)
		if reason != "" {
			status.Error = reason
			continue
		}
		tools = append(tools, entry)
	}
	s.connections = append(s.connections, mcpConnection{session: cs, stop: stop})
	for _, tool := range tools {
		s.tools[tool.spec.Name] = tool
	}
	status.State, status.Tools = "connected", len(tools)
	return status
}

func (s *MCPSession) mcpToolEntry(server MCPServer, cs *mcp.ClientSession, tool *mcp.Tool, approval bool) (mcpTool, string) {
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
	if approval && !readOnly {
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
	return s.call(ctx, name, arguments, nil)
}

func (s *MCPSession) call(ctx context.Context, name, arguments string, receive func(codex.Image) (string, error)) string {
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
	var parts []string
	code := lang.Current()
	if result.IsError {
		text.WriteString("tool_error: ")
	}
	for _, content := range result.Content {
		if part, ok := content.(*mcp.TextContent); ok {
			text.WriteString(part.Text)
			continue
		}
		if part, ok := content.(*mcp.ImageContent); ok && receive != nil {
			name, err := receive(codex.Image{Mime: part.MIMEType, Data: part.Data})
			if err != nil {
				text.WriteString(fmt.Sprintf(lang.Text(code, "[%s 생략]"), "image"))
				text.WriteString(" (" + err.Error() + ")")
			} else {
				parts = append(parts, text.String(), name)
				text.Reset()
			}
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
	if len(parts) == 0 {
		return s.output(text.String())
	}
	return s.evidenceOutput(append(parts, text.String()))
}

// Even parts are server text, odd parts are engine-owned evidence identifiers.
func (s *MCPSession) evidenceOutput(parts []string) string {
	var boundaries []int
	var joined strings.Builder
	for i, part := range parts {
		if i%2 == 0 {
			parts[i] = s.redact(part)
		} else {
			boundaries = append(boundaries, joined.Len())
		}
		joined.WriteString(parts[i])
		if i%2 != 0 {
			boundaries = append(boundaries, joined.Len())
		}
	}
	masks := s.evidenceCrossings(joined.String(), boundaries)
	var out strings.Builder
	var names []mcpRange
	offset := 0
	for i, part := range parts {
		if i%2 == 0 {
			out.WriteString(mcpMaskedText(part, offset, masks))
		} else {
			start := out.Len()
			out.WriteString(part)
			names = append(names, mcpRange{start, out.Len()})
		}
		offset += len(part)
	}
	return mcpLimit(out.String(), names)
}

type mcpRange struct{ start, end int }

// A secret can span server text and a name; mask its server-owned portion only.
func (s *MCPSession) evidenceCrossings(text string, boundaries []int) []mcpRange {
	var masks []mcpRange
	for _, secret := range s.secrets {
		if len(secret) < 2 {
			continue
		}
		for _, boundary := range boundaries {
			from := max(0, boundary-len(secret)+1)
			end := min(len(text), boundary+len(secret)-1)
			for from < boundary && end-from >= len(secret) {
				index := strings.Index(text[from:end], secret)
				if index < 0 || from+index >= boundary {
					break
				}
				start := from + index
				if start+len(secret) > boundary {
					masks = append(masks, mcpRange{start, start + len(secret)})
				}
				from = start + 1
			}
		}
	}
	sort.Slice(masks, func(i, j int) bool { return masks[i].start < masks[j].start })
	count := 0
	for _, mask := range masks {
		if count > 0 && mask.start <= masks[count-1].end {
			masks[count-1].end = max(masks[count-1].end, mask.end)
		} else {
			masks[count] = mask
			count++
		}
	}
	return masks[:count]
}

func mcpMaskedText(text string, offset int, masks []mcpRange) string {
	var out strings.Builder
	end, cursor := offset+len(text), offset
	first := sort.Search(len(masks), func(i int) bool { return masks[i].end > offset })
	for _, mask := range masks[first:] {
		if mask.start >= end {
			break
		}
		start, stop := max(cursor, mask.start), min(end, mask.end)
		if start < stop {
			out.WriteString(text[cursor-offset : start-offset])
			out.WriteString("[redacted]")
			cursor = stop
		}
	}
	out.WriteString(text[cursor-offset:])
	return out.String()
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
	return mcpLimit(s.redact(text), nil)
}

func mcpLimit(text string, names []mcpRange) string {
	chars := []rune(text)
	if len(chars) <= 16000 {
		return string(chars)
	}
	cut, cursor, count := 16000, 0, 0
	for _, name := range names {
		count += utf8.RuneCountInString(text[cursor:name.start])
		if count >= cut {
			break
		}
		end := count + utf8.RuneCountInString(text[name.start:name.end])
		if end > cut {
			cut = count
			break
		}
		cursor, count = name.end, end
	}
	return string(chars[:cut]) + "\n[truncated]"
}

func stopMCPProcess(stop func() error) error {
	if stop == nil {
		return nil
	}
	return stop()
}

func (s *MCPSession) Close() error {
	var err error
	for _, connection := range s.connections {
		err = errors.Join(err, connection.session.Close(), stopMCPProcess(connection.stop))
	}
	s.connections, s.tools = nil, nil
	if err != nil {
		return errors.New(s.redact(err.Error()))
	}
	return nil
}
