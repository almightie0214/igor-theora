package agentcli

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
)

type codexStream struct {
	*client
	thread, turnID, final string
	// The agent message the last words belonged to.
	message       string
	resumed, done bool
	problem       error
	prior         *tokenCounts
	hostCalls     map[string]string
}

type codexTurn struct {
	ID, Status string
	Error      *turnError
	TokenUsage json.RawMessage
}

type turnError struct {
	Message        string
	CodexErrorInfo json.RawMessage
}

func (e turnError) classify() error {
	if string(e.CodexErrorInfo) == `"contextWindowExceeded"` {
		return codex.ErrContextOverflow
	}
	f := failure{Message: cmp.Or(e.Message, string(e.CodexErrorInfo)), Data: e.CodexErrorInfo}
	if f.Message == "" {
		return &failure{Message: lang.Say("Codex 요청 실패")}
	}
	// HTTP, stream and retry errors all carry the upstream status inside
	// their single tagged variant. Other Codex errors are string enums.
	var variants map[string]struct{ HTTPStatusCode int }
	if json.Unmarshal(e.CodexErrorInfo, &variants) == nil && len(variants) == 1 {
		for _, v := range variants {
			f.Code = v.HTTPStatusCode
		}
	}
	return f.classify()
}

func (s *codexStream) run(tier any) (codex.Response, error) {
	input, err := s.turn.codexInput(s.resumed)
	if err != nil {
		return s.resp, err
	}
	params := object{"threadId": s.thread, "model": s.turn.Request.Model, "serviceTier": tier, "input": input}
	if effort := s.turn.Request.Effort; effort != "" {
		params["effort"] = effort
	}
	var result struct{ Turn codexTurn }
	s.callbacks.Lock()
	s.active = true
	s.callbacks.Unlock()
	defer s.listen()()
	err = s.call("turn/start", params, &result)
	if err == nil {
		err = s.start(result.Turn.ID)
	}
	for err == nil && !s.done {
		_, err = s.next()
	}
	s.callbacks.Lock()
	defer s.callbacks.Unlock()
	s.active = false
	if err = s.unfinished(err); err != nil {
		s.resp.Status = "failed"
		return s.resp, err
	}
	s.resp.Status = "completed"
	s.resp.ExternalSession = s.thread
	s.resp.Items = s.closing(s.final)
	return s.resp, nil
}

func (s *codexStream) start(id string) error {
	if id == "" || s.turnID != "" && id != s.turnID {
		return lang.Errorf("잘못된 Codex 턴 ID")
	}
	s.turnID = id
	s.interrupt.Store(&object{"id": "interrupt", "method": "turn/interrupt", "params": object{"threadId": s.thread, "turnId": id}})
	return nil
}

type codexEvent struct {
	ThreadID, TurnID, ItemID, Delta string
	Turn                            codexTurn
	Item                            codexItem
	Changes                         []codexChange
	Error                           *turnError
	WillRetry                       bool
	SummaryIndex                    int
	TokenUsage                      json.RawMessage
}

func (s *codexStream) handle(msg packet) error {
	// Unrelated notifications can have fields of entirely different types.
	if len(msg.ID) == 0 {
		switch msg.Method {
		case "account/rateLimits/updated":
			return s.rateUpdate(msg.Params)
		case "turn/started", "turn/completed", "error", "item/agentMessage/delta", "item/reasoning/summaryTextDelta", "item/reasoning/summaryPartAdded", "item/started", "item/completed", "item/fileChange/patchUpdated", "thread/tokenUsage/updated":
		default:
			return nil
		}
	}
	return s.event(msg)
}

func (s *codexStream) event(msg packet) error {
	var p codexEvent
	if err := json.Unmarshal(msg.Params, &p); err != nil {
		return lang.Errorf("잘못된 Codex 사건 %s: %w", msg.Method, err)
	}
	active := s.active && !s.done && s.ctx.Err() == nil && p.ThreadID == s.thread && s.thread != ""
	if len(msg.ID) != 0 {
		return s.approve(msg, p.ItemID, active && s.turnID != "" && p.TurnID == s.turnID)
	}
	if !active {
		return nil
	}
	if msg.Method == "turn/started" {
		return s.start(p.Turn.ID)
	}
	if s.turnID == "" || cmp.Or(p.TurnID, p.Turn.ID) != s.turnID {
		return nil
	}
	return s.updateTurn(msg.Method, p)
}

