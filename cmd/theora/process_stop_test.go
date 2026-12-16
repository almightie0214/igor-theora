package main_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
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
	const why = "표지를 먼저 확인하려고 멈춰 주세요."
	model := testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{
		"chat": testdir.Turns(testdir.CallReply("task_stop", "id", id, "reason", why), testdir.Text("멈췄습니다.")),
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
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := "/api/tasks/" + id
	for _, want := range []store.StopRequest{
		{By: "person", Where: "콘솔 멈춤 단추", Why: "사람이 멈춤"},
		{By: "conversation", Where: "대화 도우미", Why: why},
	} {
		t.Log(want.Where)
		attach := watchRun(t, c)
		c.call("POST", path+"/run", nil, 200)
		receive(t, started, events, "running Task's provider request")
		exited := attach()
		if exited == nil {
			t.Fatal("no running harness")
		}
		c.call("POST", path+"/run", nil, 409)
		var detail store.ConsoleDetail
		c.get(path, &detail)
		if detail.Summary.Display != "running" {
			t.Fatalf("live task: %+v", detail.Summary)
		}
		if want.By == "person" {
			c.call("POST", path+"/stop", nil, 200)
		} else {
			s := &chatSession{testConsole: c, events: c.events(ctx, ""), path: c.createConversation(repo, why)}
			ask := s.chatAskPath("task_stop")
			// The card and the conversation list say in words which Task stops and why, not the call's JSON.
			name := "Task 멈춤 · " + id + " Edition note"
			if p := s.view(s.path).Pending; p.Name != name || p.Summary != "이유: "+why {
				t.Fatalf("stop card: %q, %q", p.Name, p.Summary)
			}
			var rows []conversation.ListEntry
			s.get("/api/conversations", &rows)
			if !slices.ContainsFunc(rows, func(r conversation.ListEntry) bool { return r.AskSummary == name }) {
				t.Fatalf("list: %+v", rows)
			}
			c.call("POST", ask, map[string]string{"decision": "allow_once"}, 200)
		}
		waitCtx, stopWait := context.WithTimeout(ctx, 30*time.Second)
		waitTaskStatus(t, waitCtx, events, id, "canceled")
		stopWait()
		c.get(path, &detail)
		if detail.Summary.Display != "stopped" || detail.Summary.Reason != "canceled" {
			t.Fatalf("stopped task: %+v", detail.Summary)
		}
		waitEvent(t, exited, events, "stopped harness to exit")
		checkStop(t, detail, want)
	}
}

func checkStop(t *testing.T, detail store.ConsoleDetail, want store.StopRequest) {
	t.Helper()
	var stop struct {
		Kind, Actor, Situation, Reason, Choice string
		ProviderDetail                         string `json:"provider_detail"`
	}
	if len(detail.Decisions) == 0 {
		t.Fatal("no stop record")
	}
	if err := json.Unmarshal(detail.Decisions[len(detail.Decisions)-1], &stop); err != nil {
		t.Fatal(err)
	}
	if stop.Kind != "stop" || stop.Actor != want.By || stop.Situation != want.Where || stop.Reason != want.Why || stop.Choice != "canceled" || stop.ProviderDetail != "" {
		t.Fatalf("user stop recorded as provider failure: %+v", stop)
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
