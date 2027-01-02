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
	for _, name := range []string{"agy", "grok", "muse", "fixture-acp", "claude", "codex"} {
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
	role                                       string
	asks                                       int // for permission
	input                                      *json.Decoder
	scenario, model, effort, cli, instructions string
	inspectOnly, signedIn                      bool
	resumed                                    bool
	dynamic                                    []string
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
		return a.startAgy(args)
	case "grok":
		return a.startGrok(args)
	case "muse":
		return a.startMuse(args)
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
		return true
	}
}

// startAgy runs the fixture as agy's login, status, logout or usage command, or as its ACP server.
func (a *fixtureAgent) startAgy(args string) bool {
	marker := filepath.Join(os.Getenv("THEORA_HOME"), "data", "signed-in")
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
		// The answer waits for the address the test left, as the real command takes seconds.
		if held, err := os.ReadFile(filepath.Join(os.Getenv("THEORA_HOME"), "data", "usage-held")); err == nil {
			resp, err := http.Get(string(held))
			mustFixture(err)
			resp.Body.Close()
		}
		// The weekly window comes first, as agy writes it.
		fmt.Println(`{"command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"window":"weekly","name":"Weekly Limit Remaining","remaining_fraction":0.56},{"window":"5h","name":"Five Hour Limit Remaining","remaining_fraction":0.78,"reset_time":"2039-01-01T12:00:00Z"}]},{"name":"Claude and GPT models","buckets":[{"window":"weekly","name":"Weekly Limit Remaining","remaining_fraction":1},{"window":"5h","name":"Five Hour Limit Remaining","remaining_fraction":1}]}]}}}`)
	case "acp --disable-telemetry --include-default-customizations=false":
		return true
	default:
		panic(args)
	}
	return false
}

// startGrok runs the fixture as Grok's login command, or as its stdio server.
func (a *fixtureAgent) startGrok(args string) bool {
	home := os.Getenv("GROK_HOME")
	insist(home == filepath.Join(os.Getenv("HOME"), ".theora", "secrets", "cli-accounts", "grok-cli", "grok-cli"), home)
	marker := filepath.Join(home, "fixture-login")
	if args == "login" {
		mustFixture(os.WriteFile(marker, nil, 0600))
		return false
	}
	insist(args == "--disallowed-tools shell,read,edit,grep,glob,ls,task agent --no-leader stdio", args)
	_, err := os.Stat(marker)
	mustFixture(err)
	return true
}