func (s *codexStream) rateUpdate(raw json.RawMessage) error {
	var limits codexLimits
	if err := json.Unmarshal(raw, &limits); err != nil {
		return err
	}
	if q, err := limits.quota(); err == nil {
		s.resp.Quota = codex.MergeQuota(s.resp.Quota, q)
	}
	return nil
}

func (s *codexStream) updateTurn(method string, p codexEvent) error {
	switch method {
	case "item/agentMessage/delta":
		if p.ItemID != s.message {
			s.split, s.message = true, p.ItemID
		}
		s.say(p.Delta)
	case "item/reasoning/summaryTextDelta", "item/reasoning/summaryPartAdded":
		s.summary(p, method == "item/reasoning/summaryPartAdded")
	case "item/started", "item/completed":
		return s.item(p.Item, method == "item/completed")
	case "item/fileChange/patchUpdated":
		return s.item(codexItem{ID: p.ItemID, Type: "fileChange", Changes: p.Changes}, false)
	case "thread/tokenUsage/updated":
		s.tokens(p.TokenUsage)
	case "error":
		if p.Error != nil && !p.WillRetry {
			s.problem = p.Error.classify()
		}
	case "turn/completed":
		return s.turnEnded(p)
	}
	return nil
}

func (s *codexStream) turnEnded(p codexEvent) error {
	s.done = true
	s.active = false
	if len(p.Turn.TokenUsage) > 0 {
		s.tokens(p.Turn.TokenUsage)
	} else if len(p.TokenUsage) > 0 {
		s.tokens(p.TokenUsage)
	}
	if p.Turn.Error != nil {
		return p.Turn.Error.classify()
	}
	if s.problem != nil {
		return s.problem
	}
	if p.Turn.Status != "completed" {
		return lang.Errorf("Codex 턴 종료: %s", p.Turn.Status)
	}
	return nil
}

// summary adds words of a summary of the thinking, or the gap ahead of its next part.
func (s *codexStream) summary(p codexEvent, part bool) {
	if part && p.SummaryIndex > 0 {
		s.thinking.Add(s.turn.Request.Stream, "\n\n")
	} else {
		s.thinking.Add(s.turn.Request.Stream, p.Delta)
	}
}

func (s *codexStream) reasoning(completed bool) {
	if completed {
		s.thinking.End(s.turn.Request.Stream)
	} else {
		s.thinking.Add(s.turn.Request.Stream, "")
	}
}

type tokenCounts struct {
	InputTokens, OutputTokens, CachedInputTokens, CacheWriteInputTokens, ReasoningOutputTokens *int
}

// total is cumulative across resumed turns; last describes a single model
// request. Start with last on resume and add only subsequent counter deltas.
func (s *codexStream) tokens(raw json.RawMessage) {
	var report struct {
		Last, Total *tokenCounts
		tokenCounts
	}
	if json.Unmarshal(raw, &report) != nil {
		return
	}
	current := cmp.Or(report.Last, &report.tokenCounts)
	previous := tokenCounts{}
	if report.Total != nil {
		if !s.resumed || s.prior != nil {
			current = report.Total
		}
		if s.prior != nil {
			previous = *s.prior
		}
	}
	add := func(now, before *int, n *int, known *bool) {
		if now == nil || *now < 0 {
			return
		}
		if before != nil && *before <= *now {
			*n += *now - *before
		} else {
			*n = *now
		}
		*known = true
	}
	u := &s.resp.Usage
	add(current.InputTokens, previous.InputTokens, &u.Input, &u.Known.Input)
	add(current.OutputTokens, previous.OutputTokens, &u.Output, &u.Known.Output)
	add(current.CachedInputTokens, previous.CachedInputTokens, &u.CachedInput, &u.Known.CachedInput)
	add(current.CacheWriteInputTokens, previous.CacheWriteInputTokens, &u.CacheWrite, &u.Known.CacheWrite)
	if current.ReasoningOutputTokens != nil {
		var known bool
		s.resp.ReasoningTokens = cmp.Or(s.resp.ReasoningTokens, new(int))
		add(current.ReasoningOutputTokens, previous.ReasoningOutputTokens, s.resp.ReasoningTokens, &known)
	}
	s.prior = report.Total
}

