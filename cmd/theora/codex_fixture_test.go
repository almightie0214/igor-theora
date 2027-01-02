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

const codexID = "codex-cli"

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
			if a.scenario != "" {
				a.codexNotify("turn/completed", wire{"turn": wire{"id": "turn-1", "status": "failed", "error": wire{"message": fmt.Sprint(e)}}})
			}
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
		case "thread/start":
			insist(init["params"].(wire)["capabilities"].(wire)["experimentalApi"] == true, init)
			a.codexThread(key, req)
			for {
				a.codexPrompt(key)
				a.resumed = true
			}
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
	insist(p["isolatedDynamicTools"] == true && p["ephemeral"] == true && len(p["environments"].([]any)) == 0 && p["config"] == nil, "native tools enabled")
	a.instructions = p["baseInstructions"].(string)
	insist(a.instructions != "" && p["developerInstructions"].(string) != "" && p["developerInstructions"] != a.instructions, "missing or duplicated instructions")
	for _, item := range p["dynamicTools"].([]any) {
		spec := item.(wire)
		insist(spec["inputSchema"] != nil && spec["deferLoading"] == false, spec)
		name := spec["name"].(string)
		insist(!strings.HasPrefix(name, "mcp__"), name)
		a.dynamic = append(a.dynamic, name)
	}
	a.role = agentRole(a.listedTools())
	if a.role == "reader" {
		entries, err := os.ReadDir(".")
		mustFixture(err)
		insist(!a.resumed && len(entries) == 0, entries)
	} else if a.role == "assistant" {
		a.tools("todo", "recall", "task_add")
	}
	result := wire{"thread": wire{"id": a.scenario}}
	if _, err := os.Stat(filepath.Join(os.Getenv("CODEX_HOME"), "unsupported")); os.IsNotExist(err) {
		result["isolatedDynamicTools"] = true
	}
	rpc(wire{"id": msg["id"], "result": result})
}

func (a *fixtureAgent) codexNotify(method string, p wire) {
	p["threadId"] = a.scenario
	p["turnId"] = "turn-1"
	fmt.Println(fixtureJSON(wire{"method": method, "params": p}))
}

func (a *fixtureAgent) codexPrompt(key string) {
	msg := a.codexRead()
	p := msg["params"].(wire)
	insist(msg["method"] == "turn/start" && p["threadId"] == a.scenario && p["model"] == a.model, p)
	if _, err := os.Stat(filepath.Join(os.Getenv("CODEX_HOME"), "unsupported")); err == nil {
		mustFixture(os.WriteFile(filepath.Join(os.Getenv("CODEX_HOME"), "unexpected-input"), nil, 0600))
	}
	if !strings.Contains(fixtureJSON(p["input"]), "planning-probe") {
		insist(p["effort"] == "low" && p["serviceTier"] == "priority", p)
	}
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
	case strings.Contains(prompt, "desk-probe"):
		a.tools("ext__desk__reserve")
		out := a.codexHost("ext__desk__reserve", wire{"subject": "slot"})
		insist(strings.Contains(out, "desk received reserve"), out)
		return "reserved"
	case strings.Contains(prompt, "planning-probe"):
		a.codexHost("write", wire{"path": "forbidden.txt", "content": "bad"})
		return "planning answer"
	case strings.Contains(prompt, "auto-patch"):
		return a.codexPatches(prompt)
	case strings.Contains(prompt, "ask-card"):
		a.codexCards()
		return "approved"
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
	a.codexApproval("commandExecution", "native", "decline", wire{"command": "pwd"})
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
	for _, text := range []string{"first-message", "from Codex", "할 일 목록을 저장함", "resumed", "changed"} {
		insist(strings.Contains(prompt, text), prompt)
	}
	if strings.Contains(prompt, "recover-thread-again") {
		insist(a.scenario == "thread-"+key+"-second" && strings.Contains(prompt, "restored once"), prompt)
		return "restored twice"
	}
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
	} else {
		insist(brief.URL != "" && brief.Question == "Opening time?", brief)
		a.tools("result", "fetch")
		out := a.codexHost("fetch", wire{"url": brief.URL})
		insist(strings.Contains(out, "Doors open at noon."), out)
		result["quotes"] = []wire{{"text": "Doors open at noon.", "source": brief.URL}}
	}
	insist(a.codexHost("result", result) == "ok", result)
}

func (a *fixtureAgent) codexHost(tool string, args wire) string {
	a.asks++
	id := fmt.Sprintf("call-%d", a.asks)
	ask := func(thread, turn, name string) wire {
		params := wire{"threadId": thread, "turnId": turn, "callId": id, "tool": name, "arguments": args}
		rpc(wire{"method": "item/tool/call", "id": id, "params": params})
		reply := a.codexRead()
		insist(reply["id"] == id, reply)
		return reply["result"].(wire)
	}
	if tool == "todo" {
		insist(ask("other", "turn-1", tool)["success"] == false, "foreign thread")
		insist(ask(a.scenario, "old", tool)["success"] == false, "foreign turn")
		insist(ask(a.scenario, "turn-1", "exec_command")["success"] == false, "native command")
	}
	result := ask(a.scenario, "turn-1", tool)
	if tool == "todo" {
		insist(ask(a.scenario, "turn-1", tool)["success"] == false, "duplicate call")
	}
	item := result["contentItems"].([]any)[0].(wire)
	insist(item["type"] == "inputText", item)
	return item["text"].(string)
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
			insist(!a.resumed && strings.Contains(prompt, "first-message"), prompt)
			a.codexTodo("before quota")
			a.codexNotify("account/rateLimits/updated", codexRates(100))
			turn["status"] = "failed"
			turn["error"] = wire{"message": "blocked", "codexErrorInfo": "usageLimitExceeded"}
		} else {
			insist(!a.resumed && strings.Contains(prompt, "first-message") && strings.Contains(prompt, "before quota") && strings.Contains(prompt, "from Codex"), prompt)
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
	a.codexApproval("fileChange", "patch-1", "decline", wire{})
	a.codexHost("write", wire{"path": "note.txt", "content": "approved"})
	a.codexHost("shell", wire{"command": "echo blocked > blocked.txt", "writes": true})
}

// codexCut plays the turns that a person cuts, by a stop or by words to be heard now, and those of codexPlan.
func (a *fixtureAgent) codexCut(prompt string) (answer string, ok bool) {
	switch {
	case strings.Contains(prompt, "interrupt-now"):
		a.codexInterrupt()
	default:
		return a.codexPlan(prompt)
	}
	return "", true
}

func (a *fixtureAgent) codexInterrupt() {
	cmd := exec.Command(os.Args[0], "descendant")
	stdout, err := cmd.StdoutPipe()
	mustFixture(err)
	mustFixture(cmd.Start())
	var addr string
	_, err = fmt.Fscanln(stdout, &addr)
	mustFixture(err)
	a.codexNotify("item/agentMessage/delta", wire{"delta": addr, "itemId": "m1"})
	msg := a.codexRead()
	p := msg["params"].(wire)
	insist(msg["method"] == "turn/interrupt" && p["threadId"] == a.scenario && p["turnId"] == "turn-1", msg)
	mustFixture(os.WriteFile(filepath.Join(os.Getenv("CODEX_HOME"), "interrupted"), []byte("yes"), 0600))
	time.Sleep(time.Minute)
}
