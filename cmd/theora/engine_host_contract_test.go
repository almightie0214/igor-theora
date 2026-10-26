package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestEngineHost(t *testing.T) {
	t.Run("membership and shared provider", hostMembership)
	t.Run("shared lessons home", hostSharedLessonsHome)
	t.Run("activation", hostActivation)
	t.Run("isolated activation and store failures", hostAdmissionFailures)
	t.Run("settings versions", hostSettingsVersions)
	t.Run("project settings reentry", hostProjectSettings)
	t.Run("running host registration", hostRunningRegistry)
	t.Run("outside project entry", hostOutsideProject)
	t.Run("home process locks", hostWireLocks)
	t.Run("home endpoint and protocol", caseExecutionHomeBoundary)
	t.Run("registry wakes home", caseProjectRegistryHomeWake)
	t.Run("events exclusion", caseEventsEngineLock)
	t.Run("source startup correction", hostStartupFailure)
	t.Run("shutdown signal meaning", caseHostShutdown)
	t.Run("shutdown log", caseHostShutdownLog)
	t.Run("integration rules marker", hostRulesMarker)
	t.Run("forward chat lifetime", hostForwardLifetime)
	t.Run("forward admission", hostForwardAdmission)
}

type hostModel struct {
	logs      *hostLogBuffer
	provider  *fileProvider
	calls     chan codex.Request
	cancelled chan string
	exit      chan struct{}
}

func (p *hostModel) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	p.provider.accountRequest("codex", req)
	select {
	case p.calls <- req:
	case <-ctx.Done():
		return codex.Response{}, ctx.Err()
	}
	<-ctx.Done()
	p.cancelled <- req.RunID
	<-p.exit
	return codex.Response{}, ctx.Err()
}

func (p *hostModel) stop() {
	select {
	case <-p.exit:
	default:
		close(p.exit)
	}
}

func newHostFixture(t *testing.T) (*engineHost, *hostModel) {
	logs := &hostLogBuffer{}
	t.Cleanup(func() { logs.output(t.Failed(), t.Log) })
	testHome(t)
	h, err := newEngineHost(logs.logger())
	designOK(t, err)
	h.revision = func() string { return "" }
	h.checkUI = func(context.Context) error { return nil }
	model := &hostModel{logs: logs, provider: h.provider, calls: make(chan codex.Request, 10), cancelled: make(chan string, 10), exit: make(chan struct{})}
	h.build = func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
		if strings.Contains(filepath.Base(cfg.Project.Path), "not-repo") {
			return engine.Deps{}, nil, errors.New("not a repository")
		}
		s, err := store.Open(filepath.Join(cfg.Project.Path, ".theora", "data", "core.sqlite3"))
		if err != nil {
			return engine.Deps{}, nil, err
		}
		role := engine.Role{Provider: "codex", Model: "fixture", ContextTokens: 200000}
		deps := engine.Deps{Store: s, Git: hostGit{chatWriteGit: chatWriteGit{dir: cfg.Project.Path}}, Provider: model, Clock: chatWriteClock{at: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}, Logger: logger,
			ProjectPath: cfg.Project.Path, Branch: cfg.Project.Branch, RoleContractsDir: cfg.Project.RoleContracts, HarnessContract: cfg.Project.HarnessContract,
			Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role}, Revision: h.revision}
		return deps, s.Close, nil
	}
	t.Cleanup(func() {
		model.stop()
		for key, p := range h.projects {
			h.leave(key, p)
		}
		for key, p := range h.projects {
			<-p.left
			delete(h.projects, key)
		}
		designOK(t, h.quota.Close())
	})
	return h, model
}

type hostGit struct {
	chatWriteGit
	trees   map[string][]string
	headErr error
}

func (g hostGit) Bind(context.Context, string) (engine.Git, error) { return g, nil }
func (g hostGit) Confirmed(context.Context, string, string) bool   { return false }
func (g hostGit) AddWorktree(_ context.Context, path, _, _ string) error {
	return os.MkdirAll(path, 0700)
}
func (g hostGit) BaseTreeFiles(_ context.Context, head string) ([]string, error) {
	return g.trees[head], nil
}
func (g hostGit) IntegrationHead(context.Context) (string, error) {
	return "integration", g.headErr
}
func (g hostGit) Salvage(context.Context, string, string, string) (int, error) { return 0, nil }
func (g hostGit) PendingMerge(context.Context, string) bool                    { return false }
func (g hostGit) Dirty(context.Context, string) (bool, error)                  { return false, nil }
func (g hostGit) CommitExists(context.Context, string) (bool, error)           { return false, nil }
func (g hostGit) Head(context.Context) (string, error)                         { return "base", nil }
func (g hostGit) FileAt(context.Context, string, string) ([]byte, error) {
	return nil, gitops.ErrFileNotFound
}