type codexItem struct {
	ID, Type, Text, Phase, Status string
	AggregatedOutput              string
	Server, Tool, EnvironmentID   string
	Arguments, Result, Error      json.RawMessage
	Changes                       []codexChange
	whole                         json.RawMessage
}

func (item *codexItem) UnmarshalJSON(data []byte) error {
	type fields codexItem
	item.whole = slices.Clone(data)
	return json.Unmarshal(data, (*fields)(item))
}

type codexChange struct {
	Path, Diff string
	Kind       struct {
		Type string
		Move string `json:"move_path"`
	}
}

// codexEdit reads what a file change does: a patch for a changed file, the whole text for an added or a deleted one.
func codexEdit(ctx context.Context, changes []codexChange) *linediff.Change {
	var all linediff.Change
	for _, c := range changes {
		var one linediff.Change
		var err error
		switch c.Kind.Type {
		case "add":
			one, err = linediff.Diff(ctx, nil, []byte(c.Diff), true)
		case "delete":
			one, err = linediff.Diff(ctx, []byte(c.Diff), nil, true)
		default:
			one = linediff.Parse(strings.TrimSuffix(c.Diff, "\n") + "\n")
		}
		if err != nil {
			return nil
		}
		if len(changes) > 1 {
			one.Patch = c.Path + "\n" + one.Patch
		}
		all.Join(one)
	}
	return &all
}

func (change codexChange) moved() bool { return change.Kind.Move != "" || change.Kind.Type == "move" }

// The authenticated host records the actual call and its result. Track
// only outstanding local items here for the app-server approval handshake.
func (s *codexStream) trackHostCall(item codexItem, completed bool) {
	if completed {
		delete(s.hostCalls, item.ID)
	} else if item.ID != "" && (item.EnvironmentID == "" || item.EnvironmentID == "local") {
		s.hostCalls[item.ID] = item.Tool
	}
}

// codexFiles takes the files a patch touches and returns its text.
func (call *ToolCall) codexFiles(changes []codexChange) string {
	call.Kind = "edit"
	var diff strings.Builder
	for _, change := range changes {
		call.Locations = append(call.Locations, struct{ Path string }{change.Path})
		if change.moved() {
			call.Kind = "move"
			call.Locations = append(call.Locations, struct{ Path string }{change.Kind.Move})
		}
		fmt.Fprintln(&diff, change.Path, change.Diff)
	}
	call.RawInput, _ = json.Marshal(object{"changes": changes})
	return diff.String()
}

// aboutCommand names what Codex says of a command that is not what the command is run with: which item or request it is,
// how to show it and how it went. What Codex may say one day beyond these counts as an argument.
var aboutCommand = []string{"id", "type", "status", "source", "processId", "pluginId", "scriptPath", "commandActions", "aggregatedOutput", "exitCode", "durationMs",
	"threadId", "turnId", "itemId", "approvalId", "environmentId", "startedAtMs", "kind", "reason", "availableDecisions",
	"networkApprovalContext", "proposedExecpolicyAmendment", "proposedNetworkPolicyAmendments"}

// giveCommand adds what an item or an approval of Codex says that the command is run with.
func (t *ToolCall) giveCommand(data json.RawMessage) {
	var given map[string]json.RawMessage
	_ = json.Unmarshal(data, &given) // read before
	maps.DeleteFunc(given, func(name string, value json.RawMessage) bool {
		return string(value) == "null" || slices.Contains(aboutCommand, name)
	})
	args, _ := json.Marshal(given)
	t.give(args)
}

// elsewhere tells an environment of Codex that is not this machine.
func elsewhere(environment string) bool { return environment != "" && environment != "local" }

