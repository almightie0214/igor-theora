package taskloop_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"net"
	"sync/atomic"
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

func tool(name string, args map[string]string) codex.Item {
	data, _ := json.Marshal(args)
	return codex.Item{Kind: "function_call", CallID: name, Name: name, Arguments: string(data)}
}

func write(name, contents string) codex.Item {
	return tool("write", map[string]string{"path": name, "content": contents})
}

func report(status, summary string) codex.Item {
	return tool("report", map[string]string{"status": status, "summary": summary})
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
	home, profile := testdir.Home(t)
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

func TestReviewedTreeLanding(t *testing.T) {
	root := testdir.New(t)
	g, o, p := fixture(t, root)
	parent := git(t, g.Repo, "rev-parse", "HEAD")

	long := strings.Repeat("diff evidence\n", 2048) + "end-of-diff\n"
	// A reply cut off by the provider must not run its calls.
	truncated := reply(write("truncated", "half"))
	truncated.Status = "incomplete"
	p.turns = []codex.Response{truncated,
		reply(write(".gitignore", "patch\n"), write("new.tmp", "ignored"), write("large", "excluded"), write("patch", long),
			write(".gitattributes", "*.raw text eol=lf\nfiltered filter=x\n"), write("bytes.raw", "a\r\nb\r\n"), write("filtered", "original"),
			tool("shell", map[string]string{"command": shellLine("echo no links", `printf '#!/bin/sh\n' > run.sh && chmod +x run.sh && ln -s run.sh link`)}),
			write(".git/config", "invalid git config"), report("done", "private interpretation")),
	}
	reviewer := &script{}
	o.Reviewer = reviewer
	reviewer.turns = []codex.Response{
		reply(tool("read", map[string]string{"path": "base"}), write("forbidden", "x"),
			tool("edit", map[string]string{"path": "base", "old": "base", "new": "bad"}),
			tool("shell", map[string]string{"command": shellLine("findstr base base", "cat base")})),
		reply(report("done", "verified the result")),
	}
	var progress bytes.Buffer
	o.Progress = &progress
	// Internal Git must ignore the host environment when preparing the candidate.
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_0", "Host checkout")
	ran := hostGitConfig(t)
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || res.Round != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	checkLandedTree(t, g.Repo, res, parent, long)
	checkHostGitConfig(t, g.Repo, res.Commit, ran)
	checkWorkspaceRemoved(t, progress.String(), o.Home)
	if len(p.requests) != 2 || len(reviewer.requests) != 2 {
		t.Fatalf("implementer/reviewer requests %d/%d", len(p.requests), len(reviewer.requests))
	}
	expectOutput(t, p.requests[1], "write", "error:", "truncated")
	checkReviewRequests(t, slices.Concat(p.requests[:1], reviewer.requests), g.Outcome, long)
	if !strings.Contains(progress.String(), "passed") || evidence(t, res.Dir, "result.json")["commit"] != res.Commit {
		t.Fatal("missing progress or result")
	}
}

func checkLandedTree(t *testing.T, repo string, res taskloop.Result, parent, long string) {
	t.Helper()
	if got := git(t, repo, "rev-parse", res.Commit+"^"); got != parent {
		t.Fatal(got)
	}
	if got := git(t, repo, "rev-parse", "HEAD"); got != res.Commit {
		t.Fatalf("HEAD %s, landed %s", got, res.Commit)
	}
	if got := git(t, repo, "show", "-s", "--format=%an", res.Commit); got != "Theora" {
		t.Fatal("host configuration changed the landing author", got)
	}
	if got := git(t, repo, "show", res.Commit+":patch"); got != strings.TrimSpace(long) {
		t.Fatal("wrong exported patch")
	}
	if got := git(t, repo, "show", res.Commit+":bytes.raw"); got != "a\r\nb" {
		t.Fatalf("raw bytes %q", got)
	}
	if got := git(t, repo, "show", res.Commit+":base"); got != "base" || get(t, repo, "base") != "base" {
		t.Fatal("wrong base or source checkout changed")
	}
	names := strings.Fields(git(t, repo, "ls-tree", "-r", "--name-only", res.Commit))
	for _, n := range []string{"large", "new.tmp", "tracked.tmp", "forbidden", "truncated"} {
		if slices.Contains(names, n) {
			t.Fatalf("unexpected export %q", n)
		}
	}
}

// hostGitConfig gives the user's Git a global filter and hooks that log the
// directory they ran in, and returns the log path.
func hostGitConfig(t *testing.T) string {
	t.Helper()
	dir := testdir.New(t)
	ran := filepath.ToSlash(filepath.Join(dir, "ran"))
	hooks := filepath.Join(dir, "hooks")
	if err := os.Mkdir(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"post-checkout", "post-index-change", "reference-transaction", "pre-commit", "post-commit"} {
		putExecutable(t, filepath.Join(hooks, name), "#!/bin/sh\necho \""+name+" $(pwd)\" >> '"+ran+"'\n")
	}
	global := filepath.Join(dir, "global")
	put(t, global, fmt.Sprintf("[filter \"x\"]\n\tclean = \"echo clean $(pwd) >> '%[1]s'; sed s/original/CLEANED/\"\n\tsmudge = \"echo smudge $(pwd) >> '%[1]s'; sed s/original/SMUDGED/\"\n\trequired = true\n[core]\n\thooksPath = %[2]s\n", ran, filepath.ToSlash(hooks)))
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	return ran
}

// The internal Git keeps raw bytes and never runs the user's filters or hooks.
// The user's Git runs them in the user's checkout and in the landing preview,
// which copies that checkout on purpose.
func checkHostGitConfig(t *testing.T, repo, commit, ran string) {
	t.Helper()
	if got := git(t, repo, "show", commit+":filtered"); got != "original" || get(t, repo, "filtered") != "SMUDGED" {
		t.Fatalf("landed blob %q, checkout %q", got, get(t, repo, "filtered"))
	}
	// Git's shell prints I:\dir as /i/dir.
	checkout := filepath.ToSlash(repo)
	checkout = checkout[len(filepath.VolumeName(repo)):]
	log := get(t, filepath.Dir(ran), "ran")
	for line := range strings.Lines(log) {
		_, dir, _ := strings.Cut(strings.TrimSpace(line), " ")
		if !strings.HasSuffix(strings.ToLower(dir), strings.ToLower(checkout)) && !strings.Contains(dir, "/reapply-") {
			t.Errorf("user Git configuration ran outside the user's checkout: %s", line)
		}
	}
	if !strings.Contains(log, "reference-transaction") {
		t.Errorf("user Git hooks never ran: %q", log)
	}
	if runtime.GOOS == "linux" {
		if modes := git(t, repo, "ls-tree", commit, "run.sh", "link"); !strings.Contains(modes, "100755 blob") || !strings.Contains(modes, "120000 blob") {
			t.Fatalf("landed modes %q", modes)
		}
	}
}

func checkReviewRequests(t *testing.T, requests []codex.Request, task, long string) {
	t.Helper()
	first, review := requests[0], requests[1]
	checkReviewerTools(t, review)
	if !strings.Contains(messages(first), "# AGENTS.md\nsource A\n# CLAUDE.md\nsource C\n") || !strings.Contains(messages(first), task) {
		t.Fatalf("implementer input %+v", first)
	}
	prompt := messages(review)
	if first.RunID == review.RunID || !strings.Contains(prompt, strings.ReplaceAll(strings.TrimSuffix(long, "\n"), "\n", "\n+")) || !strings.Contains(prompt, "test-result") || !strings.Contains(prompt, task) || strings.Contains(prompt, "private interpretation") {
		t.Fatal("incomplete or shared reviewer context")
	}
	if out := messages(requests[2]); strings.Count(out, "error: unknown tool") != 2 || !strings.Contains(out, "exit_code=0\nstdout:\nbase") {
		t.Fatal("unexpected reviewer tool results")
	}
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

func TestWorkspaceParentUnavailable(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	parent := filepath.Join(o.Home, "theora-work")
	put(t, parent, "occupied")
	res, err := run(t.Context(), g.ID, o)
	if err == nil || !strings.Contains(err.Error(), parent) || res.Dir != "" || len(p.requests) != 0 || get(t, o.Home, "theora-work") != "occupied" {
		t.Fatalf("workspace setup: %+v, %v", res, err)
	}
}

func TestTaskWithSRT(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)

	project, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := testdir.New(t)
	g, o, p := fixture(t, root)
	o.StartWorker = nil
	var progress bytes.Buffer
	o.Progress = &progress
	o.WorkerExe = prepareSRTHome(t, project, o.Home, o.Profile)
	// Host secrets (OPENAI_API_KEY, set in TestMain) stay outside the sandbox.
	configureSRTMCP(t, project, &o, &script{answer: srtProbes(p, filepath.Join(o.Profile, ".theora", "secrets", "sentinel"))})
	p.turns = []codex.Response{
		reply(write("result.txt", "from worker"), report("done", "implemented")),
		reply(tool("shell", map[string]string{"command": "echo changed>result.txt"}),
			tool("read", map[string]string{"path": "result.txt"})),
		reply(report("done", "read result")),
	}
	res, err := run(t.Context(), g.ID, o)
	if err != nil {
		t.Fatalf("run: %+v, %v\n%s", res, err, progress.String())
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
	requireMCPFailure(t, progress.String(), "missing-mcp-fixture.exe")
	checkMCPStderr(t, progress.String())
	if toolSpec(p.requests[1], "mcp__local__echo") != "" {
		t.Fatal("reviewer received MCP")
	}
	expectOutput(t, p.requests[2], "shell", "exit_code=")
	if strings.Contains(output(p.requests[2], "shell"), "exit_code=0") {
		t.Fatal("reviewer could write to its worktree")
	}
	expectOutput(t, p.requests[2], "read", "from worker")
	if res.Reason != "passed" {
		t.Fatal(res)
	}
	t.Run("write after piece review", func(t *testing.T) { checkWriteAfterPieceReview(t, o.WorkerExe) })
	t.Run("worker death", func(t *testing.T) { checkWorkerDeath(t, o.WorkerExe, filepath.Join(o.Home, "bin", "fixture.exe")) })
	if runtime.GOOS == "windows" {
		t.Run("readable secret", func(t *testing.T) {
			checkReadable(t, o.WorkerExe, func(t *testing.T, _, profile string) string {
				ssh := filepath.Join(profile, ".ssh")
				if err := os.Mkdir(ssh, 0755); err != nil {
					t.Fatal(err)
				}
				return ssh
			})
		})
		// PrepareHome only creates missing folders; one the person opened up stays open.
		t.Run("readable home", func(t *testing.T) {
			checkReadable(t, o.WorkerExe, func(t *testing.T, home, _ string) string {
				dir := filepath.Join(home, "config")
				if out, err := exec.Command("icacls", dir, "/grant", "srt-sandbox:(OI)(CI)(RX)").CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, out)
				}
				return dir
			})
		})
	}
	if runtime.GOOS == "windows" {
		t.Run("proxy ports held", func(t *testing.T) { checkProxyPortWait(t, o.WorkerExe) })
	}
	t.Run("stall", func(t *testing.T) { checkStall(t, o.WorkerExe) })
	t.Run("mcp resume", func(t *testing.T) { checkMCPResume(t, o.WorkerExe, filepath.Join(o.Home, "bin", "fixture.exe")) })
	t.Run("commands", func(t *testing.T) { checkCommandLifetimes(t, o.WorkerExe, filepath.Join(o.Home, "bin", "fixture.exe")) })
}

