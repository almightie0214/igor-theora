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
	t.Run("lazy prepare", hostLazyPrepare)
	t.Run("membership and shared provider", hostMembership)
	t.Run("shared lessons home", hostSharedLessonsHome)
	t.Run("cold start", hostColdStart)
	t.Run("isolated store failures", hostAdmissionFailures)
	t.Run("settings versions", hostSettingsVersions)
	t.Run("project settings reentry", hostProjectSettings)
	t.Run("hosting setup reentry", hostHostingSetup)
	t.Run("running host registration", hostRunningRegistry)
	t.Run("outside project entry", hostOutsideProject)
	t.Run("home process locks", hostWireLocks)
	t.Run("home endpoint and protocol", caseExecutionHomeBoundary)
	t.Run("registry wakes home", caseProjectRegistryHomeWake)
	t.Run("chat wake during switch check", hostChatWakeDuringSwitch)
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
	h.reader, _ = settingsFile(t)
	h.revision = func() string { return "" }
	h.prepareAll = true // Cases here are about prepared projects; hostLazyPrepare covers asking.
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
			Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: role}, Revision: h.revision}
		return deps, s.Close, nil
	}
	t.Cleanup(func() {
		model.stop()
		for key, p := range h.projects {
			h.leave(key, p)
		}
		for key, p := range h.projects {
			awaitSignal(t, p.left)
			delete(h.projects, key)
		}
		designOK(t, h.quota.Close())
	})
	return h, model
}

type hostGit struct {
	chatWriteGit
	files   map[string]map[string][]byte
	headErr error
	fileErr error
}

func (g hostGit) Bind(context.Context, string) (engine.Git, error) { return g, nil }
func (g hostGit) Confirmed(context.Context, string, string) bool   { return false }
func (g hostGit) AddWorktree(_ context.Context, path, _, base string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	return os.WriteFile(path+".head", []byte(base), 0600)
}
func (g hostGit) BranchExists(ctx context.Context, branch string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	parts := strings.Split(branch, "/")
	if len(parts) != 4 || parts[0] != "theora" {
		return false, nil
	}
	path := filepath.Join(g.dir, ".theora", "worktrees", strings.Join(parts[1:], "--"))
	_, err := os.Stat(path + ".head")
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}
func (g hostGit) TaskState(ctx context.Context, path, _ string) (gitops.TaskState, error) {
	if err := ctx.Err(); err != nil {
		return gitops.TaskState{}, err
	}
	data, err := os.ReadFile(path + ".head")
	if err != nil {
		return gitops.TaskState{}, err
	}
	return gitops.TaskState{Head: string(data)}, nil
}
func (g hostGit) BaseTreeFiles(context.Context, string) ([]string, error) { return nil, nil }
func (g hostGit) SubmitTree(context.Context, string, string) (string, []string, error) {
	return "base", nil, nil
}
func (g hostGit) IntegrationHead(context.Context) (string, error) {
	return "integration", g.headErr
}
func (g hostGit) Salvage(context.Context, string, string, string) (int, error) { return 0, nil }
func (g hostGit) PendingMerge(context.Context, string) bool                    { return false }
func (g hostGit) Dirty(context.Context, string) (bool, error)                  { return false, nil }
func (g hostGit) CommitExists(context.Context, string) (bool, error)           { return false, nil }
func (g hostGit) Head(context.Context) (string, error)                         { return "base", nil }
func (g hostGit) FileAt(_ context.Context, head, name string) ([]byte, error) {
	if g.fileErr != nil {
		return nil, g.fileErr
	}
	if data, ok := g.files[head][name]; ok {
		return data, nil
	}
	return nil, gitops.ErrFileNotFound
}

func hostRulesMarker(t *testing.T) {
	theoraMod := []byte("module github.com/almightie0214/igor-theora\n")
	integration := func(files map[string][]byte) map[string]map[string][]byte {
		return map[string]map[string][]byte{"integration": files}
	}
	headErr, fileErr := errors.New("integration head unreadable"), errors.New("go.mod unreadable")
	for _, tc := range []struct {
		name             string
		trees            map[string]map[string][]byte
		headErr, fileErr error
		want             bool
	}{
		{name: "integration Theora module", trees: integration(map[string][]byte{"go.mod": theoraMod}), want: true},
		{name: "other module", trees: integration(map[string][]byte{"go.mod": []byte("module example.org/other\n")})},
		{name: "no go.mod", trees: integration(map[string][]byte{"README.md": []byte("project")})},
		{name: "local Theora module", trees: map[string]map[string][]byte{"base": {"go.mod": theoraMod}}},
		{name: "head error", trees: integration(map[string][]byte{"go.mod": theoraMod}), headErr: headErr},
		{name: "go.mod read error", trees: integration(map[string][]byte{"go.mod": theoraMod}), fileErr: fileErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps := engine.Deps{Git: hostGit{files: tc.trees, headErr: tc.headErr, fileErr: tc.fileErr}}
			err := attachTheoraRules(contractContext(t), &deps)
			wantErr := tc.headErr
			if wantErr == nil {
				wantErr = tc.fileErr
			}
			if (err != nil) != (wantErr != nil) || !errors.Is(err, wantErr) {
				t.Fatal("read error hidden", err)
			}
			if deps.TheoraRules != tc.want {
				t.Fatal("rules marker did not follow the integration go.mod", deps.TheoraRules)
			}
		})
	}
}

