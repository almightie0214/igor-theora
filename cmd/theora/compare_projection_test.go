package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestCompareProjection(t *testing.T) {
	t.Run("empty and states", testCompareProjectionStates)
	t.Run("sorted index and repeated metadata", testCompareProjectionIndex)
	t.Run("finished summaries and rounding", testCompareProjectionSummary)
	t.Run("rule", testCompareProjectionRule)
	t.Run("invalid metadata and source", testCompareProjectionErrors)
	t.Run("report source labels", testCompareProjectionLabels)
}

func testCompareProjectionStates(t *testing.T) {
	index, err := indexCompareTasks(nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(consoleRow{"arms": index.arms, "pairs": index.pairs, "summary": compareSummaries(nil, nil), "rule": compareRule(nil, 0)})
	if err != nil {
		t.Fatal(err)
	}
	compareEqual(t, string(data), `{"arms":[],"pairs":[],"rule":null,"summary":[]}`)
	compareEqual(t, index.counts, consoleRow{"total": 0, "done": 0, "running": 0, "blocked": 0, "pending": 0})
	tasks := []graph.Task{{Status: graph.Done}, {Status: graph.Running}, {Status: graph.Blocked}, {Status: graph.Pending}, {Status: "ready"}}
	index, err = indexCompareTasks(tasks)
	if err != nil {
		t.Fatal(err)
	}
	compareEqual(t, index.counts, consoleRow{"total": 5, "done": 1, "running": 1, "blocked": 1, "pending": 2})
	compareEqual(t, index.arms, []consoleRow{})
	compareEqual(t, index.pairs, []comparePair{})
}

func testCompareProjectionIndex(t *testing.T) {
	tasks := []graph.Task{
		{ID: "first-z", Status: "ready", Compare: `{"source":"source/ten","pair":10,"arm":"z","role":{"Provider":"codex","Model":"old"}}`},
		{ID: "first-a", Status: graph.Done, Compare: `{"source":"source/two","pair":2,"arm":"a","role":{"Provider":"claude","Model":"alpha","Effort":"high","ServiceTier":"default"}}`},
		{ID: "last-z", Status: graph.Running, Compare: `{"source":"ignored-invalid","pair":10,"arm":"z","role":{"Provider":"codex","Model":"new","Effort":"low","ServiceTier":"priority"}}`},
		{ID: "last-a", Status: graph.Blocked, Compare: `{"source":"also-ignored","pair":2,"arm":"a","role":{"Provider":"claude","Model":"last","Effort":"high","ServiceTier":"default"}}`},
	}
	index, err := indexCompareTasks(tasks)
	if err != nil {
		t.Fatal(err)
	}
	compareEqual(t, index.arms, []consoleRow{
		{"name": "a", "provider": "claude", "model": "last", "effort": "high", "service_tier": "default"},
		{"name": "z", "provider": "codex", "model": "new", "effort": "low", "service_tier": "priority"},
	})
	compareEqual(t, index.counts, consoleRow{"total": 4, "done": 1, "running": 1, "blocked": 1, "pending": 1})
	if len(index.pairs) != 2 {
		t.Fatalf("pairs: %+v", index.pairs)
	}
	for i, want := range []struct {
		number          int
		source, ignored string
		arm             string
		positions       []int
	}{
		{2, "two", "also-ignored", "a", []int{1, 3}},
		{10, "ten", "ignored-invalid", "z", []int{0, 2}},
	} {
		pair := index.pairs[i]
		compareEqual(t, []any{pair.number, pair.source, pair.ref}, []any{want.number, "source/" + want.source, graph.TaskRef{GoalID: "source", ID: want.source}})
		if len(pair.tasks) != 2 {
			t.Fatalf("pair tasks: %+v", pair)
		}
		for j, pos := range want.positions {
			compareEqual(t, pair.tasks[j].task, tasks[pos])
			// The decoded metadata must still describe this entry, not the pair's first source.
			compareEqual(t, pair.tasks[j].meta.Source, []string{"source/" + want.source, want.ignored}[j])
			compareEqual(t, []any{pair.tasks[j].meta.Pair, pair.tasks[j].meta.Arm}, []any{want.number, want.arm})
		}
	}
	// This is a projection, not registration validation: no new arm or pair limits.
	index, err = indexCompareTasks([]graph.Task{{Status: graph.Pending, Compare: `{"source":"odd goal/task !","pair":-1}`}})
	if err != nil || len(index.pairs) != 1 || index.pairs[0].number != -1 || index.arms[0]["name"] != "" {
		t.Fatalf("projection added validation: %+v, %v", index, err)
	}
}

func testCompareProjectionSummary(t *testing.T) {
	ledger := []store.AttemptRow{
		{Arm: "a", Finished: true, Outcome: "passed", Rounds: 1, WallMin: 1.2, Findings: 1, Implement: store.Usage{Input: 100, CachedInput: 20, Output: 10}},
		{Arm: "a", Finished: true, Outcome: "gate_failed", Rounds: 0, WallMin: 2.4, Findings: 2, Implement: store.Usage{Input: 20, CachedInput: 5, Output: 1}},
		{Arm: "a", Finished: true, Outcome: "passed", Rounds: 2, WallMin: 6.4, Findings: 3, Implement: store.Usage{Input: 300, CachedInput: 100, Output: 30}},
		{Arm: "a", Finished: false, Outcome: "passed", Rounds: 99, WallMin: 99, Findings: 99, Implement: store.Usage{Input: 999, Output: 999}},
		{Arm: "b", Finished: true, Outcome: "review_rejected", Rounds: 2, WallMin: 7.25, Findings: 4, Implement: store.Usage{Input: 50, CachedInput: 10, Output: 10}},
		{Arm: "unselected", Finished: true, Outcome: "passed", Rounds: 1},
	}
	summary := compareSummaries([]string{"a", "b", "c"}, ledger)
	compareEqual(t, len(summary), 3)
	a, b := summary[0], summary[1]
	compareEqual(t, []any{a.Arm, a.N, a.Passed, a.R1Passed, *a.PassRate, *a.R1PassRate, *a.RoundsMean, a.ImplementUncached, a.ImplementOutput, *a.WallMeanMin, a.Findings}, []any{"a", 3, 2, 1, 0.667, 0.333, 1.0, 295, 41, 3.3, 6})
	compareEqual(t, []any{b.Arm, b.N, b.Passed, b.R1Passed, *b.PassRate, *b.R1PassRate, *b.RoundsMean, b.ImplementUncached, b.ImplementOutput, *b.WallMeanMin, b.Findings}, []any{"b", 1, 0, 0, 0.0, 0.0, 2.0, 40, 10, 7.3, 4})
	data, err := json.Marshal(summary[2])
	if err != nil {
		t.Fatal(err)
	}
	compareEqual(t, string(data), `{"arm":"c","n":0,"passed":0,"r1_passed":0,"pass_rate":null,"r1_pass_rate":null,"rounds_mean":null,"implement_uncached":0,"implement_output":0,"wall_mean_min":null,"findings":0}`)
	if compareRule(summary, 2) != nil {
		t.Fatal("rule includes an arm without finished executions")
	}
	rule := compareRule(summary[:2], 2).(consoleRow)
	compareEqual(t, *rule["pass_gap_points"].(consoleRow)["b"].(*float64), 33.3)
	compareEqual(t, rule["implement_token_ratio"].(consoleRow)["b"], float64(50)/336)
}

func testCompareProjectionRule(t *testing.T) {
	summary := []compareSummary{
		{Arm: "a", N: 3, R1Passed: 1, R1PassRate: compareNumber(1.0/3, 1000)},
		{Arm: "b", N: 6, R1Passed: 1, R1PassRate: compareNumber(1.0/6, 1000), ImplementOutput: 10},
	}
	rule := compareRule(summary, 7).(consoleRow)
	compareEqual(t, rule["pairs"], 7)
	// Display-rounded rates would yield 16.6, not the required exact-count gap.
	compareEqual(t, *rule["pass_gap_points"].(consoleRow)["b"].(*float64), 16.7)
	compareEqual(t, rule["implement_token_ratio"].(consoleRow)["b"], nil)
	compareEqual(t, compareRule(nil, 7), nil)
	compareEqual(t, compareRule([]compareSummary{{Arm: "a"}}, 7), nil)
}

func testCompareProjectionErrors(t *testing.T) {
	for _, text := range []string{`{`, `[]`, `{"pair":"wrong"}`, `null`, `{"source":""}`, `{"source":"goal"}`, `{"source":"/task"}`, `{"source":"goal/"}`, `{"source":"goal/task/extra"}`} {
		t.Run(text, func(t *testing.T) {
			_, err := indexCompareTasks([]graph.Task{{Status: graph.Pending, Compare: text}})
			if err == nil {
				t.Fatalf("accepted %s", text)
			}
			if text == `{"source":"goal"}` && err.Error() != "expected <goal>/<task>" {
				t.Fatalf("source error changed: %v", err)
			}
		})
	}
	// A duplicate pair still decodes every entry, even though only its first source is used.
	_, err := indexCompareTasks([]graph.Task{
		{Status: graph.Pending, Compare: `{"source":"goal/task","pair":1}`},
		{Status: graph.Pending, Compare: `{"pair":1,"role":[]}`},
	})
	if err == nil {
		t.Fatal("ignored malformed duplicate metadata")
	}
}

func testCompareProjectionLabels(t *testing.T) {
	_, s, db := consoleCompareFixture(t, "labels")
	// Preserve valid JSON and source syntax, but point the first pair at a missing original.
	compareSQL(t, db, `UPDATE tasks SET compare=replace(compare, 'source/one', 'missing/task') WHERE goal_id='theora-compare-labels'`)
	// A later duplicate arm/pair supplies the cell and arm metadata, not the source label.
	compareSQL(t, db, `UPDATE tasks SET compare=? WHERE goal_id='theora-compare-labels' AND id='p2-a'`, `{"source":"ignored-invalid","pair":1,"arm":"a","role":{"Model":"last"}}`)
	report, err := consoleCompareReport(context.Background(), s, "labels", compareAt(100))
	if err != nil {
		t.Fatal(err)
	}
	pair := report["pairs"].([]consoleRow)[0]
	compareEqual(t, []any{pair["source"], pair["source_title"], pair["source_seq"]}, []any{"missing/task", "missing/task", nil})
	compareEqual(t, pair["arms"].(consoleRow)["a"].(consoleRow)["task"], "p2-a")
	compareEqual(t, report["arms"].([]consoleRow)[0]["model"], "last")
	index, err := indexCompareTasks([]graph.Task{{Status: graph.Pending, Compare: `{"source":"source/one"}`}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	pairs, err := compareReportTasks(ctx, s, index, nil)
	if !errors.Is(err, context.Canceled) || pairs != nil {
		t.Fatalf("source query error hidden: pairs=%+v err=%v", pairs, err)
	}
}
