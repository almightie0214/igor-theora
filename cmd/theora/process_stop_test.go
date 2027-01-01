package main_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 96: stopping a running Task through the console leaves that run canceled.
func TestSRTProcessConsoleStop(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := testdir.Home(t)
	repo := projectRepo(t)
	id := registerTask(t, home, profile, repo, "Publish the note", "The note is ready")
	configureModel(t, home, profile)
	started := make(chan struct{}, 1)
	const word = "멈춰 주세요."
	model := testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{
		"chat": testdir.Turns(testdir.CallReply("task_stop", "id", id), testdir.Text("멈췄습니다.")),
		"planner": func(r *http.Request, _ codex.Request) (codex.Response, error) {
			select {
			case started <- struct{}{}:
			default:
			}
			<-r.Context().Done()
			return codex.Response{}, r.Context().Err()
		},
	}))
	c := startConsole(t, home, profile, model)
	c.waitCleanup()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := "/api/tasks/" + id
	for _, via := range []string{"console", "tool"} {
		t.Log(via)
		attach := watchRun(t, c)
		c.call("POST", path+"/run", nil, 200)
		waitRunningTask(t, c, path, started, events)
		exited, runIO := attach()
		if exited == nil {
			t.Fatal("no running harness")
		}
		c.call("POST", path+"/run", nil, 409)
		var detail store.ConsoleDetail
		c.get(path, &detail)
		if detail.Summary.Display != "running" {
			t.Fatalf("live task: %+v", detail.Summary)
		}
		if via == "console" {
			c.call("POST", path+"/stop", nil, 200)
		} else {
			s := &chatSession{testConsole: c, events: c.events(ctx, ""), path: c.createConversation(repo, word)}
			ask := s.chatAskPath("task_stop")
			// The card and the conversation list say in words which Task stops.
			name := "Task 멈춤 · " + id + " Edition note"
			if p := s.view(s.path).Pending; p.Name != name || p.Summary != "" {
				t.Fatalf("stop card: %q, %q", p.Name, p.Summary)
			}
			if at := s.waitAttention(s.events, s.path, "wait"); at.Kind != "permission" || at.Line != "실행 중인 Task를 멈춰도 될까요? · "+id+" Edition note" {
				t.Fatalf("list: %+v", at)
			}
			c.call("POST", ask, map[string]string{"decision": "allow_once"}, 200)
		}
		if err := c.waitCanceled(ctx, id); err != nil {
			t.Fatal(err)
		}
		waitEvent[struct{}, consoleEvent](t, exited, nil, runIO, "stopped harness to exit")
		c.get(path, &detail)
		if detail.Summary.Display != "stopped" || detail.Summary.Reason != "canceled" {
			t.Fatalf("stopped task: %+v", detail.Summary)
		}
		checkStop(t, detail)
	}
}

// The run can fail before the model sees a request. Include its console diagnosis in that case.
func waitRunningTask(t *testing.T, c *testConsole, path string, started <-chan struct{}, events consoleEvents) {
	t.Helper()
	defer func() {
		if t.Failed() {
			detail, err := c.request("GET", path, nil, 200)
			t.Logf("Task before provider request: %s (%v)\n%s", detail, err, c.tail())
		}
	}()
	receive(t, started, events, "running Task's provider request")
}

// Subscribe before reading the list. A reset may hide a transition, but
// neither the reset itself nor repeated events for the same state buy time.
func (c *testConsole) waitCanceled(parent context.Context, id string) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	const idle = 30 * time.Second
	timer := time.AfterFunc(idle, cancel)
	defer timer.Stop()
	events := c.events(ctx, "")
	var status string
	for {
		tasks, err := c.stopRequest(ctx, "")
		if err != nil {
			return err
		}
		for _, task := range tasks {
			if task.ID != id {
				continue
			}
			if task.Status == "stopped" {
				if task.Reason != "canceled" {
					return fmt.Errorf("%s stopped with %q, expected canceled", id, task.Reason)
				}
				return nil
			}
			if task.Status != status {
				status = task.Status
				timer.Reset(idle)
			}
		}
		if err := waitTaskChange(ctx, events, id); err != nil {
			return err
		}
	}
}

