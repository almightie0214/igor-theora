package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type testClock struct {
	mu        sync.Mutex
	at        time.Time
	changed   chan struct{}
	waits     int
	deadlines map[*clockDeadline]bool
}
type clockDeadline struct {
	at     time.Time
	cancel context.CancelFunc
}

func newClock() *testClock {
	return &testClock{at: time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC), changed: make(chan struct{}), deadlines: make(map[*clockDeadline]bool)}
}
func (c *testClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.at }
func (c *testClock) WithTimeout(ctx context.Context, duration time.Duration) (context.Context, context.CancelFunc) {
	child, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	d := &clockDeadline{at: c.at.Add(duration), cancel: cancel}
	c.deadlines[d] = true
	c.mu.Unlock()
	return child, func() { cancel(); c.mu.Lock(); delete(c.deadlines, d); c.mu.Unlock() }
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
	c.waits++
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
	if f != nil {
		return f(ctx, req, n)
	}
	// Scripts retain deliberately missing or switched targets; defaults identify
	// the provider and model that actually answered, like the file provider.
	defer func() { result.Provider, result.Model = "codex", req.Model }()
	if req.Model == "maestro" {
		return response(toolCall("escalate", map[string]any{"reason": "Ask the operator", "to": "human"})), nil
	}
	if req.Model == "reviewer" {
		return passPacketReview(req), nil
	}
	return writeSubmit(id+".txt", "implemented\n"), nil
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
	return codex.Response{Status: "completed", Items: items, Usage: codex.Usage{Input: 5, Output: 3, CachedInput: 2}}
}
func writeSubmit(path, body string) codex.Response {
	return response(toolCall("write_file", map[string]any{"path": path, "content": body}), toolCall("submit", map[string]any{"summary": "Implement task", "tests_run": []string{"fixture gate"}}))
}

// Only fixture responses inspect packet text; production receives a typed count.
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
	finding := map[string]any{"severity": "blocking", "file": "t1.txt", "summary": "Check behavior", "reason": "Needs evidence"}
	for _, index := range indices {
		prior = append(prior, map[string]any{"finding": index, "resolved": false, "reason": "Still needs evidence"})
		finding["reraises"] = index
	}
	return response(toolCall("submit_review", map[string]any{"verdict": "changes_requested", "findings": []any{finding}, "summary": "Requires correction", "prior": prior}))
}

// pushGit observes publication while delegating all local Git operations.
type pushGit struct {
	Git
	engine               *Engine
	mu                   sync.Mutex
	calls                int
	remote, branch, head string
	locked               bool
	pushErr, upstreamErr error
	commitCalls          []commitPush
	commitErr            error
}

type commitPush struct {
	remote, commit, branch string
}

func (g *pushGit) PushCommit(ctx context.Context, remote, commit, branch string) error {
	g.mu.Lock()
	g.commitCalls = append(g.commitCalls, commitPush{remote, commit, branch})
	err := g.commitErr
	g.mu.Unlock()
	if err != nil {
		return err
	}
	return g.Git.PushCommit(ctx, remote, commit, branch)
}

func (g *pushGit) Upstream(ctx context.Context, branch string) (string, bool, error) {
	g.mu.Lock()
	err := g.upstreamErr
	g.mu.Unlock()
	if err != nil {
		return "", false, err
	}
	return g.Git.Upstream(ctx, branch)
}

func (g *pushGit) Push(ctx context.Context, remote, branch string) error {
	unlocked := g.engine.mergeMu.TryLock()
	if unlocked {
		g.engine.mergeMu.Unlock()
	}
	head, _, err := g.Git.BranchHead(ctx, branch)
	g.mu.Lock()
	g.calls++
	g.remote, g.branch, g.head, g.locked = remote, branch, head, !unlocked
	g.mu.Unlock()
	if err != nil {
		return err
	}
	if g.pushErr != nil {
		return g.pushErr
	}
	return g.Git.Push(ctx, remote, branch)
}

type fixture struct {
	t             *testing.T
	ctx           context.Context
	cancel        context.CancelFunc
	dir, base     string
	goalID        string
	fixtureRemote string
	db            *store.Store
	git           Git
	clock         *testClock
	provider      *testProvider
	log           *testLog
	deps          Deps
	e             *Engine
	woken         chan struct{}
}

