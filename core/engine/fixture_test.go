package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"modernc.org/sqlite"
)

func repoRoot() string {
	return filepath.Join("..", "..")
}

func newClock() *testClock {
	return &testClock{at: time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC), changed: make(chan struct{}), deadlines: make(map[*clockDeadline]bool)}
}

func (c *testClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.at }

func (c *testClock) WithTimeout(ctx context.Context, duration time.Duration) (context.Context, context.CancelFunc) {
	child, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	d := &clockDeadline{at: c.at.Add(duration), cancel: cancel}
	d.end = d.at
	// Cancellation flows from parent to child, so an earlier parent deadline also ends this one.
	if parent, ok := ctx.Value(c).(*clockDeadline); ok && parent.end.Before(d.end) {
		d.end = parent.end
	}
	c.deadlines[d] = true
	c.mu.Unlock()
	return context.WithValue(child, c, d), func() { cancel(); c.mu.Lock(); delete(c.deadlines, d); c.mu.Unlock() }
}

// remaining reports when the nearest fixture deadline on ctx ends; the context value keeps virtual deadlines out of context.Deadline.
func (c *testClock) remaining(ctx context.Context) (time.Duration, bool) {
	d, ok := ctx.Value(c).(*clockDeadline)
	if !ok {
		return 0, false
	}
	return d.end.Sub(c.Now()), true
}

// An in-flight request with no time limit reports no fixture deadline; scripts call this instead of advancing the clock.
func requireNoDeadline(t *testing.T, c *testClock, ctx context.Context, what string) {
	t.Helper()
	if d, ok := c.remaining(ctx); ok {
		t.Errorf("%s carries a fixture deadline of %v", what, d)
	}
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
	close(c.changed)
	c.changed = make(chan struct{})
	for d := range c.deadlines {
		if !c.at.Before(d.at) {
			d.cancel()
			delete(c.deadlines, d)
		}
	}
}

func (c *testClock) Wait(ctx context.Context, d time.Duration) error {
	c.mu.Lock()
	end := c.at.Add(d)
	c.mu.Unlock()
	for {
		c.mu.Lock()
		now, changed := c.at, c.changed
		c.mu.Unlock()
		if !now.Before(end) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

type testLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *testLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *testLog) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.buf.String() }

type script func(context.Context, codex.Request, int) (codex.Response, error)

type testProvider struct {
	mu       sync.Mutex
	scripts  map[string]script
	counts   map[string]int
	requests []codex.Request
	activity func(string)
}

func (p *testProvider) Complete(ctx context.Context, req codex.Request) (result codex.Response, err error) {
	id := packetValue(req.Items[0].Text, "ID: ")
	key := id + "/" + req.Model
	p.mu.Lock()
	n := p.counts[key]
	p.counts[key]++
	req.Items = append([]codex.Item(nil), req.Items...)
	p.requests = append(p.requests, req)
	f := p.scripts[key]
	p.mu.Unlock()
	if p.activity != nil {
		p.activity("provider " + key)
	}
	if f != nil {
		done := make(chan error)
		// 스크립트의 Goexit가 worker의 완료 통지를 없애지 않게 격리한다.
		go func() {
			scriptErr := fmt.Errorf("script ended without result")
			defer func() { done <- scriptErr }()
			result, scriptErr = f(ctx, req, n)
		}()
		err = <-done
		return result, err
	}

	defer func() { result.Provider, result.Model = "codex", req.Model }()
	if req.Model == "reviewer" {
		return passPacketReview(req), nil
	}
	return writeSubmit(defaultTaskFile(id), "implemented\n"), nil
}

func defaultTaskFile(id string) string {
	return strings.ToLower(strings.ReplaceAll(id, "-", "")) + ".txt"
}

func (p *testProvider) set(key string, f script) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.scripts[key] = f
}

func (p *testProvider) count(key string) int { p.mu.Lock(); defer p.mu.Unlock(); return p.counts[key] }

func (p *testProvider) requestCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.requests)
}

func packetValue(s, prefix string) string {
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimPrefix(line, prefix)
		}
	}
	return ""
}

func toolCall(name string, args any) codex.Item {
	data, _ := json.Marshal(args)
	return codex.Item{Kind: "function_call", CallID: name, Name: name, Arguments: string(data)}
}

func response(items ...codex.Item) codex.Response {
	return codex.Response{Status: "completed", Items: items, Usage: codex.Usage{Input: 5, Output: 3, CachedInput: 2, Known: codex.UsageKnown{Input: true, Output: true, CachedInput: true}}}
}

