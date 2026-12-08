package taskloop_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestResumeIntervention(t *testing.T) {
	t.Parallel()
	g, o, impl := fixture(t, testdir.New(t))
	put(t, filepath.Join(g.Repo, "fixed"), "ready")
	git(t, g.Repo, "add", "fixed")
	setChecks(t, g.Repo, shellLine("if not exist fixed exit /b 1", "test -f fixed"))
	impl.turns = []codex.Response{reply(tool("shell", map[string]string{"command": shellLine("del fixed", "rm fixed")}), report("done", "candidate"))}
	firstPiece := true
	o.Orchestrator = model(func(context.Context, codex.Request) (codex.Response, error) {
		if firstPiece {
			firstPiece = false
			return pieceCycle(), nil
		}
		return reply(propose()), nil
	})
	first, err := run(t.Context(), g.ID, o)
	if err != nil || first.Reason != "no_progress" {
		t.Fatalf("first %+v: %v", first, err)
	}
	o.Reviewer = &script{turns: []codex.Response{reply(reviewPass())}}
	o.Implementer = &script{turns: []codex.Response{reply(write("fixed", "ready"), report("done", "fixed"))}}
	c := &script{turns: []codex.Response{reply(propose()), pieceCycle()}}
	o.Orchestrator = c
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Dir != first.Dir || res.Round != first.Round+2 || res.Reason != "passed" {
		t.Fatalf("resume %+v %v", res, err)
	}
	var baseChecks int
	if err := taskDB(t).QueryRow("SELECT count(*) FROM events WHERE task_id=? AND kind='check' AND summary LIKE 'base 검사%'", g.ID).Scan(&baseChecks); err != nil || baseChecks != 1 {
		t.Fatalf("base check ran %d times across resume: %v", baseChecks, err)
	}
	expectOutput(t, c.requests[1], "propose_done", `"intervention_stage":"feedback"`, `"repeat_count":1`, "no_diff", "same_failure")
	var n int
	err = taskDB(t).QueryRow("select count(*) from decisions where actor='harness' and choice='reset' and round=?", first.Round).Scan(&n)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestResumeAcceptance(t *testing.T) {
	t.Parallel()
	t.Run("after acceptance review before pin", restartBeforePin)
	t.Run("final review follows specification changes", checkFinalReviewAcrossSpecChanges)
	for _, name := range []string{"same", "changed", "design only"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g, o, _ := fixture(t, testdir.New(t))
			g.Criteria = []gate.Criterion{{Text: "old criterion", Verify: "auto"}}
			g.Design = []string{"design.md"}
			put(t, filepath.Join(g.Repo, "design.md"), "first design clause")
			addTask(t, &g, o)
			o.Orchestrator = &script{turns: []codex.Response{reply(accept("pin tests"), call("wait"), spawn("implement it"), call("wait"))}}
			done := call("report", "status", "done", "summary", "tests ready", "command", checkCommand())
			o.Implementer = &script{turns: []codex.Response{reply(write("check.cmd", outcomeCheck("feature")), done), reply(write("feature", "implemented"), report("done", "implemented"))}}
			o.Reviewer = &script{turns: []codex.Response{reply(reviewPass())}}
			first, err := run(t.Context(), g.ID, o)
			if err == nil || first.Reason != "all_blocked" {
				t.Fatalf("did not stop %+v %v", first, err)
			}
			change := name != "same"
			if name == "changed" {
				g.Criteria = []gate.Criterion{{Text: "new criterion", Verify: "auto"}}
			}
			if name == "design only" {
				put(t, filepath.Join(g.Repo, "design.md"), "updated design clause")
			}
			if change {
				addTask(t, &g, o)
			}
			c := &script{turns: []codex.Response{reply(accept("already pinned")), reply(propose())}}
			if change {
				c.turns = []codex.Response{reply(spawn("too early")), reply(accept("replace tests"), call("wait")), reply(propose())}
				o.Implementer = &script{turns: []codex.Response{reply(write("check.cmd", outcomeCheck("feature")+shellLine("@rem updated\r\n", "# updated\n")), done)}}
			}
			o.Orchestrator, o.Reviewer = c, &script{turns: []codex.Response{reply(reviewPass()), reply(reviewPass())}}
			res, err := run(t.Context(), g.ID, o)
			if err != nil || res.Reason != "passed" || res.Round != first.Round {
				t.Fatalf("resume %+v %v", res, err)
			}
			expectOutput(t, c.requests[1], "spawn", "error:")
			if change {
				expectOutput(t, c.requests[2], "wait", "tests ready")
				if name == "changed" {
					checkSpecNotice(t, c.requests[0], "criteria", "old criterion", "new criterion")
				} else {
					checkSpecNotice(t, c.requests[0], "design", "first design clause", "updated design clause")
				}
			}
			var spec string
			var notices int
			err = taskDB(t).QueryRow("select spec,(select count(*) from decisions where situation='Task 명세 변경') from tasks").Scan(&spec, &notices)
			if err != nil || !strings.Contains(spec, g.Criteria[0].Text) || (notices == 1) != change {
				t.Fatal(spec, notices, err)
			}
		})
	}
}

