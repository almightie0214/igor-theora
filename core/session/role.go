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
	Failed          bool
	Text            string
	End             Reason
	InstructionFrom string // Set by the harness only when a sender actually supplied this output.
	Picture         []byte // A JPEG that goes with the text.
}

type HarnessTool struct {
	codex.ToolSpec
	Verbatim bool // Keep the output parseable when it carries structured data.
	// Model-correctable errors belong in the output. An error ends the session.
	Run func(context.Context, json.RawMessage) (ToolResult, error)
}

// Keep work planning consistent across direct chat and Task sessions.
const queryGuidance = `## 파일 조사
- 파일 읽기·검색·편집은 read·search·edit를 사용한다. shell의 cat·sed·grep이나 Python 파일 재작성으로 대신하지 않는다.
- 확인할 동작과 가장 가까운 코드와 테스트부터 찾는다. 이미 얻은 근거를 재사용하고 변경됐거나 판단에 부족한 부분만 다시 확인한다.
- 큰 파일은 search로 위치를 찾는다. 앞뒤 줄이 필요하면 context_lines를 지정한다. 결과로 충분하면 다시 읽지 않는다.
- 필요한 연속 구간은 잘게 쪼개지 말고 한 번의 read(최대 600줄)로 읽는다. 서로 독립적인 read·search는 반드시 한 응답에 모두 묶어 호출한다.`

const workGuidance = queryGuidance + `
## 편집과 검증
- 앞선 결과가 없어도 결정할 수 있는 작업은 도구 종류나 파일이 달라도 한 응답에 모두 묶어 호출한다. 독립적인 파일 읽기·편집·검사를 한 응답당 하나씩 나눠 왕복하지 않는다. 결과에 따라 내용이나 실행 여부가 달라지는 작업만 기다린다.
- 같은 파일의 짧고 고유한 교체는 edit의 edits로 묶는다. 긴 원문을 바꿀 때는 read나 search로 확인한 한 파일의 범위 안에서 read_id와 patch로 바뀔 줄만 보낸다. 짧은 교체를 위해 줄 번호만 다시 얻을 필요는 없다.
- 여러 줄짜리 검사·조사 스크립트는 임시 파일을 썼다 지우지 말고 shell의 stdin으로 바로 실행한다(예: command "python -" + stdin).
- 테스트와 명령은 기본적으로 종료까지 기다리는 포그라운드 shell로 실행한다. 대상 테스트와 필수 회귀 검사가 모두 통과해 충분한 근거를 얻었으면 중복 검사를 되풀이하지 않고 마무리한다. 오래 걸릴 검사와 독립적인 일이 함께 있을 때만 background로 시작하고, 완료 결과는 다음 요청에 자동 전달되므로 기다리기 위해 shell_output을 반복 호출하지 않는다. 검사 중인 파일을 바꾸기 전에는 종료를 확인한다.`

var workspaceTools = []tool{shell, shellOutput, shellStop, sourceRead, searchSource, writeFile, sourceEdit, recall}

func (tools Tools) forRole(role string) ([]tool, error) {
	var builtins []tool
	switch role {
	case "assistant":
		builtins = slices.Clone(workspaceTools)
		builtins[0].optional = append(slices.Clip(shell.optional), "writes")
		builtins[0].description += " 격리 모드의 셸은 작업 폴더(dir)가 속한 git 저장소 전체, 저장소 밖이면 그 폴더 바로 아래 새로 만드는 것과 그 안에만 쓸 수 있다. 다른 곳에 쓰려면 그곳을 dir로 준다. 저장소의 Git 설정·훅은 바꾸지 못하니 필요하면 사용자에게 부탁한다. 묻기 모드에서는 아무 파일도 쓸 수 없는 곳에서 돌 수 있다. 파일을 바꿔야 하는 명령만 writes를 true로 부른다. 사람이 허락하면 쓸 수 있는 곳에서 돈다. 다른 모드에서는 writes를 줄 필요가 없다."
	case "implementer":
		reporting := report
		reporting.optional = []string{"dispositions"}
		builtins = append(slices.Clip(workspaceTools), reporting)
		builtins[0].optional = append(slices.Clip(shell.optional), "verify")
		builtins[0].description += " Set verify=true for reproducible checks to share command, directory and exit with later pieces and the reviewer. Omit for secrets."
	case "reviewer":
		builtins = reviewerTools(false)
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
	names := map[string]bool{report.name: true}
	for _, t := range workspaceTools {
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
		return []ToolResult{{Failed: true, Text: "error: " + lang.Say("대화 권한 판정이 설정되지 않음")}}, nil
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
				text, err := s.read(e, path)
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
			output, err := h.Run(ctx, args)
			if err == nil && output.Picture != nil {
				if wrong := s.addImage(call.Name, "jpeg", output.Picture); wrong != nil {
					output.Text += "\nerror: " + wrong.Error()
				}
			}
			return output, nil, err
		}
	}
	return s.executeBuiltin(ctx, call)
}

func reviewerTools(background bool) []tool {
	command := shell
	command.description = "Run a " + sandbox.ShellName + " command in the read-only review workspace. Pass multi-line probe scripts via stdin (e.g. command \"python -\" with stdin). Use read and search for file inspection. Run only newly added or updated targeted tests not covered by checks and short focused counterexample probes. Do not run unrelated test directories, full repository suites, or slow --doctest-modules sweeps outside checks. Commands default to a 180-second timeout; an explicit timeout_seconds overrides it (0 disables the timeout)."
	command.optional = []string{"dir", "env", "timeout_seconds", "stdin"}
	reporting := tool{"report", "Report findings or cause checks as requested in the current review turn.", nil, []string{"findings", "checks"}}
	if background {
		command.optional = shell.optional
		return []tool{command, shellOutput, shellStop, sourceRead, searchSource, recall, reporting}
	}
	return []tool{command, sourceRead, searchSource, recall, reporting}
}
