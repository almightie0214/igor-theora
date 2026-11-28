package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func controlTasks(ids ...string) []graph.Task {
	var tasks []graph.Task
	for _, id := range ids {
		tasks = append(tasks, graph.Task{ID: id, Touches: []string{defaultTaskFile(id)}})
	}
	return tasks
}

func holdControlTask(f *fixture, id string) (<-chan struct{}, chan<- struct{}) {
	entered, release := make(chan struct{}, 4), make(chan struct{})
	f.provider.set(id+"/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		entered <- struct{}{}
		select {
		case <-release:
			return writeSubmit(defaultTaskFile(id), "controlled\n"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	return entered, release
}

func caseExecutionAdmission(t *testing.T) {
	t.Parallel()
	t.Run("G5 then project with slots touches and dependencies", testExecutionOrder)
	t.Run("paused does not jump earlier requests", testExecutionPaused)
	t.Run("process continued precedes same-rank longer chain", parallelFixtureBubble(func(t *testing.T) { testExecutionContinued(t, false, true) }))
	t.Run("running occupancy blocks higher-rank overlapping task", parallelFixtureBubble(func(t *testing.T) { testExecutionContinued(t, true, true) }))
	t.Run("higher-rank disjoint task precedes process continued", parallelFixtureBubble(func(t *testing.T) { testExecutionContinued(t, true, false) }))
	t.Run("active is not preempted", testExecutionActive)
	t.Run("earlier paused task precedes new work", testExecutionOlderPaused)
}

func testExecutionOrder(t *testing.T) { t.Parallel(); synctest.Test(t, bubbletestExecutionOrder) }

func bubbletestExecutionOrder(t *testing.T) {

	f := newFixture(t, nil, nil)
	clearSelection(t, f)
	addExecutionGoal(t, f, "G-2", controlTasks("T-1"), nil)
	addExecutionGoal(t, f, "G-3", []graph.Task{{ID: "T-2", Touches: []string{"same.txt"}}, {ID: "T-3", Touches: []string{"next.txt"}}}, []graph.Edge{{From: "T-2", To: "T-3"}})
	addExecutionGoal(t, f, "G-4", []graph.Task{{ID: "T-5", Touches: []string{"same.txt"}}}, nil)
	selectExecution(t, f, "goal", "start", "G-3")
	selectExecution(t, f, "project", "start", "")
	first, release := holdControlTask(f, "T-2")
	later, _ := holdControlTask(f, "T-1")
	holdControlTask(f, "T-5")
	next, _ := holdControlTask(f, "T-3")
	f.e.deps.Limits.MaxParallelTasks = 1
	f.tick()
	awaitSignal(t, f.waitCtx, first)
	if f.e.active[taskKey{"G-2", "T-1"}] != nil {
		t.Fatal("G5 lost initial request order")
	}
	f.e.deps.Limits.MaxParallelTasks = 2
	f.tick()
	awaitSignal(t, f.waitCtx, later)
	if f.e.active[taskKey{"G-4", "T-5"}] != nil || f.e.active[taskKey{"G-3", "T-3"}] != nil {
		t.Fatal("touches or dependency bypass")
	}

	if len(f.e.active) != 2 {
		t.Fatal("slots not filled", len(f.e.active))
	}
	j := f.e.active[taskKey{"G-3", "T-2"}]
	release <- struct{}{}
	awaitAttempt(f, j)
	f.tick()
	awaitSignal(t, f.waitCtx, next)
	if f.e.active[taskKey{"G-4", "T-5"}] != nil {
		t.Fatal("slot limit exceeded")
	}
	state, err := f.db.TaskExecution(f.ctx, graph.TaskRef{GoalID: "G-3", ID: "T-3"})
	if err != nil || state.FirstRequestOrder != 1 {
		t.Fatal("successor lost first request", state, err)
	}
}

func testExecutionPaused(t *testing.T) { t.Parallel(); synctest.Test(t, bubbletestExecutionPaused) }

func bubbletestExecutionPaused(t *testing.T) {

	f := newFixture(t, controlTasks("T-1"), nil)
	entered, _ := holdControlTask(f, "T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	j.cancel()
	awaitAttempt(f, j)
	if err := f.e.collect(f.ctx); err != nil {
		t.Fatal(err)
	}
	clearSelection(t, f)
	// An older running attempt may predate stored request ordering.
	executionSQL(t, f, "UPDATE goals SET first_request_order=0 WHERE id='G-1'")

	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	f.transition("T-1", graph.Event{Kind: graph.UserStopped})
	addExecutionGoal(t, f, "G-2", controlTasks("T-2"), nil)
	selectExecution(t, f, "goal", "start", "G-2")
	selectExecution(t, f, "project", "start", "")
	f.e.deps.Limits.MaxParallelTasks = 1
	fresh, freshRelease := holdControlTask(f, "T-2")
	old, _ := holdControlTask(f, "T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, fresh)
	if f.task("T-1").Status != graph.Paused {
		t.Fatal("paused inflated before dispatch", f.task("T-1"))
	}
	if f.e.active[taskKey{"G-1", "T-1"}] != nil {
		t.Fatal("old work jumped earlier request")
	}
	selectExecution(t, f, "task", "stop", "G-1/T-1")
	j = f.e.active[taskKey{"G-2", "T-2"}]
	freshRelease <- struct{}{}
	awaitAttempt(f, j)
	f.tick()
	if f.e.active[taskKey{"G-1", "T-1"}] != nil {
		t.Fatal("deselected waiting task restarted")
	}
	selectExecution(t, f, "task", "start", "G-1/T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, old)
	if f.task("T-1").Status != graph.Running || f.task("T-1").Attempt != 1 {
		t.Fatal("paused attempt not continued", f.task("T-1"))
	}
}

func testExecutionContinued(t *testing.T, higherRank, overlap bool) {

	f := newFixture(t, []graph.Task{{ID: "T-1", Touches: []string{"same.txt"}}}, nil)
	entered, _ := holdControlTask(f, "T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	first := runsAt(f.runs("T-1"), "implement")[0]
	j := f.e.active[taskKey{"G-1", "T-1"}]
	j.cancel()
	awaitAttempt(f, j)
	if err := f.e.collect(f.ctx); err != nil {
		t.Fatal(err)
	}
	clearSelection(t, f)
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	touch := "new.txt"
	if overlap {
		touch = "same.txt"
	}
	addExecutionGoal(t, f, "G-2", []graph.Task{{ID: "T-2", Touches: []string{touch}}, {ID: "T-3", Touches: []string{"next.txt"}}}, []graph.Edge{{From: "T-2", To: "T-3"}})
	selectExecution(t, f, "goal", "start", "G-2")
	selectExecution(t, f, "goal", "start", "G-1")
	if higherRank {
		setSchedulingPriority(t, f, []string{"G-2"})
	}
	old, _ := holdControlTask(f, "T-1")
	fresh, _ := holdControlTask(f, "T-2")
	f.e.deps.Limits.MaxParallelTasks = 1
	f.tick()
	want, blocked, started := taskKey{"G-1", "T-1"}, taskKey{"G-2", "T-2"}, old
	if higherRank && !overlap {
		want, blocked, started = blocked, want, fresh
	}
	if len(f.e.active) != 1 || f.e.active[want] == nil || f.e.active[blocked] != nil {
		t.Fatalf("wrong continued admission: want %v, blocked %v, active %v", want, blocked, f.e.active)
	}
	awaitSignal(t, f.waitCtx, started)
	waits := readState(t, f).TouchWaits
	expected := map[string][]string{}
	if overlap {
		expected["G-2/T-2"] = []string{"G-1/T-1"}
	}
	if !reflect.DeepEqual(waits, expected) {
		t.Fatalf("running occupancy waits=%v want=%v", waits, expected)
	}
	if overlap {
		checkContinuedAttempt(t, f, "T-1", first)
	}
}

func checkContinuedAttempt(t *testing.T, f *fixture, id string, first store.Run) {
	t.Helper()
	runs := runsAt(f.runs(id), "implement")
	if len(runs) != 2 || runs[1].Attempt != first.Attempt || runs[1].Worktree != first.Worktree || f.task(id).Attempt != first.Attempt {
		t.Fatal("continued work did not keep its attempt and worktree", runs, f.task(id))
	}
}

func testExecutionOlderPaused(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubbletestExecutionOlderPaused)
}

func bubbletestExecutionOlderPaused(t *testing.T) {

	f := newFixture(t, controlTasks("T-1"), nil)
	clearSelection(t, f)
	selectExecution(t, f, "goal", "start", "G-1")
	entered, _ := holdControlTask(f, "T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	j.cancel()
	awaitAttempt(f, j)
	if err := f.e.collect(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	f.transition("T-1", graph.Event{Kind: graph.UserStopped})
	selectExecution(t, f, "goal", "stop", "G-1")
	addExecutionGoal(t, f, "G-2", controlTasks("T-2"), nil)
	selectExecution(t, f, "goal", "start", "G-2")
	selectExecution(t, f, "goal", "start", "G-1")
	f.e.deps.Limits.MaxParallelTasks = 1
	old, _ := holdControlTask(f, "T-1")
	holdControlTask(f, "T-2")
	f.tick()
	awaitSignal(t, f.waitCtx, old)
	if f.e.active[taskKey{"G-2", "T-2"}] != nil || f.task("T-1").Attempt != 1 {
		t.Fatal("paused task lost original request order")
	}
}

func testExecutionActive(t *testing.T) { t.Parallel(); synctest.Test(t, bubbletestExecutionActive) }

func bubbletestExecutionActive(t *testing.T) {

	f := newFixture(t, controlTasks("T-1"), nil)
	addExecutionGoal(t, f, "G-2", controlTasks("T-2"), nil)
	clearSelection(t, f)
	selectExecution(t, f, "goal", "start", "G-2")
	selectExecution(t, f, "goal", "stop", "G-2")
	selectExecution(t, f, "goal", "start", "G-1")
	f.e.deps.Limits.MaxParallelTasks = 1
	active, _ := holdControlTask(f, "T-1")
	holdControlTask(f, "T-2")
	f.tick()
	awaitSignal(t, f.waitCtx, active)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	selectExecution(t, f, "goal", "start", "G-2")
	f.tick()
	if f.e.active[taskKey{"G-1", "T-1"}] != j || len(f.e.active) != 1 {
		t.Fatal("active task preempted or slot bypassed")
	}
}

func clearSelection(t *testing.T, f *fixture) {
	if _, err := f.db.ResetExecution(f.ctx); err != nil {
		t.Fatal(err)
	}
}

func selectExecution(t *testing.T, f *fixture, scope, action, target string) {
	c, err := f.db.ExecutionControl(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.SelectExecution(f.ctx, store.ExecutionRequest{Scope: scope, Action: action, Target: target, ExpectedGeneration: c.Generation}); err != nil {
		t.Fatal(err)
	}
}

func addExecutionGoal(t *testing.T, f *fixture, id string, tasks []graph.Task, edges []graph.Edge) {
	for i := range tasks {
		tasks[i].GoalID, tasks[i].Title, tasks[i].Spec = id, tasks[i].ID, "Implement "+tasks[i].ID
		tasks[i].Status = graph.Pending
	}
	for i := range edges {
		edges[i].GoalID = id
	}
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: id, Title: id, Spec: "Admission"}, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func executionSQL(t *testing.T, f *fixture, query string, args ...any) {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	if _, err := db.ExecContext(f.ctx, query, args...); err != nil {
		t.Fatal(err)
	}
}

type slotBook struct {
	mu           sync.Mutex
	limit, used  int
	taken, given int
	deny         bool
	afterTake    func()
}

func (s *slotBook) Available() int { return s.limit }
func (s *slotBook) Take(n int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deny || s.used+n > s.limit {
		return false
	}
	s.used += n
	s.taken += n
	if s.afterTake != nil {
		s.afterTake()
	}
	return true
}
func (s *slotBook) Give(n int) { s.mu.Lock(); defer s.mu.Unlock(); s.used -= n; s.given += n }
func (s *slotBook) totals() (int, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.used, s.taken, s.given
}
func (s *slotBook) count() int { s.mu.Lock(); defer s.mu.Unlock(); return s.used }

func caseSharedSlotReservations(t *testing.T) {
	t.Run("shared limit converges after natural completion", testSharedConvergence)
	t.Run("pair denied atomically and returned on finish", fixtureBubble(func(t *testing.T) {
		f := newCompareFixture(t, "T-1", "T-2")
		book := &slotBook{limit: 2, deny: true}
		f.e.deps.Slots = book
		f.tick()
		if len(f.e.active) != 0 || book.count() != 0 {
			t.Fatal("denied pair occupied slots", f.e.active, book.count())
		}
		book.deny = false
		first, _ := holdControlTask(f, "T-1")
		// Comparison tasks use their pinned model.
		f.provider.set("T-1/arm-a", f.provider.scripts["T-1/implementer"])
		second, _ := holdControlTask(f, "T-2")
		f.provider.set("T-2/arm-a", f.provider.scripts["T-2/implementer"])
		f.tick()
		awaitSignal(t, f.waitCtx, first)
		awaitSignal(t, f.waitCtx, second)
		if book.count() != 2 {
			t.Fatal("pair not reserved", book.count())
		}
		if err := f.e.Leave(f.ctx); err != nil {
			t.Fatal(err)
		}
		if book.count() != 0 {
			t.Fatal("finished jobs kept slots", book.count())
		}
	}))
	t.Run("selection change returns unused reservation", fixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		clearSelection(t, f)
		selectExecution(t, f, "project", "start", "")
		book := &slotBook{limit: 1, afterTake: func() { selectExecution(t, f, "project", "stop", "") }}
		f.e.deps.Slots = book
		f.tick()
		if len(f.e.active) != 0 || book.count() != 0 {
			t.Fatal("unused slot leaked", book.count())
		}
		book.afterTake = nil
		selectExecution(t, f, "project", "start", "")
		f.done()
		if book.count() != 0 {
			t.Fatal("completed slot leaked", book.count())
		}
	}))
	t.Run("dispatch error returns reservation", fixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		book := &slotBook{limit: 1}
		f.e.deps.Slots = book
		executionSQL(t, f, `CREATE TRIGGER deny_start BEFORE UPDATE ON tasks WHEN NEW.status='running' BEGIN SELECT RAISE(FAIL,'start denied'); END`)
		if err := f.e.Tick(f.ctx); err == nil {
			t.Fatal("dispatch unexpectedly succeeded")
		}
		if book.count() != 0 {
			t.Fatal("failed dispatch leaked slot", book.count())
		}
		executionSQL(t, f, "DROP TRIGGER deny_start")
		f.done()
	}))
}

func caseHostStateRouting(t *testing.T) { synctest.Test(t, bubblecaseHostStateRouting) }

func bubblecaseHostStateRouting(t *testing.T) {
	f := newFixture(t, nil, nil)
	var host HostState
	f.e.deps.HostState = func(s HostState) error { host = s; return nil }
	f.e.stateAuth(true, "codex")
	f.e.statePush(true)
	f.e.deps.Switch = &testSwitch{pending: true}
	work := func(ctx context.Context) error { <-ctx.Done(); return nil }
	f.e.startBackground(f.ctx, &f.e.wiki, &backgroundJob{runID: 36}, work)
	f.e.startBackground(f.ctx, &f.e.curator, &backgroundJob{runID: 37}, work)
	touch, held := map[string][]string{"g/t": {"g/other"}}, []string{"g/z", "g/t"}
	f.e.stateWork(touch, held)
	want := []workState{{Stage: "wiki", Run: 36, Since: f.clock.Now()}, {Stage: "curate", Run: 37, Since: f.clock.Now()}}
	if !reflect.DeepEqual(host.Background, want) || !reflect.DeepEqual(host.SwitchWaits, want[:1]) {
		t.Fatal("host work observations missing or curator blocked switch", host)
	}
	if got := readState(t, f).SwitchHeld; !reflect.DeepEqual(got, []string{"g/t", "g/z"}) {
		t.Fatal("project held Tasks missing or unsorted", got)
	}
	writes := 0
	f.e.deps.HostState = func(s HostState) error { host = s; writes++; return nil }
	f.e.deps.StateChanged = func() { writes++ }
	f.clock.advance(time.Minute)
	f.e.stateWork(touch, held)
	if writes != 0 {
		t.Fatal("unchanged work observation was published again", writes)
	}
	if host.AuthPaused == nil || host.AuthPaused.Provider != "codex" || host.BinaryRevision != f.e.state.BinaryRevision {
		t.Fatal("host observation missing", host)
	}
	checkProjectStateRouting(t, f)
	f.e.deps.Switch = &testSwitch{}
	f.e.stateWork(touch, held)
	if len(host.Background) != 2 || len(host.SwitchWaits) != 0 {
		t.Fatal("ended switch wait was retained or hid background work", host)
	}
	if err := f.e.Leave(f.ctx); err != nil {
		t.Fatal(err)
	}
	if len(host.Background) != 0 || len(host.SwitchWaits) != 0 || len(readState(t, f).SwitchHeld) != 0 {
		t.Fatal("shutdown left work observations", host, readState(t, f))
	}
	f.e.deps.HostState = func(HostState) error { return errors.New("host unavailable") }
	f.e.statePush(false)
	requireText(t, f.log.String(), "host run.state write failed")
	if s := readState(t, f); s.PushFailed != nil {
		t.Fatal("host failure blocked project state", s)
	}
}

func checkProjectStateRouting(t *testing.T, f *fixture) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "data", "run.state"))
	if err != nil {
		t.Fatal(err)
	}
	var local map[string]json.RawMessage
	if err := json.Unmarshal(data, &local); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"background", "switch_waits", "auth_paused", "binary_revision", "rebuild"} {
		if local[key] != nil {
			t.Fatalf("host key %s in project observations: %s", key, data)
		}
	}
	for _, key := range []string{"switch_held", "push_failed", "touch_waits"} {
		if local[key] == nil {
			t.Fatalf("project key %s missing: %s", key, data)
		}
	}
}

func TestProjectProviderKeys(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"", "project-a"} {
		t.Run(key, fixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			f.deps.ProjectKey = key
			f.e = New(f.deps)
			f.done()
			f.provider.mu.Lock()
			defer f.provider.mu.Unlock()
			for _, req := range f.provider.requests {
				prefix := ""
				if key != "" {
					prefix = key + "/"
				}
				if !strings.HasPrefix(req.CacheKey, prefix+"G-1/T-1/a1/") || !strings.HasPrefix(req.RunID, prefix) {
					t.Error("provider identity not namespaced", req.CacheKey, req.RunID)
				}
				if strings.TrimPrefix(req.RunID, prefix) == "" {
					t.Error("run identity missing")
				}
			}
		}))
	}
}

