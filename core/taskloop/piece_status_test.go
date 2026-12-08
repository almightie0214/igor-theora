package taskloop_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestUnpinnedAcceptanceRetry(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	g.Criteria[0].Verify = "auto"
	put(t, filepath.Join(g.Repo, "theora.gate.json"), `{"prepare":["git hash-object base"],"checks":[{"run":"echo ok"}]}`)
	git(t, g.Repo, "commit", "-am", "prepare uses base")
	addTask(t, &g, o)
	coordinator := &script{turns: []codex.Response{
		reply(accept("blocked"), call("wait"), propose()),
		reply(accept("empty tree"), call("wait"), propose()),
		reply(accept("withdrawn test"), call("wait"), propose()),
		reply(accept("usable test"), call("wait")), pieceCycle(),
	}}
	o.Orchestrator = coordinator
	var progress strings.Builder
	o.Progress = &progress
	done := call("report", "status", "done", "summary", "ready", "command", checkCommand())
	withdraw := tool("report", map[string]any{"status": "done", "summary": "removed the obsolete test", "command": "echo check", "dispositions": []map[string]any{handled(1, "fixed", "removed the obsolete test")}})
	p.turns = []codex.Response{reply(report("blocked", "need more context")), reply(done), reply(write("check.cmd", outcomeCheck("feature")), call("shell", "command", shellLine("del base", "rm base")), done),
		reply(write("base", "base"), call("shell", "command", shellLine("del check.cmd", "rm check.cmd")), withdraw),
		reply(write("check.cmd", outcomeCheck("feature")), call("report", "status", "done", "summary", "check stalled", "command", stallLine)),
		reply(tool("report", map[string]any{"status": "done", "summary": "run the checker", "command": checkCommand(), "dispositions": []map[string]any{handled(1, "fixed", "selected the outcome check")}})),
		reply(reviewPass()), reply(write("feature", "ready"), report("done", "implemented")), reply(reviewPass())}
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || len(coordinator.requests) != 5 {
		t.Fatalf("%+v %v", res, err)
	}
	expectOutput(t, coordinator.requests[1], "wait", "blocked", "need more context")
	expectOutput(t, coordinator.requests[1], "propose_done", "error:")
	expectOutput(t, coordinator.requests[3], "propose_done", "not been pinned")
	if got := messages(p.requests[3]); !strings.Contains(got, "prepare가 실패") || !strings.Contains(got, "fatal:") || !strings.Contains(got, "git hash-object base") {
		t.Fatal("missing prepare failure evidence", got)
	}
	if strings.Contains(output(coordinator.requests[2], "wait"), `"pinned"`) {
		t.Fatal("empty acceptance piece reported a pin")
	}
	checkPreflightRecords(t, progress.String())
	var count int
	if err := taskDB(t).QueryRow("select count(*) from acceptance a join pieces p on a.task_id=p.task_id and a.snapshot=p.end_snapshot where p.id='p4'").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func checkPreflightRecords(t *testing.T, progress string) {
	t.Helper()
	db := taskDB(t)
	for _, prefix := range []string{
		"인수 테스트 고정 전 확인 · prepare: git hash-object base",
		"인수 테스트 고정 전 확인 · acceptance: " + stallLine,
		"인수 테스트 고정 전 확인 · acceptance: " + checkCommand(),
		"후보 판정 · acceptance: " + checkCommand(),
	} {
		var found bool
		if err := db.QueryRow("select exists(select 1 from events where kind='check' and instr(summary,?)=1)", prefix+" (").Scan(&found); err != nil || !found {
			t.Fatal(prefix, err)
		}
	}
	if !strings.Contains(progress, "인수 테스트 고정 전 확인 · acceptance 검사") {
		t.Fatal("missing stalled preflight in progress", progress)
	}
	var situation string
	if err := db.QueryRow("select situation from decisions where choice=?", "명령을 멈춤: "+stallLine).Scan(&situation); err != nil || !strings.HasPrefix(situation, "인수 테스트 고정 전 확인 · acceptance") {
		t.Fatal(situation, err)
	}
}

func TestPieceSessionRecovery(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	coordinator := &script{turns: []codex.Response{
		reply(spawn("silent piece"), call("wait")),
		reply(spawn("unavailable model"), call("wait")),
		reply(spawn("needs fresh context"), call("wait")),
		reply(propose()),
	}}
	o.Orchestrator = coordinator
	var firstRun string
	// Replies without a tool call count up to no_progress; a tool call resets the count.
	var silent []codex.Request
	o.Implementer = model(func(ctx context.Context, r codex.Request) (codex.Response, error) {
		prompt := messages(r)
		switch {
		case strings.Contains(prompt, "silent piece"):
			silent = append(silent, r)
			if len(silent) == 3 {
				return reply(tool("read", map[string]string{"path": "base"})), nil
			}
			return reply(codex.Item{Kind: "message", Role: "assistant", Text: "still thinking"}), nil
		case strings.Contains(prompt, "unavailable model"):
			// The provider stays down through every retry.
			return codex.Response{}, &testdir.HTTPError{Status: 503, Body: "ordinary provider failure", Header: http.Header{"Retry-After": {"0"}}}
		case firstRun == "":
			firstRun = r.RunID
			return reply(write("partial", "completed before overflow")), nil
		case firstRun == r.RunID:
			return codex.Response{}, codex.ErrContextOverflow
		default:
			// The handoff counts the file written before the overflow.
			if !strings.Contains(prompt, `{"path":".","files":1}`) || !strings.Contains(prompt, "needs fresh context") {
				return codex.Response{}, fmt.Errorf("missing continuation evidence %q", prompt)
			}
			return reply(report("done", "finished")), nil
		}
	})
	o.Reviewer = &script{turns: []codex.Response{reply(reviewPass())}}
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatalf("%+v %v", res, err)
	}
	expectOutput(t, coordinator.requests[1], "wait", `"status":"no_progress"`)
	if len(silent) != 6 {
		t.Fatalf("silent piece requests %d", len(silent))
	}
	for _, i := range []int{1, 2, 4, 5} {
		if last := silent[i].Items[len(silent[i].Items)-1]; last.Kind != "message" || last.Role == "assistant" || last.Text == "" {
			t.Fatalf("request %d after a reply without tools ends with %+v", i, last)
		}
	}
	expectOutput(t, coordinator.requests[2], "wait", "error", "retry limit")
	expectOutput(t, coordinator.requests[3], "wait", "finished", `{"path":".","files":1}`)
}

