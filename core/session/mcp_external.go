package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func (c *mcpServer) harness(s *conversation, name string, spec codex.ToolSpec) (HarnessTool, error) {
	permit := func(ctx context.Context, args json.RawMessage) (string, error) {
		if s.Role != "assistant" {
			return "", nil
		}
		return s.Permit(ctx, codex.Item{Name: spec.Name, Arguments: string(args)}, nil)
	}
	if !c.external {
		return HarnessTool{ToolSpec: spec, Run: func(ctx context.Context, args json.RawMessage) (ToolResult, error) {
			if out, err := permit(ctx, args); err != nil || out != "" {
				return ToolResult{Text: out}, err
			}
			if err := s.ensureExecutor(); err != nil {
				return ToolResult{Text: "error: " + err.Error()}, err
			}
			formatted, err := s.executor.FormatOutput([]byte(c.call(ctx, s, name, args)))
			if err != nil {
				return ToolResult{Text: "error: " + err.Error()}, nil
			}
			return ToolResult{Text: string(formatted)}, nil
		}}, nil
	}
	field, schema, err := questionSchema(spec.Parameters)
	if err != nil {
		return HarnessTool{}, err
	}
	spec.Description = ""
	spec.Parameters = schema
	return HarnessTool{ToolSpec: spec, Verbatim: true, Run: func(ctx context.Context, args json.RawMessage) (ToolResult, error) {
		if s.Tools.ExternalMCP == nil {
			return ToolResult{Text: "error: 외부 자료를 읽지 못함: provider: roles.reader 설정 없음"}, nil
		}
		var fields map[string]json.RawMessage
		var question string
		if json.Unmarshal(args, &fields) != nil || json.Unmarshal(fields[field], &question) != nil || strings.TrimSpace(question) == "" {
			return ToolResult{Text: "error: " + field + "에 질문이 필요함"}, nil
		}
		delete(fields, field)
		args, err := json.Marshal(fields)
		if err != nil {
			return ToolResult{}, err
		}
		if out, err := permit(ctx, args); err != nil || out != "" {
			return ToolResult{Text: out}, err
		}
		output := c.call(ctx, s, name, args)
		text, err := s.Tools.ExternalMCP(ctx, question, output)
		if err != nil {
			return ToolResult{Text: "error: 외부 자료를 읽지 못함: " + err.Error()}, nil
		}
		return ToolResult{Text: text}, nil
	}}, nil
}

func questionSchema(raw json.RawMessage) (string, json.RawMessage, error) {
	var source map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&source); err != nil || source == nil {
		return "", nil, errors.New("MCP 입력 스키마에 객체가 필요함")
	}
	schema := externalSchema(source)
	props, _ := schema["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}
	key := "question"
	for props[key] != nil {
		key = "theora_" + key
	}
	props[key] = map[string]string{"type": "string", "description": "외부 출력에서 읽는 모델이 확인할 질문"}
	schema["properties"] = props
	required, _ := schema["required"].([]string)
	schema["required"] = append(required, key)
	data, err := json.Marshal(schema)
	return key, data, err
}

func externalOutput(r *mcp.CallToolResult) string {
	var text strings.Builder
	if r.IsError {
		text.WriteString("error: ")
	}
	images := 0
	for _, part := range r.Content {
		switch p := part.(type) {
		case *mcp.TextContent:
			text.WriteString(p.Text)
			text.WriteByte('\n')
		case *mcp.EmbeddedResource:
			if res := p.Resource; res != nil {
				if strings.HasPrefix(res.MIMEType, "image/") {
					images++
				} else if res.Text != "" {
					fmt.Fprintf(&text, "%s\n%s\n", res.URI, res.Text)
				}
			}
		case *mcp.ResourceLink:
			fmt.Fprintf(&text, "%s\n%s\n%s\n", p.Name, p.URI, p.Description)
		case *mcp.ImageContent:
			images++
		}
	}
	if r.StructuredContent != nil {
		data, _ := json.Marshal(r.StructuredContent)
		text.Write(data)
		text.WriteByte('\n')
	}
	if images > 0 {
		fmt.Fprintf(&text, "이미지 %d개", images)
	}
	return text.String()
}