// checkCommandLifetimes drives one implementer through the command lifetimes
// a Task sees: a timeout kills the command's descendants, shell_stop ends only
// its own job, go build and git commit work with the Task's state and empty
// cache, and the worker's Close at Task end takes background jobs and MCP
// helpers with it.
func checkCommandLifetimes(t *testing.T, exe, fixtureExe string) {
	t.Helper()
	g, o, _ := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	token := func(name string) string { return name + "-" + strconv.FormatInt(time.Now().UnixNano(), 36) }
	tokens := map[string]string{"timeout": token("timeout"), "keep": token("keep"), "drop": token("drop"), "mcp": token("mcp")}
	dir, err := config.SecretsDir(o.Profile)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"servers": map[string]config.MCPServer{"spare": {Command: []string{fixtureExe}, Env: map[string]string{"MCP_TOKEN": tokens["mcp"]}}}})
	put(t, filepath.Join(dir, "mcp.json"), string(data))
	// Each command starts a grandchild under the same token and prints both PIDs.
	tree := func(id string) string {
		return `node -e "const c=require('child_process').spawn(process.execPath,['-e','setInterval(()=>{},1000)',process.argv[1]],{stdio:'ignore'});console.log(process.pid,c.pid);setInterval(()=>{},1000)" ` + tokens[id]
	}
	item := func(id, name string, args map[string]any) codex.Item {
		data, _ := json.Marshal(args)
		return codex.Item{Kind: "function_call", CallID: id, Name: name, Arguments: string(data)}
	}
	pids := map[string][]uint32{}
	parse := func(id, out string) error {
		m := regexp.MustCompile(`(\d+) (\d+)`).FindStringSubmatch(out)
		if m == nil {
			return fmt.Errorf("%s printed no PIDs: %q", id, out)
		}
		for _, s := range m[1:] {
			n, _ := strconv.ParseUint(s, 10, 32)
			pids[id] = append(pids[id], uint32(n))
		}
		return nil
	}
	gone := func(id string) error {
		for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(25 * time.Millisecond) {
			if left, err := running(pids[id], tokens[id]); err != nil || !left {
				return err
			}
		}
		return fmt.Errorf("%s left processes %v", id, pids[id])
	}
	phase := 0
	var keep, drop string
	impl := &script{answer: func(_ context.Context, r codex.Request) (codex.Response, error) {
		var err error
		switch phase {
		case 0:
			phase++
			return reply(
				item("mod", "write", map[string]any{"path": "go.mod", "content": "module example.test/probe\n\ngo 1.22\n"}),
				item("main", "write", map[string]any{"path": "main.go", "content": "package main\n\nfunc main() {}\n"}),
				shellCall("keep", tree("keep"), true),
				shellCall("drop", tree("drop"), true),
				item("timeout", "shell", map[string]any{"command": tree("timeout"), "timeout_seconds": 2}),
				item("build", "shell", map[string]any{"command": shellLine("echo %USERPROFILE%&& go env GOCACHE && go build -o probe-bin .", "echo $HOME && go env GOCACHE && go build -o probe-bin ."), "env": map[string]string{"GOTELEMETRY": "off", "GOPROXY": "off"}}),
				item("git", "shell", map[string]any{"command": "git init -q probe && git -C probe -c user.name=Fixture -c user.email=test@localhost commit -q --allow-empty -m probe && git -C probe log --format=%s"}),
				item("child", "mcp__spare__child", map[string]any{}),
			), nil
		case 1:
			keep, drop = strings.TrimPrefix(callOutput(r, "keep"), "id="), strings.TrimPrefix(callOutput(r, "drop"), "id=")
			out := callOutput(r, "timeout")
			if !strings.Contains(out, "stopped=timeout") {
				err = fmt.Errorf("timeout: %q", out)
			} else if err = parse("timeout", out); err == nil {
				err = gone("timeout")
			}
			if err == nil {
				err = checkBuildOutput(callOutput(r, "build"))
			}
			if out := callOutput(r, "git"); err == nil && !strings.HasPrefix(out, "exit_code=0\nstdout:\nprobe") {
				err = fmt.Errorf("git: %q", out)
			}
			if err == nil {
				err = parse("mcp", callOutput(r, "child"))
			}
			if err != nil {
				break
			}
			phase++
			return reply(item("keep-pids", "shell_output", map[string]any{"id": json.Number(keep)}), item("drop-pids", "shell_output", map[string]any{"id": json.Number(drop)})), nil
		case 2:
			if err = parse("keep", callOutput(r, "keep-pids")); err == nil {
				err = parse("drop", callOutput(r, "drop-pids"))
			}
			if err != nil {
				break
			}
			phase++
			return reply(item("stop", "shell_stop", map[string]any{"id": json.Number(drop)})), nil
		case 3:
			if out := callOutput(r, "stop"); strings.HasPrefix(out, "error:") {
				err = fmt.Errorf("stop: %q", out)
			} else if err = gone("drop"); err == nil {
				phase++
				return reply(item("keep-after", "shell_output", map[string]any{"id": json.Number(keep)}), item("alive", "shell", map[string]any{"command": "echo alive"})), nil
			}
		case 4:
			left, e := running(pids["keep"], tokens["keep"])
			if out := callOutput(r, "keep-after"); e != nil || !left || !strings.HasPrefix(out, "running") {
				err = fmt.Errorf("unrelated job after stop: %q, left %t, %v", out, left, e)
			} else if out := callOutput(r, "alive"); !strings.HasPrefix(out, "exit_code=0\nstdout:\nalive") {
				err = fmt.Errorf("worker after stop: %q", out)
			} else {
				phase++
				return reply(report("done", "commands checked")), nil
			}
		}
		if err == nil {
			err = fmt.Errorf("unexpected request in phase %d", phase)
		}
		t.Error(err)
		return codex.Response{}, err
	}}
	o.Orchestrator, o.Implementer = &script{turns: []codex.Response{reply(spawn("commands"), call("wait"))}}, impl
	var progress bytes.Buffer
	o.Progress = &progress
	if res, err := run(t.Context(), g.ID, o); err == nil || res.Reason != "all_blocked" || phase != 5 {
		t.Fatalf("%+v %v, phase %d\n%s", res, err, phase, progress.String())
	}
	for _, id := range []string{"keep", "mcp"} {
		if err := gone(id); err != nil {
			t.Error(err)
		}
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
}

