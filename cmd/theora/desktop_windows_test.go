package main_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A broken copy appears first in the inherited PATH. The configured programs
// must win both for the host and inside the sandbox.
func TestSRTDesktopTools(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	broken := testdir.New(t)
	paths := map[string]string{}
	for name, file := range map[string]string{"node": "node.exe", "git": "git.exe", "srt": "theora-srt.cmd"} {
		path, err := exec.LookPath(file)
		if err != nil {
			t.Fatal(err)
		}
		paths[name] = path
		testdir.Write(t, filepath.Join(broken, file), "invalid program")
	}
	testdir.WriteJSON(t, filepath.Join(home, "config", "tools.json"), paths)
	env := "PATH=" + broken + ";" + os.Getenv("PATH")
	repo := projectRepo(t)
	provider := make(chatProvider)
	c := startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe), env)
	events := c.events(t.Context(), "")
	c.createConversationWithMode(repo, "Check tools", "auto")
	call := testdir.Call("shell", "command", "git --version && node --version && where theora-srt.cmd")
	receive(t, provider, events, "tool request").reply <- testdir.Reply(call)
	answer := receive(t, provider, events, "tool versions")
	out := testdir.ToolOutput(answer.input, call.CallID)
	answer.reply <- testdir.Text("Done.")
	if !strings.Contains(out, "git version") || !strings.Contains(out, "exit_code=0") || !strings.Contains(strings.ToLower(out), strings.ToLower(paths["srt"])) {
		t.Fatal(out)
	}
}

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
		cmd := exec.CommandContext(t.Context(), app, "run", id, "--report-start")
		cmd.Env = append(os.Environ(), "USERPROFILE="+j.profile, "HOME="+j.profile, "THEORA_HOME="+j.home)
		return cmd
	}
	checkRejected := func(id string, status int) {
		t.Helper()
		out, err := launch(id).Output()
		var result struct {
			Status int
			Reason string
		}
		if err == nil || json.Unmarshal(out, &result) != nil || result.Status != status || result.Reason == "" {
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
		var start struct{ Status int }
		if json.NewDecoder(pipe).Decode(&start) == nil {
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
