package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"time"
)

func claudeCLIModels(context.Context, StartAgent) (map[string]ModelCapabilities, error) {
	models := make(map[string]ModelCapabilities)
	for _, name := range []string{"fable", "opus", "sonnet", "haiku"} {
		models[name] = ModelCapabilities{ReasoningEfforts: []string{"low", "medium", "high", "xhigh", "max"}}
	}
	return models, nil
}

func claudeTurn(ctx context.Context, client *CLIClient, req Request, session cliSession) (result cliTurnResult, err error) {
	file, err := os.CreateTemp("", "theora-cli-system-*")
	if err != nil {
		return cliTurnResult{}, cliUnavailable(client.Provider, err.Error())
	}
	defer func() { err = errors.Join(err, os.Remove(file.Name())) }()
	_, writeErr := io.WriteString(file, cliInstructions(req))
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return cliTurnResult{}, cliUnavailable(client.Provider, err.Error())
	}
	argv := []string{"claude", "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--permission-prompt-tool", "stdio", "--permission-mode", "default", "--safe-mode", "--model", req.Model, "--effort", req.Effort, "--append-system-prompt-file", file.Name()}
	if session.id != "" {
		argv = append(argv, "--resume", session.id)
	}
	return client.process(ctx, req, argv, func(wire *cliWire) (cliTurnResult, error) {
		state := claudeCLIState{req: req, seen: make(map[string]string), usageIDs: make(map[string]bool)}
		exitedBeforeInit, err := state.readTurn(wire)
		state.response.Usage = state.turnUsage()
		return cliTurnResult{response: state.response, session: state.session, retry: session.id != "" && exitedBeforeInit}, err
	})
}

func claudeUser(items []Item) any {
	text, images := cliMessage(items)
	content := []any{map[string]string{"type": "text", "text": text}}
	for _, image := range images {
		content = append(content, map[string]any{"type": "image", "source": map[string]string{
			"type": "base64", "media_type": image.Mime, "data": base64.StdEncoding.EncodeToString(image.Data)}})
	}
	return map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}}
}

type claudeCLIBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
}

type claudeCLILine struct {
	Type            string   `json:"type"`
	Subtype         string   `json:"subtype"`
	SessionID       string   `json:"session_id"`
	Model           string   `json:"model"`
	Error           string   `json:"error"`
	Result          string   `json:"result"`
	IsError         bool     `json:"is_error"`
	Errors          []string `json:"errors"`
	RequestID       string   `json:"request_id"`
	ParentToolUseID string   `json:"parent_tool_use_id"`
	Request         struct {
		Subtype string          `json:"subtype"`
		Input   json.RawMessage `json:"input"`
	} `json:"request"`
	Message struct {
		ID      string           `json:"id"`
		Content []claudeCLIBlock `json:"content"`
		Usage   *claudeCLICounts `json:"usage"`
	} `json:"message"`
	Usage *claudeCLICounts `json:"usage"`
	Rate  struct {
		Status  string `json:"status"`
		Windows map[string]struct {
			Utilization *float64 `json:"utilization"`
			ResetsAt    int64    `json:"resetsAt"`
		} `json:"unifiedWindows"`
	} `json:"rate_limit_info"`
}

type claudeCLIState struct {
	req        Request
	response   Response
	session    string
	seen       map[string]string
	failure    error
	usageIDs   map[string]bool
	stepUsage  Usage
	finalUsage *claudeCLICounts
}

func (s *claudeCLIState) readTurn(wire *cliWire) (exitedBeforeInit bool, err error) {
	// Collect stdout even on a broken stdin. Retry only on EOF without any
	// protocol lines: later work or charges may be visible even without init.
	sendErr := wire.encoder.Encode(claudeUser(s.req.Items))
	observed := false
	for {
		var line claudeCLILine
		if err := wire.read(&line); err != nil {
			return !observed && errors.Is(err, io.EOF), errors.Join(s.turnFailure(), err, sendErr)
		}
		observed = true
		done, err := s.apply(wire, line)
		if done || err != nil {
			return false, errors.Join(err, sendErr)
		}
	}
}

func (s *claudeCLIState) apply(wire *cliWire, line claudeCLILine) (bool, error) {
	switch line.Type {
	case "system":
		if line.Subtype == "init" {
			s.session = line.SessionID
			s.response.recordServed(line.Model)
		}
	case "control_request":
		if line.Request.Subtype != "can_use_tool" {
			return false, errors.New("unsupported Claude control request: " + line.Request.Subtype)
		}
		reply := map[string]any{"type": "control_response", "response": map[string]any{
			"subtype": "success", "request_id": line.RequestID,
			"response": map[string]any{"behavior": "allow", "updatedInput": line.Request.Input}}}
		return false, wire.encoder.Encode(reply)
	case "assistant", "user":
		s.recordStepUsage(line)
		if line.Error != "" {
			s.response.ErrorCode = line.Error
			s.failure = claudeCLIError(line.Error, line.Error)
		}
		return false, s.tools(line.Message.Content)
	case "rate_limit_event":
		s.rateLimit(line)
	case "result":
		s.finalUsage = line.Usage
		s.response.Items = cliAnswer(line.Result, s.req.OutputSchema)
		if failure := s.turnFailure(); failure != nil {
			if line.Result != "" {
				return true, errors.Join(failure, errors.New(line.Result))
			}
			return true, failure
		}
		if line.IsError {
			return true, claudeCLIError(line.Subtype, fmt.Sprintf("%s %v", line.Result, line.Errors))
		}
		return true, nil
	case "":
		return false, errors.New("CLI protocol line has no type")
	}
	return false, nil
}

