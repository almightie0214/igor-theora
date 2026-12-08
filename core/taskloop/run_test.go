package taskloop_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestMain(m *testing.M) {
	// Every test's Git, the user's included, runs without the account's settings.
	// Tests that set their own call t.Setenv and stay out of parallel runs.
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_ALLOW_PROTOCOL", "file")
	// A host secret the sandbox must not see, and temporary files kept under the repository's test folder.
	os.Setenv("OPENAI_API_KEY", "host-secret-fixture")
	// Crash tests rerun this binary and kill it; such a child uses its parent's folder.
	if os.Getenv("THEORA_TEST_TEMP") != "" {
		os.Exit(m.Run())
	}
	base, err := filepath.Abs(filepath.Join("..", "..", ".theora"))
	if err == nil {
		err = os.MkdirAll(base, 0700)
	}
	temp := ""
	if err == nil {
		temp, err = os.MkdirTemp(base, "temp-")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("TEMP", temp)
	os.Setenv("TMP", temp)
	os.Setenv("THEORA_TEST_TEMP", temp)
	code := m.Run()
	if err := fileio.RemoveAll(temp); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = max(code, 1)
	}
	os.Exit(code)
}

// homes holds the home each test's fixture made, for taskDB.
var homes sync.Map

type script struct {
	mu       sync.Mutex
	turns    []codex.Response
	requests []codex.Request
	answer   model // answers instead of turns when set
	window   int   // context window in the provider's model list; 0 means 1000
	shrink   int   // window listed after the model reports a context overflow
}

func (s *script) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	res, err := s.next(ctx, req)
	if errors.Is(err, codex.ErrContextOverflow) || res.ErrorCode == "context_length_exceeded" {
		s.mu.Lock()
		s.window = cmp.Or(s.shrink, s.window)
		s.mu.Unlock()
	}
	return res, err
}

func (s *script) next(ctx context.Context, req codex.Request) (codex.Response, error) {
	s.mu.Lock()
	req.Items = slices.Clone(req.Items)
	s.requests = append(s.requests, req)
	if s.answer != nil {
		s.mu.Unlock()
		return s.answer(ctx, req)
	}
	defer s.mu.Unlock()
	if len(s.turns) == 0 {
		return codex.Response{}, errors.New("no scripted response left")
	}
	response := s.turns[0]
	s.turns = s.turns[1:]
	return response, nil
}

// answerer is the far end of one role's model calls.
type answerer interface {
	Complete(context.Context, codex.Request) (codex.Response, error)
}

// options is a `theora run` invocation plus what each role's model answers.
type options struct {
	taskloop.Options
	t                                   *testing.T
	Orchestrator, Implementer, Reviewer answerer
}

// The implementer's window comes from the provider's model list, so a test can
// change it after a context overflow; the other roles set theirs.
const roleSettings = `{"no_progress_minutes":3,"roles":{` +
	`"orchestrator":[{"provider":"codex","model":"orchestrator","effort":"low","context_window":1000}],` +
	`"implementer":[{"provider":"codex","model":"implementer","effort":"low"}],` +
	`"reviewer":[{"provider":"codex","model":"reviewer","effort":"low","context_window":1000}]}}`

