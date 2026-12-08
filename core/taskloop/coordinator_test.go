package taskloop_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type model func(context.Context, codex.Request) (codex.Response, error)

func (m model) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	return m(ctx, req)
}

func call(name string, args ...string) codex.Item {
	fields := map[string]string{}
	for i := 0; i < len(args); i += 2 {
		fields[args[i]] = args[i+1]
	}
	return tool(name, fields)
}
func spawn(description string) codex.Item { return call("spawn", "description", description) }
func accept(description string) codex.Item {
	item := spawn(description)
	args, _ := json.Marshal(map[string]any{"description": description, "acceptance": true})
	item.Arguments = string(args)
	return item
}
func propose() codex.Item        { return call("propose_done", "reason", "ready for gate") }
func pieceCycle() codex.Response { return reply(spawn("make progress"), call("wait"), propose()) }

// taskDB opens the store of the home t's fixture made.
func taskDB(t *testing.T) *sql.DB {
	t.Helper()
	home, ok := homes.Load(t)
	if !ok {
		t.Fatal("taskDB needs this test's fixture")
	}
	db, err := sql.Open("sqlite", filepath.Join(home.(string), "data", "theora.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func output(req codex.Request, tool string) string {
	for _, item := range slices.Backward(req.Items) {
		if item.Kind == "function_call_output" && item.Name == tool {
			body, _, _ := strings.Cut(item.Output, "\nusage:")
			return body
		}
	}
	return ""
}
func toolSpec(req codex.Request, name string) string {
	for _, spec := range req.Tools {
		if spec.Name == name {
			return string(spec.Parameters)
		}
	}
	return ""
}

func TestParallelPiecesAskAndReview(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	put(t, filepath.Join(g.Repo, ".gitignore"), "*.tmp\nnode_modules/\n")
	git(t, g.Repo, "commit", "-am", "ignore dependencies")
	both := make(chan struct{})
	first := make(chan struct{})
	questionReceived := make(chan struct{})
	o.Implementer = model(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		if toolSpec(req, "ask") == "" || strings.Contains(toolSpec(req, "report"), "command") {
			return codex.Response{}, errors.New("unexpected implementer tools")
		}
		if strings.Contains(messages(req), "question-piece") {
			if out := output(req, "ask"); out != "" {
				if !strings.Contains(out, "choose blue") {
					return codex.Response{}, fmt.Errorf("unexpected answer %q", out)
				}
				return reply(write("blue.txt", "blue"), report("done", "blue result")), nil
			}
			close(first)
			select {
			case <-both:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			return reply(call("ask", "question", "which color?")), nil
		}
		select {
		case <-first:
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
		close(both)
		select {
		case <-questionReceived:
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
		// Installed dependencies and ignored files stay out of the piece's
		// changes and review; a tracked file the rules match stays in.
		return reply(write("green.txt", "green"), install("dependency"), write("debug.tmp", "log"),
			write("tracked.tmp", "changed"), report("done", "green result")), nil
	})
	orchestrator := &script{turns: []codex.Response{
		reply(accept("invalid")),
		reply(spawn("question-piece"), spawn("green-piece"), call("wait", "piece", "p1")),
		reply(call("review", "piece", "p1", "focus", "active"), call("rollback", "snapshot", "invalid"), propose(), call("wait", "piece", "p2")),
		reply(call("review", "piece", "p2", "focus", "green focus"), call("answer", "piece", "p1", "text", "choose blue"), call("wait", "piece", "p1")),
		reply(propose()),
	}}
	o.Orchestrator = model(func(ctx context.Context, r codex.Request) (codex.Response, error) {
		if len(orchestrator.requests) == 2 {
			if !strings.Contains(output(r, "wait"), "which color?") {
				return codex.Response{}, errors.New("expected a question before green finishes")
			}
			close(questionReceived)
		}
		return orchestrator.Complete(ctx, r)
	})
	reviewer := &script{turns: []codex.Response{reply(report("done", "green verified")), reply(report("done", "final verdict"))}}
	o.Reviewer = reviewer
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatalf("result %+v: %v", res, err)
	}
	requests := orchestrator.requests
	if len(requests) != 5 {
		t.Fatalf("requests=%d", len(requests))
	}
	checkOrchestratorBrief(t, g, requests[0])
	expectOutput(t, requests[1], "spawn", "error:")
	if msg := output(requests[1], "spawn"); !strings.Contains(msg, "일반") && !strings.Contains(msg, "regular") {
		t.Fatal("missing regular-piece guidance", msg)
	}
	expectOutput(t, requests[2], "wait", "which color?")
	for _, name := range []string{"review", "rollback", "propose_done"} {
		expectOutput(t, requests[3], name, "error:")
	}
	expectOutput(t, requests[3], "wait", "green result")
	expectOutput(t, requests[4], "review", "green verified")
	expectOutput(t, requests[4], "wait", "blue result")
	mid := reviewer.requests[0]
	checkReviewerTools(t, mid)
	if !strings.Contains(messages(mid), "+green") || !strings.Contains(messages(mid), "green focus") || !strings.Contains(messages(mid), "green-piece") || reviewer.requests[1].RunID == mid.RunID {
		t.Fatal("middle review lacks piece evidence or independent context")
	}
	checkIgnoredLeftOut(t, g, res, messages(mid))
	for _, color := range []string{"blue", "green"} {
		if git(t, g.Repo, "show", res.Commit+":"+color+".txt") != color {
			t.Fatal(color)
		}
	}
}

// checkIgnoredLeftOut confirms that files the base ignore rules match stay out
// of a piece's changes, its review and the landed tree. A file the base tracks
// stays in the changes and the review.
func checkIgnoredLeftOut(t *testing.T, g taskloop.Task, res taskloop.Result, review string) {
	t.Helper()
	// The piece's changes count green.txt and tracked.tmp, both at the root.
	var changes string
	if err := taskDB(t).QueryRow(`select json_extract(report,'$.changes') from pieces where task_id=? and description like '%green-piece%'`, g.ID).Scan(&changes); err != nil || !strings.Contains(changes, `"files":2`) || !strings.Contains(changes, `{"path":".","files":2}`) {
		t.Fatal("green piece changes", changes, err)
	}
	landed := git(t, g.Repo, "ls-tree", "-r", "--name-only", res.Commit)
	for _, ignored := range []string{"node_modules", "debug.tmp"} {
		if strings.Contains(review, ignored) || strings.Contains(changes, ignored) || strings.Contains(landed, ignored) {
			t.Fatalf("ignored %s in review, changes %s or landed tree %q", ignored, changes, landed)
		}
	}
	if !strings.Contains(review, "+changed") {
		t.Fatal("review lacks the tracked file the base ignore rules match")
	}
}

func expectOutput(t *testing.T, req codex.Request, name string, words ...string) {
	t.Helper()
	out := output(req, name)
	for _, word := range words {
		if !strings.Contains(out, word) {
			t.Fatalf("%s output %q missing %q", name, out, word)
		}
	}
}

func checkOrchestratorBrief(t *testing.T, g taskloop.Task, req codex.Request) {
	t.Helper()
	names := make([]string, 0, len(req.Tools))
	for _, s := range req.Tools {
		names = append(names, s.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"answer", "decide", "handoff", "propose_done", "recall", "review", "rollback", "spawn", "wait"}) {
		t.Fatal("orchestrator tools", names)
	}
	for _, text := range []string{g.Outcome, g.Criteria[0].Text, "review", g.OutOfScope[0], g.Constraints[0]} {
		if !strings.Contains(messages(req), text) {
			t.Fatalf("brief missing %q", text)
		}
	}
}

func TestRestartOrchestrator(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	release := make(chan struct{})
	o.Implementer = model(func(ctx context.Context, r codex.Request) (codex.Response, error) {
		select {
		case <-release:
			return reply(write("new", "carried piece"), report("done", "completed old piece")), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	var turns int
	var first string
	o.Orchestrator = model(func(ctx context.Context, r codex.Request) (codex.Response, error) {
		turns++
		switch turns {
		case 1:
			first = r.RunID
			return reply(spawn("surviving piece"), call("handoff", "interpretation", "prior strategy")), nil
		case 2, 3, 4:
			return reply(), nil
		case 5:
			if r.RunID == first || !strings.Contains(messages(r), "prior strategy") || !strings.Contains(messages(r), "surviving piece") {
				return codex.Response{}, fmt.Errorf("restart brief %s", messages(r))
			}
			close(release)
			return reply(call("wait")), nil
		case 6:
			if !strings.Contains(output(r, "wait"), "completed old piece") {
				return codex.Response{}, errors.New("lost piece")
			}
			return reply(propose()), nil
		}
		return codex.Response{}, errors.New("extra turn")
	})
	o.Reviewer = &script{turns: []codex.Response{reply(report("done", "accepted"))}}
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatalf("%+v %v", res, err)
	}
	var n int
	if err := taskDB(t).QueryRow("select count(*) from decisions where actor='harness' and choice='조율자 세션 교체'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("restart decisions %d %v", n, err)
	}
}

// A new orchestrator whose first input already overflows the window stops the
// Task with the provider's cause: another new session would send the same input.
func TestOrchestratorFirstInputOverflowStops(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	orchestrator := &script{answer: func(context.Context, codex.Request) (codex.Response, error) {
		return codex.Response{}, codex.ErrContextOverflow
	}}
	o.Orchestrator = orchestrator
	res, err := run(t.Context(), g.ID, o)
	if err == nil || !strings.Contains(err.Error(), "새 세션의 첫 입력부터 모델 창을 넘음") || !strings.Contains(err.Error(), "input exceeds the context window") {
		t.Fatalf("%+v %v", res, err)
	}
	var restarts int
	if err := taskDB(t).QueryRow("select count(*) from decisions where choice='조율자 세션 교체'").Scan(&restarts); err != nil || restarts != 0 || len(orchestrator.requests) != 1 {
		t.Fatalf("requests %d, restarts %d %v", len(orchestrator.requests), restarts, err)
	}
}

func TestHumanMessageBeforeNextOrchestratorRequest(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	const body = "check this during the same round"
	stop := errors.New("end fixture")
	requests := 0
	o.Orchestrator = model(func(_ context.Context, req codex.Request) (codex.Response, error) {
		requests++
		switch requests {
		case 1:
			if _, err := taskloop.Add(t.Context(), &g, o.Store); err == nil || !strings.Contains(err.Error(), "이미 도는 중") {
				t.Fatalf("add during run: %v", err)
			}
			if _, err := o.Store.Tell(g.ID, body); err != nil {
				return codex.Response{}, err
			}
			return reply(call("decide", "situation", "test", "choice", "continue", "reason", "check inbox")), nil
		case 2:
			if tail := req.Items[len(req.Items)-1]; tail.Role != "user" || tail.Text != body {
				t.Fatalf("next request tail %+v", tail)
			}
		}
		return codex.Response{}, stop
	})
	res, err := run(t.Context(), g.ID, o)
	if !strings.Contains(fmt.Sprint(err), stop.Error()) || res.Round != 1 || requests != 2 {
		t.Fatal(res, requests, err)
	}
	detail, err := o.Store.Detail(t.Context(), g.ID)
	if err != nil || len(detail.Pending) != 0 {
		t.Fatal(detail.Pending, err)
	}
	const followup = "while stopped"
	if _, err := o.Store.Tell(g.ID, followup); err != nil {
		t.Fatal(err)
	}
	o.Orchestrator = model(func(_ context.Context, req codex.Request) (codex.Response, error) {
		if tail := req.Items[len(req.Items)-1]; tail.Text != followup || strings.Count(messages(req), body) != 1 {
			t.Fatalf("resumed request did not retain both messages: %+v", req.Items)
		}
		return codex.Response{}, stop
	})
	if _, err := run(t.Context(), g.ID, o); !strings.Contains(fmt.Sprint(err), stop.Error()) {
		t.Fatal(err)
	}
}

func TestOrchestratorHasOriginAfterHandoff(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	const body = "띄어쓰기 그대로  \n원문 끝  "
	c, err := o.Store.CreateConversation(g.Repo, "", filepath.Join(o.Home, "projects", "fixture", "conversations"), "default", config.Target{}, store.HumanWord{Body: body}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.Store.TakeWords(c.ID, true); err != nil {
		t.Fatal(err)
	}
	id, err := o.Store.AddConversationTask(c.ID, g.Repo, g.Base, g, nil)
	if err != nil {
		t.Fatal(err)
	}
	word, err := o.Store.HumanWord(c.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	stop := errors.New("확인 마침")
	var first string
	o.Orchestrator = model(func(_ context.Context, req codex.Request) (codex.Response, error) {
		text := messages(req)
		for _, part := range []string{"# 사람 원문(참고, 완료 기준은 명세가 정본)", "[1 · " + word.RecordedAt + "]\n" + body} {
			if !strings.Contains(text, part) {
				return codex.Response{}, fmt.Errorf("원문 누락: %q", text)
			}
		}
		if first == "" {
			first = req.RunID
		}
		if req.RunID != first {
			return codex.Response{}, stop
		}
		return reply(), nil
	})
	_, err = run(t.Context(), id, o)
	if !strings.Contains(fmt.Sprint(err), stop.Error()) {
		t.Fatal(err)
	}
}
