package taskloop_test

import (
	"bytes"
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
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

var template, workerPath string

// TestMain builds the host worker and commits a reusable project before starting the package tests.
func TestMain(m *testing.M) {
	dir, err := testdir.Temp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := func() int {
		if err := testdir.IsolateTools(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		template = filepath.Join(dir, "template")
		workerPath = filepath.Join(dir, "theora-worker")
		if runtime.GOOS == "windows" {
			workerPath += ".exe"
		}
		if err := testdir.Seed(template, map[string]string{"base.txt": "base\n", ".gitignore": "*.local\n", "theora.gate.json": `{"prepare":[],"checks":[{"run":"echo ready"}]}`}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		build := exec.Command("go", "build", "-o", workerPath, "../../cmd/theora-worker")
		if out, err := build.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "worker: %v: %s", err, out)
			return 1
		}
		return m.Run()
	}()
	if err := fileio.RemoveAll(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

type answer func(*http.Request, codex.Request) (codex.Response, error)
type taskFixture struct {
	t                   *testing.T
	root                string
	task                taskloop.Task
	opts                taskloop.Options
	log                 bytes.Buffer
	coord, impl, review answer
}

const settings = `{"no_progress_minutes":3,"roles":{"orchestrator":[{"provider":"codex","model":"planner","effort":"low","context_window":1000}],"implementer":[{"provider":"codex","model":"author","effort":"low","context_window":1000}],"reviewer":[{"provider":"codex","model":"review","effort":"low","context_window":1000}]}}`

// newTask prepares an isolated project, home, user profile, host worker and HTTP model for a Task.
func newTask(t *testing.T) *taskFixture {
	t.Helper()
	f := &taskFixture{t: t, root: testdir.New(t)}
	home, profile := testdir.Home(t)
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	f.task = taskloop.Task{Repo: filepath.Join(f.root, "project"), Base: "main", Outcome: "Publish the requested document", Criteria: []gate.Criterion{{Text: "The requested document is present", Verify: "review"}}}
	f.gitAt(f.root, "clone", "--local", template, f.task.Repo)
	f.git("remote", "remove", "origin")
	f.opts = taskloop.Options{Home: home, Profile: profile, Store: db, WorkerExe: workerPath, Progress: &f.log,
		StartWorker: func(ctx context.Context, exe, dir string, _ sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
			return sandbox.StartHost(ctx, exe, dir, env.State)
		}}
	if err := fileio.EnsurePrivateDirectory(filepath.Join(home, "config")); err != nil {
		t.Fatal(err)
	}
	testdir.Write(t, filepath.Join(home, "config", "theora.json"), settings)
	testdir.Write(t, filepath.Join(profile, ".theora", "secrets", "codex-auth.json"), `{"provider":"codex","api_key":"sk-fictional-test-account"}`)
	f.coord = turns(respond(call("spawn", "description", "write the document"), call("wait"), call("propose_done", "reason", "document ready")))
	f.impl = turns(respond(write("document.txt", "ready"), done()))
	f.review = func(*http.Request, codex.Request) (codex.Response, error) {
		return respond(call("report", "findings", []any{})), nil
	}
	f.opts.Client = testdir.Model(t, func(r *http.Request, q codex.Request) (codex.Response, error) {
		switch q.Model {
		case "planner":
			return f.coord(r, q)
		case "author":
			return f.impl(r, q)
		case "review":
			return f.review(r, q)
		}
		return codex.Response{}, fmt.Errorf("unexpected model %q", q.Model)
	})
	return f
}

// gitAt runs a Git operation in one fixture repository.
func (f *taskFixture) gitAt(dir string, args ...string) string {
	f.t.Helper()
	out, err := testdir.Git(dir, args...)
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

// git runs a Git operation in the project checkout.
func (f *taskFixture) git(args ...string) string { f.t.Helper(); return f.gitAt(f.task.Repo, args...) }

// file reads a file from the project checkout.
func (f *taskFixture) file(name string) string {
	f.t.Helper()
	b, e := os.ReadFile(filepath.Join(f.task.Repo, name))
	if e != nil {
		f.t.Fatal(e)
	}
	return string(b)
}

// register adds the specification through the same entry point as the task add command.
func (f *taskFixture) register() {
	f.t.Helper()
	if _, err := taskloop.Add(f.t.Context(), &f.task, f.opts.Store); err != nil {
		f.t.Fatal(err)
	}
}

// run starts or resumes this Task through the CLI run entry point.
func (f *taskFixture) run() error {
	if f.task.ID == "" {
		f.register()
	}
	return taskloop.Run(f.t.Context(), f.task.ID, f.opts)
}

// finish runs the Task and reports its progress if it fails.
func (f *taskFixture) finish() {
	f.t.Helper()
	if err := f.run(); err != nil {
		f.t.Fatalf("run: %v\n%s", err, f.log.String())
	}
}

// result reads result.json from the directory printed by the run command.
func (f *taskFixture) result() taskloop.Result {
	f.t.Helper()
	for _, line := range slices.Backward(strings.Split(strings.TrimSpace(f.log.String()), "\n")) {
		_, tail, ok := strings.Cut(line, " (")
		dir, closed := strings.CutSuffix(tail, ")")
		if !ok || !closed || !filepath.IsAbs(dir) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, "result.json"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			f.t.Fatal(err)
		}
		var v taskloop.Result
		if err := json.Unmarshal(data, &v); err != nil {
			f.t.Fatal(err)
		}
		return v
	}
	f.t.Fatalf("no result in %s", f.log.String())
	return taskloop.Result{}
}

// remote attaches an isolated local bare repository as the project origin.
func (f *taskFixture) remote() string {
	f.t.Helper()
	remote := filepath.Join(f.root, "origin.git")
	f.gitAt(f.root, "clone", "--bare", f.task.Repo, remote)
	f.git("remote", "add", "origin", remote)
	return remote
}

// call builds a tool request for a scripted Task role.
var call = testdir.TaskCall

// respond groups output items into a single provider reply.
var respond = testdir.TaskReply

// write asks the worker to write a project file.
func write(path, content string) codex.Item { return call("write", "path", path, "content", content) }

// done reports completion of an implementation piece.
func done() codex.Item { return call("report", "status", "done", "summary", "document ready") }

// turns serves a finite sequence of model responses and refuses unexpected further requests.
func turns(replies ...codex.Response) answer {
	var index atomic.Int64
	return func(_ *http.Request, _ codex.Request) (codex.Response, error) {
		n := int(index.Add(1)) - 1
		if n >= len(replies) {
			return codex.Response{}, &testdir.HTTPError{Status: 400, Body: `{"error":{"message":"unexpected additional fixture request"}}`}
		}
		return replies[n], nil
	}
}
