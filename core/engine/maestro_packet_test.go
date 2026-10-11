package engine

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestMaestroPacketIncludesFailureAndHistory(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, []graph.Edge{{From: "t1", To: "t2"}})
	id := blockForMaestro(f, "t1")
	if err := f.db.Tell(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, "Please clarify", "human"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(".theora", "salvage", "t1.patch")
	f.write(path, strings.Repeat("patch\n", 50000))
	result, _ := json.Marshal(map[string]any{"output": strings.Repeat("gate output\n", 9000), "salvage_patch": filepath.Join(f.dir, path)})
	runs := []store.Run{{ID: id, Stage: "implement", Attempt: 1, Result: `{"summary":"oldest summary"}`},
		{Stage: "implement", Attempt: 2, Result: `{"summary":"second summary"}`},
		{Stage: "implement", Attempt: 3, Result: `{"summary":"third summary"}`},
		{Stage: "gate", Attempt: 4, Failure: graph.GateFailed, Result: string(result)},
		{Stage: "maestro", Round: 1, Status: "succeeded", Result: `{"action":"reply","text":"Prior reply"}`}}
	packet, err := f.e.maestroPacket(f.ctx, f.task("t1"), runs)
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, packet, "second summary", "third summary", "gate output", "# Salvage", "patch", "Please clarify", "Prior reply", `"deps": [`, `"t1"`, `"touches": [`, `"t2.txt"`)
	if strings.Contains(packet, "oldest summary") {
		t.Fatal("History exceeded latest three attempts")
	}
	for _, section := range []struct {
		start, end string
		limit      int
	}{{"# Last failure\n\n", "\n\n# Salvage", 64 * 1024}, {"# Salvage\n\n", "\n\n# Usage", 200 * 1024}} {
		at := strings.Index(packet, section.start) + len(section.start)
		n := strings.Index(packet[at:], section.end)
		if n > section.limit {
			t.Errorf("%s size=%d", section.start, n)
		}
	}
	task := f.task("t1")
	task.Status = graph.Running
	packet, err = f.e.maestroPacket(f.ctx, task, runs)
	if err != nil || strings.Contains(packet, "# Last failure") {
		t.Fatalf("running packet: %v\n%s", err, packet)
	}
}

func TestMaestroHistoryAfterRetry(t *testing.T) {
	t.Parallel()
	runs := []store.Run{{Stage: "implement", Attempt: 1, Result: `{"summary":"old one"}`},
		{Stage: "implement", Attempt: 2, Result: `{"summary":"two"}`},
		{Stage: "implement", Attempt: 3, Result: `{"summary":"three"}`},
		{Stage: "maestro", Result: `{"action":"retry"}`},
		{Stage: "implement", Attempt: 1, Result: `{"summary":"new one"}`}}
	history, maestro := maestroHistory(runs)
	requireText(t, history, "two", "three", "new one")
	requireText(t, maestro, "retry")
	if strings.Contains(history, "old one") {
		t.Fatal("reset attempt number included stale history")
	}
}

func TestMaestroFailureDetails(t *testing.T) {
	t.Parallel()
	deps := newPacketDeps(t, oneTask())
	e := New(deps)
	task := graph.Task{GoalID: "g1", ID: "t1"}
	cases := []struct {
		runs []store.Run
		want []string
	}{
		{[]store.Run{{Stage: "implement", Failure: graph.NeedsInput, Result: `{"question":"Which?","context":"Choose one"}`}}, []string{"Question: Which?", "Context: Choose one"}},
		{[]store.Run{{Stage: "implement", Result: `{"dispositions":[{"finding":1,"action":"fixed","reason":"tested"}]}`}, {Stage: "review", Failure: graph.ReviewRejected, Result: `{"findings":[{"summary":"Still broken"}]}`}}, []string{"Still broken", "tested", "dispositions"}},
		{[]store.Run{{Stage: "implement", Failure: graph.BudgetExhausted, Usage: store.Usage{Input: 40, CachedInput: 10, Output: 20}, StartedAt: deps.Clock.Now(), FinishedAt: deps.Clock.Now().Add(time.Minute), Result: "null"}}, []string{"budget_exhausted", "input=40", "cached=10", "output=20", "duration=1m0s"}},
	}
	for _, c := range cases {
		text, _ := e.maestroFailure(task, c.runs)
		requireText(t, text, c.want...)
	}
}
