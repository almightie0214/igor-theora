package main_test

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	codexID          = "codex-cli"
	missingThread    = "01a29563-5342-7f53-a601-53748c0de603"
	missingThread429 = "01a29563-5342-7f53-a601-53748c429603"
)

func codexHome(profile, key string) string {
	return filepath.Join(profile, ".theora", "secrets", "cli-accounts", codexID, key)
}

func (a *fixtureAgent) codexRead() wire {
	var msg wire
	mustFixture(a.input.Decode(&msg))
	insist(msg["jsonrpc"] == "2.0", msg)
	return msg
}

func (a *fixtureAgent) runCodexFixture() {
	home := os.Getenv("CODEX_HOME")
	key := filepath.Base(home)
	insist(home == codexHome(os.Getenv("HOME"), key), home)
	insist(os.Getenv("OPENAI_API_KEY") == "" && os.Getenv("CODEX_API_KEY") == "" && os.Getenv("OPENAI_BASE_URL") == "", "foreign credentials")
	login := filepath.Join(home, "fixture-login")
	switch strings.Join(os.Args[1:], " ") {
	case "login":
		mustFixture(os.WriteFile(login, []byte(key), 0600))
		return
	case "login status":
		data, err := os.ReadFile(login)
		if err != nil || string(data) != key {
			os.Exit(1)
		}
		mustFixture(os.WriteFile(filepath.Join(home, "status"), []byte(key), 0600))
		return
	case "descendant":
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		mustFixture(err)
		fmt.Println(ln.Addr())
		time.Sleep(time.Minute)
		return
	case "app-server --stdio":
		insist(string(claudeFile(filepath.Join(home, "status"))) == key, "missing login status")
	default:
		panic(os.Args)
	}
	a.codexServer(home, key)
}

func (a *fixtureAgent) codexServer(home, key string) {
	var id any = 1
	defer func() {
		if e := recover(); e != nil {
			fmt.Printf("%s\n", fixtureJSON(wire{"id": id, "error": wire{"code": -32602, "message": fmt.Sprint(e)}}))
		}
	}()
	init := a.codexRead()
	info := init["params"].(wire)["clientInfo"].(wire)
	insist(init["method"] == "initialize" && info["name"] == "theora" && info["title"] == "Theora" && info["version"] != "", info)
	// Real app-server omits jsonrpc on outbound packets.
	fmt.Println(fixtureJSON(wire{"id": init["id"], "result": wire{"codexHome": home}}))
	ready := a.codexRead()
	insist(ready["method"] == "initialized" && ready["id"] == nil, ready)
	for {
		req := a.codexRead()
		id = req["id"]
		p := req["params"].(wire)
		var result wire
		switch req["method"] {
		case "account/read":
			result = wire{"account": wire{"type": "chatgpt", "email": key + "@example.org", "planType": "plus"}}
		case "model/list":
			name, cursor := "astra", "more"
			if p["cursor"] == "more" {
				name, cursor = "second", ""
			}
			result = wire{"nextCursor": cursor, "data": []wire{{"id": name, "model": name, "supportedReasoningEfforts": []wire{{"reasoningEffort": "low"}, {"reasoningEffort": "high"}}, "serviceTiers": []wire{{"id": "priority"}}}}}
		case "account/rateLimits/read":
			result = codexRates(25)
		case "thread/start", "thread/resume":
			a.codexThread(key, req)
			a.codexPrompt(key)
			return
		default:
			panic(req)
		}
		rpc(wire{"id": req["id"], "result": result})
	}
}

func codexRates(used int) wire {
	return wire{"rateLimits": wire{"limitId": "codex", "primary": wire{"usedPercent": used, "windowDurationMins": 300, "resetsAt": time.Now().Add(time.Hour).Unix()}, "secondary": wire{"usedPercent": 12, "windowDurationMins": 10080}}}
}

