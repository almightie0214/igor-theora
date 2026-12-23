package session

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agentcli"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
)

// CLICleanupError excludes model output, which can include external reader data.
func (e Event) CLICleanupError() error {
	if failure, ok := errors.AsType[*agentcli.CleanupError](e.Err); ok {
		return failure
	}
	return nil
}

func (s *conversation) hostTools(hostOnly bool) []codex.ToolSpec {
	var tools []codex.ToolSpec
	available := s.head.Tools
	if !hostOnly && s.Role == "reviewer" {
		available = s.toolSpecs()
	}
	for _, t := range available {
		switch t.Name {
		case "":
			continue
		case "shell", "shell_output", "shell_stop":
			if !hostOnly && s.Role != "implementer" && s.Role != "reviewer" {
				continue
			}
		case "read", "search", "edit", "write":
			if !hostOnly {
				continue
			}
		}
		if !hostOnly && s.Role == "reader" && t.Name != "result" && t.Name != "fetch" {
			continue
		}
		tools = append(tools, t)
	}
	return tools
}

type agentTurn struct {
	*conversation
	ctx      context.Context
	agent    codex.Provider
	dir      string
	tools    []codex.ToolSpec
	hostOnly bool
	// A reviewer report is not authoritative until the candidate is checked.
	verdict *codex.Item
	err     error
	// native gives each of the agent's own calls one id here, from its permission check to its record.
	native map[string]string
	asked  map[string]agentcli.ToolCall // its own calls as it asked permission for them
}

func (s *conversation) runCLI(ctx context.Context, cmd agentcli.Command, req *codex.Request) (resp codex.Response, err error) {
	dir, finish, err := s.agentDir(ctx)
	if err != nil {
		return resp, err
	}
	hostOnly := cmd.Provider.Isolation() == "theora-srt"
	if !hostOnly && s.Role == "reviewer" {
		before := s.builtins
		defer func() { s.builtins = before }()
		s.builtins = reviewerTools(true)
	}
	a := agentTurn{conversation: s, ctx: ctx, agent: cmd.Provider, dir: dir, tools: s.hostTools(hostOnly), hostOnly: hostOnly, native: map[string]string{}, asked: map[string]agentcli.ToolCall{}}
	start := len(s.tail)
	turn := a.turn(cmd, *req)
	resp, err = cmd.Run(ctx, turn)
	finished := finish()
	if failure, ok := errors.AsType[*agentcli.CleanupError](err); ok {
		return resp, errors.Join(failure, finished, a.err)
	}
	if finished != nil {
		return resp, lang.Errorf("CLI 작업 폴더 검증·정리 실패: %s: %w", dir, finished)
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
		return resp, lang.Errorf("종료 보고 후 에이전트 오류: %v", err)
	}
	if err != nil && start < len(s.tail) {
		// A rejected agent may already have invoked non-idempotent host tools.
		req.Items = slices.Concat(req.Items, s.tail[start:])
		s.record(Event{Request: req})
	}
	return resp, err
}

func (a *agentTurn) turn(cmd agentcli.Command, req codex.Request) agentcli.Turn {
	turn := agentcli.Turn{Request: req, Dir: a.dir, Worker: a.Worker, Stall: a.Tools.Stall, Tools: a.tools, Invoke: a.invoke, Permit: a.permission, Observe: a.observeNative, Said: a.said}
	if req.Destination == a.pin && a.external != "" && cmd.Revision == a.externalRevision && len(a.tail) > a.externalTail {
		turn.Resume = a.external
		turn.NewItems = len(a.tail) - a.externalTail
	}
	a.external = ""
	turn.Request.Instructions += "\nTheora 역할: " + a.Role
	if a.hostOnly {
		turn.Request.Instructions += ". 내장 도구는 꺼져 있습니다. 모든 도구를 theora MCP로 호출하세요."
	} else if a.Role == "implementer" || a.Role == "reviewer" {
		turn.Request.Instructions += ". Theora의 격리 정책으로 내장 셸 명령은 제한됩니다. 명령 실행·테스트·검증은 반드시 theora MCP의 shell을 사용하세요. 백그라운드 작업의 출력 확인과 중지도 같은 서버의 shell_output, shell_stop을 사용하세요. 고유 도구도 theora MCP로 호출하세요."
	} else {
		turn.Request.Instructions += ". 고유 도구는 theora MCP로 호출하세요. 내장 도구는 에이전트 자체 격리와 권한 승인을 따릅니다."
	}
	return turn
}