func restartBeforePin(t *testing.T) {
	t.Parallel()
	g, o, impl := fixture(t, testdir.New(t))
	g.Criteria[0].Verify = "auto"
	addTask(t, &g, o)
	db := taskDB(t)
	// Fail the completion write in the same transaction as the pin and its decision.
	if _, err := db.Exec("create trigger interrupt_pin before update of status on pieces when new.acceptance=1 and new.status='done' begin select raise(abort,'cannot save first pin'); end"); err != nil {
		t.Fatal(err)
	}
	wait := call("wait", "piece", "p1")
	o.Orchestrator = &script{turns: []codex.Response{reply(accept("write checker"), wait)}}
	impl.turns = []codex.Response{reply(write("check.cmd", outcomeCheck("feature")), call("report", "status", "done", "summary", "checker ready", "command", checkCommand()))}
	review := &script{turns: []codex.Response{reply(reviewPass())}}
	o.Reviewer = review
	if first, err := run(t.Context(), g.ID, o); err == nil || !strings.Contains(err.Error(), "cannot save first pin") || len(impl.requests) != 1 || len(review.requests) != 1 {
		t.Fatal(first, err, len(impl.requests), len(review.requests))
	}
	if _, err := db.Exec("drop trigger interrupt_pin"); err != nil {
		t.Fatal(err)
	}
	checkResumedPin(t, g, o)
}

func checkResumedPin(t *testing.T, g taskloop.Task, o options) {
	t.Helper()
	coord := &script{turns: []codex.Response{reply(call("wait", "piece", "p1")), pieceCycle()}}
	feature := &script{turns: []codex.Response{reply(write("feature", "ready"), report("done", "implemented"))}}
	final := &script{turns: []codex.Response{reply(reviewPass())}}
	o.Orchestrator, o.Implementer, o.Reviewer = coord, feature, final
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || len(feature.requests) != 1 || len(final.requests) != 1 {
		t.Fatal(res, err, len(feature.requests), len(final.requests))
	}
	expectOutput(t, coord.requests[1], "wait", "checker ready", checkCommand(), "check.cmd")
	if strings.Contains(toolSpec(feature.requests[0], "report"), "command") || !strings.Contains(messages(final.requests[0]), "# Task and gate evidence") {
		t.Fatal("restart requested the original acceptance submission or the accepted review again")
	}
	var pins, decisions int
	if err := taskDB(t).QueryRow("select (select count(*) from acceptance), (select count(*) from decisions where choice like '인수 테스트 고정 %')").Scan(&pins, &decisions); err != nil || pins != 1 || decisions != 1 {
		t.Fatal(pins, decisions, err)
	}
}

func checkSpecNotice(t *testing.T, req codex.Request, field, old, updated string) {
	t.Helper()
	msg := req.Items[len(req.Items)-1].Text
	for _, word := range []string{field, old, updated, "고정을 풀었"} {
		if !strings.Contains(msg, word) {
			t.Fatalf("spec notice missing %q: %s", word, msg)
		}
	}
}

