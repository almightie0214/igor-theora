package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Run the CLI dispatcher in another process so the startup notifier never
// changes while this process's parallel Store fixtures are running.
func TestHubProcess(t *testing.T) {
	index := slices.Index(os.Args, "--hub-process")
	if index < 0 {
		return
	}
	home := os.Args[index+1]
	for _, key := range []string{"HOME", "USERPROFILE"} {
		if err := os.Setenv(key, home); err != nil {
			t.Fatal(err)
		}
	}
	args := os.Args[index+2:]
	if args[0] == "projection" {
		checkProjectionAfterCommand(t, args[1])
		return
	}
	if args[0] == "engine" {
		hubEngineProcess(t, args[1])
		return
	}
	if args[0] == "local" {
		hubLocalProcess(t, args[1])
		return
	}
	hub := &changeHub{}
	store.SetCommitNotifier(hub.commit)
	ctx := context.WithValue(t.Context(), changeHubKey{}, hub)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if code := execute(ctx, args, cwd, os.Stdout, os.Stderr, testWakeAddress(t)); code != 0 {
		t.Fatal("CLI exit", code)
	}
}

func hubCommand(t *testing.T, args ...string) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), binary, append([]string{"-test.run=^TestHubProcess$", "--", "--hub-process", home}, args...)...)
	if data, err := command.CombinedOutput(); err != nil {
		t.Fatalf("child %v: %v\n%s", args, err, data)
	}
}

func hubEngineProcess(t *testing.T, project string) {
	notices := hubPort(t)
	store.SetCommitNotifier((&changeHub{}).commit)
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	repo, err := gitops.Open(t.Context(), project, "main")
	if err != nil {
		t.Fatal(err)
	}
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cfg := config.Default(project, config.DefaultRoles(project))
	role := engine.Role{ContextTokens: 1000}
	ticks := make(chan struct{}, 1)
	deps := engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: tellScript(nil), Clock: wakeClock{}, Limits: engineLimits(cfg), ProjectPath: project, Branch: "main", Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role}, AfterTick: func() { ticks <- struct{}{} }, StateChanged: func() { sendChange(project, []string{"run.state"}) }}
	done := make(chan error, 1)
	go func() { done <- serveChild(ctx, project, deps, port, nil, nil) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(15 * time.Second):
			t.Error("child did not stop")
		}
	}()
	awaitSignal(t, ticks)
	awaitHub(t, notices, project, "tasks", "run.state")
	drainHub(notices)
	connectWake(port.listener.Addr().String())
	awaitSignal(t, ticks) // The same engine has now completed an unchanged tick.
	select {
	case notice := <-notices:
		t.Fatal("idle tick notified the hub", notice)
	case <-time.After(100 * time.Millisecond):
	}
}

func drainHub(notices <-chan changeNotice) {
	quiet := time.NewTimer(100 * time.Millisecond)
	defer quiet.Stop()
	for {
		select {
		case <-notices:
			quiet.Reset(100 * time.Millisecond)
		case <-quiet.C:
			return
		}
	}
}

func hubLocalProcess(t *testing.T, project string) {
	hub := &changeHub{}
	store.SetCommitNotifier(hub.commit)
	ctx := context.WithValue(t.Context(), changeHubKey{}, hub)
	signals := newConsoleSignals()
	stop, err := startChangeHub(ctx, project, signals)
	if err != nil {
		t.Fatal(err)
	}
	stop() // No TCP listener/address remains: UI commits must go directly in-process.
	changes, take, remove := signals.subscribe()
	defer remove()
	<-changes
	take()
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetGoalStopped(t.Context(), "g", true); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, changes)
}

func TestHubReceivesUICommitDirectly(t *testing.T) {
	projectHome(t)
	project, s := projectStore(t)
	seedTask(t, s)
	hubCommand(t, "local", project)
}

func hubPort(t *testing.T) <-chan changeNotice {
	projectHome(t)
	notices := make(chan changeNotice, 100)
	stop, err := openChangeHub(func(project string, tables []string) { notices <- changeNotice{project, tables} })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	return notices
}

