package main_test

import (
	"bytes"
	"io"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Send Ctrl-C to a directly launched Task while its shell command is running.
// Windows also observes the entire job exiting. Linux checks the recorded stop.
func TestSRTInterruptRunningCommand(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	started := make(chan struct{}, 1)
	proxy := testdir.Upstream(t, func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-t.Context().Done():
		}
	})
	testdir.Write(t, filepath.Join(repo, "hold.cjs"), testdir.FetchHosts([]string{"registry.npmjs.org"}))
	for _, args := range [][]string{{"add", "hold.cjs"}, {"commit", "-m", "Add blocking request"}} {
		if out, err := testdir.Git(repo, args...); err != nil {
			t.Fatal(out, err)
		}
	}
	id := registerTask(t, home, profile, repo, "Publish the note", "The note is ready")
	answers := taskAnswers()
	answers["author"] = testdir.Fixed(testdir.CallReply("shell", "command", "node hold.cjs"))
	run := childCLI(t, home, profile, testdir.ModelServer(t, testdir.ByModel(answers)), "run", id)
	run.Env = append(run.Env, proxy...)
	privateConsole(run)
	var diagnostic bytes.Buffer
	activity := make(testdir.OutputActivity, 1)
	run.Stderr = io.MultiWriter(&diagnostic, activity)
	ctx, cancel := testdir.IdleContext(t.Context(), activity, 30*time.Second)
	defer cancel()
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	defer run.Process.Kill()
	waitTree := trackConsole(t, run.Process)
	exited := make(chan error, 1)
	go func() { exited <- run.Wait() }()
	select {
	case <-started:
	case err := <-exited:
		t.Fatalf("early exit: %v: %s", err, &diagnostic)
	case <-ctx.Done():
		t.Fatal("no progress starting task command")
	}
	if err := interruptRun(t, run.Process.Pid); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, exited, activity, "interrupted run")
	waitTree()
	c := startConsole(t, home, profile, "")
	var detail store.ConsoleDetail
	c.get("/api/tasks/"+id, &detail)
	if detail.Summary.Reason != "canceled" || detail.Summary.Display != "stopped" {
		t.Fatalf("%+v: %s", detail.Summary, &diagnostic)
	}
	checkStop(t, detail, store.StopRequest{By: "person", Where: "theora run 터미널 Ctrl-C", Why: "사람이 멈춤"})
}
