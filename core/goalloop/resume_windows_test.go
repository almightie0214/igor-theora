package goalloop_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/goalloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestResumeIntervention(t *testing.T) {
	g, o, _ := fixture(t, testdir.New(t))
	setChecks(t, g.Repo, "if not exist fixed exit /b 1")
	o.Orchestrator = model(func(context.Context, codex.Request) (codex.Response, error) { return reply(propose()), nil })
	first, err := goalloop.Run(t.Context(), g, o)
	if err != nil || first.Reason != "no_progress" {
		t.Fatalf("first %+v: %v", first, err)
	}
	o.Reviewer = &script{turns: []codex.Response{reply(report("done", "verified"))}}
	o.Implementer = &script{turns: []codex.Response{reply(write("fixed", "ready"), report("done", "fixed"))}}
	c := &script{turns: []codex.Response{reply(propose()), pieceCycle()}}
	o.Orchestrator = c
	res, err := goalloop.Run(t.Context(), g, o)
	if err != nil || res.Dir != first.Dir || res.Wheel != first.Wheel+2 || res.Reason != "passed" {
		t.Fatalf("resume %+v %v", res, err)
	}
	expectOutput(t, c.requests[1], "propose_done", `"intervention_stage":"feedback"`, `"repeat_count":1`, "no_diff", "same_failure")
	var n int
	err = goalDB(t).QueryRow("select count(*) from decisions where actor='harness' and choice='reset' and wheel=?", first.Wheel).Scan(&n)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestResumeAcceptance(t *testing.T) {
	for _, change := range []bool{false, true} {
		name := "same"
		if change {
			name = "changed"
		}
		t.Run(name, func(t *testing.T) {
			g, o, _ := fixture(t, testdir.New(t))
			g.Criteria = []gate.Criterion{{Text: "old criterion", Verify: "auto"}}
			o.Orchestrator = &script{turns: []codex.Response{reply(accept("pin tests"), call("wait"))}}
			done := call("report", "status", "done", "summary", "tests ready", "command", "echo verified")
			o.Implementer = &script{turns: []codex.Response{reply(write("checker", "old"), done)}}
			first, err := goalloop.Run(t.Context(), g, o)
			if err == nil || first.Reason != "error" {
				t.Fatalf("did not stop %+v %v", first, err)
			}
			if change {
				g.Criteria = []gate.Criterion{{Text: "new criterion", Verify: "auto"}}
			}
			c := &script{turns: []codex.Response{reply(accept("already pinned")), reply(propose())}}
			if change {
				c.turns = []codex.Response{reply(spawn("too early")), reply(accept("replace tests"), call("wait")), reply(propose())}
				o.Implementer = &script{turns: []codex.Response{reply(write("checker", "updated"), done)}}
			}
			o.Orchestrator, o.Reviewer = c, &script{turns: []codex.Response{reply(report("done", "accepted"))}}
			res, err := goalloop.Run(t.Context(), g, o)
			if err != nil || res.Reason != "passed" || res.Wheel != first.Wheel {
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
			err = goalDB(t).QueryRow(`select spec,(select count(*) from decisions where choice like '%old criterion%' and choice like '%new criterion%') from goals`).Scan(&spec, &n)
			if err != nil || !strings.Contains(spec, g.Criteria[0].Text) || (n == 1) != change {
				t.Fatal(spec, n, err)
			}
		})
	}
}

func TestResumePendingReport(t *testing.T) {
	g, o, _ := fixture(t, testdir.New(t))
	db := goalDB(t)
	o.Implementer = &script{turns: []codex.Response{reply(report("done", "delivered before stop")), reply(report("done", "deliver after stop"))}}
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
			if n == 2 {
				break
			}
			runtime.Gosched()
		}
		return codex.Response{}, errors.New("stop before second wait")
	})
	if _, err := goalloop.Run(t.Context(), g, o); err == nil {
		t.Fatal("expected stop")
	}
	c := &script{turns: []codex.Response{reply(call("wait")), reply(call("wait")), reply(propose())}}
	o.Orchestrator, o.Reviewer = c, &script{turns: []codex.Response{reply(report("done", "pass"))}}
	res, err := goalloop.Run(t.Context(), g, o)
	if err != nil || res.Reason != "passed" {
		t.Fatal(res, err)
	}
	expectOutput(t, c.requests[1], "wait", "deliver after stop")
	expectOutput(t, c.requests[2], "wait", "error:")
	var n int
	if err = db.QueryRow("select count(*) from pieces where delivered=1").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