func (a *fixtureAgent) codexThread(key string, msg wire) {
	p := msg["params"].(wire)
	cwd := p["cwd"].(string)
	if want := os.Getenv("THEORA_EXPECT_PROJECT"); want != "" {
		insist(strings.EqualFold(cwd, want), fmt.Sprintf("thread cwd: %q, want %q", cwd, want))
	}
	mustFixture(os.Chdir(cwd))
	insist(p["sandbox"] == "read-only" && p["approvalsReviewer"] == "user" && p["approvalPolicy"] == "untrusted", "wrong workspace or approval policy")
	a.model = p["model"].(string)
	a.scenario = "thread-" + key + "-" + a.model
	if a.model == "second" {
		if msg["method"] == "thread/resume" {
			lost := p["threadId"].(string)
			insist(lost == missingThread || lost == missingThread429, lost)
			rpc(wire{"id": msg["id"], "error": wire{"code": -32600, "message": "no rollout found for thread id " + lost}})
			msg = a.codexRead()
			p = msg["params"].(wire)
			insist(msg["method"] == "thread/start" && p["threadId"] == nil && p["excludeTurns"] == nil && p["model"] == a.model, msg)
			if lost == missingThread {
				a.scenario = missingThread429
			}
		} else {
			a.scenario = missingThread
		}
	}
	a.resumed = msg["method"] == "thread/resume"
	if a.resumed {
		insist(p["threadId"] == a.scenario, "foreign resume")
	}
	a.instructions = p["developerInstructions"].(string)
	server := p["config"].(wire)["mcp_servers"].(wire)["theora"].(wire)
	// Codex ends MCP calls after 60 seconds unless told otherwise; a question card waits longer.
	insist(server["tool_timeout_sec"].(float64) >= 24*60*60, server)
	a.host.URL = server["url"].(string)
	a.host.Headers = append(a.host.Headers, struct{ Name, Value string }{"Authorization", server["http_headers"].(wire)["Authorization"].(string)})
	a.role = agentRole(a.listedTools())
	if a.role == "reader" {
		entries, err := os.ReadDir(".")
		mustFixture(err)
		insist(!a.resumed && len(entries) == 0, entries)
	} else if a.role == "assistant" {
		a.tools("todo", "recall", "task_add")
	}
	rpc(wire{"method": "mcpServer/startupStatus/updated", "params": wire{"name": "other", "status": "failed", "error": "unrelated optional server failed"}})
	rpc(wire{"id": msg["id"], "result": wire{"thread": wire{"id": a.scenario}}})
}

func (a *fixtureAgent) codexNotify(method string, p wire) {
	p["threadId"] = a.scenario
	p["turnId"] = "turn-1"
	fmt.Println(fixtureJSON(wire{"method": method, "params": p}))
}

func (a *fixtureAgent) codexPrompt(key string) {
	msg := a.codexRead()
	p := msg["params"].(wire)
	insist(msg["method"] == "turn/start" && p["threadId"] == a.scenario && p["model"] == a.model && p["effort"] == "low", p)
	insist(p["serviceTier"] == "priority", "wrong tier")
	prompt := fixtureJSON(p["input"])
	turn := wire{"id": "turn-1", "status": "inProgress"}
	rpc(wire{"id": msg["id"], "result": wire{"turn": turn}})
	a.codexNotify("turn/started", wire{"turn": turn})
	turn["status"] = "completed"
	var answer string
	if a.role == "reader" {
		a.codexReader(p["input"].([]any)[0].(wire)["text"].(string), prompt)
	} else if a.role != "assistant" {
		a.codexTask()
	} else {
		answer = a.codexReply(key, prompt, turn)
	}
	if turn["status"] == "completed" {
		a.codexNotify("item/agentMessage/delta", wire{"delta": answer, "itemId": "last"})
		a.codexNotify("item/completed", wire{"item": wire{"id": "last", "type": "agentMessage", "text": answer, "phase": "final_answer"}})
	}
	fmt.Println(fixtureJSON(wire{"method": "turn/completed", "params": wire{"threadId": a.scenario, "turn": turn}}))
}

