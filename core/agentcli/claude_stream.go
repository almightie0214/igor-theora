package agentcli

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

type claudeStream struct {
	*client
	partial bool
	problem error
	usage   claude.MessageUsage
}
type claudeBlock struct {
	Type, Text, Thinking string
}
type claudeMessage struct {
	Content []claudeBlock
	Usage   claude.MessageUsage
}
type claudePacket struct {
	Type, Subtype, Result string
	IsError               bool `json:"is_error"`
	Error                 json.RawMessage
	Errors                []string
	SessionID             string `json:"session_id"`
	RequestID             string `json:"request_id"`
	Request               struct {
		Subtype   string
		ToolName  string `json:"tool_name"`
		ToolUseID string `json:"tool_use_id"`
		Input     json.RawMessage
	}
	Message, Event json.RawMessage
	Usage          claude.MessageUsage
	RateLimitInfo  struct {
		claudeWindow
		RateLimitType string
		// Every subscription window's use, sent beside the one window the event is about.
		UnifiedWindows map[string]claudeWindow
	} `json:"rate_limit_info"`
}

// claudeWindow is one subscription window; Utilization is absent while the window is far from its limit
// in the event's own window, so the use comes from unifiedWindows.
type claudeWindow struct {
	Status      string
	ResetsAt    any
	Utilization *float64
}

func (s *claudeStream) read() error {
	// Retain a receipt even if the process exits before the final result.
	defer func() { s.resp.Usage = s.usage.Normalized() }()
	for s.reader.Scan() {
		var p claudePacket
		if err := json.Unmarshal(s.reader.Bytes(), &p); err != nil {
			return lang.Errorf("Claude Code 응답 형식 오류: %w", err)
		}
		s.callbacks.Lock()
		err := s.handle(p)
		s.callbacks.Unlock()
		if err != nil || p.Type == "result" {
			return err
		}
	}
	if err := s.reader.Err(); err != nil {
		return err
	}
	if s.problem != nil {
		return s.problem
	}
	return io.EOF
}

func (s *claudeStream) handle(p claudePacket) error {
	switch p.Type {
	case "control_request":
		return s.permission(p)
	case "rate_limit_event", "rate_limit_info":
		s.rate(p)
	case "stream_event":
		var event struct {
			Type    string
			Delta   claudeBlock
			Block   claudeBlock `json:"content_block"`
			Message claudeMessage
			Usage   claude.MessageUsage
		}
		if err := json.Unmarshal(p.Event, &event); err != nil {
			return lang.Errorf("Claude Code 스트리밍 응답 형식 오류: %w", err)
		}
		switch event.Type {
		case "message_start":
			s.usage = event.Message.Usage
			s.partial = false
		case "message_delta":
			s.usage.Merge(event.Usage)
		case "content_block_start":
			return s.block(event.Block, true)
		case "content_block_delta":
			return s.block(event.Delta, true)
		case "content_block_stop":
			s.thinking.End(s.turn.Request.Stream)
		}
	case "assistant":
		return s.assistant(p)
	case "error":
		return s.failure(string(p.Error))
	case "result":
		return s.result(p)
	}
	return nil
}

func (s *claudeStream) assistant(p claudePacket) error {
	var msg claudeMessage
	if err := json.Unmarshal(p.Message, &msg); err != nil {
		return lang.Errorf("Claude Code 응답 형식 오류: %w", err)
	}
	s.usage.Merge(msg.Usage)
	if len(p.Error) > 0 && string(p.Error) != "null" {
		s.problem = s.failure(string(p.Error))
		for _, b := range msg.Content {
			// Claude Code goes on without an attachment the API would not take. End there: the record has to tell of it.
			if strings.Contains(b.Text, "in the conversation could not be processed") {
				return &codex.ErrRequestRejected{Status: http.StatusBadRequest, Body: b.Text}
			}
		}
	}
	for _, b := range msg.Content {
		if err := s.block(b, false); err != nil {
			return err
		}
	}
	s.partial = false
	return nil
}

func (s *claudeStream) result(p claudePacket) error {
	s.usage.Merge(p.Usage)
	if p.IsError || p.Subtype != "success" || s.problem != nil {
		return s.failure(strings.Join([]string{p.Subtype, p.Result, string(p.Error), strings.Join(p.Errors, " ")}, " "))
	}
	s.resp.Status = "completed"
	s.resp.ExternalSession = p.SessionID
	// The result repeats only the last message; the words before each tool call went ahead of it.
	s.resp.Items = s.closing(p.Result)
	return nil
}