// A resumed implementer keeps the tools its conversation started with, even
// after mcp.json names other servers.
func checkMCPResume(t *testing.T, exe, fixtureExe string) {
	t.Helper()
	g, o, _ := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	dir, err := config.SecretsDir(o.Profile)
	if err != nil {
		t.Fatal(err)
	}
	servers := func(name string) {
		data, _ := json.Marshal(map[string]any{"servers": map[string]config.MCPServer{name: {Command: []string{fixtureExe}}}})
		put(t, filepath.Join(dir, "mcp.json"), string(data))
	}
	servers("spare")
	impl := &script{turns: []codex.Response{reply(call("ask", "question", "ready?")), reply(report("done", "resumed"))}}
	o.Implementer = impl
	// The orchestrator stops after the question, leaving the implementer waiting.
	o.Orchestrator = &script{turns: []codex.Response{reply(spawn("mcp"), call("wait"))}}
	var progress bytes.Buffer
	o.Progress = &progress
	if _, err := run(t.Context(), g.ID, o); err == nil || len(impl.requests) != 1 || toolSpec(impl.requests[0], "mcp__spare__echo") == "" {
		t.Fatalf("first run: %v, %d implementer requests", err, len(impl.requests))
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
	progress.Reset()
	servers("other")
	o.Orchestrator = &script{turns: []codex.Response{reply(call("answer", "piece", "p1", "text", "yes"), call("wait")), reply(propose())}}
	o.Reviewer = &script{turns: []codex.Response{reply(report("done", "pass"))}}
	if res, err := run(t.Context(), g.ID, o); err != nil || res.Reason != "passed" || len(impl.requests) != 2 {
		t.Fatalf("resume: %+v %v, %d implementer requests\n%s", res, err, len(impl.requests), progress.String())
	}
	first, _ := json.Marshal(impl.requests[0].Tools)
	resumed, _ := json.Marshal(impl.requests[1].Tools)
	if !bytes.Equal(first, resumed) {
		t.Fatalf("resumed tools\n%s\nwant\n%s", resumed, first)
	}
}

// While another program holds every srt proxy port, the Task waits for one
// instead of failing, and goes on once they are released.
func checkProxyPortWait(t *testing.T, exe string) {
	t.Helper()
	g, o, _ := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	var held []net.Listener
	for port := 60080; port <= 60089; port++ {
		if l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
			held = append(held, l)
		}
	}
	var once sync.Once
	var released atomic.Bool
	release := func() {
		once.Do(func() {
			released.Store(true)
			for _, l := range held {
				l.Close()
			}
		})
	}
	t.Cleanup(release)
	if len(held) < 2 {
		t.Fatalf("only %d proxy ports free", len(held))
	}
	// ponytail: the wait polls once a second and says nothing, so the ports
	// are released on a timer; the implementer asking first means no wait.
	time.AfterFunc(time.Second, release)
	impl := &script{answer: func(context.Context, codex.Request) (codex.Response, error) {
		if !released.Load() {
			t.Error("implementer ran while every proxy port was held")
		}
		return reply(report("done", "started")), nil
	}}
	o.Orchestrator = &script{turns: []codex.Response{reply(spawn("ports"), call("wait")), reply(propose())}}
	o.Implementer, o.Reviewer = impl, &script{turns: []codex.Response{reply(report("done", "pass"))}}
	var progress bytes.Buffer
	o.Progress = &progress
	if res, err := run(t.Context(), g.ID, o); err != nil || res.Reason != "passed" {
		t.Fatalf("%+v %v\n%s", res, err, progress.String())
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
}

// The build ran on the Task's own cache next to its state folder.
func checkBuildOutput(out string) error {
	lines := strings.Fields(strings.TrimPrefix(out, "exit_code=0\nstdout:\n"))
	if !strings.HasPrefix(out, "exit_code=0") || len(lines) < 2 || !strings.HasPrefix(lines[1], filepath.Join(filepath.Dir(lines[0]), "cache")) {
		return fmt.Errorf("build: %q", out)
	}
	return nil
}

// With a short no_progress_minutes, a command that only waits and one that
// only computes are both stopped, and the model and the decisions say why.
func checkStall(t *testing.T, exe string) {
	t.Helper()
	g, o, _ := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	put(t, filepath.Join(o.Home, "config", "theora.json"), strings.Replace(roleSettings, `"no_progress_minutes":3`, `"no_progress_minutes":0.03`, 1))
	wait := shellLine(`node -e "setTimeout(()=>{},30000)"`, "sleep 30")
	busy := shellLine(`node -e "for(;;){}"`, "while :; do :; done")
	impl := &script{answer: func(_ context.Context, r codex.Request) (codex.Response, error) {
		if callOutput(r, "wait") == "" {
			return reply(shellCall("wait", wait, false), shellCall("busy", busy, false)), nil
		}
		for _, id := range []string{"wait", "busy"} {
			if out := callOutput(r, id); !strings.Contains(out, "stopped=stalled") {
				return codex.Response{}, fmt.Errorf("%s: %q", id, out)
			}
		}
		return reply(report("done", "both stopped")), nil
	}}
	// The orchestrator has nothing to say after the wait, so the Task stops there.
	o.Orchestrator, o.Implementer = &script{turns: []codex.Response{reply(spawn("stall"), call("wait"))}}, impl
	var progress bytes.Buffer
	o.Progress = &progress
	if res, err := run(t.Context(), g.ID, o); err == nil || res.Reason != "all_blocked" || len(impl.requests) != 2 {
		t.Fatalf("%+v %v, requests %d", res, err, len(impl.requests))
	}
	var stopped int
	if err := taskDB(t).QueryRow("select count(*) from decisions where actor='harness' and reason like '%1.8s 동안 출력과 입출력이 늘지 않음'").Scan(&stopped); err != nil || stopped != 2 {
		t.Fatalf("stall decisions %d, %v", stopped, err)
	}
	if !strings.Contains(progress.String(), "harness: 명령을 멈춤: "+wait) || !strings.Contains(progress.String(), "1.8s 동안") {
		t.Fatalf("progress: %s", progress.String())
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
}

// On Windows a profile credential or a Theora home folder the sandbox account
// can read stops the piece, naming the path. Linux hides these paths instead.
func checkReadable(t *testing.T, exe string, expose func(t *testing.T, home, profile string) string) {
	t.Helper()
	g, o, _ := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	path := expose(t, o.Home, o.Profile)
	observer := &script{turns: []codex.Response{reply(spawn("check startup"), call("wait"))}}
	o.Orchestrator = observer
	var progress bytes.Buffer
	o.Progress = &progress
	if _, err := run(t.Context(), g.ID, o); err == nil {
		t.Fatal("unexpected success")
	}
	var piece struct{ Report struct{ Detail string } }
	if err := json.Unmarshal([]byte(output(observer.requests[len(observer.requests)-1], "wait")), &piece); err != nil || !strings.Contains(piece.Report.Detail, "can read protected path "+path) {
		t.Fatalf("wait report: %+v, %v", piece, err)
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
}

func callOutput(r codex.Request, id string) string {
	for _, item := range r.Items {
		if item.Kind == "function_call_output" && item.CallID == id {
			body, _, _ := strings.Cut(item.Output, "\nusage:")
			return body
		}
	}
	return ""
}

func shellCall(id, command string, background bool) codex.Item {
	args, _ := json.Marshal(map[string]any{"command": command, "background": background})
	return codex.Item{Kind: "function_call", CallID: id, Name: "shell", Arguments: string(args)}
}

// srtProbes drives the implementer through the sandbox's observable limits
// before handing the piece to p.
func srtProbes(p *script, secret string) model {
	phase, polls := 0, 0
	var background string
	return func(ctx context.Context, r codex.Request) (codex.Response, error) {
		switch phase {
		case 0:
			var names []string
			for _, spec := range r.Tools {
				names = append(names, spec.Name)
			}
			want := []string{"shell", "shell_output", "shell_stop", "read", "write", "edit", "recall", "report", "ask"}
			for _, server := range []string{"local", "spare"} {
				for _, name := range []string{"child", "die", "echo", "exit", "leave"} {
					want = append(want, "mcp__"+server+"__"+name)
				}
			}
			if !slices.Equal(names, want) {
				return codex.Response{}, fmt.Errorf("implementer tools %q", names)
			}
			phase++
			return reply(
				shellCall("state", shellLine("echo [%OPENAI_API_KEY%] %USERPROFILE% %APPDATA% %LOCALAPPDATA% %TEMP% %GOMODCACHE%", "echo [$OPENAI_API_KEY] $HOME $XDG_CONFIG_HOME $TMPDIR $GOMODCACHE"), false),
				shellCall("outside", shellLine(`echo x>..\outside.txt`, "echo x > ../outside.txt"), false),
				// The credential under the profile the Task was given stays unreadable.
				shellCall("secret", shellLine(`type "`+secret+`"`, "cat '"+secret+"'"), false),
				shellCall("large", shellLine("for /l %i in (1,1,300) do @echo 0123456789012345678901234567890", "seq -w 1 2000"), false),
				shellCall("readonly", shellLine(`mkdir %GOMODCACHE%\ro && echo x>%GOMODCACHE%\ro\f && attrib +r %GOMODCACHE%\ro\f && attrib +r %GOMODCACHE%\ro`, "mkdir -p $GOMODCACHE/ro && echo x > $GOMODCACHE/ro/f && chmod -R a-w $GOMODCACHE/ro"), false),
				shellCall("refused", `node -e "require('net').connect(1,'127.0.0.1').on('error',e=>{console.error(e.message);process.exit(1)})"`, false),
				shellCall("background", shellLine("ping -n 30 127.0.0.1", "while :; do echo tick; sleep 1; done"), true),
				call("mcp__spare__leave"),
				tool("edit", map[string]string{"path": "base", "old": "base", "new": "edited base"}),
			), nil
		case 1:
			if err := checkSRTProbes(r); err != nil {
				return codex.Response{}, err
			}
			background = strings.TrimPrefix(callOutput(r, "background"), "id=")
			phase++
			fallthrough
		case 2:
			// The spare server exits on its own after answering; a later
			// request names it with its last stderr.
			if !strings.Contains(messages(r), "MCP spare:") {
				if polls++; polls > 100 {
					return codex.Response{}, errors.New("MCP exit between calls never reported")
				}
				return reply(tool("read", map[string]string{"path": "base"})), nil
			}
			if !strings.Contains(messages(r), "fixture left between calls") {
				return codex.Response{}, fmt.Errorf("MCP exit notice without stderr tail: %s", messages(r))
			}
			phase++
			return reply(codex.Item{Kind: "function_call", CallID: "poll", Name: "shell_output", Arguments: `{"id":` + background + `}`}), nil
		case 3:
			if out := callOutput(r, "poll"); !strings.HasPrefix(out, "running") || !strings.Contains(out, shellLine("127.0.0.1", "tick")) {
				return codex.Response{}, fmt.Errorf("background output %q", out)
			}
			phase++
			return reply(codex.Item{Kind: "function_call", CallID: "stop", Name: "shell_stop", Arguments: `{"id":` + background + `}`}), nil
		case 4:
			if out := callOutput(r, "stop"); strings.HasPrefix(out, "error:") {
				return codex.Response{}, fmt.Errorf("background stop %q", out)
			}
			phase++
		}
		return p.Complete(ctx, r)
	}
}

func checkSRTProbes(r codex.Request) error {
	stdout, _, _ := strings.Cut(strings.TrimPrefix(callOutput(r, "state"), "exit_code=0\nstdout:\n"), "\nstderr:")
	state := strings.Fields(stdout)
	if len(state) < 5 || state[0] != shellLine("[%OPENAI_API_KEY%]", "[]") || !strings.HasPrefix(filepath.Base(state[1]), "state-") {
		return fmt.Errorf("sandbox environment %q", callOutput(r, "state"))
	}
	workspace := filepath.Dir(state[1])
	for _, path := range state[2 : len(state)-1] {
		if !strings.HasPrefix(path, state[1]) {
			return fmt.Errorf("state path %s outside %s", path, state[1])
		}
	}
	if !strings.HasPrefix(state[len(state)-1], filepath.Join(workspace, "cache")) {
		return fmt.Errorf("module cache %s", state[len(state)-1])
	}
	if out := callOutput(r, "secret"); strings.HasPrefix(out, "exit_code=0") || strings.Contains(out, "test fixture") {
		return fmt.Errorf("profile secret read in the sandbox: %q", out)
	}
	if strings.HasPrefix(callOutput(r, "outside"), "exit_code=0") {
		return fmt.Errorf("write outside the work folder: %q", callOutput(r, "outside"))
	}
	if _, err := os.Stat(filepath.Join(workspace, "outside.txt")); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("outside file: %v", err)
	}
	m := regexp.MustCompile(`truncated: (\d+) bytes; full output in (.+?) \.\.\.\]`).FindStringSubmatch(callOutput(r, "large"))
	if m == nil {
		return fmt.Errorf("large output %q", callOutput(r, "large"))
	}
	if full, err := os.ReadFile(m[2]); err != nil || strconv.Itoa(len(full)) != m[1] {
		return fmt.Errorf("full output %d bytes, want %s: %v", len(full), m[1], err)
	}
	if out := callOutput(r, "readonly"); !strings.HasPrefix(out, "exit_code=0") {
		return fmt.Errorf("read-only cache tree %q", out)
	}
	if out := callOutput(r, "refused"); runtime.GOOS == "windows" && !strings.Contains(out, "Windows sandbox: direct TCP") {
		return fmt.Errorf("network hint %q", out)
	}
	if out := callOutput(r, "edit"); out != "ok" {
		return fmt.Errorf("edit %q", out)
	}
	if out := callOutput(r, "mcp__spare__leave"); !strings.HasPrefix(callOutput(r, "background"), "id=") || out != "leaving" {
		return fmt.Errorf("background %q, leave %q", callOutput(r, "background"), out)
	}
	return nil
}

// A worker that dies under a tool call fails the piece with the reason.
func checkWorkerDeath(t *testing.T, exe, fixtureExe string) {
	t.Helper()
	g, o, _ := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	if err := fileio.EnsurePrivateDirectory(filepath.Join(o.Profile, ".theora")); err != nil {
		t.Fatal(err)
	}
	dir, err := config.SecretsDir(o.Profile)
	if err == nil {
		err = os.MkdirAll(dir, 0700)
	}
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"servers": map[string]config.MCPServer{"spare": {Command: []string{fixtureExe}}}})
	put(t, filepath.Join(dir, "mcp.json"), string(data))
	observer := &script{turns: []codex.Response{reply(spawn("worker death"), call("wait")), reply(propose())}}
	o.Orchestrator = observer
	impl := &script{answer: func(_ context.Context, r codex.Request) (codex.Response, error) {
		if callOutput(r, "mcp__spare__die") == "" {
			return reply(call("mcp__spare__die")), nil
		}
		return reply(report("done", "survived")), nil
	}}
	o.Implementer, o.Reviewer = impl, &script{turns: []codex.Response{reply(report("done", "pass"))}}
	var progress bytes.Buffer
	o.Progress = &progress
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatalf("%+v %v\n%s", res, err, progress.String())
	}
	if out := callOutput(impl.requests[1], "mcp__spare__die"); !strings.HasPrefix(out, "error:") {
		t.Fatalf("tool under a dead worker: %q", out)
	}
	// The piece's own "done" does not hide the dead worker.
	var piece struct {
		Status string
		Report struct{ Detail string }
	}
	if err := json.Unmarshal([]byte(output(observer.requests[1], "wait")), &piece); err != nil || piece.Status != "error" || piece.Report.Detail == "" {
		t.Fatalf("wait report %s: %v", output(observer.requests[1], "wait"), err)
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
}

