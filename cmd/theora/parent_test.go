package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type parentClock struct {
	clock
	at    time.Time
	waits []time.Duration
}

func (c *parentClock) Now() time.Time { return c.at }
func (c *parentClock) Wait(ctx context.Context, d time.Duration) error {
	c.waits = append(c.waits, d)
	c.at = c.at.Add(d)
	return ctx.Err()
}

var childBuilds = struct {
	sync.Mutex
	paths map[string]string
}{paths: make(map[string]string)}

func clearChildBuilds() error {
	childBuilds.Lock()
	defer childBuilds.Unlock()
	var err error
	for _, binary := range childBuilds.paths {
		err = errors.Join(err, os.RemoveAll(filepath.Dir(binary)))
	}
	return err
}

func buildChild(t *testing.T, source string) string {
	childBuilds.Lock()
	defer childBuilds.Unlock()
	if binary, ok := childBuilds.paths[source]; ok {
		return binary
	}
	dir, err := os.MkdirTemp("", "theora-child-")
	if err != nil {
		t.Fatal(err)
	}
	built := false
	defer func() {
		if !built {
			if err := os.RemoveAll(dir); err != nil {
				t.Error(err)
			}
		}
	}()
	path := filepath.Join(dir, "child.go")
	writeTestFile(t, path, source)
	binary := filepath.Join(dir, "child.exe")
	cmd := exec.Command("go", "build", "-o", binary, path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build child: %v %s", err, out)
	}
	childBuilds.paths[source] = binary
	built = true
	return binary
}

func parentTestOptions(binary string, out, stderr io.Writer) parentOptions {
	return parentOptions{support: func(context.Context, string) (executionSupport, error) {
		return executionSupport{Parent: 1, Child: 1}, nil
	}, ui: &parentUIOptions{address: "http://127.0.0.1:0", start: func(string, string, string, string) (int, func() error, error) {
		return 0, func() error { return nil }, nil
	}}, binary: binary, stdin: strings.NewReader("console input"), stdout: out, stderr: stderr,
		clock: &parentClock{at: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}, once: engine.MaestroOnce,
		logger: slog.New(slog.NewTextHandler(stderr, nil))}
}

func runtimeChild(t *testing.T, project, binary string) string {
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(project, ".theora", "runtime", "child.exe")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunParentSwitchesBinaryOnExit3(t *testing.T) {
	t.Parallel()
	next := buildChild(t, `package main
import("fmt";"io";"os")
func main(){b,_:=io.ReadAll(os.Stdin);fmt.Printf("new %s %q",b,os.Args[1:]);fmt.Fprint(os.Stderr,"new stderr")}`)
	dir := t.TempDir()
	next = runtimeChild(t, dir, next)
	path := filepath.Join(dir, ".theora", "runtime", "next")
	first := buildChild(t, fmt.Sprintf(`package main
import("fmt";"os";"path/filepath")
func main(){os.MkdirAll(filepath.Dir(%q),0700);os.WriteFile(%q,[]byte(%q),0600);fmt.Fprint(os.Stderr,"old stderr");os.Exit(3)}`, path, path, next))
	var out, stderr bytes.Buffer
	opts := parentTestOptions(first, &out, &stderr)
	inputPath := filepath.Join(dir, "input")
	writeTestFile(t, inputPath, "console input")
	input, err := os.Open(inputPath)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	opts.stdin = input
	args := []string{"run", "--child", "--project", dir}
	code, err := runParent(context.Background(), config.Default(dir, ""), args, opts)
	if err != nil || code != 0 {
		t.Fatalf("parent: %d %v", code, err)
	}
	if !strings.Contains(out.String(), "new console input") || !strings.Contains(out.String(), `"run" "--child" "--project"`) {
		t.Fatalf("console/args: %s", &out)
	}
	if stderr.String() != "old stderrnew stderr" {
		t.Fatalf("stderr not forwarded: %q", &stderr)
	}
	state, err := readRunState(dir)
	if err != nil || !strings.Contains(string(state["parent"]), `"restarts":1,"last_exit":0`) {
		t.Fatalf("state: %s %v", state, err)
	}
	if len(opts.clock.(*parentClock).waits) != 0 {
		t.Fatal("binary switch delayed")
	}
}

func TestParentRelaunchesAfterHalt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	binary := runtimePath(dir, "self.exe")
	writeTestFile(t, binary, "executable fixture")
	opts := parentTestOptions(binary, io.Discard, io.Discard)
	calls := 0
	opts.launch = func(path string, args []string, opts parentOptions, tail *childStderr) (int, error) {
		calls++
		if path != binary {
			t.Fatalf("relaunch %q, want %q", path, binary)
		}
		if calls == 1 {
			return runChild(context.Background(), dir, &engine.ErrRestartInto{Binary: binary})
		}
		return 0, nil
	}
	code, err := runParent(context.Background(), config.Default(dir, ""), []string{"run", "--child"}, opts)
	if code != 0 || err != nil || calls != 2 {
		t.Fatal(code, err, calls)
	}
	if len(opts.clock.(*parentClock).waits) != 0 {
		t.Fatal("halt counted as failure", opts.clock.(*parentClock).waits)
	}
	state, err := readRunState(dir)
	if err != nil || !strings.Contains(string(state["parent"]), `"restarts":1,"last_exit":0`) {
		t.Fatal(state, err)
	}
}