func checkFinalReviewAcrossSpecChanges(t *testing.T) {
	t.Parallel()
	g, o, impl := fixture(t, testdir.New(t))
	g.Design = []string{"goal.md"}
	put(t, filepath.Join(g.Repo, "goal.md"), "Initial reviewed design.")
	addTask(t, &g, o)
	o.Orchestrator = &script{turns: []codex.Response{pieceCycle()}}
	impl.turns = []codex.Response{reply(write("feature", "implemented"), report("done", "ready"))}
	old := findings(finding(11, 0))
	first := &script{turns: []codex.Response{reply(old)}}
	o.Reviewer = first
	if res, err := run(t.Context(), g.ID, o); err == nil || res.Reason != "all_blocked" || len(first.requests) != 1 {
		t.Fatal(res, err)
	}
	g.Criteria[0].Verify = "auto"
	const updated = "The updated design requires an automatic check."
	put(t, filepath.Join(g.Repo, "goal.md"), updated)
	addTask(t, &g, o)
	implementationFinding := findings(finding(12, 0))
	middle := &script{turns: []codex.Response{reply(reviewPass()), reply(implementationFinding)}}
	o.Orchestrator = &script{turns: []codex.Response{reply(accept("pin the checker"), call("wait"), propose())}}
	o.Implementer = &script{turns: []codex.Response{reply(write("check.cmd", outcomeCheck("feature")), call("report", "status", "done", "summary", "ready", "command", checkCommand()))}}
	o.Reviewer = middle
	res, err := run(t.Context(), g.ID, o)
	if err == nil || res.Reason != "all_blocked" || len(middle.requests) != 2 {
		t.Fatal(res, err, len(middle.requests))
	}
	pinned := middle.requests[1]
	checkPreviousReport(t, first.requests[0], pinned, old)
	if toolSpec(first.requests[0], "report") != toolSpec(pinned, "report") || !strings.Contains(pinned.Items[0].Text, updated) {
		t.Fatal("returning final reviewer changed its tool or missed the updated design")
	}

	g.Criteria[0].Verify = "review"
	addTask(t, &g, o)
	last := &script{turns: []codex.Response{reply(reviewPass())}}
	o.Orchestrator, o.Reviewer = &script{turns: []codex.Response{reply(propose())}}, last
	checkReplayedVerdict(t, g.ID, o)
	checkPreviousReport(t, pinned, last.requests[0], implementationFinding)
}

// A completed final review survives failure to store the verdict.
func checkReplayedVerdict(t *testing.T, id string, o options) {
	t.Helper()
	db := taskDB(t)
	if _, err := db.Exec("create trigger interrupt_verdict before update of verdict on rounds when new.verdict is not null begin select raise(abort,'cannot save verdict'); end"); err != nil {
		t.Fatal(err)
	}
	if first, err := run(t.Context(), id, o); err == nil || !strings.Contains(err.Error(), "cannot save verdict") {
		t.Fatal(first, err)
	}
	if _, err := db.Exec("drop trigger interrupt_verdict"); err != nil {
		t.Fatal(err)
	}
	unavailable := new(script)
	o.Orchestrator = &script{turns: []codex.Response{reply(propose())}}
	o.Implementer, o.Reviewer = unavailable, unavailable
	res, err := run(t.Context(), id, o)
	if err != nil || res.Reason != "passed" || len(unavailable.requests) != 0 {
		t.Fatal(res, err, len(unavailable.requests))
	}
}

func TestResumePendingReport(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	db := taskDB(t)
	o.Implementer = &script{turns: []codex.Response{
		reply(call("ask", "question", "ready?")), reply(report("done", "second")), reply(report("done", "first")),
	}}
	turn := 0
	o.Orchestrator = model(func(ctx context.Context, _ codex.Request) (codex.Response, error) {
		turn++
		if turn == 1 {
			return reply(spawn("first"), call("wait")), nil
		}
		if turn == 2 {
			return reply(spawn("second")), nil
		}
		for ctx.Err() == nil {
			var n int
			if err := db.QueryRow("select count(*) from pieces where status='done'").Scan(&n); err != nil {
				return codex.Response{}, err
			}
			if n == 1 && turn == 3 {
				return reply(call("answer", "piece", "p1", "text", "yes")), nil
			}
			if n == 2 {
				break
			}
			runtime.Gosched()
		}
		return codex.Response{}, errors.New("stop before receiving reports")
	})
	if _, err := run(t.Context(), g.ID, o); err == nil {
		t.Fatal("expected stop")
	}
	c := &script{turns: []codex.Response{reply(call("wait")), reply(call("wait")), reply(call("wait")), reply(propose())}}
	o.Orchestrator, o.Reviewer = c, &script{turns: []codex.Response{reply(reviewPass())}}
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatal(res, err)
	}
	expectOutput(t, c.requests[1], "wait", `"piece":"p1"`, `"summary":"first"`)
	expectOutput(t, c.requests[2], "wait", `"piece":"p2"`, `"summary":"second"`)
	expectOutput(t, c.requests[3], "wait", "error:")
}