func writeSubmit(path, body string) codex.Response {
	return response(toolCall("write_file", map[string]any{"path": path, "content": body}), toolCall("submit", map[string]any{"summary": "Implement task", "tests_run": []string{}}))
}

func passPacketReview(req codex.Request) codex.Response {
	_, section, _ := strings.Cut(req.Items[0].Text, "\n# Prior findings\n")
	var indices []int
	for _, line := range strings.Split(section, "\n") {
		if strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "Dispositions:") {
			break
		}
		prefix, _, ok := strings.Cut(line, ". ")
		if ok {
			var index int
			if _, err := fmt.Sscanf(prefix, "%d", &index); err == nil {
				indices = append(indices, index)
			}
		}
	}
	return passReview(indices...)
}

func passReview(indices ...int) codex.Response {
	prior := []map[string]any{}
	for _, index := range indices {
		prior = append(prior, map[string]any{"finding": index, "resolved": true, "reason": "Verified diff"})
	}
	return response(toolCall("submit_review", map[string]any{"verdict": "pass", "findings": []any{}, "summary": "Verified diff", "prior": prior}))
}

func rejectReview(indices ...int) codex.Response {
	prior := []map[string]any{}
	finding := map[string]any{"severity": "blocking", "rule": "DESIGN §14 requires evidence", "file": "t1.txt", "summary": "Check behavior", "reason": "Needs evidence", "trigger": "Run the requested behavior without evidence"}
	for _, index := range indices {
		prior = append(prior, map[string]any{"finding": index, "resolved": false, "reason": "Still needs evidence"})
		finding["reraises"] = index
	}
	return response(toolCall("submit_review", map[string]any{"verdict": "changes_requested", "findings": []any{finding}, "summary": "Requires correction", "prior": prior}))
}

type fixture struct {
	t          *testing.T
	ctx        context.Context
	waitCtx    context.Context
	cancel     context.CancelFunc
	dir, base  string
	goalID     string
	db         *store.Store
	git        Git
	clock      *testClock
	provider   *testProvider
	log        *testLog
	deps       Deps
	e          *Engine
	woken      chan struct{}
	network    *memoryNetwork
	readCounts map[string]*atomic.Int64

	activityMu sync.Mutex
	activities int
	recent     []string
}

func newFixture(t *testing.T, tasks []graph.Task, edges []graph.Edge, readTables ...string) *fixture {
	return newIssueFixture(t, tasks, edges, 9, readTables...)
}

func newIssueFixture(t *testing.T, tasks []graph.Task, edges []graph.Edge, issue int, readTables ...string) *fixture {
	dir := t.TempDir()
	waitCtx := testContext(t)
	ctx, cancel := context.WithCancel(waitCtx)
	f := &fixture{t: t, waitCtx: waitCtx, ctx: ctx, cancel: cancel, dir: dir, goalID: "G-1", clock: newClock(), provider: &testProvider{scripts: map[string]script{}, counts: map[string]int{}}, log: &testLog{}, woken: make(chan struct{}, 1)}
	var err error
	f.git, err = newFakeGit(dir, "main", fixtureFiles())
	if err != nil {
		t.Fatal(err)
	}
	f.provider.activity = f.recordActivity
	f.base = f.head()
	registerReadCounters(t, f, readTables)
	f.db, err = store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		f.cancel()
		if f.e != nil {
			f.waitJobs()
		}
		if err := f.db.Close(); err != nil {
			t.Error(err)
		}
		f.requireBubble()
	})
	if _, err = f.db.SetExecutionAutoStart(ctx, true, 0); err != nil {
		t.Fatal(err)
	}
	for i := range tasks {
		tasks[i].GoalID = "G-1"
		tasks[i].Title = tasks[i].ID
		tasks[i].Spec = "Implement " + tasks[i].ID
		tasks[i].Status = graph.Pending
	}
	for i := range edges {
		edges[i].GoalID = "G-1"
	}
	if err = f.db.AddGoal(ctx, graph.Goal{ID: "G-1", Title: "Fixture", Spec: "Offline task lifecycle", Issue: issue}, tasks, edges); err != nil {
		t.Fatal(err)
	}
	roles := filepath.Join(dir, ".theora", "roles")
	for _, role := range []string{"implementer", "reviewer"} {
		f.write(filepath.Join(".theora", "roles", role, "agent.md"), strings.Repeat("Follow the task contract. ", 180))
	}
	f.write(filepath.Join(".theora", "roles", "tools.md"), "Shared tool instructions.")
	for _, role := range []string{"implementer", "reviewer", "designer"} {
		f.write(filepath.Join(".theora", "roles", role, "tools.md"), role+" tool instructions.")
	}
	f.write(filepath.Join(".theora", "roles", "AGENTS.md"), "Common harness instructions.")
	f.deps = Deps{Store: f.db, Git: f.git, Gate: scriptGate{}, Clock: f.clock, Provider: f.provider, ProjectPath: dir, Branch: "main", RoleContractsDir: roles, HarnessContract: filepath.Join(roles, "AGENTS.md"), Roles: Roles{Implementer: Role{Provider: "codex", Model: "implementer", ContextTokens: 166667}, Reviewer: Role{Provider: "codex", Model: "reviewer", ContextTokens: 166667}}, Logger: slog.New(slog.NewJSONHandler(f.log, nil))}
	f.network = newMemoryNetwork()
	f.deps.Listen, f.deps.DialContext = f.network.listen, f.network.dial
	f.deps.AfterWake = func() {
		f.recordActivity("wake")
		select {
		case f.woken <- struct{}{}:
		default:
		}
	}
	f.deps.Limits = fixtureLimits()
	f.deps.BuildCommand = func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
		return gate.CommandResult{}, fmt.Errorf("unexpected build execution")
	}
	f.deps.ApprovedCommand = func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
		return gate.CommandResult{}, fmt.Errorf("unexpected approved execution")
	}
	f.e = New(f.deps)
	return f
}

