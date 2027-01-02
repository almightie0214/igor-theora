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

// claudeRate sends a limit event as Claude Code 2.1.353 does: the event's own window carries no
// use while allowed, and every window's use comes beside it.
func claudeRate(status string) {
	hour, week := time.Now().Add(time.Hour).Unix(), time.Now().Add(72*time.Hour).Unix()
	claudeEvent(wire{"type": "rate_limit_event", "rate_limit_info": wire{"status": status, "resetsAt": hour, "rateLimitType": "five_hour",
		"overageStatus": "rejected", "isUsingOverage": false, "unifiedWindows": wire{
			"five_hour": wire{"utilization": .25, "resetsAt": hour, "status": status},
			"seven_day": wire{"utilization": .08, "resetsAt": week, "status": "allowed"},
		}}})
}
func claudeOption(flag string) string {
	i := slices.Index(os.Args, flag)
	insist(i > 0 && i+1 < len(os.Args), flag)
	return os.Args[i+1]
}

// claudeModels are the models the fixture's aliases stand for.
var claudeModels = map[string]string{"sonnet": "claude-sonnet-5-5", "opus": "claude-opus-5-5", "haiku": "claude-haiku-5-5"}

// claudeUsage answers a local /usage run as Claude Code 2.1.353 does: the start names the model
// the alias resolved to, and no model request follows.
func claudeUsage() {
	insist(slices.Contains(os.Args, "--no-session-persistence") && claudeOption("--output-format") == "stream-json", "usage run")
	// Without --model, Claude Code starts on its default.
	model := claudeModels["opus"]
	if slices.Contains(os.Args, "--model") {
		var ok bool
		model, ok = claudeModels[claudeOption("--model")]
		insist(ok, claudeOption("--model"))
	}
	claudeEvent(wire{"type": "system", "subtype": "init", "model": model, "session_id": "usage"})
	resets := func(after time.Duration) string { return time.Now().Add(after).Format("Jan 2, 3pm") + " (Asia/Seoul)" }
	text := "You are currently using your subscription to power your Claude Code usage\n\n" +
		"Current session: 25% used · 2h 40m of 5h · resets " + resets(2*time.Hour) + "\n" +
		"Current week (all models): 8% used · day 3 of 7 · resets " + resets(72*time.Hour) + "\n" +
		"Current week (Fable): 0% used · resets " + resets(72*time.Hour) + "\n\nWhat's contributing to your usage?\n"
	claudeEvent(wire{"type": "assistant", "message": wire{"model": "<synthetic>", "content": []wire{{"type": "text", "text": text}}}})
	claudeEvent(wire{"type": "result", "subtype": "success", "result": text, "total_cost_usd": 0, "usage": wire{"input_tokens": 0, "output_tokens": 0}})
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
	if os.Args[len(os.Args)-1] == "/usage" {
		claudeUsage()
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
	// Theora's instructions replace Claude Code's default system prompt instead of following it.
	system := claudeOption("--system-prompt-file")
	insist(claudeOption("--system-prompt-snapshot") == "off", "stale role on resume")
	insist(!slices.ContainsFunc(os.Args, func(arg string) bool { return strings.HasPrefix(arg, "--append-system-prompt") }), "default prompt kept")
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
	a.role = agentRole(tools)
	require := func(names ...string) {
		for _, n := range names {
			insist(slices.Contains(tools, n), "missing "+n+" in "+strings.Join(tools, ","))
		}
	}
	a.control("Bash", wire{"command": "pwd"}, "deny")
	switch {
	case a.role == "assistant":
		require("read", "write", "search", "edit", "shell", "shell_output", "shell_stop", "recall", "todo", "task_add", "task_stop", "canvas_put", "ask_human", "web_read")
		if answer, ok := a.claudePlans(prompt); ok {
			return answer
		}
		return a.claudeAssistant(key, prompt)
	case a.role == "orchestrator", a.role == "reader":
		entries, err := os.ReadDir(".")
		mustFixture(err)
		insist(len(entries) == 0, entries)
		for _, name := range []string{"shell", "read", "edit", "write", "search"} {
			insist(!slices.Contains(tools, name), tools)
		}
		a.control("mcp__theora__read", wire{"path": "CLAUDE.md"}, "deny")
		if a.role == "reader" {
			require("result")
			args := wire{"found": true, "title": "Claude evidence"}
			a.invoke("result", args)
			break
		}
		require("spawn", "wait", "answer", "review", "fix", "decide", "rollback", "propose_done", "handoff")
		out := a.invoke("spawn", wire{"description": "write edition", "wait": true})
		insist(strings.Contains(out, "edition complete"), out)
		a.invoke("propose_done", wire{"reason": "edition ready"})
	case a.role == "implementer":
		require("read", "write", "search", "edit", "shell", "shell_output", "shell_stop", "ask", "report", "recall")
		a.invoke("write", wire{"path": "edition.txt", "content": "draft"})
		a.invoke("edit", wire{"path": "edition.txt", "old": "draft", "new": "approved"})
		out := a.invoke("shell", wire{"command": "echo checked"})
		insist(strings.Contains(out, "checked"), out)
		a.invoke("report", wire{"status": "done", "summary": "edition complete"})
	case a.role == "reviewer":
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
	case strings.Contains(prompt, "answer-now"):
		insist(!a.resumed && strings.Contains(prompt, "thinking aloud"), prompt)
		return "got answer-now"
	case strings.Contains(prompt, "mid-answer"):
		// Write without a tool call, so nothing brings a word along.
		claudeDelta("thinking aloud")
		time.Sleep(time.Minute)
	case strings.Contains(prompt, "extra-word"):
		// The word came between two tool calls, and the turn began again with it.
		return "got extra-word"
	case strings.Contains(prompt, "mid-turn"):
		// Keep working until a word sent during the turn comes back in a tool result, or in place of one: a call that
		// had not begun when the word came does not run.
		claudeDelta("waiting")

		for range 1500 {
			result := a.mcp("tools/call", wire{"name": "todo", "arguments": wire{"items": []wire{{"body": "wait", "status": "done"}}}})
			out := result["content"].([]any)[0].(wire)["text"].(string)
			if _, notice, ok := strings.Cut(out, "\n\n"); ok {
				_, word, _ := strings.Cut(notice, "\n")
				return "got " + word
			}
			insist(result["isError"] == false, result)
			time.Sleep(20 * time.Millisecond)
		}
		panic("no word arrived during the turn")
	case strings.Contains(prompt, "company-order"):
		return "company " + key + " " + a.model
	case strings.Contains(prompt, "card-wait"):
		return a.claudeCards()
	case strings.Contains(prompt, "srt-probe"):
		file := filepath.ToSlash(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "fixture-login"))
		codexFile := filepath.ToSlash(filepath.Join(codexHome(os.Getenv("HOME"), codexID), "fixture-login"))
		out := a.invoke("shell", wire{"command": `if cat "` + file + `" >/dev/null 2>&1 || cat "` + codexFile + `" >/dev/null 2>&1; then echo exposed; else echo isolated; fi`})
		insist(strings.Contains(out, "isolated") && !strings.Contains(out, "exposed") && strings.Contains(out, "writes=true"), out)
		out = a.invoke("shell", wire{"command": "echo allowed> allowed.txt", "writes": true})
		insist(strings.Contains(out, "exit_code=0"), out)
		return "isolated"
	case strings.Contains(prompt, "ask-card"):
		claudeEvent(wire{"type": "system", "subtype": "init", "session_id": "session-" + key + "-" + a.model})
		claudeEvent(wire{"type": "stream_event", "event": wire{"type": "message_start", "message": wire{"usage": wire{"input_tokens": 50, "cache_read_input_tokens": 30, "cache_creation_input_tokens": 12}}}})
		// A first message before a tool call, as Claude Code streams it, then the next message's words.
		claudeEvent(wire{"type": "stream_event", "event": wire{"type": "content_block_start", "content_block": wire{"type": "text", "text": ""}}})
		claudeDelta("check")
		claudeDelta("ing")
		claudeEvent(wire{"type": "assistant", "message": wire{"content": []wire{{"type": "text", "text": "checking"}}}})
		a.invoke("todo", wire{"items": []wire{{"body": "ask", "status": "done"}}})
		claudeEvent(wire{"type": "stream_event", "event": wire{"type": "message_start", "message": wire{"usage": wire{"input_tokens": 50}}}})
		claudeEvent(wire{"type": "stream_event", "event": wire{"type": "content_block_start", "content_block": wire{"type": "text", "text": ""}}})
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

// claudeCards calls ask_human as Claude Code does: it abandons a call whose reply has not begun
// within 60 seconds, so the reply must begin while the card waits, and it may stop waiting.
func (a *fixtureAgent) claudeCards() string {
	args := wire{"questions": []wire{{"question": "계속할까요?", "header": "진행", "options": []wire{{"label": "예", "description": "계속함"}, {"label": "아니오", "description": "멈춤"}}}}}
	call := wire{"name": "ask_human", "arguments": args}
	a.control("mcp__theora__ask_human", args, "allow")
	resp := a.openMCP("tools/call", call)
	mustFixture(os.WriteFile("card-open", nil, 0600))
	answer := mcpResult(mcpMessage(resp.Body))
	resp.Body.Close()
	text := answer["content"].([]any)[0].(wire)["text"].(string)
	insist(answer["isError"] == false && strings.Contains(text, `"예"`), answer)
	a.control("mcp__theora__ask_human", args, "allow")
	resp = a.openMCP("tools/call", call)
	// The test shows the card first, then lets the agent leave.
	for i := 0; ; i++ {
		if _, err := os.Stat("leave-card"); err == nil {
			break
		}
		insist(i < 1500, "card never shown")
		time.Sleep(20 * time.Millisecond)
	}
	resp.Body.Close()
	// Theora serves the next call only after it has ended the one left behind.
	a.invoke("todo", wire{"items": []wire{{"body": "after card", "status": "done"}}})
	return "left"
}

// claudePlans plays the turns about PDFs as Claude Code 2.1.353 does. Its model sees one only in the input of a turn. Without
// one that the API would not take it goes on by itself, and a turn that is too long for the model ends.
func (a *fixtureAgent) claudePlans(prompt string) (answer string, ok bool) {
	holds := func(name string) bool {
		return strings.Contains(prompt, `"type":"document"`) && strings.Contains(prompt, base64.StdEncoding.EncodeToString(testPDF(name)))
	}
	told := func(name string) bool {
		return strings.Contains(prompt, "[첨부 파일] "+name+"\\n모델 제공자가 이 PDF를 받지 않아")
	}
	read := func(name string) {
		a.mcp("tools/call", wire{"name": "read", "arguments": wire{"path": name}})
		panic("the turn went on without " + name)
	}
	switch {
	case strings.Contains(prompt, "read-long") && holds("long.pdf"):
		claudeEvent(wire{"type": "result", "is_error": true, "subtype": "success", "result": "Prompt is too long · the request is ~250000 tokens (limit 200000)"})
		return "", true
	case strings.Contains(prompt, "read-long") && !told("long.pdf"):
		read("long.pdf")
	case strings.Contains(prompt, "read-long"):
		insist(holds("plan.pdf") && holds("sent.pdf"), "lost the plans the model had")
		return "long plan missed", true
	case strings.Contains(prompt, "odd-attached") && holds("odd.pdf"):
		claudeEvent(wire{"type": "assistant", "error": "invalid_request", "message": wire{"content": []wire{{"type": "text", "text": "API Error: a document in the conversation could not be processed and was removed. Re-read the file with a different approach if you still need it."}}}})
		time.Sleep(200 * time.Millisecond)
		return "went on alone", true
	case strings.Contains(prompt, "odd-attached"):
		insist(told("odd.pdf"), prompt)
		a.invoke("todo", wire{"items": []wire{{"body": "ask for the odd plan as text", "status": "done"}}})
		return "odd plan missed", true
	case strings.Contains(prompt, "sent-meanwhile"):
		insist(holds("sent.pdf"), "the plan that came meanwhile is missing")
		return "sent plan read", true
	case strings.Contains(prompt, "ask-first"):
		// The card closes for the words that come, and they go along with its result.
		a.mcp("tools/call", wire{"name": "ask_human", "arguments": wire{"questions": []wire{{"question": "Which plan?", "header": "Plan", "options": []wire{}}}}})
		panic("the turn went on without the plan that came meanwhile")
	case strings.Contains(prompt, "read-plan") && !holds("plan.pdf"):
		read("plan.pdf")
	case strings.Contains(prompt, "read-plan"):
		return "plan read", true
	}
	return "", false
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
		insist(!a.resumed && a.model == "claude-opus-5-5" && strings.Contains(prompt, "first-message"), prompt)
		return "changed"
	case strings.Contains(prompt, "switch-api"):
		insist(key == claudeID && a.resumed, "wrong API handoff")
		a.invoke("todo", wire{"items": []wire{{"body": "before API", "status": "done"}}})
		claudeEvent(wire{"type": "assistant", "error": "authentication_failed", "message": wire{"content": []wire{}}})
		claudeEvent(wire{"type": "result", "is_error": true, "subtype": "error_during_execution", "result": "request id req_53748c429603"})
		return ""
	case strings.Contains(prompt, "switch-account"):
		if key == claudeID+"-2" {
			insist(a.resumed && !strings.Contains(prompt, "first-message"), "failed to resume second account")
			a.invoke("todo", wire{"items": []wire{{"body": "before quota", "status": "done"}}})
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
	insist(!a.resumed && a.model == "claude-sonnet-5-5" && strings.Contains(prompt, "first-message"), prompt)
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
