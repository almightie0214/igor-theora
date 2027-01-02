package agentcli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
)

type ToolCall struct {
	ToolCallID, Title, Kind, Status string
	Name, Refusal                   string `json:"-"`
	// mcp is the structured agy envelope, never inferred from arguments alone.
	mcp     *mcpInput
	reached bool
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
	// asked is the call as the CLI last asked permission for it: what was judged, whatever the CLI says of it later.
	asked *ToolCall
	// refused says that the call asked for was not let run, which the conversation has already.
	refused bool
	// remote says that the command runs in another environment of Codex, which no permission covers.
	remote bool
}

// give adds to the arguments of the call. A CLI tells them in parts: as it announces the call, asks permission and tells its
// end. A part adds to the ones before or corrects them, and takes none away. Arguments that are no object cannot be put
// together with others: they stay, and as nothing can tell what would run, no permission covers them.
func (t *ToolCall) give(args json.RawMessage) {
	if len(args) == 0 || string(args) == "null" {
		return
	}
	known, more := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	if len(t.RawInput) > 0 && json.Unmarshal(t.RawInput, &known) != nil {
		return
	}
	if json.Unmarshal(args, &more) != nil {
		t.RawInput = args
		return
	}
	for name, value := range more {
		if string(value) != "null" {
			known[name] = value
		}
	}
	t.RawInput, _ = json.Marshal(known) // it was JSON before, and has one form now
}

// told is the call with what one more ACP message says of it, which may be only a part.
func (c *client) told(t ToolCall, data json.RawMessage) (ToolCall, error) {
	next := t
	// Unmarshal writes into the memory of what it finds, which t still names.
	next.RawInput, next.RawOutput, next.Locations, next.Content = nil, nil, nil, nil
	if err := json.Unmarshal(data, &next); err != nil {
		return t, err
	}
	args := next.RawInput
	next.RawInput = t.RawInput
	next.give(args)
	if c.agy {
		if err := c.identify(&next, data); err != nil {
			return t, err
		}
	}
	if next.RawOutput == nil {
		next.RawOutput = t.RawOutput
	}
	if next.Locations == nil {
		next.Locations = t.Locations
	}
	if next.Content == nil {
		next.Content = t.Content
	}
	return next, nil
}

