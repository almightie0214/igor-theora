package taskloop_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// Behavior 95: starting an already running Task again rejects the second run while the original continues.
func TestProcessDuplicateRun(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.register()
	active, release := make(chan struct{}, 1), make(chan struct{})
	planner := f.coord
	f.coord = func(r *http.Request, q codex.Request) (codex.Response, error) {
		select {
		case active <- struct{}{}:
		default:
		}
		select {
		case <-release:
			return planner(r, q)
		case <-r.Context().Done():
			return codex.Response{}, r.Context().Err()
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	finished := make(chan struct{})
	var firstErr error
	go func() { defer close(finished); firstErr = taskloop.Run(ctx, f.task.ID, f.opts) }()
	defer func() { cancel(); <-finished }()
	select {
	case <-active:
	case <-finished:
		t.Fatalf("first run ended: %v", firstErr)
	case <-time.After(20 * time.Second):
		t.Fatal("first run did not reach the provider")
	}
	// A duplicate that gets as far as a model must also be able to return.
	second, cancelSecond := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancelSecond()
	secondOptions := f.opts
	secondOptions.Progress = io.Discard
	err := taskloop.Run(second, f.task.ID, secondOptions)
	close(release)
	if err == nil || !strings.Contains(err.Error(), "이미") || !strings.Contains(err.Error(), f.task.ID) {
		t.Errorf("second run: %v", err)
	}
	<-finished
	if firstErr != nil {
		t.Fatalf("original run: %v", firstErr)
	}
}

// Behavior 97: rerunning an interrupted Task finishes the file from the work saved before it stopped.
func TestProcessResumeDraft(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.register()
	ctx, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	f.coord = turns(respond(call("spawn", "description", "finish the draft"), call("wait")), respond(call("wait"), call("propose_done", "reason", "draft complete")))
	f.impl = func(r *http.Request, q codex.Request) (codex.Response, error) {
		for _, item := range q.Items {
			if item.Kind == "function_call_output" {
				interrupt()
				<-r.Context().Done()
				return codex.Response{}, r.Context().Err()
			}
		}
		return respond(write("chapter.txt", "First paragraph.\nDraft ending.")), nil
	}
	if err := taskloop.Run(ctx, f.task.ID, f.opts); ctx.Err() == nil {
		t.Fatalf("run ended before interruption: %v", err)
	}
	f.impl = turns(respond(call("edit", "path", "chapter.txt", "old", "Draft ending.", "new", "Final paragraph."), done()))
	f.finish()
	if got := f.file("chapter.txt"); got != "First paragraph.\nFinal paragraph." {
		t.Fatalf("resumed chapter: %q", got)
	}
}
