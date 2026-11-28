package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func checkTaskContextResetAbsent(t *testing.T, state string) {
	f, chat, parent := newTaskContext(t)
	addTaskContextQuestion(t, f, chat, parent)
	if state == "answered" {
		designOK(t, f.db.Tell(f.ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"}, "human answer", "human"))
	} else {
		executionSQL(t, f, `UPDATE tasks SET attempt=2 WHERE goal_id='G-1' AND id='T-1'`)
	}
	designOK(t, f.db.ResetDesignChat(f.ctx, chat, f.clock.Now()))
	turn := queueDesign(t, f, chat, "remember this clean fact")
	path := filepath.Join(f.dir, ".theora", "assistant", "memory", "clean.md")
	requests := make(chan codex.Request, 1)
	clock := chatAskClock{testClock: f.clock, entered: make(chan struct{}), release: make(chan struct{})}
	f.e.deps.Clock = clock
	step := 0
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		step++
		if step == 1 {
			requests <- req
			return response(toolCall("write_file", map[string]any{"path": path, "content": "clean fact"})), nil
		}
		return designAnswer(req, "clean answer"), nil
	})
	f.tick()
	job := f.e.designers[chat]
	select {
	case <-clock.entered:
		t.Fatal("reset without question material required memory approval", state)
	case err := <-job.done:
		job.done <- err
	case <-f.waitCtx.Done():
		t.Fatal("reset input did not finish before deadline")
	}
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, requests)
	if strings.Contains(requestText(req), taskContextBody) {
		t.Fatal("reset reintroduced an answered or discarded question", state)
	}
	row := readDesignTurn(t, f, turn)
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "clean fact" || row.Answer != "clean answer" || row.Error != "" {
		t.Fatal("absent material still tainted the reset context", state, err, row)
	}
	for _, event := range designRunEvents(t, f, row) {
		if strings.Contains(event.Payload, `"assistant_taint"`) {
			t.Fatal("reset without question material inherited question taint", event)
		}
	}
}