func TestProjectLeave(t *testing.T) {
	t.Parallel()
	t.Run("tick joins without deadline", fixtureBubble(func(t *testing.T) { checkProjectLeave(t, false) }))
	t.Run("Run joins before returning", fixtureBubble(func(t *testing.T) { checkProjectLeave(t, true) }))
}

func checkProjectLeave(t *testing.T, run bool) {
	f := newFixture(t, oneTask(), nil)
	entered, cancelled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	f.provider.set("T-1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		close(cancelled)
		<-release
		return codex.Response{}, ctx.Err()
	})
	var runDone chan error
	if run {
		runDone = make(chan error, 1)
		go func() { runDone <- f.e.Run(f.ctx) }()
	} else {
		f.tick()
	}
	awaitSignal(t, f.waitCtx, entered)
	left := make(chan error, 1)
	go func() { left <- f.e.Leave(f.ctx) }()
	awaitSignal(t, f.waitCtx, cancelled)
	if !run {
		// Direct Leave creates its join context before cancelling this worker.
		f.clock.advance(31 * time.Second)
	}
	close(release)
	if err := awaitSignal(t, f.waitCtx, left); err != nil {
		t.Fatal(err)
	}
	if runDone != nil {
		awaitSignal(t, f.waitCtx, runDone)
	}
	for _, run := range f.runs("T-1") {
		if run.Status == "running" {
			t.Fatal("left with an open run", run)
		}
	}
	before := len(f.runs("T-1"))
	f.tick()
	if len(f.runs("T-1")) != before {
		t.Fatal("left project admitted work")
	}
}