func hostRulesMarker(t *testing.T) {
	readErr := errors.New("integration head unreadable")
	for _, tc := range []struct {
		name, markerHead string
		err              error
		want             bool
	}{
		{name: "integration only", markerHead: "integration", want: true},
		{name: "local only", markerHead: "base"},
		{name: "head error", err: readErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps := engine.Deps{Git: hostGit{trees: map[string][]string{tc.markerHead: {"docs/core/REVIEW-PROTOCOL.md"}}, headErr: tc.err}}
			err := attachLineBudget(contractContext(t), &deps)
			if !errors.Is(err, tc.err) {
				t.Fatal("head error hidden", err)
			}
			if deps.TheoraRules != tc.want || (deps.MeasureLines != nil) != tc.want || (deps.ReadLineBudget != nil) != tc.want {
				t.Fatal("rules marker did not follow integration tree", deps.TheoraRules)
			}
		})
	}
}

func hostEntry(t *testing.T, name string) projectEntry {
	path := filepath.Join(t.TempDir(), name)
	designOK(t, os.MkdirAll(path, 0700))
	cfg := config.Default(path, config.DefaultRoles(path))
	designOK(t, config.SaveProject(projectConfigPath(path), cfg.Project))
	designOK(t, projectDatabase(path))
	return projectEntry{Name: name, Path: path}
}

func hostRegistry(t *testing.T, entries ...projectEntry) {
	designOK(t, projectRegistryUpdate(func(r *projectRegistry) error { r.Projects = entries; return nil }))
}

func hostCall(t *testing.T, calls <-chan codex.Request) codex.Request {
	select {
	case req := <-calls:
		return req
	case <-contractContext(t).Done():
		t.Fatal("provider did not start")
		return codex.Request{}
	}
}

func hostSharedLessonsHome(t *testing.T) {
	h, _ := newHostFixture(t)
	a, b := hostEntry(t, "one"), hostEntry(t, "two")
	hostRegistry(t, a, b)
	designOK(t, h.refresh(contractContext(t)))
	first, second := h.projects[strings.ToLower(a.Path)].deps, h.projects[strings.ToLower(b.Path)].deps
	if first.SharedLessonsDir != filepath.Join(h.home, "lessons") || second.SharedLessonsDir != first.SharedLessonsDir || first.ProjectKey == "" || second.ProjectKey == "" || first.ProjectKey == second.ProjectKey {
		t.Fatal("shared lessons require host home and distinct project keys", first.SharedLessonsDir, second.SharedLessonsDir, first.ProjectKey, second.ProjectKey)
	}
}

func hostMembership(t *testing.T) {
	h, model := newHostFixture(t)
	ctx := contractContext(t)
	a, b, bad := hostEntry(t, "one"), hostEntry(t, "two"), hostEntry(t, "not-repo")
	for _, entry := range []projectEntry{a, b} {
		s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
		designOK(t, err)
		_, _, err = s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "work", Model: `{"provider":"codex","model":"fixture","context_tokens":200000}`}, time.Now())
		designOK(t, err)
		designOK(t, s.Close())
	}
	alias := a
	alias.Name = "same directory"
	alias.Path += string(filepath.Separator) + "."
	hostRegistry(t, a, b, bad, alias)
	designOK(t, h.refresh(ctx))
	first, second := hostCall(t, model.calls), hostCall(t, model.calls)
	if first.CacheKey == second.CacheKey || first.RunID == second.RunID || !strings.HasSuffix(first.CacheKey, "design-chat:1") || !strings.HasSuffix(second.CacheKey, "design-chat:1") {
		t.Fatal("project conversations collided", first.CacheKey, second.CacheKey, first.RunID, second.RunID)
	}
	h.provider.mu.Lock()
	keys := len(h.provider.state.CacheKeys)
	h.provider.mu.Unlock()
	if keys != 2 || len(h.projects) != 2 {
		t.Fatal("duplicate engine or cache collision", len(h.projects), keys)
	}
	saved := readFileString(t, filepath.Join(h.home, "data", "accounts.state"))
	if !strings.Contains(saved, first.CacheKey) || !strings.Contains(saved, second.CacheKey) {
		t.Fatal("cache keys not durable", saved)
	}
	state := readHostState(t, h)
	if len(state) != 3 || state[2].Status != "unavailable" || !strings.Contains(state[2].Reason, "not a repository") {
		t.Fatal(state)
	}
	hostDetach(t, h, model, a, b, bad, first.CacheKey, second.CacheKey)
}

