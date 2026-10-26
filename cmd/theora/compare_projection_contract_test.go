package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing"
)

func caseCompareProjection(t *testing.T) {
	testHome(t)
	t.Run("empty and states", testCompareProjectionStates)
	t.Run("sorted index and repeated metadata", testCompareProjectionIndex)
	t.Run("finished summaries and rounding", testCompareProjectionSummary)
	t.Run("paired", testCompareProjectionPaired)
	t.Run("invalid metadata and source", testCompareProjectionErrors)
	t.Run("report source labels", testCompareProjectionLabels)
}

func testCompareProjectionErrors(t *testing.T) {
	testHome(t)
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

	_, err := indexCompareTasks([]graph.Task{
		{Status: graph.Pending, Compare: `{"source":"goal/task","pair":1}`},
		{Status: graph.Pending, Compare: `{"pair":1,"role":[]}`},
	})
	if err == nil {
		t.Fatal("ignored malformed duplicate metadata")
	}
}

func testCompareProjectionIndex(t *testing.T) {
	testHome(t)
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
		{"name": "a", "provider": "claude", "model": "last", "effort": "high", "service_tier": "default", "implementer": compareRoleRow(engine.Role{Provider: "claude", Model: "last", Effort: "high", ServiceTier: "default"}), "reviewer": compareRoleRow(engine.Role{}), "without": []string(nil), "contracts": ""},
		{"name": "z", "provider": "codex", "model": "new", "effort": "low", "service_tier": "priority", "implementer": compareRoleRow(engine.Role{Provider: "codex", Model: "new", Effort: "low", ServiceTier: "priority"}), "reviewer": compareRoleRow(engine.Role{}), "without": []string(nil), "contracts": ""},
	})
	compareEqual(t, index.counts, consoleRow{"total": 4, "done": 1, "running": 1, "paused": 0, "blocked": 1, "pending": 1})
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

			compareEqual(t, pair.tasks[j].meta.Source, []string{"source/" + want.source, want.ignored}[j])
			compareEqual(t, []any{pair.tasks[j].meta.Pair, pair.tasks[j].meta.Arm}, []any{want.number, want.arm})
		}
	}

	index, err = indexCompareTasks([]graph.Task{{Status: graph.Pending, Compare: `{"source":"odd goal/task !","pair":-1}`}})
	if err != nil || len(index.pairs) != 1 || index.pairs[0].number != -1 || index.arms[0]["name"] != "" {
		t.Fatalf("projection added validation: %+v, %v", index, err)
	}
}