func TestStoreWriteStopsTask(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	db := taskDB(t)
	if _, err := db.Exec("create trigger stop_events before insert on events when new.role='implementer' begin select raise(abort,'cannot persist event'); end"); err != nil {
		t.Fatal(err)
	}
	var progress bytes.Buffer
	o.Progress = &progress
	res, err := run(t.Context(), g.ID, o)
	if err == nil || res.Reason != "error" || res.Commit != "" || !strings.Contains(err.Error(), "cannot persist event") {
		t.Fatalf("%+v %v", res, err)
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
	var reason string
	if err := db.QueryRow("select end_reason from tasks where id=?", g.ID).Scan(&reason); err != nil || reason != "error" {
		t.Fatal(reason, err)
	}

	// When the stop itself cannot be recorded, none of it is.
	if _, err := db.Exec("create trigger stop_status before insert on events when new.kind='task_status' and new.summary='error' begin select raise(abort,'cannot persist stop'); end"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t.Context(), g.ID, o); err == nil || !strings.Contains(err.Error(), "cannot persist stop") {
		t.Fatal(err)
	}
	var status string
	var stops, events int
	err = db.QueryRow("select status,(select count(*) from decisions where kind='stop'),(select count(*) from events where kind='task_status' and summary='error') from tasks where id=?", g.ID).Scan(&status, &stops, &events)
	if err != nil || status != "running" || stops != 1 || events != 1 {
		t.Fatal(status, stops, events, err)
	}
	checkSnapshotFailure(t, g, o)
}

// A snapshot that cannot be stored after a tool call stops the remaining calls.
func checkSnapshotFailure(t *testing.T, g taskloop.Task, o options) {
	t.Helper()
	db := taskDB(t)
	if _, err := db.Exec("drop trigger stop_events; drop trigger stop_status"); err != nil {
		t.Fatal(err)
	}
	g.ID = ""
	addTask(t, &g, o)
	first, second := write("a", "changed"), write("b", "never")
	first.CallID, second.CallID = "first", "second"
	o.Orchestrator = &script{turns: []codex.Response{reply(spawn("write twice"), call("wait"))}}
	o.Implementer = model(func(context.Context, codex.Request) (codex.Response, error) {
		var dir, ref string
		if err := db.QueryRow("select run_dir, snapshot_ref from tasks where id=?", g.ID).Scan(&dir, &ref); err != nil {
			return codex.Response{}, err
		}
		// Git refuses to update a ref whose lock file already exists.
		lock := filepath.Join(filepath.Dir(filepath.Dir(dir)), "internal.git", filepath.FromSlash(ref)+".lock")
		if err := os.WriteFile(lock, nil, 0600); err != nil {
			return codex.Response{}, err
		}
		return reply(first, second), nil
	})
	res, err := run(t.Context(), g.ID, o)
	if err == nil || res.Reason != "error" || !strings.Contains(err.Error(), "import snapshot") {
		t.Fatalf("%+v %v", res, err)
	}
	var calls string
	if err := db.QueryRow("select group_concat(summary) from events where task_id=? and kind='function_call' and role='implementer'", g.ID).Scan(&calls); err != nil || calls != "write first" {
		t.Fatalf("implementer calls %q, %v", calls, err)
	}
}