func TestRunParentReturnsToPreviousBinary(t *testing.T) {
	t.Parallel()
	for _, exit := range []int{1, 2} {
		t.Run(fmt.Sprint(exit), func(t *testing.T) {
			next := buildChild(t, fmt.Sprintf(`package main
import "os"
func main(){os.Exit(%d)}`, exit))
			dir, _ := projectStore(t) // Automatic replacement of a prepared contract-0 project.
			next = runtimeChild(t, dir, next)
			path := filepath.Join(dir, ".theora", "runtime", "next")
			first := buildChild(t, fmt.Sprintf(`package main
import("fmt";"os";"path/filepath")
func main(){if _,e:=os.Stat(%q);e==nil{fmt.Print("old returned");return};os.MkdirAll(filepath.Dir(%q),0700);os.WriteFile(%q,[]byte(%q),0600);os.Exit(3)}`, path, path, path, next))
			var out, stderr bytes.Buffer
			opts := parentTestOptions(first, &out, &stderr)
			opts.launch = launchChild
			code, err := superviseChildren(context.Background(), config.Default(dir, ""), []string{"run", "--child"}, opts)
			if code != 0 || err != nil || out.String() != "old returned" || !strings.Contains(stderr.String(), "WARN") {
				t.Fatalf("rollback: %d %v %s %s", code, err, &out, &stderr)
			}
		})
	}
}

