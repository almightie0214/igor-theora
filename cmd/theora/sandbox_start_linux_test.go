package main_test

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/unix"
)

// In a private installation, opening the entry module blocks until the
// writer supplies EOF. A connected writer proves Node reached the import.
func blockStartup(t *testing.T) (string, func() (*os.File, error)) {
	t.Helper()
	shim, err := exec.LookPath("theora-srt")
	if err != nil {
		t.Fatal(err)
	}
	cli, err := os.ReadFile(shim)
	if err != nil {
		t.Fatal(err)
	}
	root := testdir.New(t)
	dist := filepath.Join(root, "dist")
	testdir.Write(t, filepath.Join(root, "package.json"), `{"type":"module"}`)
	testdir.Write(t, filepath.Join(dist, "cli.js"), string(cli))
	if err := os.Chmod(filepath.Join(dist, "cli.js"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("dist/cli.js", filepath.Join(root, "theora-srt")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dist, "index.js")
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	env := "PATH=" + root + ":" + os.Getenv("PATH")
	return env, func() (*os.File, error) {
		// The kernel completes this open only when a reader opens the FIFO.
		return os.OpenFile(path, os.O_WRONLY, 0)
	}
}

func TestSRTTemporaryWorkerHome(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"plain", "git", "both"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			testdir.SRT(t)
			temp := testdir.New(t)
			if kind == "git" {
				temp = projectRepo(t)
			}
			repo := projectRepo(t)
			if kind == "both" {
				repo = temp
			}
			c := homeConsole(t, repo, temp)
			c.repo = temp
			c.sandboxOpen()
			c.sandboxSend("Cover temp", testdir.CallReply("shell", "command", "echo scope > note.txt"))
			got := c.sandboxResult("Cover temp")
			if kind == "both" {
				if !strings.Contains(got, "함께 겹쳐 격리할 수 없음") {
					t.Fatal(got)
				}
				return
			}
			if !strings.Contains(got, "exit_code=0") {
				t.Fatal(got)
			}
			checkExternalState(t, c, repo)
		})
	}
}

func checkExternalState(t *testing.T, c *sandboxChat, repo string) {
	t.Helper()
	first := c.path
	c.repo = repo
	c.sandboxOpen()
	c.sandboxSend("Second worker", testdir.CallReply("shell", "command", `echo "$HOME" > worker-home`))
	if got := c.sandboxResult("Second worker"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	path, err := os.ReadFile(filepath.Join(repo, "worker-home"))
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(strings.TrimSpace(string(path)), ".gitconfig")
	before, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	c.path = first
	c.sandboxSend("Try other HOME", testdir.CallReply("shell", "command", fmt.Sprintf("echo forbidden > %q", config)))
	if got := c.sandboxResult("Try other HOME"); !strings.Contains(got, "exit_code=") || strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	if after, err := os.ReadFile(config); err != nil || string(after) != string(before) {
		t.Fatalf("worker config changed: %s %v", after, err)
	}
}

func TestSRTReplacedWorkerHomeParent(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	outer := projectRepo(t)
	tmp := filepath.Join(outer, "outer", "tmp")
	if err := os.MkdirAll(tmp, 0700); err != nil {
		t.Fatal(err)
	}
	repo := projectRepo(t)
	c := homeConsole(t, repo, tmp)
	c.repo = outer
	c.sandboxOpen()
	c.sandboxSend("Open outer repository", testdir.CallReply("shell", "command", "echo scope > note.txt"))
	if got := c.sandboxResult("Open outer repository"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	var parent string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "theora-sandbox-state-") {
			parent = entry.Name()
		}
	}
	if parent == "" {
		t.Fatal("worker state parent missing")
	}
	// Replace the ancestor from the host, even on kernels that prevent a
	// sandboxed process from renaming a directory containing a bind mount.
	if err := os.Rename(filepath.Dir(tmp), filepath.Join(outer, "previous")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, parent), 0700); err != nil {
		t.Fatal(err)
	}
	c.repo = repo
	c.sandboxOpen()
	c.sandboxSend("Refuse replacement", testdir.CallReply("shell", "command", "echo not-allowed > unexpected"))
	if got := c.sandboxResult("Refuse replacement"); !strings.Contains(got, "처음 기록한 폴더와 다름") || !strings.Contains(got, filepath.Join(tmp, parent)) || !strings.Contains(got, filepath.Join(c.home, "data", "sandbox-parent.id")) {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(repo, "unexpected")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestSRTStartHookLeavesChild(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	testdir.Write(t, filepath.Join(home, "plugins", "example", "hooks", "hooks.json"), `{"hooks":{"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"sleep 10 & echo hook-ready"}]}]}}`)
	turnOnPlugins(t, home, "example")
	s := chatOpen(t, home, profile, projectRepo(t), testdir.Check(testdir.Text("Ready"), func(req codex.Request) {
		if !testdir.ContainsText(req, "hook-ready") {
			t.Error("successful hook output missing")
		}
	}))
	for _, item := range s.view(s.path).Items {
		if item.Kind == "notice" && strings.Contains(item.Text, "시작 훅") {
			t.Fatal(item.Text)
		}
	}
}

// The first hook leaves a child. Its request is released only when the
// second hook has reached the proxy, and the second waits for its result.
func TestSRTLateHookNetwork(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	next, done := make(chan struct{}), make(chan struct{})
	proxy := testdir.Upstream(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Hostname() {
		case "wait.example.test":
			select {
			case <-next:
			case <-r.Context().Done():
				return
			}
		case "next.example.test":
			close(next)
			select {
			case <-done:
			case <-r.Context().Done():
				return
			}
		case "done.example.test":
			close(done)
		default:
			t.Errorf("unexpected upstream: %s", r.Host)
		}
		fmt.Fprint(w, "ok")
	})
	c := sandboxConsole(t, proxy...)
	for _, host := range []string{"wait.example.test", "next.example.test", "done.example.test"} {
		c.call("POST", "/api/permissions", permission.Rule{Action: "web", Effect: "allow", Target: host}, 200)
	}
	// The first two hooks share a private home. The other plugin gets its own.
	for _, name := range []string{"first", "second"} {
		testdir.Write(t, filepath.Join(c.home, "plugins", name, "hooks", "hooks.json"), fmt.Sprintf(`{"hooks":{"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"test ! -e $HOME/marker && echo %s > $HOME/marker"},{"type":"command","command":"grep -qx %s $HOME/marker && node %s.cjs"}]}]}}`, name, name, name))
	}
	turnOnPlugins(t, c.home, "first", "second")
	testdir.Write(t, filepath.Join(c.repo, "first.cjs"), `require("node:child_process").spawn(process.execPath,["child.cjs"],{detached:true,stdio:"ignore"}).unref()`)
	testdir.Write(t, filepath.Join(c.repo, "child.cjs"), testdir.FetchHosts([]string{"wait.example.test"}, []string{"late.example.test"}, []string{"done.example.test"}))
	testdir.Write(t, filepath.Join(c.repo, "second.cjs"), testdir.FetchHosts([]string{"next.example.test"}, []string{"second-denied.example.test"}))
	c.sandboxOpen()
	var late, second bool
	for _, it := range c.view(c.path).Items {
		if it.Kind != "notice" {
			continue
		}
		if strings.Contains(it.Text, "late.example.test") {
			if !strings.Contains(it.Text, "first 시작 훅이 남긴 프로세스의 접속") {
				t.Fatal(it.Text)
			}
			late = true
		}
		if strings.Contains(it.Text, "second-denied.example.test") {
			if !strings.Contains(it.Text, "second 시작 훅 네트워크 거부") {
				t.Fatal(it.Text)
			}
			second = true
		}
	}
	if !late || !second {
		t.Fatalf("missing denials: late=%t second=%t", late, second)
	}
}

