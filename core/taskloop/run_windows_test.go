package taskloop_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

func (*script) RefreshWindow(context.Context, string, string) (int, int, error) {
	return 1000, 1000, nil
}

func (*script) Window(context.Context, string, string) (int, error) { return 1000, nil }

type script struct {
	mu       sync.Mutex
	turns    []codex.Response
	requests []codex.Request
}

func (s *script) Complete(_ context.Context, req codex.Request) (codex.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	req.Items = slices.Clone(req.Items)
	s.requests = append(s.requests, req)
	if len(s.turns) == 0 {
		return codex.Response{}, errors.New("no scripted response left")
	}
	response := s.turns[0]
	s.turns = s.turns[1:]
	return response, nil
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
	cmd := exec.CommandContext(ctx, "cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /v:off /s /c "` + c.Line + `"`}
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
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=NUL", "GIT_CONFIG_NOSYSTEM=1")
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

func fixture(t *testing.T, root string) (taskloop.Task, taskloop.Options, *script) {
	t.Helper()
	home := testdir.Home(t)
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	profile := os.Getenv("USERPROFILE")
	repo := filepath.Join(root, "target")
	git(t, root, "init", "--template=", "-b", "main", repo)
	for name, data := range map[string]string{"AGENTS.md": "source A\n", "CLAUDE.md": "source C\n", "base": "base", "tracked.tmp": "original", ".gitignore": "*.tmp\n", "theora.gate.json": `{"prepare":[],"checks":["echo test-result"]}`} {
		put(t, filepath.Join(repo, name), data)
	}
	git(t, repo, "add", "-f", ".")
	git(t, repo, "commit", "-m", "base")
	g := taskloop.Task{ID: "sample", Repo: repo, Base: "main", Outcome: "요청 원문", Criteria: []gate.Criterion{{Text: "작업 결과를 확인", Verify: "review"}}, OutOfScope: []string{"범위 밖"}, Constraints: []string{"제약 조건"}, DenyRead: []string{filepath.Join(root, "private")}, Exclude: []string{"large"}}
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	p := new(script)
	o := taskloop.Options{Store: db, Orchestrator: &script{turns: []codex.Response{pieceCycle(), pieceCycle()}}, Stall: 3 * time.Minute, Home: home, Implementer: p, Reviewer: p, StartWorker: func(_ context.Context, _ string, dir string, policy sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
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
	addTask(t, g, o)
	return g, o, p
}

func addTask(t *testing.T, g taskloop.Task, o taskloop.Options) {
	t.Helper()
	if _, err := taskloop.Add(t.Context(), g, o.Store); err != nil {
		t.Fatal(err)
	}
}

func setChecks(t *testing.T, repo string, commands ...string) {
	t.Helper()
	data, err := json.Marshal(map[string][]string{"prepare": {}, "checks": commands})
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
	p.turns = []codex.Response{
		reply(write(".gitignore", "patch\n"), write("new.tmp", "ignored"), write("large", "excluded"), write("patch", long),
			write(".gitattributes", "*.raw text eol=lf\n"), write("bytes.raw", "a\r\nb\r\n"),
			write(".git/config", "invalid git config"), report("done", "private interpretation")),
	}
	reviewer := &script{}
	o.Reviewer = reviewer
	reviewer.turns = []codex.Response{
		reply(tool("read", map[string]string{"path": "base"}), write("forbidden", "x"),
			tool("edit", map[string]string{"path": "base", "old": "base", "new": "bad"}),
			tool("shell", map[string]string{"command": "findstr base base"})),
		reply(report("done", "verified the result")),
	}
	var progress bytes.Buffer
	o.Progress = &progress
	// Internal Git must ignore the host environment when preparing the candidate.
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_0", "Host checkout")
	res, err := taskloop.Run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || res.Round != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	checkLandedTree(t, g.Repo, res, parent, long)
	checkWorkspaceRemoved(t, progress.String(), o.Home)
	if len(p.requests) != 1 || len(reviewer.requests) != 2 {
		t.Fatalf("implementer/reviewer requests %d/%d", len(p.requests), len(reviewer.requests))
	}
	checkReviewRequests(t, slices.Concat(p.requests, reviewer.requests), g.Outcome, long)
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
	for _, n := range []string{"large", "new.tmp", "tracked.tmp", "forbidden"} {
		if slices.Contains(names, n) {
			t.Fatalf("unexpected export %q", n)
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

func TestWorkspaceCleanupFailure(t *testing.T) {
	g, o, p := fixture(t, testdir.New(t))
	p.turns = []codex.Response{reply(write("result", "candidate"), report("done", "ready")), reply(report("done", "pass"))}
	start := o.StartWorker
	var locked string
	o.StartWorker = func(ctx context.Context, exe, dir string, policy sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
		if locked == "" {
			locked = filepath.Join(env.Cache, "held-open")
			f, err := os.Create(locked)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { f.Close() })
		}
		return start(ctx, exe, dir, policy, env)
	}
	var progress bytes.Buffer
	o.Progress = &progress
	res, err := taskloop.Run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || git(t, g.Repo, "rev-parse", g.Base) != res.Commit {
		t.Fatalf("export: %+v, %v", res, err)
	}
	saved := evidence(t, res.Dir, "result.json")
	if !strings.Contains(res.CleanupError, locked) || !strings.Contains(progress.String(), res.CleanupError) ||
		saved["cleanup_error"] != res.CleanupError || saved["reason"] != res.Reason || saved["commit"] != res.Commit {
		t.Fatalf("cleanup failure: %+v\n%s", saved, progress.String())
	}
}

func TestWorkspaceParentUnavailable(t *testing.T) {
	g, o, p := fixture(t, testdir.New(t))
	parent := filepath.Join(o.Home, "theora-work")
	put(t, parent, "occupied")
	res, err := taskloop.Run(t.Context(), g.ID, o)
	if err == nil || !strings.Contains(err.Error(), parent) || res.Dir != "" || len(p.requests) != 0 || get(t, o.Home, "theora-work") != "occupied" {
		t.Fatalf("workspace setup: %+v, %v", res, err)
	}
}

func TestTaskSRTCleanupFailure(t *testing.T) {
	for _, name := range []string{"decision saved", "decision failed"} {
		t.Run(name, func(t *testing.T) {
			root := testdir.New(t)
			g, o, p := fixture(t, root)
			put(t, filepath.Join(root, "srt.cmd"), "")
			t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
			p.turns = []codex.Response{reply(write("result", "ready"), report("done", "ready")), reply(report("done", "pass"))}
			db := taskDB(t)
			if name == "decision failed" {
				_, err := db.Exec(`CREATE TRIGGER refuse_cleanup BEFORE INSERT ON decisions WHEN NEW.situation='srt 기록 정리'
					BEGIN SELECT RAISE(FAIL, 'cleanup decision unavailable'); END`)
				if err != nil {
					t.Fatal(err)
				}
			}
			var progress bytes.Buffer
			o.Progress = &progress
			res, err := taskloop.Run(t.Context(), g.ID, o)
			if err != nil || res.Reason != "passed" || res.Commit == "" || !strings.Contains(progress.String(), "srt-win.exe") {
				t.Fatalf("cleanup: %+v, %v\n%s", res, err, progress.String())
			}
			checkWorkspaceRemoved(t, progress.String(), o.Home)
			if name == "decision failed" {
				if !strings.Contains(res.CleanupError, "cleanup decision unavailable") || !strings.Contains(res.CleanupError, "srt-win.exe") {
					t.Fatal("missing cleanup errors:", res.CleanupError)
				}
				return
			}
			var reason string
			err = db.QueryRow("SELECT reason FROM decisions WHERE task_id=? AND kind='decision' AND actor='harness' AND situation='srt 기록 정리'", g.ID).Scan(&reason)
			if err != nil || res.CleanupError != "" || !strings.Contains(reason, "srt-win.exe") || !strings.Contains(progress.String(), reason) {
				t.Fatalf("cleanup decision: %q, %v, cleanup_error=%q", reason, err, res.CleanupError)
			}
		})
	}
}

func TestLoadTask(t *testing.T) {
	dir := testdir.New(t)
	path := filepath.Join(dir, "task.json")
	valid := map[string]any{"id": "a-2", "repo": "repo", "base": "main", "outcome": "line\n", "criteria": []map[string]string{{"text": "does work", "verify": "auto"}}}
	check := func(spec map[string]any) (taskloop.Task, error) {
		data, err := json.Marshal(spec)
		if err != nil {
			t.Fatal(err)
		}
		put(t, path, string(data))
		return taskloop.Load(path)
	}
	g, err := check(valid)
	if err != nil || g.Repo != filepath.Join(dir, "repo") || g.Outcome != "line\n" {
		t.Fatalf("%+v %v", g, err)
	}
	withBudget := maps.Clone(valid)
	withBudget["tokens"] = 11
	if _, err := check(withBudget); err == nil || !strings.Contains(err.Error(), `unknown field "tokens"`) {
		t.Fatalf("Task with tokens: %v", err)
	}
	for _, tc := range []struct {
		key   string
		value any
	}{
		{"id", "../elsewhere"}, {"id", ""}, {"repo", " "}, {"base", ""}, {"outcome", " "}, {"criteria", []any{}}, {"criteria", []map[string]string{{"text": " ", "verify": "auto"}}}, {"criteria", []map[string]string{{"text": "a", "verify": "manual"}}}, {"tokens", -1}, {"deny_read", []string{"relative"}}, {"rounds", 1}, {"task", "old"}, {"mode", "off"}, {"unknown", 42},
	} {
		spec := maps.Clone(valid)
		spec[tc.key] = tc.value
		if _, err := check(spec); err == nil {
			t.Errorf("accepted %s=%v", tc.key, tc.value)
		}
	}
}

func TestTaskWithSRT(t *testing.T) {
	if _, err := exec.LookPath("srt.cmd"); err != nil {
		t.Fatal("srt.cmd unavailable:", err)
	}
	project, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := testdir.New(t)
	t.Setenv("TEMP", root)
	t.Setenv("TMP", root)
	g, o, p := fixture(t, root)
	o.StartWorker = nil
	var progress bytes.Buffer
	o.Progress = &progress
	o.WorkerExe = prepareSRTHome(t, project, o.Home)
	configureSRTMCP(t, project, &o, p)
	put(t, filepath.Join(g.Repo, "profile.tmp"), "original\r\n")
	setChecks(t, g.Repo, `if exist "%GOCACHE%\implementer-marker" exit /b 2`, "if exist build.tmp exit /b 3", "findstr /x original profile.tmp", "git init && git add result.txt && git -c user.name=Fixture -c user.email=test@localhost commit -m fixture && git status --short", "if not exist result.txt exit /b 1", "echo checked>check-output", `echo %GOCACHE:\=/%`)
	p.turns = []codex.Response{
		reply(tool("shell", map[string]string{"command": `echo written>"%GOCACHE%\implementer-marker"`}), write("build.tmp", "ignored"), write("profile.tmp", "changed"), write("result.txt", "from worker"), report("done", "implemented")),
		reply(tool("shell", map[string]string{"command": "echo changed>result.txt"}),
			tool("shell", map[string]string{"command": "findstr worker result.txt"}),
			tool("read", map[string]string{"path": "check-output"})),
		reply(report("done", "read result")),
	}
	res, err := taskloop.Run(t.Context(), g.ID, o)
	if err != nil {
		t.Fatalf("run: %+v, %v\n%s", res, err, progress.String())
	}
	dir := checkWorkspaceRemoved(t, progress.String(), o.Home)
	t.Logf("removed workspace %s", dir)
	if roots := testdir.KeptRoots(t, dir); len(roots) != 0 {
		t.Fatalf("Task left kept roots: %v", roots)
	}
	requireMCPFailure(t, progress.String(), "missing-mcp-fixture.exe")
	checkMCPStderr(t, progress.String())
	if toolSpec(p.requests[1], "mcp__local__echo") != "" {
		t.Fatal("reviewer received MCP")
	}
	checkHomeDACL(t, o.Home)
	reviewOutput := messages(p.requests[2])
	if strings.Contains(messages(p.requests[1]), filepath.ToSlash(filepath.Join(dir, "cache", "go-build"))) || !strings.Contains(messages(p.requests[1]), "/go-build") || !strings.Contains(reviewOutput, "checked") ||
		!strings.Contains(reviewOutput, "exit_code=1\n") || !strings.Contains(reviewOutput, "exit_code=0\nstdout:\nfrom worker") ||
		git(t, g.Repo, "show", res.Commit+":result.txt") != "from worker" ||
		strings.Contains(git(t, g.Repo, "ls-tree", "--name-only", res.Commit), "check-output") {
		t.Fatal("missing cache, reviewer shell output, or worker result")
	}
	t.Run("write after piece review", func(t *testing.T) { checkWriteAfterPieceReview(t, o.WorkerExe) })
	t.Run("inherited home", func(t *testing.T) {
		inherited := testdir.New(t)
		for _, name := range []string{"config", "data", "projects"} {
			if err := os.Mkdir(filepath.Join(inherited, name), 0700); err != nil {
				t.Fatal(err)
			}
		}
		o.Home = inherited
		o.Store, err = store.Open(inherited)
		if err != nil {
			t.Fatal(err)
		}
		defer o.Store.Close()
		addTask(t, g, o)
		before := len(p.requests)
		observer := &script{turns: []codex.Response{reply(spawn("check isolation"), call("wait"))}}
		o.Orchestrator = observer
		_, err = taskloop.Run(t.Context(), g.ID, o)
		if err == nil || len(p.requests) != before || len(observer.requests) != 2 {
			t.Fatalf("inherited home: %v (worker calls %d, coordinator calls %d)", err, len(p.requests)-before, len(observer.requests))
		}
		var piece struct{ Report struct{ Detail string } }
		if err := json.Unmarshal([]byte(output(observer.requests[1], "wait")), &piece); err != nil || !strings.Contains(piece.Report.Detail, filepath.Join(inherited, "config")) {
			t.Fatalf("inherited home: %v, %d new provider requests", err, len(p.requests)-before)
		}
	})
}

func checkWriteAfterPieceReview(t *testing.T, exe string) {
	t.Helper()
	g, o, p := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	if err := fileio.EnsurePrivateDirectory(filepath.Join(os.Getenv("USERPROFILE"), ".theora")); err != nil {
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
	res, err := taskloop.Run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || len(p.requests) != 5 {
		t.Fatalf("run: %+v, %v\n%s", res, err, progress.String())
	}
	expectOutput(t, p.requests[2], "read", "before review")
	if got := git(t, g.Repo, "show", res.Commit+":result.txt"); got != "after review" {
		t.Fatalf("write after piece review: %q", got)
	}
}

func checkHomeDACL(t *testing.T, home string) {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	want, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")(A;OICI;FA;;;SY)")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"config", "data", "projects"} {
		sd, err := windows.GetNamedSecurityInfo(filepath.Join(home, name), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		if sd.String() != want.String() {
			t.Errorf("%s DACL = %s, want %s", name, sd, want)
		}
	}
}

func prepareSRTHome(t *testing.T, project, home string) string {
	t.Helper()
	bin := filepath.Join(home, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(bin, "theora-worker.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", exe, "./cmd/theora-worker")
	build.Dir = project
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build worker: %v: %s", err, out)
	}
	profileHome := filepath.Join(os.Getenv("USERPROFILE"), ".theora")
	if err := fileio.EnsurePrivateDirectory(profileHome); err != nil {
		t.Fatal(err)
	}
	secrets := filepath.Join(profileHome, "secrets")
	if err := os.MkdirAll(secrets, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(secrets, "sentinel"), "test fixture")
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return exe
}
