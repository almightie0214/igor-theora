package main_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// While a conversation only plans, or is a question on the side of one, nothing it calls writes a file or registers a Task,
// whatever its mode, not even a command that the judge takes for one that only reads, or a file that the judge still looked at
// when the person turned planning on. It does once the person lets the plan begin, or makes the question a conversation of its
// own.
func TestSRTConversationReadsOnly(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	looking := make(chatProvider)
	c := actionConsole(t, func(r *http.Request, q codex.Request) (codex.Response, error) {
		if actionState(t, q).Path != "" {
			return looking.chatServe(r, q)
		}
		return scoreReply("read_only", 0.99), nil
	})
	c.mode = "auto"
	c.sandboxOpen()
	c.sandboxSend("Before", testdir.CallReply("shell", "command", "echo before > before.txt"))
	c.sandboxResult("Before")
	if _, err := os.Stat(filepath.Join(c.repo, "before.txt")); err != nil {
		t.Fatal(err)
	}
	write := testdir.CallReply("write", "path", "made.txt", "content", "made")
	calls := map[string]codex.Response{"Write": write, "Shell": testdir.CallReply("shell", "command", "echo made > made.txt"), "Task": proposeOtherRepo("")}
	for _, mode := range []string{"auto", "full"} {
		c.call("PUT", c.path+"/mode", wire{"mode": mode}, 200)
		c.call("PUT", c.path+"/mode", wire{"planning": true}, 200)
		c.changesNothing(calls)
	}
	c.heldMeanwhile(looking)

	c.sandboxSend("Plan", testdir.CallReply("plan", "title", "Make a file", "body", "Write made.txt."))
	c.call("POST", c.path+"/asks/"+c.sandboxPending().ID, wire{"decision": "approve", "mode": "full"}, 200)
	receive(t, c.provider, c.eventsCh, "approved plan").reply <- write
	c.sandboxResult("Plan")
	if data, err := os.ReadFile(filepath.Join(c.repo, "made.txt")); err != nil || string(data) != "made" {
		t.Fatalf("after approval: %q, %v", data, err)
	}

	if err := os.Remove(filepath.Join(c.repo, "made.txt")); err != nil {
		t.Fatal(err)
	}
	var side struct{ ID string }
	if err := json.Unmarshal(c.call("POST", c.path+"/side", wire{"text": "Aside", "model": modelTarget("openai", "chat")}, 200), &side); err != nil {
		t.Fatal(err)
	}
	receive(t, c.provider, c.eventsCh, "question on the side").reply <- write
	c.path = "/api/conversations/" + side.ID
	c.sandboxResult("Aside")
	c.changesNothing(calls)
	c.call("POST", c.path+"/grow", nil, 200)
	c.sandboxSend("Grown", write)
	c.sandboxResult("Grown")
	if data, err := os.ReadFile(filepath.Join(c.repo, "made.txt")); err != nil || string(data) != "made" {
		t.Fatalf("after growing: %q, %v", data, err)
	}
}

// changesNothing has the assistant make each call and checks that none of them did anything.
func (c *sandboxChat) changesNothing(calls map[string]codex.Response) {
	c.t.Helper()
	for word, call := range calls {
		c.sandboxSend(word, call)
		out := c.sandboxResult(word)
		if _, err := os.Stat(filepath.Join(c.repo, "made.txt")); !os.IsNotExist(err) {
			c.t.Fatalf("%s made the file (%v): %s", word, err, out)
		}
	}
	var tasks []store.TaskSummary
	if c.get("/api/tasks", &tasks); len(tasks) != 0 {
		c.t.Fatal(tasks)
	}
}

// heldMeanwhile has the person hold the conversation to less while the judge looks at a file, and leaves it planning.
func (c *sandboxChat) heldMeanwhile(looking chatProvider) {
	c.t.Helper()
	outside := filepath.Join(testdir.New(c.t), "made.txt")
	for _, mode := range []wire{{"mode": "default"}, {"planning": true}} {
		c.call("PUT", c.path+"/mode", wire{"mode": "auto"}, 200)
		c.sandboxSend("Meanwhile", testdir.CallReply("write", "path", outside, "content", "made"))
		look := receive(c.t, looking, c.eventsCh, "look of the judge")
		c.call("PUT", c.path+"/mode", mode, 200)
		look.reply <- riskScores(0.1, 0.1, 0.1)
		if mode["planning"] == nil {
			c.sandboxAnswer(c.sandboxPending(), "deny")
		}
		out := c.sandboxResult("Meanwhile")
		if _, err := os.Stat(outside); !os.IsNotExist(err) {
			c.t.Fatalf("written under %v (%v): %s", mode, err, out)
		}
	}
}

// An agent that runs commands of its own never answers in a conversation that only plans, not even for an account that ran out.
func TestCodexCLIStaysOutOfPlanning(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	c := codexConsole(t, home, profile, testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			io.WriteString(w, `{"data":[{"id":"astra","context_window":100000}]}`)
			return
		}
		http.Error(w, `{"error":{"type":"usage_limit_reached"}}`, 429)
	}))
	c.call("POST", "/api/accounts", wire{"provider": codexID}, 200)
	c.call("PUT", "/api/accounts/order", wire{"group": "openai", "accounts": []string{"openai", codexID}}, 200)
	c.call("POST", "/api/accounts/refresh", nil, 200)
	events := c.events(t.Context(), "")
	var made struct{ ID string }
	c.listChatModels("openai")
	c.listChatModels(codexID)
	body := wire{"project": projectRepo(t), "text": "first-message", "mode": "full", "planning": true, "model": modelTarget("openai", "astra")}
	if err := json.Unmarshal(c.call("POST", "/api/conversations", body, 200), &made); err != nil {
		t.Fatal(err)
	}
	path := "/api/conversations/" + made.ID
	waitConsole(t, events, "refused turn", func() bool {
		var v conversation.View
		c.get(path, &v)
		for _, item := range v.Items {
			if item.Kind == "assistant" {
				t.Fatal("answered while planning: ", item.Text)
			}
		}
		return v.Status == "error" && strings.Contains(v.Error, "usage_limit_reached")
	})
	c.call("PUT", path+"/model", asCodex("astra"), 409)
	c.call("PUT", path+"/mode", wire{"mode": "full"}, 200)
	c.call("PUT", path+"/model", asCodex("astra"), 200)
	c.sendMessage(path, "go on")
	c.waitReply(events, path, "answer from codex-cli")
	c.call("PUT", path+"/mode", wire{"planning": true}, 409)
}
