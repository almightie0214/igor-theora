package taskloop_test

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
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
	activity := make(testdir.OutputActivity, 1)
	f.opts.Progress = activity
	ctx, cancel := testdir.IdleContext(t.Context(), activity, 20*time.Second)
	finished := make(chan struct{})
	var firstErr error
	go func() { defer close(finished); firstErr = taskloop.Run(ctx, f.task.ID, f.opts) }()
	defer func() { cancel(); <-finished }()
	select {
	case <-active:
	case <-finished:
		t.Fatalf("first run ended: %v", firstErr)
	case <-ctx.Done():
		t.Fatalf("first run did not reach the provider: %v", context.Cause(ctx))
	}
	// The original is parked at the provider while the second run checks the lock.
	err := taskloop.Run(ctx, f.task.ID, f.opts)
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
	testdir.Write(t, filepath.Join(f.task.Repo, "AGENTS.md"), "Keep the opening.")
	testdir.Write(t, filepath.Join(f.task.Repo, "CLAUDE.md"), "Finish the ending.")
	f.git("add", "AGENTS.md", "CLAUDE.md")
	f.git("commit", "-m", "Add project instructions")
	f.register()
	ctx, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	f.coord = turns(respond(call("spawn", "description", "finish the draft"), call("wait")), respond(call("wait"), call("propose_done", "reason", "draft complete")))
	draft := write("chapter.txt", "First paragraph.\nDraft ending.")
	f.impl = testdir.Steps(testdir.Fixed(respond(draft)),
		func(r *http.Request, q codex.Request) (codex.Response, error) {
			if testdir.ToolOutput(q, draft.CallID) == "" {
				t.Error("implementer was interrupted before receiving the draft write result")
			}
			interrupt()
			<-r.Context().Done()
			return codex.Response{}, r.Context().Err()
		},
	)
	if err := taskloop.Run(ctx, f.task.ID, f.opts); ctx.Err() == nil {
		t.Fatalf("run ended before interruption: %v", err)
	}
	f.impl = func(_ *http.Request, q codex.Request) (codex.Response, error) {
		if !testdir.ContainsText(q, "# AGENTS.md\nKeep the opening.") || !testdir.ContainsText(q, "# CLAUDE.md\nFinish the ending.") {
			t.Error("resumed implementer did not receive both project instructions")
		}
		return respond(call("edit", "path", "chapter.txt", "old", "Draft ending.", "new", "Final paragraph."), done()), nil
	}
	f.finish()
	if got := f.file("chapter.txt"); got != "First paragraph.\nFinal paragraph." {
		t.Fatalf("resumed chapter: %q", got)
	}
}
