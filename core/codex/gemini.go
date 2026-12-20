package codex

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

type geminiSignature struct {
	Type      string `json:"type"`
	Signature string `json:"gemini_signature"`
	CallID    string `json:"call_id"`
}

type geminiContent struct {
	Role  string           `json:"role"`
	Parts []map[string]any `json:"parts"`
}

func geminiBody(req Request) ([]byte, error) {
	if err := req.CheckBuiltin(req.Destination.Provider); err != nil {
		return nil, err
	}
	contents, err := geminiContents(req.Items)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"contents": contents}
	if req.Instructions != "" {
		body["systemInstruction"] = map[string]any{"parts": []any{map[string]string{"text": req.Instructions}}}
	}
	if len(req.Tools) > 0 {
		tools := make([]any, 0, len(req.Tools))
		for _, tool := range req.Tools {
			tools = append(tools, map[string]any{"name": tool.Name, "description": tool.Description, "parametersJsonSchema": tool.Parameters})
		}
		body["tools"] = []any{map[string]any{"functionDeclarations": tools}}
		body["toolConfig"] = map[string]any{"functionCallingConfig": map[string]string{"mode": "AUTO"}}
	}
	if req.Effort != "" {
		body["generationConfig"] = map[string]any{"thinkingConfig": map[string]any{"thinkingLevel": strings.ToUpper(req.Effort), "includeThoughts": true}}
	}
	return json.Marshal(body)
}

func geminiRole(item Item) (string, error) {
	switch item.Kind {
	case "function_call":
		return "model", nil
	case "function_call_output":
		return "user", nil
	case "message":
		if item.Role == "assistant" {
			return "model", nil
		}
		if item.Role == "user" {
			return "user", nil
		}
	}
	return "", fmt.Errorf("unsupported Gemini item %q role %q", item.Kind, item.Role)
}

func geminiContents(input []Item) ([]geminiContent, error) {
	signatures := map[string]string{}
	calls := map[string]Item{}
	var items []Item
	for _, item := range input {
		if item.Kind == "reasoning" {
			var signature geminiSignature
			if json.Unmarshal(item.Raw, &signature) == nil && signature.Signature != "" {
				signatures[signature.CallID] = signature.Signature
			}
			continue
		}
		if item.Kind == "function_call" {
			calls[item.CallID] = item
		}
		items = append(items, item)
	}
	contents := []geminiContent{}
	var previous []Item
	for start := 0; start < len(items); {
		role, err := geminiRole(items[start])
		if err != nil {
			return nil, err
		}
		end := start + 1
		for end < len(items) {
			next, err := geminiRole(items[end])
			if err != nil {
				return nil, err
			}
			if next != role {
				break
			}
			end++
		}
		group := items[start:end]
		var parts []map[string]any
		if role == "model" {
			parts = geminiModelParts(group, signatures)
		} else {
			parts = geminiUserParts(group, previous, calls)
		}
		contents = append(contents, geminiContent{Role: role, Parts: parts})
		previous, start = group, end
	}
	return contents, nil
}

func geminiModelParts(items []Item, signatures map[string]string) []map[string]any {
	var parts []map[string]any
	first := true
	for _, item := range items {
		if item.Kind == "message" {
			// Adjacent assistant messages are one text part, but calls keep their boundaries.
			if len(parts) > 0 && parts[len(parts)-1]["text"] != nil {
				parts[len(parts)-1]["text"] = parts[len(parts)-1]["text"].(string) + item.Text
			} else {
				parts = append(parts, map[string]any{"text": item.Text})
			}
			continue
		}
		part := map[string]any{"functionCall": map[string]any{"name": item.Name, "args": json.RawMessage(completionArguments(item.Arguments))}}
		signature := signatures[item.CallID]
		if first && signature == "" {
			signature = "skip_thought_signature_validator"
		}
		if signature != "" {
			part["thoughtSignature"] = signature
		}
		first = false
		parts = append(parts, part)
	}
	return parts
}

func geminiUserParts(items, previous []Item, calls map[string]Item) []map[string]any {
	// Only outputs answering the preceding model turn move ahead of interleaved guidance.
	ordered := make([]Item, 0, len(items))
	moved := make(map[int]bool)
	for _, call := range previous {
		if call.Kind != "function_call" {
			continue
		}
		for index, item := range items {
			if item.Kind == "function_call_output" && item.CallID == call.CallID {
				ordered = append(ordered, item)
				moved[index] = true
			}
		}
	}
	for index, item := range items {
		if !moved[index] {
			ordered = append(ordered, item)
		}
	}
	var parts []map[string]any
	for _, item := range ordered {
		if item.Kind == "function_call_output" {
			name := item.Name
			if call, ok := calls[item.CallID]; ok {
				name = call.Name
			}
			parts = append(parts, map[string]any{"functionResponse": map[string]any{"name": name, "response": map[string]string{"output": item.Output}}})
			continue
		}
		parts = append(parts, map[string]any{"text": item.Text})
		for _, image := range item.Images {
			parts = append(parts, map[string]any{"inlineData": map[string]string{"mimeType": image.Mime, "data": base64.StdEncoding.EncodeToString(image.Data)}})
		}
		for _, file := range item.Files {
			if file.Mime == MimePDF {
				parts = append(parts, map[string]any{"inlineData": map[string]string{"mimeType": file.Mime, "data": base64.StdEncoding.EncodeToString(file.Data)}})
			} else {
				parts = append(parts, map[string]any{"text": file.Text()})
			}
		}
	}
	return parts
}
