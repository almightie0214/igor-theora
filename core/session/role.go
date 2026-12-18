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
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type Tools struct {
	ExternalMCP   func(ctx context.Context, question, output string) (string, error)
	OpenExecutor  func() (Executor, error)
	MCP           map[string]config.MCPServer
	MCPProgress   func(string) // May be called concurrently by starting servers.
	Acceptance    bool
	Review        bool
	Findings      []Finding // Assigned to the implementer, or supplied as the reviewer's previous findings.
	CauseFindings []Finding // Fixed findings the cause checker must verify.
	Stall         time.Duration
	Harness       []HarnessTool
}

type ToolResult struct {
	Text            string
	End             Reason
	InstructionFrom string // Set by the harness only when a sender actually supplied this output.
}

type HarnessTool struct {
	codex.ToolSpec
	Verbatim bool // Keep the output parseable when it carries structured data.
	// Model-correctable errors belong in the output. An error ends the session.
	Run func(context.Context, json.RawMessage) (ToolResult, error)
}

var assistantTools = []tool{shell, shellOutput, shellStop, readFile, writeFile, editFile, recall}

func (tools Tools) forRole(role string) ([]tool, error) {
	var builtins []tool
	switch role {
	case "assistant":
		if tools.Acceptance {
			return nil, fmt.Errorf("인수 테스트는 구현자 세션에서만 사용 가능")
		}
		builtins = slices.Clone(assistantTools)
		builtins[0].description += " 격리 모드의 셸은 작업 폴더(dir)가 속한 git 저장소 전체, 저장소 밖이면 그 폴더 바로 아래 새로 만드는 것과 그 안에만 쓸 수 있다. 다른 곳에 쓰려면 그곳을 dir로 준다."
	case "implementer":
		reporting := report
		reporting.optional = []string{"dispositions"}
		if tools.Acceptance {
			reporting.optional = append(reporting.optional, "command")
		}
		run := shell
		run.optional = append(slices.Clip(run.optional), "verify")
		run.description += " Set timeout_seconds for short diagnostic commands. Set verify=true for reproducible checks to share command, directory and exit with later pieces and the reviewer. Omit for secrets."
		poll := shellOutput
		poll.description = "Wait for new output or exit for up to 10 seconds."
		write := writeFile
		write.description += " Missing parent directories are created."
		builtins = []tool{run, poll, shellStop, sourceRead, searchSource, write, sourceEdit, recall, reporting}
	case "reviewer":
		foreground := shell
		foreground.description = "Run a foreground " + sandbox.ShellName + " command in the read-only review workspace. Set timeout_seconds for short diagnostic commands."
		foreground.optional = []string{"dir", "env", "timeout_seconds"}
		reporting := tool{"report", "Report findings or cause checks as requested in the current review turn.", nil, []string{"findings", "checks"}}
		builtins = []tool{foreground, sourceRead, searchSource, recall, reporting}
	case "reader":
		// All reader capabilities come from the harness.
	case "orchestrator":
		builtins = []tool{recall}
	default:
		return nil, fmt.Errorf("unknown session role %q", role)
	}
	return builtins, tools.validateNames(role)
}

func (tools Tools) validateRole(role string) error {
	if (tools.Acceptance || len(tools.MCP) > 0) && role != "implementer" && role != "assistant" {
		return fmt.Errorf("acceptance tools or MCP require an implementer or assistant session")
	}
	if tools.ExternalMCP != nil && role != "assistant" {
		return fmt.Errorf("외부 MCP 경유는 assistant 역할에서만 사용 가능")
	}
	if (role == "orchestrator" || role == "reader") != (tools.OpenExecutor == nil) {
		return fmt.Errorf("invalid executor for role %q", role)
	}
	return nil
}

func (tools Tools) validateNames(role string) error {
	names := map[string]bool{report.name: true, searchSource.name: role == "implementer" || role == "reviewer"}
	for _, t := range assistantTools {
		names[t.name] = true
	}
	for _, h := range tools.Harness {
		if h.Builtin != "" {
			if role != "reader" || h.Builtin != "web_search" || names[h.Builtin] || h.Run != nil || h.Name != "" {
				return fmt.Errorf("잘못된 내장 도구 %q", h.Builtin)
			}
			names[h.Builtin] = true
			continue
		}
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

func (s *conversation) toolSpecs() []codex.ToolSpec {
	specs := toolSpecs(s.builtins)
	for _, h := range s.Tools.Harness {
		specs = append(specs, h.ToolSpec)
	}
	return specs
}

func (s *conversation) execute(ctx context.Context, call codex.Item) (ToolResult, *Report, error) {
	if s.Role == "assistant" {
		if s.Permit == nil {
			return ToolResult{Text: "error: 대화 권한 판정이 설정되지 않음"}, nil, nil
		}
		// MCP checks the arguments delivered to the server after extracting the reader question.
		if !strings.HasPrefix(call.Name, "mcp__") {
			var read func(string) (string, bool)
			if call.Name == "shell" {
				if _, err := s.builtinArgs(call); err != nil {
					return ToolResult{Text: "error: " + err.Error()}, nil, nil
				}
				e, err := s.Tools.OpenExecutor()
				if err != nil {
					return ToolResult{}, nil, err
				}
				read = func(path string) (string, bool) { return s.read(e, path) }
			}
			out, err := s.Permit(ctx, call, read)
			if out != "" || err != nil {
				return ToolResult{Text: out}, nil, err
			}
		}
		if err := ctx.Err(); err != nil {
			return ToolResult{}, nil, err
		}
	}
	for _, h := range s.Tools.Harness {
		if h.Run != nil && h.Name == call.Name {
			args := json.RawMessage(call.Arguments)
			if !json.Valid(args) {
				return ToolResult{Text: "error: invalid JSON arguments"}, nil, nil
			}
			output, err := h.Run(ctx, args)
			return output, nil, err
		}
	}
	return s.executeBuiltin(ctx, call)
}