func parentMaestroDeps(t *testing.T, dir string, script tellScript) (config.Config, engine.Deps) {
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	seedTask(t, s)
	seedRun(t, s, "implement", 1)
	repo, err := gitops.Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	role := engine.Role{Provider: "codex", Model: "maestro", ContextTokens: 166667}
	return cfg, engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: script, Clock: clock{}, Limits: engineLimits(cfg),
		Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role}, ProjectPath: dir, Branch: "main", RoleContractsDir: cfg.Project.RoleContracts,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestRunParentAsksMaestroAfterThreeFailures(t *testing.T) {
	t.Parallel()
	binary := buildChild(t, `package main
import("fmt";"os";"strings")
func main(){fmt.Fprint(os.Stderr,"discard-prefix"+strings.Repeat("x",65530)+"fatal!");os.Exit(1)}`)
	dir := gitProject(t)
	remote := t.TempDir()
	gitTest(t, remote, "init", "--bare")
	gitTest(t, dir, "remote", "add", "fixture", remote)
	gitTest(t, dir, "push", "-u", "fixture", "main")
	calls := 0
	script := tellScript(func(_ context.Context, req codex.Request) (codex.Response, error) {
		calls++
		packet := req.Items[0].Text
		if !strings.Contains(packet, "# Engine failure") || !strings.Contains(packet, "fatal!") || strings.Contains(packet, "discard-prefix") {
			t.Errorf("bad packet tail")
		}
		action, args := "restart", `{}`
		if calls == 2 {
			action, args = "escalate", `{"reason":"human decision"}`
		}
		return codex.Response{Status: "completed", Items: []codex.Item{{Kind: "function_call", CallID: action, Name: action, Arguments: args}}}, nil
	})
	cfg, deps := parentMaestroDeps(t, dir, script)
	var stderr bytes.Buffer
	opts := parentTestOptions(binary, io.Discard, &stderr)
	opts.deps = func(context.Context, config.Config, *slog.Logger) (engine.Deps, func() error, error) {
		state, err := readRunState(dir)
		deps.ParentState = state["parent"]
		return deps, func() error { return nil }, err
	}
	queries := 0
	opts.once = func(ctx context.Context, d engine.Deps, trigger engine.Trigger) error {
		queries++
		if !reflect.DeepEqual(trigger.Task, graph.TaskRef{GoalID: "g", ID: "t"}) || !reflect.DeepEqual(trigger.Exits, []int{1, 1, 1}) || len(trigger.Stderr) != 65536 {
			t.Errorf("trigger: %+v", trigger)
		}
		return engine.MaestroOnce(ctx, d, trigger)
	}
	code, err := runParent(context.Background(), cfg, []string{"run", "--child"}, opts)
	if code != 1 || err == nil || !strings.Contains(err.Error(), "human decision") || calls != 2 || queries != 2 {
		t.Fatalf("parent: %d %v calls=%d queries=%d", code, err, calls, queries)
	}
	if len(opts.clock.(*parentClock).waits) != 4 {
		t.Fatalf("waits: %v", opts.clock.(*parentClock).waits)
	}
	runs, err := deps.Store.MaestroRuns(context.Background(), graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil || len(runs) != 2 || !strings.Contains(runs[0].Result, `"action":"restart"`) || !strings.Contains(runs[1].Result, `"action":"escalate"`) {
		t.Fatalf("results: %+v %v", runs, err)
	}
	state, err := readRunState(dir)
	if err != nil || !strings.Contains(string(state["parent"]), `"last_exit":1`) {
		t.Fatalf("parent observation: %v %v", state, err)
	}
}

func TestRunParentQueryLimitsAndFailure(t *testing.T) {
	t.Parallel()
	binary := buildChild(t, `package main
import "os"
func main(){os.Exit(1)}`)
	for _, mode := range []string{"hourly", "provider", "no-run"} {
		t.Run(mode, func(t *testing.T) {
			dir := gitProject(t)
			cfg, deps := parentMaestroDeps(t, dir, tellScript(func(context.Context, codex.Request) (codex.Response, error) {
				return codex.Response{}, errors.New("unused")
			}))
			var stderr bytes.Buffer
			opts := parentTestOptions(binary, io.Discard, &stderr)
			opts.deps = func(context.Context, config.Config, *slog.Logger) (engine.Deps, func() error, error) {
				return deps, func() error { return nil }, nil
			}
			calls := 0
			opts.once = func(context.Context, engine.Deps, engine.Trigger) error {
				calls++
				if mode == "provider" {
					return errors.New("provider down")
				}
				return &engine.ErrMaestroResult{Action: "restart"}
			}
			if mode == "no-run" {
				empty, err := store.Open(filepath.Join(t.TempDir(), "empty.sqlite3"))
				if err != nil {
					t.Fatal(err)
				}
				defer empty.Close()
				deps.Store = empty
			}
			code, err := runParent(context.Background(), cfg, []string{"run", "--child"}, opts)
			want := 2
			if mode == "provider" {
				want = 1
			}
			if mode == "no-run" {
				want = 0
			}
			if code != 1 || err == nil || calls != want {
				t.Fatalf("%s: %d %v calls=%d", mode, code, err, calls)
			}
		})
	}
}

func TestRunParentCancellationWaitsForChild(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	started, finish := filepath.Join(dir, "started"), filepath.Join(dir, "finish")
	binary := buildChild(t, fmt.Sprintf(`package main
import("fmt";"os";"time")
func main(){os.WriteFile(%q,[]byte("started"),0600);tick:=time.NewTicker(time.Millisecond);defer tick.Stop();for range tick.C {if _,err:=os.Stat(%q);err==nil{fmt.Print("child ended");os.Exit(1)}}}`, started, finish))
	var out, stderr bytes.Buffer
	opts := parentTestOptions(binary, &out, &stderr)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() {
		code, err := runParent(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts)
		if err != nil {
			t.Error(err)
		}
		done <- code
	}()
	timeout := time.NewTimer(30 * time.Second)
	defer timeout.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	waiting := true
	for waiting {
		select {
		case <-timeout.C:
			t.Fatal("child never started")
		case <-tick.C:
			_, err := os.Stat(started)
			waiting = err != nil
		}
	}
	cancel()
	select {
	case code := <-done:
		t.Fatalf("parent did not wait: %d", code)
	default:
	}
	writeTestFile(t, finish, "finish")
	select {
	case code := <-done:
		if code != 0 || out.String() != "child ended" {
			t.Fatalf("exit: %d %s", code, &out)
		}
	case <-timeout.C:
		t.Fatal("parent never finished")
	}
	if len(opts.clock.(*parentClock).waits) != 0 {
		t.Fatal("canceled parent scheduled a retry")
	}
}

func TestRunChildWritesNextAndExit3(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	binary := filepath.Join(dir, "new child.exe")
	code, err := runChild(context.Background(), dir, fmt.Errorf("engine stopped: %w", &engine.ErrRestartInto{Binary: binary}))
	if code != 3 || err != nil {
		t.Fatalf("child: %d %v", code, err)
	}
	next := filepath.Join(dir, ".theora", "runtime", "next")
	data, err := os.ReadFile(next)
	if err != nil || string(data) != binary {
		t.Fatalf("next: %q %v", data, err)
	}
	writeTestFile(t, next, "not a binary path")
	code, err = runChild(context.Background(), dir, &engine.ErrRestartInto{Binary: binary})
	if code != 3 || err != nil {
		t.Fatalf("replace next: %d %v", code, err)
	}
	blocked := t.TempDir()
	writeTestFile(t, filepath.Join(blocked, ".theora"), "file")
	code, err = runChild(context.Background(), blocked, &engine.ErrRestartInto{Binary: binary})
	if code != 1 || err == nil {
		t.Fatalf("cannot publish next: %d %v", code, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	code, err = runChild(ctx, dir, context.Canceled)
	if code != 0 || err != nil {
		t.Fatalf("canceled child: %d %v", code, err)
	}
	code, err = runChild(context.Background(), dir, errRunGateInvalid)
	if code != 2 || !errors.Is(err, errRunGateInvalid) {
		t.Fatalf("configuration: %d %v", code, err)
	}
	code, err = runChild(context.Background(), dir, errors.New("panic"))
	if code != 1 || err == nil {
		t.Fatalf("failure: %d %v", code, err)
	}
}

func TestRunChildArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"run"}, {"run", "--project", "project"}, {"--project", "run", "run"}, {"--", "run"}} {
		cwd := t.TempDir()
		a, err := parseArguments(args, cwd)
		if err != nil {
			t.Fatal(err)
		}
		child, err := parseArguments(a.childArgs, cwd)
		if err != nil || !child.child || child.command != "run" || child.project != a.project {
			t.Fatalf("args %v => %v %+v %v", args, a.childArgs, child, err)
		}
	}
	for _, args := range [][]string{{"status", "--child"}, {"run", "--child=false"}} {
		if _, err := parseArguments(args, t.TempDir()); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	_, err := parseArguments(nil, t.TempDir())
	if err == nil || strings.Contains(err.Error(), "--child") {
		t.Fatalf("hidden child usage: %v", err)
	}
}

func TestParentWritesRunControlAtStart(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		flags []string
		want  store.RunControl
		code  int
	}{
		{"default", nil, store.RunControl{Mode: store.ControlStopped}, 0},
		{"start", []string{"--start"}, store.RunControl{Mode: store.ControlStopped}, 0},
		{"until", []string{"--until", "g/t"}, store.RunControl{}, 2},
		{"goal", []string{"--until=g"}, store.RunControl{}, 2},
		{"both", []string{"--start", "--until", "g/t"}, store.RunControl{}, 2},
		{"missing goal", []string{"--until", "missing"}, store.RunControl{}, 2},
		{"missing task", []string{"--until", "g/missing"}, store.RunControl{}, 2},
		{"finished target", []string{"--until", "g/t"}, store.RunControl{}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, s := projectStore(t)
			seedTask(t, s)
			ctx := context.Background()
			if tc.name == "finished target" {
				if _, err := s.CloseGoal(ctx, "g", "finished", "human"); err != nil {
					t.Fatal(err)
				}
			}
			before := store.RunControl{Mode: store.ControlDraining}
			if _, err := s.SetRunControl(ctx, before, nil); err != nil {
				t.Fatal(err)
			}
			if err := writeRuntimeSignal(dir, "halt"); err != nil {
				t.Fatal(err)
			}
			opts := parentTestOptions("unused", io.Discard, io.Discard)
			calls := 0
			opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
				calls++
				got, err := s.RunControl(ctx)
				if err != nil || got != tc.want {
					t.Fatal(got, err, tc.want)
				}
				if _, err := os.Stat(runtimePath(dir, "halt")); !os.IsNotExist(err) {
					t.Fatal("halt remained", err)
				}
				return 0, nil
			}
			code, err := runParent(ctx, config.Default(dir, ""), append([]string{"run", "--child"}, tc.flags...), opts)
			if code != tc.code || (err != nil) != (tc.code != 0) {
				t.Fatal(code, err)
			}
			wantCalls := 1
			if tc.code != 0 {
				wantCalls = 0
			}
			if calls != wantCalls {
				t.Fatal("launch count", calls, wantCalls)
			}
			if tc.code != 0 {
				got, err := s.RunControl(ctx)
				if err != nil || got != before {
					t.Fatal("invalid input changed control", got, err)
				}
			}
		})
	}
	t.Run("restart", testParentControlRestart)
	t.Run("store failure", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, ".theora", "data", "core.sqlite3"), "not SQLite")
		opts := parentTestOptions("unused", io.Discard, io.Discard)
		opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
			t.Error("launched with bad store")
			return 0, nil
		}
		code, err := runParent(context.Background(), config.Default(dir, ""), []string{"run"}, opts)
		if code != 1 || err == nil {
			t.Fatal(code, err)
		}
	})
}

