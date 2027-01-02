package agentcli

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

type mcpInput struct {
	Server, Tool string
	Arguments    json.RawMessage
}

// Only agy's own top-level discriminator distinguishes MCP dispatch from model-controlled native input.
// Recompute the identity from the merged input on every patch, including the permission request.
func (c *client) identify(t *ToolCall, data json.RawMessage) error {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(data, &envelope); err != nil {
		return err
	}
	if name, ok := envelope["name"]; ok {
		t.Name = ""
		if err := json.Unmarshal(name, &t.Name); err != nil {
			return err
		}
	}
	t.HostTool, t.mcp = "", nil
	if t.Name != "call_mcp_tool" {
		return nil
	}
	var input map[string]json.RawMessage
	_ = json.Unmarshal(t.RawInput, &input)
	m := &mcpInput{Arguments: input["Arguments"]}
	t.mcp = m
	_ = json.Unmarshal(input["ServerName"], &m.Server)
	_ = json.Unmarshal(input["ToolName"], &m.Tool)
	if m.Server == "theora" && slices.ContainsFunc(c.turn.Tools, func(spec codex.ToolSpec) bool { return spec.Name == m.Tool }) {
		t.HostTool = m.Tool
	}
	return nil
}

// The MCP request carries no ACP call id. Match one invocation, preferring the same arguments when a tool runs twice.
func (c *client) reached(name, args string) {
	var match string
	input := canonical([]byte(args))
	for id, call := range c.pending {
		t := call.judged()
		if t.HostTool != name || t.refused || t.reached {
			continue
		}
		if canonical(t.mcp.Arguments) == input {
			match = id
			break
		}
		if len(t.mcp.Arguments) == 0 {
			match = id
		}
	}
	if match != "" {
		t := c.pending[match]
		t.reached = true
		c.pending[match] = t
	}
}

func canonical(raw []byte) string {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value any
	if d.Decode(&value) != nil {
		return ""
	}
	b, _ := json.Marshal(value)
	return string(b)
}

func (t ToolCall) judged() ToolCall {
	if a := t.asked; a != nil {
		t.Kind, t.RawInput, t.Name, t.HostTool, t.mcp = a.Kind, a.RawInput, a.Name, a.HostTool, a.mcp
	}
	return t
}

// Use the same MCP target fields as the other drivers without modifying the permission snapshot.
func (t ToolCall) display() ToolCall {
	if m := t.mcp; m != nil {
		t.Kind = "mcp"
		t.RawInput, _ = json.Marshal(object{"server": m.Server, "tool": m.Tool, "arguments": m.Arguments})
	}
	return t
}

func (c *client) observe(t ToolCall, out string) error {
	return c.publish(func() error { return c.turn.Observe(t.display(), out) })
}

// A running host call owns the activity (and possibly its live terminal). Restore the native set when it returns.
func (c *client) running() {
	if c.invoking || c.turn.Running == nil {
		return
	}
	var calls []ToolCall
	for _, call := range c.pending {
		t := call.judged()
		if t.refused || t.HostTool != "" || t.Started.IsZero() || t.asked == nil && t.Status == "pending" {
			continue
		}
		calls = append(calls, t.display())
	}
	slices.SortFunc(calls, func(a, b ToolCall) int {
		if n := b.Started.Compare(a.Started); n != 0 {
			return n
		}
		return strings.Compare(a.ToolCallID, b.ToolCallID)
	})
	c.turn.Running(calls)
}
