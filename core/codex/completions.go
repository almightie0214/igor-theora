package codex

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

// completionChat merges an assistant message and the calls that follow it into
// one assistant message, so each turn has a single tool_calls list.
type completionChat struct {
	messages []map[string]any
	text     strings.Builder
	calls    []any
	open     bool
}

func (c *completionChat) assistant(text string) {
	c.open = true
	c.text.WriteString(text)
}

func (c *completionChat) close() {
	if !c.open {
		return
	}
	message := map[string]any{"role": "assistant"}
	if c.text.Len() > 0 {
		message["content"] = c.text.String()
	}
	if len(c.calls) > 0 {
		message["tool_calls"] = c.calls
	}
	c.messages = append(c.messages, message)
	c.text.Reset()
	c.calls = nil
	c.open = false
}

func (c *completionChat) output(message map[string]any) {
	c.close()
	c.messages = append(c.messages, message)
}

func (c *completionChat) add(item Item) error {
	switch item.Kind {
	case "message":
		switch item.Role {
		case "user":
			c.output(completionUserMessage(item))
		case "assistant":
			c.assistant(item.Text)
		default:
			return fmt.Errorf("unsupported message role %q", item.Role)
		}
	case "function_call":
		c.assistant("")
		c.calls = append(c.calls, map[string]any{"id": item.CallID, "type": "function",
			"function": map[string]string{"name": item.Name, "arguments": item.Arguments}})
	case "function_call_output":
		c.output(map[string]any{"role": "tool", "tool_call_id": item.CallID, "content": item.Output})
	case "reasoning":
		// Chat Completions has no field that carries stored thinking.
	default:
		return fmt.Errorf("unsupported request item kind %q", item.Kind)
	}
	return nil
}

func completionUserMessage(item Item) map[string]any {
	if len(item.Images) == 0 {
		return map[string]any{"role": "user", "content": item.Text}
	}
	parts := []any{map[string]string{"type": "text", "text": item.Text}}
	for _, image := range item.Images {
		parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{
			"url": "data:" + image.Mime + ";base64," + base64.StdEncoding.EncodeToString(image.Data)}})
	}
	return map[string]any{"role": "user", "content": parts}
}

// completionToolsFirst moves tool results ahead of the user messages that
// follow the same tool_calls. Chat Completions accepts a result only directly
// after the call it answers, and the agent may insert guidance between them.
func completionToolsFirst(messages []map[string]any) []any {
	ordered := make([]any, 0, len(messages))
	for index := 0; index < len(messages); index++ {
		ordered = append(ordered, messages[index])
		if messages[index]["tool_calls"] == nil {
			continue
		}
		var results, others []any
		for index++; index < len(messages) && messages[index]["role"] != "assistant"; index++ {
			if messages[index]["role"] == "tool" {
				results = append(results, messages[index])
			} else {
				others = append(others, messages[index])
			}
		}
		ordered = append(append(ordered, results...), others...)
		index--
	}
	return ordered
}

func completionsBody(req Request) ([]byte, error) {
	chat := &completionChat{}
	if req.Instructions != "" {
		chat.output(map[string]any{"role": "system", "content": req.Instructions})
	}
	for _, item := range req.Items {
		if err := chat.add(item); err != nil {
			return nil, err
		}
	}
	chat.close()
	body := map[string]any{"model": req.Model, "stream": true,
		"stream_options": map[string]bool{"include_usage": true}, "messages": completionToolsFirst(chat.messages)}
	if len(req.Tools) > 0 {
		tools := make([]any, 0, len(req.Tools))
		for _, tool := range req.Tools {
			tools = append(tools, map[string]any{"type": "function", "function": map[string]any{
				"name": tool.Name, "description": tool.Description, "parameters": tool.Parameters}})
		}
		body["tools"] = tools
		body["tool_choice"] = "auto"
		body["parallel_tool_calls"] = true
	}
	if req.MaxOutputTokens > 0 {
		body["max_tokens"] = req.MaxOutputTokens
	}
	if req.Effort != "" {
		body["reasoning_effort"] = req.Effort
	}
	if len(req.OutputSchema) > 0 {
		body["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{
			"name": "output", "schema": req.OutputSchema, "strict": true}}
	}
	return json.Marshal(body)
}
