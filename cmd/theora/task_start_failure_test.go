package main_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Remove only this Task's executable at the model request immediately
// preceding each launch. Observe the result through the console and Git.
func TestTaskSandboxStartupFailure(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"implementation", "conflict", "piece review", "cause check", "final review"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			j := consoleNewJob(t)
			c := startConsole(t, j.home, j.profile, "")
			c.waitCleanup()
			exe := filepath.Join(testdir.New(t), filepath.Base(binaryPath("theora-worker")))
			if err := copyExecutable(binaryPath("theora-worker"), exe); err != nil {
				t.Fatal(err)
			}
			remove := func(codex.Request) {
				if err := os.Remove(exe); err != nil {
					t.Error(err)
				}
			}
			answers := j.startFailureAnswers(role, remove)
			var calls atomic.Int32
			model := testdir.ByModel(answers)
			server := testdir.TaskModel(t, func(r *http.Request, q codex.Request) (codex.Response, error) {
				calls.Add(1)
				return model(r, q)
			})
			opts := taskOptions(j.home, j.profile)
			opts.WorkerExe = exe
			err := testdir.RunTask(t.Context(), j.id, server, opts)
			if err == nil || !strings.Contains(err.Error(), "샌드박스 시작 실패") || !strings.Contains(err.Error(), filepath.Base(exe)) {
				t.Fatalf("expected startup failure, got %v", err)
			}
			want := map[string]int32{"implementation": 1, "conflict": 3, "piece review": 3, "cause check": 5, "final review": 3}
			if got := calls.Load(); got != want[role] {
				t.Fatalf("model calls: %d, want %d", got, want[role])
			}
			j.checkStartupFailure(c, role)
			if role == "final review" {
				j.retryReview(opts, remove)
				var detail store.ConsoleDetail
				c.get("/api/tasks/"+j.id, &detail)
				if detail.Summary.Reason != "passed" {
					t.Fatalf("review retry: %+v", detail.Summary)
				}
			}
		})
	}
}

func (j *consoleJob) startFailureAnswers(role string, remove func(codex.Request)) map[string]testdir.Answer {
	answers := j.answers()
	spawn := testdir.Call("spawn", "description", "write the note")
	wait := testdir.Call("wait")
	review := testdir.Call("review", "piece", "p1", "focus", "check the title")
	fail := testdir.Check(testdir.CallReply("read", "path", "edition.txt"), remove)
	switch role {
	case "implementation":
		answers["planner"] = testdir.Check(testdir.Reply(spawn, wait), remove)
	case "conflict":
		testdir.Write(j.t, filepath.Join(j.repo, "edition.txt"), "unpublished draft")
		answers["review"] = testdir.Check(testdir.NoFindings(), remove)
	case "piece review":
		answers["planner"] = testdir.Turns(testdir.Reply(spawn, wait, review))
		answers["review"] = fail
	case "cause check":
		answers["planner"] = testdir.Turns(testdir.Reply(spawn, wait, review, testdir.Call("wait")))
		finding := session.Finding{Number: 1, Location: "edition.txt", Observation: "no title", Expected: "include a title"}
		fix := session.Disposition{Number: 1, Action: "fixed", Cause: "template missing title", Reason: "added title"}
		answers["author"] = testdir.Turns(j.workReply(), testdir.Reply(
			testdir.Call("write", "path", "edition.txt", "content", "Title: First edition"),
			testdir.Call("report", "status", "done", "summary", "title added", "dispositions", []session.Disposition{fix})))
		answers["review"] = testdir.Steps(testdir.Fixed(testdir.CallReply("report", "findings", []session.Finding{finding})), fail)
	case "final review":
		answers["review"] = testdir.Check(testdir.Reply(
			testdir.Call("shell", "command", "echo first"), testdir.Call("shell", "command", "echo second"),
			testdir.Call("report", "findings", []session.Finding{})), remove)
	}
	return answers
}

func (j *consoleJob) checkStartupFailure(c *testConsole, role string) {
	t := j.t
	t.Helper()
	var detail store.ConsoleDetail
	c.get("/api/tasks/"+j.id, &detail)
	s := detail.Summary
	if s.Reason != "error" || s.Stop == nil || !strings.Contains(*s.Stop, "샌드박스 시작 실패") || !strings.Contains(*s.Stop, "theora-worker") {
		t.Fatalf("failure missing in console: %+v", s)
	}
	checkFailureRound(t, detail.Rounds, role == "conflict")
	if role == "implementation" || role == "cause check" {
		if len(detail.Pieces) != 1 || !strings.Contains(string(detail.Pieces[0]), "샌드박스 시작 실패") {
			t.Fatalf("missing piece diagnostic: %s", detail.Pieces)
		}
	}
	if role == "conflict" {
		if data, err := os.ReadFile(filepath.Join(j.repo, "edition.txt")); err != nil || string(data) != "unpublished draft" {
			t.Fatalf("draft lost: %s %v", data, err)
		}
	}
	if role == "final review" {
		j.checkSkippedCommands(c)
	}
}

// Conflict resolution starts only after a passing verdict. No failure
// during startup may add a verdict or advance the round.
func checkFailureRound(t *testing.T, rounds []json.RawMessage, passed bool) {
	t.Helper()
	var round struct{ Verdict *struct{ Pass bool } }
	if len(rounds) != 1 || json.Unmarshal(rounds[0], &round) != nil ||
		(round.Verdict != nil) != passed || passed && !round.Verdict.Pass {
		t.Fatalf("unexpected verdict or retry: %s", rounds)
	}
}

func (j *consoleJob) checkSkippedCommands(c *testConsole) {
	t := j.t
	t.Helper()
	var view session.Transcript
	c.get(j.session(c, "reviewer")+"/transcript", &view)
	if len(view.Commands) != 2 {
		t.Fatalf("commands: %+v", view.Commands)
	}
	for _, cmd := range view.Commands {
		if cmd.Cut || cmd.Exit != nil || !strings.Contains(cmd.NotRun, "샌드박스 시작 실패") || !strings.Contains(cmd.NotRun, "theora-worker") {
			t.Errorf("command not marked as unexecuted: %+v", cmd)
		}
	}
}

// A new run can retry the same proposal. Its reviewer must see why the
// earlier calls failed, and may report without starting another worker.
func (j *consoleJob) retryReview(opts taskloop.Options, remove func(codex.Request)) {
	t := j.t
	t.Helper()
	if err := copyExecutable(binaryPath("theora-worker"), opts.WorkerExe); err != nil {
		t.Fatal(err)
	}
	var asked atomic.Bool
	server := testdir.TaskModel(t, testdir.ByModel(map[string]testdir.Answer{
		"planner": testdir.Turns(testdir.CallReply("propose_done", "reason", "retry review")),
		"review": testdir.Check(testdir.NoFindings(), func(q codex.Request) {
			asked.Store(true)
			remove(q)
			for _, item := range q.Items {
				if item.Kind == "function_call" && (item.Name == "shell" || item.Name == "report") {
					if got := testdir.ToolOutput(q, item.CallID); !strings.Contains(got, "샌드박스 시작 실패") || !strings.Contains(got, "theora-worker") {
						t.Errorf("missing startup error after restart: %s", got)
					}
				}
			}
		}),
	}))
	if err := testdir.RunTask(t.Context(), j.id, server, opts); err != nil || !asked.Load() {
		t.Fatalf("review after restart: asked=%t, error=%v", asked.Load(), err)
	}
}
