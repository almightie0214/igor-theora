package agentcli

import (
	"cmp"
	"encoding/base64"
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

type codexStream struct {
	*client
	thread, turnID, final string
	// The agent message the last words belonged to.
	message       string
	resumed, done bool
	problem       error
	prior         *tokenCounts
	calls         map[string]bool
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
	CallID, Tool, Namespace         string
	Arguments                       json.RawMessage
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
		case "turn/started", "turn/completed", "error", "item/agentMessage/delta", "item/reasoning/summaryTextDelta", "item/reasoning/summaryPartAdded", "item/started", "item/completed", "thread/tokenUsage/updated":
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
		return s.respond(msg, p, active && s.turnID != "" && p.TurnID == s.turnID)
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

type codexItem struct{ Type, Text, Phase string }

func (s *codexStream) item(item codexItem, completed bool) error {
	switch item.Type {
	case "reasoning":
		s.reasoning(completed)
	case "agentMessage":
		if completed && item.Phase != "commentary" {
			s.final = item.Text
		}
	case "commandExecution", "fileChange", "mcpToolCall":
		return lang.Errorf("지원하지 않는 Codex 요청")
	}
	return nil
}

func (s *codexStream) registered(p codexEvent, active bool) string {
	if !active || p.CallID == "" || s.calls[p.CallID] || p.Namespace != "" || len(p.Arguments) == 0 || p.Arguments[0] != '{' {
		return ""
	}
	for _, t := range s.turn.Tools {
		if dynamicName(t.Name) == p.Tool {
			return t.Name
		}
	}
	return ""
}

// Only a request for a registered standalone function can dispatch a tool.
// Item notifications are not requests. Never approve native or persistent grants.
func (s *codexStream) respond(msg packet, p codexEvent, active bool) error {
	reply := object{"id": msg.ID}
	switch msg.Method {
	case "item/tool/call":
		out := ToolResult{Failed: true, Text: lang.Say("허용되지 않아 실행하지 않음")}
		if name := s.registered(p, active); name != "" {
			s.calls[p.CallID] = true
			var err error
			out, err = s.invokeTool(s.alive, s.turn.Invoke, name, string(p.Arguments))
			if err != nil {
				return err
			}
		}
		content := []object{{"type": "inputText", "text": out.Text}}
		for _, img := range out.Images {
			content = append(content, object{"type": "inputImage", "imageUrl": "data:" + img.Mime + ";base64," + base64.StdEncoding.EncodeToString(img.Data)})
		}
		reply["result"] = object{"success": !out.Failed, "contentItems": content}
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		reply["result"] = object{"decision": "decline"}
	case "item/permissions/requestApproval":
		reply["result"] = object{"permissions": object{}, "scope": "turn"}
	case "mcpServer/elicitation/request":
		reply["result"] = object{"action": "decline", "content": nil, "_meta": nil}
	default:
		reply["error"] = object{"code": -32601, "message": lang.Say("지원하지 않는 Codex 요청")}
	}
	return s.send(reply)
}