// The workspace and home are prepared before the first worker starts.
func TestWorkerStartFailure(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	failure := errors.New("worker fixture unavailable")
	o.StartWorker = func(context.Context, string, string, sandbox.Policy, sandbox.Env) (taskloop.Worker, error) {
		return nil, failure
	}
	observer := &script{turns: []codex.Response{reply(spawn("check startup"), call("wait"))}}
	o.Orchestrator = observer
	if _, err := run(t.Context(), g.ID, o); err == nil {
		t.Fatal("unexpected success")
	}
	checkPrivateHome(t, o.Home)
	var piece struct{ Report struct{ Detail string } }
	if err := json.Unmarshal([]byte(output(observer.requests[len(observer.requests)-1], "wait")), &piece); err != nil || !strings.Contains(piece.Report.Detail, failure.Error()) {
		t.Fatalf("wait report: %+v, %v", piece, err)
	}
}

func checkWriteAfterPieceReview(t *testing.T, exe string) {
	t.Helper()
	g, o, p := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	if err := fileio.EnsurePrivateDirectory(filepath.Join(o.Profile, ".theora")); err != nil {
		t.Fatal(err)
	}
	o.Orchestrator = &script{turns: []codex.Response{
		reply(spawn("first write"), call("wait"), call("review", "piece", "p1", "focus", "read result")),
		reply(spawn("write after review"), call("wait"), propose()),
	}}
	p.turns = []codex.Response{
		reply(write("result.txt", "before review"), report("done", "written")),
		reply(tool("read", map[string]string{"path": "result.txt"})),
		reply(report("done", "read result")),
		reply(write("result.txt", "after review"), report("done", "updated")),
		reply(report("done", "accepted")),
	}
	var progress bytes.Buffer
	o.Progress = &progress
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatalf("run: %+v, %v\n%s", res, err, progress.String())
	}
	expectOutput(t, p.requests[2], "read", "before review")
	if got := git(t, g.Repo, "show", res.Commit+":result.txt"); got != "after review" {
		t.Fatalf("write after piece review: %q", got)
	}
}

func prepareSRTHome(t *testing.T, project, home, profile string) string {
	t.Helper()
	bin := filepath.Join(home, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(bin, "theora-worker.exe")
	testdir.Worker(t, exe)
	profileHome := filepath.Join(profile, ".theora")
	if err := fileio.EnsurePrivateDirectory(profileHome); err != nil {
		t.Fatal(err)
	}
	secrets := filepath.Join(profileHome, "secrets")
	if err := os.MkdirAll(secrets, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(secrets, "sentinel"), "test fixture")
	return exe
}

func shellLine(windows, linux string) string {
	if runtime.GOOS == "windows" {
		return windows
	}
	return linux
}
