package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A tool call asks the person by rule and mode. The answer is judged again against the rules
// saved while the card was open, and model-supplied environment variables ask in every mode.
func TestChatPermissions(t *testing.T) {
	t.Parallel()
	c, repo, model, _ := chatServer(t)
	note := filepath.Join(repo, "note.txt")
	writeFile(t, note, "원래 내용")
	id := c.chatCreate(repo, "default", "파일 편집")
	path := "/api/conversations/" + id
	m := model.in(c, id)
	req := m.next("chat")
	req.reply(chatFn("w", "write", `{"path":"note.txt","content":"changed"}`))
	p := c.chatWait(id, "permission").Pending
	if p == nil || p.Action != "write" || p.Target != "note.txt" {
		t.Fatalf("%+v", p)
	}
	c.chatList(repo, m, id)
	rule, _ := json.Marshal(map[string]string{"action": "write", "target": "note.txt", "effect": "deny", "project": repo})
	c.check("POST", "/api/permissions", string(rule), "", nil, 200)
	c.check("POST", path+"/permissions/"+p.ID, `{"decision":"allow_once"}`, "", nil, 200)
	req = m.next("chat")
	if out := req.output(t, "w"); !strings.Contains(out, "거부됨") {
		t.Fatal(out)
	}
	if data, err := os.ReadFile(note); err != nil || string(data) != "원래 내용" {
		t.Fatalf("%q %v", data, err)
	}
	c.checkEnvAsksInEveryMode(id, m, req)
}

// checkEnvAsksInEveryMode: a shell call with model-supplied environment variables asks
// even in auto mode, and the answer cannot save a rule for it.
func (c *consoleTest) checkEnvAsksInEveryMode(id string, m chatSession, req *chatCall) {
	t := c.t
	t.Helper()
	path := "/api/conversations/" + id
	// The rules judge the command line only; environment variables change what it runs.
	c.check("PUT", path+"/mode", `{"mode":"auto"}`, "", nil, 200)
	req.reply(chatFn("plain", "shell", `{"command":"git status"}`))
	req = m.next("chat")
	if out := req.output(t, "plain"); !strings.HasPrefix(out, "exit_code=0") {
		t.Fatal(out)
	}
	req.reply(chatFn("env", "shell", `{"command":"git status %X%","env":{"X":"& echo injected"}}`))
	p := c.chatWait(id, "permission").Pending
	if p == nil || p.Action != "shell" || p.Env["X"] != "& echo injected" || p.Rule != nil && !p.Rule.Locked {
		t.Fatalf("%+v", p)
	}
	c.check("POST", path+"/permissions/"+p.ID, `{"decision":"rule","rule":{"action":"shell","target":"git status","effect":"allow"}}`, "", nil, 400)
	c.check("POST", path+"/permissions/"+p.ID, `{"decision":"deny"}`, "", nil, 200)
	req = m.next("chat")
	if out := req.output(t, "env"); !strings.Contains(out, "사람이 거부함") {
		t.Fatal(out)
	}
	req.reply(chatFn("git", "shell", `{"command":"git status","env":{"GIT_CONFIG_COUNT":"1","GIT_CONFIG_KEY_0":"core.fsmonitor","GIT_CONFIG_VALUE_0":"echo"}}`))
	if p := c.chatWait(id, "permission").Pending; p == nil || p.Env["GIT_CONFIG_COUNT"] != "1" {
		t.Fatalf("%+v", p)
	}
}

// chatList: a newer conversation that answered stays below the one waiting for permission,
// and once seen, later activity without a new answer does not mark it unread again.
func (c *consoleTest) chatList(repo string, m chatSession, waiting string) {
	t := c.t
	t.Helper()
	other := c.chatCreate(repo, "default", "다른 대화")
	m.in(c, other).next("chat").reply(chatText("답"))
	c.chatWait(other, "idle")
	var list []struct {
		ID, Status   string
		PermissionID string `json:"permission_id"`
		Unread       bool
		ActiveAt     string `json:"active_at"`
	}
	c.getJSON("/api/conversations", &list)
	if len(list) != 2 || list[0].ID != waiting || list[0].Status != "permission" || list[0].PermissionID == "" || list[1].ID != other || !list[1].Unread {
		t.Fatalf("%+v", list)
	}
	before := list[1].ActiveAt
	c.check("POST", "/api/conversations/"+other+"/seen", "", "", nil, 200)
	c.check("PUT", "/api/conversations/"+other+"/todos", `{"items":[{"body":"할 일","status":"doing","source_seq":1}]}`, "", nil, 200)
	c.getJSON("/api/conversations", &list)
	if list[1].ID != other || list[1].Unread || list[1].ActiveAt == before {
		t.Fatalf("%+v", list)
	}
}
