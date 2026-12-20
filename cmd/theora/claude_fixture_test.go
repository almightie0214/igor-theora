package main_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

const claudeID = "claude-cli"

func claudeHome(profile, key string) string {
	return filepath.Join(profile, ".theora", "secrets", "cli-accounts", claudeID, key)
}
func claudeEvent(v wire) { mustFixture(json.NewEncoder(os.Stdout).Encode(v)) }
func claudeDelta(text string) {
	claudeEvent(wire{"type": "stream_event", "event": wire{"type": "content_block_delta", "delta": wire{"type": "text_delta", "text": text}}})
}
func claudeRate(status string) {
	claudeEvent(wire{"type": "rate_limit_event", "rate_limit_info": wire{"rateLimitType": "five_hour", "utilization": .25, "status": status, "resetsAt": time.Now().Add(time.Hour).Unix()}})
}
func claudeOption(flag string) string {
	i := slices.Index(os.Args, flag)
	insist(i > 0 && i+1 < len(os.Args), flag)
	return os.Args[i+1]
}
func claudeFile(path string) []byte {
	info, err := os.Stat(path)
	mustFixture(err)
	insist(runtime.GOOS == "windows" || info.Mode().Perm() == 0600, path)
	data, err := os.ReadFile(path)
	mustFixture(err)
	return data
}
func runClaudeFixture() {
	home := os.Getenv("CLAUDE_CONFIG_DIR")
	key := filepath.Base(home)
	insist(home == claudeHome(os.Getenv("HOME"), key), home)
	insist(os.Getenv("ANTHROPIC_API_KEY") == "" && os.Getenv("CLAUDE_CODE_OAUTH_TOKEN") == "", "inherited credential")
	login := filepath.Join(home, "fixture-login")
	switch strings.Join(os.Args[1:], " ") {
	case "auth login":
		mustFixture(os.WriteFile(login, []byte(key), 0600))
		return
	case "auth status":
		data, err := os.ReadFile(login)
		fmt.Println(fixtureJSON(wire{"loggedIn": err == nil && string(data) == key}))
		return
	case "descendant":
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		mustFixture(err)
		fmt.Println(ln.Addr())
		time.Sleep(time.Minute)
		return
	}
	defer func() {
		if e := recover(); e != nil {
			claudeEvent(wire{"type": "result", "subtype": "error_fixture", "is_error": true, "result": fmt.Sprint(e)})
		}
	}()
	insist(string(claudeFile(login)) == key, key)
	a := fixtureAgent{input: json.NewDecoder(os.Stdin), cli: "claude"}
	prompt := a.claudeInput(home)
	claudeEvent(wire{"type": "system", "subtype": "ui_invalidate", "event": "ui.render"})
	answer := a.claudeReply(key, prompt)
	if answer == "" {
		return
	}
	claudeRate("allowed")
	claudeEvent(wire{"type": "result", "subtype": "success", "session_id": "session-" + key + "-" + a.model, "result": answer, "usage": wire{"input_tokens": 50, "cache_read_input_tokens": 30, "cache_creation_input_tokens": 12, "output_tokens": 7}})
}
func (a *fixtureAgent) claudeInput(home string) string {
	for _, flag := range []string{"-p", "--verbose", "--include-partial-messages", "--strict-mcp-config"} {
		insist(slices.Contains(os.Args, flag), flag)
	}
	for flag, want := range map[string]string{"--tools": "", "--input-format": "stream-json", "--output-format": "stream-json", "--permission-prompts": "host", "--permission-prompt-tool": "stdio", "--disallowedTools": "Read(//**)"} {
		insist(claudeOption(flag) == want, flag)
	}
	a.model = claudeOption("--model")
	if slices.Contains(os.Args, "--resume") {
		a.resumed = true
		insist(claudeOption("--resume") == "session-"+filepath.Base(home)+"-"+a.model, "wrong resume")
	}
	mcp := claudeOption("--mcp-config")
	system := claudeOption("--append-system-prompt-file")
	insist(filepath.Dir(mcp) == filepath.Dir(system) && filepath.Dir(filepath.Dir(mcp)) == home, "unprotected prompt")
	a.instructions = string(claudeFile(system))
	var doc struct {
		MCPServers map[string]struct {
			Type, URL string
			Headers   map[string]string
		}
	}
	mustFixture(json.Unmarshal(claudeFile(mcp), &doc))
	server := doc.MCPServers["theora"]
	insist(len(doc.MCPServers) == 1 && server.Type == "http", "expected one Theora server")
	a.host.URL = server.URL
	a.host.Headers = append(a.host.Headers, struct{ Name, Value string }{"Authorization", server.Headers["Authorization"]})
	var msg struct {
		Type    string
		Message struct {
			Role    string
			Content []wire
		}
	}
	mustFixture(a.input.Decode(&msg))
	insist(msg.Type == "user" && msg.Message.Role == "user" && len(msg.Message.Content) > 0, "missing user input")
	return fixtureJSON(msg.Message.Content)
}
func (a *fixtureAgent) control(tool string, args wire, want string) {
	claudeEvent(wire{"type": "control_request", "request_id": "permission-1", "request": wire{"subtype": "can_use_tool", "tool_name": tool, "tool_use_id": "tc1", "input": args}})
	var reply struct {
		Type     string
		Response struct {
			Subtype   string
			RequestID string `json:"request_id"`
			Response  struct {
				Behavior     string
				UpdatedInput wire
			}
		}
	}
	mustFixture(a.input.Decode(&reply))
	r := reply.Response
	insist(reply.Type == "control_response" && r.Subtype == "success" && r.RequestID == "permission-1" && r.Response.Behavior == want, reply)
	if want == "allow" {
		insist(fixtureJSON(args) == fixtureJSON(r.Response.UpdatedInput), reply)
	}
}
func (a *fixtureAgent) claudeReply(key, prompt string) string {
	tools := a.listedTools()
	require := func(names ...string) {
		for _, n := range names {
			insist(slices.Contains(tools, n), "missing "+n+" in "+strings.Join(tools, ","))
		}
	}
	a.control("Bash", wire{"command": "pwd"}, "deny")
	switch {
	case strings.Contains(a.instructions, "Theora 역할: assistant"):
		require("read", "write", "search", "edit", "shell", "shell_output", "shell_stop", "recall", "todo", "task_add", "task_stop", "canvas_put", "ask_human", "web_read")
		return a.claudeAssistant(key, prompt)
	case strings.Contains(a.instructions, "Theora 역할: orchestrator"), strings.Contains(a.instructions, "Theora 역할: reader"):
		entries, err := os.ReadDir(".")
		mustFixture(err)
		insist(len(entries) == 0, entries)
		for _, name := range []string{"shell", "read", "edit", "write", "search"} {
			insist(!slices.Contains(tools, name), tools)
		}
		a.control("mcp__theora__read", wire{"path": "CLAUDE.md"}, "deny")
		if strings.Contains(a.instructions, "Theora 역할: reader") {
			require("result")
			args := wire{"found": true, "title": "Claude evidence"}
			a.invoke("result", args)
			break
		}
		require("spawn", "wait", "answer", "review", "fix", "decide", "rollback", "propose_done", "handoff")
		out := a.invoke("spawn", wire{"description": "write edition", "wait": true})
		insist(strings.Contains(out, "edition complete"), out)
		a.invoke("propose_done", wire{"reason": "edition ready"})
	case strings.Contains(a.instructions, "Theora 역할: implementer"):
		require("read", "write", "search", "edit", "shell", "shell_output", "shell_stop", "ask", "report", "recall")
		a.invoke("write", wire{"path": "edition.txt", "content": "draft"})
		a.invoke("edit", wire{"path": "edition.txt", "old": "draft", "new": "approved"})
		out := a.invoke("shell", wire{"command": "echo checked"})
		insist(strings.Contains(out, "checked"), out)
		a.invoke("report", wire{"status": "done", "summary": "edition complete"})
	case strings.Contains(a.instructions, "Theora 역할: reviewer"):
		require("read", "search", "shell", "report", "recall")
		insist(!slices.Contains(tools, "write") && !slices.Contains(tools, "edit"), tools)
		a.control("mcp__theora__write", wire{"path": "edition.txt", "content": "no"}, "deny")
		out := a.invoke("read", wire{"path": "edition.txt"})
		insist(strings.Contains(out, "approved"), out)
		a.invoke("report", wire{"findings": []wire{}})
	default:
		panic("missing role")
	}
	return "done"
}
func (a *fixtureAgent) claudeAssistant(key, prompt string) string {
	switch {
	case strings.Contains(prompt, "interrupt-now"):
		cmd := exec.Command(os.Args[0], "descendant")
		stdout, err := cmd.StdoutPipe()
		mustFixture(err)
		mustFixture(cmd.Start())
		var addr string
		_, err = fmt.Fscanln(stdout, &addr)
		mustFixture(err)
		claudeDelta(addr + " " + a.host.URL)
		time.Sleep(time.Minute)
	case strings.Contains(prompt, "srt-probe"):
		file := filepath.ToSlash(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "fixture-login"))
		codexFile := filepath.ToSlash(filepath.Join(codexHome(os.Getenv("HOME"), codexID), "fixture-login"))
		out := a.invoke("shell", wire{"command": `if cat "` + file + `" >/dev/null 2>&1 || cat "` + codexFile + `" >/dev/null 2>&1; then echo exposed; else echo isolated; fi`})
		insist(strings.Contains(out, "isolated") && !strings.Contains(out, "exposed"), out)
		return "isolated"
	case strings.Contains(prompt, "ask-card"):
		claudeEvent(wire{"type": "system", "subtype": "init", "session_id": "session-" + key + "-" + a.model})
		claudeEvent(wire{"type": "stream_event", "event": wire{"type": "message_start", "message": wire{"usage": wire{"input_tokens": 50, "cache_read_input_tokens": 30, "cache_creation_input_tokens": 12}}}})
		claudeDelta("ask")
		claudeDelta("ing ")
		args := wire{"path": "approved.txt", "content": "allowed"}
		claudeEvent(wire{"type": "assistant", "message": wire{"content": []wire{{"type": "text", "text": "asking "}, {"type": "tool_use", "name": "mcp__theora__write", "id": "tc1", "input": args}}}})
		a.invoke("write", args)
		return "approved"
	default:
		return a.claudeHistory(key, prompt)
	}
	return ""
}