func hostRegistry(t *testing.T, entries ...projectEntry) {
	designOK(t, projectRegistryUpdate(func(r *projectRegistry) error { r.Projects = entries; return nil }))
}

func hostCall(t *testing.T, calls <-chan codex.Request) codex.Request {
	t.Helper()
	select {
	case req := <-calls:
		return req
	case <-contractContext(t).Done():
		t.Fatal("provider did not start")
		return codex.Request{}
	}
}

// A registered project stays idle until something asks for it; then the host prepares it and keeps it.
func hostLazyPrepare(t *testing.T) {
	h, _ := newHostFixture(t)
	h.prepareAll = false
	a, b := hostEntry(t, "one"), hostEntry(t, "two")
	hostRegistry(t, a, b)
	ctx := contractContext(t)
	designOK(t, h.refresh(ctx))
	if len(h.projects) != 0 || h.states[strings.ToLower(a.Path)].Status != "idle" {
		t.Fatal("unasked project was prepared", len(h.projects), h.states[strings.ToLower(a.Path)].Status)
	}
	h.want(a.Path)
	designOK(t, h.refresh(ctx))
	designOK(t, h.refresh(ctx))
	if h.projects[strings.ToLower(a.Path)] == nil || h.projects[strings.ToLower(b.Path)] != nil || h.states[strings.ToLower(a.Path)].Status != "running" {
		t.Fatal("asked project not prepared alone", len(h.projects), h.states[strings.ToLower(a.Path)].Status)
	}
	// A replacement child carries over what its predecessor prepared; mid-switch it reads "leaving".
	designOK(t, writeChildState(filepath.Dir(h.home), map[string]json.RawMessage{"projects": json.RawMessage(fmt.Sprintf(`[{"path":%q,"status":"leaving"}]`, a.Path))}))
	next, err := newEngineHost(discardLogger())
	designOK(t, err)
	defer next.quota.Close()
	if !next.wanted[strings.ToLower(a.Path)] {
		t.Fatal("replacement dropped a project its predecessor was leaving")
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
	runs, err := s.ScreenRuns(ctx, []int64{turns[0].RunID}, 1<<63-1)
	designOK(t, err)
	if len(runs) != 1 || runs[0].Status != "interrupted" {
		t.Fatal("open run not interrupted", runs)
	}
	designOK(t, s.Close())
	// Selection and generation survive re-registration, while the unfinished turn starts again.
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
		if err := awaitSignal(t, done); err != nil {
			t.Error(err)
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

func hostColdStart(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		cold, done, changed, start bool
	}{
		{"manual cold start", true, false, true, false},
		{"automatic replacement", false, false, false, false},
		{"partial cold retry", true, true, false, false},
		{"cold start with start flag", true, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := newHostFixture(t)
			ctx := contractContext(t)
			entry := hostEntry(t, "project")
			s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
			designOK(t, err)
			defer s.Close()
			seedTask(t, s)
			_, err = s.SelectExecution(ctx, store.ExecutionRequest{Action: "start", Scope: "project"})
			designOK(t, err)
			h.startAll = tc.start
			if tc.cold {
				h.coldStart = 42
			}
			if tc.done {
				designOK(t, writeChildState(entry.Path, map[string]json.RawMessage{"cold_done": json.RawMessage("42")}))
			}
			before, err := s.ExecutionControl(ctx)
			designOK(t, err)
			designOK(t, h.resetColdStart(ctx, entry.Path))
			after, err := s.ExecutionControl(ctx)
			designOK(t, err)
			selected, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
			designOK(t, err)
			if (after.Generation != before.Generation) != tc.changed {
				t.Fatal(before, after)
			}
			if selected.Selected != (!tc.changed || tc.start) {
				t.Fatal("execution selection changed incorrectly", selected)
			}

		})
	}
}

func hostAdmissionFailures(t *testing.T) {
	h, _ := newHostFixture(t)
	ctx := contractContext(t)
	active, denied, broken := hostEntry(t, "active"), hostEntry(t, "denied"), hostEntry(t, "broken-store")
	hostRegistry(t, active, denied, broken)
	designOK(t, os.Remove(filepath.Join(broken.Path, ".theora", "data", "core.sqlite3")))
	designOK(t, os.MkdirAll(filepath.Join(broken.Path, ".theora", "data", "core.sqlite3"), 0700))
	designOK(t, h.refresh(ctx))
	rows := readHostState(t, h)
	if len(h.projects) != 2 || len(rows) != 3 || rows[0].Status != "running" || rows[1].Status != "running" || rows[2].Status != "unavailable" {
		t.Fatal("one admission failure affected other projects", rows)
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

func hostSelectedTask(t *testing.T, entry projectEntry, goal string) {
	ctx := contractContext(t)
	s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer s.Close()
	g, tasks, edges, err := graph.ParseNewGoalSpec([]byte(fmt.Sprintf(`{"title":%q,"spec":"spec","tasks":[{"title":"task","spec":"spec","touches":[%q]}]}`, goal, goal+".txt")))
	designOK(t, err)
	_, _, err = s.RegisterGoal(ctx, g, tasks, edges)
	designOK(t, err)
	control, err := s.ExecutionControl(ctx)
	designOK(t, err)
	_, err = s.SelectExecution(ctx, store.ExecutionRequest{Action: "start", Scope: "project", ExpectedGeneration: control.Generation})
	designOK(t, err)
}

func startHostFixture(t *testing.T, h *engineHost, model *hostModel) {
	parent := contractContext(t)
	ctx, cancel := context.WithCancel(parent)
	done := make(chan error, 1)
	go func() { done <- h.Run(ctx) }()
	t.Cleanup(func() {
		model.stop()
		cancel()
		if err := awaitSignal(t, done); !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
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
		designOK(t, awaitSignal(t, p.left))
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
func (g hostBuildGit) RemoteHead(context.Context, string, string) (string, error) {
	return *g.head, nil
}
func (g hostBuildGit) BranchHead(context.Context, string) (string, bool, error) {
	return *g.head, true, nil
}
func (g hostBuildGit) BuildChanged(context.Context, string, string) (bool, error) { return true, nil }
func (g hostBuildGit) CommitsBetween(ctx context.Context, revision, head string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if revision == head {
		return nil, nil
	}
	return []string{head}, nil
}
func (g hostBuildGit) IsAncestor(_ context.Context, from, to string) (bool, error) {
	return from == to || to != strings.Repeat("a", 40), nil
}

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
		if err != nil {
			return deps, close, err
		}
		name := filepath.Base(cfg.Project.Path)
		head := strings.Repeat("b", 40)
		hostBuildGoal(t, ctx, deps.Store, head)
		deps.Git = hostBuildGit{hostGit: hostGit{chatWriteGit: chatWriteGit{dir: cfg.Project.Path}}, head: &head}
		deps.AfterTick = func() { calls.ticks <- name }
		deps.AfterWake = func() { calls.mu.Lock(); calls.wakes[name]++; calls.mu.Unlock() }
		deps.BuildCommand = func(ctx context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
			if argv[0] == "npm" {
				return gate.CommandResult{}, nil
			}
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

func hostBuildGoal(t *testing.T, ctx context.Context, s *store.Store, head string) {
	if _, err := s.Goal(ctx, "G-1"); err == nil {
		return
	}
	_, tasks, err := s.RegisterGoal(ctx, graph.Goal{Title: "built", Spec: "built"}, []graph.Task{{Title: "built", Spec: "built", Touches: []string{"core/"}, Status: graph.ReadyStatus}}, nil)
	designOK(t, err)
	task := tasks[0]
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: head}} {
		tr, err := graph.Next(task, event)
		designOK(t, err)
		designOK(t, s.ApplyTransition(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, tr, time.Time{}))
		task, err = s.Task(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID})
		designOK(t, err)
	}
}

func hostBuildSignal(t *testing.T, ch <-chan string) string {
	t.Helper()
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
	since := h.replace.since
	old := h.projects[strings.ToLower(b.Path)]
	writeTestProjectConfig(t, projectConfigPath(a.Path), config.Default(a.Path, config.DefaultRoles(a.Path)).Project)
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
	if !h.replace.since.Equal(since) {
		t.Fatal("source departure changed the switch start time")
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
		writeTestProjectConfig(t, projectConfigPath(a.Path), config.Default(a.Path, config.DefaultRoles(a.Path)).Project)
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
		task, err := p.deps.Store.Task(ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
		designOK(t, err)
		if task.Attempt != 1 || task.Status != graph.Running {
			t.Fatal("pending switch did not admit an attempt", task)
		}
	}
	hostCall(t, model.calls)
	hostCall(t, model.calls)
}