func awaitHub(t *testing.T, notices <-chan changeNotice, project string, tables ...string) {
	pending := make(map[string]bool)
	for _, table := range tables {
		pending[table] = true
	}
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	for {
		select {
		case notice := <-notices:
			if notice.Project != project {
				t.Fatalf("foreign project: %+v", notice)
			}
			for _, table := range notice.Tables {
				delete(pending, table)
			}
			if len(pending) == 0 {
				return
			}
		case <-timer.C:
			t.Fatalf("missing %v from %s", pending, project)
		}
	}
}

func TestHubReceivesEngineCommit(t *testing.T) {
	projectHome(t)
	project := readyRunProject(t)
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	if _, err := s.SetRunControl(t.Context(), store.RunControl{Mode: store.ControlStopped}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	hubCommand(t, "engine", project)
}

func TestHubReceivesCLIWithoutEngine(t *testing.T) {
	notices := hubPort(t)
	project, s := projectStore(t)
	seedTask(t, s)
	hubCommand(t, "goal", "stop", "g", "--project", project)
	awaitHub(t, notices, project, "goals")
	goal, err := s.Goal(t.Context(), "g")
	if err != nil || !goal.Stopped {
		t.Fatal(goal, err)
	}
	path, err := changeAddressPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	hubCommand(t, "goal", "start", "g", "--project", project)
	writeTestFile(t, path, "127.0.0.1:0")
	hubCommand(t, "goal", "stop", "g", "--project", project)
}

func TestHubReceivesParentState(t *testing.T) {
	notices := hubPort(t)
	project := t.TempDir()
	if err := recordParentStop(t.Context(), project, clock{}, parentState{PID: os.Getpid()}, "exit", nil); err != nil {
		t.Fatal(err)
	}
	awaitHub(t, notices, project, "run.state")
	state, err := readRunState(project)
	if err != nil || !strings.Contains(string(state["parent"]), `"stop_reason":"exit"`) {
		t.Fatal(state, err)
	}
	// A failed write must not emit a successful-state notice.
	writeTestFile(t, filepath.Join(project, ".theora", "data", "run.state"), "not json")
	if err := writeParentState(project, parentState{}); err == nil {
		t.Fatal("invalid state accepted")
	}
	select {
	case notice := <-notices:
		t.Fatal("failed write notified", notice)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestHubAddressFileLifecycle(t *testing.T) {
	projectHome(t)
	path, err := changeAddressPath()
	if err != nil {
		t.Fatal(err)
	}
	for _, replaced := range []bool{false, true} {
		stop, err := openChangeHub(func(string, []string) {})
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil || len(data) == 0 || !strings.HasPrefix(string(data), "127.0.0.1:") {
			t.Fatal(string(data), err)
		}
		probe := filepath.Join(t.TempDir(), "mode")
		writeTestFile(t, probe, "0600 probe")
		mode, err := os.Stat(probe)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != mode.Mode().Perm() {
			t.Fatal(info, err)
		}
		if replaced {
			writeTestFile(t, path, "another UI")
		}
		stop()
		data, err = os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) != !replaced {
			t.Fatal("wrong address lifetime", string(data), err)
		}
		if replaced && string(data) != "another UI" {
			t.Fatal("removed replacement", string(data), err)
		}
	}
}

func TestHubUIAddressLifecycle(t *testing.T) {
	projectHome(t)
	project, s := projectStore(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- serveConsole(ctx, s, project, "127.0.0.1:0", "127.0.0.1:0") }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(15 * time.Second):
			t.Error("UI did not stop")
		}
		path, err := changeAddressPath()
		if err != nil {
			t.Error(err)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Error("UI left its change address", err)
		}
	}()
	path, err := changeAddressPath()
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		if data, err := os.ReadFile(path); err == nil && len(data) != 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("UI did not publish its change address")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestHubProjectAdd(t *testing.T) {
	projectHome(t)
	project, _ := projectStore(t)
	signals := newConsoleSignals()
	stop, err := startChangeHub(t.Context(), project, signals)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	changes, take, remove := signals.subscribe()
	defer remove()
	<-changes
	take()
	added := projectRepo(t, true)
	hubCommand(t, "project", "add", added)
	awaitSignal(t, changes)
	signals.hub.mu.Lock()
	sources := signals.hub.sources
	signals.hub.mu.Unlock()
	if len(sources.Sources) != 2 || sources.Sources[1].Path != added {
		t.Fatal(sources)
	}
	external := newConsoleSignals()
	signals.mu.Lock()
	signals.streams = map[*consoleSignals]map[string]bool{external: {sources.Sources[1].ID: true}}
	signals.mu.Unlock()
	externalChanges, externalTake, detach := external.subscribe()
	defer detach()
	<-externalChanges
	externalTake()
	s, err := store.Open(filepath.Join(added, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	seedTask(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	hubCommand(t, "goal", "stop", "g", "--project", added)
	awaitSignal(t, externalChanges)
}

func TestHubNonDBSignals(t *testing.T) {
	projectHome(t)
	project, s := projectStore(t)
	seedTask(t, s)
	c := newConsoleControl(t.Context(), project, "127.0.0.1:1", newConsoleSignals())
	stop, err := startChangeHub(t.Context(), project, c.signals)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	changes, take, remove := c.signals.subscribe()
	defer remove()
	<-changes
	take()
	if _, code, err := c.inboxDismiss(t.Context(), []byte(`{"keys":["unknown"]}`), s); err != nil || code != 200 {
		t.Fatal(code, err)
	}
	awaitSignal(t, changes)
	take()
	for _, failure := range []error{nil, errors.New("login failed")} {
		release := make(chan struct{})
		c.loginRun = func(_ context.Context, _, _ string, out io.Writer) error {
			fmt.Fprintln(out, "https://example.invalid/login")
			<-release
			return failure
		}
		if _, code, err := c.provider(t.Context(), "/provider/connect", []byte(`{"provider":"claude"}`)); err != nil || code != 200 {
			t.Fatal(code, err)
		}
		awaitSignal(t, changes)
		take() // Login became active before asynchronous completion.
		close(release)
		awaitSignal(t, changes)
		take()
	}
}

func TestUIEventsOnEngineConnection(t *testing.T) {
	project, _ := projectStore(t)
	signals := newConsoleSignals()
	changes, take, remove := signals.subscribe()
	defer remove()
	<-changes
	take()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); signals.watchTicks(ctx, project, listener.Addr().String(), nil, nil) }()
	defer func() { cancel(); <-done }()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	awaitSignal(t, changes)
	// Publish calls can be observed separately; collect both connection bits.
	bits := take()
	if bits != 3 {
		awaitSignal(t, changes)
		bits |= take()
	}
	if bits != 3 {
		t.Fatal(bits)
	}
	select {
	case <-changes:
		if bits := take(); bits != 0 {
			t.Fatal("duplicate connection change", bits)
		}
	default:
	}
	for range 3 {
		if _, err := conn.Write([]byte("\n")); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-changes:
		t.Fatal("tick byte caused a UI change", take())
	case <-time.After(50 * time.Millisecond):
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, changes)
	bits = take()
	if bits != 3 {
		awaitSignal(t, changes)
		bits |= take()
	}
	if bits != 3 {
		t.Fatal(bits)
	}
}

func TestHubRejectsInvalidLines(t *testing.T) {
	notices := hubPort(t)
	path, _ := changeAddressPath()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	valid, _ := json.Marshal(changeNotice{project, []string{"tasks"}})
	for _, line := range []string{"{", `{"project":"relative","tables":["tasks"]}`, `{"project":"/x","tables":[2]}`, `{"project":"/x","tables":null}`, string(valid[:len(valid)-1]) + `,"other":true}`, strings.Repeat("x", 65537)} {
		conn, err := net.Dial("tcp", string(data))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(conn, line)
		conn.Close()
	}
	conn, err := net.Dial("tcp", string(data))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(conn, string(valid)) // A JSON object without a newline is not a change line.
	conn.Close()
	sendChange(project, []string{"tasks"})
	awaitHub(t, notices, project, "tasks")
	select {
	case notice := <-notices:
		t.Fatal("invalid line accepted", notice)
	case <-time.After(30 * time.Millisecond):
	}
}
