package session

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/agentcli"
	"github.com/almightie0214/igor-theora/core/codex"
)

func (s *conversation) hostTools() []codex.ToolSpec {
	var tools []codex.ToolSpec
	for _, t := range s.head.Tools {
		switch t.Name {
		case "", "shell", "shell_output", "shell_stop", "read", "search", "edit", "write":
			continue
		}
		if s.Role == "reader" && t.Name != "result" && t.Name != "fetch" {
			continue
		}
		tools = append(tools, t)
	}
	return tools
}

type agentTurn struct {
	*conversation
	ctx   context.Context
	dir   string
	tools []codex.ToolSpec
	// A reviewer report is not authoritative until the candidate is checked.
	verdict *codex.Item
	err     error
}

func (s *conversation) runCLI(ctx context.Context, cmd agentcli.Command, req *codex.Request) (resp codex.Response, err error) {
	dir, finish, err := s.agentDir(ctx)
	if err != nil {
		return resp, err
	}
	a := agentTurn{conversation: s, ctx: ctx, dir: dir, tools: s.hostTools()}
	start := len(s.tail)
	turn := agentcli.Turn{Request: *req, Dir: dir, Worker: s.Worker, Stall: s.Tools.Stall, Tools: a.tools, Invoke: a.invoke, Permit: a.permission, Observe: a.observeNative}
	if req.Destination == s.pin && s.external != "" && cmd.Revision == s.externalRevision && start > s.externalTail {
		turn.Resume = s.external
		turn.NewItems = start - s.externalTail
	}
	s.external = ""
	turn.Request.Instructions += "\nTheora 역할: " + s.Role + ". 고유 도구는 theora MCP로 호출하세요. 내장 도구는 에이전트 자체 격리와 권한 승인을 따릅니다."
	resp, err = cmd.Run(ctx, turn)
	if e := finish(); e != nil {
		return resp, fmt.Errorf("CLI 작업 폴더 검증·정리 실패: %s: %w", dir, e)
	}
	if a.err != nil {
		return resp, a.err
	}
	if a.verdict != nil && err == nil {
		call := *a.verdict
		a.start(call)
		completed := s.nextBatch(ctx, []codex.Item{call}, false)
		s.cliEnd.Report, s.cliEnd.Reason, err = s.finishCall(ctx, call, &completed[0], false)
	}
	if err != nil && s.cliEnd.Reason != "" {
		return resp, fmt.Errorf("종료 보고 후 에이전트 오류: %v", err)
	}
	if err != nil && start < len(s.tail) {
		// A rejected agent may already have invoked non-idempotent host tools.
		req.Items = slices.Concat(req.Items, s.tail[start:])
		s.record(Event{Request: req})
	}
	return resp, err
}
func (a *agentTurn) start(call codex.Item) {
	a.idle = 0
	a.appendItem("agent_call", call)
	if a.log.err == nil {
		a.record(Event{Item: &call, Offset: a.log.ends[a.ids[len(a.ids)-1]-1]})
	}
}
func (a *agentTurn) invoke(name, args string) (string, error) {
	if a.cliEnd.Reason != "" || a.err != nil || a.verdict != nil {
		return "error: 종료된 세션", nil
	}
	call := codex.Item{Kind: "function_call", CallID: "call_" + rand.Text(), Name: name, Arguments: args}
	if name == "report" && a.Role == "reviewer" {
		result, _, err := a.execute(a.ctx, call)
		if result.End == Reported {
			a.verdict = &call
			return result.Text, err
		}
	}
	a.start(call)
	if a.log.err != nil {
		return "", a.log.err
	}
	batch := a.nextBatch(a.ctx, []codex.Item{call}, false)
	a.cliEnd.Report, a.cliEnd.Reason, a.err = a.finishCall(a.ctx, call, &batch[0], false)
	return batch[0].result.Text, a.err
}
func (a *agentTurn) observeNative(t agentcli.ToolCall, output string) error {
	if a.ctx.Err() != nil {
		return a.ctx.Err()
	}
	args := cmp.Or(string(t.RawInput), "{}")
	name := cmp.Or(t.Kind, "other")
	call := codex.Item{Kind: "function_call", CallID: "call_" + rand.Text(), Name: "agent_" + name, Arguments: args}
	a.start(call)
	if t.Status == "completed" && slices.Contains([]string{"edit", "write", "move", "delete"}, name) {
		if path := toolPath(t); path != "" {
			a.recordChange(path)
		}
	}
	result := toolRun{result: ToolResult{Text: output}, work: a.work}
	_, _, err := a.finishCall(a.ctx, call, &result, false)
	return err
}

