package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func executionTestProject(t *testing.T) (string, *store.Store) {
	base := filepath.Join("..", "..", ".theora", "tmp")
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(base, "project-wake-")
	if err != nil {
		t.Fatal(err)
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	configProject(t, dir)
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := s.SetRunControl(context.Background(), store.RunControl{Mode: store.ControlStopped}, nil); err != nil {
		t.Fatal(err)
	}
	setEndpointContract(t, dir, 1)
	return dir, s
}

func setEndpointContract(t *testing.T, dir string, contract int) {
	db, err := sql.Open("sqlite", filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("UPDATE run_control SET execution_contract=? WHERE id=1", contract)
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}

func endpointEvidence(t *testing.T) func(string, ...any) {
	path := filepath.Join("..", "..", ".theora", "evidence", "project-wake", t.Name()+".txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(file, "%s; %s/%s %s; temporary projects, local fake providers only\n", t.Name(), runtime.GOOS, runtime.GOARCH, runtime.Version())
	t.Cleanup(func() {
		fmt.Fprintf(file, "failed=%t\n", t.Failed())
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	return func(format string, args ...any) { t.Logf(format, args...); fmt.Fprintf(file, format+"\n", args...) }
}

// The test executable is also a real replaceable child. All provider/catalog
// endpoints come from localRunDeps, not host credentials or production URLs.
func TestProjectWakeChild(t *testing.T) {
	args := os.Args
	if len(args) < 3 || args[len(args)-2] != "project-wake-child" {
		return
	}
	project := args[len(args)-1]
	cfg, err := config.Load(filepath.Join(project, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _, _ = io.Copy(io.Discard, os.Stdin); cancel() }()
	if err := runEngine(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), localDeps(t), wakeAddress); err != nil && ctx.Err() == nil {
		t.Fatal(err)
	}
}

func startEndpointChild(t *testing.T, project string) (executionEndpoint, func()) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "-test.run=^TestProjectWakeChild$", "--", "project-wake-child", project)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		if err := input.Close(); err != nil {
			t.Error(err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("child: %v\n%s", err, output.String())
			}
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			<-done
			t.Error("child did not stop")
		}
	}
	t.Cleanup(stop)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	for {
		endpoint, err := readExecutionEndpoint(project)
		if err == nil && endpoint.PID == cmd.Process.Pid {
			return endpoint, stop
		}
		select {
		case err := <-done:
			stopped = true
			t.Fatalf("startup: %v\n%s", err, output.String())
		case <-deadline.C:
			stop()
			t.Fatalf("endpoint not published: %v", err)
		case <-ticker.C:
		}
	}
}

func endpointGitProject(t *testing.T, project string) {
	gitTest(t, project, "init", "-b", "main")
	writeTestFile(t, filepath.Join(project, ".gitignore"), ".theora/\n")
	writeTestFile(t, filepath.Join(project, "theora.gate.json"), `{"commands":[["go","version"]]}`)
	gitTest(t, project, "add", ".gitignore", "theora.gate.json")
	gitTest(t, project, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "fixture")
	writeTestFile(t, filepath.Join(project, ".theora", "config", "codex-auth.json"), `{"provider":"codex","access_token":"fixture","refresh_token":"fixture","account_id":"fixture","expires_at":"2099-01-01T00:00:00Z"}`)
}

func TestProjectExecutionEndpoint(t *testing.T) {
	record := endpointEvidence(t)
	a, _ := executionTestProject(t)
	b, _ := executionTestProject(t)
	endpointGitProject(t, a)
	endpointGitProject(t, b)
	first, stop := startEndpointChild(t, a)
	second, _ := startEndpointChild(t, b)
	if first.Address == second.Address || first.PID == second.PID {
		t.Fatal("children share identity", first, second)
	}
	for project, endpoint := range map[string]executionEndpoint{a: first, b: second} {
		root, err := executionProject(project)
		if err != nil || endpoint.Project != root || uiRunState(project) != fmt.Sprintf("running %d", endpoint.PID) {
			t.Fatal(endpoint, err)
		}
		conn, err := dialProjectWake(context.Background(), project, "")
		if err != nil {
			t.Fatal(err)
		}
		readNoTickByte(t, conn)
		conn.Close()
	}
	record("independent real children: A=%+v B=%+v; both tick through published endpoints", first, second)
	rejectEndpointRecords(t, a, first, second, record)
	stop()
	if _, err := os.Stat(runtimePath(a, "execution.json")); !os.IsNotExist(err) {
		t.Fatal("endpoint not removed at child exit", err)
	}
	if _, err := projectWakeAddress(context.Background(), a, ""); err == nil {
		t.Fatal("accepted stopped child")
	}
	// A dead child's old record remains unusable even if left after a crash.
	data, _ := json.Marshal(first)
	writeTestFile(t, runtimePath(a, "execution.json"), string(data))
	writeTestFile(t, filepath.Join(a, ".theora", "data", "run.lock"), fmt.Sprint(first.PID))
	if _, err := projectWakeAddress(context.Background(), a, ""); err == nil {
		t.Fatal("accepted dead pid")
	}
	next, _ := startEndpointChild(t, a)
	address, err := projectWakeAddress(context.Background(), a, "")
	if err != nil || next.PID == first.PID || address != next.Address {
		t.Fatalf("replacement: %+v %q %v", next, address, err)
	}
	record("replacement re-read: %+v (previous pid %d); dead pid rejected", next, first.PID)
	checkEndpointModes(t, a, record)
}

func rejectEndpointRecords(t *testing.T, project string, first, second executionEndpoint, record func(string, ...any)) {
	path := runtimePath(project, "execution.json")
	for _, invalid := range []executionEndpoint{
		{Project: first.Project, PID: second.PID, Address: first.Address},
		{Project: second.Project, PID: first.PID, Address: first.Address},
		{Project: first.Project, PID: first.PID, Address: "192.0.2.1:1234"},
		{Project: first.Project, PID: first.PID, Address: "localhost:1234"},
		{Project: first.Project, PID: first.PID, Address: "127.0.0.1:0"},
	} {
		data, _ := json.Marshal(invalid)
		writeTestFile(t, path, string(data))
		if _, err := dialProjectWake(context.Background(), project, ""); err == nil {
			t.Fatalf("accepted %+v", invalid)
		}
		record("rejected %+v", invalid)
	}
	for _, data := range []string{`{`, `{"project":"x","pid":1,"address":"127.0.0.1:1","extra":true}`} {
		writeTestFile(t, path, data)
		if _, err := projectWakeAddress(context.Background(), project, ""); err == nil {
			t.Fatal("accepted invalid JSON", data)
		}
	}
	data, _ := json.Marshal(first)
	writeTestFile(t, path, string(data)+`{}`)
	if _, err := readExecutionEndpoint(project); err == nil {
		t.Fatal("accepted trailing JSON")
	}
	writeTestFile(t, path, string(data))
	record("malformed, trailing and unknown-field JSON rejected")
}

func checkEndpointModes(t *testing.T, a string, record func(string, ...any)) {
	injected := "127.0.0.1:1234"
	if got, err := projectWakeAddress(context.Background(), a, injected); err != nil || got != injected {
		t.Fatal(got, err)
	}
	setEndpointContract(t, a, 0)
	if got, err := projectWakeAddress(context.Background(), a, ""); err != nil || got != wakeAddress {
		t.Fatal("contract 0", got, err)
	}
	if got, err := projectWakeAddress(context.Background(), filepath.Join(a, "missing-project"), ""); err == nil || got != "" {
		t.Fatal("missing database selected a default", got, err)
	}
	record("explicit injection retained; contract 0 resolves old address without dialing it; missing database rejected")
}

func projectWakeSettings(t *testing.T) {
	a, _ := executionTestProject(t)
	b, _ := executionTestProject(t)
	la, lb := endpointListener(t, a), endpointListener(t, b)
	for _, item := range []struct {
		project       string
		target, other *net.TCPListener
	}{{a, la, lb}, {b, lb, la}} {
		writeProviderLogin(t, authPath(item.project, "codex"), "codex", "fixture", time.Now().Add(time.Hour), time.Now())
		c := newConsoleControl(context.Background(), item.project, "", newConsoleSignals())
		c.loginRun = func(_ context.Context, provider, project string, _ io.Writer) error {
			writeProviderLogin(t, authPath(project, provider), provider, "fixture", time.Now().Add(time.Hour), time.Now())
			return nil
		}
		for name, action := range map[string]func() (consoleRow, int, error){
			"credits": func() (consoleRow, int, error) { return c.credits([]byte(`{"account":"codex","allow":true}`)) },
			"limits":  func() (consoleRow, int, error) { return c.limits([]byte(`{"max_parallel_tasks":2}`)) },
			"login": func() (consoleRow, int, error) {
				return c.provider(context.Background(), "/provider/login", []byte(`{"provider":"codex"}`))
			},
		} {
			if _, code, err := action(); code != 200 || err != nil {
				t.Fatal(name, code, err)
			}
			conn := acceptEndpoint(t, item.target)
			conn.Close()
			quietEndpoint(t, item.other)
		}
		if _, code, err := c.order([]byte(`{"provider":"codex","accounts":["codex"]}`)); code != 200 || err != nil {
			t.Fatal(code, err)
		}
		conn := acceptEndpoint(t, item.target)
		conn.Close()
		quietEndpoint(t, item.other)
		if _, code, err := c.disconnect([]byte(`{"provider":"codex","account":"codex"}`)); code != 200 || err != nil {
			t.Fatal(code, err)
		}
		conn = acceptEndpoint(t, item.target)
		conn.Close()
		quietEndpoint(t, item.other)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if c.engineRefreshed(ctx, "codex", "") {
			t.Fatal("refresh invented a new token")
		}
		conn = acceptEndpoint(t, item.target)
		conn.Close()
		quietEndpoint(t, item.other)
	}
}

func projectWakeRetarget(t *testing.T) {
	a, sa := executionTestProject(t)
	b, _ := executionTestProject(t)
	la, lb := endpointListener(t, a), endpointListener(t, b)
	ctx := context.Background()
	c := newConsoleControl(ctx, a, "", newConsoleSignals())
	seedTask(t, sa)
	target := ""
	input := consoleExecutionInput{Project: consoleProjectSources(a).Sources[0].ID, Scope: "project", Action: "start", Target: &target}
	bot := newTelegram(ctx, a, "", "http://127.0.0.1:1", newConsoleSignals())
	for _, listener := range []*net.TCPListener{la, nil} {
		if listener == nil {
			port, err := openWakePort("127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { port.listener.Close() })
			if _, err := publishExecutionEndpoint(a, port); err != nil {
				t.Fatal(err)
			}
			listener = port.listener.(*net.TCPListener)
		}
		control, err := sa.ExecutionControl(ctx)
		if err != nil {
			t.Fatal(err)
		}
		input.Expected = &control.Generation
		if _, code, err := c.execute(ctx, input); code != 200 || err != nil {
			t.Fatal(code, err)
		}
		conn := acceptEndpoint(t, listener)
		conn.Close()
		if text := bot.control(ctx, sa, "/stop"); text == "" {
			t.Fatal("Telegram returned no result")
		}
		conn = acceptEndpoint(t, listener)
		conn.Close()
		quietEndpoint(t, lb)
		if listener != la {
			quietEndpoint(t, la)
		}
	}
	foreign, err := readExecutionEndpoint(b)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(foreign)
	writeTestFile(t, runtimePath(a, "execution.json"), string(data))
	checkForeignExecution(t, c, sa, input, la, lb)
}

func checkForeignExecution(t *testing.T, c *consoleControl, sa *store.Store, input consoleExecutionInput, la, lb *net.TCPListener) {
	ctx := context.Background()
	before, err := sa.ExecutionControl(ctx)
	if err != nil {
		t.Fatal(err)
	}
	input.Expected = &before.Generation
	if _, code, err := c.execute(ctx, input); code != 500 || err == nil {
		t.Fatal(code, err)
	}
	quietEndpoint(t, la)
	quietEndpoint(t, lb)
	// Contract 1 validates the target endpoint before accepting new intent.
	control, err := sa.ExecutionControl(ctx)
	if err != nil || control != before {
		t.Fatal(control, err)
	}
}

func replaceEndpointListener(t *testing.T, project string) *net.TCPListener {
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { port.listener.Close() })
	if _, err := publishExecutionEndpoint(project, port); err != nil {
		t.Fatal(err)
	}
	return port.listener.(*net.TCPListener)
}

func endpointListener(t *testing.T, project string) *net.TCPListener {
	// Contract-1 execution consumers require the endpoint's supported parent.
	if err := writeParentState(project, parentState{PID: os.Getpid(), ExecutionContract: 1}); err != nil {
		t.Fatal(err)
	}
	port, publish, err := openExecutionPort(context.Background(), project, nil)
	if err != nil || !publish {
		t.Fatal(port, publish, err)
	}
	listener := port.listener.(*net.TCPListener)
	t.Cleanup(func() { listener.Close() })
	writeTestFile(t, filepath.Join(project, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	remove, err := publishExecutionEndpoint(project, port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := remove(); err != nil {
			t.Error(err)
		}
	})
	return listener
}

func acceptEndpoint(t *testing.T, listener *net.TCPListener) net.Conn {
	if err := listener.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func quietEndpoint(t *testing.T, listener *net.TCPListener) {
	if err := listener.SetDeadline(time.Now().Add(30 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err == nil {
		conn.Close()
		t.Fatal("wake reached the other project")
	}
	if timeout, ok := err.(net.Error); !ok || !timeout.Timeout() {
		t.Fatal(err)
	}
}