// 합류 뒤 Wait는 bubble 밖에서만 panic하므로, 새 fixture 테스트의 bubble 누락도 실패시킨다.
func (f *fixture) requireBubble() {
	defer func() {
		if recover() != nil {
			f.t.Error("engine fixture must run inside synctest.Test")
		}
	}()
	synctest.Wait()
}

func fixtureLimits() Limits {
	return Limits{MaxParallelTasks: 2, CompactionPercent: 50,
		NoProgressWindow: 4,
		RunTimeout:       15 * time.Minute, HumanWait: 20 * time.Minute,
		ProviderBackoffInitial: time.Minute, ProviderBackoffMax: 30 * time.Minute}
}

func gateFile(commands ...[]string) string {
	data, _ := json.Marshal(map[string]any{"commands": commands})
	return string(data)
}

func (f *fixture) setGate(commands ...[]string) {
	f.base = f.commit(map[string]string{"theora.gate.json": gateFile(commands...)})
	f.moveMain(f.base)
}

func oneTask() []graph.Task { return []graph.Task{{ID: "T-1", Touches: []string{"t1.txt"}}} }

func (f *fixture) write(path, body string) {
	path = filepath.Join(f.dir, path)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) moveMain(next string) {
	if next == "HEAD" {
		next = f.head()
	}
	f.git.(*fakeGit).moveRemote("main", next)
	if _, err := f.git.Fetch(f.ctx, "fixture", "main"); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) task(id string) graph.Task {
	task, err := f.db.Task(context.Background(), graph.TaskRef{GoalID: f.goalID, ID: id})
	if err != nil {
		f.t.Fatal(err)
	}
	return task
}

