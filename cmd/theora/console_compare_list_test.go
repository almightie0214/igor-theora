package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// No embedded Store: this reader cannot supply the report's Goal/Task lookups.
type observedCompareList struct {
	s           *store.Store
	calls       []string
	since, now  time.Time
	failAt      int
	failure     error
	cancelAfter int
	cancel      context.CancelFunc
}

func (r *observedCompareList) record(call string) error {
	r.calls = append(r.calls, call)
	if r.failAt == len(r.calls) {
		return r.failure
	}
	return nil
}

func (r *observedCompareList) afterRead() {
	if r.cancelAfter == len(r.calls) {
		r.cancel()
	}
}

func (r *observedCompareList) Goals(ctx context.Context) ([]graph.Goal, error) {
	defer r.afterRead()
	if err := r.record("Goals"); err != nil {
		return nil, err
	}
	return r.s.Goals(ctx)
}

func (r *observedCompareList) GoalCreatedAt(ctx context.Context, id string) (time.Time, error) {
	defer r.afterRead()
	if err := r.record("Created:" + id); err != nil {
		return time.Time{}, err
	}
	return r.s.GoalCreatedAt(ctx, id)
}

func (r *observedCompareList) Tasks(ctx context.Context, id string) ([]graph.Task, error) {
	defer r.afterRead()
	if err := r.record("Tasks:" + id); err != nil {
		return nil, err
	}
	return r.s.Tasks(ctx, id)
}

func (r *observedCompareList) AttemptLedger(ctx context.Context, since, now time.Time) ([]store.AttemptRow, error) {
	defer r.afterRead()
	r.since, r.now = since, now
	if err := r.record("Ledger"); err != nil {
		return nil, err
	}
	return r.s.AttemptLedger(ctx, since, now)
}

func addCompareListGoal(t *testing.T, s *store.Store, db *sql.DB, id string, minute int) {
	goal := graph.Goal{ID: id, Title: "title " + id}
	tasks := []graph.Task{{GoalID: id, ID: "p1-a", Title: "task", Status: graph.Pending, Compare: `{"source":"absent/task","pair":1,"arm":"a","role":{"Provider":"codex","Model":"model","Effort":"high","ServiceTier":"priority"}}`}}
	if err := s.AddGoal(context.Background(), goal, tasks, nil); err != nil {
		t.Fatal(err)
	}
	compareSQL(t, db, "UPDATE goals SET created_at=? WHERE id=?", compareAt(minute).Format(time.RFC3339), id)
}

func TestCompareListSingleLedger(t *testing.T) {
	for _, count := range []int{0, 1, 3} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			dir, s := projectStore(t)
			db := compareDB(t, dir)
			addCompareListGoal(t, s, db, "ordinary", -10)
			wantCalls := []string{"Goals"}
			for i := 0; i < count; i++ {
				id := fmt.Sprintf("theora-compare-%d", i)
				// The earliest goal is last in Goals order, not first.
				addCompareListGoal(t, s, db, id, 10-i)
				wantCalls = append(wantCalls, "Created:"+id, "Tasks:"+id)
			}
			if count > 0 {
				wantCalls = append(wantCalls, "Ledger")
			}
			r := &observedCompareList{s: s}
			value, err := consoleCompareList(context.Background(), r, compareAt(100))
			if err != nil {
				t.Fatal(err)
			}
			compareEqual(t, len(value["compares"].([]consoleRow)), count)
			compareEqual(t, r.calls, wantCalls)
			if count > 0 {
				compareEqual(t, []time.Time{r.since, r.now}, []time.Time{compareAt(11 - count), compareAt(100)})
			}
		})
	}
}

