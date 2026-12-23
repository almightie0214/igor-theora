package agentcli

import (
	"cmp"
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/linediff"
)

type ToolCall struct {
	ToolCallID, Title, Kind, Status string
	// Only a driver handling a Theora MCP approval can set this, not an ACP title.
	HostTool string `json:"-"`
	// Started is when the driver first heard of the call, and Change what its edit does to its files.
	Started             time.Time        `json:"-"`
	Change              *linediff.Change `json:"-"`
	RawInput, RawOutput json.RawMessage
	Locations           []struct{ Path string }
	Content             []struct {
		Type, Path, OldText, NewText string
		Content                      struct{ Text string }
	}
}

type params struct {
	SessionID       string
	ToolCall        ToolCall
	Options         []struct{ OptionID, Kind string }
	Update          json.RawMessage
	Event, ToolName string
	ToolInput       json.RawMessage
}

func (c *client) incoming(msg packet) error {
	var p params
	ok := json.Unmarshal(msg.Params, &p) == nil
	c.callbacks.Lock()
	defer c.callbacks.Unlock()
	sid := c.session.Load()
	active := ok && c.active && sid != nil && p.SessionID == *sid && c.ctx.Err() == nil
	if len(msg.ID) == 0 {
		// Session/load replays old updates; the local transcript already has them.
		if active && msg.Method == "session/update" {
			return c.update(p.Update)
		}
		return nil
	}
	reply := object{"id": msg.ID}
	switch msg.Method {
	case "session/request_permission":
		// ACP permissions may carry only a patch to the announced tool call.
		call := c.pending[p.ToolCall.ToolCallID]
		patch := struct{ ToolCall ToolCall }{call}
		if json.Unmarshal(msg.Params, &patch) != nil {
			active = false
		}
		patch.ToolCall.Change = patch.ToolCall.edited(c.ctx)
		allow, err := c.permit(active, patch.ToolCall)
		if err != nil {
			return err
		}
		reply["result"] = p.permissionOutcome(allow)
	case "_x.ai/hooks", "_x.ai/hooks/pre_tool_use":
		result, err := c.hook(active, msg, p)
		if err != nil {
			return err
		}
		reply["result"] = result
	default:
		reply["error"] = object{"code": -32601, "message": "지원하지 않는 요청"}
	}
	return c.send(reply)
}

func (p params) permissionOutcome(allow bool) object {
	outcome := object{"outcome": "cancelled"}
	for _, o := range p.Options {
		if allow && o.Kind == "allow_once" || !allow && o.Kind == "reject_once" {
			outcome = object{"outcome": "selected", "optionId": o.OptionID}
			break
		}
	}
	return object{"outcome": outcome}
}

func (c *client) hook(active bool, msg packet, p params) (object, error) {
	tool := p.ToolCall
	if tool.Kind == "" {
		tool.Kind = strings.ToLower(p.ToolName)
		tool.RawInput = p.ToolInput
	}
	allow, err := c.permit(active && (p.Event == "pre_tool_use" || msg.Method == "_x.ai/hooks/pre_tool_use"), tool)
	if err != nil {
		return nil, err
	}
	result := object{}
	if !allow {
		result["decision"] = "deny"
	}
	return result, nil
}
func (c *client) permit(active bool, t ToolCall) (bool, error) {
	if !active || c.turn.Permit == nil {
		return false, nil
	}
	// A card asks about a tool call; the words that lead to it come first.
	if err := c.flush(); err != nil {
		return false, err
	}
	c.busy.Store(true)
	defer c.busy.Store(false)
	return c.turn.Permit(t)
}
func (c *client) update(data json.RawMessage) error {
	var u struct {
		SessionUpdate string
		// Message chunks carry one content block; tool updates carry an array.
		Content, Usage json.RawMessage
	}
	if json.Unmarshal(data, &u) != nil {
		return nil
	}
	switch u.SessionUpdate {
	case "agent_message_chunk", "agent_thought_chunk":
		var block struct{ Type, Text string }
		if json.Unmarshal(u.Content, &block) != nil || block.Type != "text" || block.Text == "" {
			return nil
		}
		if u.SessionUpdate == "agent_thought_chunk" {
			c.thinking.Add(c.turn.Request.Stream, block.Text)
		} else {
			c.say(block.Text)
		}
	case "usage_update":
		c.usage(data)
		c.usage(u.Usage)
	case "tool_call", "tool_call_update":
		return c.toolUpdate(data)
	}
	return nil
}

