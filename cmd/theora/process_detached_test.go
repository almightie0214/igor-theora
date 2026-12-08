package main_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func processHasTool(q codex.Request, name string) bool {
	return slices.ContainsFunc(q.Tools, func(tool codex.ToolSpec) bool { return tool.Name == name })
}

// Behavior 98: a Task approved in conversation finishes independently after its console closes.
func TestSRTProcessDetachedTask(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := testdir.Home(t)
	if err := fileio.EnsurePrivateDirectory(filepath.Join(home, "config")); err != nil {
		t.Fatal(err)
	}
	chatConfig(t, home, profile)
	repo := chatRepo(t)
	started, release := make(chan struct{}, 1), make(chan struct{})
	progress := make(chan struct{}, 1)
	model := processDetachedModel(t, started, release, progress)
	c, parent, _ := processLoggedConsole(t, home, profile, model)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := c.createConversation(repo, "Publish the note and leave the other files alone.")
	var card string
	waitConsole(t, events, "Task registration approval", func() bool {
		var view conversation.View
		c.get(path, &view)
		if view.Status == "error" {
			t.Fatal(view.Error)
		}
		if view.Pending != nil && view.Pending.Tool == "task_add" {
			card = view.Pending.ID
			return true
		}
		return false
	})
	c.call("POST", path+"/permissions/"+card, map[string]string{"decision": "allow_once"}, 200)
	exited := processWatchRun(t, parent, started)
	cancel()
	c.stop()
	close(release)
	for {
		select {
		case <-progress:
		case <-exited:
			data, err := os.ReadFile(filepath.Join(repo, "note.txt"))
			if err != nil || string(data) != "Finished after closing the console." {
				t.Fatalf("detached result: %q: %v", data, err)
			}
			return
		case <-time.After(30 * time.Second):
			t.Fatal("detached Task stopped making progress")
		}
	}
}

func processDetachedModel(t *testing.T, started chan<- struct{}, release <-chan struct{}, progress chan<- struct{}) string {
	t.Helper()
	return testdir.ModelServer(t, func(r *http.Request, q codex.Request) (codex.Response, error) {
		select {
		case progress <- struct{}{}:
		default:
		}
		call := testdir.TaskCall
		reply := testdir.TaskReply
		switch {
		case processHasTool(q, "verdict"):
			return reply(call("verdict", "missing", []string{})), nil
		case processHasTool(q, "task_add"):
			for _, item := range q.Items {
				if item.Kind == "function_call_output" {
					return reply(codex.Item{Kind: "message", Role: "assistant", Text: "The task was registered."}), nil
				}
			}
			return reply(call("task_add", "base", "main", "outcome", "Publish the note", "criteria", []map[string]string{{"text": "The note is ready", "verify": "review"}}, "out_of_scope", []string{"Other files"})), nil
		case processHasTool(q, "spawn"):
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
		case processHasTool(q, "write"):
			return reply(call("write", "path", "note.txt", "content", "Finished after closing the console."), call("report", "status", "done", "summary", "note ready")), nil
		default:
			return reply(call("report", "findings", []any{})), nil
		}
	})
}

// Track the actual run across its parent's death, including cleanup if startup
// fails before the first model request. The handle stays bound to that child.
func processWatchRun(t *testing.T, parent int, started <-chan struct{}) <-chan struct{} {
	t.Helper()
	var child *os.Process
	exited := make(chan struct{})
	var waitErr error
	attach := func() bool {
		pid := processRunPID(t, parent)
		if pid == 0 {
			return false
		}
		var err error
		child, err = os.FindProcess(pid)
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			defer close(exited)
			var pollErr error
			err := child.WithHandle(func(h uintptr) { pollErr = processWaitHandle(h) })
			waitErr = errors.Join(err, pollErr)
		}()
		return true
	}
	t.Cleanup(func() {
		if child == nil && !attach() {
			return
		}
		select {
		case <-exited:
		default:
			if err := child.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Error(err)
			}
			<-exited
		}
		if waitErr != nil {
			t.Error(waitErr)
		}
		if err := child.Release(); err != nil {
			t.Error(err)
		}
	})
	processReceive(t, started, "detached Task's first turn")
	if !attach() {
		t.Fatal("no run process belonging to the console")
	}
	return exited
}
