package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// User message byte limit measured on agy 1.5.9 (2026-11-18).
// Update if a new binary changes the limit.
const acpMessageLimit = 192_000

type acpLine struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   *acpError       `json:"error"`
}

type acpError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *acpError) Error() string {
	return fmt.Sprintf("ACP %d: %s %s", e.Code, e.Message, e.Data)
}

type acpConfig struct {
	ID      string `json:"id"`
	Current string `json:"currentValue"`
	Options []struct {
		Value string `json:"value"`
	} `json:"options"`
}

type acpResult struct {
	Session string          `json:"sessionId"`
	Config  []acpConfig     `json:"configOptions"`
	Stop    string          `json:"stopReason"`
	Usage   json.RawMessage `json:"usage"`
}

type acpState struct {
	wire       *cliWire
	req        Request
	id         int
	active     bool
	lastPrompt bool
	text       strings.Builder
	response   Response
	tools      map[string]string
}

func acpTurn(ctx context.Context, client *CLIClient, req Request, session cliSession) (cliTurnResult, error) {
	if req.CLI.NoNativeTools {
		return cliTurnResult{}, fmt.Errorf("%w: AGY CLI cannot disable native tools for read-only Design Chat; choose an API provider or Claude Code", ErrProviderUnavailable)
	}
	return client.process(ctx, req, []string{"agy", "acp", "--disable-telemetry"}, func(wire *cliWire) (cliTurnResult, error) {
		s := &acpState{wire: wire, req: req, tools: make(map[string]string)}
		opened, retry, err := s.open(session.id)
		if err != nil {
			return cliTurnResult{retry: retry}, err
		}
		id := opened.Session
		if id == "" {
			id = session.id
		}
		if id == "" {
			return cliTurnResult{}, errors.New("ACP session/new omitted sessionId")
		}
		configured, err := s.configure(id, "model", req.Model)
		if err != nil {
			return cliTurnResult{}, err
		}
		s.response.recordServed(req.Model)
		if config, ok := acpOption(configured.Config, "model"); ok {
			s.response.Served = nil
			s.response.recordServed(config.Current)
		}
		if _, ok := acpOption(configured.Config, "thought_level"); ok {
			if _, err := s.configure(id, "thought_level", req.Effort); err != nil {
				return cliTurnResult{response: s.response}, err
			}
		}
		return s.prompt(id)
	})
}

func (s *acpState) prompt(id string) (cliTurnResult, error) {
	prompts := acpPrompt(s.req.Items)
	s.active = true
	for i, blocks := range prompts {
		s.lastPrompt = i == len(prompts)-1
		s.text.Reset()
		end, err := s.call("session/prompt", map[string]any{"sessionId": id, "prompt": blocks})
		usage, usageErr := acpUsage(end.Usage)
		if i == 0 {
			s.response.Usage = usage
		} else {
			s.response.Usage.add(usage)
		}
		if err == nil && end.Stop == "" {
			err = errors.New("ACP prompt response omitted stopReason")
		}
		if err := errors.Join(err, usageErr); err != nil {
			return cliTurnResult{response: s.response}, err
		}
		if err := acpQuotaError(s.text.String()); err != nil {
			return cliTurnResult{response: s.response}, err
		}
		if s.lastPrompt {
			s.response.Items = cliAnswer(s.text.String(), s.req.OutputSchema)
		}
	}
	return cliTurnResult{response: s.response, session: id}, nil
}

func (s *acpState) open(session string) (acpResult, bool, error) {
	if _, err := s.call("initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}}); err != nil {
		return acpResult{}, false, err
	}
	params := map[string]any{"cwd": s.req.CLI.Dir, "mcpServers": []any{},
		"_meta": map[string]any{"antigravity": map[string]any{"systemPrompt": map[string]string{"append": cliInstructions(s.req)}}}}
	method := "session/new"
	if session != "" {
		method, params["sessionId"] = "session/load", session
	}
	result, err := s.call(method, params)
	var rpc *acpError
	return result, session != "" && errors.As(err, &rpc), err
}