func (a *fixtureAgent) codexReply(key, prompt string, turn wire) string {
	if answer, ok := a.codexCut(prompt); ok {
		return answer
	}
	switch {
	case strings.Contains(prompt, "auto-patch"):
		a.codexPatches()
		return "patch verified"
	case strings.Contains(prompt, "ask-card"):
		a.codexCards()
		return "approved"
	case strings.Contains(prompt, "judged-shell"):
		a.codexApproval("commandExecution", "exec-1", "decline", wire{"command": "echo judged"})
		return "judged"
	case strings.Contains(prompt, "own-shell"):
		for _, id := range []string{"exec-1", "exec-2"} {
			a.codexApproval("commandExecution", id, "accept", wire{"command": "echo same"})
		}
		return "ran twice"
	case strings.Contains(prompt, "recover-thread"):
		return a.codexRecovered(key, prompt)
	case strings.Contains(prompt, "change-model"):
		insist(!a.resumed && a.model == "second" && strings.Contains(prompt, "first-message"), prompt)
		return "changed"
	case strings.Contains(prompt, "switch-"):
		return a.codexFallback(key, prompt, turn)
	case strings.Contains(prompt, "next-message"):
		insist(a.resumed && !strings.Contains(prompt, "first-message"), prompt)
		a.codexNotify("thread/tokenUsage/updated", wire{"tokenUsage": wire{"last": wire{"inputTokens": 20, "outputTokens": 4}, "total": wire{"inputTokens": 112, "outputTokens": 11}}})
		a.codexNotify("thread/tokenUsage/updated", wire{"tokenUsage": wire{"last": wire{"inputTokens": 40, "outputTokens": 2}, "total": wire{"inputTokens": 152, "outputTokens": 13}}})
		return "resumed"
	}
	insist(!a.resumed && strings.Contains(prompt, "first-message"), prompt)
	a.codexTodo("from Codex")
	a.codexNotify("item/completed", wire{"item": wire{"id": "command-1", "type": "commandExecution", "command": "pwd", "aggregatedOutput": "native evidence", "status": "completed"}})
	tokens := wire{"inputTokens": 92, "outputTokens": 7, "cachedInputTokens": 30, "reasoningOutputTokens": 1, "cacheWriteInputTokens": 2}
	a.codexNotify("thread/tokenUsage/updated", wire{"tokenUsage": wire{"last": tokens, "total": tokens}})
	return "answer from " + key
}

// codexPlan plays the turns about a PDF, which Codex does not take.
func (a *fixtureAgent) codexPlan(prompt string) (answer string, ok bool) {
	switch {
	case strings.Contains(prompt, "plan-attached"):
		insist(strings.Contains(prompt, "[첨부 파일] plan.pdf\\n모델 제공자가 이 PDF를 받지 않아"), prompt)
		if !strings.Contains(prompt, "after-plan") {
			a.codexTodo("ask for the plan as text")
			return "plan missed", true
		}
		// Another thread gets all of the record.
		insist(!a.resumed && strings.Contains(prompt, "first-message") && strings.Contains(prompt, "ask for the plan as text") && strings.Contains(prompt, "plan missed"), prompt)
		if strings.Contains(prompt, "after-plan-again") {
			return "plan still missed", true
		}
		return "plan remembered", true
	}
	return "", false
}

func (a *fixtureAgent) codexRecovered(key, prompt string) string {
	insist(!a.resumed && key == codexID && a.model == "second", prompt)
	for _, text := range []string{"first-message", "native evidence", "할 일 목록을 저장함", "resumed", "changed"} {
		insist(strings.Contains(prompt, text), prompt)
	}
	if strings.Contains(prompt, "recover-thread-again") {
		insist(a.scenario == "thread-"+key+"-second" && strings.Contains(prompt, "restored once"), prompt)
		return "restored twice"
	}
	insist(a.scenario == missingThread429, a.scenario)
	return "restored once"
}

func (a *fixtureAgent) codexTodo(body string) {
	out := a.codexHost("todo", wire{"items": []wire{{"body": body, "status": "done"}}})
	insist(strings.Contains(out, "할 일 목록을 저장함"), out)
}