func hostDetach(t *testing.T, h *engineHost, model *hostModel, a, b, bad projectEntry, firstKey, secondKey string) {
	ctx := contractContext(t)
	p := h.projects[strings.ToLower(a.Path)]
	hostRegistry(t, b, bad)
	designOK(t, h.refresh(ctx))
	select {
	case <-model.cancelled:
	case <-ctx.Done():
		t.Fatal("removed worker not cancelled")
	}
	if rows := readHostState(t, h); rows[len(rows)-1].Status != "leaving" {
		t.Fatal("missing draining observation", rows)
	}
	if _, err := p.deps.Store.ExecutionControl(ctx); err != nil {
		t.Fatal("store closed before worker joined", err)
	}
	close(model.exit)
	select {
	case err := <-p.left:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("leave did not join")
	}
	delete(h.projects, strings.ToLower(a.Path))
	if _, err := p.deps.Store.ExecutionControl(ctx); err == nil {
		t.Fatal("store not closed after join")
	}
	s, err := store.Open(filepath.Join(a.Path, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer s.Close()
	_, turns, err := s.DesignChat(ctx, 1)
	designOK(t, err)
	runs, err := s.ScreenRuns(ctx, []int64{turns[0].RunID})
	designOK(t, err)
	if len(runs) != 1 || runs[0].Status != "interrupted" {
		t.Fatal("open run not interrupted", runs)
	}
	designOK(t, s.Close())
	// Active contract and generation survive re-registration, while the unfinished turn starts again.
	hostRegistry(t, a, b, bad)
	designOK(t, h.refresh(ctx))
	restarted := hostCall(t, model.calls)
	if restarted.CacheKey != firstKey && restarted.CacheKey != secondKey {
		t.Fatal("re-registration lost conversation namespace", restarted.CacheKey)
	}
}

func hostRunningRegistry(t *testing.T) {
	h, model := newHostFixture(t)
	parent := contractContext(t)
	ctx, cancel := context.WithCancel(parent)
	a, b := hostEntry(t, "one"), hostEntry(t, "two")
	for _, entry := range []projectEntry{a, b} {
		s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
		designOK(t, err)
		_, _, err = s.AddDesignTurn(parent, 0, store.DesignTurnInput{Text: "work", Model: `{"provider":"codex","model":"fixture","context_tokens":200000}`}, time.Now())
		designOK(t, err)
		designOK(t, s.Close())
	}
	hostRegistry(t, a)
	root := filepath.Dir(h.home)
	port, _, err := openExecutionPort(ctx, root, []string{"127.0.0.1:0"})
	designOK(t, err)
	remove, err := publishExecutionEndpoint(port)
	designOK(t, err)
	defer remove()
	done := make(chan error, 1)
	go func() { done <- serveHost(ctx, h, port) }()
	defer func() {
		model.stop()
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-parent.Done():
			t.Error("host did not join projects")
		}
	}()
	first := hostCall(t, model.calls)
	hostRegistry(t, a, b)
	second := hostCall(t, model.calls)
	if first.CacheKey == second.CacheKey {
		t.Fatal("wake did not add an independent project")
	}
	state, err := readRunState(filepath.Dir(h.home))
	designOK(t, err)
	var pid int
	designOK(t, json.Unmarshal(state["writer_pid"], &pid))
	if pid != os.Getpid() {
		t.Fatal("projects did not run in the host process", pid)
	}
	hostRegistry(t, b)
	select {
	case run := <-model.cancelled:
		if run != first.RunID {
			t.Fatal("wrong project cancelled", run)
		}
	case <-parent.Done():
		t.Fatal("registry removal did not reach the host")
	}
}

func readHostState(t *testing.T, h *engineHost) []hostProjectState {
	data, err := os.ReadFile(filepath.Join(h.home, "data", "run.state"))
	designOK(t, err)
	var state struct {
		Projects []hostProjectState `json:"projects"`
	}
	designOK(t, json.Unmarshal(data, &state))
	return state.Projects
}

func hostActivation(t *testing.T) {
	for _, tc := range []struct {
		name               string
		active, cold, done bool
		changed, start     bool
	}{
		{"first activation on automatic launch", false, false, false, true, false},
		{"manual cold start", true, true, false, true, false},
		{"automatic replacement", true, false, false, false, false},
		{"partial cold retry", true, true, true, false, false},
		{"completed cold launch retains start argument", false, false, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := newHostFixture(t)
			ctx := contractContext(t)
			entry := hostEntry(t, "project")
			s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
			designOK(t, err)
			defer s.Close()
			seedTask(t, s)
			if tc.active {
				_, err = activateParentExecution(ctx, entry.Path, s)
				designOK(t, err)
				control, err := s.ExecutionControl(ctx)
				designOK(t, err)
				_, err = s.SelectExecution(ctx, store.ExecutionRequest{Action: "start", Scope: "project", ExpectedGeneration: control.Generation})
				designOK(t, err)
			}
			h.startAll = tc.start
			if tc.cold {
				h.coldStart = 42
			}
			if tc.done {
				designOK(t, writeChildState(entry.Path, map[string]json.RawMessage{"cold_done": json.RawMessage("42")}))
			}
			before, err := s.ExecutionControl(ctx)
			designOK(t, err)
			designOK(t, h.activate(ctx, entry.Path, s))
			after, err := s.ExecutionControl(ctx)
			designOK(t, err)
			selected, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
			designOK(t, err)
			if after.Contract != 1 || (after.Generation != before.Generation) != tc.changed {
				t.Fatal(before, after)
			}
			if tc.changed && selected.Selected || !tc.changed && !selected.Selected {
				t.Fatal("execution selection changed incorrectly", selected)
			}
			if !tc.active {
				files, err := filepath.Glob(filepath.Join(entry.Path, ".theora", "backups", "execution-0-*.sqlite3"))
				designOK(t, err)
				if len(files) != 1 {
					t.Fatal("activation lacks backup", files)
				}
			}
		})
	}
}

