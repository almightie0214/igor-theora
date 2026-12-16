package main_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"github.com/almightie0214/igor-theora/internal/theora"
)

// Start the installed GUI executable exactly as the desktop server does.
// Keep the definition lock until the reply arrives so EOF can never be
// mistaken for the child's startup notification.
func TestSRTDesktopRunStart(t *testing.T) {
	testdir.SRT(t)
	j := consoleNewJob(t)
	bin := filepath.Join(j.home, "bin")
	app := filepath.Join(bin, "theora-app.exe")
	worker := filepath.Join(bin, "theora-worker.exe")
	testdir.CleanupBinary(t, app)
	testdir.CleanupBinary(t, worker)
	build := exec.CommandContext(t.Context(), "go", "build", "-ldflags", "-H=windowsgui", "-o", app, "./cmd/theora-app")
	build.Dir = filepath.Join("..", "..")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build app: %v: %s", err, out)
	}
	if err := copyExecutable(binaryPath("theora-worker"), worker); err != nil {
		t.Fatal(err)
	}
	c := startConsole(t, j.home, j.profile, "")
	c.waitCleanup()
	key, err := taskloop.ProjectKey(j.repo)
	if err != nil {
		t.Fatal(err)
	}
	defer holdTaskLock(t, filepath.Join(j.home, "projects", key, "definition.lock"))()
	launch := func(id string) *exec.Cmd {
		cmd := theora.RunCommand(app, j.home, id)
		cmd.Env = append(cmd.Env, "USERPROFILE="+j.profile, "HOME="+j.profile)
		return cmd
	}
	checkRejected := func(id string, status int) {
		t.Helper()
		out, err := launch(id).Output()
		result, decodeErr := theora.ReadRunStart(bytes.NewReader(out))
		if err == nil || decodeErr != nil || result.Status != status || result.Reason == "" {
			t.Fatalf("expected %d: %s (%v)", status, out, err)
		}
	}
	checkRejected("T-9999", 404)
	cmd := launch(j.id)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	reply := make(chan int, 1)
	go func() {
		if start, err := theora.ReadRunStart(pipe); err == nil {
			reply <- start.Status
		}
		close(reply)
	}()
	code, ok, err := waitProcessEvent(cmd.Process, reply)
	if err != nil || !ok || code != 200 {
		t.Fatalf("no startup reply during run: %d, %v", code, err)
	}
	checkRejected(j.id, 409)
	c.call("POST", "/api/tasks/"+j.id+"/stop", nil, 200)
	cmd.Wait()
}