func (a *agentTurn) start(call codex.Item) {
	a.idle = 0
	a.appendItem("agent_call", call)
	if a.log.err == nil {
		a.record(Event{Item: &call, Offset: a.log.ends[a.ids[len(a.ids)-1]-1]})
	}
}

// said records the words the agent wrote before a tool call, in their place ahead of the call.
func (a *agentTurn) said(text string) error {
	if a.ctx.Err() != nil {
		return a.ctx.Err()
	}
	item := codex.Item{Kind: "message", Role: "assistant", Text: text}
	a.appendItem("agent_words", item)
	a.publishText(a.ids[len(a.ids)-1], item)
	return a.log.err
}

func (a *agentTurn) invoke(caller context.Context, name, args string) (agentcli.ToolResult, error) {
	if a.cliEnd.Reason != "" || a.err != nil || a.verdict != nil {
		return agentcli.ToolResult{Text: "error: 종료된 세션"}, nil
	}
	// The agent may stop waiting for a call (its own time limit or an interrupt). Stop the tool
	// then, so no card waits for an answer nobody will read, while the turn goes on.
	ctx, stop := context.WithCancel(a.ctx)
	defer stop()
	defer context.AfterFunc(caller, stop)()
	call := codex.Item{Kind: "function_call", CallID: "call_" + rand.Text(), Name: name, Arguments: args}
	if name == "report" && a.Role == "reviewer" {
		result, _, err := a.execute(ctx, call)
		if result.End == Reported {
			a.verdict = &call
			return agentcli.ToolResult{Text: result.Text}, err
		}
	}
	a.start(call)
	if a.log.err != nil {
		return agentcli.ToolResult{}, a.log.err
	}
	out := a.runCall(ctx, call)
	if a.err == nil && ctx.Err() == nil {
		a.err = a.arrived(&out)
	}
	return out, a.err
}

// runCall runs one call of the agent and records its output. ctx ends early when the agent left it.
func (a *agentTurn) runCall(ctx context.Context, call codex.Item) agentcli.ToolResult {
	batch := a.nextBatch(ctx, []codex.Item{call}, false)
	if ctx.Err() != nil && a.ctx.Err() == nil {
		// Record what the agent got: no result.
		batch[0].result, batch[0].report, batch[0].err, batch[0].image = ToolResult{Text: "error: 에이전트가 결과를 기다리지 않고 도구 호출을 끊음"}, nil, nil, nil
		batch[0].cut = true
	}
	a.cliEnd.Report, a.cliEnd.Reason, a.err = a.finishCall(a.ctx, call, &batch[0], false)
	out := agentcli.ToolResult{Text: batch[0].result.Text}
	if img := batch[0].image; img != nil && a.err == nil && ctx.Err() == nil {
		// MCP replies immediately, not at the next direct API tool batch.
		// Persist the same images now for resume and cross-provider handoff.
		out.Images = img.Images
		a.appendImages()
		a.err = a.log.err
	}
	return out
}

// arrived hands the agent what came while it works. A CLI agent runs a whole turn as one model
// request, so words taken only before each request would wait for the turn to end; each Theora
// tool result carries them instead, and the transcript records them at that point.
func (a *agentTurn) arrived(out *agentcli.ToolResult) error {
	if a.BeforeReceive == nil {
		return nil
	}
	pending, err := a.BeforeReceive()
	if err != nil || len(pending) == 0 {
		return err
	}
	for _, m := range pending {
		before := len(a.tail)
		a.appendMessage(m)
		if len(a.tail) == before {
			continue
		}
		label := "[작업 중에 사람이 보낸 말]"
		if m.From == "harness" {
			label = "[하네스 알림]"
		}
		out.Text += "\n\n" + label + "\n" + m.Text
		out.Images = append(out.Images, m.Images...)
		out.Files = append(out.Files, m.Files...)
	}
	a.record(Event{Received: true})
	return a.log.err
}

