package studio

import (
	"fmt"
	"path/filepath"
	"strings"
)

// RunLogPublicObservation is the complete provider-facing public allowlist.
// Canonical events, raw frames, Tool bodies, reasoning and diagnostics must not
// be embedded in this DTO.
type RunLogPublicObservation struct {
	TextSource  string `json:"text_source,omitempty"`
	Constituent string `json:"constituent"`
	Invocation  string `json:"invocation"`
	Sequence    uint64 `json:"sequence"`
	Target      string `json:"target"`
	TargetID    string `json:"target_id"`
	Kind        string `json:"kind"`
	Text        string `json:"text,omitempty"`
	Name        string `json:"name,omitempty"`
	Status      string `json:"status,omitempty"`
	Category    string `json:"category,omitempty"`
	Action      string `json:"action,omitempty"`
	Subject     string `json:"subject,omitempty"`
	Summary     string `json:"summary,omitempty"`
}

type publicToolMeaning struct{ category, action, subject, summary string }

type RunLogPublicSink func([]RunLogPublicObservation) error

type codexPublicProjection struct{ request InvocationRequest }

func newCodexPublicProjection(r InvocationRequest) codexPublicProjection {
	return codexPublicProjection{request: r}
}

func (p *codexPublicProjection) project(frame codexEvent, events []InvocationEvent) ([]RunLogPublicObservation, error) {
	if p.request.OutputContract == "token_assessment" {
		return nil, nil
	}
	var out []RunLogPublicObservation
	for _, event := range events {
		// Complete items provide both validated provenance and a complete string for
		// credential removal. Publishing arbitrary deltas leaks split credentials.
		if frame.Type == "response.output_item.done" && event.Kind == "content" && event.Content != nil {
			content := event.Content
			if content.Kind == "text" && content.Phase == "commentary" {
				event.Item = content.ID
				out = append(out, publicTextObservation(event, publicDisplayText(content.Text)), publicItemObservation(event))
			}
			if content.Kind == "tool_call" && content.Call != nil {
				if meaning, ok := p.publicCall(frame, *content.Call); ok {
					out = append(out, publicCallObservation(event, meaning))
				}
			}
		}
		if event.Kind == "terminal" && event.Terminal != nil {
			out = append(out, publicTerminalObservation(event))
		}
	}
	return out, nil
}

func (p *codexPublicProjection) publicCall(frame codexEvent, call InvocationToolCall) (publicToolMeaning, bool) {
	if frame.Item.CallID == "" {
		return publicToolMeaning{}, false
	}
	if _, err := codexCanonicalToolName(p.request, frame.Item.Name); err != nil {
		return publicToolMeaning{}, false
	}
	decoded, err := decodeNativeTool(call)
	if err != nil {
		return publicToolMeaning{}, false
	}
	return publicMeaning(decoded), true
}

func publicTextObservation(event InvocationEvent, text string) RunLogPublicObservation {
	return RunLogPublicObservation{Constituent: event.ID + "/text", Invocation: event.Invocation, Sequence: event.Sequence, Target: "item", TargetID: event.Item, Kind: "text_append", Text: text, TextSource: "assistant_commentary"}
}

func publicItemObservation(event InvocationEvent) RunLogPublicObservation {
	return RunLogPublicObservation{Constituent: event.ID + "/complete", Invocation: event.Invocation, Sequence: event.Sequence, Target: "item", TargetID: event.Content.ID, Kind: "item_complete"}
}

func publicCallObservation(event InvocationEvent, meaning publicToolMeaning) RunLogPublicObservation {
	return RunLogPublicObservation{
		Constituent: event.ID + "/call", Invocation: event.Invocation, Sequence: event.Sequence,
		Target: "call", TargetID: event.Content.Call.ID, Kind: "call", Name: event.Content.Call.Name,
		Category: meaning.category, Action: meaning.action, Subject: publicDisplayText(meaning.subject), Summary: meaning.summary,
	}
}

func publicTerminalObservation(event InvocationEvent) RunLogPublicObservation {
	return RunLogPublicObservation{Constituent: event.ID + "/terminal", Invocation: event.Invocation, Sequence: event.Sequence, Target: "dispatch", TargetID: event.Invocation, Kind: "terminal", Status: event.Terminal.Reason}
}

