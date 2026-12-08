package main_test

import (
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

type chatSession struct {
	*chatModel
	console *consoleTest
	id      string
}

func (m *chatModel) in(c *consoleTest, id string) chatSession { return chatSession{m, c, id} }

func (m chatSession) next(model string) *chatCall {
	m.t.Helper()
	return awaitChatSignal(m.console, m.id, model+" model call", m.calls[model])
}

// A working session can spend an entire shell call without emitting another event.
// Subscribe before reading the view so a state change cannot be missed.
func awaitChatSignal[T any](c *consoleTest, id, want string, signal <-chan T) T {
	c.t.Helper()
	select {
	case result := <-signal:
		return result
	default:
	}
	changed, closeStream := c.changesFor(id)
	defer closeStream()
	var waking <-chan time.Time
	var idleAt string
	for {
		expired := false
		select {
		case result := <-signal:
			return result
		case err := <-changed:
			if err != nil {
				c.t.Fatalf("waiting for %s in %s: %v", want, id, err)
			}
		case <-waking:
			expired = true
		case <-c.t.Context().Done():
			c.t.Fatal(c.t.Context().Err())
		}
		var v conversation.View
		c.getJSON("/api/conversations/"+id+"?limit=8", &v)
		if !chatStopped(v) {
			if v.Status != "idle" {
				waking = nil
				continue
			}
			if waking == nil || v.ActiveAt != idleAt {
				idleAt, waking = v.ActiveAt, time.After(20*time.Second)
				continue
			}
			if !expired {
				continue
			}
		}
		select {
		case result := <-signal:
			return result
		default:
			detail, _ := json.Marshal(v)
			c.t.Fatalf("waiting for %s in %s: %s", want, v.Status, detail)
		}
	}
}

func chatStopped(v conversation.View) bool {
	if v.Status != "idle" {
		return v.Status == "permission" && v.Pending != nil || v.Status == "error" && len(v.Sent) == 0
	}
	// Delivery of a new word can be visible before the status of its turn.
	if len(v.Sent) > 0 {
		return false
	}
	if len(v.Items) > 0 {
		last := v.Items[len(v.Items)-1]
		if last.Kind == "human" && last.RecordedAt == v.ActiveAt {
			return false
		}
	}
	return true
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
	changes, closeStream := c.changesFor(id)
	defer closeStream()
	for {
		if err := <-changes; err != nil {
			c.t.Fatalf("waiting for %s in %s: %v", status, id, err)
		}
		var v conversation.View
		c.getJSON("/api/conversations/"+id+"?limit=200", &v)
		if v.Status == status && (status != "permission" || v.Pending != nil) {
			return v
		}
		if chatStopped(v) {
			detail, _ := json.Marshal(v)
			c.t.Fatalf("waiting for %s in %s: %s", status, v.Status, detail)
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
