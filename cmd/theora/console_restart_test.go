package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func consoleRevisionFile(t *testing.T, binary, head string) {
	info, err := os.Stat(binary)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, binary+".revision", fmt.Sprintf("%s\n%d %d\n", head, info.Size(), info.ModTime().UnixNano()))
}

func TestConsoleRestartWriter(t *testing.T) {
	t.Parallel()
	dir, _, _, h := writeConsole(t)
	pid := os.Getpid()
	lock := filepath.Join(dir, ".theora", "data", "run.lock")
	state := filepath.Join(dir, ".theora", "data", "run.state")
	for _, tc := range []struct {
		name           string
		writer, parent int
		child, want    bool
	}{
		{"current", pid, 0, true, true}, {"initializing", pid + 1, 0, true, false},
		{"crash", pid + 1, pid, false, false}, {"fallback", pid + 1, 0, true, false}, {"stopped", pid, 0, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.child {
				writeTestFile(t, lock, fmt.Sprint(pid))
			} else if err := os.Remove(lock); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			writeTestFile(t, state, fmt.Sprintf(`{"writer_pid":%d,"binary_revision":"old","parent":{"pid":%d},"rebuild":{"stage":"ready","head":"old"}}`, tc.writer, tc.parent))
			row, err := consoleEngine(context.Background(), dir)
			if err != nil {
				t.Fatal(err)
			}
			if (row["rebuild"] != nil) != tc.want || row["next_ready"] != false {
				t.Fatal(row)
			}
			r := consolePost(h, "/ui/restart", `{}`)
			if r.Code != 200 {
				t.Fatal(r.Code, r.Body)
			}
			var u consoleUIUpdate
			u.ready(row, time.Unix(100, 0))
			if u.ready(row, time.Unix(200, 0)) {
				t.Fatal("stale state became eligible")
			}
		})
	}
}

func TestConsoleRestartRevision(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	old := consoleGit(t, dir, "rev-parse", "HEAD")
	consoleGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "--allow-empty", "-m", "new")
	head := consoleGit(t, dir, "rev-parse", "HEAD")
	binary := runtimePath(dir, "new.exe")
	writeTestFile(t, binary, "new binary")
	writeTestFile(t, runtimePath(dir, "next"), binary)
	for _, revision := range []string{old, head} {
		consoleRevisionFile(t, binary, revision)
		if got := consoleNextReadyFrom(context.Background(), dir, old, head); got != (revision == head) {
			t.Fatal(revision, got)
		}
	}
	writeTestFile(t, binary, "changed size")
	if consoleNextReadyFrom(context.Background(), dir, old, head) {
		t.Fatal("mismatched stamp offered")
	}
}

func TestConsoleRestartDelay(t *testing.T) {
	t.Parallel()
	var u consoleUIUpdate
	now := time.Unix(100, 0)
	row := consoleRow{"pid": 10, "next_ready": true}
	for _, tc := range []struct {
		seconds, pid int
		next, want   bool
	}{
		{0, 10, true, false}, {15, 10, true, true}, {16, 10, true, true},
		{17, 11, true, false}, {32, 11, true, true}, {33, 11, true, true},
		{34, 11, false, false}, {40, 11, true, false}, {55, 11, true, true}, {56, 11, true, true},
	} {
		row["pid"], row["next_ready"] = tc.pid, tc.next
		if got := u.ready(row, now.Add(time.Duration(tc.seconds)*time.Second)); got != tc.want {
			t.Fatal(tc, got)
		}
	}
}

func TestConsoleRestartLifecycle(t *testing.T) {
	for _, automatic := range []bool{false, true} {
		t.Run(fmt.Sprint("automatic=", automatic), func(t *testing.T) { consoleRestartLifecycle(t, automatic) })
	}
}

