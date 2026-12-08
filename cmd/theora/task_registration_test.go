package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type taskProject struct {
	t                         *testing.T
	home, profile, repo, path string
}

func taskSetup(t *testing.T) taskProject {
	t.Helper()
	home, profile := testdir.Home(t)
	chatConfig(t, home, profile)
	p := taskProject{t, home, profile, chatRepo(t), filepath.Join(testdir.New(t), "task.json")}
	p.spec("The index is complete", "review")
	return p
}

func (p taskProject) spec(criterion, verify string, design ...string) {
	p.t.Helper()
	c := map[string]string{"text": criterion}
	if verify != "" {
		c["verify"] = verify
	}
	spec := map[string]any{"repo": p.repo, "base": "main", "outcome": "Publish the index", "criteria": []any{c}, "design": design}
	b, err := json.Marshal(spec)
	if err != nil {
		p.t.Fatal(err)
	}
	testdir.Write(p.t, p.path, string(b))
}

func (p taskProject) add() string {
	p.t.Helper()
	return addTaskCLI(p.t, p.home, p.profile, p.path)
}

func (p taskProject) command(args ...string) (string, error) {
	b, err := childCLI(p.t, p.home, p.profile, "", args...).CombinedOutput()
	return string(b), err
}

func (p taskProject) ok(args ...string) string {
	p.t.Helper()
	out, err := p.command(args...)
	if err != nil {
		p.t.Fatalf("%v: %s (%v)", args, out, err)
	}
	return out
}

type taskModel func(*http.Request, codex.Request) (codex.Response, error)

func (p taskProject) run(ctx context.Context, id string, answer taskModel) error {
	p.t.Helper()
	db, err := store.OpenExisting(p.home)
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() {
		if err := db.Close(); err != nil {
			p.t.Error(err)
		}
	})
	var progress bytes.Buffer
	err = taskloop.Run(ctx, id, taskloop.Options{Home: p.home, Profile: p.profile, Store: db, Client: testdir.Model(p.t, answer), WorkerExe: binaryPath("theora-worker"), Progress: &progress,
		StartWorker: func(ctx context.Context, exe, dir string, _ sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
			return sandbox.StartHost(ctx, exe, dir, env.State)
		}})
	if err != nil {
		p.t.Log(progress.String())
	}
	return err
}

func taskTool(q codex.Request, name string) bool {
	return slices.ContainsFunc(q.Tools, func(t codex.ToolSpec) bool { return t.Name == name })
}

func taskText(s string) codex.Response {
	return testdir.TaskReply(codex.Item{Kind: "message", Role: "assistant", Text: s})
}

func taskInput(q codex.Request, s string) bool {
	return slices.ContainsFunc(q.Items, func(i codex.Item) bool { return strings.Contains(i.Text, s) || strings.Contains(i.Output, s) })
}

func taskFinish(_ *http.Request, q codex.Request) (codex.Response, error) {
	call, reply := testdir.TaskCall, testdir.TaskReply
	switch {
	case taskTool(q, "spawn"):
		return reply(call("spawn", "description", "Write the index"), call("wait"), call("propose_done", "reason", "index ready")), nil
	case taskTool(q, "write"):
		return reply(call("write", "path", "index.txt", "content", "Contents"), call("report", "status", "done", "summary", "index complete")), nil
	default:
		return reply(call("report", "findings", []any{})), nil
	}
}

// Pause a real run at its first coordinator request so the same Task can be resumed.
func (p taskProject) pause(id string, during func()) {
	p.t.Helper()
	ctx, cancel := context.WithCancel(p.t.Context())
	defer cancel()
	err := p.run(ctx, id, func(*http.Request, codex.Request) (codex.Response, error) {
		if during != nil {
			during()
		}
		cancel()
		return taskText(""), nil
	})
	if !errors.Is(err, context.Canceled) {
		p.t.Fatalf("pause: %v", err)
	}
}

// Behavior 21: registering a specification prints a new Task number and rejects a missing verification method.
func TestTaskRegisterFile(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	id := p.add()
	if !regexp.MustCompile(`^T-[1-9][0-9]*$`).MatchString(id) {
		t.Fatalf("registration number %q", id)
	}
	p.spec("The index has page numbers", "review")
	if another := p.add(); another == id {
		t.Fatalf("registration reused %s", id)
	}
	p.spec("The index has page numbers", "")
	out, err := p.command("task", "add", p.path)
	if err == nil || !strings.Contains(out, "verify") {
		t.Fatalf("missing verification: %s (%v)", out, err)
	}
}

// Behavior 22: starting a conversation about a CLI-registered Task links the conversation to that Task.
func TestTaskLinkedConversation(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	id := p.add()
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) {
		return taskText("Ready to discuss the index."), nil
	})
	c := startConsole(t, p.home, p.profile, model)
	data := c.call("POST", "/api/conversations", map[string]string{"repo": p.repo, "task": id, "text": "Discuss the index."}, 200)
	var created struct{ ID string }
	if err := json.Unmarshal(data, &created); err != nil {
		t.Fatal(err)
	}
	var v conversation.View
	c.get("/api/conversations/"+created.ID, &v)
	if v.Task != id {
		t.Fatalf("linked Task %q, want %s", v.Task, id)
	}
}

