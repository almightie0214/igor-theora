package goalloop_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/goalloop"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

func (*script) RefreshWindow(context.Context, string, string) (int, int, error) {
	return 1000, 1000, nil
}

func (*script) Window(context.Context, string, string) (int, error) { return 1000, nil }

type script struct {
	turns    []codex.Response
	requests []codex.Request
}

func (s *script) Complete(_ context.Context, req codex.Request) (codex.Response, error) {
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
	dir string
	t   *testing.T
}

func (w worker) Close() error { return nil }
func (w worker) ReadFile(name string, limit int64) ([]byte, error) {
	return os.ReadFile(filepath.Join(w.dir, name))
}
func (w worker) WriteFile(name string, data []byte) error {
	return os.WriteFile(filepath.Join(w.dir, name), data, 0600)
}
func (w worker) Edit(string, string, string) error { return errors.New("unexpected edit") }
func (w worker) Run(ctx context.Context, c sandbox.Command) (sandbox.Result, error) {
	if c.Stall != 3*time.Minute {
		w.t.Fatalf("command %q stall %s", c.Line, c.Stall)
	}
	cmd := exec.CommandContext(ctx, "cmd.exe", "/d", "/c", c.Line)
	cmd.Dir = filepath.Join(w.dir, c.Dir)
	out, err := cmd.CombinedOutput()
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		err = nil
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

func fixture(t *testing.T, root string) (goalloop.Goal, goalloop.Options, *script) {
	t.Helper()
	home := testdir.Home(t)
	profile := os.Getenv("USERPROFILE")
	repo := filepath.Join(root, "target")
	git(t, root, "init", "--template=", "-b", "main", repo)
	for name, data := range map[string]string{"AGENTS.md": "source A\n", "CLAUDE.md": "source C\n", "base": "base", "tracked.tmp": "original"} {
		put(t, filepath.Join(repo, name), data)
	}
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-m", "base")
	g := goalloop.Goal{ID: "sample", Repo: repo, Base: "main", Goal: "요청 원문\nsecond line\n", Checks: []string{"echo test-result"}, Exclude: []string{"large"}, Wheels: 2}
	p := new(script)
	o := goalloop.Options{Stall: 3 * time.Minute, Home: home, Implementer: p, Reviewer: p, StartWorker: func(_ context.Context, _ string, dir string, policy sandbox.Policy, env sandbox.Env) (goalloop.Worker, error) {
		cache := filepath.Join(filepath.Dir(dir), "cache")
		writable := []string{dir, cache}
		if slices.Equal(policy.ReadOnly, []string{dir}) {
			cache = filepath.Join(filepath.Dir(dir), "review-cache")
			writable = []string{cache}
		}
		if !slices.Equal(policy.AllowWrite, append(writable, env.State)) || env.Cache != cache || filepath.Dir(env.State) != filepath.Dir(dir) || !strings.HasPrefix(filepath.Base(env.State), "state-") || !slices.Equal(policy.DenyRead, []string{filepath.Join(profile, ".theora", "secrets")}) || !slices.Equal(policy.Private, []string{filepath.Join(home, "config"), filepath.Join(home, "data"), filepath.Join(home, "projects")}) {
			t.Fatalf("worker policy %+v", policy)
		}
		return worker{dir: dir, t: t}, nil
	}}
	return g, o, p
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

func TestReviewedTreeExport(t *testing.T) {
	root := testdir.New(t)
	g, o, p := fixture(t, root)
	parent := git(t, g.Repo, "rev-parse", "HEAD")
	g.Base = parent
	put(t, filepath.Join(g.Repo, "base"), "later commit")
	git(t, g.Repo, "commit", "-am", "advance source branch")
	put(t, filepath.Join(g.Repo, "base"), "uncommitted")
	long := strings.Repeat("diff evidence\n", 2048) + "end-of-diff\n"
	p.turns = []codex.Response{
		reply(write(".gitignore", "*.tmp\n"), write("new.tmp", "ignored"), write("large", "excluded"), write("patch", long),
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
	// Host environment must never control the harness Git process.
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "init.defaultBranch")
	t.Setenv("GIT_CONFIG_VALUE_0", "invalid branch")
	trace := filepath.Join(root, "trace")
	t.Setenv("GIT_TRACE", trace)
	res, err := goalloop.Run(t.Context(), g, o)
	t.Setenv("GIT_TRACE", "")
	if err != nil || res.Reason != "passed" || res.Wheel != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := os.Stat(trace); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("inherited Git trace: %v", err)
	}
	checkExportedTree(t, g.Repo, res, parent, long)
	checkWorkspaceRemoved(t, progress.String(), o.Home)
	if len(p.requests) != 1 || len(reviewer.requests) != 2 {
		t.Fatalf("implementer/reviewer requests %d/%d", len(p.requests), len(reviewer.requests))
	}
	checkReviewRequests(t, slices.Concat(p.requests, reviewer.requests), g.Goal, long)
	if !strings.Contains(progress.String(), "wheel 1: pass") || evidence(t, res.Dir, "result.json")["commit"] != res.Commit {
		t.Fatal("missing progress or result")
	}
	events := json.NewDecoder(strings.NewReader(get(t, res.Dir, "events.jsonl")))
	counts := map[string]int{}
	for {
		var e struct{ Event string }
		err := events.Decode(&e)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		counts[e.Event]++
	}
	if !maps.Equal(counts, map[string]int{"wheel_start": 1, "wheel_verdict": 1, "model_request": 3, "model_response": 3, "function_call": 13, "function_call_output": 13, "snapshot": 13, "check": 1}) {
		t.Fatal(counts)
	}
}

func checkExportedTree(t *testing.T, repo string, res goalloop.Result, parent, long string) {
	t.Helper()
	if got := git(t, repo, "rev-parse", res.Branch+"^"); got != parent {
		t.Fatal(got)
	}
	if got := git(t, filepath.Join(res.Dir, "export"), "rev-parse", "HEAD"); got != res.Commit {
		t.Fatalf("export HEAD %s, published %s", got, res.Commit)
	}
	if got := git(t, repo, "show", res.Branch+":patch"); got != strings.TrimSpace(long) {
		t.Fatal("wrong exported patch")
	}
	if got := git(t, repo, "show", res.Branch+":bytes.raw"); got != "a\r\nb" {
		t.Fatalf("raw bytes %q", got)
	}
	if got := git(t, repo, "show", res.Branch+":base"); got != "base" || get(t, repo, "base") != "uncommitted" {
		t.Fatal("wrong base or source checkout changed")
	}
	names := strings.Fields(git(t, repo, "ls-tree", "-r", "--name-only", res.Branch))
	for _, n := range []string{"large", "new.tmp", "tracked.tmp", "forbidden"} {
		if slices.Contains(names, n) {
			t.Fatalf("unexpected export %q", n)
		}
	}
}

func checkReviewRequests(t *testing.T, requests []codex.Request, goal, long string) {
	t.Helper()
	first, review := requests[0], requests[1]
	if !strings.Contains(messages(first), "# AGENTS.md\nsource A\n# CLAUDE.md\nsource C\n# Goal\n"+goal) {
		t.Fatalf("implementer input %+v", first)
	}
	prompt := messages(review)
	if first.RunID == review.RunID || !strings.Contains(prompt, strings.ReplaceAll(strings.TrimSuffix(long, "\n"), "\n", "\n+")) || !strings.Contains(prompt, "test-result") || !strings.Contains(prompt, goal) || strings.Contains(prompt, "private interpretation") {
		t.Fatal("incomplete or shared reviewer context")
	}
	if out := messages(requests[2]); strings.Count(out, "error: review is read-only") != 2 || !strings.Contains(out, "exit_code=0\nstdout:\nbase") {
		t.Fatal("unexpected reviewer tool results")
	}
}

func TestChangedReviewSnapshot(t *testing.T) {
	g, o, p := fixture(t, testdir.New(t))
	// The fixture worker has no OS sandbox. A change must still stop export.
	p.turns = []codex.Response{
		reply(write("result", "candidate"), report("done", "ready")),
		reply(tool("shell", map[string]string{"command": "echo changed>result"}), report("done", "accepted")),
	}
	res, err := goalloop.Run(t.Context(), g, o)
	if err == nil || !strings.Contains(err.Error(), "reviewed snapshot changed during review") || res.Commit != "" {
		t.Fatalf("changed snapshot: %+v, %v", res, err)
	}
}

func TestWheelDecisions(t *testing.T) {
	done := report("done", "implementer summary")
	pass := reply(report("done", "accepted"))
	reject := reply(report("blocked", "criterion A missing"))
	once := reply(write("work", "one"), done)
	twice := reply(write("work", "two"), done)
	overflow := codex.Response{Status: "failed", ErrorCode: "context_length_exceeded"}
	for _, tc := range []struct {
		name, command, reason, nextInput string
		wheels, endWheel                 int
		responses                        []codex.Response
	}{
		{"check retry", "if not exist fixed (echo needs-fix & exit /b 7)", "passed", "needs-fix", 2, 2, []codex.Response{once, reply(write("fixed", "yes"), done), pass}},
		{"review retry", "", "passed", "criterion A missing", 2, 2, []codex.Response{once, reject, twice, pass}},
		{"question", "", "question", "", 2, 1, []codex.Response{reply(report("question", "which format?"))}},
		{"blocked", "", "blocked", "", 2, 1, []codex.Response{reply(report("blocked", "missing input"))}},
		{"wheel limit", "", "wheel_limit", "", 1, 1, []codex.Response{once, reject}},
		{"unchanged", "", "no_progress", "", 3, 1, []codex.Response{reply(done), pass}},
		{"repeated failure", "echo reproducible & exit /b 1", "no_progress", "reproducible", 3, 2, []codex.Response{once, twice}},
		{"session idle", "", "no_progress", "", 1, 1, []codex.Response{reply(), reply(), reply()}},
		{"provider error", "", "error", "", 2, 1, nil},
		{"context continuation", "", "passed", "context_full", 1, 1, []codex.Response{reply(write("work", "one")), overflow, overflow, reply(done), pass}},
		{"review context continuation", "", "passed", "context_full", 1, 1, []codex.Response{once, overflow, pass}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, o, p := fixture(t, testdir.New(t))
			g.Wheels = tc.wheels
			if tc.command != "" {
				g.Checks = []string{tc.command}
			}
			p.turns = tc.responses
			var progress bytes.Buffer
			o.Progress = &progress
			res, err := goalloop.Run(t.Context(), g, o)
			if (err == nil) != (tc.reason == "passed") || res.Reason != tc.reason || res.Wheel != tc.endWheel || len(p.turns) != 0 {
				t.Fatalf("%+v, %v, %d unused replies", res, err, len(p.turns))
			}
			if evidence(t, res.Dir, "result.json")["reason"] != tc.reason {
				t.Fatal("stop reason missing")
			}
			checkWorkspaceRemoved(t, progress.String(), o.Home)
			store := filepath.Join(filepath.Dir(filepath.Dir(res.Dir)), "internal.git")
			git(t, store, "rev-parse", "--verify", snapshotRef(g.ID, res.Dir))
			if err != nil && git(t, g.Repo, "branch", "--list", "theora/*") != "" {
				t.Fatal("published on stop")
			}
			checkWheelRequests(t, p.requests, tc.nextInput)
			checkTranscripts(t, res.Dir, p.requests)
			if tc.name == "check retry" {
				h := get(t, res.Dir, "wheel-001.json")
				for _, str := range []string{"needs-fix", "exit /b 7", "implementer summary", `"Path": "work"`} {
					if !strings.Contains(h, str) {
						t.Fatal(h)
					}
				}
			}
		})
	}
}

func checkWheelRequests(t *testing.T, requests []codex.Request, nextInput string) {
	t.Helper()
	if nextInput != "" {
		found := false
		for _, req := range requests {
			if strings.Contains(messages(req), "# Handoff\n") && strings.Contains(messages(req), nextInput) {
				found = true
			}
		}
		if !found {
			t.Fatal("missing next session evidence", nextInput)
		}
	}
}

func TestExistingOutputBranch(t *testing.T) {
	g, o, p := fixture(t, testdir.New(t))
	parent := git(t, g.Repo, "rev-parse", "HEAD")
	git(t, g.Repo, "branch", "theora/sample")
	p.turns = []codex.Response{reply(write("new", "candidate"), report("done", "ready")), reply(report("done", "pass"))}
	res, err := goalloop.Run(t.Context(), g, o)
	if err == nil || res.Reason != "error" || git(t, g.Repo, "rev-parse", "theora/sample") != parent {
		t.Fatalf("existing branch: %+v, %v", res, err)
	}
}

func TestWorkspaceCleanupFailure(t *testing.T) {
	g, o, p := fixture(t, testdir.New(t))
	p.turns = []codex.Response{reply(write("result", "candidate"), report("done", "ready")), reply(report("done", "pass"))}
	start := o.StartWorker
	var locked string
	o.StartWorker = func(ctx context.Context, exe, dir string, policy sandbox.Policy, env sandbox.Env) (goalloop.Worker, error) {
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
	res, err := goalloop.Run(t.Context(), g, o)
	if err != nil || res.Reason != "passed" || res.Branch != "theora/"+g.ID || git(t, g.Repo, "rev-parse", res.Branch) != res.Commit {
		t.Fatalf("export: %+v, %v", res, err)
	}
	saved := evidence(t, res.Dir, "result.json")
	if !strings.Contains(res.CleanupError, locked) || !strings.Contains(progress.String(), res.CleanupError) ||
		saved["cleanup_error"] != res.CleanupError || saved["reason"] != res.Reason || saved["branch"] != res.Branch {
		t.Fatalf("cleanup failure: %+v\n%s", saved, progress.String())
	}
}

func TestWorkspaceParentUnavailable(t *testing.T) {
	g, o, p := fixture(t, testdir.New(t))
	parent := filepath.Join(o.Home, "theora-work")
	put(t, parent, "occupied")
	res, err := goalloop.Run(t.Context(), g, o)
	if err == nil || !strings.Contains(err.Error(), parent) || res.Dir != "" || len(p.requests) != 0 || get(t, o.Home, "theora-work") != "occupied" {
		t.Fatalf("workspace setup: %+v, %v", res, err)
	}
}

func TestLoadGoal(t *testing.T) {
	dir := testdir.New(t)
	path := filepath.Join(dir, "goal.json")
	put(t, path, `{"id":"a-2","repo":"repo","base":"main","goal":"line\n","wheels":1}`)
	g, err := goalloop.Load(path)
	if err != nil || g.Repo != filepath.Join(dir, "repo") || g.Goal != "line\n" {
		t.Fatalf("%+v %v", g, err)
	}
	for _, id := range []string{"../elsewhere", "x:y", ""} {
		put(t, path, fmt.Sprintf(`{"id":%q,"repo":"repo","base":"main","goal":"x","wheels":1}`, id))
		if _, err := goalloop.Load(path); err == nil {
			t.Fatalf("accepted id %q", id)
		}
	}
}

func checkReviewImage(t *testing.T, req codex.Request, want []byte) {
	t.Helper()
	last := req.Items[len(req.Items)-1]
	if len(last.Images) != 1 || last.Images[0].Mime != "image/png" || !bytes.Equal(last.Images[0].Data, want) {
		t.Fatal("reviewer did not receive the worker image")
	}
}

func TestGoalWithSRT(t *testing.T) {
	if _, err := exec.LookPath("srt.cmd"); err != nil {
		t.Skip("srt.cmd unavailable")
	}
	project, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := testdir.New(t)
	t.Setenv("TEMP", root)
	t.Setenv("TMP", root)
	g, o, p := fixture(t, root)
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(g.Repo, "pixel.png"), picture.String())
	git(t, g.Repo, "add", "pixel.png")
	git(t, g.Repo, "commit", "-m", "image fixture")

	o.StartWorker = nil
	var progress bytes.Buffer
	o.Progress = &progress
	o.WorkerExe = prepareSRTHome(t, project, o.Home)
	g.Checks = []string{"git init && git add result.txt && git -c user.name=Fixture -c user.email=test@localhost commit -m fixture && git status --short", "if not exist result.txt exit /b 1", "echo checked>check-output", `echo %GOCACHE:\=/%`}
	p.turns = []codex.Response{
		reply(write("result.txt", "from worker"), report("done", "implemented")),
		reply(tool("shell", map[string]string{"command": "echo changed>result.txt"}),
			tool("shell", map[string]string{"command": "findstr worker result.txt"}),
			tool("read", map[string]string{"path": "result.txt"}), tool("read", map[string]string{"path": "pixel.png"})),
		reply(report("done", "read result")),
	}
	res, err := goalloop.Run(t.Context(), g, o)
	if err != nil {
		t.Fatalf("run: %+v, %v\n%s", res, err, progress.String())
	}
	dir := checkWorkspaceRemoved(t, progress.String(), o.Home)
	t.Logf("removed workspace %s", dir)
	checkHomeDACL(t, o.Home)
	checkReviewImage(t, p.requests[2], picture.Bytes())
	output := messages(p.requests[2])
	if !strings.Contains(messages(p.requests[1]), filepath.ToSlash(filepath.Join(dir, "cache", "go-build"))) || !strings.Contains(messages(p.requests[1]), "+checked") ||
		!strings.Contains(output, "exit_code=1\n") || !strings.Contains(output, "exit_code=0\nstdout:\nfrom worker") ||
		git(t, g.Repo, "show", res.Branch+":result.txt") != "from worker" ||
		git(t, g.Repo, "show", res.Branch+":check-output") != "checked" {
		t.Fatal("missing cache, reviewer shell output, or worker result")
	}
	t.Run("inherited home", func(t *testing.T) {
		inherited := testdir.New(t)
		for _, name := range []string{"config", "data", "projects"} {
			if err := os.Mkdir(filepath.Join(inherited, name), 0700); err != nil {
				t.Fatal(err)
			}
		}
		o.Home = inherited
		before := len(p.requests)
		_, err := goalloop.Run(t.Context(), g, o)
		if err == nil || !strings.Contains(err.Error(), filepath.Join(inherited, "config")) || len(p.requests) != before {
			t.Fatalf("inherited home: %v, %d new provider requests", err, len(p.requests)-before)
		}
	})
}

func checkTranscripts(t *testing.T, dir string, requests []codex.Request) {
	t.Helper()
	runs := map[string]bool{}
	for _, r := range requests {
		runs[r.RunID] = true
	}
	files, err := filepath.Glob(filepath.Join(dir, "transcript-*-*.jsonl"))
	if err != nil || len(files) != len(runs) {
		t.Fatalf("transcripts %v, sessions %d, error %v", files, len(runs), err)
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(data, []byte(`"name":"recall"`)) && !bytes.Contains(data, []byte(`"Name":"recall"`)) {
			t.Fatalf("missing recall in %s: %v", path, err)
		}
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
