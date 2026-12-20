package codex

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

// Each turn has a single tool_calls list.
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
			"function": map[string]string{"name": item.Name, "arguments": completionArguments(item.Arguments)}})
	case "function_call_output":
		c.output(map[string]any{"role": "tool", "tool_call_id": item.CallID, "content": item.Output})
	case "reasoning":
		// Chat Completions has no field that carries stored thinking.
	default:
		return fmt.Errorf("unsupported request item kind %q", item.Kind)
	}
	return nil
}

// Resent arguments must be a JSON object, so a broken or non-object original travels under invalid_arguments.
func completionArguments(raw string) string {
	var object map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &object) == nil && object != nil {
		return raw
	}
	wrapped, _ := json.Marshal(map[string]string{"invalid_arguments": raw})
	return string(wrapped)
}

// A PDF goes as the Chat Completions file part, text as words.
func completionUserMessage(item Item) map[string]any {
	if len(item.Images) == 0 && len(item.Files) == 0 {
		return map[string]any{"role": "user", "content": item.Text}
	}
	parts := []any{map[string]string{"type": "text", "text": item.Text}}
	for _, image := range item.Images {
		parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{
			"url": "data:" + image.Mime + ";base64," + base64.StdEncoding.EncodeToString(image.Data)}})
	}
	for _, file := range item.Files {
		if file.Mime == MimePDF {
			parts = append(parts, map[string]any{"type": "file", "file": map[string]string{"filename": file.Name,
				"file_data": "data:" + file.Mime + ";base64," + base64.StdEncoding.EncodeToString(file.Data)}})
		} else {
			parts = append(parts, map[string]string{"type": "text", "text": file.Text()})
		}
	}
	return map[string]any{"role": "user", "content": parts}
}

// Chat Completions accepts a tool result only directly after the call it answers, and the agent may insert guidance between them.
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
	if err := req.CheckBuiltin(req.Destination.Provider); err != nil {
		return nil, err
	}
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
	if req.Effort != "" {
		body["reasoning_effort"] = req.Effort
	}
	return json.Marshal(body)
}