func newFixture(t *testing.T, tasks []graph.Task, edges []graph.Edge) *fixture {
	return newIssueFixture(t, tasks, edges, 9)
}

func newIssueFixture(t *testing.T, tasks []graph.Task, edges []graph.Edge, issue int) *fixture {
	return newConfiguredFixture(t, tasks, edges, issue, false)
}

func newGitFixture(t *testing.T, tasks []graph.Task, edges []graph.Edge) *fixture {
	return newConfiguredFixture(t, tasks, edges, 9, true)
}

func newConfiguredFixture(t *testing.T, tasks []graph.Task, edges []graph.Edge, issue int, real bool) *fixture {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	f := &fixture{t: t, ctx: ctx, cancel: cancel, dir: dir, goalID: "g1", clock: newClock(), provider: &testProvider{scripts: map[string]script{}, counts: map[string]int{}}, log: &testLog{}}
	f.woken = make(chan struct{}, 1)
	if real {
		f.openGit()
	} else {
		files, err := fakeReadTree(fixtureTemplate)
		if err != nil {
			t.Fatal(err)
		}
		f.git, err = newFakeGit(dir, "main", files)
		if err != nil {
			t.Fatal(err)
		}
		f.base = f.head()
	}
	var err error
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
	})
	for i := range tasks {
		tasks[i].GoalID = "g1"
		tasks[i].Title = tasks[i].ID
		tasks[i].Spec = "Implement " + tasks[i].ID
		tasks[i].Status = graph.Pending
	}
	for i := range edges {
		edges[i].GoalID = "g1"
	}
	if err = f.db.AddGoal(ctx, graph.Goal{ID: "g1", Title: "Fixture", Spec: "Offline task lifecycle", Issue: issue}, tasks, edges); err != nil {
		t.Fatal(err)
	}
	roles := filepath.Join(dir, ".theora", "roles")
	for _, role := range []string{"implementer", "reviewer", "maestro"} {
		f.write(filepath.Join(".theora", "roles", role, "agent.md"), strings.Repeat("Follow the task contract. ", 180))
	}
	f.write(filepath.Join(".theora", "roles", "tools.md"), "Shared tool instructions.")
	for _, role := range []string{"implementer", "reviewer", "designer"} {
		f.write(filepath.Join(".theora", "roles", role, "tools.md"), role+" tool instructions.")
	}
	f.deps = Deps{Store: f.db, Git: f.git, Clock: f.clock, Provider: f.provider, ProjectPath: dir, Branch: "main", RoleContractsDir: roles, Roles: Roles{Implementer: Role{Provider: "codex", Model: "implementer", ContextTokens: 166667}, Reviewer: Role{Provider: "codex", Model: "reviewer", ContextTokens: 166667}, Maestro: Role{Provider: "codex", Model: "maestro", ContextTokens: 166667}}, Logger: slog.New(slog.NewJSONHandler(f.log, nil))}
	f.deps.AfterWake = func() {
		select {
		case f.woken <- struct{}{}:
		default:
		}
	}
	f.deps.Limits = fixtureLimits()
	f.e = New(f.deps)
	return f
}
func fixtureLimits() Limits {
	return Limits{MaxParallelTasks: 2, MaxAttempts: 3, MaxFixRounds: 2,
		MaxTotalTokens: 4000000, NoProgressWindow: 4,
		MaxRunDuration: 2 * time.Hour, RunTimeout: 15 * time.Minute,
		TickInterval:           5 * time.Second,
		ProviderBackoffInitial: time.Minute, ProviderBackoffMax: 30 * time.Minute}
}
func gateFile(commands ...[]string) string {
	data, _ := json.Marshal(map[string]any{"commands": commands})
	return string(data)
}
func (f *fixture) setGate(commands ...[]string) {
	if _, ok := f.git.(*fakeGit); ok {
		f.base = f.commit(map[string]string{"theora.gate.json": gateFile(commands...)})
		g := f.git.(*fakeGit)
		g.moveRemote("main", f.base)
		if _, err := g.Fetch(f.ctx, "fixture", "main"); err != nil {
			f.t.Fatal(err)
		}
		return
	}
	f.setGitGate(commands...)
}
func (f *fixture) setGitGate(commands ...[]string) {
	old := f.base
	local := f.gitCmd("rev-parse", "HEAD")
	f.write("theora.gate.json", gateFile(commands...))
	f.gitCmd("add", "theora.gate.json")
	f.gitCmd("commit", "-qm", "Define fixture gate")
	f.base = f.gitCmd("rev-parse", "HEAD")
	remote, ok, err := f.git.Upstream(f.ctx, "main")
	if err == nil && ok && remote == "fixture" && local == old && f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "refs/heads/main") == old {
		f.gitCmd("push", "fixture", "main")
	}
}
func oneTask() []graph.Task { return []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}} }
func (f *fixture) write(path, body string) {
	path = filepath.Join(f.dir, path)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		f.t.Fatal(err)
	}
}
func fixtureGitArgs(dir string, args ...string) []string {
	hooks := filepath.Join(dir, ".theora", "hooks")
	return append([]string{"-C", dir, "-c", "core.hooksPath=" + hooks, "-c", "commit.gpgsign=false"}, args...)
}