func (a *agentTurn) observeNative(t agentcli.ToolCall, output string) error {
	if a.ctx.Err() != nil {
		return a.ctx.Err()
	}
	if asked, ok := a.asked[t.ToolCallID]; ok {
		// The call the person sees and lets through is the one that was judged. Its end may leave out what was asked, or
		// repeat only what was announced before.
		delete(a.asked, t.ToolCallID)
		t.Kind = cmp.Or(asked.Kind, t.Kind)
		if len(asked.RawInput) > 0 {
			t.RawInput = asked.RawInput
		}
		if len(t.Locations) == 0 {
			t.Locations = asked.Locations
		}
	}
	args := cmp.Or(string(t.RawInput), "{}")
	name := cmp.Or(t.Kind, "other")
	call := codex.Item{Kind: "function_call", CallID: a.nativeID(t), Name: "agent_" + name, Arguments: args}
	delete(a.native, t.ToolCallID)
	a.start(call)
	if t.Status == "completed" && slices.Contains([]string{"edit", "write", "move", "delete"}, name) {
		// The native item contains the entire patch. A WorkFact represents one path.
		if paths := toolPaths(t); len(paths) == 1 {
			a.recordChange(paths[0])
		}
	}
	result := toolRun{result: ToolResult{Text: output}, work: a.work}
	if t.Status == "completed" {
		result.change = t.Change
	}
	if !t.Started.IsZero() {
		result.timing = &toolTiming{Start: t.Started, End: time.Now().UTC()}
	}
	_, _, err := a.finishCall(a.ctx, call, &result, false)
	return err
}

func (a *agentTurn) nativeID(t agentcli.ToolCall) string {
	if a.native[t.ToolCallID] == "" {
		a.native[t.ToolCallID] = "call_" + rand.Text()
	}
	return a.native[t.ToolCallID]
}

func toolPaths(t agentcli.ToolCall) []string {
	var args struct {
		Path            string
		FilePath        string `json:"file_path"`
		File            string `json:"filePath"`
		TargetFile      string
		TargetSnake     string `json:"target_file"`
		AbsolutePath    string
		AbsoluteSnake   string `json:"absolute_path"`
		DirectoryPath   string
		DirectorySnake  string `json:"directory_path"`
		SearchPath      string
		SearchPathSnake string `json:"search_path"`
		SearchDirectory string
		SearchDirSnake  string `json:"search_directory"`
		Directory       string
	}
	json.Unmarshal(t.RawInput, &args)
	var paths []string
	seen := map[string]bool{}
	add := func(path string) {
		if !seen[path] {
			seen[path] = true
			paths = append(paths, path)
		}
	}
	for _, path := range []string{
		args.Path, args.FilePath, args.File,
		args.TargetFile, args.TargetSnake,
		args.AbsolutePath, args.AbsoluteSnake,
		args.DirectoryPath, args.DirectorySnake,
		args.SearchPath, args.SearchPathSnake,
		args.SearchDirectory, args.SearchDirSnake,
		args.Directory,
	} {
		if path != "" {
			add(path)
		}
	}
	for _, loc := range t.Locations {
		add(loc.Path)
	}
	for _, part := range t.Content {
		if part.Path != "" || part.Type == "diff" {
			add(part.Path)
		}
	}
	return paths
}

func (a *agentTurn) permission(t agentcli.ToolCall) (bool, error) {
	if a.cliEnd.Reason != "" || a.err != nil || a.verdict != nil {
		return false, nil
	}
	// Permit dispatch to the authenticated MCP. nextBatch applies the role's
	// file and shell rules to the actual input exactly once before execution.
	if t.Kind == "other" || t.Kind == "mcp" {
		for _, tool := range a.tools {
			// The reader must never approve an ACP permission based on a display title.
			if t.HostTool == tool.Name || a.Role != "reader" && (t.Title == "mcp__theora__"+tool.Name || t.Title == "theora/"+tool.Name) {
				return true, nil
			}
		}
	}
	if a.hostOnly || a.Role == "orchestrator" || a.Role == "reader" {
		return false, nil
	}
	return a.nativePermission(t)
}

// nativeCall is what an agent CLI gave its own tool. args keeps all of it, with the command and the folder under the
// names Theora's shell has for them.
type nativeCall struct {
	command, dir string
	args         map[string]json.RawMessage
}