func (a *fixtureAgent) claudeReadAndEdit() {
	const path = "edition.txt"
	patch := func(text, replacement string) {
		_, ref, ok := strings.Cut(text, "read_id=")
		var id int
		_, err := fmt.Sscanf(ref, "%d", &id)
		insist(ok && err == nil && id > 0, text)
		a.invoke("edit", wire{"path": path, "read_id": id, "patch": []wire{{"start_line": 1, "end_line": 1, "new": replacement}}})
	}
	patch(a.invoke("read", wire{"path": path, "start_line": 1}), "revised")
	patch(a.invoke("search", wire{"pattern": "revised", "glob": path}), "finished")
	result := a.mcp("tools/call", wire{"name": "read", "arguments": wire{"path": "view.png"}})
	content := result["content"].([]any)
	insist(result["isError"] == false && len(content) == 2, result)
	img := content[1].(wire)
	data, err := os.ReadFile("view.png")
	mustFixture(err)
	insist(img["type"] == "image" && img["mimeType"] == "image/png" && img["data"] == base64.StdEncoding.EncodeToString(data), result)
}

func (a *fixtureAgent) claudeHistory(key, prompt string) string {
	switch {
	case strings.Contains(prompt, "change-model"):
		insist(!a.resumed && a.model == "opus" && strings.Contains(prompt, "first-message"), prompt)
		return "changed"
	case strings.Contains(prompt, "switch-api"):
		insist(key == claudeID && a.resumed, "wrong API handoff")
		a.invoke("todo", wire{"items": []wire{{"body": "before API", "status": "todo"}}})
		claudeEvent(wire{"type": "assistant", "error": "authentication_failed", "message": wire{"content": []wire{}}})
		claudeEvent(wire{"type": "result", "is_error": true, "subtype": "error_during_execution", "result": "request id req_53748c429603"})
		return ""
	case strings.Contains(prompt, "switch-account"):
		if key == claudeID+"-2" {
			insist(a.resumed && !strings.Contains(prompt, "first-message"), "failed to resume second account")
			a.invoke("todo", wire{"items": []wire{{"body": "before quota", "status": "todo"}}})
			claudeRate("rejected")
			claudeEvent(wire{"type": "result", "is_error": true, "subtype": "error_during_execution", "result": "request id req_53748c401603"})
			return ""
		}
		insist(!a.resumed, "session reused across accounts")
		for _, word := range []string{"first-message", "before quota", "할 일 목록을 저장함"} {
			insist(strings.Contains(prompt, word), prompt)
		}
		return "recovered"
	case strings.Contains(prompt, "next-message"):
		insist(a.resumed && !strings.Contains(prompt, "first-message"), "missing resume or replayed history")
		return "resumed"
	default:
		return a.claudeFirst(key, prompt)
	}
}

func (a *fixtureAgent) claudeFirst(key, prompt string) string {
	insist(!a.resumed && a.model == "sonnet" && strings.Contains(prompt, "first-message"), prompt)
	args := wire{"path": "CLAUDE.md"}
	out := a.invoke("read", args)
	insist(strings.Contains(out, "Check the project files"), out)
	replay := a.sendMCP("tools/call", wire{"name": "read", "arguments": args})
	insist(replay["isError"] == true, replay)
	accounts := []string{os.Getenv("CLAUDE_CONFIG_DIR")}
	if key == claudeID {
		accounts = append(accounts, codexHome(os.Getenv("HOME"), codexID))
	}
	for _, account := range accounts {
		path := filepath.Join(account, "fixture-login")
		_, err := os.Stat(path)
		mustFixture(err)
		denied := a.mcp("tools/call", wire{"name": "read", "arguments": wire{"path": path}})
		insist(denied["isError"] == true && strings.Contains(fixtureJSON(denied), "거부"), denied)
	}
	if key == claudeID {
		insist(strings.Contains(prompt, "review @../private.txt") && !strings.Contains(prompt, "private marker"), prompt)
		a.claudeReadAndEdit()
	}
	return "answer from " + key
}
