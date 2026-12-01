package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestAttemptSplit(t *testing.T) { t.Parallel(); synctest.Test(t, bubbleTestAttemptSplit) }

func bubbleTestAttemptSplit(t *testing.T) {

	f, a, source := attemptAdviceFixture(t, "capture", graph.EmptyCandidate, "{}")
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		var id int64
		fmt.Sscan(packetValue(req.Items[0].Text, "Request ID: "), &id)
		return response(attemptAdviceReply(id, "split")), nil
	})
	if _, err := f.e.attemptAdvice(f.ctx, a, source); err != nil {
		t.Fatal(err)
	}
	decisions, err := f.db.Decisions(f.ctx, ref(a.task))
	if err != nil || len(decisions) != 1 {
		t.Fatal("split decision missing", decisions, err)
	}
	target := filepath.Join(f.dir, ".theora", "decisions", "G-1", "T-1.md")
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	before := attemptSplitSnapshot(t, f, source)
	if err := f.e.applyAttemptSplit(f.ctx, ref(a.task), source, decisions[0].Seq); err == nil {
		t.Fatal("file publication failure applied split")
	}
	if after := attemptSplitSnapshot(t, f, source); after != before {
		t.Fatal("file publication failure changed graph or source events", after)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := f.e.applyAttemptSplit(f.ctx, ref(a.task), source, decisions[0].Seq); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(target)
	if err != nil || string(body) != renderDecisions(decisions) {
		t.Fatal("split applied without the complete decision projection", string(body), err)
	}
	after := attemptSplitSnapshot(t, f, source)
	if after == before || f.task("T-1").Status != graph.Pending {
		t.Fatal("reprocessing did not apply split", after)
	}
	checkAttemptSplitAgain(t, f, ref(a.task), source, decisions[0].Seq, target, body)
}

func checkAttemptSplitAgain(t *testing.T, f *fixture, task graph.TaskRef, source, seq int64, target string, body []byte) {
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	f.deps.Store = f.db
	f.deps.Limits.MaxSplitDepth = 1
	f.e = New(f.deps)
	after := attemptSplitSnapshot(t, f, source)
	if err := f.e.applyAttemptSplit(f.ctx, task, source, seq); err != nil {
		t.Fatal(err)
	}
	if again := attemptSplitSnapshot(t, f, source); again != after {
		t.Fatal("reopened split duplicated graph or application events", again)
	}
	bodyAgain, err := os.ReadFile(target)
	if err != nil || string(bodyAgain) != string(body) || f.provider.count("T-1/reviewer") != 1 {
		t.Fatal("reprocessing changed the decision or requested judgment", string(bodyAgain), err)
	}
}

func attemptSplitSnapshot(t *testing.T, f *fixture, source int64) string {
	goal, tasks, edges, err := f.db.GoalCard(f.ctx, f.goalID)
	if err != nil {
		t.Fatal(err)
	}
	events, err := f.db.Events(f.ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	// GoalCard returns a set assembled from a map; snapshot identity is not iteration order.
	slices.SortFunc(tasks, func(a, b graph.Task) int { return a.Seq - b.Seq })
	data, err := json.Marshal([]any{goal, tasks, edges, events})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