func TestResumeRecordedWait(t *testing.T) {
	g, o, _ := fixture(t, testdir.New(t))
	db := goalDB(t)
	if _, err := db.Exec("CREATE TRIGGER stop_ack BEFORE UPDATE OF delivered ON pieces BEGIN SELECT RAISE(ABORT,'stopped after transcript'); END"); err != nil {
		t.Fatal(err)
	}
	o.Implementer = &script{turns: []codex.Response{reply(report("done", "durable report"))}}
	o.Orchestrator = &script{turns: []codex.Response{reply(spawn("finish"), call("wait"))}}
	if _, err := goalloop.Run(t.Context(), g, o); err == nil || !strings.Contains(err.Error(), "stopped after transcript") {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP TRIGGER stop_ack"); err != nil {
		t.Fatal(err)
	}
	c := &script{turns: []codex.Response{reply(call("wait")), reply(propose())}}
	o.Orchestrator, o.Reviewer = c, &script{turns: []codex.Response{reply(report("done", "pass"))}}
	res, err := goalloop.Run(t.Context(), g, o)
	if err != nil || res.Reason != "passed" {
		t.Fatal(res, err)
	}
	expectOutput(t, c.requests[0], "wait", "durable report")
	expectOutput(t, c.requests[1], "wait", "error:")
}

func TestResumePinnedCheckout(t *testing.T) {
	root := testdir.New(t)
	g, o, impl := fixture(t, root)
	git(t, g.Repo, "rm", gate.Filename)
	git(t, g.Repo, "commit", "-m", "generate a gate")
	put(t, filepath.Join(g.Repo, "settings.tmp"), "original")
	impl.turns = []codex.Response{reply(report("done", `{"checks":["findstr original settings.tmp"]}`))}
	o.Orchestrator = &script{}
	first, err := goalloop.Run(t.Context(), g, o)
	if err == nil || first.Reason != "error" {
		t.Fatal(first, err)
	}
	parent := git(t, filepath.Join(first.Dir, "export"), "rev-parse", "HEAD")
	g.Repo, g.Base = filepath.Join(root, "other"), "changed-base"
	git(t, root, "init", "--template=", "-b", "main", g.Repo)
	o.Orchestrator = &script{turns: []codex.Response{reply(propose())}}
	o.Reviewer = &script{turns: []codex.Response{reply(report("done", "ok"))}}
	res, err := goalloop.Run(t.Context(), g, o)
	if err != nil || res.Dir != first.Dir || res.Reason != "passed" || len(impl.requests) != 1 {
		t.Fatal(res, err)
	}
	if git(t, g.Repo, "rev-parse", res.Commit+"^") != parent || strings.Contains(git(t, g.Repo, "ls-tree", "--name-only", res.Commit), "settings.tmp") {
		t.Fatal("pinned export changed")
	}
}

func TestResumeCanceledAsk(t *testing.T) {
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
	if _, err := goalloop.Run(ctx, g, o); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	i := &script{turns: []codex.Response{reply(call("ask", "question", "new question")), reply(report("done", "answered"))}}
	c := &script{turns: []codex.Response{reply(call("wait")), reply(call("answer", "piece", "p1", "text", "yes"), call("wait")), reply(propose())}}
	o.Orchestrator, o.Implementer, o.Reviewer = c, i, &script{turns: []codex.Response{reply(report("done", "pass"))}}
	res, err := goalloop.Run(t.Context(), g, o)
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
