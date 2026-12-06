package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func (c *mcpServer) harness(s *conversation, name string, spec codex.ToolSpec) (HarnessTool, error) {
	if !c.external {
		return HarnessTool{ToolSpec: spec, Run: func(ctx context.Context, args json.RawMessage) (string, Reason, error) {
			formatted, err := s.Tools.Executor.FormatOutput([]byte(c.call(ctx, s, name, args)))
			if err != nil {
				return "error: " + err.Error(), "", nil
			}
			return string(formatted), "", nil
		}}, nil
	}
	field, schema, err := questionSchema(spec.Parameters)
	if err != nil {
		return HarnessTool{}, err
	}
	spec.Parameters = schema
	return HarnessTool{ToolSpec: spec, Verbatim: true, Run: func(ctx context.Context, args json.RawMessage) (string, Reason, error) {
		if s.Tools.ExternalMCP == nil {
			return "error: 외부 자료를 읽지 못함: provider: roles.reader 설정 없음", "", nil
		}
		var fields map[string]json.RawMessage
		var question string
		if json.Unmarshal(args, &fields) != nil || json.Unmarshal(fields[field], &question) != nil || strings.TrimSpace(question) == "" {
			return "error: " + field + "에 질문이 필요함", "", nil
		}
		delete(fields, field)
		args, err := json.Marshal(fields)
		if err != nil {
			return "", "", err
		}
		output := c.call(ctx, s, name, args)
		text, err := s.Tools.ExternalMCP(ctx, question, output)
		if err != nil {
			return "error: 외부 자료를 읽지 못함: " + err.Error(), "", nil
		}
		return text, "", nil
	}}, nil
}

func questionSchema(raw json.RawMessage) (string, json.RawMessage, error) {
	var schema map[string]json.RawMessage
	if err := json.Unmarshal(raw, &schema); err != nil || schema == nil {
		return "", nil, errors.New("MCP 입력 스키마에 객체가 필요함")
	}
	props := map[string]json.RawMessage{}
	var required []string
	if data := schema["properties"]; data != nil {
		if err := json.Unmarshal(data, &props); err != nil || props == nil {
			return "", nil, errors.New("MCP properties에 객체가 필요함")
		}
	}
	if data := schema["required"]; data != nil {
		if err := json.Unmarshal(data, &required); err != nil {
			return "", nil, err
		}
	}
	key := "question"
	for props[key] != nil {
		key = "theora_" + key
	}
	props[key] = json.RawMessage(`{"type":"string","description":"외부 출력에서 읽는 모델이 확인할 질문"}`)
	schema["properties"], _ = json.Marshal(props)
	schema["required"], _ = json.Marshal(append(required, key))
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