func waitTaskChange(ctx context.Context, events consoleEvents, id string) error {
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for %s to be canceled: %w", id, ctx.Err())
		case event, ok := <-events.stream:
			if !ok {
				return fmt.Errorf("event stream closed before %s was canceled", id)
			}
			if event.Kind == "reset" {
				return nil
			}
			if event.Kind == "task_status" {
				var row store.Event
				if err := json.Unmarshal([]byte(event.Data), &row); err != nil {
					return err
				}
				if row.Task == id {
					return nil
				}
			}
		}
	}
}

func checkStop(t *testing.T, detail store.ConsoleDetail) {
	t.Helper()
	if len(detail.Decisions) == 0 || detail.Summary.Stop != nil {
		t.Fatal("missing stop status or unexpected explanation")
	}
	var stop map[string]any
	if err := json.Unmarshal(detail.Decisions[len(detail.Decisions)-1], &stop); err != nil {
		t.Fatal(err)
	}
	if stop["kind"] != "stop" || stop["choice"] != "canceled" {
		t.Fatal(stop)
	}
	for _, key := range []string{"actor", "situation", "reason"} {
		if _, exists := stop[key]; exists {
			t.Fatalf("stop recorded %s: %v", key, stop)
		}
	}
}

func TestConsoleRunStartupFailure(t *testing.T) {
	t.Parallel()
	t.Run("task locked before registration", func(t *testing.T) {
		j := consoleNewJob(t)
		provider := make(chatProvider)
		c := startConsole(t, j.home, j.profile, testdir.ModelServer(t, provider.chatServe))
		c.waitCleanup()
		release := holdTaskLock(t, filepath.Join(j.home, "data", "task-locks", fmt.Sprintf("%x.lock", sha256.Sum256([]byte(j.id)))))
		defer release()
		reason := string(c.call("POST", "/api/tasks/"+j.id+"/run", nil, 409))
		if !strings.Contains(reason, "잠금을 이미 사용 중") || strings.Contains(reason, "exit status") {
			t.Fatal(reason)
		}
		c.call("POST", "/api/tasks/T-9999/run", nil, 404)
		s := &chatSession{testConsole: c, events: c.events(t.Context(), ""), path: c.createConversation(j.repo, "Try again")}
		call := testdir.Call("task_run", "id", j.id)
		receive(t, provider, s.events, "run request").reply <- testdir.Reply(call)
		c.call("POST", s.chatAskPath("task_run"), map[string]string{"decision": "allow_once"}, 200)
		next := receive(t, provider, s.events, "start refusal")
		output := testdir.ToolOutput(next.input, call.CallID)
		next.reply <- testdir.Text("Locked.")
		if !strings.Contains(output, "잠금을 이미 사용 중") || strings.Contains(output, "exit status") {
			t.Fatal(output)
		}
	})
	t.Run("missing definition at run", func(t *testing.T) {
		t.Parallel()
		j := consoleNewJob(t)
		for _, args := range [][]string{{"rm", "theora.gate.json"}, {"commit", "-m", "Remove the definition after registration"}} {
			if _, err := testdir.Git(j.repo, args...); err != nil {
				t.Fatal(err)
			}
		}
		out, err := childCLI(t, j.home, j.profile, "", "run", j.id).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "base에 검사 정의가 없음") {
			t.Fatalf("waiting task without base definition: %s (%v)", out, err)
		}
	})
	j := consoleNewJob(t)
	away := j.repo + "-moved"
	if err := os.Rename(j.repo, away); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Rename(away, j.repo); err != nil {
			t.Error(err)
		}
	}()
	c := startConsole(t, j.home, j.profile, "")
	c.waitCleanup()
	path := "/api/tasks/" + j.id
	why := c.call("POST", path+"/run", nil, 409)
	var detail store.ConsoleDetail
	c.get(path, &detail)
	var body struct{ Error string }
	if err := json.Unmarshal(why, &body); err != nil {
		t.Fatal(err)
	}
	if detail.Summary.Display != "stopped" || detail.Summary.Stop == nil || body.Error == "" || body.Error != *detail.Summary.Stop {
		t.Fatalf("start failure: %s, %+v", why, detail.Summary)
	}
}