func (a *fixtureAgent) codexReader(text, prompt string) {
	var brief struct{ URL, Question string }
	mustFixture(json.Unmarshal([]byte(text), &brief))
	a.codexApproval("commandExecution", "native", "decline", wire{"command": "pwd"})
	result := wire{"found": true, "title": "Codex evidence"}
	if strings.HasSuffix(brief.URL, "/plan.pdf") {
		if !strings.Contains(prompt, "[도구 결과]") {
			a.codexHost("fetch", wire{"url": brief.URL})
			panic("the turn went on without the PDF")
		}
		insist(strings.Contains(prompt, "[첨부 파일] plan.pdf\\n모델 제공자가 이 PDF를 받지 않아"), prompt)
		result = wire{"found": false, "items": []string{"Codex reads no PDF"}}
	} else if brief.URL != "" {
		insist(brief.Question == "Opening time?", brief)
		a.tools("result", "fetch")
		out := a.codexHost("fetch", wire{"url": brief.URL})
		insist(strings.Contains(out, "Doors open at noon."), out)
		result["quotes"] = []wire{{"text": "Doors open at noon.", "source": brief.URL}}
	} else {
		tools := a.listedTools()
		insist(brief.Question == "Edition?" && len(tools) == 1 && tools[0] == "result", tools)
	}
	insist(a.codexHost("result", result) == "ok", result)
}

func (a *fixtureAgent) codexHost(tool string, args wire) string {
	item := wire{"id": "call-" + tool, "type": "mcpToolCall", "server": "theora", "tool": tool, "status": "inProgress", "arguments": args}
	a.codexNotify("item/started", wire{"item": item})
	id := 0
	ask := func(thread, turn, server, kind, name, want string) {
		meta := wire{"codex_approval_kind": kind, "persist": []string{"session", "always"}, "tool_name": name, "tool_params": args}
		params := wire{"threadId": thread, "turnId": turn, "serverName": server, "mode": "form", "_meta": meta, "requestedSchema": wire{"type": "object", "properties": wire{}}}
		fmt.Println(fixtureJSON(wire{"method": "mcpServer/elicitation/request", "id": id, "params": params}))
		reply := a.codexRead()
		result := reply["result"].(wire)
		insist(reply["id"] == float64(id) && result["action"] == want && result["_meta"] == nil, reply)
		if want == "accept" {
			insist(len(result["content"].(wire)) == 0, result)
		}
		id++
	}
	ask("other", "turn-1", "theora", "mcp_tool_call", tool, "decline")
	ask(a.scenario, "old", "theora", "mcp_tool_call", tool, "decline")
	ask(a.scenario, "turn-1", "foreign", "mcp_tool_call", tool, "decline")
	ask(a.scenario, "turn-1", "theora", "other", tool, "decline")
	a.codexNotify("item/started", wire{"item": wire{"type": "mcpToolCall", "id": "foreign", "server": "theora", "tool": "write", "status": "inProgress"}})
	ask(a.scenario, "turn-1", "theora", "mcp_tool_call", "write", "decline")
	ask(a.scenario, "turn-1", "theora", "mcp_tool_call", tool, "accept")
	ask(a.scenario, "turn-1", "theora", "mcp_tool_call", tool, "decline")
	out := a.invoke(tool, args)
	item["status"], item["result"] = "completed", wire{"content": []wire{{"type": "text", "text": out}}}
	a.codexNotify("item/completed", wire{"item": item})
	ask(a.scenario, "turn-1", "theora", "mcp_tool_call", tool, "decline")
	return out
}

func (a *fixtureAgent) codexFallback(key, prompt string, turn wire) string {
	switch {
	case strings.Contains(prompt, "switch-api"):
		insist(a.resumed && key == codexID && !strings.Contains(prompt, "first-message"), prompt)
		a.codexTodo("before API")
		turn["status"] = "failed"
		turn["error"] = wire{"message": "unexpected status 403 Forbidden: Access denied for this account", "codexErrorInfo": wire{"httpConnectionFailed": wire{"httpStatusCode": 403}}}
	case strings.Contains(prompt, "switch-account"):
		if key == codexID+"-2" {
			insist(a.resumed && !strings.Contains(prompt, "first-message"), prompt)
			a.codexTodo("before quota")
			a.codexNotify("account/rateLimits/updated", codexRates(100))
			turn["status"] = "failed"
			turn["error"] = wire{"message": "blocked", "codexErrorInfo": "usageLimitExceeded"}
		} else {
			insist(!a.resumed && strings.Contains(prompt, "first-message") && strings.Contains(prompt, "before quota") && strings.Contains(prompt, "native evidence"), prompt)
			return "recovered"
		}
	}
	return ""
}