func testSharedConvergence(t *testing.T) { synctest.Test(t, bubbletestSharedConvergence) }

func bubbletestSharedConvergence(t *testing.T) {
	f := newFixture(t, controlTasks("T-1", "T-2"), nil)
	clearSelection(t, f)
	selectExecution(t, f, "goal", "start", "G-1")
	book := &slotBook{limit: 2}
	f.e.deps.Slots = book
	a, releaseA := holdVacant(f, "T-1")
	b, releaseB := holdVacant(f, "T-2")
	f.tick()
	ctxA, ctxB := awaitSignal(t, f.waitCtx, a), awaitSignal(t, f.waitCtx, b)
	book.limit = 1
	addExecutionGoal(t, f, "G-2", controlTasks("T-4"), nil)
	selectExecution(t, f, "goal", "start", "G-2")
	setSchedulingPriority(t, f, []string{"G-2"})
	high, releaseHigh := holdVacant(f, "T-4")
	f.tick()
	checkVacantWorker(t, f, "G-1", "T-1", ctxA)
	checkVacantWorker(t, f, "G-1", "T-2", ctxB)
	if used, taken, given := book.totals(); used != 2 || taken != 2 || given != 0 {
		t.Fatal("slots changed", used, taken, given)
	}
	j := f.e.active[taskKey{"G-1", "T-1"}]
	releaseA <- struct{}{}
	awaitAttempt(f, j)
	f.tick()
	checkVacantWorker(t, f, "G-1", "T-2", ctxB)
	if used, taken, given := book.totals(); used != 1 || taken != 2 || given != 1 || len(f.e.active) != 1 {
		t.Fatal("equal limit admitted work", used, taken, given)
	}
	j = f.e.active[taskKey{"G-1", "T-2"}]
	releaseB <- struct{}{}
	awaitAttempt(f, j)
	f.tick()
	highCtx := awaitSignal(t, f.waitCtx, high)
	checkVacantWorker(t, f, "G-2", "T-4", highCtx)
	if used, taken, given := book.totals(); used != 1 || taken != 3 || given != 2 {
		t.Fatal("wrong slot accounting", used, taken, given)
	}
	j = f.e.active[taskKey{"G-2", "T-4"}]
	releaseHigh <- struct{}{}
	awaitAttempt(f, j)
	f.tick()
	if used, taken, given := book.totals(); used != 0 || taken != 3 || given != 3 {
		t.Fatal("slot not returned", used, taken, given)
	}
}
