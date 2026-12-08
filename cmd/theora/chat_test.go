package main_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// chatModel is the far end of the console's model calls. The assistant, the reader and
// the design judge answer under their own model names, and the test answers each call.
type chatModel struct {
	t      *testing.T
	calls  map[string]chan *chatCall
	client *http.Client
}

type chatCall struct {
	codex.Request
	r      *http.Request
	answer chan chatAnswer
}

type chatAnswer struct {
	res codex.Response
	err error
}

// Every model a test switches to is a target of some role, so its context window is known.
const chatRoles = `{"roles":{"orchestrator":[%[1]s],"assistant":[%[1]s],` +
	`"implementer":[%[1]s,{"provider":"codex","model":"next","effort":"low","context_window":100000}],` +
	`"reviewer":[{"provider":"codex","model":"judge","effort":"low","context_window":100000}],` +
	`"reader":[{"provider":"codex","model":"reader","effort":"low","context_window":100000},{"provider":"coral","model":"other","effort":"low","context_window":100000}]}}`
const chatTarget = `{"provider":"codex","model":"chat","effort":"low","context_window":100000}`

func newChatModel(t *testing.T) *chatModel {
	t.Helper()
	m := &chatModel{t: t, calls: map[string]chan *chatCall{"chat": make(chan *chatCall), "reader": make(chan *chatCall), "judge": make(chan *chatCall), "next": make(chan *chatCall), "other": make(chan *chatCall)}}
	m.client = testdir.Model(t, func(r *http.Request, req codex.Request) (codex.Response, error) {
		calls := m.calls[req.Model]
		if calls == nil {
			t.Errorf("model call for %q", req.Model)
			return codex.Response{}, &testdir.HTTPError{Status: 400, Body: "unknown model"}
		}
		call := &chatCall{Request: req, r: r, answer: make(chan chatAnswer, 1)}
		select {
		case calls <- call:
		case <-r.Context().Done():
			return codex.Response{}, r.Context().Err()
		}
		select {
		case a := <-call.answer:
			return a.res, a.err
		case <-r.Context().Done():
			return codex.Response{}, r.Context().Err()
		}
	})
	return m
}

// next waits for the console's next call to model.
func (m *chatModel) next(model string) *chatCall {
	m.t.Helper()
	select {
	case call := <-m.calls[model]:
		return call
	case <-time.After(20 * time.Second):
		m.t.Fatalf("no %s model call", model)
	case <-m.t.Context().Done():
		m.t.Fatal(m.t.Context().Err())
	}
	return nil
}

// quiet checks that no call to model is waiting now.
func (m *chatModel) quiet(model string) {
	m.t.Helper()
	select {
	case call := <-m.calls[model]:
		m.t.Fatalf("unexpected %s model call: %+v", model, call.Items)
	default:
	}
}

func (c *chatCall) reply(items ...codex.Item) {
	c.answer <- chatAnswer{res: codex.Response{Items: items, Usage: codex.Usage{Input: 11, Output: 2}}}
}

func (c *chatCall) fail(err error) { c.answer <- chatAnswer{err: err} }

// output is the result the request carries for one tool call, without the usage line
// the last result of a request ends with.
func (c *chatCall) output(t *testing.T, id string) string {
	t.Helper()
	for _, item := range c.Items {
		if item.Kind == "function_call_output" && item.CallID == id {
			out, _, _ := strings.Cut(item.Output, "\nusage: input=")
			return out
		}
	}
	t.Fatalf("no result for %s in %+v", id, c.Items)
	return ""
}

// humans lists the human words the request carries, in order.
func (c *chatCall) humans() []string {
	var words []string
	for _, item := range c.Items {
		if item.Kind == "message" && item.Role == "user" {
			words = append(words, item.Text)
		}
	}
	return words
}

func (c *chatCall) has(text string) bool {
	return slices.ContainsFunc(c.Items, func(i codex.Item) bool { return strings.Contains(i.Text, text) || strings.Contains(i.Output, text) })
}

func chatFn(id, name, args string) codex.Item {
	return codex.Item{Kind: "function_call", CallID: id, Name: name, Arguments: args}
}

func chatText(text string) codex.Item {
	return codex.Item{Kind: "message", Role: "assistant", Text: text}
}

// chatServer is a console whose conversations talk to m: the assistant, reader and judge
// roles are saved through the console like a person would.
func chatServer(t *testing.T) (*consoleTest, string, *chatModel, func()) {
	t.Helper()
	m := newChatModel(t)
	c, repo, shutdown := newConversationServer(t, m.client, installed(t, "task"))
	c.check("PUT", "/api/settings/roles", fmt.Sprintf(chatRoles, chatTarget), "", nil, 200)
	return c, repo, m, shutdown
}

// chatCreate starts a conversation and returns its id.
func (c *consoleTest) chatCreate(repo, mode, text string) string {
	c.t.Helper()
	body, _ := json.Marshal(map[string]string{"repo": repo, "mode": mode, "text": text})
	var created struct{ ID string }
	if err := json.Unmarshal([]byte(c.check("POST", "/api/conversations", string(body), "", nil, 200)), &created); err != nil {
		c.t.Fatal(err)
	}
	return created.ID
}

func (c *consoleTest) chatSend(id, text string, later bool) {
	c.t.Helper()
	body, _ := json.Marshal(map[string]any{"text": text, "later": later})
	c.check("POST", "/api/conversations/"+id+"/messages", string(body), "", nil, 200)
}

// chatWait reads the conversation until it shows status, waking on each console event.
func (c *consoleTest) chatWait(id, status string) conversation.View {
	c.t.Helper()
	resp := c.request("GET", "/api/events", "", "", nil)
	defer resp.Body.Close()
	events := bufio.NewReader(resp.Body)
	for {
		var v conversation.View
		c.getJSON("/api/conversations/"+id+"?limit=200", &v)
		if v.Status == status {
			return v
		}
		if v.Status == "error" {
			c.t.Fatalf("conversation error while waiting for %s: %s", status, v.Error)
		}
		// Each frame ends with an empty line; the stream ends at the request's time limit.
		for line := "-"; line != "\n"; {
			var err error
			if line, err = events.ReadString('\n'); err != nil {
				c.t.Fatalf("waiting for %s, conversation %s: %v", status, v.Status, err)
			}
		}
	}
}

// chatAnswer replies to the open permission card of the conversation.
func (c *consoleTest) chatAnswer(id, action, target, decision string) {
	c.t.Helper()
	p := c.chatWait(id, "permission").Pending
	if p == nil || p.Action != action || p.Target != target {
		c.t.Fatalf("permission card %+v, want %s %s", p, action, target)
	}
	c.check("POST", "/api/conversations/"+id+"/permissions/"+p.ID, `{"decision":"`+decision+`"}`, "", nil, 200)
}
