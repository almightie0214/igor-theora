package main_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"github.com/almightie0214/igor-theora/internal/theora"
)

// A broken copy appears first in the inherited PATH. The configured programs
// must win both for the host and inside the sandbox.
func TestSRTDesktopTools(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	_, profile := testdir.Home(t)
	home := filepath.Join(profile, "AppData", "Local", "Programs", "Theora")
	if _, err := taskloop.PrepareHome(home); err != nil {
		t.Fatal(err)
	}
	configureModel(t, home, profile)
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
	paths["git"] = privateGit(t, home)
	testdir.WriteJSON(t, filepath.Join(home, "config", "tools.json"), paths)
	env := "PATH=" + broken + ";" + os.Getenv("PATH")
	repo := projectRepo(t)
	provider := make(chatProvider)
	c := startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe), env)
	events := c.events(t.Context(), "")
	c.createConversationWithMode(repo, "Check tools", "auto")
	call := testdir.Call("shell", "command", "where git.exe && git --version && node --version && where theora-srt.cmd")
	receive(t, provider, events, "tool request").reply <- testdir.Reply(call)
	answer := receive(t, provider, events, "tool versions")
	out := testdir.ToolOutput(answer.input, call.CallID)
	answer.reply <- testdir.Text("Done.")
	if !strings.Contains(out, "git version") || !strings.Contains(out, "exit_code=0") || !strings.Contains(strings.ToLower(out), strings.ToLower(paths["git"])) || !strings.Contains(strings.ToLower(out), strings.ToLower(paths["srt"])) {
		t.Fatal(out)
	}
}

// The real Git launcher needs its sibling runtime outside cmd. The temporary
// profile has no inherited sandbox read grant.
func privateGit(t *testing.T, home string) string {
	t.Helper()
	out, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Dir(filepath.Dir(filepath.Clean(strings.TrimSpace(string(out)))))
	src, arch := filepath.Dir(prefix), filepath.Base(prefix)
	dest := filepath.Join(home, "PortableGit")
	if err := fileio.EnsurePrivateDirectory(dest); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"cmd/git.exe", arch + "/bin/git.exe", arch + "/bin/*.dll", "usr/bin/sh.exe", "usr/bin/msys-*.dll"} {
		files, err := filepath.Glob(filepath.Join(src, pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			rel, err := filepath.Rel(src, file)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			testdir.Write(t, filepath.Join(dest, rel), string(data))
		}
	}
	return filepath.Join(dest, "cmd", "git.exe")
}

var buildDesktop = sync.OnceValue(func() error {
	build := exec.Command("go", "build", "-tags", "production,devtools", "-ldflags", "-H=windowsgui", "-o", binaryPath("theora-app"), "./cmd/theora-app")
	build.Dir = filepath.Join("..", "..")
	// The app needs modules that these tests do not, so the build may fetch them.
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOPROXY=")
	if out, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("build app: %w: %s", err, out)
	}
	return nil
})

func installDesktop(t *testing.T, home string) string {
	t.Helper()
	if err := buildDesktop(); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(home, "bin", "theora-app.exe")
	if err := os.MkdirAll(filepath.Dir(app), 0700); err != nil {
		t.Fatal(err)
	}
	testdir.CleanupBinary(t, app)
	if err := copyExecutable(binaryPath("theora-app"), app); err != nil {
		t.Fatal(err)
	}
	return app
}

// A reused PID in an orphaned file must not make the installer wait for this test process.
func TestDesktopQuitAfterInterruptedSession(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	app := installDesktop(t, home)
	path := filepath.Join(home, "data", "desktop.quit")
	testdir.Write(t, path, fmt.Sprintf("%d stale", os.Getpid()))
	cmd := exec.CommandContext(t.Context(), app, "--quit")
	cmd.Env = append(os.Environ(), "USERPROFILE="+profile, "HOME="+profile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("quit: %v: %s", err, out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("stale endpoint %s: %v", path, err)
	}
}

// Start the installed GUI executable exactly as the desktop server does.
// Keep the definition lock until the reply arrives so EOF can never be
// mistaken for the child's startup notification.
func TestSRTDesktopRunStart(t *testing.T) {
	testdir.SRT(t)
	j := consoleNewJob(t)
	app := installDesktop(t, j.home)
	worker := filepath.Join(j.home, "bin", "theora-worker.exe")
	testdir.CleanupBinary(t, worker)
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
	activity, waitTree := trackRun(t, cmd.Process)
	reply := make(chan int, 1)
	go func() {
		if start, err := theora.ReadRunStart(pipe); err == nil {
			reply <- start.Status
		}
		close(reply)
	}()
	code, ok, err := waitProcessEvent(activity, reply, 30*time.Second)
	if err != nil || !ok || code != 200 {
		t.Fatalf("no startup reply during run: %d, %v", code, err)
	}
	checkRejected(j.id, 409)
	c.call("POST", "/api/tasks/"+j.id+"/stop", nil, 200)
	cmd.Wait()
	waitTree()
}
