package claude

import (
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/codex"
)

type message struct {
	Role    string           `json:"role"`
	Content []map[string]any `json:"content"`
}

func cacheControl(ttl string) map[string]string {
	if ttl == "" {
		ttl = "1h"
	}
	return map[string]string{"type": "ephemeral", "ttl": ttl}
}

func encodeMessages(req codex.Request) ([]message, error) {
	messages := make([]message, 0, len(req.Items))
	for index, item := range req.Items {
		role, blocks, err := itemBlock(item)
		if err != nil {
			return nil, fmt.Errorf("encode Messages item %d: %w", index, err)
		}
		// A checkpoint can share its user message without moving this cache boundary.
		if isPacket(index, item) {
			blocks[len(blocks)-1]["cache_control"] = cacheControl(req.CacheTTL)
		}
		last := len(messages) - 1
		if last >= 0 && messages[last].Role == role {
			messages[last].Content = append(messages[last].Content, blocks...)
		} else {
			messages = append(messages, message{Role: role, Content: blocks})
		}
	}
	for i := range messages {
		if messages[i].Role == "user" {
			messages[i].Content = toolResultsFirst(messages[i].Content)
		}
	}
	if len(messages) > 0 {
		blocks := messages[len(messages)-1].Content
		blocks[len(blocks)-1]["cache_control"] = cacheControl(req.CacheTTL)
	}
	return messages, nil
}

func encodeRequest(req codex.Request, identity bool) ([]byte, error) {
	messages, err := encodeMessages(req)
	if err != nil {
		return nil, err
	}
	tools := make([]any, 0, len(req.Tools))
	for _, tool := range req.Tools {
		tools = append(tools, map[string]any{"name": tool.Name,
			"description": tool.Description, "input_schema": tool.Parameters})
	}
	var system []any
	if identity {
		system = append(system, map[string]string{"type": "text", "text": "You are Claude Code, Anthropic's official CLI for Claude."})
	}
	if req.Instructions != "" {
		system = append(system, map[string]any{"type": "text", "text": req.Instructions, "cache_control": cacheControl(req.CacheTTL)})
	}
	body := map[string]any{
		"model": req.Model, "max_tokens": 64000, "stream": true,
		"messages": messages, "tools": tools,
		"thinking": map[string]any{"type": "adaptive", "display": "summarized",
			"block_binding": map[string]string{"prefix_mismatch_behavior": "drop_block"}},
	}
	if req.Refresh {
		body["max_tokens"] = 1
	}
	if len(system) > 0 {
		body["system"] = system
	}
	outputConfig := map[string]any{}
	if req.Effort != "" {
		outputConfig["effort"] = req.Effort
	}
	if len(req.OutputSchema) > 0 {
		outputConfig["format"] = map[string]any{"type": "json_schema", "schema": req.OutputSchema}
	}
	if len(outputConfig) > 0 {
		body["output_config"] = outputConfig
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal Messages request: %w", err)
	}
	return encoded, nil
}

func isPacket(index int, item codex.Item) bool {
	return index == 0 && item.Kind == "message" && item.Role == "user" && item.Text != ""
}

func toolResultsFirst(blocks []map[string]any) []map[string]any {
	ordered := make([]map[string]any, 0, len(blocks))
	for _, block := range blocks {
		if block["type"] == "tool_result" {
			ordered = append(ordered, block)
		}
	}
	for _, block := range blocks {
		if block["type"] != "tool_result" {
			ordered = append(ordered, block)
		}
	}
	return ordered
}

func itemBlock(item codex.Item) (string, []map[string]any, error) {
	switch item.Kind {
	case "message":
		if item.Role != "user" && item.Role != "assistant" {
			return "", nil, fmt.Errorf("unsupported message role %q", item.Role)
		}
		blocks := []map[string]any{{"type": "text", "text": item.Text}}
		if item.Role == "user" {
			for _, image := range item.Images {
				blocks = append(blocks, map[string]any{"type": "image", "source": map[string]string{
					"type": "base64", "media_type": image.Mime, "data": base64.StdEncoding.EncodeToString(image.Data)}})
			}
		}
		return item.Role, blocks, nil
	case "function_call":
		input := make(map[string]json.RawMessage)
		if json.Unmarshal([]byte(item.Arguments), &input) != nil || input == nil {
			input = make(map[string]json.RawMessage)
		}
		return "assistant", []map[string]any{{"type": "tool_use", "id": item.CallID,
			"name": item.Name, "input": input}}, nil
	case "function_call_output":
		return "user", []map[string]any{{"type": "tool_result", "tool_use_id": item.CallID, "content": item.Output}}, nil
	case "reasoning":
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(item.Raw, &raw); err != nil {
			return "", nil, fmt.Errorf("decode reasoning block: %w", err)
		}
		if raw == nil {
			return "", nil, fmt.Errorf("reasoning block must be a JSON object")
		}
		block := make(map[string]any, len(raw))
		for key, value := range raw {
			block[key] = value
		}
		return "assistant", []map[string]any{block}, nil
	default:
		return "", nil, fmt.Errorf("unsupported request item kind %q", item.Kind)
	}
}