func consoleRestartLifecycle(t *testing.T, automatic bool) {
	dir, s, c, _ := writeConsole(t)
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	binary := runtimePath(dir, "new.exe")
	writeTestFile(t, binary, "binary")
	writeTestFile(t, runtimePath(dir, "next"), binary)
	c.engineState = func(context.Context, string) (consoleRow, error) {
		return consoleRow{"pid": 10, "state": "running", "next_ready": true}, nil
	}
	now := time.Unix(100, 0)
	c.now = func() time.Time { return now }
	if _, code, _ := c.lifecycle(context.Background(), "/ui/update"); code != 409 {
		t.Fatal("too early", code)
	}
	now = now.Add(14 * time.Second)
	if _, code, _ := c.lifecycle(context.Background(), "/ui/update"); code != 409 {
		t.Fatal("before fifteen", code)
	}
	now = now.Add(time.Second)
	// Readiness is announced after the browser subscribes, not before startup.
	c.engineState = func(context.Context, string) (consoleRow, error) {
		return consoleRow{"pid": 10, "state": "running", "next_ready": false}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Keep every operation under the same lifetime as the production wrapper.
	c.ctx = ctx
	c.telegram = newTelegram(ctx, dir, c.wake, "https://api.telegram.org", c.signals)
	done := make(chan error, 1)
	calls := 0
	address := ""
	c.start = func(path string, args []string, project, log string) (int, func() error, error) {
		calls++
		if path != binary || project != dir || log != "ui.log" || !reflect.DeepEqual(args, []string{"ui"}) {
			return 0, nil, fmt.Errorf("wrong launch: %s %v %s %s", path, args, project, log)
		}
		if readUIPID(runtimePath(dir, "ui.pid")) != 0 {
			return 0, nil, fmt.Errorf("old UI pid remains")
		}
		listener, err := net.Listen("tcp", address)
		if err != nil {
			return 0, nil, err
		}
		listener.Close()
		return 123, func() error { return nil }, nil
	}
	var err error
	address, err = startOnTestPort(nil, func(at string) error {
		address = at
		go func() { done <- serveConsoleControl(ctx, cancel, s, dir, at, c.wake, c) }()
		return waitUIReady(t, dir, at, fmt.Sprint(os.Getpid()), done)
	})
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	response, err := client.Get("http://" + address + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if !automatic {
		consoleRestartRequest(t, client, address)
	} else {
		c.mu.Lock()
		c.engineState = func(context.Context, string) (consoleRow, error) {
			return consoleRow{"pid": 10, "state": "running", "next_ready": true}, nil
		}
		c.uiUpdate = consoleUIUpdate{pid: 10, since: now.Add(-15 * time.Second)}
		c.mu.Unlock()
		c.signals.change(dir, []string{"run.state"})
	}
	scan := bufio.NewScanner(response.Body)
	announced := false
	for scan.Scan() {
		if scan.Text() == "event: ui" {
			announced = true
			break
		}
	}
	if !announced {
		t.Fatal("missing pre-exit UI SSE", scan.Err())
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("UI did not exit")
	}
	if calls != 1 {
		t.Fatal("launches", calls)
	}
}

func consoleRestartRequest(t *testing.T, client *http.Client, address string) {
	req, err := http.NewRequest("POST", "http://"+address+"/ui/restart", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	result, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	result.Body.Close()
	if result.StatusCode != 200 {
		t.Fatal(result.Status)
	}
}

func TestConsoleRestartJS(t *testing.T) {
	dir := consoleModuleDir(t, "console_restart_test.mjs", "console_project_route_test.mjs")
	dom := designStreamDOM + "\nconst document=globalThis.document;export {root,document,Element};\n"
	if err := os.WriteFile(filepath.Join(dir, "restart_dom.mjs"), []byte(dom), 0600); err != nil {
		t.Fatal(err)
	}
	d := mustConsoleAsset(t, "design.js")
	views := mustConsoleAsset(t, "views.js")
	views = views[strings.Index(views, "export const esc"):]
	views = strings.ReplaceAll(views, "export ", "")
	d = strings.Replace(d, "import * as V from '/static/views.js';", "const V=(()=>{"+views+";return {esc,md,empty,relative,stamp,timeTag,icons};})();", 1)
	if err := os.WriteFile(filepath.Join(dir, "restart_design.mjs"), []byte(d), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", "console_restart_test.mjs")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
}