func toolPath(t agentcli.ToolCall) string {
	var args struct {
		Path     string
		FilePath string `json:"file_path"`
		File     string `json:"filePath"`
	}
	json.Unmarshal(t.RawInput, &args)
	path := cmp.Or(args.Path, args.FilePath, args.File)
	if path == "" && len(t.Locations) > 0 {
		path = t.Locations[0].Path
	}
	if path == "" && len(t.Content) > 0 {
		path = t.Content[0].Path
	}
	return path
}
func (a *agentTurn) permission(t agentcli.ToolCall) (bool, error) {
	if a.cliEnd.Reason != "" || a.err != nil || a.verdict != nil || a.Role == "reader" {
		return false, nil
	}
	if t.Kind == "other" || t.Kind == "mcp" {
		for _, tool := range a.tools {
			if t.Title == "mcp__theora__"+tool.Name || t.Title == "theora/"+tool.Name {
				return true, nil
			}
		}
	}
	if a.Role == "orchestrator" {
		return false, nil
	}
	return a.nativePermission(t)
}

type nativeArgs struct {
	Command, Dir, Cwd string
	Env               json.RawMessage
}

func (a *agentTurn) nativePermission(t agentcli.ToolCall) (bool, error) {
	var args nativeArgs
	if len(t.RawInput) > 0 && json.Unmarshal(t.RawInput, &args) != nil {
		return false, nil
	}
	name := strings.ToLower(t.Kind)
	switch name {
	case "read", "search":
		name = "read"
	case "edit", "write", "delete", "move":
		name = "write"
	case "execute", "shell", "bash":
		name = "shell"
	default:
		return false, nil
	}
	if args.Command != "" && name != "shell" || args.Dir != "" && args.Cwd != "" && args.Dir != args.Cwd {
		return false, nil
	}
	return a.checkNative(t, name, args)
}

// Reject ambiguous multi-file calls; a single card must cover every target.
func singlePath(t agentcli.ToolCall, path string) bool {
	for _, loc := range t.Locations {
		if loc.Path != path {
			return false
		}
	}
	for _, part := range t.Content {
		if part.Path != "" && part.Path != path {
			return false
		}
	}
	var raw struct {
		Path     string
		FilePath string `json:"file_path"`
		File     string `json:"filePath"`
	}
	json.Unmarshal(t.RawInput, &raw)
	for _, p := range []string{raw.Path, raw.FilePath, raw.File} {
		if p != "" && p != path {
			return false
		}
	}
	return true
}

func (a *agentTurn) checkNative(t agentcli.ToolCall, name string, args nativeArgs) (bool, error) {
	path := toolPath(t)
	dir := cmp.Or(args.Dir, args.Cwd)
	if name == "shell" && strings.TrimSpace(args.Command) == "" || name != "shell" && path == "" {
		return false, nil
	}
	if strings.EqualFold(t.Kind, "move") || !singlePath(t, path) {
		return false, nil
	}
	if a.Role != "assistant" {
		if name == "shell" {
			return a.Role == "implementer" && args.Env == nil && localPath(a.dir, cmp.Or(dir, ".")) && safeCommand(args.Command), nil
		}
		return (name == "read" || a.Role == "implementer") && localPath(a.dir, path), nil
	}
	return a.permitAssistant(name, path, dir, args)
}

func (a *agentTurn) permitAssistant(name, path, dir string, args nativeArgs) (bool, error) {
	if a.Permit == nil {
		return false, nil
	}
	params := map[string]any{"path": path}
	if name == "shell" {
		params = map[string]any{"dir": dir, "command": args.Command}
		if args.Env != nil {
			params["env"] = args.Env
		}
	}
	data, err := json.Marshal(params)
	if err != nil {
		return false, err
	}
	out, err := a.Permit(a.ctx, codex.Item{Kind: "function_call", Name: name, Arguments: string(data)}, nil)
	if err != nil || out != "" {
		return false, err
	}
	if name != "read" && a.BeforeNativeChange != nil {
		if err = a.BeforeNativeChange(a.ctx); err != nil {
			return false, errors.Join(errors.New("변경 전 백업 실패"), err)
		}
	}
	return true, nil
}