// gitResult routes local fixture commands through the engine's repository.
// Initialization runs before Open; network commands deliberately run outside
// the local lock, just as they do in gitops.
func (f *fixture) gitResult(ctx context.Context, args ...string) (string, error) {
	if _, ok := f.git.(*fakeGit); ok {
		f.t.Fatal("real git fixture required")
	}
	if f.git == nil || args[0] == "push" || args[0] == "fetch" || args[0] == "ls-remote" {
		cmd := exec.CommandContext(ctx, "git", fixtureGitArgs(f.dir, args...)...)
		data, err := cmd.CombinedOutput()
		return string(data), err
	}
	dir := f.dir
	for len(args) > 0 {
		if args[0] == "-C" && len(args) > 1 {
			dir, args = args[1], args[2:]
		} else if strings.HasPrefix(args[0], "--git-dir=") {
			dir, args = strings.TrimPrefix(args[0], "--git-dir="), args[1:]
		} else {
			break
		}
	}
	return f.git.Local(ctx, dir, args...)
}

// moveMain publishes a fixture's external commit and refreshes the cached head.
func (f *fixture) moveMain(next string, ignored ...string) {
	if g, ok := f.git.(*fakeGit); ok {
		if next == "HEAD" {
			next = f.head()
		}
		g.moveRemote("main", next)
		if _, err := g.Fetch(f.ctx, "fixture", "main"); err != nil {
			f.t.Fatal(err)
		}
		return
	}
	f.gitCmd("push", "fixture", next+":main")
	f.gitCmd("fetch", "fixture", "main")
}

func (f *fixture) gitCmd(args ...string) string {
	data, err := f.gitResult(context.Background(), args...)
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, data)
	}
	return strings.TrimSpace(data)
}

func repoFromGit(g Git) *gitops.Repo {
	if r, ok := g.(RepoGit); ok {
		return r.Repo
	}
	return g.(interface{ GitRepo() *gitops.Repo }).GitRepo()
}

func (g *pushGit) GitRepo() *gitops.Repo { return repoFromGit(g.Git) }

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

const waitWindow = 60 * time.Second

type errNoProgress struct {
	window, idle time.Duration
}

func (e errNoProgress) Error() string {
	return fmt.Sprintf("no progress for %s; last progress %s ago", e.window, e.idle)
}

type errWaitLimit struct {
	limit, idle time.Duration
}

func (e errWaitLimit) Error() string {
	return fmt.Sprintf("wait limit %s exceeded; last progress %s ago", e.limit, e.idle)
}

// progressStepper separates event-driven steps from the wait's idle/total bounds.
// value and ended describe the end of the last step, not the last poll.
type progressStepper struct {
	wake            <-chan struct{}
	started, follow bool
	value           int
	ended           time.Duration
}

func (s *progressStepper) run(progress func() int, step func(), start time.Time) {
	before := progress()
	signaled := false
	select {
	case <-s.wake:
		signaled = true
	default:
	}
	primary := s.wake == nil || !s.started || signaled || before != s.value || time.Since(start)-s.ended >= time.Second
	if !primary && !s.follow {
		return
	}
	step()
	s.value, s.ended = progress(), time.Since(start)
	// A follow-up cannot generate another follow-up without an independent signal.
	s.follow = primary && before != s.value
	s.started = true
}