func testParentControlRestart(t *testing.T) {
	for _, exit := range []int{1, 3} {
		t.Run(fmt.Sprint(exit), func(t *testing.T) {
			dir, s := projectStore(t)
			ctx := context.Background()
			binary := runtimePath(dir, "child.exe")
			writeTestFile(t, binary, "binary fixture")
			opts := parentTestOptions(binary, io.Discard, io.Discard)
			calls := 0
			opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
				calls++
				got, err := s.RunControl(ctx)
				want := store.RunControl{Mode: store.ControlStopped}
				if calls > 1 {
					want.Mode = store.ControlRunning
				}
				if err != nil || got != want {
					t.Fatal("child control", calls, got, err)
				}
				if calls == 1 {
					if _, err := s.SetRunControl(ctx, store.RunControl{Mode: store.ControlRunning}, nil); err != nil {
						t.Fatal(err)
					}
					if exit == 3 {
						return runChild(ctx, dir, &engine.ErrRestartInto{Binary: binary})
					}
					return 1, errors.New("child failed")
				}
				return 0, nil
			}
			code, err := runParent(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts)
			if code != 0 || err != nil || calls != 2 {
				t.Fatal(code, err, calls)
			}
			got, err := s.RunControl(ctx)
			if err != nil || got != (store.RunControl{Mode: store.ControlRunning}) {
				t.Fatal("durable control", got, err)
			}
		})
	}
}

