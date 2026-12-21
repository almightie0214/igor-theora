package agentcli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
)

type claudeStream struct {
	*client
	partial bool
	problem error
	usage   claude.MessageUsage
}
type claudeBlock struct {
	Type, Text string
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
		Status, RateLimitType string
		ResetsAt              any
		Utilization           *float64
	} `json:"rate_limit_info"`
}

func (s *claudeStream) read() error {
	// Retain a receipt even if the process exits before the final result.
	defer func() { s.resp.Usage = s.usage.Normalized() }()
	for s.reader.Scan() {
		var p claudePacket
		if err := json.Unmarshal(s.reader.Bytes(), &p); err != nil {
			return fmt.Errorf("Claude Code 응답 형식 오류: %w", err)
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
			return fmt.Errorf("Claude Code 스트리밍 응답 형식 오류: %w", err)
		}
		switch event.Type {
		case "message_start":
			s.usage = event.Message.Usage
			s.partial = false
		case "message_delta":
			s.usage.Merge(event.Usage)
		case "content_block_start":
			s.block(event.Block, true)
		case "content_block_delta":
			s.block(event.Delta, true)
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
		return fmt.Errorf("Claude Code 응답 형식 오류: %w", err)
	}
	s.usage.Merge(msg.Usage)
	if len(p.Error) > 0 && string(p.Error) != "null" {
		s.problem = s.failure(string(p.Error))
	}
	for _, b := range msg.Content {
		s.block(b, false)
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
	if answer := cmp.Or(p.Result, s.text.String()); answer != "" {
		s.resp.Items = []codex.Item{{Kind: "message", Role: "assistant", Text: answer}}
	}
	return nil
}

func (s *claudeStream) block(b claudeBlock, partial bool) {
	switch b.Type {
	case "text_delta", "text":
		if !partial && s.partial {
			return
		}
		// A text block opens a message's words: one block per stretch between tool calls.
		if b.Type == "text" {
			s.split = true
		}
		if b.Text == "" {
			return
		}
		s.partial = partial
		s.say(b.Text)
	case "tool_use":
		// The authenticated MCP invocation records both arguments and result. Never
		// replay a tool from an assistant echo or from a partial JSON delta.
		if s.resp.Timing.FirstTool.IsZero() {
			s.resp.Timing.FirstTool = time.Now().UTC()
		}
	}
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
	decision := object{"behavior": "deny", "message": "이 역할에서 허용되지 않은 도구입니다"}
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
	return ToolResult{Text: "error: 승인되지 않은 도구 요청입니다"}, nil
}

func (s *claudeStream) rate(p claudePacket) {
	info := p.RateLimitInfo
	label := info.RateLimitType
	switch label {
	case "five_hour":
		label = "5시간"
	case "seven_day":
		label = "7일"
	case "seven_day_opus":
		label = "7일 · Opus"
	case "seven_day_sonnet":
		label = "7일 · Sonnet"
	}
	w := codex.QuotaWindow{Label: cmp.Or(label, "구독"), ResetsAt: resetTime(info.ResetsAt)}
	if info.Status == "rejected" {
		w.UsedPercent = 100
		s.problem = &codex.ErrQuotaReached{Body: "Claude Code 구독 한도 소진"}
	} else if info.Utilization != nil {
		w.UsedPercent = *info.Utilization * 100
	} else {
		return
	}
	s.resp.Quota = codex.MergeQuota(s.resp.Quota, codex.Quota{Windows: []codex.QuotaWindow{w}})
}

func (s *claudeStream) failure(msg string) error {
	lower := strings.ToLower(msg)
	status := failureStatus(0, lower)
	switch {
	case strings.Contains(lower, "authentication_failed"), strings.Contains(lower, "authentication_error"), strings.Contains(lower, "not logged in"), strings.Contains(lower, "unauthorized"), strings.Contains(lower, "invalid api key"), status == 401:
		return &codex.ErrProviderRejected{Status: 401, Body: "Claude Code 로그인이 필요합니다"}
	case strings.Contains(lower, "rate_limit"), strings.Contains(lower, "rate limit"), status == 429, strings.Contains(lower, "too many requests"), strings.Contains(lower, "quota"), strings.Contains(lower, "hit your limit"), strings.Contains(lower, "usage limit"):
		return &codex.ErrQuotaReached{Body: "Claude Code 구독 한도 소진"}
	case strings.Contains(lower, "model_not_found"), strings.Contains(lower, "model not found"):
		return &codex.ErrModelUnsupported{Body: "Claude Code 모델을 사용할 수 없습니다"}
	case s.problem != nil:
		return s.problem
	}
	return errors.New("Claude Code에서 요청을 처리하지 못했습니다: " + msg)
}