func waitProgress(check func() bool, progress func() int, step func(), wake <-chan struct{}, window, limit time.Duration) error {
	// Timer timestamps and Since use the real clock without a direct time.Now call.
	start := <-time.After(0)
	last := time.Duration(0)
	value := progress()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	steps := progressStepper{wake: wake}
	for {
		steps.run(progress, step, start)
		if check() {
			return nil
		}
		next := progress()
		elapsed := time.Since(start)
		if next != value {
			value, last = next, elapsed
		}
		idle := elapsed - last
		if elapsed >= limit {
			return errWaitLimit{limit: limit, idle: idle}
		}
		if idle >= window {
			return errNoProgress{window: window, idle: idle}
		}
		<-tick.C
	}
}

func (f *fixture) progress() int {
	return len(f.log.String()) + f.provider.requestCount()
}

func untilMessage(err error, task graph.Task, logs string) string {
	return fmt.Sprintf("engine condition timed out (%v); tasks=%+v logs=%s", err, task, logs)
}

func (f *fixture) until(check func() bool) {
	if err := waitProgress(check, f.progress, f.tick, f.woken, waitWindow, 10*time.Minute); err != nil {
		f.t.Fatal(untilMessage(err, f.task("t1"), f.log.String()))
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
	check := func() bool {
		f.e.mu.Lock()
		defer f.e.mu.Unlock()
		pending := f.e.maestro != nil && len(f.e.maestro.done) == 0
		pending = pending || (f.e.goalReview != nil && len(f.e.goalReview.done) == 0)
		pending = pending || (f.e.curator != nil && len(f.e.curator.done) == 0)
		pending = pending || (f.e.cardSync != nil && len(f.e.cardSync.done) == 0)
		for _, j := range f.e.active {
			pending = pending || len(j.done) == 0
		}
		return !pending
	}
	if err := waitProgress(check, f.progress, func() {}, nil, waitWindow, 10*time.Minute); err != nil {
		f.t.Fatalf("attempts did not stop (%v); logs=%s", err, f.log.String())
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
func seedTaskMerge(f *fixture, task string) {
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: task, Attempt: 1, Round: 1, Stage: "merge", BaseCommit: f.base, CandidateCommit: f.base, MergedCommit: f.base, StartedAt: f.clock.Now()})
	if err != nil {
		f.t.Fatal(err)
	}
	data, err := json.Marshal(mergeResult{ExpectedOld: f.base, New: f.base})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", string(data), store.Usage{}, f.clock.Now()); err != nil {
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
func awaitSignal(t *testing.T, ch <-chan struct{}) {
	select {
	case <-ch:
	case <-time.After(waitWindow):
		t.Fatal("provider signal timeout")
	}
}
func childArgs(args ...string) []string {
	return append([]string{os.Args[0], "-test.run=TestHelperProcess", "--"}, args...)
}
func TestMain(m *testing.M) {
	if len(os.Args) > 3 && os.Args[1] == "-test.run=TestHelperProcess" && os.Args[2] == "--" {
		if err := runChild(os.Args[3:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	for _, arg := range os.Args {
		if arg == "--" {
			os.Exit(m.Run())
		}
	}
	if err := prepareFixtureTemplate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	if err := os.RemoveAll(fixtureTemplate); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	os.Exit(code)
}

var fixtureTemplate string

func prepareFixtureTemplate() error {
	dir, err := os.MkdirTemp("", "theora-fixture-")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, ".theora", "hooks"), 0700); err != nil {
		return err
	}
	git := func(args ...string) error {
		cmd := exec.Command("git", fixtureGitArgs(dir, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("git %v: %v\n%s", args, err, out)
		}
		return nil
	}
	if err := git("init", "-b", "main"); err != nil {
		return err
	}
	if err := git("config", "user.name", "Fixture"); err != nil {
		return err
	}
	if err := git("config", "user.email", "fixture@local"); err != nil {
		return err
	}
	write := func(name, body string) error {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(body), 0600)
	}
	if err := write(".gitignore", ".theora/\n"); err != nil {
		return err
	}
	if err := write("base.txt", "base\n"); err != nil {
		return err
	}
	if err := write("theora.gate.json", gateFile(childArgs("pass"))); err != nil {
		return err
	}
	if err := git("add", "."); err != nil {
		return err
	}
	if err := git("commit", "-qm", "Initial fixture"); err != nil {
		return err
	}
	fixtureTemplate = dir
	return nil
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0600)
	})
}

