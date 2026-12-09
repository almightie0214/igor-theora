package main_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 98: a Task approved in conversation finishes independently after its console closes.
func TestSRTProcessDetachedTask(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	started, release := make(chan struct{}, 1), make(chan struct{})
	progress := make(chan struct{}, 1)
	model := processDetachedModel(t, started, release, progress)
	c := startConsole(t, home, profile, model)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := c.createConversation(repo, "Publish the note and leave the other files alone.")
	var card string
	waitConsole(t, events, "Task registration approval", func() bool {
		view := c.view(path)
		if view.Pending != nil && view.Pending.Tool == "task_add" {
			card = view.Pending.ID
			return true
		}
		return false
	})
	attach := watchRun(t, c.pid)
	c.call("POST", path+"/asks/"+card, map[string]string{"decision": "allow_once"}, 200)
	waitEvent(t, started, events, "detached Task to start planning")
	exited := attach()
	if exited == nil {
		t.Fatal("no run process belonging to the console")
	}
	cancel()
	c.kill() // This Task must finish after its console dies.
	close(release)
	waitEvent(t, exited, progress, "detached Task to exit")
	// A killed console leaves its conversation sandbox for the next startup.
	startConsole(t, home, profile, "")
	data, err := os.ReadFile(filepath.Join(repo, "note.txt"))
	if err != nil || string(data) != "Finished after closing the console." {
		t.Fatalf("detached result: %q: %v", data, err)
	}
}

func processDetachedModel(t *testing.T, started chan<- struct{}, release <-chan struct{}, progress chan<- struct{}) string {
	t.Helper()
	return testdir.ModelServer(t, func(r *http.Request, q codex.Request) (codex.Response, error) {
		select {
		case progress <- struct{}{}:
		default:
		}
		call := testdir.Call
		reply := testdir.Reply
		switch {
		case testdir.HasTool(q, "verdict"):
			return reply(call("verdict", "missing", []string{})), nil
		case testdir.HasTool(q, "task_add"):
			for _, item := range q.Items {
				if item.Kind == "function_call_output" {
					return testdir.Text("The task was registered."), nil
				}
			}
			return reply(call("task_add", "title", "Edition note", "base", "main", "outcome", "Publish the note", "criteria", []map[string]string{{"text": "The note is ready", "verify": "review"}}, "out_of_scope", []string{"Other files"})), nil
		case testdir.HasTool(q, "spawn"):
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return codex.Response{}, r.Context().Err()
			}
			return reply(call("spawn", "description", "write the note"), call("wait"), call("propose_done", "reason", "note ready")), nil
		case testdir.HasTool(q, "write"):
			return reply(call("write", "path", "note.txt", "content", "Finished after closing the console."), call("report", "status", "done", "summary", "note ready")), nil
		default:
			return testdir.NoFindings(), nil
		}
	})
}
