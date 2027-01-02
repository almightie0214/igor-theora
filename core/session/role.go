package session

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type Tools struct {
	ExternalMCP  func(ctx context.Context, question, output string) (string, error)
	OpenExecutor func() (Executor, error)
	MCP          map[string]config.MCPServer
	// CheckMCP tells why a server the session opened may not be called now. It is asked before every request and call.
	CheckMCP      func(name string, opened config.MCPServer) error
	RefreshMCP    func(name string) bool // whether to request a fresh tool list before the next model request
	MCPProgress   func(string)           // May be called concurrently by starting servers.
	Review        bool
	Findings      []Finding // Assigned to the implementer, or supplied as the reviewer's previous findings.
	CauseFindings []Finding // Fixed findings the cause checker must verify.
	Stall         time.Duration
	Harness       []HarnessTool
	// Missing answers for the tools that the assistant had when the transcript began and Harness has not. It goes on
	// seeing them, so that what the model keeps of the conversation still holds. Without it they are gone.
	Missing func(context.Context, json.RawMessage) (ToolResult, error)
}

type ToolResult struct {
	Denied          bool // Permission was refused, not an error from a tool that ran.
	Failed          bool
	Text            string
	End             Reason
	InstructionFrom string      // Set by the harness only when a sender actually supplied this output.
	Picture         []byte      // A JPEG that goes with the text.
	PDF             *codex.File // One that goes with the text.
}

type HarnessTool struct {
	codex.ToolSpec
	questionSchema func() json.RawMessage // External MCP question in the current language.
	Verbatim       bool                   // Keep the output parseable when it carries structured data.
	Leaves         bool                   // It only reads, so words to be heard now end it.
	// Model-correctable errors belong in the output. An error ends the session.
	Run func(context.Context, json.RawMessage) (ToolResult, error)
}

// Keep work planning consistent across direct chat and Task sessions.
var queryGuidance = lang.Load("query.md")
var workGuidance = lang.Load("work.md")

func workspaceTools() []tool {
	return []tool{shell(), shellOutput(), shellStop(), sourceRead(), searchSource(), writeFile(), sourceEdit(), recall()}
}

func assistantTools() []tool {
	builtins := workspaceTools()
	builtins[0].optional = append(builtins[0].optional, "writes")
	builtins[0].description += lang.Say(" 격리 모드의 셸은 작업 폴더(dir)가 속한 git 저장소 전체, 저장소 밖이면 그 폴더 바로 아래 새로 만드는 것과 그 안에만 쓸 수 있다. 다른 곳에 쓰려면 그곳을 dir로 준다. 저장소의 Git 설정·훅은 바꾸지 못하니 필요하면 사용자에게 부탁한다. 묻기 모드에서는 아무 파일도 쓸 수 없는 곳에서 돌 수 있다. 파일을 바꿔야 하는 명령만 writes를 true로 부른다. 사람이 허락하면 쓸 수 있는 곳에서 돈다. 다른 모드에서는 writes를 줄 필요가 없다.")

	return builtins
}

func (tools Tools) forRole(role string) ([]tool, error) {
	var builtins []tool
	switch role {
	case "assistant":
		builtins = assistantTools()
	case "implementer":
		reporting := report()
		reporting.optional = []string{"dispositions"}
		builtins = append(workspaceTools(), reporting)
		builtins[0].optional = append(builtins[0].optional, "verify")
		builtins[0].description += lang.Say(" Set verify=true for reproducible checks to share command, directory and exit with later pieces and the review model. Omit for secrets.")
	case "reviewer":
		builtins = reviewerTools(false)
	case "reader":
		// All reader capabilities come from the harness.
	case "orchestrator":
		builtins = []tool{recall()}
	default:
		return nil, fmt.Errorf("unknown session role %q", role)
	}
	return builtins, tools.validateNames(role)
}

func (tools Tools) validateRole(role string) error {
	if len(tools.MCP) > 0 && role != "implementer" && role != "assistant" {
		return fmt.Errorf("MCP requires an implementer or assistant session")
	}
	if tools.ExternalMCP != nil && role != "assistant" {
		return lang.Errorf("외부 MCP 경유는 assistant 역할에서만 사용 가능")
	}
	if (role == "orchestrator" || role == "reader") != (tools.OpenExecutor == nil) {
		return fmt.Errorf("invalid executor for role %q", role)
	}
	return nil
}