func TestFixtureGitArgsBlockConfiguredHooks(t *testing.T) {
	t.Parallel()
	hooks := t.TempDir()
	marker := filepath.Join(hooks, "ran")
	writeExitHook(t, hooks, "pre-commit", marker)
	writeExitHook(t, hooks, "commit-msg", marker)
	config := filepath.Join(t.TempDir(), "gitconfig")
	body := "[core]\n\thooksPath = " + filepath.ToSlash(hooks) + "\n"
	if err := os.WriteFile(config, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	env := gitConfigEnv("GIT_CONFIG_GLOBAL="+config, "GIT_CONFIG_NOSYSTEM=1")
	if err := runGit(env, fixtureGitArgs(dir, "init", "-b", "main")...); err != nil {
		t.Fatal(err)
	}
	if err := runGit(env, fixtureGitArgs(dir, "config", "user.name", "Fixture")...); err != nil {
		t.Fatal(err)
	}
	if err := runGit(env, fixtureGitArgs(dir, "config", "user.email", "fixture@local")...); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "base.txt"), []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runGit(env, fixtureGitArgs(dir, "add", "base.txt")...); err != nil {
		t.Fatal(err)
	}
	plain := []string{"-C", dir, "-c", "commit.gpgsign=false", "commit", "-qm", "without override"}
	if err := runGit(env, plain...); err == nil {
		t.Fatal("configured hook did not fail the commit")
	}
	if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := runGit(env, fixtureGitArgs(dir, "commit", "-qm", "Initial fixture")...); err != nil {
		t.Fatalf("fixture git args ran a configured hook: %v", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("configured hook ran")
	}
}

func writeExitHook(t *testing.T, dir, name, marker string) {
	body := "#!/bin/sh\necho ran > '" + filepath.ToSlash(marker) + "'\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
}

func gitConfigEnv(extra ...string) []string {
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(key) {
		case "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM":
			continue
		}
		env = append(env, entry)
	}
	return append(env, extra...)
}

func runGit(env []string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %v: %v\n%s", args, err, out)
	}
	return nil
}

func childContent(path, want string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if string(data) != want {
		return fmt.Errorf("gate expected corrected content, got %s", data)
	}
	return nil
}

func failMergedGate() error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	if filepath.Base(dir) == "integration" {
		return fmt.Errorf("scripted merged gate failure")
	}
	fmt.Println("gate passed")
	return nil
}

func runChild(args []string) error {
	switch args[0] {
	case "pass":
		fmt.Println("gate passed")
	case "content":
		return childContent(args[1], args[2])
	case "fail":
		return fmt.Errorf("scripted gate failure")
	case "fail-merged":
		return failMergedGate()
	case "fail-once":
		return runTransientGate(args[1])
	case "large":
		return runLargeGate(args[1])
	case "absent":
		if _, err := os.Stat(args[1]); !os.IsNotExist(err) {
			return fmt.Errorf("gate rejects merged file %s", args[1])
		}
	case "merged":
		return waitMergedGate(args[1], args[2])
	case "race":
		return moveBranchDuringGate(args[1], args[2])
	case "git-block":
		return blockGitFilter(args[1], args[2])
	case "tree":
		cmd := exec.Command(childArgs("heartbeat", args[1])[0], childArgs("heartbeat", args[1])[1:]...)
		return cmd.Run()
	case "heartbeat":
		return writeChildHeartbeats(args[1])
	default:
		return fmt.Errorf("unknown child command")
	}
	return nil
}

func runTransientGate(marker string) error {
	if _, err := os.Stat(marker); os.IsNotExist(err) {
		if err := os.WriteFile(marker, []byte("failed"), 0600); err != nil {
			return err
		}
		return fmt.Errorf("scripted transient gate failure")
	} else if err != nil {
		return err
	}
	fmt.Println("gate passed after transient failure")
	return nil
}

func waitMergedGate(marker, proceed string) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	if filepath.Base(dir) != "integration" {
		return nil
	}
	if err := os.WriteFile(marker, []byte("started"), 0600); err != nil {
		return err
	}
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(60 * time.Second)
	defer deadline.Stop()
	for {
		if _, err := os.Stat(proceed); err == nil {
			return nil
		}
		select {
		case <-ticker.C:
		case <-deadline.C:
			return fmt.Errorf("merged gate release timed out")
		}
	}
}

func writeChildHeartbeats(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(60 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-deadline.C:
			return nil
		case <-ticker.C:
			if _, err = file.WriteString("x"); err != nil {
				return err
			}
		}
	}
}