func TestParentFailureWindowAndTaskSelection(t *testing.T) {
	t.Parallel()
	f := parentFailures{}
	now := time.Now()
	f.add(now, 1)
	f.add(now.Add(11*time.Minute), 2)
	f.add(now.Add(12*time.Minute), 1)
	if !reflect.DeepEqual(f.exits, []int{2, 1}) {
		t.Fatalf("window: %+v", f)
	}
	_, s := projectStore(t)
	ref := seedTask(t, s)
	first := seedRun(t, s, "implement", 1)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"other","title":"other","spec":"spec","tasks":[{"id":"new","title":"new","spec":"spec","touches":["new.txt"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	second, err := s.StartRun(ctx, store.Run{GoalID: "other", TaskID: "new", Stage: "implement", Attempt: 1, Round: 1, StartedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	other := graph.TaskRef{GoalID: "other", ID: "new"}
	got, err := parentTask(ctx, s)
	if err != nil || !reflect.DeepEqual(got, other) {
		t.Fatalf("newest open: %+v %v", got, err)
	}
	if err := s.FinishRun(ctx, second, "failed", graph.InternalError, `{}`, store.Usage{}, now); err != nil {
		t.Fatal(err)
	}
	got, err = parentTask(ctx, s)
	if err != nil || !reflect.DeepEqual(got, ref) {
		t.Fatalf("open preferred: %+v %v", got, err)
	}
	if err := s.FinishRun(ctx, first, "failed", graph.InternalError, `{}`, store.Usage{}, now); err != nil {
		t.Fatal(err)
	}
	got, err = parentTask(ctx, s)
	if err != nil || !reflect.DeepEqual(got, other) {
		t.Fatalf("latest fallback: %+v %v", got, err)
	}
}

func TestExecutionTwoProjects(t *testing.T) {
	log := parentContractEvidence(t)
	ctx := context.Background()
	home := t.TempDir()
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	for _, project := range []string{a, b} {
		setEndpointContract(t, project, 0)
		opts := parentTestOptions("fixture", io.Discard, io.Discard)
		opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) { return 0, nil }
		if code, err := runParent(ctx, config.Default(project, ""), []string{"run"}, opts); code != 0 || err != nil {
			t.Fatal(code, err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	sources := consoleProjectSources(a).Sources
	ids := map[string]string{"A": sources[0].ID, "B": sources[1].ID}
	readyConsoleExecution(t, a)
	readyConsoleExecution(t, b)
	control := newConsoleControl(ctx, a, "127.0.0.1:1", newConsoleSignals())
	h := uiHandlerControl(sa, a, "127.0.0.1:1234", "127.0.0.1:1", nil, control)
	fa, fb := newExecutionScene(t, a, sa), newExecutionScene(t, b, sb)
	seedExecutionScene(t, fa, "g2", []string{"later"}, nil)
	seedExecutionScene(t, fa, "g5", []string{"first", "peer", "next", "last"}, []graph.Edge{{GoalID: "g5", From: "first", To: "next"}, {GoalID: "g5", From: "first", To: "last"}})
	seedExecutionScene(t, fb, "g2", []string{"later"}, nil)
	command := func(f *executionScene, name, scope, action, target string) {
		executionSceneCommand(t, h, ids[name], f.store, scope, action, target)
	}
	command(fa, "A", "goal", "start", "g5")
	command(fa, "A", "project", "start", "")
	ca, da := startComparisonChild(t, fa.deps)
	defer func() {
		if ca != nil {
			stopComparisonChild(t, ca, da)
		}
	}()
	first, later, order := testExecutionDispatch(t, fa)
	selectedConsoleExecution(t, sb)
	log("S02: runnable G5 and older G2 queued together; both G5 jobs dispatched before G2; independent G2 filled released slot")
	later = testExecutionSameID(t, fa, fb, later, func(name, scope, action, target string) {
		f := fa
		if name == "B" {
			f = fb
		}
		command(f, name, scope, action, target)
	})
	log("S12: simultaneous A/B g2/later; A stop/start canceled only A; B provider and durable open run ID stayed active")
	command(fa, "A", "goal", "stop", "g5")
	paused := fa.status(t, "g5/first", graph.Paused)
	executionOrder(t, fa, "g5/first", order)
	if later.ctx.Err() != nil || paused.Attempt != 1 {
		t.Fatal("Goal stop affected another Goal", paused, later.ctx.Err())
	}
	for _, id := range []string{"next", "last"} {
		fa.status(t, "g5/"+id, graph.Pending)
	}
	command(fa, "A", "goal", "start", "g5")
	continued := fa.call(t, "g5/first", "implementer")
	executionOrder(t, fa, "g5/first", order)
	log("S03: G5 first_request_order=%d unchanged through stop/start while G2 kept running", order)
	if !strings.Contains(fmt.Sprint(continued.request.Items), "Restart") {
		t.Fatal("continued conversation not consumed")
	}
	fa.finishTask(t, continued)
	next := fa.call(t, "g5/next", "implementer")
	fa.finishTask(t, later)
	fa.finishTask(t, next)
	fa.finishTask(t, fa.call(t, "g5/last", "implementer"))
	ref := graph.TaskRef{GoalID: "g5", ID: "first"}
	runs, err := sa.Runs(ctx, ref, nil)
	if err != nil || len(runs) < 4 {
		t.Fatal(runs, err)
	}
	for _, run := range runs {
		if run.Attempt != 1 {
			t.Fatal("stop spent attempt", run)
		}
	}
	if first.ctx.Err() == nil {
		t.Fatal("stopped provider still active")
	}
	log("S04/S06: Goal stop joined only G5, same attempt/worktree conversation continued; completion released dependencies")
	// The completed dispatch scenario owns no active jobs. Give registration its
	// own child lifetime, rather than spending its bounded context on earlier Git.
	stopComparisonChild(t, ca, da)
	ca, da = startComparisonChild(t, fa.deps)
	testExecutionRegistrations(t, fa, func(scope, action, target string) { command(fa, "A", scope, action, target) }, func() {
		stopComparisonChild(t, ca, da)
		ca, da = startComparisonChild(t, fa.deps)
	})
	// A is now stopped; do not leave an idle child to expire during B's stages.
	stopComparisonChild(t, ca, da)
	ca = nil
	testExecutionStages(t, fb, func(scope, action, target string) { command(fb, "B", scope, action, target) })
	log("S05/S07: implement, gate, review, merge stop/start and publication precedence verified against real Git")
	log("S08/S09/S10/S11: stop intent, registration inheritance, replacement preservation, task stop then Goal start verified")
	testExecutionIsolation(t, fb, func(scope, action, target string) { command(fb, "B", scope, action, target) })
	log("S12: project controls did not cancel comparison or designer; comparison-only stop remained reachable")
}

func seedExecutionScene(t *testing.T, f *executionScene, goal string, ids []string, edges []graph.Edge) {
	var tasks []graph.Task
	for _, id := range ids {
		tasks = append(tasks, graph.Task{GoalID: goal, ID: id, Title: id, Spec: "Write " + goal + "-" + id + ".txt", Status: graph.Pending, Touches: []string{goal + "-" + id + ".txt"}})
	}
	if err := f.store.AddGoal(context.Background(), graph.Goal{ID: goal, Title: goal, Spec: goal}, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func executionSceneCommand(t *testing.T, h http.Handler, id string, s *store.Store, scope, action, target string) {
	c, err := s.ExecutionControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	body := executionBody(id, scope, action, target, c.Generation)
	if action == "auto" {
		body = strings.TrimSuffix(body, "}") + `,"enabled":true}`
	}
	out := projectRequest(h, "POST", "/execution", "application/json", body)
	if out.Code != 200 {
		t.Fatal("execution command", scope, action, target, out.Code, out.Body)
	}
}

func testExecutionRegistrations(t *testing.T, f *executionScene, command func(string, string, string), replace func()) {
	ctx := context.Background()
	command("project", "stop", "")
	seedExecutionScene(t, f, "new", []string{"one"}, nil)
	state, err := f.store.TaskExecution(ctx, graph.TaskRef{GoalID: "new", ID: "one"})
	if err != nil || state.Selected {
		t.Fatal("registration started stopped project", state, err)
	}
	command("project", "start", "")
	seedExecutionScene(t, f, "off", []string{"one"}, nil)
	command("project", "auto", "")
	off, err := f.store.TaskExecution(ctx, graph.TaskRef{GoalID: "off", ID: "one"})
	if err != nil || off.Selected {
		t.Fatal("auto selected existing registration", off, err)
	}
	one := f.call(t, "new/one", "implementer")
	command("goal", "stop", "new")
	f.status(t, "new/one", graph.Paused)
	data := `{"id":"new","title":"new","spec":"new","tasks":[{"id":"one","title":"one","spec":"Write new-one.txt","touches":["new-one.txt"]},{"id":"two","title":"two","spec":"Write new-two.txt","touches":["new-two.txt"],"deps":["one"]}]}`
	if _, err := f.store.UpdateGoal(ctx, []byte(data), "human"); err != nil {
		t.Fatal(err)
	}
	state, err = f.store.TaskExecution(ctx, graph.TaskRef{GoalID: "new", ID: "two"})
	if err != nil || !state.Selected {
		t.Fatal("auto did not select new task in stopped Goal", state, err)
	}
	prior, err := f.store.TaskExecution(ctx, graph.TaskRef{GoalID: "new", ID: "one"})
	if err != nil || prior.Selected {
		t.Fatal("registration restarted stopped prerequisite", prior, err)
	}
	f.status(t, "new/two", graph.Pending)
	command("goal", "start", "new")
	continued := f.call(t, "new/one", "implementer")
	f.finishTask(t, continued)
	two := f.call(t, "new/two", "implementer")
	command("task", "stop", "new/two")
	f.status(t, "new/two", graph.Paused)
	if one.ctx.Err() == nil {
		t.Fatal("Goal stop left first provider running")
	}
	f.status(t, "new/one", graph.Done)
	before, err := f.store.TaskExecution(ctx, graph.TaskRef{GoalID: "new", ID: "two"})
	if err != nil {
		t.Fatal(err)
	}
	replace()
	after, err := f.store.TaskExecution(ctx, graph.TaskRef{GoalID: "new", ID: "two"})
	if err != nil || before != after {
		t.Fatal("child replacement changed selection", before, after, err)
	}
	f.status(t, "new/two", graph.Paused)
	command("goal", "start", "new")
	two = f.call(t, "new/two", "implementer")
	f.finishTask(t, two)
	checkExecutionAutoRegistration(t, f, command)
}

func checkExecutionAutoRegistration(t *testing.T, f *executionScene, command func(string, string, string)) {
	ctx := context.Background()
	seedExecutionScene(t, f, "auto", []string{"one"}, nil)
	auto := f.call(t, "auto/one", "implementer")
	command("project", "stop", "")
	f.status(t, "auto/one", graph.Paused)
	if auto.ctx.Err() == nil {
		t.Fatal("project stop left provider running")
	}
	seedExecutionScene(t, f, "after-stop", []string{"one"}, nil)
	state, err := f.store.TaskExecution(ctx, graph.TaskRef{GoalID: "after-stop", ID: "one"})
	control, readErr := f.store.ExecutionControl(ctx)
	if err != nil || readErr != nil || state.Selected || control.AutoStart {
		t.Fatal("project stop did not disable new registration", state, control, err, readErr)
	}
}

func testExecutionStages(t *testing.T, f *executionScene, command func(string, string, string)) {
	for _, stage := range []string{"implement", "gate", "review", "merge", "published"} {
		seedExecutionScene(t, f, stage, []string{"one"}, nil)
		block := &executionBlock{entered: make(chan struct{}), publish: stage == "published"}
		deps := f.deps
		if stage == "gate" {
			deps.Gate = executionGate{block: block}
		}
		if stage == "merge" || stage == "published" {
			deps.Git = executionGit{Git: deps.Git, block: block}
		}
		cancel, done := startComparisonChild(t, deps)
		command("task", "start", stage+"/one")
		call := enterExecutionStage(t, f, stage, block)
		command("task", "stop", stage+"/one")
		if stage == "review" {
			command("task", "start", stage+"/one")
			close(call.finish)
			f.finishPending(t, stage+"/one")
		} else if stage == "published" {
			f.status(t, stage+"/one", graph.Done)
		} else {
			task := f.status(t, stage+"/one", graph.Paused)
			if task.Attempt != 1 {
				t.Fatal("stop spent attempt", task)
			}
			checkExecutionAssets(t, f, stage+"/one")
			if stage == "implement" {
				command("project", "start", "")
			} else {
				command("task", "start", stage+"/one")
			}
			f.finishPending(t, stage+"/one")
		}
		checkExecutionHistory(t, f, stage+"/one")
		stopComparisonChild(t, cancel, done)
	}
	command("project", "stop", "")
}

func enterExecutionStage(t *testing.T, f *executionScene, stage string, block *executionBlock) executionCall {
	call := f.call(t, stage+"/one", "implementer")
	if stage == "implement" {
		return call
	}
	close(call.finish)
	if stage != "gate" {
		call = f.call(t, stage+"/one", "reviewer")
		if stage == "review" {
			return call
		}
		close(call.finish)
	}
	select {
	case <-block.entered:
	case <-time.After(45 * time.Second):
		t.Fatal("stage cutpoint missing", stage)
	}
	return call
}

func testExecutionIsolation(t *testing.T, f *executionScene, command func(string, string, string)) {
	ctx := context.Background()
	base, _, err := f.deps.Git.BranchHead(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	goal := "theora-compare-isolation"
	meta, err := json.Marshal(map[string]any{"source": "source/one", "pair": 1, "base": base, "arm": "a", "role": f.deps.Roles.Implementer})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.AddGoal(ctx, graph.Goal{ID: goal, Title: "compare", Spec: "compare"}, []graph.Task{{GoalID: goal, ID: "one", Title: "one", Spec: "Compare", Status: graph.Pending, Touches: []string{goal + "-one.txt"}, Compare: string(meta)}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.SetGoalStopped(ctx, goal, false); err != nil {
		t.Fatal(err)
	}
	deps := f.deps
	deps.Roles.Designer = deps.Roles.Implementer
	writeTestFile(t, filepath.Join(f.project, ".theora", "roles", "designer", "agent.md"), strings.Repeat("Discuss designs and save drafts before replying. ", 100))
	if _, _, err := f.store.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "Discuss independently"}, (clock{}).Now()); err != nil {
		t.Fatal(err)
	}
	cancel, done := startComparisonChild(t, deps)
	defer stopComparisonChild(t, cancel, done)
	comparison := f.call(t, goal+"/one", "implementer")
	design := f.call(t, "design", "designer")
	command("project", "start", "")
	command("project", "stop", "")
	if comparison.ctx.Err() != nil {
		t.Fatal("normal control canceled comparison")
	}
	if _, err := f.store.SetGoalStopped(ctx, goal, true); err != nil {
		t.Fatal(err)
	}
	state, err := f.store.TaskExecution(ctx, graph.TaskRef{GoalID: goal, ID: "one", Isolated: true})
	if err != nil || state.Selected {
		t.Fatal("comparison-only stop did not clear selection", state, err)
	}
	f.finishTask(t, comparison)
	if design.ctx.Err() != nil {
		t.Fatal("project control canceled independent designer")
	}
}
