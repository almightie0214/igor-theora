package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestCuratorTargetsLastRecordedTask(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "g2", Title: "Second", Spec: "Second"}, []graph.Task{{GoalID: "g2", ID: "t2", Title: "Target", Spec: "Target", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	target, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "g2", ID: "t2"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.transition(f.ctx, target, graph.Event{Kind: graph.Close, Reason: "digest fixture"}); err != nil {
		t.Fatal(err)
	}
	seedCurator(f, 20)
	pairs := lessonFile(t, f, "g1.pairs.md")
	at := strings.LastIndex(pairs, "- task: g1/t1 attempt 1")
	pairs = pairs[:at] + strings.Replace(pairs[at:], "- task: g1/t1 attempt 1", "- task: g2/t2 attempt 1", 1)
	f.write(".theora/lessons/g1.pairs.md", pairs)
	f.provider.set("t2/curator", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "Target: g2/t2", "## L980.0", "accepted fix 20")
		return digestReply(digestText("20", "Output")), nil
	})
	checkCurator(t, f)
	waitCurator(t, f)
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "g2", ID: "t2"}, nil)
	if err != nil || len(runs) != 1 || runs[0].Stage != "curate" || runs[0].Status != "succeeded" || runs[0].Attempt != 0 {
		t.Fatalf("target runs: %+v %v", runs, err)
	}
	if len(curateRuns(t, f)) != 0 || f.provider.count("t1/curator") != 0 {
		t.Fatal("used first pair's Task")
	}
}

func TestCuratorBusyMergeDoesNotHoldTick(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	seedCurator(f, 20)
	mergeCurator(t, f)
	f.e.mergeMu.Lock()
	done := make(chan error, 1)
	go func() { done <- f.e.Tick(f.ctx) }()
	select {
	case err := <-done:
		f.e.mergeMu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		f.e.mergeMu.Unlock()
		<-done
		t.Fatal("curator held tick waiting for a merge")
	}
	if len(curateRuns(t, f)) != 0 {
		t.Fatal("read an unfinished pair snapshot")
	}
	f.tick()
	waitCurator(t, f)
	if len(curateRuns(t, f)) != 1 {
		t.Fatal("did not start after merge mutex was released")
	}
}
