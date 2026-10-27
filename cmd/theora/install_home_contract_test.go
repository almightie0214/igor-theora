package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type childMixedTickGit struct {
	engine.Git
	cancel  context.CancelFunc
	failure error
}

func (g childMixedTickGit) LatestDesignHash(context.Context, string, string) (string, error) {
	g.cancel()
	return "", errors.Join(context.Canceled, g.failure)
}

func caseChildMixedTickFailure(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure error
	}{
		{"actual failure", errors.New("design observation failed")},
		{"independent deadline", context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) { checkChildMixedTickFailure(t, tc.failure) })
	}
}

func checkChildMixedTickFailure(t *testing.T, failure error) {
	h, _ := newHostFixture(t)
	parent := contractContext(t)
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	build := h.build
	h.build = func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
		deps, close, err := build(ctx, cfg, logger)
		deps.Git = childMixedTickGit{Git: deps.Git, cancel: cancel, failure: failure}
		return deps, close, err
	}
	designOK(t, h.loadSettings(ctx))
	entry := hostEntry(t, "mixed-tick")
	key := strings.ToLower(entry.Path)
	h.order = []string{key}
	h.include(ctx, key, entry)
	p := h.projects[key]
	if p == nil {
		t.Fatal("project did not enter", h.failed)
	}
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"goal","spec":"spec","design":"# Design","tasks":[{"id":"t","title":"task","spec":"spec","touches":["t.txt"]}]}`))
	designOK(t, err)
	designOK(t, p.deps.Store.AddGoal(ctx, goal, tasks, edges))
	designOK(t, p.deps.Store.SetGoalDesignPublished(ctx, goal.ID, goal.Design, store.DesignHash(goal.Design)))
	control, err := p.deps.Store.ExecutionControl(ctx)
	designOK(t, err)
	_, err = p.deps.Store.SelectExecution(ctx, store.ExecutionRequest{Action: "start", Scope: "project", ExpectedGeneration: control.Generation})
	designOK(t, err)
	h.startProjects(ctx, false)
	select {
	case err = <-p.runDone:
		p.runDone <- err
	case <-parent.Done():
		t.Fatal("engine did not return its Tick failure")
	}
	if !errors.Is(err, failure) || errors.Is(err, context.Canceled) || ctx.Err() == nil {
		t.Fatal("Run lost the mixed Tick failure", err, ctx.Err())
	}
	err = h.shutdown(context.Canceled)
	if !errors.Is(err, failure) || errors.Is(err, context.Canceled) {
		t.Fatal("host Leave or shutdown lost the Tick failure", err)
	}
	code, childErr := runChild(ctx, entry.Path, err)
	if code != 1 || !errors.Is(childErr, failure) || errors.Is(childErr, context.Canceled) {
		t.Fatal("child accepted an actual Tick failure as normal shutdown", code, childErr)
	}
}

func TestInstallHome(t *testing.T) {
	testHome(t)
	t.Run("first console saves", installHomeSaves)
	t.Run("empty roles engine startup and first model save", installHomeEngine)
	t.Run("unavailable projects retain home setup guidance", installHomeUnavailable)
	t.Run("first auxiliary save", func(t *testing.T) {
		testHome(t)
		project, _, _, handler := writeConsole(t)
		original := readFileString(t, projectConfigPath(project))
		designOK(t, os.RemoveAll(settingsDir()))
		response := consolePost(handler, "/mcp/add", `{"name":"first","url":"https://mcp.example.test"}`)
		if response.Code != 200 {
			t.Fatal(response.Code, response.Body)
		}
		servers, invalid, err := config.LoadMCP(settingsFileIn("mcp.json"))
		if err != nil || len(invalid) != 0 || servers["first"].URL != "https://mcp.example.test" {
			t.Fatal(servers, invalid, err)
		}
		if readFileString(t, projectConfigPath(project)) != original {
			t.Fatal("project configuration changed")
		}
	})
	t.Run("project registration", installHomeProject)
	t.Run("project-free authentication", installHomeLogin)
	t.Run("home settings reload", func(t *testing.T) {
		testHome(t)
		project, _ := sharedSettingsProject(t, `{"limits":{"max_attempts":7}}`)
		reader := sharedSettingsReader(t, project)
		writeTestFile(t, settingsPath(), `{"limits":{"max_attempts":9}}`)
		value, version, err := reader.reload(contractContext(t))
		if err != nil || version == 0 || value.Limits.MaxAttempts != 9 {
			t.Fatal(value, err)
		}
	})
}

func installHomeSaves(t *testing.T) {
	testHome(t)
	project, _, c, h := writeConsole(t)
	original := readFileString(t, projectConfigPath(project))
	designOK(t, os.Remove(settingsPath()))
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{}, fmt.Errorf("offline")
	}
	settings, err := consoleSettings(project)
	designOK(t, err)
	roles := settings["roles"].(map[string][]config.Role)
	before := roles["implementer"]
	if len(before) != 0 {
		t.Fatal("fresh home has a default role", before)
	}
	entries := []config.Role{{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high", ServiceTier: "priority"}}
	body := mustJSON(t, consoleRow{"role": "implementer", "before": before, "entries": entries})
	response := consolePost(h, "/settings/roles", string(body))
	if response.Code != 200 {
		t.Fatal(response.Code, response.Body)
	}
	home, err := config.HomeDir()
	designOK(t, err)
	if settingsPath() != filepath.Join(home, "config", "theora.json") {
		t.Fatal(settingsPath(), home)
	}
	var saved map[string]json.RawMessage
	designOK(t, json.Unmarshal([]byte(readFileString(t, settingsPath())), &saved))
	if saved["roles"] == nil {
		t.Fatal(saved)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"data":[]}`) }))
	defer server.Close()
	c.providerPreset = func(provider string, auth *codex.Auth) codex.Options {
		options := providerOptions(provider, auth)
		options.ModelsURL = server.URL
		return options
	}
	response = consolePost(h, "/provider/key", `{"provider":"coral","key":"home-api-key-123456789012345"}`)
	if response.Code != 200 {
		t.Fatal(response.Code, response.Body)
	}
	auth, err := codex.LoadAuth(filepath.Join(home, "config", "coral-auth.json"))
	if err != nil || auth.APIKey != "home-api-key-123456789012345" {
		t.Fatal(auth, err)
	}
	if readFileString(t, projectConfigPath(project)) != original {
		t.Fatal("project configuration changed")
	}
	entriesOnDisk, err := os.ReadDir(filepath.Dir(projectConfigPath(project)))
	if err != nil || len(entriesOnDisk) != 1 || entriesOnDisk[0].Name() != "theora.json" {
		t.Fatal(entriesOnDisk, err)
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

func installHomeEngine(t *testing.T) {
	h, model := newHostFixture(t)
	ctx := contractContext(t)
	designOK(t, os.RemoveAll(settingsDir()))
	catalog := settingsClients(t)
	h.reader = newSettingsReader(h.logger, func(ctx context.Context, name string) (*codex.Client, error) {
		if _, err := h.provider.client(ctx, name); err != nil {
			return nil, err
		}
		return catalog(ctx, name)
	})
	designOK(t, h.refresh(ctx))
	initial, err := readRunState(filepath.Dir(h.home))
	designOK(t, err)
	var unregistered []string
	designOK(t, json.Unmarshal(initial["setup_needed"], &unregistered))
	if strings.Join(unregistered, ",") != "implementer,reviewer,maestro,briefer" {
		t.Fatal("home without projects lost setup guidance", unregistered)
	}
	entry := hostEntry(t, "first-engine")
	hostSelectedTask(t, entry, "g")
	ticks := make(chan struct{}, 32)
	build := h.build
	h.build = func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
		deps, close, err := build(ctx, cfg, logger)
		deps.Roles = h.settings.Roles
		deps.AfterTick = func() { ticks <- struct{}{} }
		return deps, close, err
	}
	designOK(t, h.loadSettings(ctx))
	key := strings.ToLower(entry.Path)
	h.order = []string{key}
	h.include(ctx, key, entry)
	p := h.projects[key]
	if p == nil {
		t.Fatal("empty home could not enter", h.states)
	}
	h.startProjects(ctx, false)
	awaitSignal(t, ticks)
	state, err := readRunState(filepath.Dir(h.home))
	designOK(t, err)
	var needed []string
	designOK(t, json.Unmarshal(state["setup_needed"], &needed))
	if strings.Join(needed, ",") != "implementer,reviewer,maestro,briefer" {
		t.Fatal("missing setup observation", needed)
	}
	snapshot, err := consoleSnapshot(ctx, p.deps.Store, entry.Path)
	designOK(t, err)
	if strings.Join(snapshot.Engine["setup_needed"].([]string), ",") != strings.Join(needed, ",") {
		t.Fatal("snapshot lost setup observation", snapshot.Engine)
	}
	task, err := p.deps.Store.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil || task.Attempt != 0 {
		t.Fatal("unset roles started a task", task, err)
	}
	if _, err := os.Stat(settingsPath()); !os.IsNotExist(err) {
		t.Fatal("startup wrote home settings", err)
	}
	chosen := installHomeRoleSelection(t, ctx, entry.Path, p.deps.Store)
	writeProviderLogin(t, authPath("codex"), "codex", "first", h.clock.Now().AddDate(5, 0, 0), h.clock.Now())
	designOK(t, h.loadSettings(ctx))
	if h.settings.Roles.Implementer.Model != chosen.Model {
		t.Fatal("reload lost first role", h.settings.Roles)
	}
	p.engine.Wake()
	request := hostCall(t, model.calls)
	if request.Model != chosen.Model {
		t.Fatal("first configured task did not start", request.Model)
	}
	state, err = readRunState(filepath.Dir(h.home))
	designOK(t, err)
	if len(state["setup_needed"]) != 0 {
		t.Fatal("setup did not clear", string(state["setup_needed"]))
	}
}