func (a *fixtureAgent) codexApproval(kind, id, want string, p wire) {
	p["itemId"], p["threadId"], p["turnId"] = id, a.scenario, "turn-1"
	rpc(wire{"method": "item/" + kind + "/requestApproval", "params": p, "id": id})
	reply := a.codexRead()
	insist(reply["id"] == id && reply["result"].(wire)["decision"] == want, reply)
}

func (a *fixtureAgent) codexCards() {
	// Two agent messages in one turn, as around a tool call.
	a.codexNotify("item/agentMessage/delta", wire{"delta": "check", "itemId": "m0"})
	a.codexNotify("item/agentMessage/delta", wire{"delta": "ing", "itemId": "m0"})
	a.codexNotify("item/agentMessage/delta", wire{"delta": "asking ", "itemId": "m1"})
	item := wire{"id": "patch-1", "type": "fileChange", "changes": []wire{{"path": "note.txt", "kind": wire{"type": "add"}, "diff": "+approved"}}, "status": "inProgress"}
	a.codexNotify("item/started", wire{"item": wire{"id": "patch-1", "type": "fileChange", "status": "inProgress"}})
	a.codexNotify("item/fileChange/patchUpdated", wire{"itemId": "patch-1", "changes": item["changes"]})
	a.codexApproval("fileChange", "patch-1", "accept", wire{})
	mustFixture(os.WriteFile("note.txt", []byte("approved"), 0600))
	item["status"] = "completed"
	a.codexNotify("item/completed", wire{"item": item})
	a.codexApproval("commandExecution", "exec-2", "decline", wire{"command": "echo blocked"})
}

// codexCut plays the turns that a person cuts, by a stop or by words to be heard now, and those of codexPlan.
func (a *fixtureAgent) codexCut(prompt string) (answer string, ok bool) {
	switch {
	case strings.Contains(prompt, "interrupt-now"):
		a.codexInterrupt()
	case strings.Contains(prompt, "answer-now"):
		insist(!a.resumed && strings.Contains(prompt, "native finished"), prompt)
		return "got answer-now", true
	case strings.Contains(prompt, "mid-command"):
		a.codexCommand()
	default:
		return a.codexPlan(prompt)
	}
	return "", true
}

// codexCommand runs a command of the agent's own until the test lets it end, and only then may be told to stop.
func (a *fixtureAgent) codexCommand() {
	a.codexNotify("item/agentMessage/delta", wire{"delta": "running it", "itemId": "m1"})
	item := wire{"id": "command-1", "type": "commandExecution", "command": "make", "status": "inProgress"}
	a.codexNotify("item/started", wire{"item": item})
	for i := 0; ; i++ {
		if _, err := os.Stat("native-finish"); err == nil {
			break
		}
		insist(i < 1500, "command never let go")
		time.Sleep(20 * time.Millisecond)
	}
	item["status"], item["aggregatedOutput"] = "completed", "native finished"
	a.codexNotify("item/completed", wire{"item": item})
	msg := a.codexRead()
	insist(msg["method"] == "turn/interrupt", msg)
	time.Sleep(time.Minute)
}

func (a *fixtureAgent) codexInterrupt() {
	cmd := exec.Command(os.Args[0], "descendant")
	stdout, err := cmd.StdoutPipe()
	mustFixture(err)
	mustFixture(cmd.Start())
	var addr string
	_, err = fmt.Fscanln(stdout, &addr)
	mustFixture(err)
	a.codexNotify("item/agentMessage/delta", wire{"delta": addr + " " + a.host.URL, "itemId": "m1"})
	msg := a.codexRead()
	p := msg["params"].(wire)
	insist(msg["method"] == "turn/interrupt" && p["threadId"] == a.scenario && p["turnId"] == "turn-1", msg)
	mustFixture(os.WriteFile(filepath.Join(os.Getenv("CODEX_HOME"), "interrupted"), []byte("yes"), 0600))
	time.Sleep(time.Minute)
}