func (tools Tools) validateNames(role string) error {
	names := map[string]bool{report().name: true}
	for _, t := range workspaceTools() {
		names[t.name] = true
	}
	for _, h := range tools.Harness {
		if h.Builtin != "" {
			if role != "reader" || h.Builtin != "web_search" || names[h.Builtin] || h.Run != nil || h.Name != "" {
				return lang.Errorf("잘못된 내장 도구 %q", h.Builtin)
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
		if h.questionSchema != nil {
			h.Parameters = h.questionSchema()
		}
		specs = append(specs, h.ToolSpec)
	}
	return specs
}

// Aid is what a permission check can learn of a call beyond its arguments.
type Aid struct {
	// Read runs the read tool, for a shell command that only prints a file.
	Read func(path string) (string, bool)
	// Change is what a file tool would do to its file. It gives nil when that cannot be told.
	Change func(context.Context) *linediff.Change
	// Agent runs the call by itself, with its own tools and outside Theora's sandbox. It is empty for a call Theora runs.
	Agent codex.Provider
}

// Ask is a call to decide about before it runs.
type Ask struct {
	Call codex.Item
	Aid
}

func (s *conversation) permitOne(ctx context.Context, call codex.Item, aid Aid) (string, error) {
	refused, err := s.Permit(ctx, []Ask{{call, aid}})
	if err != nil {
		return "", err
	}
	return refused[0].Text, nil
}

// permitTools gives the refusals of calls that run together, empty for one that may run.
func (s *conversation) permitTools(ctx context.Context, calls []codex.Item) ([]ToolResult, error) {
	refused := make([]ToolResult, len(calls))
	if s.Role != "assistant" {
		return refused, ctx.Err()
	}
	if s.Permit == nil {
		return []ToolResult{{Failed: true, Text: "error: " + lang.Say("허락 판단이 설정되지 않음")}}, nil
	}
	// MCP checks the arguments delivered to the server after extracting the reader question.
	if strings.HasPrefix(calls[0].Name, "mcp__") {
		return refused, ctx.Err()
	}
	asks := make([]Ask, len(calls))
	for i, call := range calls {
		asks[i].Call = call
		switch call.Name {
		case "write", "edit":
			asks[i].Change = func(ctx context.Context) *linediff.Change { return s.plannedChange(ctx, call) }
		case "shell":
			if _, err := s.builtinArgs(call); err != nil {
				return []ToolResult{{Failed: true, Text: "error: " + err.Error()}}, nil
			}
			e, err := s.Tools.OpenExecutor()
			if err != nil {
				return nil, err
			}
			asks[i].Read = func(path string) (string, bool) {
				text, err := s.read(e, path, 0, 0)
				if err != nil {
					return "error: " + err.Error(), true
				}
				return text, false
			}
		}
	}
	refused, err := s.Permit(ctx, asks)
	if err == nil {
		err = ctx.Err()
	}
	return refused, err
}

func (s *conversation) execute(ctx context.Context, call codex.Item) (ToolResult, *Report, error) {
	for _, h := range s.Tools.Harness {
		if h.Run != nil && h.Name == call.Name {
			args := json.RawMessage(call.Arguments)
			if !json.Valid(args) {
				return ToolResult{Failed: true, Text: "error: " + lang.Say("invalid JSON arguments")}, nil, nil
			}
			output, err := s.runHarness(ctx, h, args)
			if err == nil {
				s.addMedia(call.Name, &output)
			}
			return output, nil, err
		}
	}
	return s.executeBuiltin(ctx, call)
}

func (s *conversation) runHarness(ctx context.Context, h HarnessTool, args json.RawMessage) (ToolResult, error) {
	if !h.Leaves {
		return h.Run(ctx, args)
	}
	reading, left := s.hurry.during(ctx)
	output, err := h.Run(reading, args)
	if left() && (err != nil || output.Failed) {
		return unheard(), nil
	}
	return output, err
}

func reviewerTools(background bool) []tool {
	command := shell()
	command.description = lang.Say("Run a %s command in the read-only review workspace. Pass multi-line probe scripts via stdin (e.g. command \"python -\" with stdin). Use read and search for file inspection. Run only newly added or updated targeted tests not covered by checks and short focused counterexample probes. Do not run unrelated test directories, full repository suites, or slow --doctest-modules sweeps outside checks. Commands run in the foreground default to a 180-second timeout; an explicit timeout_seconds overrides it (0 disables the timeout).", sandbox.ShellName)
	reporting := tool{"report", lang.Say("Report findings or cause checks as requested in the current review turn."), nil, []string{"findings", "checks"}}
	if background {
		return []tool{command, shellOutput(), shellStop(), sourceRead(), searchSource(), recall(), reporting}
	}
	command.optional = []string{"dir", "env", "timeout_seconds", "stdin"}
	return []tool{command, sourceRead(), searchSource(), recall(), reporting}
}
