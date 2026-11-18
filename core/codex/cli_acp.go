package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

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
	wire     *cliWire
	req      Request
	id       int
	active   bool
	text     strings.Builder
	response Response
	tools    map[string]string
}

func acpTurn(ctx context.Context, client *CLIClient, req Request, session cliSession) (cliTurnResult, error) {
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
		s.active = true
		end, err := s.call("session/prompt", map[string]any{"sessionId": id, "prompt": acpPrompt(req.Items)})
		usage, usageErr := acpUsage(end.Usage)
		s.response.Usage = usage
		s.response.Items = cliAnswer(s.text.String(), req.OutputSchema)
		if err == nil && end.Stop == "" {
			err = errors.New("ACP prompt response omitted stopReason")
		}
		return cliTurnResult{response: s.response, session: id}, errors.Join(err, usageErr)
	})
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
		for _, option := range params.Options {
			if option.Kind == "allow_once" {
				reply["result"] = map[string]any{"outcome": map[string]string{"outcome": "selected", "optionId": option.ID}}
				return s.wire.encoder.Encode(reply)
			}
		}
		return errors.New("ACP permission request omitted allow_once")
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

func acpPrompt(items []Item) []any {
	text, images := cliMessage(items)
	blocks := []any{map[string]string{"type": "text", "text": text}}
	for _, image := range images {
		blocks = append(blocks, map[string]string{"type": "image", "data": base64.StdEncoding.EncodeToString(image.Data), "mimeType": image.Mime})
	}
	return blocks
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
