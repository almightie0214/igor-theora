package session

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func (c *mcpServer) harness(s *conversation, e Executor, name string, spec codex.ToolSpec, field string, schema func() json.RawMessage) HarnessTool {
	permit := func(ctx context.Context, args json.RawMessage) (string, error) {
		if refused := c.refusal(s); refused != "" || s.Role != "assistant" {
			return refused, nil
		}
		return s.permitOne(ctx, codex.Item{Name: spec.Name, Arguments: string(args)}, Aid{})
	}
	if !c.external {
		return HarnessTool{ToolSpec: spec, Run: func(ctx context.Context, args json.RawMessage) (ToolResult, error) {
			if out, err := permit(ctx, args); err != nil || out != "" {
				return ToolResult{Text: out, Failed: out != "", Denied: out != ""}, err
			}
			output, failed := c.call(ctx, s, name, args)
			formatted, err := e.FormatOutput([]byte(output))
			if err != nil {
				return ToolResult{Failed: true, Text: "error: " + err.Error()}, nil
			}
			return ToolResult{Text: string(formatted), Failed: failed}, nil
		}}
	}
	return HarnessTool{ToolSpec: spec, questionSchema: schema, Verbatim: true, Run: func(ctx context.Context, args json.RawMessage) (ToolResult, error) {
		if s.Tools.ExternalMCP == nil {
			return ToolResult{Failed: true, Text: "error: " + lang.Say("외부 자료를 읽지 못함: 웹 읽기 모델이 비어 있음 · 설정 → 모델에서 정해야 함")}, nil
		}
		var fields map[string]json.RawMessage
		var question string
		if json.Unmarshal(args, &fields) != nil || json.Unmarshal(fields[field], &question) != nil || strings.TrimSpace(question) == "" {
			return ToolResult{Failed: true, Text: "error: " + lang.Say("%s에 질문이 필요함", field)}, nil
		}
		delete(fields, field)
		args, err := json.Marshal(fields)
		if err != nil {
			return ToolResult{}, err
		}
		if out, err := permit(ctx, args); err != nil || out != "" {
			return ToolResult{Text: out, Failed: out != "", Denied: out != ""}, err
		}
		output, _ := c.call(ctx, s, name, args)
		text, err := s.Tools.ExternalMCP(ctx, question, output)
		if err != nil {
			return ToolResult{Failed: true, Text: "error: " + lang.Say("외부 자료를 읽지 못함: %s", err)}, nil
		}
		return ToolResult{Text: text}, nil
	}}
}

func questionSchema(raw json.RawMessage) (string, func() json.RawMessage, error) {
	var source map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&source); err != nil || source == nil {
		return "", nil, lang.Errorf("MCP 입력 스키마에 객체가 필요함")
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
	schema["properties"] = props
	required, _ := schema["required"].([]string)
	schema["required"] = append(required, key)
	return key, func() json.RawMessage {
		props[key] = map[string]string{"type": "string", "description": lang.Say("외부 출력에서 웹 읽기 모델이 확인할 질문")}
		data, _ := json.Marshal(schema)
		return data
	}, nil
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
		text.WriteString(lang.Say("이미지 %d개", images))
	}
	return text.String()
}
