package session

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

type Tools struct {
	Executor    Executor
	MCP         map[string]config.MCPServer
	MCPProgress func(string) // May be called concurrently by starting servers.
	Acceptance  bool
	Stall       time.Duration
	Harness     []HarnessTool
}

type HarnessTool struct {
	codex.ToolSpec
	// Model-correctable errors belong in the output. An error ends the session.
	Run func(context.Context, json.RawMessage) (string, Reason, error)
}

var implementerTools = []tool{shell, shellOutput, shellStop, readFile, writeFile, editFile, recall}

func (tools Tools) forRole(role string) ([]tool, error) {
	var builtins []tool
	switch role {
	case "assistant":
		if tools.Acceptance {
			return nil, fmt.Errorf("인수 테스트는 구현자 세션에서만 사용 가능")
		}
		builtins = implementerTools
	case "implementer":
		reporting := report
		if tools.Acceptance {
			reporting.optional = []string{"command"}
		}
		builtins = append(slices.Clip(implementerTools), reporting)
	case "reviewer":
		foreground := shell
		foreground.optional = []string{"dir", "env", "timeout_seconds"}
		builtins = []tool{foreground, readFile, recall, report}
	case "orchestrator":
		builtins = []tool{recall}
	default:
		return nil, fmt.Errorf("unknown session role %q", role)
	}
	if err := tools.validateRole(role); err != nil {
		return nil, err
	}
	return builtins, tools.validateNames()
}

func (tools Tools) validateRole(role string) error {
	if (tools.Acceptance || len(tools.MCP) > 0) && role != "implementer" && role != "assistant" {
		return fmt.Errorf("acceptance tools or MCP require an implementer or assistant session")
	}
	if (role == "orchestrator") != (tools.Executor == nil) {
		return fmt.Errorf("invalid executor for role %q", role)
	}
	return nil
}

func (tools Tools) validateNames() error {
	names := map[string]bool{report.name: true}
	for _, t := range implementerTools {
		names[t.name] = true
	}
	for _, h := range tools.Harness {
		if names[h.Name] {
			return fmt.Errorf("duplicate tool name %q", h.Name)
		}
		if strings.TrimSpace(h.Name) == "" || h.Run == nil || !json.Valid(h.Parameters) {
			return fmt.Errorf("invalid harness tool %q", h.Name)
		}
		names[h.Name] = true
	}
	return nil
}

func (s *conversation) execute(ctx context.Context, call codex.Item) (string, *Report, Reason, error) {
	if s.Role == "assistant" {
		if s.Permit == nil {
			return "error: 대화 권한 판정이 설정되지 않음", nil, "", nil
		}
		out, err := s.Permit(ctx, call)
		if out != "" || err != nil {
			return out, nil, "", err
		}
		if err := ctx.Err(); err != nil {
			return "", nil, "", err
		}
	}
	for _, h := range s.Tools.Harness {
		if h.Name == call.Name {
			args := json.RawMessage(call.Arguments)
			if !json.Valid(args) {
				return "error: invalid JSON arguments", nil, "", nil
			}
			output, reason, err := h.Run(ctx, args)
			return output, nil, reason, err
		}
	}
	output, r := s.builtin(ctx, call)
	if r != nil {
		return output, r, Reported, nil
	}
	return output, nil, "", nil
}