func (s *acpState) configure(session, key, value string) (acpResult, error) {
	result, err := s.call("session/set_config_option", map[string]string{"sessionId": session, "configId": key, "value": value})
	var rpc *acpError
	if errors.As(err, &rpc) && rpc.Code == -32602 {
		return result, &ErrModelUnsupported{Body: rpc.Error() + "; correct model/effort"}
	}
	return result, err
}

func (s *acpState) call(method string, params any) (acpResult, error) {
	s.id++
	id := fmt.Sprint(s.id)
	if err := s.wire.encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": s.id, "method": method, "params": params}); err != nil {
		return acpResult{}, err
	}
	for {
		var line acpLine
		if err := s.wire.read(&line); err != nil {
			return acpResult{}, err
		}
		if line.Version != "2.0" {
			return acpResult{}, errors.New("invalid ACP JSON-RPC version")
		}
		if line.Method != "" {
			if err := s.incoming(line); err != nil {
				return acpResult{}, err
			}
			continue
		}
		if string(line.ID) != id {
			return acpResult{}, errors.New("unexpected ACP response id")
		}
		var result acpResult
		if len(line.Result) > 0 {
			if err := json.Unmarshal(line.Result, &result); err != nil {
				return result, err
			}
		}
		if line.Error != nil {
			return result, line.Error
		}
		if len(line.Result) == 0 || string(line.Result) == "null" {
			return result, errors.New("ACP response omitted result")
		}
		return result, nil
	}
}

func (s *acpState) incoming(line acpLine) error {
	if len(line.ID) == 0 {
		if line.Method == "session/update" && s.active {
			return s.update(line.Params)
		}
		return nil
	}
	reply := map[string]any{"jsonrpc": "2.0", "id": line.ID}
	if line.Method == "session/request_permission" {
		var params struct {
			Options []struct {
				ID   string `json:"optionId"`
				Kind string `json:"kind"`
			} `json:"options"`
		}
		if err := json.Unmarshal(line.Params, &params); err != nil {
			return err
		}
		kind := "allow_once"
		if s.active && !s.lastPrompt {
			kind = "reject_once"
		}
		for _, option := range params.Options {
			if option.Kind == kind {
				reply["result"] = map[string]any{"outcome": map[string]string{"outcome": "selected", "optionId": option.ID}}
				return s.wire.encoder.Encode(reply)
			}
		}
		return fmt.Errorf("ACP permission request omitted %s", kind)
	}
	reply["error"] = acpError{Code: -32601, Message: "Method not found"}
	return s.wire.encoder.Encode(reply)
}