type params struct {
	SessionID       string
	ToolCall        json.RawMessage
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
		return c.permissionRequest(active, msg.ID, p)
	case "_x.ai/hooks", "_x.ai/hooks/pre_tool_use":
		result, err := c.hook(active && !c.agy, msg, p)
		if err != nil {
			return err
		}
		reply["result"] = result
	default:
		reply["error"] = object{"code": -32601, "message": lang.Say("지원하지 않는 요청")}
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

// asking is the call an ACP permission request is about. The request may carry only a patch to the announced call.
func (c *client) asking(patch json.RawMessage) (ToolCall, bool) {
	var key struct{ ToolCallID string }
	if json.Unmarshal(patch, &key) != nil {
		return ToolCall{}, false
	}
	call, err := c.told(c.pending[key.ToolCallID], patch)
	call.Change = call.edited(c.ctx)
	return call, err == nil
}

func (c *client) hook(active bool, msg packet, p params) (object, error) {
	tool, known := c.asking(p.ToolCall)
	if active = active && (known || len(p.ToolCall) == 0); tool.Kind == "" {
		tool.Kind, tool.RawInput = strings.ToLower(p.ToolName), p.ToolInput
	}
	allow, err := c.ask(active && (p.Event == "pre_tool_use" || msg.Method == "_x.ai/hooks/pre_tool_use"), tool)
	if err != nil {
		return nil, err
	}
	result := object{}
	if !allow {
		result["decision"] = "deny"
	}
	return result, nil
}

func (c *client) permissionRequest(active bool, id json.RawMessage, p params) error {
	call, known := c.asking(p.ToolCall)
	if active && known && c.agyHost != nil && call.HostTool == "" {
		c.queuePermission(id, p, call)
		return nil
	}
	allow, err := c.ask(active && known, call)
	if err != nil {
		return err
	}
	return c.send(object{"id": id, "result": p.permissionOutcome(allow)})
}

func (t ToolCall) replacesPrevious() bool {
	before := t.asked
	return before != nil && (t.refused || before.Name != t.Name || before.Kind != t.Kind || !bytes.Equal(before.RawInput, t.RawInput))
}

// ask asks permission for a call of the CLI's own tool. One that is not let run ends there. So does one let run when the CLI
// asks for something else under its id: what was judged and what ran are the same in every line of the conversation.
func (c *client) ask(active bool, t ToolCall) (bool, error) {
	if !active || t.ToolCallID == "" {
		return c.permit(active, t)
	}
	if t.replacesPrevious() {
		if err := c.lost(c.pending[t.ToolCallID]); err != nil {
			return false, err
		}
		if !t.Started.IsZero() {
			t.Started = time.Now().UTC()
		}
	}
	t.asked, t.refused, t.reached = nil, false, false
	asked := t
	t.asked = &asked
	c.pending[t.ToolCallID] = t
	why, err := c.decision(active, t)
	if err != nil {
		return false, err
	}
	if why == "" {
		if t.Kind != "other" && t.Kind != "mcp" || t.mcp != nil {
			c.announced(t)
		}
		return true, nil
	}
	t.refused = true
	c.pending[t.ToolCallID] = t
	c.running()
	asked.Status, asked.Refusal = "failed", why
	return false, c.observe(asked, "error: "+strings.TrimPrefix(why, "error: "))
}

// announced keeps a call the CLI told of until it tells its end.
func (c *client) announced(t ToolCall) {
	if t.Started.IsZero() {
		t.Started = time.Now().UTC()
	}
	c.pending[t.ToolCallID] = t
	c.running()
}

// ended records how a call came out. A refused call is in the conversation already, unless the CLI ran it all the same.
func (c *client) ended(t ToolCall, out string) error {
	delete(c.pending, t.ToolCallID)
	c.running()
	if t.refused && t.Status != "completed" {
		return nil
	}
	t = t.judged()
	if !t.reached && t.HostTool != waitTool && (t.HostTool == "" || t.Status != "completed") {
		if err := c.observe(t, out); err != nil {
			return err
		}
	}
	return c.leaveForWords()
}

// listen follows the words that come while the agent works.
func (c *client) listen() (stop func()) {
	over := make(chan struct{})
	go func() {
		for {
			select {
			case <-over:
				return
			case <-c.turn.Words:
				c.callbacks.Lock()
				_ = c.leaveForWords() // The log that failed ends the session at its next record.
				c.callbacks.Unlock()
			}
		}
	}()
	return func() { close(over) }
}

// leaveForWords ends the turn when words wait and no tool runs that would be cut. The caller holds the callbacks.
func (c *client) leaveForWords() error {
	if !c.active || c.invoking || c.turn.WordsWait == nil || !c.turn.WordsWait() {
		return nil
	}
	for _, call := range c.pending {
		if !call.refused {
			return nil
		}
	}
	if err := c.flush(); err != nil {
		return err
	}
	c.turn.Leave()
	return nil
}

// lost records a call whose end the CLI does not tell. Theora's own tools, which a CLI may ask for without announcing them,
// are recorded where they run.
func (c *client) lost(t ToolCall) error {
	if t.Started.IsZero() && t.mcp == nil && (t.Kind == "other" || t.Kind == "mcp") {
		delete(c.pending, t.ToolCallID)
		return nil
	}
	return c.ended(t, lang.Say("결과 확인 불가"))
}

func (c *client) permit(active bool, t ToolCall) (bool, error) {
	why, err := c.decision(active, t)
	return why == "" && err == nil, err
}

func (c *client) decision(active bool, t ToolCall) (string, error) {
	if !active || c.turn.Permit == nil {
		return lang.Say("허용되지 않아 실행하지 않음"), nil
	}
	// A card asks about a tool call; the words that lead to it come first.
	if err := c.toolBegins(); err != nil {
		return "", err
	}
	c.busy.Store(true)
	defer c.busy.Store(c.invoking)
	ctx := c.alive
	if c.agyHost != nil && t.HostTool == "" {
		ctx = c.agyHost.life
		defer c.release()()
	}
	why, err := c.turn.Permit(ctx, t.display())
	if c.alive.Err() != nil && c.ctx.Err() == nil {
		return "", io.EOF
	}
	return why, err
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
	return c.publish(func() error { return c.turn.Said(text) })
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
	call, err := c.told(c.pending[key.ToolCallID], data)
	if err != nil {
		return nil
	}
	switch call.Status {
	case "completed", "failed", "cancelled", "canceled":
	default:
		c.announced(call)
		return nil
	}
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
	if call.Status != "completed" {
		call.Status = "failed"
		out = "error: " + out
	}
	return c.ended(call, out)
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

// unfinished records the calls whose end the CLI did not tell before the turn's.
func (c *client) unfinished(err error) error {
	for _, call := range c.pending {
		err = errors.Join(err, c.lost(call))
	}
	return err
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
