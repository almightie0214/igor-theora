package claude

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

type message struct {
	Role    string           `json:"role"`
	Content []map[string]any `json:"content"`
}

// CacheKept is how long Claude keeps what LongCache marks, which the end of a conversation is.
const CacheKept = time.Hour

func cacheControl(ttl string) map[string]string {
	return map[string]string{"type": "ephemeral", "ttl": ttl}
}

func encodeMessages(req codex.Request) ([]message, error) {
	messages := make([]message, 0, len(req.Items))
	for index, item := range req.Items {
		role, blocks, err := itemBlock(item)
		if err != nil {
			return nil, fmt.Errorf("encode Messages item %d: %w", index, err)
		}
		if slices.Contains(req.LongCache, index) {
			blocks[len(blocks)-1]["cache_control"] = cacheControl(fmt.Sprintf("%dh", CacheKept/time.Hour))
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
		last := blocks[len(blocks)-1]
		if last["cache_control"] == nil {
			last["cache_control"] = cacheControl("5m")
		}
	}
	return messages, nil
}

func encodeRequest(req codex.Request) ([]byte, error) {
	if err := req.CheckBuiltin(req.Destination.Provider); err != nil {
		return nil, err
	}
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
	if req.Destination.Provider == "claude" {
		system = append(system, map[string]string{"type": "text", "text": "You are Claude Code, Anthropic's official CLI for Claude."})
	}
	if req.Instructions != "" {
		system = append(system, map[string]any{"type": "text", "text": req.Instructions})
	}
	// The summary changes neither the answer nor its cost, but the answer can start later.
	display := "omitted"
	if req.Thoughts {
		display = "summarized"
	}
	body := map[string]any{
		"model": req.Model, "max_tokens": 64000, "stream": true,
		"messages": messages, "tools": tools,
		"thinking": map[string]any{"type": "adaptive", "display": display,
			"block_binding": map[string]string{"prefix_mismatch_behavior": "drop_block"}},
	}
	if len(system) > 0 {
		body["system"] = system
	}
	if req.Effort != "" {
		body["output_config"] = map[string]any{"effort": req.Effort}
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal Messages request: %w", err)
	}
	return encoded, nil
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

// UserBlocks encodes words and attachments shared by Messages and Claude Code.
func UserBlocks(item codex.Item) []map[string]any {
	source := func(mime string, data []byte) map[string]string {
		return map[string]string{"type": "base64", "media_type": mime, "data": base64.StdEncoding.EncodeToString(data)}
	}
	var blocks []map[string]any
	// Messages rejects an empty text block; words that are only attachments have none.
	if item.Text != "" || len(item.Images)+len(item.Files) == 0 {
		blocks = append(blocks, map[string]any{"type": "text", "text": item.Text})
	}
	for _, image := range item.Images {
		blocks = append(blocks, map[string]any{"type": "image", "source": source(image.Mime, image.Data)})
	}
	for _, file := range item.Files {
		if file.Mime == codex.MimePDF {
			blocks = append(blocks, map[string]any{"type": "document", "title": file.Name, "source": source(file.Mime, file.Data)})
		} else {
			blocks = append(blocks, map[string]any{"type": "text", "text": file.Text()})
		}
	}
	return blocks
}

func itemBlock(item codex.Item) (string, []map[string]any, error) {
	switch item.Kind {
	case "message":
		if item.Role != "user" && item.Role != "assistant" {
			return "", nil, fmt.Errorf("unsupported message role %q", item.Role)
		}
		if item.Role == "user" {
			return item.Role, UserBlocks(item), nil
		}
		return item.Role, []map[string]any{{"type": "text", "text": item.Text}}, nil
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
