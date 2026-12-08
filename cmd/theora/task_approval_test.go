package main_test

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func taskApprovalModel(r *http.Request, q codex.Request, working *atomic.Bool) (codex.Response, error) {
	if taskTool(q, "verdict") {
		return testdir.TaskReply(testdir.TaskCall("verdict", "missing", []string{})), nil
	}
	if !taskTool(q, "task_add") {
		if taskTool(q, "write") {
			// The implementer asks for work after its sandbox has started.
			working.Store(true)
		}
		return taskFinish(r, q)
	}
	last := q.Items[len(q.Items)-1]
	if last.Kind == "function_call_output" {
		// Relay the registration result the assistant actually received.
		return taskText(last.Output), nil
	}
	return taskProposal(), nil
}

func taskApprovalView(c *testConsole, path string) conversation.View {
	c.t.Helper()
	var v conversation.View
	c.get(path, &v)
	if v.Status == "error" {
		c.t.Fatal(v.Error)
	}
	return v
}

func taskApprovalCard(c *testConsole, events <-chan consoleEvent, path, contract string) string {
	c.t.Helper()
	var id string
	waitConsole(c.t, events, "registration card for "+contract, func() bool {
		p := taskApprovalView(c, path).Pending
		if p == nil {
			return false
		}
		if p.Tool != "task_add" || !strings.Contains(p.ContractText, contract) {
			c.t.Fatalf("unexpected approval card: %s %q", p.Tool, p.ContractText)
		}
		id = p.ID
		return true
	})
	return path + "/permissions/" + id
}

func taskStopApprovedRun(t *testing.T, c *testConsole, id string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 15*time.Second)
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
		t.Errorf("stop %s: %s", id, resp.Status)
	}
}

func taskApprovedRunStarted(c *testConsole, task store.TaskSummary, working bool) bool {
	c.t.Helper()
	if task.Title != "Publish the index" {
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

// Behavior 20: approving the specification in chat starts its linked Task, and a changed base contract requires fresh approval.
func TestSRTTaskApproveSpec(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := testdir.Home(t)
	if _, err := taskloop.PrepareHome(home); err != nil {
		t.Fatal(err)
	}
	chatConfig(t, home, profile)
	repo := chatRepo(t)
	var working atomic.Bool
	model := testdir.ModelServer(t, func(r *http.Request, q codex.Request) (codex.Response, error) {
		return taskApprovalModel(r, q, &working)
	})
	c := startConsole(t, home, profile, model)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := c.createConversation(repo, "Prepare and publish the index.")
	approve := map[string]string{"decision": "allow_once"}
	first := taskApprovalCard(c, events, path, "Check the project files.")
	const revised = "Check every chapter title against the index."
	testdir.Write(t, filepath.Join(repo, "CLAUDE.md"), revised)
	if _, err := testdir.Git(repo, "commit", "-am", "Revise the index contract"); err != nil {
		t.Fatal(err)
	}
	var runID string
	t.Cleanup(func() {
		if runID != "" {
			taskStopApprovedRun(t, c, runID)
		}
		taskWaitForRunExit(t, c, home)
	})
	c.call("POST", first, approve, http.StatusOK)
	waitConsole(t, events, "request to confirm the changed contract", func() bool {
		v := taskApprovalView(c, path)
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
	c.call("POST", path+"/messages", map[string]string{"text": "Register the index specification under the revised contract."}, http.StatusOK)
	c.call("POST", taskApprovalCard(c, events, path, revised), approve, http.StatusOK)
	waitConsole(t, events, "the linked Task to execute the approved specification", func() bool {
		for _, task := range taskApprovalView(c, path).Tasks {
			runID = task.ID
			return taskApprovedRunStarted(c, task, working.Load())
		}
		return false
	})
}
