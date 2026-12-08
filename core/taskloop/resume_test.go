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
	for _, change := range []bool{false, true} {
		name := "same"
		if change {
			name = "changed"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g, o, _ := fixture(t, testdir.New(t))
			g.Criteria = []gate.Criterion{{Text: "old criterion", Verify: "auto"}}
			addTask(t, &g, o)
			o.Orchestrator = &script{turns: []codex.Response{reply(accept("pin tests"), call("wait"), spawn("implement it"), call("wait"))}}
			done := call("report", "status", "done", "summary", "tests ready", "command", checkCommand())
			o.Implementer = &script{turns: []codex.Response{reply(write("check.cmd", outcomeCheck("feature")), done), reply(write("feature", "implemented"), report("done", "implemented"))}}
			o.Reviewer = &script{turns: []codex.Response{reply(reviewPass())}}
			first, err := run(t.Context(), g.ID, o)
			if err == nil || first.Reason != "all_blocked" {
				t.Fatalf("did not stop %+v %v", first, err)
			}
			if change {
				g.Criteria = []gate.Criterion{{Text: "new criterion", Verify: "auto"}}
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
				msg := c.requests[0].Items[len(c.requests[0].Items)-1].Text
				for _, word := range []string{"criteria", "old criterion", "new criterion", "고정을 풀었"} {
					if !strings.Contains(msg, word) {
						t.Fatalf("notice %q", msg)
					}
				}
			}
			var spec string
			var n int
			err = taskDB(t).QueryRow(`select spec,(select count(*) from decisions where choice like '%old criterion%' and choice like '%new criterion%') from tasks`).Scan(&spec, &n)
			if err != nil || !strings.Contains(spec, g.Criteria[0].Text) || (n == 1) != change {
				t.Fatal(spec, n, err)
			}
		})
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
