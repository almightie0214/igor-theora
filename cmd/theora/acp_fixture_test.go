package main_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

var installAgents = sync.OnceValue(func() error {
	for _, name := range []string{"agy", "grok", "fixture-acp", "claude", "codex"} {
		if err := copyExecutable(os.Args[0], binaryPath(name)); err != nil {
			return err
		}
	}
	return nil
})

func agentConfig(t *testing.T, scenario string) config.CustomProvider {
	t.Helper()
	if err := installAgents(); err != nil {
		t.Fatal(err)
	}
	return config.CustomProvider{ID: "acp:local", Command: binaryPath("fixture-acp"), Args: []string{"agent fixture", scenario}}
}

type wire = map[string]any
type fixtureAgent struct {
	asks                                       int // for permission
	input                                      *json.Decoder
	model, effort, scenario, cli, instructions string
	resumed                                    bool
	host                                       struct {
		URL, Command string
		Args         []string
		Env, Headers []struct{ Name, Value string }
	}
}

func insist(ok bool, detail any) {
	if !ok {
		panic(detail)
	}
}
func mustFixture(err error) {
	if err != nil {
		panic(err)
	}
}
func fixtureJSON(v any) string { b, err := json.Marshal(v); mustFixture(err); return string(b) }
func rpc(data wire)            { data["jsonrpc"] = "2.0"; mustFixture(json.NewEncoder(os.Stdout).Encode(data)) }
func (a *fixtureAgent) update(update wire) {
	rpc(wire{"method": "session/update", "params": wire{"sessionId": "external-42", "update": update}})
}
func (a *fixtureAgent) text(text string) {
	a.update(wire{"sessionUpdate": "agent_message_chunk", "content": wire{"type": "text", "text": text}})
}

func (a *fixtureAgent) thought(text string) {
	a.update(wire{"sessionUpdate": "agent_thought_chunk", "content": wire{"type": "text", "text": text}})
}