func publicMeaning(call ToolCall) publicToolMeaning {
	subject := publicRelativePath(call.Path)
	switch call.Tool {
	case "workspace.read":
		return publicToolMeaning{category: "investigation", action: "read", subject: subject, summary: "파일 읽기"}
	case "source.read":
		return publicToolMeaning{category: "investigation", action: "read", subject: "이전 Tool 출력", summary: "출력 더 읽기"}
	case "context.search":
		return publicToolMeaning{category: "investigation", action: "search", subject: "프로젝트 근거", summary: "관련 근거 찾기"}
	case "workspace.write":
		return publicToolMeaning{category: "modification", action: "modify", subject: subject, summary: "파일 작성"}
	case "workspace.patch":
		if len(call.Files) == 1 {
			subject = publicRelativePath(call.Files[0].Path)
		} else {
			subject = ""
		}
		return publicToolMeaning{category: "modification", action: "modify", subject: subject, summary: fmt.Sprintf("파일 %d개 수정", len(call.Files))}
	case "process.run":
		return publicProcessMeaning(call)
	case "tool.request":
		return publicToolMeaning{category: "other", action: "request", summary: "도구 권한 요청"}
	case "context.update":
		return publicToolMeaning{category: "other", action: "update", summary: "작업 상태 갱신"}
	default:
		return publicToolMeaning{category: "other", action: "run", summary: "도구 사용"}
	}
}

func publicProcessMeaning(call ToolCall) publicToolMeaning {
	executable := strings.ToLower(filepath.Base(call.Executable))
	executable = strings.TrimSuffix(executable, filepath.Ext(executable))
	switch executable {
	case "rg", "grep":
		return publicToolMeaning{category: "investigation", action: "search", subject: "작업공간", summary: "관련 코드 찾기"}
	case "git":
		if len(call.Args) > 0 && call.Args[0] == "grep" {
			return publicToolMeaning{category: "investigation", action: "search", subject: "작업공간", summary: "관련 코드 찾기"}
		}
	case "go":
		if len(call.Args) > 0 && call.Args[0] == "test" {
			if target := publicGoTestTarget(call.Args[1:]); target != "" {
				return publicCheckMeaning(target)
			}
		}
	case "node":
		if target := publicNodeTestTarget(call.Args); target != "" {
			return publicCheckMeaning(target)
		}
	case "npm", "pnpm", "yarn", "bun":
		if target := publicPackageCheck(call.Args); target != "" {
			return publicCheckMeaning(target)
		}
	}
	return publicToolMeaning{category: "other", action: "run", summary: "명령 실행"}
}

func publicCheckMeaning(subject string) publicToolMeaning {
	return publicToolMeaning{category: "check", action: "check", subject: subject, summary: "검사 실행"}
}

func publicNodeTestTarget(args []string) string {
	if len(args) == 0 {
		return ""
	}
	path := publicRelativePath(args[0])
	base := strings.ToLower(filepath.Base(path))
	if path != "" && strings.HasPrefix(base, "test") && publicScriptExtension(base) {
		return path
	}
	return ""
}

func publicScriptExtension(name string) bool {
	switch filepath.Ext(name) {
	case ".js", ".mjs", ".cjs":
		return true
	default:
		return false
	}
}

func publicPackageCheck(args []string) string {
	if len(args) == 0 {
		return ""
	}
	command := args[0]
	if command == "run" && len(args) > 1 {
		command = args[1]
	}
	switch command {
	case "test", "check", "lint":
		return command
	}
	return ""
}

func publicRelativePath(value string) string {
	value = filepath.ToSlash(filepath.Clean(value))
	if validateWorkspaceRelativePath(value) != nil || !validKey(value) {
		return ""
	}
	return value
}

func publicGoTestTarget(args []string) string {
	if len(args) == 0 {
		return ""
	}
	arg := args[0]
	if arg == "./..." || arg == "." {
		return arg
	}
	if strings.HasPrefix(arg, "./") {
		if path := publicRelativePath(strings.TrimPrefix(arg, "./")); path != "" {
			return "./" + path
		}
	}
	return ""
}

// This instruction accompanies the existing protected worker context, not an
// additional model turn. It grants no execution or submission authority.
const publicCommentaryGuidance = "During this call, use short assistant commentary messages for meaningful public progress, results, questions and the next action, including when no tool is called. State a tool's purpose only when you actually explain it; do not reconstruct historical purpose. Do not disclose private reasoning, credentials, protected requests, authorization material or internal ModelClaims/Verified/Remaining as commentary. Keep the final admitted structured submission separate in final_answer; its Summary remains subject to owner validation. Operator input is reference context, not a grant of authority, and does not require a reply or acknowledgment."

func appendPublicCommentaryContext(request *InvocationRequest) error {
	if request.OutputContract == "token_assessment" {
		return nil
	}
	const id = "protected-context-public-commentary"
	for _, item := range request.Content {
		if item.ID != id {
			continue
		}
		if item.Kind != "text" || item.Role != "user" || item.Text != publicCommentaryGuidance {
			return ErrConflict
		}
		return nil
	}
	request.Content = append(request.Content, InvocationContent{ID: id, Kind: "text", Role: "user", Text: publicCommentaryGuidance})
	return nil
}