func (s *codexStream) item(item codexItem, completed bool) error {
	known := s.pending[item.ID]
	call := ToolCall{ToolCallID: item.ID, Status: item.Status, Started: known.Started, asked: known.asked, refused: known.refused,
		remote: known.remote || elsewhere(item.EnvironmentID)}
	var out string
	switch item.Type {
	case "reasoning":
		s.reasoning(completed)
		return nil
	case "agentMessage":
		if completed && item.Phase != "commentary" {
			s.final = item.Text
		}
		return nil
	case "commandExecution":
		call.Kind, call.RawInput = "execute", known.RawInput
		call.giveCommand(item.whole)
		out = item.AggregatedOutput
	case "fileChange":
		out = call.codexFiles(item.Changes)
		call.Change = codexEdit(s.ctx, item.Changes)
	case "mcpToolCall":
		if item.Server == "theora" {
			s.trackHostCall(item, completed)
			return nil
		}
		call.Kind = "mcp"
		call.RawInput, _ = json.Marshal(object{"server": item.Server, "tool": item.Tool, "arguments": item.Arguments})
		out = string(item.Result)
		if item.Status == "failed" {
			out = string(item.Error)
		}
	default:
		return nil
	}
	if err := s.toolBegins(); err != nil {
		return err
	}
	if !completed {
		s.announced(call)
		return nil
	}
	if call.Status == "failed" || call.Status == "declined" {
		out = "error: " + call.Status + " " + out
	}
	return s.ended(call, cmp.Or(out, call.Status))
}

func (s *codexStream) permitItem(msg packet, id string, active bool) (bool, error) {
	var p struct {
		Kind, EnvironmentID    string
		NetworkApprovalContext *object
	}
	call := s.pending[id]
	active = active && id != "" && json.Unmarshal(msg.Params, &p) == nil && !call.remote && !elsewhere(p.EnvironmentID)
	switch msg.Method {
	case "item/commandExecution/requestApproval":
		active = active && p.NetworkApprovalContext == nil && (p.Kind == "" || p.Kind == "command") && (call.Kind == "" || call.Kind == "execute")
		call.ToolCallID, call.Kind = id, "execute"
		call.giveCommand(msg.Params)
	case "item/fileChange/requestApproval":
		// Only accept this item, never a session grant under grantRoot.
		// The pending item carries the paths, including any patchUpdated event.
		active = active && call.Kind == "edit" && len(call.Locations) > 0
	}
	return s.ask(active, call)
}

// Codex does not send an item ID in an elicitation. Consume one pending
// local call of the named tool, never a persistent grant or a generic form.
func (s *codexStream) permitHost(params json.RawMessage) (bool, error) {
	var p struct {
		ServerName, EnvironmentID, Mode string
		Meta                            struct {
			Kind string `json:"codex_approval_kind"`
			Tool string `json:"tool_name"`
		} `json:"_meta"`
	}
	if json.Unmarshal(params, &p) != nil || p.ServerName != "theora" || p.Mode != "form" ||
		p.EnvironmentID != "" && p.EnvironmentID != "local" || p.Meta.Kind != "mcp_tool_call" || p.Meta.Tool == "" {
		return false, nil
	}
	for id, name := range s.hostCalls {
		if name == p.Meta.Tool {
			delete(s.hostCalls, id)
			return s.permit(true, ToolCall{ToolCallID: id, Kind: "mcp", HostTool: name})
		}
	}
	return false, nil
}

func (s *codexStream) approve(msg packet, id string, active bool) error {
	reply := object{"id": msg.ID}
	switch msg.Method {
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		allow, err := s.permitItem(msg, id, active)
		if err != nil {
			return err
		}
		decision := "decline"
		if allow {
			decision = "accept"
		}
		reply["result"] = object{"decision": decision}
	case "item/permissions/requestApproval":
		// Turn-wide grants cannot be represented by a single-action Permit.
		reply["result"] = object{"permissions": object{}, "scope": "turn"}
	case "mcpServer/elicitation/request":
		result := object{"action": "decline", "content": nil, "_meta": nil}
		if active {
			allow, err := s.permitHost(msg.Params)
			if err != nil {
				return err
			}
			if allow {
				result["action"], result["content"] = "accept", object{}
			}
		}
		reply["result"] = result
	default:
		reply["error"] = object{"code": -32601, "message": lang.Say("지원하지 않는 Codex 요청")}
	}
	return s.send(reply)
}