func installHomeUnavailable(t *testing.T) {
	h, _ := newHostFixture(t)
	ctx := contractContext(t)
	designOK(t, os.RemoveAll(settingsDir()))
	writeProviderLogin(t, authPath("codex"), "codex", "first", h.clock.Now().AddDate(5, 0, 0), h.clock.Now())
	catalog := settingsClients(t)
	h.reader = newSettingsReader(h.logger, func(ctx context.Context, name string) (*codex.Client, error) {
		if _, err := h.provider.client(ctx, name); err != nil {
			return nil, err
		}
		return catalog(ctx, name)
	})
	a, b := hostEntry(t, "not-repo-one"), hostEntry(t, "not-repo-two")
	hostRegistry(t, a, b)
	s, err := store.Open(filepath.Join(a.Path, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer s.Close()
	for _, step := range []struct {
		name, needed string
		configure    bool
	}{
		{"unset roles", "implementer,reviewer,maestro,briefer", false},
		{"configured roles", "", true},
	} {
		t.Run(step.name, func(t *testing.T) {
			if step.configure {
				installHomeRoleSelection(t, ctx, a.Path, s)
			}
			designOK(t, h.refresh(ctx))
			rows := readHostState(t, h)
			if len(h.projects) != 0 || len(rows) != 2 || rows[0].Status != "unavailable" || rows[1].Status != "unavailable" {
				t.Fatal("failed project participation changed", rows)
			}
			state, err := readRunState(filepath.Dir(h.home))
			designOK(t, err)
			var needed []string
			if len(state["setup_needed"]) > 0 {
				designOK(t, json.Unmarshal(state["setup_needed"], &needed))
			}
			if strings.Join(needed, ",") != step.needed {
				t.Fatal("failed projects hid home setup status", needed)
			}
			snapshot, err := consoleSnapshot(ctx, s, a.Path)
			designOK(t, err)
			connected := 0
			for _, provider := range snapshot.Providers {
				if provider["connected"] == true {
					connected++
				}
			}
			if connected != 1 || strings.Join(snapshot.Engine["setup_needed"].([]string), ",") != step.needed {
				t.Fatal("snapshot lost home setup guidance", snapshot.Providers, snapshot.Engine)
			}
		})
	}
}

func installHomeRoleSelection(t *testing.T, ctx context.Context, project string, s *store.Store) config.Role {
	signals := newConsoleSignals(ctx)
	control := newConsoleControl(ctx, project, "127.0.0.1:1", signals)
	control.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{}, errors.New("offline")
	}
	handler := uiHandlerControl(s, project, "127.0.0.1:1234", "", signals, control)
	chosen := config.Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"}
	for _, name := range []string{"implementer", "reviewer"} {
		settings, err := consoleSettings(project)
		designOK(t, err)
		before := settings["roles"].(map[string][]config.Role)[name]
		body := mustJSON(t, consoleRow{"role": name, "before": before, "entries": []config.Role{chosen}})
		if out := consolePost(handler, "/settings/roles", string(body)); out.Code != 200 {
			t.Fatal(out.Code, out.Body)
		}
	}
	cfg, err := config.Load(projectConfigPath(project))
	if err != nil || cfg.Roles.Implementer.Model != chosen.Model || cfg.Roles.Briefer.Model != chosen.Model {
		t.Fatal("first save did not load", cfg.Roles, err)
	}
	return chosen
}

func installHomeProject(t *testing.T) {
	testHome(t)
	project, _ := addFrom(t, t.TempDir())
	var fields map[string]json.RawMessage
	designOK(t, json.Unmarshal([]byte(readFileString(t, projectConfigPath(project))), &fields))
	if len(fields) != 1 || fields["project"] == nil {
		t.Fatal(fields)
	}
	if _, err := os.Stat(settingsPath()); !os.IsNotExist(err) {
		t.Fatal("registration created home settings", err)
	}
	home, err := config.HomeDir()
	designOK(t, err)
	registry, err := projectRegistryRead()
	if err != nil || len(registry.Projects) != 1 || !sameProjectPath(registry.Projects[0].Path, project) {
		t.Fatal(registry, err)
	}
	if _, err := os.Stat(filepath.Join(home, "projects.json")); err != nil {
		t.Fatal(err)
	}
}

func installHomeLogin(t *testing.T) {
	testHome(t)
	cwd := t.TempDir()
	project, _ := executionTestProject(t)
	other, _ := executionTestProject(t)
	explicit, _ := executionTestProject(t)
	designOK(t, projectRegistryUpdate(func(registry *projectRegistry) error {
		registry.Projects = []projectEntry{{Name: "registered", Path: project}, {Name: "other", Path: other}}
		return nil
	}))
	port := newEngineWatchPort(t)
	login := func(_ context.Context, path string) error {
		return os.WriteFile(path, []byte(`{"provider":"codex","access_token":"home-login","refresh_token":"refresh","account_id":"home-account","expires_at":"2099-01-01T00:00:00Z"}`), 0600)
	}
	for index, target := range []string{"", explicit} {
		path := filepath.Join(settingsDir(), accountFileName("codex", index+1, ".json"))
		for _, command := range []string{"login", "logout"} {
			words := []string{command}
			if command == "logout" {
				words = append(words, "--account", accountKey("codex", index+1))
			}
			if target != "" {
				words = append(words, "--project", target)
			}
			args, err := parseArguments(words, cwd)
			designOK(t, err)
			code, handled, err := dispatchSettingsFree(contractContext(t), args, cwd, io.Discard, io.Discard, login)
			if err != nil || !handled || code != 0 {
				t.Fatal(command, code, handled, err)
			}
			awaitSignal(t, port.accepted)
			if command == "login" {
				auth, err := codex.LoadAuth(path)
				if err != nil || auth.AccessToken != "home-login" {
					t.Fatal(auth, err)
				}
			} else if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
	}
	if port.count.Load() != 4 {
		t.Fatal("authentication did not wake the home engine once per command", port.count.Load())
	}
	if _, err := os.Stat(filepath.Join(cwd, ".theora")); !os.IsNotExist(err) {
		t.Fatal("authentication used cwd", err)
	}
}

func caseScreenSharedProviderAccounts(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	shared := settingsDir()
	writeTestFile(t, filepath.Join(shared, "theora.json"), `{}`)
	writeTestFile(t, filepath.Join(shared, "codex-auth.json"), `{"access_token":"shared-token","refresh_token":"shared-refresh","expires_at":"2099-01-01T00:00:00Z"}`)
	writeTestFile(t, projectConfigPath(dir), sharedOwnSettings(t, shared))
	if _, err := os.Lstat(filepath.Join(dir, ".theora", "config", "codex-auth.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the fixture wrote the project's own account", err)
	}
	data, err := consoleSnapshot(context.Background(), s, dir)
	designOK(t, err)
	connected := map[string]bool{}
	for _, row := range data.Providers {
		connected[row["id"].(string)] = row["connected"].(bool)
	}
	if !connected["codex"] {
		t.Fatal("the shared account did not mark the provider connected", data.Providers)
	}
	if connected["claude"] || connected["xai"] {
		t.Fatal("a provider with no account was marked connected", data.Providers)
	}
}

func caseConsoleSharedSettingsWrite(t *testing.T) {
	testHome(t)
	dir, _, c, h := writeConsole(t)
	shared := settingsDir()
	writeTestFile(t, filepath.Join(shared, "theora.json"), `{"limits":{"max_attempts":7},"cache":{"chat_minutes":10}}`)
	writeTestFile(t, projectConfigPath(dir), sharedOwnSettings(t, shared))
	ownBefore := readFileString(t, projectConfigPath(dir))
	c.wakeEngine = func(project, address string) {
		if project != c.home {
			t.Error("wake went to another project", project)
		}
	}
	settings, err := consoleSettings(dir)
	designOK(t, err)
	sharedBytes, err := os.ReadFile(filepath.Join(shared, "theora.json"))
	designOK(t, err)
	if settings["revision"] != fmt.Sprintf("%x", sha256.Sum256(sharedBytes)) || settings["limits"].(consoleRow)["max_parallel_tasks"] != 2 {
		t.Fatal(settings)
	}
	for _, save := range []struct{ path, body string }{
		{"/settings/limits", `{"max_parallel_tasks":4,"compaction_percent":80,"run_idle_timeout":"30m"}`},
		{"/settings/cache", `{"chat_minutes":12}`},
	} {
		if r := consolePost(h, save.path, save.body); r.Code != 200 {
			t.Fatal(save.path, r.Code, r.Body)
		}
	}
	cfg, err := config.Load(projectConfigPath(dir))
	if err != nil || cfg.Limits.MaxParallelTasks != 4 || cfg.Cache.ChatMinutes != 12 || cfg.Limits.MaxAttempts != 7 {
		t.Fatal("shared file did not take the saves", cfg, err)
	}
	if readFileString(t, projectConfigPath(dir)) != ownBefore {
		t.Fatal("the console project's own file changed")
	}
}

func sharedOwnSettings(t *testing.T, shared string) string {
	data, err := json.Marshal(map[string]any{"project": map[string]string{
		"branch":           "main",
		"role_contracts":   config.DefaultRoles(shared),
		"harness_contract": config.DefaultHarness(),
	}})
	designOK(t, err)
	return string(data)
}

func caseProjectAddSharedSettings(t *testing.T) {
	testHome(t)
	projectHome(t)
	shared := settingsDir()
	writeTestFile(t, filepath.Join(shared, "theora.json"), `{"limits":{"max_attempts":7}}`)
	owner := t.TempDir()
	writeTestFile(t, projectConfigPath(owner), sharedOwnSettings(t, shared))

	sharedDir, out := addFrom(t, owner)
	checkSharedAddSettings(t, sharedDir, shared, out)

	// A cwd that holds no settings is not a Theora project.
	plain, out := addFrom(t, t.TempDir())
	whole, err := config.Load(projectConfigPath(plain))
	if err != nil || whole.Limits.MaxParallelTasks == 0 || whole.Roles.Implementer.Provider != "" {
		t.Fatal("basic add lost the default settings", whole, err)
	}
	if strings.Contains(readFileString(t, projectConfigPath(plain)), `"settings"`) {
		t.Fatal("basic add wrote the shared-settings key", out)
	}
	checkProjectDatabase(t, sharedDir)
	checkProjectDatabase(t, plain)
	if registry, err := projectRegistryRead(); err != nil || len(registry.Projects) != 2 {
		t.Fatal(registry, err)
	}
}

func checkSharedAddSettings(t *testing.T, dir, shared, out string) {
	own := readFileString(t, projectConfigPath(dir))
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(own), &fields); err != nil {
		t.Fatal(err, own, out)
	}
	if len(fields) != 1 || fields["project"] == nil {
		t.Fatal("shared add did not write project alone", own)
	}
	cfg, err := config.Load(projectConfigPath(dir))
	if err != nil || cfg.Project.Branch != "main" {
		t.Fatal(cfg, err)
	}
	if len(cfg.Unknown) != 0 || cfg.Limits.MaxAttempts != 7 {
		t.Fatal("shared settings were not read", cfg)
	}
}

func addFrom(t *testing.T, cwd string) (string, string) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
	var out bytes.Buffer
	code, err := projectAddWithGit(contractContext(t), arguments{project: dir}, cwd, &out, projectStubInspect(t, dir, &projectStub{}), stalledClone())
	if code != 0 || err != nil {
		t.Fatal(code, err, out.String())
	}
	return dir, out.String()
}