// say adds the agent's words to the turn's text and its live stream. Several messages the agent writes
// between two tool calls each start their own paragraph instead of running into the last.
func (c *client) say(text string) {
	c.thinking.End(c.turn.Request.Stream)
	if c.resp.Timing.FirstOutput.IsZero() {
		c.resp.Timing.FirstOutput = time.Now().UTC()
	}
	if c.split && c.text.Len() > 0 {
		c.text.WriteString("\n\n")
	}
	c.text.WriteString(text)
	if stream := c.turn.Request.Stream; stream != nil {
		stream(codex.StreamEvent{Text: text, Part: c.split})
	}
	c.split = false
}

// toolBegins notes a tool call of the agent starting.
func (c *client) toolBegins() error {
	c.thinking.End(c.turn.Request.Stream)
	if c.resp.Timing.FirstTool.IsZero() {
		c.resp.Timing.FirstTool = time.Now().UTC()
	}
	return c.flush()
}

// flush hands over the words written since the last tool call when a tool call begins, so they
// keep their place before it instead of waiting for the end of the turn.
func (c *client) flush() error {
	if c.text.Len() == 0 {
		return nil
	}
	text := c.text.String()
	c.text.Reset()
	c.said = text
	return c.turn.Said(text)
}

// closing is the turn's last message: the words after its last tool call. own is the agent's
// copy of its last message, used when those words did not stream and were not handed over already.
func (c *client) closing(own string) []codex.Item {
	c.thinking.End(c.turn.Request.Stream)
	text := c.text.String()
	if text == "" && !strings.HasSuffix(c.said, own) {
		text = own
	}
	if text == "" {
		return nil
	}
	return []codex.Item{{Kind: "message", Role: "assistant", Text: text}}
}

func (c *client) toolUpdate(data json.RawMessage) error {
	if err := c.toolBegins(); err != nil {
		return err
	}
	// ACP chunks carry no message id; a tool call between them ends the message before it.
	c.split = true
	var key struct{ ToolCallID string }
	if json.Unmarshal(data, &key) != nil || key.ToolCallID == "" {
		return nil
	}
	call := c.pending[key.ToolCallID]
	if json.Unmarshal(data, &call) != nil {
		return nil
	}
	if call.Status != "completed" && call.Status != "failed" {
		if call.Started.IsZero() {
			call.Started = time.Now().UTC()
		}
		c.pending[call.ToolCallID] = call
		return nil
	}
	delete(c.pending, call.ToolCallID)
	call.Change = call.edited(c.ctx)
	out := string(call.RawOutput)
	if out == "" {
		for _, part := range call.Content {
			out += part.Content.Text
			if part.Type == "diff" {
				out += "\n" + part.Path + "\n-" + part.OldText + "\n+" + part.NewText
			}
		}
	}
	out = cmp.Or(out, call.Status)
	if call.Status == "failed" {
		out = "error: " + out
	}
	return c.turn.Observe(call, out)
}

var hunkRange = regexp.MustCompile(`(?m)^@@ .*$`)

// edited compares the texts an ACP agent says it replaced. They can be parts of a file, so the lines have no numbers.
func (t ToolCall) edited(ctx context.Context) *linediff.Change {
	var all linediff.Change
	for _, part := range t.Content {
		if part.Type != "diff" {
			continue
		}
		change, err := linediff.Diff(ctx, []byte(part.OldText), []byte(part.NewText), true)
		if err != nil {
			return nil
		}
		change.Patch = hunkRange.ReplaceAllString(change.Patch, "@@")
		all.Join(change)
	}
	if all.Patch == "" {
		return nil
	}
	return &all
}

// ACP's used/size are window occupancy, not a per-turn token receipt.
func (c *client) usage(data json.RawMessage) {
	var u struct{ InputTokens, OutputTokens, CachedReadTokens, CachedWriteTokens, CachedInputTokens, ThoughtTokens *int }
	if json.Unmarshal(data, &u) != nil {
		return
	}
	v := &c.resp.Usage
	set := func(n *int, value *int, known *bool) {
		if n != nil && *n >= 0 {
			*value = *n
			*known = true
		}
	}
	set(u.InputTokens, &v.Input, &v.Known.Input)
	set(u.OutputTokens, &v.Output, &v.Known.Output)
	set(cmp.Or(u.CachedReadTokens, u.CachedInputTokens), &v.CachedInput, &v.Known.CachedInput)
	set(u.CachedWriteTokens, &v.CacheWrite, &v.Known.CacheWrite)
	if u.ThoughtTokens != nil {
		c.resp.ReasoningTokens = u.ThoughtTokens
	}
}
