package taskloop_test

import (
	"bytes"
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
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

var template, workerPath, cliPath string

// TestMain builds the CLI and host worker and commits a reusable project before starting the package tests.
func TestMain(m *testing.M) {
	testdir.TaskMain()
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
		cliPath = filepath.Join(dir, "theora")
		workerPath = filepath.Join(dir, "theora-worker")
		if runtime.GOOS == "windows" {
			cliPath += ".exe"
			workerPath += ".exe"
		}
		if err := testdir.Seed(template, map[string]string{"base.txt": "base\n", ".gitignore": "*.local\n", "theora.gate.json": `{"prepare":[],"checks":[{"run":"echo ready"}]}`}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		build := exec.Command("go", "build", "-o", dir+string(os.PathSeparator), "../../cmd/theora", "../../cmd/theora-worker")
		if out, err := build.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "build: %v: %s", err, out)
			return 1
		}
		return m.Run()
	}()
	if err := testdir.RemoveInstallation(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

type taskFixture struct {
	t                   *testing.T
	root, server        string
	task                taskloop.Task
	opts                taskloop.Options
	log                 bytes.Buffer
	coord, impl, review testdir.Answer
}

const settings = `{"no_progress_minutes":3,"roles":{"orchestrator":[{"provider":"openai","model":"planner","effort":"low","context_window":1000}],"implementer":[{"provider":"openai","model":"author","effort":"low","context_window":1000}],"reviewer":[{"provider":"openai","model":"review","effort":"low","context_window":1000}]}}`

// newTask prepares an isolated project, home, user profile, host worker and HTTP model for a Task.
func newTask(t *testing.T) *taskFixture {
	t.Helper()
	f := &taskFixture{t: t, root: testdir.New(t)}
	home, profile := testdir.Home(t)
	f.task = taskloop.Task{Repo: filepath.Join(f.root, "project"), Base: "main", Title: "Publish the document", Outcome: "Publish the requested document", Criteria: []gate.Criterion{{Text: "The requested document is present", Verify: "review"}}}
	// Windows cleanup clears read-only attributes. Never share template objects
	// with parallel fixtures that may still be cloning their origin or peer.
	f.gitAt(f.root, "clone", "--local", "--no-hardlinks", template, f.task.Repo)
	f.git("remote", "remove", "origin")
	f.git("config", "user.name", "Fixture")
	f.git("config", "user.email", "fixture@localhost")
	f.opts = taskloop.Options{Home: home, Profile: profile, WorkerExe: workerPath, Progress: &f.log,
		StartWorker: testdir.HostWorker}
	testdir.Write(t, filepath.Join(home, "config", "theora.json"), settings)
	testdir.Write(t, filepath.Join(profile, ".theora", "secrets", "openai-auth.json"), `{"provider":"openai","api_key":"sk-fictional-test-account"}`)
	f.coord = turns(respond(call("spawn", "description", "write the document"), call("wait"), call("propose_done", "reason", "document ready")))
	f.impl = turns(respond(write("document.txt", "ready"), done()))
	f.review = testdir.Fixed(testdir.NoFindings())
	f.server = testdir.TaskModel(t, testdir.ByModel(map[string]testdir.Answer{
		"planner": func(r *http.Request, q codex.Request) (codex.Response, error) { return f.coord(r, q) },
		"author":  func(r *http.Request, q codex.Request) (codex.Response, error) { return f.impl(r, q) },
		"review":  func(r *http.Request, q codex.Request) (codex.Response, error) { return f.review(r, q) },
	}))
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

// register submits the specification in a separate CLI invocation.
func (f *taskFixture) register() {
	f.t.Helper()
	path := filepath.Join(f.root, "task.json")
	testdir.WriteJSON(f.t, path, f.task)
	cmd := exec.CommandContext(f.t.Context(), cliPath, "task", "add", path)
	cmd.Env = append(os.Environ(), "THEORA_HOME="+f.opts.Home, "HOME="+f.opts.Profile, "USERPROFILE="+f.opts.Profile)
	f.task.ID = testdir.AddTask(f.t, cmd)
}

// run starts or resumes this Task in a fresh process.
func (f *taskFixture) run() error {
	if f.task.ID == "" {
		f.register()
	}
	return testdir.RunTask(f.t.Context(), f.task.ID, f.server, f.opts)
}

// finish runs the Task and reports its progress if it fails.
func (f *taskFixture) finish() {
	f.t.Helper()
	if err := f.run(); err != nil {
		f.t.Fatalf("run: %v\n%s", err, f.log.String())
	}
}

// Read the saved report through a new console after the Task exits.
func (f *taskFixture) pieces() []json.RawMessage {
	f.t.Helper()
	return testdir.TaskPieces(f.t, cliPath, f.opts.Home, f.opts.Profile, f.task.ID)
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
var call = testdir.Call

// respond groups output items into a single provider reply.
var respond = testdir.Reply

// write asks the worker to write a project file.
func write(path, content string) codex.Item { return call("write", "path", path, "content", content) }

// done reports completion of an implementation piece.
func done() codex.Item { return call("report", "status", "done", "summary", "document ready") }

var turns = testdir.Turns