func TestResumeRecordedWait(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	o.Implementer = &script{turns: []codex.Response{reply(report("done", "durable report"))}}
	wait := call("wait")
	wait.CallID = "call-42"
	first := &script{turns: []codex.Response{reply(spawn("finish"), wait), {Status: "failed", ErrorCode: "context_length_exceeded"}}}
	o.Orchestrator = first
	if _, err := run(t.Context(), g.ID, o); err == nil || len(first.requests) != 3 || first.requests[1].RunID == first.requests[2].RunID {
		t.Fatalf("expected stop after handoff: %v", err)
	}
	expectOutput(t, first.requests[1], "wait", "durable report")
	c := &script{turns: []codex.Response{reply(call("wait")), reply(propose())}}
	o.Orchestrator, o.Reviewer = c, &script{turns: []codex.Response{reply(reviewPass())}}
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatal(res, err)
	}
	expectOutput(t, c.requests[1], "wait", "error:")
}

func TestResumePinnedCheckout(t *testing.T) {
	t.Parallel()
	root := testdir.New(t)
	g, o, impl := fixture(t, root)
	git(t, g.Repo, "rm", gate.Filename)
	git(t, g.Repo, "commit", "-m", "generate a gate")
	put(t, filepath.Join(g.Repo, "settings.tmp"), "original")
	impl.turns = []codex.Response{reply(report("done", `{"checks":[{"run":"git grep --no-index --no-exclude-standard original -- settings.tmp"}]}`))}
	o.Orchestrator = &script{}
	first, err := run(t.Context(), g.ID, o)
	if err == nil || first.Reason != "all_blocked" {
		t.Fatal(first, err)
	}
	source := g.Repo
	g.Repo, g.Base = filepath.Join(root, "other"), "changed-base"
	git(t, root, "clone", "--local", source, g.Repo)
	git(t, g.Repo, "remote", "remove", "origin")
	git(t, g.Repo, "switch", "-c", g.Base)
	git(t, g.Repo, "commit", "--allow-empty", "-m", "new base")
	addTask(t, &g, o)
	parent := git(t, g.Repo, "rev-parse", "HEAD")
	o.Orchestrator = &script{turns: []codex.Response{reply(propose())}}
	o.Reviewer = &script{turns: []codex.Response{reply(reviewPass())}}
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Dir != first.Dir || res.Reason != "passed" || len(impl.requests) != 1 {
		t.Fatal(res, err)
	}
	if git(t, g.Repo, "rev-parse", res.Commit+"^^") != parent || strings.Contains(git(t, g.Repo, "ls-tree", "--name-only", res.Commit), "settings.tmp") {
		t.Fatal("generated definition was not replayed on the new base")
	}
}

func TestResumeCanceledAsk(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	o.Implementer = &script{turns: []codex.Response{reply(call("ask", "question", "old question"))}}
	o.Orchestrator = model(func(_ context.Context, req codex.Request) (codex.Response, error) {
		if output(req, "wait") == "" {
			return reply(spawn("ask twice"), call("wait")), nil
		}
		cancel()
		return codex.Response{}, ctx.Err()
	})
	var progress bytes.Buffer
	o.Progress = &progress
	if res, err := run(ctx, g.ID, o); !errors.Is(err, context.Canceled) || res.Reason != "canceled" {
		t.Fatal(res, err)
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
	i := &script{turns: []codex.Response{reply(call("ask", "question", "new question")), reply(report("done", "answered"))}}
	c := &script{turns: []codex.Response{reply(call("wait")), reply(call("answer", "piece", "p1", "text", "yes"), call("wait")), reply(propose())}}
	o.Orchestrator, o.Implementer, o.Reviewer = c, i, &script{turns: []codex.Response{reply(reviewPass())}}
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatal(res, err)
	}
	expectOutput(t, i.requests[0], "ask", "error:")
	expectOutput(t, c.requests[1], "wait", "new question")
	var event struct{ Report struct{ Summary string } }
	if err = json.Unmarshal([]byte(output(c.requests[2], "wait")), &event); err != nil || event.Report.Summary != "answered" {
		t.Fatal(event, err)
	}
}