func (f *fixture) runs(id string) []store.Run {
	runs, err := f.db.Runs(context.Background(), graph.TaskRef{GoalID: f.goalID, ID: id}, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	return runs
}

func (f *fixture) tick() {
	if err := f.e.Tick(f.ctx); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) until(check func() bool) {
	for {
		f.tick()
		if check() {
			return
		}
		select {
		case <-f.woken:
		case <-f.ctx.Done():
			f.t.Fatalf("engine event wait: %v; %s; log tail=%s", f.ctx.Err(), f.runSummary(), f.logTail())
		}
	}
}

func (f *fixture) done() {
	f.until(func() bool {
		tasks, err := f.db.Tasks(f.ctx, f.goalID)
		if err != nil {
			f.t.Fatal(err)
		}
		return graph.GoalStatus(tasks) == "done"
	})
}

func (f *fixture) waitJobs() {
	for _, j := range f.e.active {
		select {
		case out := <-j.done:
			j.done <- out
		case <-f.waitCtx.Done():
			f.t.Fatalf("attempt join: %s", f.log.String())
		}
	}
	jobs := f.e.backgroundWorkers()
	if err := waitBackground(f.waitCtx, jobs...); err != nil {
		f.t.Fatal(err)
	}
	if f.e.building != nil {
		awaitBuild(f, f.e.building)
	}
}

func (f *fixture) transition(id string, event graph.Event) {
	task := f.task(id)
	tr, err := graph.Next(task, event)
	if err != nil {
		f.t.Fatal(err)
	}
	if err = f.db.ApplyTransition(f.ctx, ref(task), tr, f.clock.Now()); err != nil {
		f.t.Fatal(err)
	}
}

func runsAt(runs []store.Run, stage string) []store.Run {
	var out []store.Run
	for _, run := range runs {
		if run.Stage == stage {
			out = append(out, run)
		}
	}
	return out
}

func requestText(req codex.Request) string {
	var b strings.Builder
	for _, item := range req.Items {
		b.WriteString(item.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

func requireText(t *testing.T, s string, parts ...string) {
	for _, part := range parts {
		if !strings.Contains(s, part) {
			t.Errorf("missing %q in %s", part, s)
		}
	}
}

func awaitSignal[T any](t *testing.T, ctx context.Context, ch <-chan T) T {
	select {
	case value := <-ch:
		return value
	case <-ctx.Done():
		t.Fatal("signal did not arrive before test deadline")
		var zero T
		return zero
	}
}

func gateArgs(args ...string) []string { return append([]string{"fixture"}, args...) }

type testClock struct {
	mu        sync.Mutex
	at        time.Time
	changed   chan struct{}
	deadlines map[*clockDeadline]bool
}

type clockDeadline struct {
	at     time.Time // The deadline this context asked for; advance ends the deadlines whose own time passed.
	end    time.Time // When the context actually ends: its own deadline or an earlier parent deadline.
	cancel context.CancelFunc
}

// Register before Store opens its connection; SQLite installs functions only on new connections.
func registerReadCounters(t *testing.T, f *fixture, tables []string) {
	t.Helper()
	f.readCounts = make(map[string]*atomic.Int64, len(tables))
	for _, table := range tables {
		counter := new(atomic.Int64)
		f.readCounts[table] = counter
		if err := sqlite.RegisterScalarFunction(readCounterName(f, table), 0, func(_ *sqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
			counter.Add(1)
			return int64(1), nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func readCounterName(f *fixture, table string) string {
	return fmt.Sprintf("engine_reads_%x", sha256.Sum256([]byte(f.dir+table)))
}

// Pass read tables to newFixture too, so registration precedes opening the Store.
// Read-only views count statements, not rows: the uncorrelated subquery is evaluated once.
func installReadCounters(t *testing.T, f *fixture, tables ...string) func() map[string]int64 {
	t.Helper()
	path := filepath.Join(f.dir, ".theora", "data", "core.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, table := range tables {
		if f.readCounts[table] == nil {
			t.Fatalf("pass %q to newFixture before installing read counters", table)
		}
		name := readCounterName(f, table)
		for _, query := range []string{
			"ALTER TABLE " + table + " RENAME TO x_" + table,
			"CREATE VIEW " + table + " AS SELECT * FROM x_" + table + " WHERE (SELECT " + name + "())=1",
		} {
			if _, err := db.ExecContext(f.ctx, query); err != nil {
				t.Fatal(err)
			}
		}
	}
	return func() map[string]int64 {
		out := make(map[string]int64, len(tables))
		for _, table := range tables {
			counter := f.readCounts[table]
			out[table] = counter.Swap(0)
		}
		return out
	}
}

func TestTestClockRemaining(t *testing.T) {
	t.Parallel()
	c := newClock()
	if _, ok := c.remaining(context.Background()); ok {
		t.Fatal("context without a fixture deadline reported one")
	}
	outer, cancelOuter := c.WithTimeout(context.Background(), 4*time.Hour)
	defer cancelOuter()
	middle, cancelMiddle := c.WithTimeout(outer, time.Hour)
	defer cancelMiddle()
	inner, cancelInner := c.WithTimeout(middle, 4*time.Hour)
	defer cancelInner()
	// 시간이 흘렀다면 생성 시 duration이 아니라 실효 마감까지 남은 시간을 돌려준다.
	c.advance(10 * time.Minute)
	for _, tc := range []struct {
		name string
		ctx  context.Context
		want time.Duration
	}{
		{"outer", outer, 4 * time.Hour},
		{"middle", middle, time.Hour},
		{"inner", inner, time.Hour},
	} {
		want := tc.want - 10*time.Minute
		if got, ok := c.remaining(tc.ctx); !ok || got != want {
			t.Fatalf("%s remaining = %v, %t; want %v", tc.name, got, ok, want)
		}
	}
}
