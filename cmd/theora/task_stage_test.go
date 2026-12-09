package main_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behaviors H4 and H5: a paused definition session identifies itself in both the live console and the run terminal.
func TestSRTTaskDefinitionProgress(t *testing.T) {
	testdir.SRT(t)
	home, profile := configuredHome(t)
	repo := filepath.Join(testdir.New(t), "project")
	if err := testdir.Seed(repo, map[string]string{"README": "Index project"}); err != nil {
		t.Fatal(err)
	}
	id := registerTask(t, home, profile, repo, "Write the index", "Index is complete")
	c := startConsole(t, home, profile, "")
	model, request, allowReply := heldDefinition(t)
	log, err := os.Create(filepath.Join(testdir.New(t), "run.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	child := childCLI(t, home, profile, model, "run", id)
	idle, cancel := testdir.IdleContext(t.Context(), c.events(t.Context(), ""), 30*time.Second)
	defer cancel()
	run := exec.CommandContext(idle, child.Path, child.Args[1:]...)
	run.Env = child.Env
	run.Stdout, run.Stderr = log, log
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	waitChildren := trackConsole(t, run.Process)
	defer waitChildren()
	done := make(chan struct{})
	var runErr error
	go func() { runErr = run.Wait(); close(done) }()
	output := func() string {
		b, err := os.ReadFile(log.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	defer func() { allowReply(); <-done }()
	select {
	case <-request:
	case <-done:
		t.Fatalf("run ended before definition request: %v\n%s", runErr, output())
	case <-idle.Done():
		t.Fatal(context.Cause(idle), output())
	}
	var d struct {
		Stage struct {
			Name    string
			Started string `json:"started_at"`
			Session int64  `json:"session_id"`
		}
		Sessions []struct {
			ID   int64
			Role string
		}
	}
	c.get("/api/tasks/"+id, &d)
	t.Run("console", func(t *testing.T) {
		if _, err := time.Parse(time.RFC3339Nano, d.Stage.Started); err != nil || d.Stage.Name != "검사 정의 생성" ||
			len(d.Sessions) != 1 || d.Sessions[0].Role != "gate-init" || d.Stage.Session != d.Sessions[0].ID {
			t.Fatalf("active definition stage: %+v", d)
		}
	})
	t.Run("terminal", func(t *testing.T) {
		if len(d.Sessions) != 1 || !regexp.MustCompile(fmt.Sprintf(`(?m)^\d\d:\d\d:\d\d 검사 정의 생성 %d\r?$`, d.Sessions[0].ID)).MatchString(output()) {
			t.Fatalf("missing definition session: %s", output())
		}
		allowReply()
		select {
		case <-done:
			if runErr != nil {
				t.Fatalf("run: %v\n%s", runErr, output())
			}
		case <-idle.Done():
			t.Fatal(context.Cause(idle), output())
		}
		lines := output()
		for _, stage := range []string{"정의 확인 echo prepare", "base 검사 echo ready", "조각 진행 [0-9]+", "검사 echo ready", "최종 리뷰 [0-9]+", "착륙"} {
			if !regexp.MustCompile(`(?m)^\d\d:\d\d:\d\d ` + stage + `\r?$`).MatchString(lines) {
				t.Errorf("missing %s in %s", stage, lines)
			}
		}
	})
}

func heldDefinition(t *testing.T) (string, <-chan struct{}, func()) {
	t.Helper()
	request, release := make(chan struct{}), make(chan struct{})
	model := testdir.ModelServer(t, func(r *http.Request, q codex.Request) (codex.Response, error) {
		if !strings.Contains(q.Instructions, "theora.gate.json을 작성") {
			return taskFinish(r, q)
		}
		select {
		case <-request:
			return codex.Response{}, &testdir.HTTPError{Status: 400, Body: "unexpected second proposal"}
		default:
			close(request)
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return codex.Response{}, r.Context().Err()
		}
		return testdir.CallReply("report", "status", "done", "summary", `{"prepare":["echo prepare"],"checks":[{"run":"echo ready"}]}`), nil
	})
	return model, request, sync.OnceFunc(func() { close(release) })
}