func (s *acpState) update(raw json.RawMessage) error {
	var params struct {
		Update struct {
			Type    string          `json:"sessionUpdate"`
			ID      string          `json:"toolCallId"`
			Name    string          `json:"name"`
			Title   string          `json:"title"`
			Status  string          `json:"status"`
			Input   json.RawMessage `json:"rawInput"`
			Output  json.RawMessage `json:"rawOutput"`
			Content json.RawMessage `json:"content"`
		} `json:"update"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return err
	}
	u := params.Update
	switch u.Type {
	case "agent_message_chunk":
		var content struct{ Type, Text string }
		if err := json.Unmarshal(u.Content, &content); err != nil {
			return err
		}
		if content.Type == "text" {
			s.text.WriteString(content.Text)
		}
	case "tool_call":
		s.text.Reset()
		name := u.Name
		if name == "" {
			name = u.Title
		}
		s.tools[u.ID] = name
		return observe(s.req.CLI.Tool, StreamEvent{Op: "tool_call", CallID: u.ID, Name: name, Text: string(u.Input)})
	case "tool_call_update":
		if u.Status == "completed" || u.Status == "failed" {
			text := string(u.Output)
			if len(u.Content) > 0 {
				text += "\n" + string(u.Content)
			}
			return observe(s.req.CLI.Tool, StreamEvent{Op: "tool_result", CallID: u.ID, Name: s.tools[u.ID], Text: text})
		}
	}
	return nil
}

func acpPrompt(items []Item) [][]any {
	text, images := cliMessage(items)
	parts := []string{text}
	if len(text) > acpMessageLimit {
		// Re-split only when the actual part count needs more header digits.
		for total := 2; ; total = len(parts) {
			parts = acpSplitText(text, total)
			if len(strconv.Itoa(len(parts))) == len(strconv.Itoa(total)) {
				break
			}
		}
	}
	prompts := make([][]any, len(parts))
	for i, part := range parts {
		if len(parts) > 1 {
			part = acpPartHeader(i+1, len(parts), i == len(parts)-1) + part
		}
		prompts[i] = []any{map[string]string{"type": "text", "text": part}}
	}
	last := len(prompts) - 1
	for _, image := range images {
		prompts[last] = append(prompts[last], map[string]string{"type": "image", "data": base64.StdEncoding.EncodeToString(image.Data), "mimeType": image.Mime})
	}
	return prompts
}

func acpPartHeader(part, total int, last bool) string {
	if last {
		return fmt.Sprintf("Part %d/%d. End of message. Respond to all parts now.\n", part, total)
	}
	return fmt.Sprintf("Part %d/%d of one message. Do not act yet; reply only with ok.\n", part, total)
}

func acpSplitText(text string, total int) []string {
	var parts []string
	for part := 1; len(text) > acpMessageLimit-len(acpPartHeader(part, total, true)); part++ {
		end := acpMessageLimit - len(acpPartHeader(part, total, false))
		if newline := strings.LastIndexByte(text[:end], '\n'); newline >= 0 {
			end = newline + 1
		} else {
			// A UTF-8 rune can straddle the limit by at most UTFMax-1 bytes.
			for lower := end - utf8.UTFMax + 1; end > lower && !utf8.RuneStart(text[end]); end-- {
			}
		}
		parts = append(parts, text[:end])
		text = text[end:]
	}
	return append(parts, text)
}

func acpUsage(raw json.RawMessage) (Usage, error) {
	var counts struct {
		Input  *int `json:"inputTokens"`
		Output *int `json:"outputTokens"`
		Read   *int `json:"cachedReadTokens"`
		Write  *int `json:"cachedWriteTokens"`
	}
	if len(raw) == 0 {
		return Usage{}, nil
	}
	if err := json.Unmarshal(raw, &counts); err != nil {
		return Usage{}, err
	}
	var usage Usage
	usage.observe(counts.Input, counts.Output, counts.Read)
	usage.Input += usage.CachedInput
	if counts.Write != nil {
		usage.Input += *counts.Write
	}
	usage.Known.Input = usage.Known.Input && usage.Known.CachedInput && counts.Write != nil
	return usage, nil
}

func acpOption(configs []acpConfig, id string) (acpConfig, bool) {
	for _, config := range configs {
		if config.ID == id {
			return config, true
		}
	}
	return acpConfig{}, false
}

func acpCLIModels(ctx context.Context, start StartAgent) (models map[string]ModelCapabilities, err error) {
	dir, err := os.MkdirTemp("", "theora-cli-models-*")
	if err != nil {
		return nil, cliUnavailable("agy", err.Error())
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	client := &CLIClient{Provider: "agy", StartAgent: start}
	req := Request{CLI: &CLIContext{Dir: dir, IdleTimeout: 30 * time.Minute}}
	_, err = client.process(ctx, req, []string{"agy", "acp", "--disable-telemetry"}, func(wire *cliWire) (cliTurnResult, error) {
		s := &acpState{wire: wire, req: req}
		opened, _, err := s.open("")
		if err != nil {
			return cliTurnResult{}, err
		}
		model, ok := acpOption(opened.Config, "model")
		if !ok || opened.Session == "" {
			return cliTurnResult{}, errors.New("ACP model catalog omitted model options/sessionId")
		}
		models = make(map[string]ModelCapabilities)
		for _, option := range model.Options {
			result, err := s.configure(opened.Session, "model", option.Value)
			if err != nil {
				return cliTurnResult{}, err
			}
			capability := ModelCapabilities{ReasoningEfforts: []string{}}
			thought, _ := acpOption(result.Config, "thought_level")
			for _, effort := range thought.Options {
				capability.ReasoningEfforts = append(capability.ReasoningEfforts, effort.Value)
			}
			models[option.Value] = capability
		}
		return cliTurnResult{}, nil
	})
	return models, err
}