func TestCompareListValues(t *testing.T) {
	_, s, db := consoleCompareFixture(t, "values")
	comparePass(t, s, db, "values", "p1-a", 1, 1, 10)
	compareTaskState(t, db, "values", "p1-b", "blocked", 1)
	compareReportRun(t, s, "values", "p1-b", store.Run{Stage: "implement", Attempt: 1, Round: 1, Status: "failed", Failure: graph.GateFailed}, 15)
	compareTaskState(t, db, "values", "p2-a", "running", 1)
	compareTaskState(t, db, "values", "p2-b", "ready", 0)
	for _, id := range []string{"theora-compare-a-empty", "theora-compare-z-empty"} {
		if err := s.AddGoal(context.Background(), graph.Goal{ID: id, Title: id}, nil, nil); err != nil {
			t.Fatal(err)
		}
		compareSQL(t, db, "UPDATE goals SET created_at=? WHERE id=?", compareAt(1).Format(time.RFC3339), id)
	}
	value, err := consoleCompareList(context.Background(), s, compareAt(100))
	if err != nil {
		t.Fatal(err)
	}
	empty := func(id string) consoleRow {
		return consoleRow{"id": id, "goal": "theora-compare-" + id, "title": "theora-compare-" + id, "created_at": compareAt(1), "arms": []consoleRow{}, "pairs": 0, "tasks": consoleRow{"total": 0, "done": 0, "running": 0, "blocked": 0, "pending": 0}, "summary": []consoleRow{}}
	}
	want := consoleRow{"compares": []consoleRow{empty("a-empty"), empty("z-empty"), {
		"id": "values", "goal": "theora-compare-values", "title": "비교 values", "created_at": compareAt(0),
		"arms": []consoleRow{
			{"name": "a", "provider": "codex", "model": "first", "effort": "high", "service_tier": "default"},
			{"name": "b", "provider": "codex", "model": "other", "effort": "low", "service_tier": ""},
		},
		"pairs": 2, "tasks": consoleRow{"total": 4, "done": 1, "running": 1, "blocked": 1, "pending": 1},
		"summary": []consoleRow{{"arm": "a", "n": 1, "passed": 1}, {"arm": "b", "n": 1, "passed": 0}},
	}}}
	compareEqual(t, value, want)
	rows := value["compares"].([]consoleRow)
	for _, row := range rows {
		report, err := consoleCompareReport(context.Background(), s, row["id"].(string), compareAt(100))
		if err != nil {
			t.Fatal(err)
		}
		projected := []consoleRow{}
		for _, arm := range report["summary"].([]compareSummary) {
			projected = append(projected, consoleRow{"arm": arm.Arm, "n": arm.N, "passed": arm.Passed})
		}
		compareEqual(t, row["summary"], projected)
	}
	_, noGoals := projectStore(t)
	data, err := consoleCompareList(context.Background(), noGoals, compareAt(100))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	compareEqual(t, string(encoded), `{"compares":[]}`)
}

func TestCompareListWindow(t *testing.T) {
	_, s, db := consoleCompareFixture(t, "old")
	addCompareListGoal(t, s, db, "theora-compare-new", 10)
	addCompareListGoal(t, s, db, "ordinary", 0)
	comparePass(t, s, db, "old", "p1-a", 1, 1, 0)  // Inclusive lower bound.
	comparePass(t, s, db, "old", "p1-b", 1, 1, 20) // Inclusive upper bound; ends later.
	compareTaskState(t, db, "old", "p2-a", "running", 1)
	compareReportRun(t, s, "old", "p2-a", store.Run{Stage: "review", Attempt: 1, Round: 1, Result: `{"verdict":"pass"}`}, 15)
	comparePass(t, s, db, "old", "p2-b", 1, 1, 21) // Outside the request window.
	compareReportRun(t, s, "new", "p1-a", store.Run{Stage: "prepare", Attempt: 1, Status: "failed", Failure: graph.GateFailed}, 9)
	comparePass(t, s, db, "new", "p1-a", 2, 1, 10)
	// A different Goal with matching arm metadata must not enter either summary.
	run, err := s.StartRun(context.Background(), store.Run{GoalID: "ordinary", TaskID: "p1-a", Attempt: 1, Stage: "implement", StartedAt: compareAt(15)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(context.Background(), run, "failed", graph.GateFailed, "", store.Usage{}, compareAt(16)); err != nil {
		t.Fatal(err)
	}
	compareSQL(t, db, "UPDATE tasks SET status='blocked',attempt=1 WHERE goal_id='ordinary'")
	value, err := consoleCompareList(context.Background(), s, compareAt(20))
	if err != nil {
		t.Fatal(err)
	}
	rows := value["compares"].([]consoleRow)
	compareEqual(t, rows[0]["summary"], []consoleRow{{"arm": "a", "n": 1, "passed": 1}})
	compareEqual(t, rows[1]["summary"], []consoleRow{{"arm": "a", "n": 1, "passed": 1}, {"arm": "b", "n": 1, "passed": 1}})
	// A future goal must fail even when an older goal supplies a valid global minimum.
	compareSQL(t, db, "UPDATE goals SET created_at=? WHERE id='theora-compare-new'", compareAt(21).Format(time.RFC3339))
	r := &observedCompareList{s: s}
	value, err = consoleCompareList(context.Background(), r, compareAt(20))
	if value != nil || err == nil || err.Error() != "attempt ledger: since must not follow until" {
		t.Fatalf("future creation: %v %v", value, err)
	}
}

func TestCompareListErrors(t *testing.T) {
	dir, s := projectStore(t)
	db := compareDB(t, dir)
	addCompareListGoal(t, s, db, "theora-compare-a", 0)
	addCompareListGoal(t, s, db, "theora-compare-b", 1)
	calls := []string{"Goals", "Created:theora-compare-a", "Tasks:theora-compare-a", "Created:theora-compare-b", "Tasks:theora-compare-b", "Ledger"}
	for i := range calls {
		t.Run(fmt.Sprintf("error-%d", i), func(t *testing.T) {
			failure := errors.New("fixed read failure")
			r := &observedCompareList{s: s, failAt: i + 1, failure: failure}
			value, err := consoleCompareList(context.Background(), r, compareAt(100))
			if value != nil || !errors.Is(err, failure) {
				t.Fatalf("read failure: %v %v", value, err)
			}
			compareEqual(t, r.calls, calls[:i+1]) // No retry or reads after failure.
		})
		t.Run(fmt.Sprintf("cancel-%d", i), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := &observedCompareList{s: s, cancelAfter: i + 1, cancel: cancel}
			value, err := consoleCompareList(ctx, r, compareAt(100))
			if value != nil || !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation: %v %v", value, err)
			}
			end := min(i+2, len(calls))
			compareEqual(t, r.calls, calls[:end])
		})
	}
	t.Run("already canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		r := &observedCompareList{s: s}
		value, err := consoleCompareList(ctx, r, compareAt(100))
		if value != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled request: %v %v", value, err)
		}
		compareEqual(t, r.calls, calls[:1])
	})
	t.Run("empty canceled", testCompareListEmptyCanceled)
	t.Run("metadata", testCompareListMetadataErrors)
}