// startMuse runs the fixture as Muse Code's login or logout, or as its ACP server, with or without a session log.
func (a *fixtureAgent) startMuse(args string) bool {
	home := os.Getenv("HOME")
	insist(home != "", "muse runs without a profile")
	marker := filepath.Join(home, ".theora", "secrets", "cli-accounts", "muse-cli", "muse-cli", "fixture-login")
	if _, leaked := os.LookupEnv("META_API_KEY"); leaked {
		panic("META_API_KEY reached muse")
	}
	switch args {
	case "login":
		// The real command opens no browser: it prints this and waits for the person to approve.
		if held, err := os.ReadFile(filepath.Join(os.Getenv("THEORA_HOME"), "data", "muse-login-held")); err == nil {
			fmt.Print("Open this page to sign in:\n  https://auth.meta.com/oauth/device/?code=ABCD-2345\nconfirm this code matches:\n  ABCD-2345\n\nWaiting for approval…\n")
			resp, err := http.Get(string(held))
			mustFixture(err)
			resp.Body.Close()
		}
		mustFixture(os.WriteFile(marker, nil, 0600))
		return false
	case "logout":
		mustFixture(os.Remove(marker))
		return false
	case "acp --disable-request-user-input", "acp --no-session-log":
		a.inspectOnly = args == "acp --no-session-log"
		if a.inspectOnly {
			f, err := os.OpenFile(filepath.Join(os.Getenv("THEORA_HOME"), "data", "muse-inspect"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
			mustFixture(err)
			_, err = f.WriteString(args + "\n")
			mustFixture(err)
			mustFixture(f.Close())
		}
		_, err := os.Stat(marker)
		a.signedIn = err == nil
		return true
	default:
		panic(args)
	}
}

func (a *fixtureAgent) initialize(raw json.RawMessage) wire {
	var init struct{ ProtocolVersion int }
	mustFixture(json.Unmarshal(raw, &init))
	insist(init.ProtocolVersion == 1, init)
	caps := wire{"loadSession": true, "mcpCapabilities": wire{"http": a.scenario != "bridge"}, "promptCapabilities": wire{"image": true}}
	result := wire{"protocolVersion": 1, "agentCapabilities": caps}
	if a.scenario == "bridge" {
		caps["sessionCapabilities"] = wire{"systemPrompt": wire{"mode": wire{"override": wire{}}}}
	}
	if a.cli == "grok" {
		insist(bytes.Contains(raw, []byte("pre_tool_use")), string(raw))
		result["_meta"] = wire{"projectTrusted": false, "modelState": wire{"availableModels": []wire{{"modelId": "grok-test", "totalContextTokens": 123456, "reasoningEfforts": []string{"low"}}}}}
	}
	if a.cli == "muse" && !a.inspectOnly {
		insist(a.signedIn, "a Muse turn without a login")
	}
	return result
}

func (a *fixtureAgent) session(method string, raw json.RawMessage) wire {
	var p struct {
		CWD, SessionID string
		SystemPrompt   struct {
			Mode    string
			Content []struct{ Text string }
		}
		MCPServers []json.RawMessage
		Meta       struct {
			Antigravity struct{ SystemPrompt struct{ Append string } }
		} `json:"_meta"`
	}
	mustFixture(json.Unmarshal(raw, &p))
	cwd, err := os.Getwd()
	mustFixture(err)
	insist(filepath.Clean(p.CWD) == cwd, p.CWD)
	a.instructions = p.Meta.Antigravity.SystemPrompt.Append
	if a.scenario == "bridge" && len(p.MCPServers) > 0 {
		insist(p.SystemPrompt.Mode == "override" && len(p.SystemPrompt.Content) == 1, "missing system prompt override")
		a.instructions = p.SystemPrompt.Content[0].Text
	}
	if len(p.MCPServers) > 0 {
		mustFixture(json.Unmarshal(p.MCPServers[0], &a.host))
	}
	if method == "session/load" {
		insist(p.SessionID == "external-42", p.SessionID)
		a.resumed = true
		a.text("old replay")
	}
	if a.cli == "muse" {
		if !a.signedIn {
			panic("log in to Muse before opening a session")
		}
		insist(!a.inspectOnly || method == "session/new", "a check of Muse opened a lasting session")
		return wire{"sessionId": "external-42", "configOptions": []wire{
			{"id": "model", "category": "model", "options": []wire{{"value": "muse-test"}, {"value": "muse-big"}}},
			{"id": "thought_level", "category": "thought_level", "options": []wire{{"value": "low"}, {"value": "high"}}},
		}}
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
	if a.cli == "agy" {
		opts = []wire{{"optionId": "allow", "kind": "allow_once"}, {"optionId": "deny", "kind": "reject_once"}}
		expected = map[string]string{"yes": "allow", "no": "deny"}[expected]
	}
	rpc(wire{"id": "approval", "method": "session/request_permission", "params": wire{"sessionId": "external-42", "options": opts, "toolCall": call}})
	var r struct {
		ID     string
		Result struct{ Outcome struct{ OptionID string } }
	}
	mustFixture(a.input.Decode(&r))
	insist(r.ID == "approval" && r.Result.Outcome.OptionID == expected, fmt.Sprintf("%s permission: %v", call["kind"], r))
}

func (a *fixtureAgent) mcp(method string, params wire) wire {
	if a.cli == "agy" && method == "tools/call" {
		id := a.agyPermission("theora", params["name"].(string), params["arguments"].(wire), "yes")
		a.agyStatus(id, "in_progress", "")
		result := a.sendMCP(method, params)
		status := "completed"
		if result["isError"] == true {
			status = "failed"
		}
		a.agyStatus(id, status, result["content"].([]any)[0].(wire)["text"].(string))
		return result
	}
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
func agentRole(tools []string) string {
	switch {
	case slices.Contains(tools, "todo"):
		return "assistant"
	case slices.Contains(tools, "result"):
		return "reader"
	case slices.Contains(tools, "spawn"):
		return "orchestrator"
	case slices.Contains(tools, "ask"):
		return "implementer"
	case slices.Contains(tools, "report"):
		return "reviewer"
	}
	panic("missing role")
}

func (a *fixtureAgent) listedTools() []string {
	if a.cli == "codex" {
		return a.dynamic
	}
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
	insist(slices.Contains(got, "wait_result") == (a.cli == "agy"), got)
	taskShell := a.role == "implementer" || a.role == "reviewer" || a.role == "assistant"
	for _, name := range []string{"shell", "shell_output", "shell_stop"} {
		insist(slices.Contains(got, name) == taskShell, got)
	}
	for _, name := range []string{"read", "search"} {
		insist(slices.Contains(got, name) == taskShell, got)
	}
	for _, name := range []string{"write", "edit"} {
		insist(slices.Contains(got, name) == (a.role == "assistant" || a.role == "implementer"), got)
	}
}
func (a *fixtureAgent) invoke(name string, args wire) string {
	result := a.mcp("tools/call", wire{"name": name, "arguments": args})
	insist(result["isError"] == false, result)
	return result["content"].([]any)[0].(wire)["text"].(string)
}
func (a *fixtureAgent) prompt(prompt string) wire {
	a.role = agentRole(a.listedTools())
	if a.cli == "agy" || a.scenario == "bridge" {
		insist(a.instructions != "" && !strings.Contains(prompt, a.instructions), "missing append")
	}
	a.instructions += "\n" + prompt
	switch {
	case a.role == "assistant":
		a.assistant(prompt)
	case a.role == "reader":
		return a.reader()
	case a.role == "orchestrator":
		a.plan()
	case a.role == "implementer":
		a.work()
	case a.role == "reviewer":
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
	case strings.Contains(prompt, "not this command"):
		insist(a.resumed && !strings.Contains(prompt, "deny-spoof") && strings.Contains(prompt, "echo spoof"), prompt)
		// Neither a new id nor a switch to the host shell grants permission.
		a.permission("execute", wire{"command": "echo spoof"}, "no")
		out := a.mcp("tools/call", wire{"name": "shell", "arguments": wire{"command": "echo spoof"}})
		insist(out["isError"] == true && strings.Contains(fixtureJSON(out), "not this command"), out)
		a.invoke("todo", wire{"items": []wire{{"body": "remaining work", "status": "done"}}})
		a.text("remaining work complete")
	case strings.Contains(prompt, "deny-spoof"):
		a.agyDenied()
	case strings.Contains(prompt, "no host access"):
		insist(a.resumed && strings.Contains(prompt, "host.txt"), prompt)
		// Stay silent again: the console must stop rather than loop.
	case strings.Contains(prompt, "read-batch"):
		a.readBatch()
	case strings.Contains(prompt, "check after clarification"):
		a.permission("execute", wire{"command": "echo check"}, "no")
		a.invoke("ask_human", wire{"questions": []wire{{"header": "Scope", "question": "Which check?", "options": []wire{}}}})
		a.permission("execute", wire{"command": "echo check"}, "yes")
		a.text("clarified")
	default:
		a.assistantWork(prompt)
	}
}

func (a *fixtureAgent) assistantWork(prompt string) {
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
	case strings.Contains(prompt, "change-one"):
		a.permission("edit", wire{"path": "note.txt"}, "yes")
		a.text("allowed")
	case a.scenario == "cards" && strings.Contains(prompt, "again"):
		a.permission("edit", wire{"path": "another.txt"}, "no")
		a.text("denied")
	case a.scenario == "cards":
		// Words before a tool call and after it are separate messages.
		a.text("checking")
		a.update(wire{"sessionUpdate": "tool_call", "toolCallId": "look", "kind": "read", "status": "completed", "rawInput": wire{"path": "CLAUDE.md"}, "content": []wire{}})
		a.text("permission ")
		a.permission("edit", wire{"path": "note.txt"}, "no")
		a.permission("edit", wire{"path": "blocked.txt"}, "no")
		a.text("denied")
	default:
		if strings.Contains(prompt, "official CLI") {
			a.agyProgress()
		}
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
func (a *fixtureAgent) agyStatus(id, status, out string) {
	update := wire{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": status}
	if out != "" {
		update["rawOutput"] = out
		update["content"] = []wire{{"type": "content", "content": wire{"type": "text", "text": out}}}
	}
	a.update(update)
}

func (a *fixtureAgent) agyPermission(server, tool string, args wire, expected string) string {
	a.asks++
	id := fmt.Sprintf("call_%d", a.asks)
	input := wire{"Arguments": args, "ServerName": server, "ToolName": tool}
	call := wire{"toolCallId": id, "name": "call_mcp_tool", "kind": "execute", "status": "pending", "args": input, "rawInput": input, "title": "MCP Tool " + tool}
	call["sessionUpdate"] = "tool_call"
	a.update(call)
	call["sessionUpdate"] = "tool_call_update"
	a.update(call)
	delete(call, "sessionUpdate")
	a.requestPermission(call, expected)
	return id
}

func (a *fixtureAgent) agyProgress() {
	insist(strings.Contains(a.instructions, "theora MCP") && strings.Contains(a.instructions, "shell_output"), a.instructions)
	url, err := os.ReadFile(filepath.Join(os.Getenv("THEORA_HOME"), "data", "cli-progress"))
	mustFixture(err)
	pause := func() {
		resp, err := http.Get(string(url))
		mustFixture(err)
		resp.Body.Close()
	}
	a.update(wire{"sessionUpdate": "agent_thought_chunk", "content": wire{"type": "text", "text": "Checking the workspace.\n\n"}})
	pause()
	a.update(wire{"sessionUpdate": "tool_call", "toolCallId": "read1", "kind": "read", "name": "read_file", "status": "in_progress", "rawInput": wire{"AbsolutePath": "info.md"}})
	pause()
	a.update(wire{"sessionUpdate": "tool_call", "toolCallId": "run1", "kind": "execute", "name": "run_command", "status": "in_progress", "rawInput": wire{"CommandLine": "echo running", "WaitMsBeforeAsync": 500}})
	pause()
	a.agyStatus("run1", "completed", "running")
	pause()
	a.agyStatus("read1", "completed", "info")
	pause()
	args := wire{"command": "echo agy-shell-output"}
	id := a.agyPermission("theora", "shell", args, "yes")
	a.agyStatus(id, "in_progress", "")
	resp := a.openMCP("tools/call", wire{"name": "shell", "arguments": args})
	// With the actual shell still at its permission card, even another approval and MCP request must get through.
	pause()
	unknown := a.mcp("tools/call", wire{"name": "wait_result", "arguments": wire{"id": 999}})
	insist(unknown["isError"] == true, unknown)
	pause()
	result := mcpResult(mcpMessage(resp.Body))
	resp.Body.Close()
	out := result["content"].([]any)[0].(wire)["text"].(string)
	insist(result["isError"] == false && strings.Contains(out, "agy-shell-output") && strings.Contains(out, "exit_code=0"), out)
	a.agyStatus(id, "completed", out)
	id = a.agyPermission("theora", "todo", wire{}, "yes")
	a.agyStatus(id, "failed", "invalid arguments before dispatch")
	id = a.agyPermission("elsewhere", "todo", wire{}, "no")
	a.agyStatus(id, "failed", "not allowed")
}

func (a *fixtureAgent) readBatch() {
	abs, err := filepath.Abs("check.txt")
	mustFixture(err)
	if filepath.Separator == '\\' {
		abs = strings.ToUpper(filepath.ToSlash(abs))
	}
	a.requestPermission(wire{"kind": "read", "toolCallId": "many", "rawInput": wire{"AbsolutePath": "./check.txt"},
		"locations": []wire{{"path": abs}, {"path": "second.txt"}}, "content": []wire{{"type": "diff", "path": "check.txt"}}}, "yes")
	a.agyStatus("many", "completed", "both files")
	a.requestPermission(wire{"kind": "search", "toolCallId": "mixed", "rawInput": wire{"SearchPath": "ok.txt"},
		"locations": []wire{{"path": "private.txt"}}}, "no")
	a.requestPermission(wire{"kind": "read", "toolCallId": "missing", "rawInput": wire{"path": "ok.txt"}, "locations": []wire{{"path": ""}}}, "no")
	a.permission("read", wire{"path": "ok.txt"}, "yes")
	out := a.mcp("tools/call", wire{"name": "read", "arguments": wire{"path": "host.txt"}})
	insist(out["isError"] == true && strings.Contains(fixtureJSON(out), "no host access"), out)
}

func (a *fixtureAgent) agyDenied() {
	input := wire{"CommandLine": "echo spoof", "ServerName": "theora", "ToolName": "shell"}
	a.update(wire{"sessionUpdate": "tool_call", "toolCallId": "spoof", "kind": "execute", "name": "run_command", "rawInput": input, "status": "pending"})
	a.requestPermission(wire{"toolCallId": "spoof", "hostTool": "shell", "title": "theora/shell", "rawInput": wire{"WaitMsBeforeAsync": 100}}, "no")
	a.agyStatus("spoof", "failed", "not allowed")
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
	mustFixture(os.WriteFile(filepath.Join(os.Getenv("THEORA_HOME"), "data", "cancelled"), []byte(a.host.URL), 0600))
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
		id := a.agyPermission("theora", "result", wire{}, "yes")
		a.agyStatus(id, "failed", "bad arguments")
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
