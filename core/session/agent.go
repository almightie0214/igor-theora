package session

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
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

// Provider-native features (e.g. web search) have no callable Theora function.
func (s *conversation) hostTools() []codex.ToolSpec {
	tools := s.head.Tools
	if s.Role == "reviewer" {
		tools = s.toolSpecs()
	}
	return slices.DeleteFunc(slices.Clone(tools), func(t codex.ToolSpec) bool { return t.Name == "" })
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
	denied *DeniedCall
}

func (s *conversation) runCLI(ctx context.Context, cmd agentcli.Command, req *codex.Request) (resp codex.Response, err error) {
	dir, finish, err := s.agentDir(ctx)
	if err != nil {
		return resp, err
	}
	hostOnly := cmd.Provider.Held()
	if req.ReadOnly && !hostOnly {
		return resp, errors.Join(lang.Errorf("%s의 도구는 읽기만 하게 막을 수 없습니다", cmd.Provider.Name), finish())
	}
	if s.Role == "reviewer" {
		before := s.builtins
		defer func() { s.builtins = before }()
		s.builtins = reviewerTools(true)
	}
	a := agentTurn{conversation: s, ctx: ctx, agent: cmd.Provider, dir: dir, tools: s.hostTools(), hostOnly: hostOnly, native: map[string]string{}}
	start := len(s.tail)
	turn := a.turn(cmd, *req)
	defer a.heed(&turn)()
	resp, err = cmd.Run(ctx, turn, &s.codexSession)
	// Only a stable workspace can outlive a turn. Release temporary directories before checking or deleting them.
	if dir != s.WorkDir {
		err = errors.Join(err, s.codexSession.Close())
	}
	finished := finish()
	if failure, ok := errors.AsType[*agentcli.CleanupError](err); ok {
		return resp, errors.Join(failure, finished, a.err)
	}
	if finished != nil {
		return resp, lang.Errorf("작업 폴더 검증·정리 실패: %s: %w", dir, finished)
	}
	if a.err != nil {
		return resp, a.err
	}
	if err == nil {
		err = a.complete()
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

func (a *agentTurn) complete() error {
	if a.verdict == nil {
		if a.Role == "assistant" && a.denied != nil && a.ctx.Err() == nil && !a.hurry.waiting() {
			a.refusals.last = a.denied
		}
		return nil
	}
	call := *a.verdict
	a.start(call)
	completed := a.nextBatch(a.ctx, []codex.Item{call}, false)
	var err error
	a.cliEnd.Report, a.cliEnd.Reason, err = a.finishCall(a.ctx, call, &completed[0], false)
	return err
}

func (a *agentTurn) turn(cmd agentcli.Command, req codex.Request) agentcli.Turn {
	turn := agentcli.Turn{Request: req, Dir: a.dir, Worker: a.Worker, Stall: a.Tools.Stall, Tools: a.tools, Invoke: a.invoke, Permit: a.permission, Observe: a.observeNative, Running: a.running, Said: a.said}
	if req.Destination == a.pin && a.external != "" && cmd.Revision == a.externalRevision && len(a.tail) > a.externalTail {
		turn.Resume = a.external
		turn.NewItems = len(a.tail) - a.externalTail
	}
	a.external = ""
	turn.Request.Instructions += "\n" + lang.Say("Theora 역할: %s", a.Role)
	if a.agent.ID == "claude-cli" {
		turn.Request.Instructions += lang.Say(". 내장 도구는 꺼져 있습니다. 모든 도구를 theora MCP로 호출하세요.")
	} else if !a.hostOnly {
		turn.Request.Instructions += lang.Say(". 내장 도구 대신 theora MCP에서 이 역할에 제공한 도구만 사용하세요. 거부된 요청을 다른 도구로 다시 시도하지 마세요.")
		if slices.ContainsFunc(a.tools, func(t codex.ToolSpec) bool { return t.Name == "shell_output" }) {
			turn.Request.Instructions += lang.Say(" 명령은 shell, 백그라운드 작업 확인과 중지는 shell_output, shell_stop을 쓰세요.")
		}
	}
	return turn
}

// heed has the agent leave its turn for words to be heard now, but not while a tool of its own runs, which would be cut.
func (a *agentTurn) heed(turn *agentcli.Turn) (done func()) {
	words := make(chan struct{}, 1)
	leave, done := a.hurry.leaving(func() {
		select {
		case words <- struct{}{}:
		default:
		}
	})
	turn.Words, turn.WordsWait, turn.Leave = words, a.hurry.waiting, leave
	return done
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
	a.written = nil
	if strings.TrimSpace(text) != "" {
		a.denied, a.refusals.last = nil, nil
	}
	a.conversation.said(text)
	return a.log.err
}

func (a *agentTurn) invoke(caller context.Context, name, args string) (agentcli.ToolResult, error) {
	if a.cliEnd.Reason != "" || a.err != nil || a.verdict != nil {
		return agentcli.ToolResult{Failed: true, Text: "error: " + lang.Say("종료된 세션")}, nil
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
		batch[0].result, batch[0].report, batch[0].err, batch[0].media = ToolResult{Failed: true, Text: "error: " + lang.Say("에이전트가 결과를 기다리지 않고 도구 호출을 끊음")}, nil, nil, nil
		batch[0].cut = true
	} else if batch[0].result.Denied {
		a.denied = &DeniedCall{call, a.agent.ID, call.Name, batch[0].result.Text}
	}
	a.cliEnd.Report, a.cliEnd.Reason, a.err = a.finishCall(a.ctx, call, &batch[0], false)
	out := agentcli.ToolResult{Text: batch[0].result.Text, Failed: batch[0].result.Failed}
	if media := batch[0].media; media != nil && a.err == nil && ctx.Err() == nil {
		// MCP replies immediately, not at the next direct API tool batch.
		// Persist the same media now for resume and cross-provider handoff.
		out.Images = media.Images
		a.appendMedia()
		a.err = a.log.err
		a.handOver(media.Files)
	}
	return out
}

// handOver has the turn begin again with the PDFs among the files in its input. No agent gives its model one that came with a
// tool's result: Claude Code puts a copy in the account's folder and tells only where, and Codex passes the bytes on as letters.
func (a *agentTurn) handOver(files []codex.File) {
	if a.err == nil && slices.ContainsFunc(files, isPDF) {
		a.anew()
	}
}

// arrived hands the agent what came while it works. A CLI agent runs a whole turn as one model
// request, so words taken only before each request would wait for the turn to end; each Theora
// tool result carries them instead, and the transcript records them at that point.
func (a *agentTurn) arrived(out *agentcli.ToolResult) error {
	if a.BeforeReceive == nil {
		return nil
	}
	pending, err := a.hurry.take(a.BeforeReceive)
	if err != nil || len(pending) == 0 {
		return err
	}
	var files []codex.File
	for _, m := range pending {
		before := len(a.tail)
		a.appendMessage(m)
		if m.From == "human" {
			a.denied = nil
		}
		if len(a.tail) == before {
			continue
		}
		label := lang.Say("[작업 중에 사람이 보낸 말]")
		if m.From == "harness" {
			label = lang.Say("[하네스 알림]")
		}
		out.Text += "\n\n" + label + "\n" + m.Text
		for _, f := range m.Files {
			if !isPDF(f) {
				out.Text += "\n\n" + f.Text()
			}
		}
		out.Images = append(out.Images, m.Images...)
		files = append(files, m.Files...)
	}
	a.record(Event{Received: true})
	a.handOver(files)
	return a.log.err
}

// DeniedCall is the last refusal a CLI left unanswered.
type DeniedCall struct {
	Call              codex.Item
	CLI, Tool, Reason string
}

func nativeItem(t agentcli.ToolCall) codex.Item {
	return codex.Item{Kind: "function_call", Name: "agent_" + cmp.Or(t.Kind, "other"), Arguments: cmp.Or(string(t.RawInput), "{}")}
}

func (a *agentTurn) running(calls []agentcli.ToolCall) {
	if a.Role != "assistant" {
		return
	}
	items := make([]codex.Item, len(calls))
	for i, t := range calls {
		items[i] = nativeItem(t)
	}
	a.record(Event{RunningTools: items})
}

func (a *agentTurn) observeNative(t agentcli.ToolCall, output string) error {
	if a.ctx.Err() != nil {
		return a.ctx.Err()
	}
	call := nativeItem(t)
	call.CallID = a.nativeID(t)
	if t.Refusal != "" {
		if a.denied == nil || a.denied.Call.CallID != call.CallID {
			a.denied = &DeniedCall{call, a.agent.ID, cmp.Or(t.Name, t.Kind, t.Title, call.Name), t.Refusal}
		} else {
			a.denied.Tool = cmp.Or(t.Name, t.Kind, a.denied.Tool)
		}
	}
	delete(a.native, t.ToolCallID)
	a.start(call)
	if t.Status == "completed" && slices.Contains([]string{"edit", "write", "move", "delete"}, t.Kind) {
		// The native item contains the entire patch. A WorkFact represents one path.
		if paths := a.toolPaths(t); len(paths) == 1 && paths[0] != "" {
			a.recordChange(paths[0])
		}
	}
	result := toolRun{result: ToolResult{Text: output, Failed: t.Status == "failed"}, work: a.work}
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

func (a *agentTurn) toolPaths(t agentcli.ToolCall) []string {
	var paths []string
	seen := map[string]bool{}
	add := func(path string) {
		key := pathKey(a.dir, path)
		if !seen[key] {
			seen[key] = true
			paths = append(paths, path)
		}
	}
	var args map[string]json.RawMessage
	_ = json.Unmarshal(t.RawInput, &args)
	for _, key := range slices.Sorted(maps.Keys(args)) {
		switch strings.ToLower(strings.ReplaceAll(key, "_", "")) {
		case "path", "filepath", "targetfile", "absolutepath", "directorypath", "searchpath", "searchdirectory", "directory":
			var path string
			if json.Unmarshal(args[key], &path) != nil {
				return []string{""}
			}
			add(path)
		case "paths", "filepaths":
			var names []string
			if json.Unmarshal(args[key], &names) != nil || len(names) == 0 {
				return []string{""}
			}
			for _, path := range names {
				add(path)
			}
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

func (a *agentTurn) permission(ctx context.Context, t agentcli.ToolCall) (string, error) {
	// The driver checked the advertised tools, including its transport-only wait tool.
	// This path must not touch the transcript: another invocation can still own it.
	if a.agent.ID == "agy" && t.HostTool != "" {
		return "", nil
	}
	if a.cliEnd.Reason != "" || a.err != nil || a.verdict != nil {
		return lang.Say("종료된 세션"), nil
	}
	// Permit dispatch to the authenticated MCP. nextBatch applies the role's
	// file and shell rules to the actual input exactly once before execution.
	if a.agent.ID != "agy" && a.hostPermission(t) {
		return "", nil
	}
	if t.Kind == "mcp" {
		return lang.Say("이 차례에 Theora가 제공한 MCP 도구가 아닙니다"), nil
	}
	if a.hostOnly || a.Role == "orchestrator" || a.Role == "reader" {
		return lang.Say("이 역할에서 허용되지 않은 도구입니다"), nil
	}
	return a.nativePermission(ctx, t)
}

func (a *agentTurn) hostPermission(t agentcli.ToolCall) bool {
	if t.Kind != "other" && t.Kind != "mcp" {
		return false
	}
	for _, tool := range a.tools {
		// The reader must never approve an ACP permission based on a display title.
		if t.HostTool == tool.Name || a.Role != "reader" && (t.Title == "mcp__theora__"+tool.Name || t.Title == "theora/"+tool.Name) {
			return true
		}
	}
	return false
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

func (a *agentTurn) nativePermission(ctx context.Context, t agentcli.ToolCall) (string, error) {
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
		return lang.Say("지원하지 않는 요청"), nil
	}
	if !ok || call.command != "" && name != "shell" {
		return lang.Say("잘못된 도구 인자"), nil
	}
	paths := a.toolPaths(t)
	if strings.EqualFold(t.Kind, "move") {
		return lang.Say("여러 경로나 이동은 승인할 수 없습니다"), nil
	}
	if slices.Contains(paths, "") {
		return lang.Say("잘못된 도구 인자"), nil
	}
	if name == "shell" {
		return a.nativeShell(ctx, t, call, len(paths))
	}
	return a.nativeFiles(ctx, t, name, paths)
}

func (a *agentTurn) nativeShell(ctx context.Context, t agentcli.ToolCall, call nativeCall, count int) (string, error) {
	if count > 1 {
		return lang.Say("여러 경로나 이동은 승인할 수 없습니다"), nil
	}
	if strings.TrimSpace(call.command) == "" {
		return lang.Say("잘못된 도구 인자"), nil
	}
	if a.Role != "assistant" {
		// What anything else the call was given does to the command is not known.
		if a.Role == "implementer" && len(call.args) == 0 && localPath(a.dir, cmp.Or(call.dir, ".")) && safeCommand(call.command) {
			return "", nil
		}
		return lang.Say("이 역할에서 허용되지 않은 도구입니다"), nil
	}
	args, err := call.shell()
	if err != nil {
		return "", err
	}
	return a.permitAssistant(ctx, t, "shell", []string{args})
}

func (a *agentTurn) nativeFiles(ctx context.Context, t agentcli.ToolCall, name string, paths []string) (string, error) {
	if len(paths) == 0 {
		return lang.Say("잘못된 도구 인자"), nil
	}
	if name == "write" || a.Role != "assistant" {
		for _, path := range paths {
			if !localPath(a.dir, path) {
				return lang.Say("작업 폴더 안의 안전한 경로가 아닙니다: %s", path), nil
			}
		}
	}
	if a.Role != "assistant" {
		if name == "read" || a.Role == "implementer" {
			return "", nil
		}
		return lang.Say("이 역할에서 허용되지 않은 도구입니다"), nil
	}
	files := make([]string, len(paths))
	for i, path := range paths {
		args, err := json.Marshal(map[string]string{"path": path})
		if err != nil {
			return "", err
		}
		files[i] = string(args)
	}
	return a.permitAssistant(ctx, t, name, files)
}

func (a *agentTurn) permitAssistant(ctx context.Context, t agentcli.ToolCall, name string, args []string) (string, error) {
	if a.Permit == nil {
		return lang.Say("허락 판단이 설정되지 않음"), nil
	}
	asks := make([]Ask, len(args))
	for i := range args {
		asks[i] = Ask{codex.Item{Kind: "function_call", CallID: a.nativeID(t), Name: name, Arguments: args[i]},
			Aid{Change: func(context.Context) *linediff.Change { return t.Change }, Agent: a.agent}}
	}
	refused, err := a.Permit(ctx, asks)
	for i, out := range refused {
		if out.Text != "" {
			a.denied = &DeniedCall{asks[i].Call, a.agent.ID, name, out.Text}
			if len(args) > 1 {
				var file struct{ Path string }
				_ = json.Unmarshal([]byte(args[i]), &file)
				return "error: " + file.Path + ": " + strings.TrimPrefix(out.Text, "error: "), err
			}
			return out.Text, err
		}
	}
	return "", err
}