func testCompareListEmptyCanceled(t *testing.T) {
	_, s := projectStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &observedCompareList{s: s, cancelAfter: 1, cancel: cancel}
	value, err := consoleCompareList(ctx, r, compareAt(100))
	if value != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("empty canceled list: %v %v", value, err)
	}
	compareEqual(t, r.calls, []string{"Goals"})
}

func testCompareListMetadataErrors(t *testing.T) {
	dir, s := projectStore(t)
	db := compareDB(t, dir)
	addCompareListGoal(t, s, db, "theora-compare-a", 0)
	for _, meta := range []string{`{`, `{"source":"bad-source","pair":1,"arm":"a"}`} {
		compareSQL(t, db, "UPDATE tasks SET compare=? WHERE goal_id='theora-compare-a'", meta)
		r := &observedCompareList{s: s}
		value, err := consoleCompareList(context.Background(), r, compareAt(100))
		if value != nil || err == nil {
			t.Fatalf("invalid metadata %s: %v %v", meta, value, err)
		}
		compareEqual(t, r.calls, []string{"Goals", "Created:theora-compare-a", "Tasks:theora-compare-a"})
	}
}

func TestCompareListRefresh(t *testing.T) {
	_, s, db := consoleCompareFixture(t, "refresh")
	r := &observedCompareList{s: s}
	read := func() consoleRow {
		value, err := consoleCompareList(context.Background(), r, compareAt(100))
		if err != nil {
			t.Fatal(err)
		}
		return value["compares"].([]consoleRow)[0]
	}
	first := read()
	compareEqual(t, first["summary"], []consoleRow{{"arm": "a", "n": 0, "passed": 0}, {"arm": "b", "n": 0, "passed": 0}})
	comparePass(t, s, db, "refresh", "p1-a", 1, 1, 10)
	second := read()
	compareEqual(t, second["summary"], []consoleRow{{"arm": "a", "n": 1, "passed": 1}, {"arm": "b", "n": 0, "passed": 0}})
	compareEqual(t, second["tasks"], consoleRow{"total": 4, "done": 1, "running": 0, "blocked": 0, "pending": 3})
	compareEqual(t, first["tasks"], consoleRow{"total": 4, "done": 0, "running": 0, "blocked": 0, "pending": 4})
	compareEqual(t, r.calls, []string{"Goals", "Created:theora-compare-refresh", "Tasks:theora-compare-refresh", "Ledger", "Goals", "Created:theora-compare-refresh", "Tasks:theora-compare-refresh", "Ledger"})
}