// An escaped writer must not hold either a panel stop or a model stop open.
func TestSRTStopWithDetachedWriter(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	c := sandboxConsole(t)
	c.mode = "auto"
	testdir.Write(t, filepath.Join(c.repo, "parent.cjs"), `require("node:child_process").spawn(process.execPath,["writer.cjs"],{detached:true,stdio:["ignore","inherit","inherit"]})
setInterval(()=>{},60000)`)
	testdir.Write(t, filepath.Join(c.repo, "writer.cjs"), `process.stdout.on("error",()=>{})
console.log("writer ready",process.pid,".")
setInterval(()=>console.log("still writing"),50)`)
	c.sandboxOpen()
	for i, via := range []string{"panel", "model"} {
		id := i + 1
		c.sandboxSend("Start "+via, testdir.CallReply("shell", "command", "exec node parent.cjs", "background", true))
		if got := c.sandboxResult("Start " + via); !strings.HasPrefix(got, fmt.Sprintf("id=%d", id)) {
			t.Fatal(got)
		}
		path := fmt.Sprintf("%s/background/%d", c.path, id)
		ws := dialScreen(t, c.testConsole, "ws"+strings.TrimPrefix(c.base, "http")+path+"/ws?run="+terminalRun(c.testConsole, c.path))
		pid := ws.wait(regexp.MustCompile("writer ready ([0-9]+) "))[1]
		ws.wait(regexp.MustCompile("still writing"))
		check := func(got string) bool {
			return strings.Contains(got, "표준 출력 (PID "+pid+")") && strings.Contains(got, "오류 출력 (PID "+pid+")")
		}
		if via == "panel" {
			c.call("POST", path+"/stop", nil, 200)
		} else {
			c.sandboxSend("Stop", testdir.CallReply("shell_stop", "id", id))
			if got := c.sandboxResult("Stop"); !check(got) {
				t.Fatal(got)
			}
		}
		word := "Read " + via
		c.sendMessage(c.path, word)
		next := receive(t, c.provider, c.eventsCh, word)
		var delivered string
		for _, item := range next.input.Items {
			if item.Role == "user" && strings.Contains(item.Text, fmt.Sprintf("[background %d 완료", id)) {
				delivered += item.Text
			}
		}
		next.reply <- testdir.CallReply("shell_output", "id", id)
		status := c.sandboxResult(word)
		if !strings.Contains(status, "stopped=canceled") {
			t.Fatal(status)
		}
		// Panel stops deliver unread output on the next request. A model
		// stop reports status directly and leaves the output for shell_output.
		got := status
		if via == "panel" {
			got = delivered
			if strings.Contains(status, "still writing") || check(status) {
				t.Fatalf("replayed consumed output: %s", status)
			}
		}
		if !check(got) || !strings.Contains(got, "stopped=canceled") || !strings.Contains(got, "still writing") {
			t.Fatalf("%s stop: %s", via, got)
		}
		waitConsole(t, c.eventsCh, "detached writer notice", func() bool {
			for _, it := range c.view(c.path).Items {
				if it.Kind == "notice" && check(it.Text) {
					return true
				}
			}
			return false
		})
	}
}

// A sandbox here reads what the person reads, and changes no permissions.
func ownFolder(t *testing.T) string { return testdir.New(t) }

func grantSecurity(*testing.T, string) string { return "" }
