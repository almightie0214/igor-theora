package taskloop_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Leave the harness inside WriteFile, after the first tool's snapshot.
type interruptedWriter struct{ worker }

func (w interruptedWriter) WriteFile(name string, data []byte) error {
	if err := w.worker.WriteFile(name, data); err != nil {
		return err
	}
	if name == "partial" {
		fmt.Println("inside write")
		select {}
	}
	return nil
}

func crashChild(t *testing.T, spec string) {
	g, err := taskloop.Load(spec)
	if err != nil {
		t.Fatal(err)
	}
	home := os.Getenv("THEORA_HOME")
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := &script{turns: []codex.Response{reply(spawn("continue this piece"), call("wait"))}}
	i := &script{turns: []codex.Response{reply(write("kept", "snapshot"), write("partial", "half"))}}
	o := taskloop.Options{Home: home, Store: db, Orchestrator: c, Implementer: i, Reviewer: i,
		StartWorker: func(_ context.Context, _ string, dir string, _ sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
			return interruptedWriter{worker{dir: dir, cache: env.Cache}}, nil
		}}
	res, err := taskloop.Run(t.Context(), g.ID, o)
	t.Fatalf("child returned %+v %v", res, err)
}

func startCrashChild(t *testing.T, g taskloop.Task, root string) *exec.Cmd {
	t.Helper()
	data, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	spec := filepath.Join(root, "task.json")
	put(t, spec, string(data))
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestResumeCrashedHarness$")
	cmd.Env = append(os.Environ(), "THEORA_CRASH_TEST_SPEC="+spec)
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	})
	scanner := bufio.NewScanner(out)
	for scanner.Scan() {
		if scanner.Text() == "inside write" {
			return cmd
		}
		t.Log(scanner.Text())
	}
	t.Fatalf("child exited before partial write: %v", cmd.Wait())
	return nil
}

func TestResumeCrashedHarness(t *testing.T) {
	if spec := os.Getenv("THEORA_CRASH_TEST_SPEC"); spec != "" {
		crashChild(t, spec)
		return
	}
	root := testdir.New(t)
	g, o, _ := fixture(t, root)
	dir, ref, start := killRunningHarness(t, g, o, root)
	git(t, g.Repo, "commit", "--allow-empty", "-m", "advance base")
	latest := git(t, g.Repo, "rev-parse", g.Base)
	internal := filepath.Join(filepath.Dir(filepath.Dir(dir)), "internal.git")
	tip := git(t, internal, "rev-parse", ref)
	c := &script{turns: []codex.Response{reply(call("wait")), reply(propose())}}
	i := &script{turns: []codex.Response{reply(report("done", "resumed report"))}}
	o.Orchestrator, o.Implementer, o.Reviewer = c, i, &script{turns: []codex.Response{reply(report("done", "pass"))}}
	checkRestoredWorker(&o)
	res, err := taskloop.Run(t.Context(), g.ID, o)
	if err != nil || res.Dir != dir || res.Round != 1 || res.Reason != "passed" {
		t.Fatalf("resume %+v %v", res, err)
	}
	if git(t, g.Repo, "rev-parse", res.Commit+"^") != latest {
		t.Fatal("resume did not catch up to the latest base")
	}
	expectOutput(t, c.requests[0], "wait", "error:")
	expectOutput(t, c.requests[1], "wait", "resumed report", start)
	expectOutput(t, i.requests[0], "write", "error:")
	if !strings.Contains(messages(c.requests[0]), tip) || !strings.Contains(messages(c.requests[0]), "[p1]") {
		t.Fatal("missing restart notice", messages(c.requests[0]))
	}
	checkTranscriptFiles(t, dir)
	if _, err = taskloop.Run(t.Context(), g.ID, o); err == nil || len(c.requests) != 2 || len(i.requests) != 1 {
		t.Fatalf("passed Task ran again: %v", err)
	}
}

func killRunningHarness(t *testing.T, g taskloop.Task, o taskloop.Options, root string) (dir, ref, start string) {
	t.Helper()
	cmd := startCrashChild(t, g, root)
	db := taskDB(t)
	var workspace string
	if err := db.QueryRow(`select run_dir,snapshot_ref,start_snapshot,workspace from tasks join pieces on tasks.id=pieces.task_id where tasks.status='running' and pieces.status='running'`).Scan(&dir, &ref, &start, &workspace); err != nil {
		t.Fatal(err)
	}
	if get(t, filepath.Join(o.Home, "theora-work", workspace, "work"), "partial") != "half" {
		t.Fatal("missing partial write")
	}
	if _, err := taskloop.Run(t.Context(), g.ID, o); err == nil || !strings.Contains(err.Error(), "이미 도는 중") {
		t.Fatalf("duplicate Run: %v", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("child was not killed")
	}
	return dir, ref, start
}

func checkRestoredWorker(o *taskloop.Options) {
	workerStart := o.StartWorker
	o.StartWorker = func(ctx context.Context, exe, work string, policy sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
		if filepath.Base(env.Cache) == "cache" {
			b, err := os.ReadFile(filepath.Join(work, "kept"))
			if err != nil || string(b) != "snapshot" {
				return nil, fmt.Errorf("restored file %q: %v", b, err)
			}
			if _, err = os.Stat(filepath.Join(work, "partial")); !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("partial file survived: %v", err)
			}
		}
		return workerStart(ctx, exe, work, policy, env)
	}
}

func checkTranscriptFiles(t *testing.T, dir string) {
	t.Helper()
	var n int
	if err := taskDB(t).QueryRow(`select count(*) from sessions where checkpoint_path is not null and role in ('implementer','orchestrator')`).Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "transcript-*.jsonl"))
	if err != nil || len(files) != 3 {
		t.Fatal(files, err)
	}
}