func (s *claudeStream) block(b claudeBlock, partial bool) error {
	switch b.Type {
	case "thinking", "redacted_thinking", "thinking_delta":
		if partial { // The whole block follows its parts.
			s.thinking.Add(s.turn.Request.Stream, b.Thinking)
		}
	case "text_delta", "text":
		if !partial && s.partial {
			return nil
		}
		// A text block opens a message's words: one block per stretch between tool calls.
		if b.Type == "text" {
			s.split = true
		}
		if b.Text == "" {
			return nil
		}
		s.partial = partial
		s.say(b.Text)
	case "tool_use":
		// The authenticated MCP invocation records both arguments and result. Never
		// replay a tool from an assistant echo or from a partial JSON delta.
		return s.toolBegins()
	}
	return nil
}

func (s *claudeStream) permission(p claudePacket) error {
	req := p.Request
	name, host := strings.CutPrefix(req.ToolName, "mcp__theora__")
	active := s.active && s.ctx.Err() == nil && req.Subtype == "can_use_tool" && host
	call := ToolCall{Kind: "mcp", ToolCallID: req.ToolUseID, HostTool: name, RawInput: req.Input}
	allow, err := s.permit(active, call)
	if err != nil {
		return err
	}
	// Only Theora's server can execute a tool, after checking the actual call.
	decision := object{"behavior": "deny", "message": lang.Say("이 역할에서 허용되지 않은 도구입니다")}
	if allow {
		s.pending[p.RequestID] = call
		decision = object{"behavior": "allow", "updatedInput": req.Input}
	}
	return s.writer.Encode(object{"type": "control_response", "response": object{"subtype": "success", "request_id": p.RequestID, "response": decision}})
}

// HTTP MCP does not carry the stdio request ID. Match each call to one
// approved tool and input under the shared callback lock, even for parallel calls.
func (s *claudeStream) invoke(ctx context.Context, name, args string) (ToolResult, error) {
	for id, call := range s.pending {
		if call.HostTool == name && string(call.RawInput) == args {
			delete(s.pending, id)
			return s.turn.Invoke(ctx, name, args)
		}
	}
	return ToolResult{Failed: true, Text: "error: " + lang.Say("승인되지 않은 도구 요청입니다")}, nil
}

func (s *claudeStream) rate(p claudePacket) {
	info := p.RateLimitInfo
	if info.Status == "rejected" {
		s.problem = &codex.ErrQuotaReached{Body: lang.Say("Claude Code 구독 한도 소진")}
	}
	var q codex.Quota
	for _, kind := range slices.Sorted(maps.Keys(info.UnifiedWindows)) {
		if w, ok := info.UnifiedWindows[kind].window(kind); ok {
			q.Windows = append(q.Windows, w)
		}
	}
	// The event's own window goes last: a rejection there outweighs the use listed beside it.
	if w, ok := info.window(info.RateLimitType); ok {
		q.Windows = append(q.Windows, w)
	}
	if len(q.Windows) > 0 {
		s.resp.Quota = codex.MergeQuota(s.resp.Quota, q)
	}
}

func (w claudeWindow) window(kind string) (codex.QuotaWindow, bool) {
	label := map[string]string{"five_hour": "5시간", "seven_day": "7일", "seven_day_opus": "7일 · Opus", "seven_day_sonnet": "7일 · Sonnet"}[kind]
	q := codex.QuotaWindow{Label: cmp.Or(label, kind, "구독"), ResetsAt: resetTime(w.ResetsAt)}
	switch {
	case w.Status == "rejected":
		q.UsedPercent = 100
	case w.Utilization != nil:
		q.UsedPercent = *w.Utilization * 100
	default:
		return q, false
	}
	return q, true
}

func (s *claudeStream) failure(msg string) error {
	lower := strings.ToLower(msg)
	status := failureStatus(0, lower)
	switch {
	case strings.Contains(lower, "prompt is too long"):
		return fmt.Errorf("%w: %s", codex.ErrContextOverflow, msg)
	case strings.Contains(lower, "request too large"):
		return &codex.ErrRequestRejected{Status: http.StatusRequestEntityTooLarge, Body: msg}
	case strings.Contains(lower, "authentication_failed"), strings.Contains(lower, "authentication_error"), strings.Contains(lower, "not logged in"), strings.Contains(lower, "unauthorized"), strings.Contains(lower, "invalid api key"), status == 401:
		return &codex.ErrProviderRejected{Status: 401, Body: lang.Say("Claude Code 로그인이 필요합니다")}
	case strings.Contains(lower, "rate_limit"), strings.Contains(lower, "rate limit"), status == 429, strings.Contains(lower, "too many requests"), strings.Contains(lower, "quota"), strings.Contains(lower, "hit your limit"), strings.Contains(lower, "usage limit"):
		return &codex.ErrQuotaReached{Body: lang.Say("Claude Code 구독 한도 소진")}
	case strings.Contains(lower, "model_not_found"), strings.Contains(lower, "model not found"):
		return &codex.ErrModelUnsupported{Body: lang.Say("Claude Code 모델을 사용할 수 없습니다")}
	case s.problem != nil:
		return s.problem
	}
	return lang.Errorf("Claude Code에서 요청을 처리하지 못했습니다: %s", msg)
}