func runAgentFixture() {
	a := &fixtureAgent{input: json.NewDecoder(os.Stdin), cli: strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")}
	if a.cli == "codex" {
		a.runCodexFixture()
		return
	}
	if a.cli == "claude" {
		runClaudeFixture()
		return
	}
	if !a.start() {
		return
	}
	var msg struct {
		JSONRPC, Method string
		ID              int
		Params          json.RawMessage
	}
	defer func() {
		if err := recover(); err != nil {
			rpc(wire{"id": msg.ID, "error": wire{"code": -32603, "message": fmt.Sprint(err)}})
		}
	}()
	for a.input.Decode(&msg) == nil {
		insist(msg.JSONRPC == "2.0", msg.Method)
		var result any = wire{}
		switch msg.Method {
		case "initialize":
			result = a.initialize(msg.Params)
		case "session/new", "session/load":
			result = a.session(msg.Method, msg.Params)
		case "session/set_config_option":
			var opt struct{ ConfigID, Value, SessionID string }
			mustFixture(json.Unmarshal(msg.Params, &opt))
			insist(opt.SessionID == "external-42", opt)
			switch opt.ConfigID {
			case "model_choice", "model":
				a.model = opt.Value
			case "effort_choice", "thought_level":
				a.effort = opt.Value
			default:
				panic(opt)
			}
		case "_x.ai/billing":
			result = wire{"credits": 27}
		case "session/prompt":
			insist(a.model != "" && a.effort == "low", a.model+"/"+a.effort)
			if failure := a.prompt(string(msg.Params)); failure != nil {
				rpc(wire{"id": msg.ID, "error": failure})
				return
			}
			result = wire{"stopReason": "end_turn"}
			if a.cli == "agy" {
				result = wire{"stopReason": "end_turn", "usage": wire{"inputTokens": 101, "outputTokens": 19, "cachedReadTokens": 7, "cachedWriteTokens": 1, "thoughtTokens": 2, "totalTokens": 120}}
			}
		default:
			panic(msg.Method)
		}
		rpc(wire{"id": msg.ID, "result": result})
	}
}

func (a *fixtureAgent) start() bool {
	args := strings.Join(os.Args[1:], " ")
	switch a.cli {
	case "agy":
		marker := filepath.Join(os.Getenv("THEORA_HOME"), "signed-in")
		switch args {
		case "login --status":
			if _, err := os.Stat(marker); err != nil {
				os.Exit(2)
			}
			fmt.Println("Signed in as agy-user@example.com (Google OAuth).")
		case "login":
			mustFixture(os.WriteFile(marker, nil, 0600))
		case "logout":
			mustFixture(os.Remove(marker))
		case "usage --json":
			fmt.Println(`{"command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"window":"5h","name":"Five Hour Limit Remaining","remaining_fraction":0.78,"reset_time":"2039-01-01T12:00:00Z"},{"window":"weekly","name":"Weekly Limit Remaining","remaining_fraction":0.56}]},{"name":"Claude and GPT models","buckets":[{"window":"5h","name":"Five Hour Limit Remaining","remaining_fraction":1},{"window":"weekly","name":"Weekly Limit Remaining","remaining_fraction":1}]}]}}}`)
		case "acp --disable-telemetry":
			return true
		default:
			panic(args)
		}
		return false
	case "grok":
		home := os.Getenv("GROK_HOME")
		insist(home == filepath.Join(os.Getenv("HOME"), ".theora", "secrets", "cli-accounts", "grok-cli", "grok-cli"), home)
		marker := filepath.Join(home, "fixture-login")
		if args == "login" {
			mustFixture(os.WriteFile(marker, nil, 0600))
			return false
		}
		insist(args == "agent --no-leader stdio", args)
		_, err := os.Stat(marker)
		mustFixture(err)
	default:
		if args == "descendant" {
			ln, err := net.Listen("tcp4", "127.0.0.1:0")
			mustFixture(err)
			fmt.Println(ln.Addr())
			time.Sleep(time.Minute)
			return false
		}
		insist(len(os.Args) == 3 && os.Args[1] == "agent fixture", args)
		a.scenario = os.Args[2]
	}
	return true
}

func (a *fixtureAgent) initialize(raw json.RawMessage) wire {
	var init struct{ ProtocolVersion int }
	mustFixture(json.Unmarshal(raw, &init))
	insist(init.ProtocolVersion == 1, init)
	caps := wire{"loadSession": true, "mcpCapabilities": wire{"http": a.scenario != "bridge"}, "promptCapabilities": wire{"image": true}}
	result := wire{"protocolVersion": 1, "agentCapabilities": caps}
	if a.cli == "grok" {
		insist(bytes.Contains(raw, []byte("pre_tool_use")), string(raw))
		result["_meta"] = wire{"projectTrusted": false, "modelState": wire{"availableModels": []wire{{"modelId": "grok-test", "totalContextTokens": 123456, "reasoningEfforts": []string{"low"}}}}}
	}
	return result
}

func (a *fixtureAgent) session(method string, raw json.RawMessage) wire {
	var p struct {
		CWD, SessionID string
		MCPServers     []json.RawMessage
		Meta           struct {
			Antigravity struct{ SystemPrompt struct{ Append string } }
		} `json:"_meta"`
	}
	mustFixture(json.Unmarshal(raw, &p))
	cwd, err := os.Getwd()
	mustFixture(err)
	insist(filepath.Clean(p.CWD) == cwd, p.CWD)
	a.instructions = p.Meta.Antigravity.SystemPrompt.Append
	if len(p.MCPServers) > 0 {
		mustFixture(json.Unmarshal(p.MCPServers[0], &a.host))
	}
	if method == "session/load" {
		insist(p.SessionID == "external-42", p.SessionID)
		a.resumed = true
		a.text("old replay")
	}
	if a.cli == "agy" {
		return wire{
			"sessionId": "external-42",
			"models": wire{"availableModels": []wire{
				{"modelId": "gemini-4-hydrogen-low"}, {"modelId": "gemini-4-hydrogen-high"},
				{"modelId": "gemini-pro-orchestrator"},
				{"modelId": "claude-opus-5-5-medium"}, {"modelId": "claude-opus-5-5-high"},
			}},
			"configOptions": []wire{
				{"id": "model", "category": "model", "options": []wire{
					{"value": "gemini-4-hydrogen"}, {"value": "gemini-pro-orchestrator"}, {"value": "claude-opus-5-5"},
				}},
				{"id": "thought_level", "category": "thought_level", "options": []wire{
					{"value": "low"}, {"value": "medium"}, {"value": "high"}, {"value": "xhigh"},
				}},
			},
		}
	}
	return wire{"sessionId": "external-42", "configOptions": []wire{{"id": "model_choice", "category": "model", "options": []wire{{"value": "chat"}, {"value": "reader"}}}, {"id": "effort_choice", "category": "thought_level", "options": []wire{{"value": "low"}}}}}
}

func (a *fixtureAgent) permission(kind string, input wire, expected string) {
	a.asks++
	a.requestPermission(wire{"kind": kind, "rawInput": input, "toolCallId": fmt.Sprintf("call-%d", a.asks)}, expected)
}

func (a *fixtureAgent) requestPermission(call wire, expected string) {
	opts := []wire{{"optionId": "always", "kind": "allow_always"}, {"optionId": "yes", "kind": "allow_once"}, {"optionId": "no", "kind": "reject_once"}}
	rpc(wire{"id": "approval", "method": "session/request_permission", "params": wire{"sessionId": "external-42", "options": opts, "toolCall": call}})
	var r struct {
		ID     string
		Result struct{ Outcome struct{ OptionID string } }
	}
	mustFixture(a.input.Decode(&r))
	insist(r.ID == "approval" && r.Result.Outcome.OptionID == expected, fmt.Sprintf("%s permission: %v", call["kind"], r))
}

func (a *fixtureAgent) mcp(method string, params wire) wire {
	if a.cli == "claude" && method == "tools/call" {
		a.control("mcp__theora__"+params["name"].(string), params["arguments"].(wire), "allow")
	}
	return a.sendMCP(method, params)
}

func (a *fixtureAgent) sendMCP(method string, params wire) wire {
	if a.scenario != "bridge" {
		resp := a.openMCP(method, params)
		defer resp.Body.Close()
		return mcpResult(mcpMessage(resp.Body))
	}
	insist(slices.Equal(a.host.Args, []string{"mcp-bridge"}), a.host.Args)
	cmd := exec.Command(a.host.Command, a.host.Args...)
	cmd.Env = os.Environ()
	for _, e := range a.host.Env {
		cmd.Env = append(cmd.Env, e.Name+"="+e.Value)
	}
	cmd.Stdin = strings.NewReader(fixtureJSON(wire{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}) + "\n")
	out, err := cmd.Output()
	mustFixture(err)
	// The bridge writes each message as one line.
	insist(bytes.Count(out, []byte("\n")) == 1 && bytes.HasSuffix(out, []byte("\n")), string(out))
	return mcpResult(out)
}

// openMCP posts one message to the Theora host over HTTP and returns the reply once it has begun.
func (a *fixtureAgent) openMCP(method string, params wire) *http.Response {
	msg := fixtureJSON(wire{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	insist(strings.HasPrefix(a.host.URL, "http://127.0.0.1:"), a.host.URL)
	if method == "initialize" {
		denied, err := http.Post(a.host.URL, "application/json", strings.NewReader(msg))
		mustFixture(err)
		denied.Body.Close()
		insist(denied.StatusCode == 401, denied.StatusCode)
	}
	req, err := http.NewRequest("POST", a.host.URL, strings.NewReader(msg))
	mustFixture(err)
	for _, h := range a.host.Headers {
		req.Header.Set(h.Name, h.Value)
	}
	insist(strings.HasPrefix(req.Header.Get("Authorization"), "Bearer "), "missing bearer")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	mustFixture(err)
	insist(resp.StatusCode == 200 && resp.Header.Get("Content-Type") == "text/event-stream", resp.Status+" "+resp.Header.Get("Content-Type"))
	return resp
}

// mcpMessage reads the JSON-RPC message of the host's event stream.
func mcpMessage(r io.Reader) []byte {
	s := bufio.NewScanner(r)
	s.Buffer(nil, 32<<20)
	for s.Scan() {
		if data, ok := strings.CutPrefix(s.Text(), "data: "); ok {
			return []byte(data)
		}
	}
	mustFixture(s.Err())
	panic("MCP reply ended without a message")
}

func mcpResult(data []byte) wire {
	var r struct{ Result wire }
	mustFixture(json.Unmarshal(data, &r))
	insist(r.Result != nil, string(data))
	return r.Result
}
func (a *fixtureAgent) listedTools() []string {
	a.mcp("initialize", wire{"protocolVersion": "2025-06-18"})
	tools := a.mcp("tools/list", wire{})["tools"].([]any)
	var got []string
	for _, t := range tools {
		got = append(got, t.(wire)["name"].(string))
	}
	return got
}
func (a *fixtureAgent) tools(names ...string) {
	got := a.listedTools()
	for _, name := range names {
		insist(slices.Contains(got, name), "missing "+name+" in "+strings.Join(got, ","))
	}
	taskShell := strings.Contains(a.instructions, "Theora 역할: implementer") || strings.Contains(a.instructions, "Theora 역할: reviewer")
	for _, name := range []string{"shell", "shell_output", "shell_stop"} {
		insist(slices.Contains(got, name) == taskShell, got)
	}
	for _, name := range []string{"read", "write", "edit"} {
		insist(!slices.Contains(got, name), got)
	}
}
func (a *fixtureAgent) invoke(name string, args wire) string {
	result := a.mcp("tools/call", wire{"name": name, "arguments": args})
	insist(result["isError"] == false, result)
	return result["content"].([]any)[0].(wire)["text"].(string)
}
func (a *fixtureAgent) prompt(prompt string) wire {
	a.instructions += "\n" + prompt
	if a.cli == "agy" {
		insist(strings.Contains(a.instructions, "Theora 역할:") && !strings.Contains(prompt, "Theora 역할:"), "missing append")
	}
	switch {
	case strings.Contains(a.instructions, "Theora 역할: assistant"):
		a.assistant(prompt)
	case strings.Contains(a.instructions, "Theora 역할: reader"):
		return a.reader()
	case strings.Contains(a.instructions, "Theora 역할: orchestrator"):
		a.plan()
	case strings.Contains(a.instructions, "Theora 역할: implementer"):
		a.work()
	case strings.Contains(a.instructions, "Theora 역할: reviewer"):
		a.review()
	default:
		panic("missing role")
	}
	if a.scenario != "bridge" {
		a.update(wire{"sessionUpdate": "usage_update", "usage": wire{"inputTokens": 71, "cachedReadTokens": 9, "outputTokens": 13, "thoughtTokens": 3}})
	}
	return nil
}
func (a *fixtureAgent) assistant(prompt string) {
	a.tools("todo", "task_add", "task_stop", "canvas_put", "ask_human", "web_read")
	switch {
	case strings.Contains(prompt, "interrupt-now"):
		a.park()
	case strings.Contains(prompt, "next-message") && !strings.Contains(prompt, "after-direct"):
		insist(a.resumed && !strings.Contains(prompt, "first-message"), "not resumed")
		a.text("resumed")
	case strings.Contains(prompt, "after-direct"):
		insist(!a.resumed && strings.Contains(prompt, "direct-reply"), "missing direct reply")
		a.text("handed off")
	case a.cli == "grok":
		insist(strings.Contains(prompt, `"type":"image"`) && strings.Contains(prompt, "image/png"), "missing image")
		a.permission("other", wire{"projectTrusted": true}, "no")
		a.text("image received")
	case a.scenario == "judge":
		a.permission("execute", wire{"command": "pwd"}, "yes")
		a.permission("execute", wire{"CommandLine": "pwd"}, "yes")
		a.text("judged")
	case a.scenario == "blocked":
		a.blockedCall(strings.Contains(prompt, "사람이 한 번 허용함"))
	case a.scenario == "cards":
		// Words before a tool call and after it are separate messages.
		a.text("checking")
		a.thought("weigh")
		a.thought("ing")
		a.update(wire{"sessionUpdate": "tool_call", "toolCallId": "look", "kind": "read", "status": "completed", "rawInput": wire{"path": "CLAUDE.md"}, "content": []wire{}})
		a.text("permission ")
		a.requestPermission(wire{"kind": "edit", "toolCallId": "call-1", "rawInput": wire{"path": "note.txt"},
			"content": []wire{{"type": "diff", "path": "note.txt", "oldText": "old\n", "newText": "new\n"}}}, "no")
		a.permission("edit", wire{"path": "blocked.txt"}, "no")
		a.text("denied")
	default:
		a.invoke("todo", wire{"items": []wire{{"body": "from ACP", "status": "done"}}})
		a.update(wire{"sessionUpdate": "tool_call", "toolCallId": "native", "kind": "read", "status": "in_progress", "rawInput": wire{"path": "CLAUDE.md"}, "content": []wire{}})
		a.update(wire{"sessionUpdate": "tool_call_update", "toolCallId": "native", "status": "completed", "content": []wire{
			{"type": "content", "content": wire{"type": "text", "text": "native evidence"}},
		}})
		a.update(wire{"sessionUpdate": "tool_call", "toolCallId": "change", "kind": "edit", "status": "completed", "content": []wire{
			{"type": "diff", "path": "notes.txt", "oldText": "previous line", "newText": "changed line"},
		}})
		a.text("agent ")
		a.text("reply")
	}
}

// blockedCall tells its commands in parts. The first is corrected as it asks permission, the next is announced under the same id
// and asked for by its command alone, and the last it says nothing more of. Once allowed, it asks for the first without having
// announced it.
func (a *fixtureAgent) blockedCall(allowed bool) {
	script := func(n int) wire { return wire{"command": "node -", "stdin": fmt.Sprintf("console.log(%d)", n)} }
	if allowed {
		a.requestPermission(wire{"toolCallId": "again", "kind": "execute", "rawInput": script(101)}, "yes")
		a.update(wire{"sessionUpdate": "tool_call_update", "toolCallId": "again", "status": "completed", "rawOutput": "101"})
		a.text("ran it")
		return
	}
	a.update(wire{"sessionUpdate": "tool_call", "toolCallId": "corrected", "kind": "execute", "status": "pending", "rawInput": script(100)})
	a.requestPermission(wire{"toolCallId": "corrected", "rawInput": script(101)}, "no")
	a.update(wire{"sessionUpdate": "tool_call_update", "toolCallId": "corrected", "status": "pending", "rawInput": script(202)})
	a.requestPermission(wire{"toolCallId": "corrected", "rawInput": wire{"command": "node -"}}, "no")
	a.update(wire{"sessionUpdate": "tool_call_update", "toolCallId": "corrected", "status": "failed", "rawInput": script(100)})
	a.requestPermission(wire{"toolCallId": "silent", "kind": "execute", "rawInput": script(303)}, "no")
	a.text("all blocked")
}
func (a *fixtureAgent) park() {
	cmd := exec.Command(os.Args[0], "descendant")
	stdout, err := cmd.StdoutPipe()
	mustFixture(err)
	mustFixture(cmd.Start())
	var addr string
	_, err = fmt.Fscanln(stdout, &addr)
	mustFixture(err)
	a.text(addr)
	var msg struct {
		Method string
		Params struct{ SessionID string }
	}
	mustFixture(a.input.Decode(&msg))
	insist(msg.Method == "session/cancel" && msg.Params.SessionID == "external-42", msg.Method)
	mustFixture(os.WriteFile(filepath.Join(os.Getenv("THEORA_HOME"), "cancelled"), []byte(a.host.URL), 0600))
	time.Sleep(time.Minute)
}
func (a *fixtureAgent) isolated() {
	entries, err := os.ReadDir(".")
	mustFixture(err)
	insist(len(entries) == 0, entries)
	a.permission("read", wire{"path": "CLAUDE.md"}, "no")
	a.permission("execute", wire{"command": "pwd"}, "no")
}
func (a *fixtureAgent) reader() wire {
	a.isolated()
	a.tools("result")
	a.requestPermission(wire{"kind": "other", "title": "theora/result", "hostTool": "result", "toolCallId": "call-2"}, "no")
	switch a.cli {
	case "agy":
		a.update(wire{"sessionUpdate": "tool_call", "toolCallId": "lookup", "kind": "fetch", "status": "completed", "content": []wire{}, "rawOutput": "before quota"})
		return wire{"code": 429, "message": "quota reached", "data": wire{"remainingPercent": 0, "resetAt": "2039-07-01T00:00:00Z"}}
	case "grok":
		return wire{"code": -32000, "message": "authentication required"}
	}
	a.invoke("result", wire{"found": true, "title": "reader evidence"})
	return nil
}
func (a *fixtureAgent) plan() {
	a.isolated()
	a.tools("spawn", "wait", "answer", "review", "fix", "decide", "rollback", "propose_done", "handoff")
	out := a.invoke("spawn", wire{"description": "write edition", "wait": true})
	insist(strings.Contains(out, "edition complete"), out)
	a.invoke("propose_done", wire{"reason": "edition ready"})
}
func (a *fixtureAgent) work() {
	a.tools("ask", "report", "recall")
	a.taskShell()
	a.permission("edit", wire{"path": "../other.txt"}, "no")
	a.permission("execute", wire{"command": "rm -rf /"}, "no")
	a.permission("execute", wire{"command": "pwd"}, "yes")
	a.permission("execute", wire{"command": "pwd", "Env": wire{"PATH": "."}}, "no")
	a.update(wire{"sessionUpdate": "tool_call", "toolCallId": "look-env", "kind": "execute", "status": "pending", "rawInput": wire{"command": "pwd", "env": wire{"PATH": "."}}})
	a.requestPermission(wire{"toolCallId": "look-env", "rawInput": wire{"command": "pwd"}}, "no")
	a.update(wire{"sessionUpdate": "tool_call", "toolCallId": "look", "kind": "execute", "status": "pending", "rawInput": wire{"command": "pwd", "env": wire{"PATH": "."}}})
	a.update(wire{"sessionUpdate": "tool_call_update", "toolCallId": "look", "status": "in_progress", "rawInput": []string{"pwd"}})
	a.requestPermission(wire{"toolCallId": "look", "rawInput": wire{"command": "pwd"}}, "no")
	a.permission("edit", wire{"path": "edition.txt"}, "yes")
	mustFixture(os.WriteFile("edition.txt", []byte("approved"), 0644))
	a.update(wire{"sessionUpdate": "tool_call", "toolCallId": "edit", "kind": "edit", "status": "completed", "rawInput": wire{"path": "edition.txt"}})
	a.invoke("report", wire{"status": "done", "summary": "edition complete"})
}
func (a *fixtureAgent) review() {
	a.tools("report", "recall")
	a.taskShell()
	a.permission("read", wire{"path": "edition.txt"}, "yes")
	a.permission("edit", wire{"path": "edition.txt"}, "no")
	a.permission("execute", wire{"command": "echo bad > edition.txt"}, "no")
	b, err := os.ReadFile("edition.txt")
	mustFixture(err)
	insist(string(b) == "approved", string(b))
	a.invoke("report", wire{"findings": []wire{}})
	if a.scenario == "tamper" {
		mustFixture(os.WriteFile("edition.txt", []byte("tampered"), 0644))
	}
}