func (s *claudeCLIState) tools(blocks []claudeCLIBlock) error {
	for _, block := range blocks {
		event := StreamEvent{CallID: block.ID, Name: block.Name, Text: string(block.Input)}
		switch block.Type {
		case "tool_use":
			if _, seen := s.seen[block.ID]; seen {
				continue
			}
			s.seen[block.ID] = block.Name
			event.Op = "tool_call"
		case "tool_result":
			event.Op, event.CallID = "tool_result", block.ToolUseID
			event.Name = s.seen[block.ToolUseID]
			var text string
			if json.Unmarshal(block.Content, &text) == nil {
				event.Text = text
			} else {
				event.Text = string(block.Content)
			}
		default:
			continue
		}
		if err := observe(s.req.CLI.Tool, event); err != nil {
			return err
		}
	}
	return nil
}

func (s *claudeCLIState) rateLimit(line claudeCLILine) {
	if line.Rate.Status != "rejected" {
		return
	}
	quota := Quota{}
	for _, entry := range []struct{ key, label string }{{"five_hour", "5h"}, {"seven_day", "1주"}} {
		w, ok := line.Rate.Windows[entry.key]
		if !ok || w.Utilization == nil || w.ResetsAt <= 0 {
			continue
		}
		used := *w.Utilization * 100
		if used < 0 || math.IsNaN(used) || math.IsInf(used, 0) {
			continue
		}
		quota.Windows = append(quota.Windows, QuotaWindow{Label: entry.label, UsedPercent: used, ResetsAt: time.Unix(w.ResetsAt, 0).UTC()})
	}
	s.response.ErrorCode = "rate_limit"
	if len(quota.Windows) == 0 {
		s.failure = claudeCLIError("rate_limit", "usage limit without reset window")
		return
	}
	s.response.Quota = &quota
}

func (s *claudeCLIState) turnFailure() error {
	// A rejected window is a turn outcome; later error lines only add its explanation.
	if s.response.Quota != nil {
		detail := "Claude Code usage limit reached"
		if s.failure != nil {
			detail += "; " + s.failure.Error()
		}
		s.response.ErrorCode = "rate_limit"
		return &ErrQuotaReached{Quota: *s.response.Quota, Body: detail}
	}
	return s.failure
}

func claudeCLIError(code, detail string) error {
	if code == "model_not_found" {
		return &ErrModelUnsupported{Body: "Claude Code: " + detail + "; correct model/effort"}
	}
	return cliUnavailable("claudecode", code+": "+detail)
}

func (s *claudeCLIState) recordStepUsage(line claudeCLILine) {
	msg := line.Message
	// Match result.usage's main-loop scope and count each message once, not each block.
	if line.Type != "assistant" || line.ParentToolUseID != "" || msg.Usage == nil || msg.ID == "" || s.usageIDs[msg.ID] {
		return
	}
	step := msg.Usage.normalized()
	// Claude reports a placeholder output count on assistant messages; only result.usage settles it.
	step.Output, step.Known.Output = 0, false
	total := &s.stepUsage
	if len(s.usageIDs) == 0 {
		*total = step
	} else {
		total.Input += step.Input
		total.CachedInput += step.CachedInput
		total.CacheWrite5m += step.CacheWrite5m
		total.CacheWrite1h += step.CacheWrite1h
		total.Known.Input = total.Known.Input && step.Known.Input
		total.Known.CachedInput = total.Known.CachedInput && step.Known.CachedInput
		total.Known.CacheWrite5m = total.Known.CacheWrite5m && step.Known.CacheWrite5m
		total.Known.CacheWrite1h = total.Known.CacheWrite1h && step.Known.CacheWrite1h
	}
	s.usageIDs[msg.ID] = true
}

func (s *claudeCLIState) turnUsage() Usage {
	if s.finalUsage != nil {
		return s.finalUsage.normalized()
	}
	return s.stepUsage
}

type claudeCLICounts struct {
	Input    *int `json:"input_tokens"`
	Read     *int `json:"cache_read_input_tokens"`
	Creation *int `json:"cache_creation_input_tokens"`
	Output   *int `json:"output_tokens"`
	Cache    struct {
		Five *int `json:"ephemeral_5m_input_tokens"`
		Hour *int `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

func (counts claudeCLICounts) normalized() Usage {
	var usage Usage
	usage.observe(counts.Input, counts.Output, counts.Read)
	if counts.Cache.Five != nil {
		usage.CacheWrite5m, usage.Known.CacheWrite5m = *counts.Cache.Five, true
	}
	if counts.Cache.Hour != nil {
		usage.CacheWrite1h, usage.Known.CacheWrite1h = *counts.Cache.Hour, true
	}
	total := counts.Creation
	if total == nil && counts.Cache.Five != nil && counts.Cache.Hour != nil {
		value := *counts.Cache.Five + *counts.Cache.Hour
		total = &value
	}
	usage.Input += usage.CachedInput
	if total != nil {
		usage.Input += *total
	}
	usage.Known.Input = usage.Known.Input && usage.Known.CachedInput && total != nil
	return usage
}
