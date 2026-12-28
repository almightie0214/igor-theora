package main_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func taskApprovalCard(c *testConsole, events consoleEvents, path, contract string) string {
	c.t.Helper()
	var id string
	waitConsole(c.t, events, "registration card for "+contract, func() bool {
		p := c.view(path).Pending
		if p == nil {
			return false
		}
		if p.Tool != "task_add" || !strings.Contains(p.Tasks[0].ContractText, contract) || !strings.Contains(p.Tasks[0].GateText, `"checks"`) {
			c.t.Fatalf("unexpected approval card: %s %+v", p.Tool, p.Tasks)
		}
		id = p.ID
		return true
	})
	return path + "/asks/" + id
}

func taskStopApprovedRun(t *testing.T, c *testConsole, id string, events consoleEvents) {
	t.Helper()
	ctx, cancel := testdir.IdleContext(t.Context(), events.stream, 15*time.Second, events.activity)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", c.base+"/api/tasks/"+id+"/stop", nil)
	if err != nil {
		t.Error(err)
		return
	}
	req.Header.Set("Origin", c.base)
	resp, err := c.client.Do(req)
	if err != nil {
		t.Error(err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusConflict {
		t.Errorf("stop %s: %s", id, responseDetail(resp))
	}
}

func taskApprovedRunStarted(c *testConsole, task store.TaskSummary, working bool) bool {
	c.t.Helper()
	if task.Title != "Index publication" {
		c.t.Fatalf("unexpected linked Task %s: %q", task.ID, task.Title)
	}
	switch task.Status {
	case "running", "landing":
		return working
	case "stopped":
		if !working {
			var d store.ConsoleDetail
			c.get("/api/tasks/"+task.ID, &d)
			if d.Summary.Stop != nil {
				c.t.Fatal(*d.Summary.Stop)
			}
			c.t.Fatalf("Task stopped before the implementer started: %s", task.Reason)
		}
		return true
	}
	return false
}

// Behavior 20: approving the specification in chat starts its linked Task, leaves alone what the person takes out, and a changed base contract requires fresh approval.
func TestSRTTaskApproveSpec(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	origin := testdir.New(t)
	mustGit(t, origin, "init", "--bare")
	mustGit(t, repo, "remote", "add", "origin", origin)
	var working atomic.Bool
	answers := taskAnswers()
	author, review := answers["author"], answers["review"]
	answers["author"] = func(r *http.Request, q codex.Request) (codex.Response, error) {
		// The first request shows that the implementer has started.
		working.Store(true)
		return author(r, q)
	}
	verdict := testdir.Fixed(testdir.CallReply("verdict", "missing", []string{}))
	answers["review"] = testdir.Steps(verdict, verdict, verdict, verdict, review)
	answers["chat"] = testdir.Steps(
		testdir.Fixed(taskProposal()), chatToolReply(t, "", testdir.Text("검사 정의 파일이 필요합니다."), "theora.gate.json", `"prepare"`, "검사를 직접 돌려 확인하지 않아도 된다"),
		testdir.Fixed(taskProposal()), chatToolReply(t, "", testdir.Text("검사 정의 형식이 잘못됐습니다."), "검사 정의 형식 오류"),
		testdir.Fixed(taskProposal()), chatToolReply(t, "", testdir.Text("검사 경로가 없습니다."), "검사 경로", "untracked.txt"),
		testdir.Fixed(taskProposal()),
		chatToolReply(t, "", testdir.Text("계약을 다시 확인해 주세요."), "계약", "확인"),
		testdir.Fixed(taskProposal()), chatToolReply(t, "", testdir.Text("검사 정의를 다시 확인해 주세요."), "승인 대기 중 검사 정의가 바뀜", "확인한 뒤 다시 등록"),
		testdir.Fixed(taskProposal("Cover design")), chatToolReply(t, "", testdir.Text("Task registered."), "등록, 실행 시작", "origin에 main 브랜치가 없어 먼저 push했음", "Cover design: 사람이 카드에서 빼서 등록하지 않음"))
	model := testdir.ModelServer(t, testdir.ByModel(answers))
	c := startConsole(t, home, profile, model)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path, setDefinition := checkTaskGateRegistration(t, c, events, repo)
	approve := map[string]string{"decision": "allow_once"}
	first := taskApprovalCard(c, events, path, "Check the project files.")
	const revised = "Check every chapter title against the index."
	testdir.Write(t, filepath.Join(repo, "CLAUDE.md"), revised)
	if _, err := testdir.Git(repo, "commit", "-am", "Revise the index contract"); err != nil {
		t.Fatal(err)
	}
	attach := watchRun(t, c)
	var runID string
	defer func() {
		exited, runIO := attach()
		if runID != "" {
			taskStopApprovedRun(t, c, runID, events)
		}
		if exited != nil {
			waitEvent(t, exited, events.stream, runIO, "detached run to exit after stop")
		}
	}()
	c.call("POST", first, approve, http.StatusOK)
	waitConsole(t, events, "request to confirm the changed contract", func() bool {
		v := c.view(path)
		if len(v.Tasks) != 0 {
			runID = v.Tasks[0].ID
			t.Fatal("approval of the old contract registered a Task")
		}
		for _, i := range v.Items {
			if i.Kind == "assistant" && strings.Contains(i.Text, "계약") && strings.Contains(i.Text, "확인") {
				return v.Status == "idle"
			}
		}
		return false
	})
	c.sendMessage(path, "Register the index specification under the revised contract.")
	second := taskApprovalCard(c, events, path, revised)
	setDefinition(`{"checks":[{"run":"echo revised"}]}`)
	c.call("POST", second, approve, http.StatusOK)
	checkRejectedTask(t, c, events, path, "검사 정의를 다시 확인해 주세요.")
	c.sendMessage(path, "Register after reviewing the revised definition.")
	last := taskApprovalCard(c, events, path, revised)
	base := mustGit(t, repo, "rev-parse", "main")
	if refs := mustGit(t, origin, "for-each-ref"); refs != "" {
		t.Fatalf("pushed before approval: %s", refs)
	}
	card := c.view(path).Pending.Tasks[0]
	if push := card.BasePush; push == nil || push.Commit != base[:7] || push.Count != mustGit(t, repo, "rev-list", "--count", base) || !strings.Contains(card.GateText, "echo revised") {
		t.Fatalf("registration preview: %+v, %s", push, card.GateText)
	}
	approveWhileReading(t, c, path, last)
	waitConsole(t, events, "the linked Task to execute the approved specification", func() bool {
		for _, task := range c.view(path).Tasks {
			runID = task.ID
			return taskApprovedRunStarted(c, task, working.Load())
		}
		return false
	})
	mustGit(t, origin, "merge-base", "--is-ancestor", base, "main")
	var detail struct {
		Controls struct {
			Tokens int `json:"max_tokens"`
		}
	}
	c.get("/api/tasks/"+runID, &detail)
	if detail.Controls.Tokens != 100000 {
		t.Fatal(detail)
	}
	if tasks := c.view(path).Tasks; len(tasks) != 1 {
		t.Fatalf("registered what the person took out: %+v", tasks)
	}
}

func checkTaskGateRegistration(t *testing.T, c *testConsole, events consoleEvents, repo string) (string, func(string)) {
	t.Helper()
	gatePath := filepath.Join(repo, "theora.gate.json")
	git := func(args ...string) {
		t.Helper()
		if _, err := testdir.Git(repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	git("rm", "theora.gate.json")
	git("commit", "-m", "Remove the definition")
	path := c.createConversation(repo, "Prepare and publish the index.")
	setDefinition := func(contents string) {
		t.Helper()
		testdir.Write(t, gatePath, contents)
		git("add", "theora.gate.json")
		git("commit", "-m", "Update the definition")
	}
	checkRejectedTask(t, c, events, path, "검사 정의 파일이 필요합니다.")
	setDefinition(`{"checks":[]}`)
	c.sendMessage(path, "Try registering with the first definition.")
	checkRejectedTask(t, c, events, path, "검사 정의 형식이 잘못됐습니다.")
	setDefinition(`{"checks":[{"run":"echo ready","paths":["untracked.txt"]}]}`)
	testdir.Write(t, filepath.Join(repo, "untracked.txt"), "not in base")
	c.sendMessage(path, "Try registering with the scoped definition.")
	checkRejectedTask(t, c, events, path, "검사 경로가 없습니다.")
	setDefinition(`{"checks":[{"run":"echo ready","paths":["CLAUDE.md"]}]}`)
	c.sendMessage(path, "Register with the corrected definition.")
	return path, setDefinition
}

func checkRejectedTask(t *testing.T, c *testConsole, events consoleEvents, path, reply string) {
	t.Helper()
	waitConsole(t, events, reply, func() bool {
		v := c.view(path)
		if len(v.Tasks) != 0 || v.Pending != nil {
			t.Fatalf("rejected registration opened a card or registered: %+v", v)
		}
		for _, item := range v.Items {
			if item.Kind == "assistant" && strings.Contains(item.Text, reply) {
				return v.Status == "idle"
			}
		}
		return false
	})
}

func approveWhileReading(t *testing.T, c *testConsole, path, last string) {
	// A response may still be encoding the pending specification when
	// the person's overrides arrive.
	reads := make(chan error, 8)
	for range cap(reads) {
		go func() {
			resp, err := c.client.Get(c.base + path)
			if err == nil {
				var v struct {
					Pending *struct {
						Tasks []struct {
							Spec struct {
								Controls struct {
									Tokens int `json:"max_tokens"`
								} `json:"controls"`
							}
						}
					}
				}
				err = json.NewDecoder(resp.Body).Decode(&v)
				resp.Body.Close()
				if v.Pending != nil && v.Pending.Tasks[0].Spec.Controls.Tokens != 0 {
					err = errors.New("공개한 등록 명세가 바뀌었습니다")
				}
			}
			reads <- err
		}()
	}
	c.call("POST", last, map[string]any{"decision": "allow_once", "skip": []int{1}, "controls": map[string]int{"max_tokens": 100000}}, http.StatusOK)
	for range cap(reads) {
		if err := <-reads; err != nil {
			t.Error(err)
		}
	}
}