// run is `theora run` against a model server that answers each role from o.
func run(ctx context.Context, id string, o options) (taskloop.Result, error) {
	roles := map[string]answerer{"orchestrator": o.Orchestrator, "implementer": o.Implementer, "reviewer": o.Reviewer}
	o.Client = testdir.ModelWithCatalog(o.t, func(r *http.Request, req codex.Request) (codex.Response, error) {
		var body struct {
			Key string `json:"prompt_cache_key"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return codex.Response{}, err
		}
		req.RunID = body.Key
		// Tool results on the wire name only their call.
		names := map[string]string{}
		for i, item := range req.Items {
			if item.Kind == "function_call" {
				names[item.CallID] = item.Name
			} else if item.Kind == "function_call_output" {
				req.Items[i].Name = names[item.CallID]
			}
		}
		m := roles[req.Model]
		if m == nil {
			return codex.Response{}, &testdir.HTTPError{Status: 404, Body: `{"error":{"code":"model_not_found"}}`}
		}
		res, err := m.Complete(r.Context(), req)
		return onWire(r, res, err)
	}, func(*http.Request) string {
		window := 1000
		if s, ok := o.Implementer.(*script); ok {
			s.mu.Lock()
			window = cmp.Or(s.window, window)
			s.mu.Unlock()
		}
		return fmt.Sprintf(`{"data":[{"id":"implementer","context_window":%d}]}`, window)
	})
	return taskloop.Run(ctx, id, o.Options)
}

// onWire turns a test model's answer into what a provider sends.
func onWire(r *http.Request, res codex.Response, err error) (codex.Response, error) {
	var refused *testdir.HTTPError
	switch {
	case errors.As(err, &refused):
		return res, err
	case errors.Is(err, codex.ErrContextOverflow) || err == nil && res.ErrorCode == "context_length_exceeded":
		return res, &testdir.HTTPError{Status: 400, Body: `{"error":{"code":"context_length_exceeded","message":"input exceeds the context window"}}`}
	case err == nil:
		return res, nil
	case r.Context().Err() != nil || errors.Is(err, context.Canceled):
		// A canceled caller hangs up; the provider never answers.
		<-r.Context().Done()
		return res, r.Context().Err()
	}
	// Any other failure is a refused request: the Task stops as all_blocked.
	body, _ := json.Marshal(map[string]any{"error": map[string]string{"message": err.Error()}})
	return res, &testdir.HTTPError{Status: 400, Body: string(body)}
}

func tool(name string, args any) codex.Item {
	data, _ := json.Marshal(args)
	return codex.Item{Kind: "function_call", CallID: name, Name: name, Arguments: string(data)}
}

func write(name, contents string) codex.Item {
	return tool("write", map[string]string{"path": name, "content": contents})
}

func report(status, summary string) codex.Item {
	return tool("report", map[string]string{"status": status, "summary": summary})
}

func reviewPass() codex.Item {
	return tool("report", map[string]any{"findings": []any{}})
}

func reply(items ...codex.Item) codex.Response {
	return codex.Response{Status: "completed", Items: items}
}

// stallLine stands for a command the worker stops for making no progress.
const stallLine = "stall-without-output"

type worker struct {
	*sandbox.Worker
	dir, cache string
}

func (w worker) Close() error { return nil }
func (w worker) ReadFile(name string, limit int64) ([]byte, error) {
	if !filepath.IsAbs(name) {
		name = filepath.Join(w.dir, name)
	}
	return os.ReadFile(name)
}
func (w worker) WriteFile(name string, data []byte) error {
	return os.WriteFile(filepath.Join(w.dir, name), data, 0600)
}
func (w worker) Edit(string, string, string) error { return errors.New("unexpected edit") }
func (w worker) Run(ctx context.Context, c sandbox.Command) (sandbox.Result, error) {
	if c.Stall != 3*time.Minute {
		return sandbox.Result{}, fmt.Errorf("command %q stall %s", c.Line, c.Stall)
	}
	if c.Line == stallLine {
		return sandbox.Result{Exit: 1, Stopped: "stalled"}, nil
	}
	cmd := testShell(ctx, c.Line)
	cmd.Dir = filepath.Join(w.dir, c.Dir)
	cmd.Env = append(os.Environ(), "GOCACHE="+w.cache)
	out, err := cmd.CombinedOutput()
	if c.OutputFile != "" {
		if e := os.WriteFile(c.OutputFile, out, 0600); e != nil {
			return sandbox.Result{}, e
		}
	}
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		err = nil
	} else if err != nil {
		return sandbox.Result{}, err
	}
	return sandbox.Result{Stdout: out, Exit: cmd.ProcessState.ExitCode()}, err
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "core.autocrlf=false", "-c", "user.name=Fixture", "-c", "user.email=test@localhost"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T, root string) (taskloop.Task, options, *script) {
	t.Helper()
	return fixtureAt(t, root, testdir.New(t))
}

func fixtureAt(t *testing.T, root, home string) (taskloop.Task, options, *script) {
	t.Helper()
	profile := testdir.New(t)
	homes.Store(t, home)
	t.Cleanup(func() { homes.Delete(t) })
	repo := filepath.Join(root, "target")
	git(t, root, "init", "--template=", "-b", "main", repo)
	for name, data := range map[string]string{"AGENTS.md": "source A\n", "CLAUDE.md": "source C\n", "base": "base", "tracked.tmp": "original", ".gitignore": "*.tmp\n", "theora.gate.json": `{"prepare":[],"checks":[{"run":"echo test-result"}]}`} {
		put(t, filepath.Join(repo, name), data)
	}
	git(t, repo, "add", "-f", ".")
	git(t, repo, "commit", "-m", "base")
	g := taskloop.Task{Repo: repo, Base: "main", Outcome: "요청 원문", Criteria: []gate.Criterion{{Text: "작업 결과를 확인", Verify: "review"}}, OutOfScope: []string{"범위 밖"}, Constraints: []string{"제약 조건"}, DenyRead: []string{filepath.Join(root, "private")}, Exclude: []string{"large"}}
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	configureModels(t, home, profile)
	p := new(script)
	o := options{t: t, Orchestrator: &script{turns: []codex.Response{pieceCycle(), pieceCycle()}}, Implementer: p, Reviewer: p}
	o.Options = taskloop.Options{Store: db, Home: home, Profile: profile, StartWorker: func(_ context.Context, _ string, dir string, policy sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
		cache := env.Cache
		if filepath.Dir(cache) != filepath.Dir(dir) {
			return nil, fmt.Errorf("cache outside workspace: %s", cache)
		}
		writable := []string{dir, cache}
		if slices.Equal(policy.ReadOnly, []string{dir}) {
			if cache == filepath.Join(filepath.Dir(dir), "cache") {
				return nil, errors.New("shared read-only worker cache")
			}
			writable = []string{cache}
		}
		if filepath.Base(cache) == "cache" {
			writable = append(writable, env.State)
			if filepath.Dir(env.State) != filepath.Dir(dir) || !strings.HasPrefix(filepath.Base(env.State), "state-") {
				return nil, fmt.Errorf("implementer state %s", env.State)
			}
		} else if env.State != filepath.Join(cache, "state") {
			return nil, fmt.Errorf("disposable worker state %s", env.State)
		}
		if !slices.Equal(policy.AllowWrite, writable) || (!slices.Contains(policy.DenyRead, filepath.Join(profile, ".theora", "secrets")) || !slices.Contains(policy.DenyRead, g.DenyRead[0])) || !slices.Equal(policy.Private, []string{filepath.Join(home, "config"), filepath.Join(home, "data"), filepath.Join(home, "projects")}) {
			return nil, fmt.Errorf("worker policy %+v", policy)
		}
		return worker{dir: dir, cache: cache}, nil
	}}
	addTask(t, &g, o)
	return g, o, p
}

// configureModels saves the roles and a codex API-key account as a person would.
func configureModels(t *testing.T, home, profile string) {
	t.Helper()
	config, theora := filepath.Join(home, "config"), filepath.Join(profile, ".theora")
	for _, dir := range []string{config, theora} {
		if err := fileio.EnsurePrivateDirectory(dir); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(theora, "secrets"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(config, "theora.json"), roleSettings)
	put(t, filepath.Join(theora, "secrets", "codex-auth.json"), `{"provider":"codex","api_key":"sk-taskloop-test-key"}`)
}

func addTask(t *testing.T, g *taskloop.Task, o options) {
	t.Helper()
	if _, err := taskloop.Add(t.Context(), g, o.Store); err != nil {
		t.Fatal(err)
	}
}

func setChecks(t *testing.T, repo string, commands ...string) {
	t.Helper()
	checks := []gate.Check{}
	for _, c := range commands {
		checks = append(checks, gate.Check{Run: c})
	}
	data, err := json.Marshal(gate.Definition{Prepare: []string{}, Checks: checks})
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(repo, "theora.gate.json"), string(data))
	git(t, repo, "commit", "-am", "gate fixture")
}

func get(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func checkWorkspaceRemoved(t *testing.T, progress, root string) string {
	t.Helper()
	line, _, _ := strings.Cut(progress, "\n")
	dir, ok := strings.CutPrefix(line, "workspace ")
	if !ok || filepath.Dir(dir) != filepath.Join(root, "theora-work") {
		t.Fatalf("unexpected workspace: %q", line)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("workspace %s after Run: %v", dir, err)
	}
	return dir
}

func evidence(t *testing.T, dir, name string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(get(t, dir, name)), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func messages(req codex.Request) string {
	var b strings.Builder
	for _, item := range req.Items {
		b.WriteString(item.Text)
		b.WriteString(item.Output)
	}
	return b.String()
}

func checkReviewerTools(t *testing.T, req codex.Request) {
	t.Helper()
	var names []string
	for _, tool := range req.Tools {
		names = append(names, tool.Name)
	}
	if !slices.Equal(names, []string{"shell", "read", "recall", "report"}) {
		t.Fatalf("reviewer tools %v", names)
	}
}

func shellLine(windows, linux string) string {
	if runtime.GOOS == "windows" {
		return windows
	}
	return linux
}

// install creates an ignored dependency folder the way a package manager does.
func install(content string) codex.Item {
	return tool("shell", map[string]string{"command": shellLine(`mkdir node_modules\pkg && echo `+content+`>node_modules\pkg\index.js`,
		"mkdir -p node_modules/pkg && echo "+content+" > node_modules/pkg/index.js")})
}