func hostAdmissionFailures(t *testing.T) {
	h, _ := newHostFixture(t)
	ctx := contractContext(t)
	active, denied, broken := hostEntry(t, "active"), hostEntry(t, "denied"), hostEntry(t, "broken-store")
	s, err := store.Open(filepath.Join(active.Path, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	_, err = activateParentExecution(ctx, active.Path, s)
	designOK(t, err)
	designOK(t, s.Close())
	h.checkUI = func(context.Context) error { return errors.New("UI does not support execution control") }
	hostRegistry(t, active, denied, broken)
	designOK(t, os.Remove(filepath.Join(broken.Path, ".theora", "data", "core.sqlite3")))
	designOK(t, os.MkdirAll(filepath.Join(broken.Path, ".theora", "data", "core.sqlite3"), 0700))
	designOK(t, h.refresh(ctx))
	rows := readHostState(t, h)
	if len(h.projects) != 1 || len(rows) != 3 || rows[0].Status != "running" || rows[1].Status != "unavailable" || rows[2].Status != "unavailable" {
		t.Fatal("one admission failure affected other projects", rows)
	}
	s, err = store.Open(filepath.Join(denied.Path, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer s.Close()
	control, err := s.ExecutionControl(ctx)
	designOK(t, err)
	if control.Contract != 0 {
		t.Fatal("failed activation changed execution selection", control)
	}
	files, err := filepath.Glob(filepath.Join(denied.Path, ".theora", "backups", "execution-0-*.sqlite3"))
	designOK(t, err)
	if len(files) != 0 {
		t.Fatal("unsupported UI caused an activation backup", files)
	}
}

func hostSettingsVersions(t *testing.T) {
	h, _ := newHostFixture(t)
	ctx := contractContext(t)
	a, b := hostEntry(t, "one"), hostEntry(t, "two")
	hostRegistry(t, a, b)
	designOK(t, h.refresh(ctx))
	for _, tc := range []struct {
		data    string
		limit   int
		version uint64
	}{
		{`{"limits":{"max_parallel_tasks":3}}`, 3, 2},
		{`{"limits":{"max_parallel_tasks":3}}`, 3, 2},
		{`{"limits":{"max_parallel_tasks":0}}`, 3, 2},
		{`{"limits":{"max_parallel_tasks":4}}`, 4, 3},
	} {
		writeTestFile(t, filepath.Join(h.home, "config", "theora.json"), tc.data)
		designOK(t, h.refresh(ctx))
		for _, p := range h.projects {
			settings, version, err := p.deps.Reload(ctx)
			designOK(t, err)
			if version != tc.version || settings.Limits.MaxParallelTasks != tc.limit || p.deps.Slots.Available() != tc.limit {
				t.Fatal("consumers did not receive the same successful settings version", settings, version)
			}
		}
	}
	invalid := hostEntry(t, "invalid-config")
	writeTestFile(t, projectConfigPath(invalid.Path), `{"project":{"branch":""}}`)
	hostRegistry(t, a, b, invalid)
	designOK(t, h.refresh(ctx))
	if rows := readHostState(t, h); len(rows) != 3 || rows[2].Status != "unavailable" {
		t.Fatal(rows)
	}
}

func TestSharedSlots(t *testing.T) {
	t.Run("simultaneous admission", slotsConcurrent)
	t.Run("groups and return wake", slotsGroups)
	t.Run("priority across projects", slotsPriority)
	t.Run("reduced limit", slotsReducedLimit)
	t.Run("engine jobs and cross-project wake", slotsEngineJobs)
}

func hostSelectedTask(t *testing.T, entry projectEntry, goal string) {
	ctx := contractContext(t)
	s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer s.Close()
	control, err := s.ExecutionControl(ctx)
	designOK(t, err)
	if control.Contract == 0 {
		_, err = activateParentExecution(ctx, entry.Path, s)
		designOK(t, err)
	}
	g, tasks, edges, err := graph.ParseGoalSpec([]byte(fmt.Sprintf(`{"id":%q,"title":"goal","spec":"spec","tasks":[{"id":"t","title":"task","spec":"spec","touches":[%q]}]}`, goal, goal+".txt")))
	designOK(t, err)
	designOK(t, s.AddGoal(ctx, g, tasks, edges))
	control, err = s.ExecutionControl(ctx)
	designOK(t, err)
	_, err = s.SelectExecution(ctx, store.ExecutionRequest{Action: "start", Scope: "project", ExpectedGeneration: control.Generation})
	designOK(t, err)
}

func slotsEngineJobs(t *testing.T) {
	h, model := newHostFixture(t)
	parent := contractContext(t)
	ctx, cancel := context.WithCancel(parent)
	a, b := hostEntry(t, "one"), hostEntry(t, "two")
	hostSelectedTask(t, a, "g")
	hostSelectedTask(t, b, "g")
	hostRegistry(t, a, b)
	done := make(chan error, 1)
	go func() { done <- h.Run(ctx) }()
	defer func() {
		model.stop()
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		case <-parent.Done():
			t.Error("host did not stop")
		}
	}()
	first, second := hostCall(t, model.calls), hostCall(t, model.calls)
	if first.CacheKey == second.CacheKey {
		t.Fatal("two projects did not occupy independent jobs")
	}
	hostSelectedTask(t, b, "waiting")
	h.Wake()
	hostRegistry(t, b)
	h.Wake()
	select {
	case <-model.cancelled:
	case <-parent.Done():
		t.Fatal("leaving task not cancelled")
	}
	h.slots.mu.Lock()
	occupied := h.slots.total()
	h.slots.mu.Unlock()
	if occupied != 2 {
		t.Fatal("a waiting candidate exceeded the shared job limit", occupied)
	}
	close(model.exit)
	third := hostCall(t, model.calls)
	if !strings.Contains(third.CacheKey, "/waiting/t/a1/") {
		t.Fatal("slot return did not start the other project's waiting task", third.CacheKey)
	}
}

func slotsConcurrent(t *testing.T) {
	wake := make(chan struct{}, 10)
	s := &hostSlots{limit: 2, wake: func() { wake <- struct{}{} }}
	a, b := s.project("a"), s.project("b")
	start := make(chan struct{})
	results := make(chan bool, 3)
	for _, slots := range []engine.Slots{a, a, b} {
		go func() { <-start; results <- slots.Take(1) }()
	}
	close(start)
	taken := 0
	for range 3 {
		if <-results {
			taken++
		}
	}
	if taken != 2 {
		t.Fatal("simultaneous admission exceeded the shared limit", taken)
	}
	// Reset only by returning actual owners' slots.
	s.mu.Lock()
	owned := make(map[string]int)
	for key, n := range s.used {
		owned[key] = n
	}
	s.mu.Unlock()
	for key, n := range owned {
		s.project(key).Give(n)
	}
}

func slotsGroups(t *testing.T) {
	ctx := contractContext(t)
	wake := make(chan struct{}, 10)
	s := &hostSlots{limit: 2, wake: func() { wake <- struct{}{} }}
	a, b := s.project("a"), s.project("b")
	if !a.Take(1) || b.Take(2) || b.Available() != 1 {
		t.Fatal("comparison acquired a partial reservation")
	}
	if !b.Take(1) || a.Available() != 1 {
		t.Fatal("own occupancy excluded from project admission limit")
	}
	a.Give(1)
	select {
	case <-wake:
		if !b.Take(1) {
			t.Fatal("waiting project did not acquire returned slot")
		}
	case <-ctx.Done():
		t.Fatal("slot return did not wake projects")
	}
	b.Give(2)
}

func slotsReducedLimit(t *testing.T) {
	s := &hostSlots{limit: 2}
	a, b := s.project("a"), s.project("b")
	a.Take(1)
	b.Take(1)
	s.setLimit(1)
	if a.Take(1) || a.Available() != 0 {
		t.Fatal("lowered limit admitted another job")
	}
	a.Give(1)
	b.Give(1)
}

func startHostFixture(t *testing.T, h *engineHost, model *hostModel) {
	parent := contractContext(t)
	ctx, cancel := context.WithCancel(parent)
	done := make(chan error, 1)
	go func() { done <- h.Run(ctx) }()
	t.Cleanup(func() {
		model.stop()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
}

func slotsPriority(t *testing.T) {
	h, model := newHostFixture(t)
	ctx := contractContext(t)
	a, b := hostEntry(t, "one"), hostEntry(t, "two")
	hostSelectedTask(t, a, "low")
	hostSelectedTask(t, b, "g")
	hostRegistry(t, a, b)
	startHostFixture(t, h, model)
	first, second := hostCall(t, model.calls), hostCall(t, model.calls)
	low := first
	if strings.Contains(second.CacheKey, "/low/") {
		low = second
	}
	hostSelectedTask(t, a, "high")
	s, err := store.Open(filepath.Join(a.Path, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer s.Close()
	control, err := s.ExecutionControl(ctx)
	designOK(t, err)
	_, err = s.SetGoalPriority(ctx, []string{"high"}, control.Generation)
	designOK(t, err)
	h.Wake()
	select {
	case run := <-model.cancelled:
		if run != low.RunID {
			t.Fatal("another project's job yielded", run, low.RunID)
		}
	case <-ctx.Done():
		t.Fatal("lower priority implement did not yield")
	}
	close(model.exit)
	started := hostCall(t, model.calls)
	if !strings.Contains(started.CacheKey, "/high/t/") {
		t.Fatal("high priority task did not get the yielded slot", started.CacheKey)
	}
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "low", ID: "t"})
	designOK(t, err)
	if task.Status != graph.Paused {
		t.Fatal("yielded task did not retain a paused attempt", task)
	}
}

type hostSwitchFixture struct {
	mu        sync.Mutex
	safe      bool
	err       error
	cancelled bool
}

func (p *hostSwitchFixture) LockSwitch()                             { p.mu.Lock() }
func (p *hostSwitchFixture) UnlockSwitch()                           { p.mu.Unlock() }
func (p *hostSwitchFixture) CanSwitch(context.Context) (bool, error) { return p.safe, p.err }
func (p *hostSwitchFixture) CancelSwitch()                           { p.cancelled = true }

type hostSourceGit struct {
	hostGit
	present bool
}

func (g hostSourceGit) CommitExists(context.Context, string) (bool, error) { return g.present, nil }

func hostBuildSource(t *testing.T) {
	h, _ := newHostFixture(t)
	ctx := contractContext(t)
	h.revision = func() string { return "installed" }
	build := h.build
	h.build = func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
		deps, close, err := build(ctx, cfg, logger)
		deps.Git = hostSourceGit{hostGit: hostGit{chatWriteGit: chatWriteGit{dir: cfg.Project.Path}}, present: filepath.Base(cfg.Project.Path) != "other"}
		return deps, close, err
	}
	designOK(t, h.loadSettings(ctx))
	entries := []projectEntry{hostEntry(t, "other"), hostEntry(t, "first-source"), hostEntry(t, "second-source")}
	for _, entry := range entries {
		key := strings.ToLower(entry.Path)
		h.order = append(h.order, key)
		h.include(ctx, key, entry)
	}
	h.chooseSource(ctx)
	for i, key := range h.order {
		if h.projects[key].deps.Switch.BuildEnabled() != (i == 1) {
			t.Fatal("host did not select only the first registered source", i)
		}
	}
	for _, key := range h.order[1:] {
		p := h.projects[key]
		h.leave(key, p)
		designOK(t, <-p.left)
		delete(h.projects, key)
	}
	h.chooseSource(ctx)
	if h.projects[h.order[0]].deps.Switch.BuildEnabled() {
		t.Fatal("an unrelated main became a build source")
	}
}

type hostBuildGit struct {
	hostGit
	head *string
}

func (g hostBuildGit) CommitExists(context.Context, string) (bool, error) { return true, nil }
func (g hostBuildGit) RefHead(context.Context, string) (string, error)    { return *g.head, nil }
func (g hostBuildGit) BranchHead(context.Context, string) (string, bool, error) {
	return *g.head, true, nil
}
func (g hostBuildGit) BuildChanged(context.Context, string, string) (bool, error) { return true, nil }

type hostBuildCalls struct {
	mu        sync.Mutex
	wakes     map[string]int
	started   chan string
	ticks     chan string
	cancelled chan struct{}
	release   chan struct{}
	finish    bool
}

func newHostBuildFixture(t *testing.T) (*engineHost, *hostBuildCalls) {
	h, _ := newHostFixture(t)
	h.binary = filepath.Join(t.TempDir(), "theora.exe")
	h.revision = func() string { return strings.Repeat("a", 40) }
	calls := &hostBuildCalls{wakes: make(map[string]int), started: make(chan string, 8), ticks: make(chan string, 32), cancelled: make(chan struct{}, 1), release: make(chan struct{})}
	t.Cleanup(func() {
		select {
		case <-calls.release:
		default:
			close(calls.release)
		}
	})
	build := h.build
	h.build = func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
		deps, close, err := build(ctx, cfg, logger)
		name := filepath.Base(cfg.Project.Path)
		head := strings.Repeat("b", 40)
		deps.Git = hostBuildGit{hostGit: hostGit{chatWriteGit: chatWriteGit{dir: cfg.Project.Path}}, head: &head}
		deps.AfterTick = func() { calls.ticks <- name }
		deps.AfterWake = func() { calls.mu.Lock(); calls.wakes[name]++; calls.mu.Unlock() }
		deps.BuildCommand = func(ctx context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
			if argv[0] != "go" {
				return gate.CommandResult{Stdout: []byte(strings.Repeat("b", 40))}, nil
			}
			if err := os.WriteFile(h.binary+".build", []byte(name), 0600); err != nil {
				return gate.CommandResult{}, err
			}
			calls.started <- name
			if calls.finish {
				return gate.CommandResult{}, nil
			}
			<-ctx.Done()
			if name == "b" {
				calls.cancelled <- struct{}{}
				<-calls.release
			}
			return gate.CommandResult{}, ctx.Err()
		}
		return deps, close, err
	}
	return h, calls
}

func hostBuildSignal(t *testing.T, ch <-chan string) string {
	select {
	case value := <-ch:
		return value
	case <-contractContext(t).Done():
		t.Fatal("build signal missing")
		return ""
	}
}

func hostPendingCandidate(t *testing.T) {
	h, calls := newHostBuildFixture(t)
	calls.finish = true
	ctx := contractContext(t)
	a, b := hostEntry(t, "a"), hostEntry(t, "b")
	writeTestFile(t, projectConfigPath(a.Path), `{"project":{"branch":""}}`)
	hostRegistry(t, a, b)
	designOK(t, h.refresh(ctx))
	if got := hostBuildSignal(t, calls.started); got != "b" {
		t.Fatal(got)
	}
	for !h.replace.project("").Pending() {
		hostBuildSignal(t, calls.ticks)
	}
	deadline := h.replace.deadline()
	old := h.projects[strings.ToLower(b.Path)]
	designOK(t, config.SaveProject(projectConfigPath(a.Path), config.Default(a.Path, config.DefaultRoles(a.Path)).Project))
	hostRegistry(t, a)
	designOK(t, h.refresh(ctx))
	select {
	case err := <-old.left:
		old.left <- err
		designOK(t, err)
	case <-ctx.Done():
		t.Fatal("source did not leave")
	}
	// Move the old source's head after Leave, before its completion is collected.
	*old.deps.Git.(hostBuildGit).head = strings.Repeat("c", 40)
	ready, err := h.replace.decide(ctx, h.switchProjects())
	designOK(t, err)
	if !ready {
		t.Fatal("stopped source restarted a builder during switch checks")
	}
	h.collect()
	designOK(t, h.update(ctx, false))
	if data := readFileString(t, h.binary+".new"); data != "b" {
		t.Fatal("source handoff erased the accepted candidate", data)
	}
	if !h.replace.deadline().Equal(deadline) {
		t.Fatal("source departure changed the switch deadline")
	}
}

func hostSourceHandoff(t *testing.T) {
	for _, earlier := range []bool{true, false} {
		name := "source leaves"
		if earlier {
			name = "earlier source becomes available"
		}
		t.Run(name, func(t *testing.T) { checkHostSourceHandoff(t, earlier) })
	}
}

func checkHostSourceHandoff(t *testing.T, earlier bool) {
	h, calls := newHostBuildFixture(t)
	ctx := contractContext(t)
	a, b, c := hostEntry(t, "a"), hostEntry(t, "b"), hostEntry(t, "c")
	if earlier {
		writeTestFile(t, projectConfigPath(a.Path), `{"project":{"branch":""}}`)
		hostRegistry(t, a, b, c)
	} else {
		hostRegistry(t, b, c)
	}
	designOK(t, h.refresh(ctx))
	if got := hostBuildSignal(t, calls.started); got != "b" {
		t.Fatal("wrong initial source", got)
	}
	for hostBuildSignal(t, calls.ticks) != "c" {
	}
	old := h.projects[strings.ToLower(b.Path)]
	next := c
	if earlier {
		next = a
		designOK(t, config.SaveProject(projectConfigPath(a.Path), config.Default(a.Path, config.DefaultRoles(a.Path)).Project))
	} else {
		hostRegistry(t, c)
	}
	designOK(t, h.refresh(ctx))
	select {
	case <-calls.cancelled:
	case got := <-calls.started:
		t.Fatal("new builder started before the old builder was joined", got)
	case <-ctx.Done():
		t.Fatal("old builder was not cancelled for handoff")
	}
	if data := readFileString(t, h.binary+".build"); data != "b" {
		t.Fatal("new source deleted an active build", data)
	}
	designOK(t, h.update(ctx, false))
	calls.mu.Lock()
	before := calls.wakes[next.Name]
	calls.mu.Unlock()
	close(calls.release)
	select {
	case err := <-old.left:
		old.left <- err
		designOK(t, err)
	case <-ctx.Done():
		t.Fatal("old source did not join")
	}
	h.collect()
	designOK(t, h.update(ctx, false))
	calls.mu.Lock()
	after := calls.wakes[next.Name]
	calls.mu.Unlock()
	if after <= before {
		t.Fatal("notice handoff did not wake the existing next source", next.Name)
	}
	if got := hostBuildSignal(t, calls.started); got != next.Name {
		t.Fatal("handoff chose the wrong builder", got)
	}
}

func hostPendingAdmission(t *testing.T) {
	h, model := newHostFixture(t)
	ctx := contractContext(t)
	designOK(t, h.loadSettings(ctx))
	for _, entry := range []projectEntry{hostEntry(t, "one"), hostEntry(t, "two")} {
		hostSelectedTask(t, entry, "g")
		key := strings.ToLower(entry.Path)
		h.order = append(h.order, key)
		h.include(ctx, key, entry)
	}
	h.replace.setSource("source")
	h.replace.project("source").Ready("next")
	for _, key := range h.order {
		p := h.projects[key]
		designOK(t, p.engine.Tick(ctx))
		task, err := p.deps.Store.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
		designOK(t, err)
		if task.Attempt != 0 || task.Status == graph.Running {
			t.Fatal("pending switch admitted an attempt", task)
		}
	}
	h.replace.mu.Lock()
	h.replace.pending = false
	h.replace.mu.Unlock()
	for _, key := range h.order {
		designOK(t, h.projects[key].engine.Tick(ctx))
	}
	hostCall(t, model.calls)
	hostCall(t, model.calls)
}
