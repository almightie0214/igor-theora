package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestRestartAfterImplementFinished(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	entered, finish := make(chan codex.Request, 1), make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "before restart\n"), nil
		}
		entered <- req
		select {
		case <-finish:
			return response(toolCall("submit", map[string]any{"summary": "Continue completed implementation", "tests_run": []string{"fixture"}})), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	first, prior := seedFinishedImplement(t, f)
	f.e = New(f.deps)
	stopped := make(chan error, 1)
	go func() { stopped <- f.e.Run(f.ctx) }()
	var req codex.Request
	select {
	case req = <-entered:
	case <-time.After(30 * time.Second):
		t.Fatal("restart did not reach implement")
	}
	want := append(append([]codex.Item(nil), prior.Items...), codex.Item{Kind: "message", Role: "user", Text: restartMessage})
	if !reflect.DeepEqual(req.Items, want) {
		t.Fatalf("continued request: %+v", req.Items)
	}
	if task := f.task("t1"); task.Status != graph.Running || task.Attempt != 1 {
		t.Fatalf("task reset: %+v", task)
	}
	data, err := os.ReadFile(filepath.Join(first.Worktree, "t1.txt"))
	if err != nil || string(data) != "before restart\n" {
		t.Fatalf("worktree discarded: %q %v", data, err)
	}
	close(finish)
	f.done()
	checkContinuedRuns(t, f, first)
	runs := f.runs("t1")
	if runs[1].Status != "succeeded" || runs[1].Failure != "" {
		t.Fatalf("completed run altered: %+v", runs[1])
	}
	// Validate the continuation link across a succeeded predecessor, including
	// the row that a subsequent startup will see after another process death.
	if err := checkImplementOrder(runs[:3]); err != nil {
		t.Fatal(err)
	}
	f.cancel()
	checkStopped(t, stopped)
}

// Leave the task running after implement has successfully closed its run, but
// before rounds can open capture. This is a real FinishRun boundary state.
func seedFinishedImplement(t *testing.T, f *fixture) (store.Run, *agent.Conversation) {
	_, a := seedTaskImplementRun(t, f, "t1")
	a.stage = "implement"
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	runs := f.runs("t1")
	if len(runs) != 2 || runs[1].Stage != "implement" || runs[1].Status != "succeeded" {
		t.Fatalf("seeded runs: %+v", runs)
	}
	events, err := f.db.Events(f.ctx, runs[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	prior, found, err := conversationFromEvents(events)
	if err != nil || !found {
		t.Fatalf("seeded conversation: %v %v", found, err)
	}
	return runs[1], prior
}
