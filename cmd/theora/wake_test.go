package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type wakeClock struct{ clock }

func (wakeClock) Wait(ctx context.Context, _ time.Duration) error {
	<-ctx.Done() // fallback timer never expires in this test
	return ctx.Err()
}

func TestWakePortTriggersTick(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	repo, err := gitops.Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := port.listener.Addr().String()
	role := engine.Role{ContextTokens: 1000}
	cfg := config.Default(dir, config.DefaultRoles(dir))
	ticks := make(chan struct{}, 16)
	e := engine.New(engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: tellScript(nil), Clock: wakeClock{},
		Limits: engineLimits(cfg), ProjectPath: dir, Branch: "main",
		Roles:     engine.Roles{Implementer: role, Reviewer: role, Maestro: role},
		AfterTick: func() { port.tick(); ticks <- struct{}{} }})
	go port.serve(e.Wake)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("Run: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("Run did not stop")
		}
		port.close()
	})
	select {
	case <-ticks:
	case <-time.After(10 * time.Second):
		t.Fatal("initial tick missing")
	}
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	readTickByte(t, conn)
	connectWake(address)
	readTickByte(t, conn) // retained clients see subsequent ticks too
}

func readTickByte(t *testing.T, conn net.Conn) {
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var data [1]byte
	if _, err := io.ReadFull(conn, data[:]); err != nil || data[0] != '\n' {
		t.Fatalf("tick notification: %q %v", data, err)
	}
}

func TestWakePortInUseRefusesRun(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_, number, _ := net.SplitHostPort(address)
	cfg := config.Default(t.TempDir(), "")
	code, err := runCommand(context.Background(), cfg, arguments{child: true, wakeAt: address}, io.Discard, io.Discard, nil)
	if code != 1 || err == nil || !strings.Contains(err.Error(), number+" 포트를 쓰는 프로세스를 종료하라") {
		t.Fatalf("busy port: exit %d, %v", code, err)
	}
	listener.Close()
	first := address
	var port *wakePort
	served, err := startOnTestPort(func() (string, error) {
		if first != "" {
			next := first
			first = ""
			return next, nil
		}
		return listenUITestPort()
	}, func(next string) error {
		opened, err := openWakePort(next)
		if err != nil {
			return err
		}
		port = opened
		return nil
	})
	if err != nil {
		t.Fatal("port was not reusable:", err)
	}
	go port.serve(func() {})
	port.close()
	port, err = openWakePort(served)
	if err != nil {
		t.Fatal("child shutdown did not free port:", err)
	}
	port.listener.Close()
	t.Run("parent exits instead of retrying", func(t *testing.T) {
		binary := buildChild(t, fmt.Sprintf("package main\nimport (\"os\"; \"fmt\")\nfunc main(){fmt.Fprintln(os.Stderr, %q); os.Exit(1)}", number+" 포트를 쓰는 프로세스를 종료하라"))
		var stderr bytes.Buffer
		opts := parentTestOptions(binary, io.Discard, &stderr)
		code, _ := runParent(context.Background(), cfg, []string{"run", "--child"}, opts)
		if code != 1 || len(opts.clock.(*parentClock).waits) != 0 {
			t.Fatalf("parent retried occupied port: %d %s", code, stderr.String())
		}
	})
}

func wakeWriteSetup(t *testing.T, command string) (string, *store.Store, []string) {
	dir, s := projectStore(t)
	if command == "goal add" {
		writeTestFile(t, filepath.Join(dir, "goal.json"), `{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t","title":"task","spec":"spec","touches":["t.txt"]}]}`)
		return dir, s, []string{"goal.json"}
	}
	ref := seedTask(t, s)
	run := seedRun(t, s, "implement", 1)
	switch command {
	case "task answer", "task retry":
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		failure := graph.GateFailed
		if command == "task answer" {
			failure = graph.NeedsInput
		}
		if err := s.FinishRun(context.Background(), run, "failed", failure, `{}`, store.Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: failure, Question: "Choose?", MaxAttempts: 1})
	case "goal update":
		writeTestFile(t, filepath.Join(dir, "goal.json"), `{"id":"g","title":"changed","spec":"spec","tasks":[{"id":"t","title":"task","spec":"changed","touches":["t.txt"]}]}`)
		return dir, s, []string{"goal.json"}
	case "goal close":
		return dir, s, []string{"g", "split"}
	}
	if command == "task retry" {
		return dir, s, []string{"g/t"}
	}
	return dir, s, []string{"g/t", "Option A"}
}

