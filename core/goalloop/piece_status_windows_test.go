package goalloop_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/goalloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestUnpinnedAcceptanceRetry(t *testing.T) {
	g, o, p := fixture(t, testdir.New(t))
	g.Criteria[0].Verify = "auto"
	coordinator := &script{turns: []codex.Response{
		reply(accept("blocked"), call("wait"), propose()),
		reply(accept("empty tree"), call("wait"), propose()),
		reply(accept("usable test"), call("wait"), propose()),
	}}
	o.Orchestrator = coordinator
	done := call("report", "status", "done", "summary", "ready", "command", "type check.txt")
	p.turns = []codex.Response{reply(report("blocked", "need more context")), reply(done), reply(write("check.txt", "check"), done), reply(report("done", "pass"))}
	res, err := goalloop.Run(t.Context(), g, o)
	if err != nil || res.Reason != "passed" || len(coordinator.requests) != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	expectOutput(t, coordinator.requests[1], "wait", "blocked", "need more context")
	expectOutput(t, coordinator.requests[1], "propose_done", "error:")
	expectOutput(t, coordinator.requests[2], "propose_done", "error:")
	var count int
	if err := goalDB(t).QueryRow("select count(*) from acceptance a join pieces p on a.goal_id=p.goal_id and a.snapshot=p.end_snapshot where p.id='p3'").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestPieceSessionRecovery(t *testing.T) {
	g, o, _ := fixture(t, testdir.New(t))
	coordinator := &script{turns: []codex.Response{
		reply(spawn("unavailable model"), call("wait")),
		reply(spawn("needs fresh context"), call("wait")),
		reply(propose()),
	}}
	o.Orchestrator = coordinator
	var firstRun string
	o.Implementer = model(func(ctx context.Context, r codex.Request) (codex.Response, error) {
		prompt := messages(r)
		switch {
		case strings.Contains(prompt, "unavailable model"):
			return codex.Response{}, errors.New("ordinary provider failure")
		case firstRun == "":
			firstRun = r.RunID
			return reply(write("partial", "completed before overflow")), nil
		case firstRun == r.RunID:
			return codex.Response{}, codex.ErrContextOverflow
		default:
			if !strings.Contains(prompt, "partial") || !strings.Contains(prompt, "needs fresh context") {
				return codex.Response{}, fmt.Errorf("missing continuation evidence %q", prompt)
			}
			return reply(report("done", "finished")), nil
		}
	})
	o.Reviewer = &script{turns: []codex.Response{reply(report("done", "pass"))}}
	res, err := goalloop.Run(t.Context(), g, o)
	if err != nil || res.Reason != "passed" {
		t.Fatalf("%+v %v", res, err)
	}
	expectOutput(t, coordinator.requests[1], "wait", "error", "ordinary provider failure")
	expectOutput(t, coordinator.requests[2], "wait", "finished", "partial")
}

func TestStoreWriteStopsGoal(t *testing.T) {
	g, o, _ := fixture(t, testdir.New(t))
	db := goalDB(t)
	if _, err := db.Exec("create trigger stop_events before insert on events when new.role='implementer' begin select raise(abort,'cannot persist event'); end"); err != nil {
		t.Fatal(err)
	}
	var progress bytes.Buffer
	o.Progress = &progress
	res, err := goalloop.Run(t.Context(), g, o)
	if err == nil || res.Reason != "error" || res.Commit != "" || !strings.Contains(err.Error(), "cannot persist event") {
		t.Fatalf("%+v %v", res, err)
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
	var reason string
	if err := db.QueryRow("select end_reason from goals where id=?", g.ID).Scan(&reason); err != nil || reason != "error" {
		t.Fatal(reason, err)
	}
}

func TestCancelWhilePieceWaitsForAnswer(t *testing.T) {
	g, o, _ := fixture(t, testdir.New(t))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	o.Implementer = &script{turns: []codex.Response{reply(call("ask", "question", "which path?"))}}
	o.Orchestrator = model(func(_ context.Context, req codex.Request) (codex.Response, error) {
		if output(req, "wait") == "" {
			return reply(spawn("choose path"), call("wait")), nil
		}
		cancel()
		return codex.Response{}, ctx.Err()
	})
	var progress bytes.Buffer
	o.Progress = &progress
	res, err := goalloop.Run(ctx, g, o)
	if !errors.Is(err, context.Canceled) || res.Reason != "canceled" {
		t.Fatalf("%+v %v", res, err)
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
	var reason, status string
	err = goalDB(t).QueryRow("select g.end_reason,p.status from goals g join pieces p on g.id=p.goal_id").Scan(&reason, &status)
	if err != nil || reason != "canceled" || status != "error" {
		t.Fatal(reason, status, err)
	}
}