// Behavior 23: revision preserves the Task number and records the changed criterion, and a running Task rejects revision.
func TestTaskReviseSpecification(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	id := p.add()
	const revised = "The index lists page numbers"
	p.spec(revised, "review")
	p.pause(id, func() {
		out, err := p.command("task", "add", p.path, id)
		if err == nil || !strings.Contains(out, id) || !strings.Contains(out, "도는 중") {
			t.Errorf("revise while running: %s (%v)", out, err)
		}
	})
	if out := p.ok("task", "add", p.path, id); !strings.Contains(out, id) {
		t.Fatalf("revised Task: %s", out)
	}
	status := p.ok("status", id)
	if !strings.Contains(status, "The index is complete") || !strings.Contains(status, revised) {
		t.Fatalf("changed criterion: %s", status)
	}
}

// Behavior 26: a follow-up reaches the coordinator on its next request, and a stopped Task keeps it pending until resumed.
func TestTaskTellCoordinator(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	id := p.add()
	p.pause(id, nil)
	const queued = "Keep the alphabetical order."
	const live = "Mark appendices with a star."
	p.ok("tell", id, queued)
	if status := p.ok("status", id); !strings.Contains(status, queued) {
		t.Fatalf("pending instruction: %s", status)
	}
	var received atomic.Bool
	err := p.run(t.Context(), id, func(r *http.Request, q codex.Request) (codex.Response, error) {
		if !taskTool(q, "spawn") {
			return taskFinish(r, q)
		}
		if !taskInput(q, queued) {
			return codex.Response{}, &testdir.HTTPError{Status: 400, Body: "missing queued instruction"}
		}
		if taskInput(q, live) {
			received.Store(true)
			return taskFinish(r, q)
		}
		if slices.ContainsFunc(q.Items, func(i codex.Item) bool { return i.Name == "handoff" }) {
			return codex.Response{}, &testdir.HTTPError{Status: 400, Body: "missing live instruction"}
		}
		if out, err := p.command("tell", id, live); err != nil {
			t.Errorf("tell: %s (%v)", out, err)
		}
		return testdir.TaskReply(testdir.TaskCall("handoff", "interpretation", "Preparing the index")), nil
	})
	if err != nil || !received.Load() {
		t.Fatalf("coordinator received live instruction: %t (%v)", received.Load(), err)
	}
}

// Behavior 27: withdrawing removes a pending instruction and refuses one the coordinator already received.
func TestTaskWithdrawInstruction(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	id := p.add()
	c := startConsole(t, p.home, p.profile, "")
	const withdraw = "Remove the appendix."
	const deliver = "Keep the glossary."
	p.ok("tell", id, withdraw)
	p.ok("tell", id, deliver)
	path := "/api/tasks/" + id
	type message struct {
		ID        int64
		Body      string
		Delivered *string `json:"delivered_at"`
	}
	messages := func() []message {
		var d struct{ Messages []message }
		c.get(path, &d)
		return d.Messages
	}
	paths := map[string]string{}
	for _, m := range messages() {
		if m.Delivered == nil {
			paths[m.Body] = fmt.Sprintf("%s/messages/%d", path, m.ID)
		}
	}
	if paths[withdraw] == "" || paths[deliver] == "" {
		t.Fatal("missing pending instructions")
	}
	c.call("DELETE", paths[withdraw], nil, 200)
	for _, m := range messages() {
		if m.Body == withdraw {
			t.Fatal("withdrawn instruction is still listed")
		}
	}
	if err := p.run(t.Context(), id, taskFinish); err != nil {
		t.Fatal(err)
	}
	if out := c.call("DELETE", paths[deliver], nil, 400); !bytes.Contains(out, []byte("전해")) {
		t.Fatalf("withdraw delivered instruction: %s", out)
	}
}

// Behavior 102: all four roles receive the complete design saved at registration, and an unreadable design path prevents registration.
func TestTaskRegisteredDesign(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	const design = "Index requirements\n\nEvery chapter appears.\nKeep the page numbers.\n"
	const file = "index-design.md"
	p.spec("The index is complete", "review", file)
	if out, err := p.command("task", "add", p.path); err == nil || !strings.Contains(out, file) || !strings.Contains(out, "open") {
		t.Fatalf("missing design: %s (%v)", out, err)
	}
	testdir.Write(t, filepath.Join(p.repo, file), design)
	id := p.add()
	testdir.Write(t, filepath.Join(p.repo, file), "Superseded after registration.")
	var mu sync.Mutex
	seen := map[string]bool{}
	err := p.run(t.Context(), id, func(r *http.Request, q codex.Request) (codex.Response, error) {
		role := "final reviewer"
		switch {
		case taskTool(q, "spawn"):
			role = "coordinator"
		case taskTool(q, "write"):
			role = "implementer"
		case taskInput(q, "# Piece "):
			role = "piece reviewer"
		}
		mu.Lock()
		seen[role] = true
		mu.Unlock()
		if !taskInput(q, design) || taskInput(q, "Superseded after registration.") {
			t.Errorf("%s received the wrong design", role)
		}
		if role == "coordinator" {
			call := testdir.TaskCall
			return testdir.TaskReply(call("spawn", "description", "Write the index"), call("wait"), call("review", "piece", "p1", "focus", "Check the chapter list"), call("propose_done", "reason", "index ready")), nil
		}
		return taskFinish(r, q)
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, role := range []string{"coordinator", "implementer", "piece reviewer", "final reviewer"} {
		if !seen[role] {
			t.Errorf("design never reached %s", role)
		}
	}
}