func wakeWriteSnapshot(s *store.Store, command string) error {
	ctx := context.Background()
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil {
		return err
	}
	want := graph.ReadyStatus
	if command == "goal close" {
		want = graph.Blocked
	}
	if task.Status != want {
		return fmt.Errorf("wake before transition: %+v", task)
	}
	if command == "goal update" && task.Spec != "changed" {
		return fmt.Errorf("wake before update: %+v", task)
	}
	if strings.HasPrefix(command, "task ") {
		runs, err := s.Runs(ctx, graph.TaskRef{GoalID: "g", ID: "t"}, nil)
		if err != nil {
			return err
		}
		events, err := s.Events(ctx, runs[0].ID)
		if err != nil {
			return err
		}
		if len(events) == 0 {
			return fmt.Errorf("wake before note commit")
		}
	}
	return nil
}

func TestWritesConnectWakePort(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"task answer", "task retry", "task tell", "goal add", "goal update", "goal close"} {
		t.Run(command, func(t *testing.T) { testWakeWrite(t, command, false, false) })
		t.Run(command+"/engine off", func(t *testing.T) { testWakeWrite(t, command, false, true) })
	}
	for _, command := range []string{"task answer", "task retry", "task tell", "goal close"} {
		t.Run("UI/"+command, func(t *testing.T) { testWakeWrite(t, command, true, false) })
		t.Run("UI/"+command+"/engine off", func(t *testing.T) { testWakeWrite(t, command, true, true) })
	}
}

func testWakeWrite(t *testing.T, command string, uiPost, closed bool) {
	dir, s, values := wakeWriteSetup(t, command)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	address := listener.Addr().String()
	observed := make(chan error, 1)
	if closed {
		listener.Close()
	} else {
		go func() {
			conn, err := listener.Accept()
			if err == nil {
				err = wakeWriteSnapshot(s, command)
				if err == nil {
					_ = conn.SetReadDeadline(time.Now().Add(time.Second))
					var data [1]byte
					_, readErr := conn.Read(data[:])
					if !errors.Is(readErr, io.EOF) {
						err = fmt.Errorf("write client did not close: %v", readErr)
					}
				}
				conn.Close()
			}
			observed <- err
		}()
	}
	if uiPost {
		form := url.Values{}
		key := "task"
		if command == "goal close" {
			key = "goal"
		}
		form.Set(key, values[0])
		if len(values) == 2 {
			key = "text"
			if command == "goal close" {
				key = "reason"
			}
			form.Set(key, values[1])
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1234/"+strings.ReplaceAll(command, " ", "/"), strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		out := httptest.NewRecorder()
		uiHandler(s, dir, "127.0.0.1:1234", address).ServeHTTP(out, req)
		if out.Code != 200 {
			t.Fatalf("UI write: %d %s", out.Code, out.Body)
		}
	} else {
		var stderr bytes.Buffer
		args := append(strings.Fields(command), values...)
		code := executeWithIssues(context.Background(), args, dir, io.Discard, &stderr, address, testIssues())
		if code != 0 {
			t.Fatalf("write: %d %s", code, stderr.String())
		}
	}
	if !closed {
		select {
		case err := <-observed:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("write did not connect wake port")
		}
	}
	if err := wakeWriteSnapshot(s, command); err != nil {
		t.Fatal(err)
	}
}

func TestWakePortDropsFailedClients(t *testing.T) {
	t.Parallel()
	conn, peer := net.Pipe()
	defer peer.Close()
	port := &wakePort{clients: map[net.Conn]bool{conn: true}}
	// The peer does not read. Its write deadline must prevent a stalled client
	// from holding the tick indefinitely, and remove the failed connection.
	port.tick()
	if len(port.clients) != 0 {
		t.Fatal("failed connection remained subscribed")
	}
	_ = peer.SetReadDeadline(time.Now().Add(time.Second))
	var data [1]byte
	if _, err := peer.Read(data[:]); !errors.Is(err, io.EOF) {
		t.Fatalf("failed connection was not closed: %v", err)
	}
}

func TestFailedWritesDoNotConnectWakePort(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	a := arguments{command: "task answer", values: []string{"g/t", "invalid"}, wakeAt: listener.Addr().String()}
	if code, _ := databaseCommand(context.Background(), a, dir, dir, io.Discard); code == 0 {
		t.Fatal("invalid answer accepted")
	}
	listener.(*net.TCPListener).SetDeadline(time.Now().Add(50 * time.Millisecond))
	if conn, err := listener.Accept(); err == nil {
		conn.Close()
		t.Fatal("failed write emitted wake")
	}
}