func testCompareProjectionLabels(t *testing.T) {
	testHome(t)
	_, s, db := consoleCompareFixture(t, "labels")

	compareSQL(t, db, `UPDATE tasks SET compare=replace(compare, 'source/one', 'missing/task') WHERE goal_id='theora-compare-labels'`)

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

func testCompareProjectionPaired(t *testing.T) {
	index, err := indexCompareTasks([]graph.Task{
		{ID: "a", Status: graph.Done, Compare: `{"source":"g/t","pair":1,"arm":"a"}`},
		{ID: "b", Status: graph.Done, Compare: `{"source":"g/t","pair":1,"arm":"b"}`},
		{ID: "c", Status: graph.Running, Compare: `{"source":"g/u","pair":2,"arm":"a"}`},
		{ID: "d", Status: graph.Done, Compare: `{"source":"g/u","pair":2,"arm":"b"}`},
	})
	if err != nil {
		t.Fatal(err)
	}
	latest := map[string]store.AttemptRow{
		"a": {Finished: true, GradeVerdict: "changes_requested", Rounds: 2, WallMin: 4, Review: store.Usage{Input: 20, CachedInput: 5, Output: 5}},
		"b": {Finished: true, GradeVerdict: "pass", Rounds: 1, WallMin: 7, Other: store.Usage{Input: 40, Output: 10}},
		"d": {Finished: true},
	}
	row := comparePaired(index, latest)[0]
	compareEqual(t, []any{row["n"], row["better"], row["equal"], row["worse"], *row["rounds_delta"].(*float64), *row["wall_delta"].(*float64), *row["tokens_delta"].(*float64), *row["token_ratio"].(*float64)}, []any{1, 1, 0, 0, -1.0, 3.0, 30.0, 2.5})
	latest["a"] = store.AttemptRow{Finished: true}
	row = comparePaired(index, latest)[0]
	if row["token_ratio"].(*float64) != nil {
		t.Fatal("zero baseline ratio")
	}
}

func testCompareProjectionStates(t *testing.T) {
	testHome(t)
	index, err := indexCompareTasks(nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(consoleRow{"arms": index.arms, "pairs": index.pairs, "summary": compareSummaries(nil, nil), "paired": comparePaired(index, nil)})
	if err != nil {
		t.Fatal(err)
	}
	compareEqual(t, string(data), `{"arms":[],"paired":[],"pairs":[],"summary":[]}`)
	compareEqual(t, index.counts, consoleRow{"total": 0, "done": 0, "running": 0, "paused": 0, "blocked": 0, "pending": 0})
	tasks := []graph.Task{{Status: graph.Done}, {Status: graph.Running}, {Status: graph.Blocked}, {Status: graph.Pending}, {Status: "ready"}}
	index, err = indexCompareTasks(tasks)
	if err != nil {
		t.Fatal(err)
	}
	compareEqual(t, index.counts, consoleRow{"total": 5, "done": 1, "running": 1, "paused": 0, "blocked": 1, "pending": 2})
	compareEqual(t, index.arms, []consoleRow{})
	compareEqual(t, index.pairs, []comparePair{})
}

func testCompareProjectionSummary(t *testing.T) {
	testHome(t)
	ledger := []store.AttemptRow{
		{Arm: "a", Finished: true, Outcome: "passed", Rounds: 1, WallMin: 1.2, Findings: 1, GradeVerdict: "pass", GradeBlocking: 2, GradeLines: new(int), Grade: store.Usage{Input: 25, CachedInput: 5, Output: 7}, Review: store.Usage{Input: 40, CachedInput: 10, Output: 6}, Other: store.Usage{Input: 20, CachedInput: 5, Output: 4}, Questions: 2, CauseFixed: 3, CauseUnresolved: 1, Lanes: 2, ImplementMin: 3, ReviewMin: 6, GateMin: 9, Implement: store.Usage{Input: 100, CachedInput: 20, Output: 10}},
		{Arm: "a", Finished: true, Outcome: "gate_failed", Rounds: 0, WallMin: 2.4, Findings: 2, Implement: store.Usage{Input: 20, CachedInput: 5, Output: 1}},
		{Arm: "a", Finished: true, Outcome: "passed", Rounds: 2, WallMin: 6.4, Findings: 3, Implement: store.Usage{Input: 300, CachedInput: 100, Output: 30}},
		{Arm: "a", Finished: false, Outcome: "passed", Rounds: 99, WallMin: 99, Findings: 99, Implement: store.Usage{Input: 999, Output: 999}},
		{Arm: "b", Finished: true, Outcome: "review_rejected", Rounds: 2, WallMin: 7.25, Findings: 4, Implement: store.Usage{Input: 50, CachedInput: 10, Output: 10}},
		{Arm: "unselected", Finished: true, Outcome: "passed", Rounds: 1},
	}
	summary := compareSummaries([]string{"a", "b", "c"}, ledger)
	compareEqual(t, len(summary), 3)
	a, b := summary[0], summary[1]
	compareEqual(t, []any{a.Arm, a.N, a.Passed, a.R1Passed, *a.RoundsMean, a.ImplementUncached, a.ImplementOutput, *a.WallMeanMin, a.Findings, a.Outcomes["gate_failed"]}, []any{"a", 3, 2, 1, 1.0, 295, 41, 3.3, 6, 1})
	compareEqual(t, []any{b.Arm, b.N, b.Passed, b.R1Passed, *b.RoundsMean, b.ImplementUncached, b.ImplementOutput, *b.WallMeanMin, b.Findings}, []any{"b", 1, 0, 0, 2.0, 40, 10, 7.3, 4})
	compareEqual(t, []any{a.GradePassed, a.GradeBlocking, a.GradeUncached, a.GradeOutput, a.ReviewUncached, a.ReviewOutput, a.OtherUncached, a.OtherOutput, a.Questions, a.CauseTotal, a.CauseUnresolved, a.Lanes, *a.LinesMedian, *a.ImplementMeanMin, *a.ReviewMeanMin, *a.GateMeanMin}, []any{1, 2, 20, 7, 30, 6, 15, 4, 2, 3, 1, 2, 0.0, 1.0, 2.0, 3.0})
	compareEqual(t, *a.CacheRate, float64(140)/480)
	if summary[2].RoundsMean != nil || summary[2].CacheRate != nil || summary[2].LinesMedian != nil {
		t.Fatal("empty summary has measured values")
	}
}