// readNative fails on a call that names two commands or two folders: which one runs cannot be told.
func readNative(input string) (c nativeCall, ok bool) {
	if input != "" && json.Unmarshal([]byte(input), &c.args) != nil {
		return c, false
	}
	take := func(names ...string) (found string, ok bool) {
		for key, value := range c.args {
			if !slices.Contains(names, strings.ToLower(strings.ReplaceAll(key, "_", ""))) {
				continue
			}
			var text string
			if json.Unmarshal(value, &text) != nil || found != "" && text != "" && found != text {
				return "", false
			}
			found = cmp.Or(found, text)
			delete(c.args, key)
		}
		return found, true
	}
	var one bool
	if c.command, ok = take("command", "commandline", "cmd"); ok {
		c.dir, one = take("dir", "cwd", "workingdirectory")
	}
	return c, ok && one
}

// shell writes the call as one of Theora's shell.
func (c nativeCall) shell() (string, error) {
	args := map[string]any{"command": c.command, "dir": c.dir}
	for key, value := range c.args {
		args[key] = value
	}
	data, err := json.Marshal(args)
	return string(data), err
}

// NativeShell writes what an agent CLI gave its own shell as the arguments of Theora's shell.
func NativeShell(input string) (string, error) {
	c, ok := readNative(input)
	if !ok {
		return "", errors.New("the call names no single command and folder")
	}
	return c.shell()
}

func (a *agentTurn) nativePermission(t agentcli.ToolCall) (bool, error) {
	if t.ToolCallID != "" {
		a.asked[t.ToolCallID] = t
	}
	call, ok := readNative(string(t.RawInput))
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
	if !ok || call.command != "" && name != "shell" {
		return false, nil
	}
	ok, err := a.checkNative(t, name, call)
	if ok && a.Role == "assistant" && name != "read" && a.BeforeNativeChange != nil {
		if err = a.BeforeNativeChange(a.ctx); err != nil {
			return false, errors.Join(lang.Errorf("변경 전 백업 실패"), err)
		}
	}
	return ok, err
}

func (a *agentTurn) checkNative(t agentcli.ToolCall, name string, call nativeCall) (bool, error) {
	paths := toolPaths(t)
	if strings.EqualFold(t.Kind, "move") {
		return false, nil
	}
	if name == "shell" {
		return a.nativeShell(t, call, len(paths))
	}
	return a.nativeFiles(t, name, paths)
}

func (a *agentTurn) nativeShell(t agentcli.ToolCall, call nativeCall, count int) (bool, error) {
	if strings.TrimSpace(call.command) == "" || count > 1 {
		return false, nil
	}
	if a.Role != "assistant" {
		// What anything else the call was given does to the command is not known.
		return a.Role == "implementer" && len(call.args) == 0 && localPath(a.dir, cmp.Or(call.dir, ".")) && safeCommand(call.command), nil
	}
	args, err := call.shell()
	if err != nil {
		return false, err
	}
	return a.permitAssistant(t, "shell", args)
}

func (a *agentTurn) nativeFiles(t agentcli.ToolCall, name string, paths []string) (bool, error) {
	if len(paths) == 0 || name == "read" && len(paths) != 1 || paths[0] == "" {
		return false, nil
	}
	if name == "write" || a.Role != "assistant" {
		for _, path := range paths {
			if !localPath(a.dir, path) {
				return false, nil
			}
		}
	}
	if a.Role != "assistant" {
		return name == "read" || a.Role == "implementer", nil
	}
	for _, path := range paths {
		args, err := json.Marshal(map[string]string{"path": path})
		if err != nil {
			return false, err
		}
		if ok, err := a.permitAssistant(t, name, string(args)); err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

func (a *agentTurn) permitAssistant(t agentcli.ToolCall, name, args string) (bool, error) {
	if a.Permit == nil {
		return false, nil
	}
	out, err := a.Permit(a.ctx, codex.Item{Kind: "function_call", CallID: a.nativeID(t), Name: name, Arguments: args},
		Aid{Change: func(context.Context) *linediff.Change { return t.Change }, Agent: a.agent})
	if err != nil || out != "" {
		return false, err
	}
	return true, nil
}
