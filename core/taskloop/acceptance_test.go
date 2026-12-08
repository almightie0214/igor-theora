package taskloop_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestAcceptanceRoundsAndStore(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	g.Criteria[0] = gate.Criterion{Text: "result.txt contains green", Verify: "auto"}
	addTask(t, &g, o)
	command := shellLine("call ./check.cmd", "sh ./check.cmd")
	testCode := shellLine("@findstr /x green result.txt || (echo missing-green & exit /b 1)\r\n", "grep -qx green result.txt || { echo missing-green; exit 1; }\n")
	o.Implementer = model(func(ctx context.Context, r codex.Request) (codex.Response, error) {
		if strings.Contains(messages(r), "build checker") {
			if !strings.Contains(toolSpec(r, "report"), "command") {
				return codex.Response{}, errors.New("command missing from acceptance schema")
			}
			switch {
			case output(r, "report") != "":
				if !strings.HasPrefix(output(r, "report"), "error:") {
					return codex.Response{}, errors.New("accepted missing command")
				}
				return reply(call("report", "status", "done", "summary", "checker ready", "command", command)), nil
			case output(r, "ask") != "":
				return reply(write("check.cmd", testCode), write("fixture.txt", "pinned input"), report("done", "ready without command")), nil
			default:
				return reply(call("ask", "question", "confirm boundary")), nil
			}
		}
		if strings.Contains(toolSpec(r, "report"), "command") {
			return codex.Response{}, errors.New("ordinary piece exposes command")
		}
		// Changing one pinned file and deleting another leaves the gate to the reviewer.
		resp := reply(call("shell", "command", "echo implementation-command"), write("result.txt", shellLine("green\r\n", "green\n")), write("check.cmd", testCode+shellLine("@rem changed\r\n", "# changed\n")), call("shell", "command", shellLine("del fixture.txt", "rm fixture.txt")), report("done", "feature ready"))
		resp.Usage = codex.Usage{Input: 71, Output: 5, CachedInput: 4, CacheWrite: 8}
		return resp, nil
	})
	orchestrator := &script{turns: []codex.Response{
		reply(spawn("no marker"), propose()),
		reply(accept("build checker"), call("wait", "piece", "p1")),
		reply(accept("another checker"), call("answer", "piece", "p1", "text", "yes"), call("wait")),
		reply(accept("late checker"), call("decide", "situation", "color unspecified", "choice", "use green", "reason", "public criterion"), call("handoff", "interpretation", "checker written"), propose()),
		reply(spawn("implement color"), call("wait")),
		reply(propose()),
	}}
	o.Orchestrator = orchestrator
	reviewer := &script{turns: []codex.Response{reply(reviewPass())}}
	o.Reviewer = reviewer
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || res.Round != 2 {
		t.Fatalf("%+v %v; verdicts: %+v", res, err, gateResults(t))
	}
	requests := orchestrator.requests
	if len(requests) != 6 {
		t.Fatalf("orchestrator requests %d", len(requests))
	}
	for _, r := range requests {
		if r.RunID != requests[0].RunID {
			t.Fatal("orchestrator changed between rounds")
		}
	}
	expectOutput(t, requests[1], "spawn", "error:")
	expectOutput(t, requests[1], "propose_done", "error:")
	expectOutput(t, requests[2], "wait", "confirm boundary")
	expectOutput(t, requests[3], "spawn", "error:")
	expectOutput(t, requests[3], "wait", "checker ready")
	expectOutput(t, requests[4], "spawn", "error:")
	expectOutput(t, requests[4], "propose_done", "cmd:"+command, "missing-green")
	expectOutput(t, requests[5], "wait", "implementation-command", "feature ready")
	req := reviewer.requests[0]
	for _, word := range []string{g.Criteria[0].Text, "auto", command, "use green", "public criterion", "acceptance", g.OutOfScope[0], g.Constraints[0], "fixture.txt"} {
		if !strings.Contains(messages(req), word) {
			t.Errorf("final reviewer missing %q", word)
		}
	}
	vs := gateResults(t)
	var pinned []string
	for _, f := range vs[len(vs)-1].Flags {
		if f.Kind == "acceptance" {
			pinned = append(pinned, f.Path)
		}
	}
	if len(vs) != 2 || vs[0].Pass || !vs[1].Pass || !slices.Equal(pinned, []string{"check.cmd", "fixture.txt"}) {
		t.Fatalf("verdicts %+v", vs)
	}
	checkTaskRows(t, res, command)
}

func TestAcceptanceRevisionRepins(t *testing.T) {
	t.Parallel()
	g, o, impl := fixture(t, testdir.New(t))
	g.Criteria[0].Verify = "auto"
	addTask(t, &g, o)
	wait := call("wait")
	o.Orchestrator = &script{turns: []codex.Response{
		reply(accept("write checker"), wait, call("review", "piece", "p1", "focus", "check the criterion"), wait),
		reply(spawn("implement"), wait, propose()),
		reply(tool("fix", map[string]any{"piece": "p1", "findings": []int{1}}), wait, propose()),
	}}
	done := func(command string) codex.Item {
		return tool("report", map[string]any{"status": "done", "summary": "checker revised", "command": command, "dispositions": []map[string]any{handled(1, "fixed", "updated the checker and its invocation")}})
	}
	fail := shellLine("exit /b 1", "exit 1")
	impl.turns = []codex.Response{
		reply(write("checker", "initial"), call("report", "status", "done", "summary", "tests ready", "command", "echo initial")),
		reply(write("checker", "reviewed"), done(fail)),
		reply(write("feature", "implementation"), report("done", "ready")),
		reply(write("checker", "verified"), write("fixture", "input"), done("echo confirmed")),
	}
	jury := &script{turns: []codex.Response{reply(findings(finding(1, 0))), reply(causeReport(1, true, "criterion checked")), reply(causeReport(1, true, "command checked")), reply(reviewPass())}}
	o.Reviewer = jury
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatal(res, err)
	}
	verdicts := gateResults(t)
	if len(verdicts) != 2 || verdicts[0].Pass || !strings.Contains(verdicts[0].Reason, fail) || !verdicts[1].Pass {
		t.Fatal(verdicts)
	}
	final := messages(jury.requests[len(jury.requests)-1])
	for _, want := range []string{`"command":"echo confirmed"`, `"files":["checker","fixture"]`, "인수 테스트 재고정"} {
		if !strings.Contains(final, want) {
			t.Fatalf("final reviewer missing %s: %s", want, final)
		}
	}
	for _, f := range verdicts[1].Flags {
		if f.Kind == "acceptance" {
			t.Fatal("stale pin", f)
		}
	}
	var decisions int
	if err := taskDB(t).QueryRow("SELECT count(*) FROM decisions WHERE actor='harness' AND choice LIKE '인수 테스트 재고정 %' AND reason<>''").Scan(&decisions); err != nil || decisions != 2 {
		t.Fatal(decisions, err)
	}
}

func checkTaskRows(t *testing.T, res taskloop.Result, command string) {
	t.Helper()
	db := taskDB(t)
	for _, filter := range []string{
		"tasks where status='stopped' and end_reason='passed'",
		"pieces where id='p2' and json_extract(report,'$.tokens')=76 and json_extract(report,'$.commands[0].command')='echo implementation-command' and json_extract(report,'$.commands[0].exit_code')=0",
		"decisions where actor='harness' and exists(select 1 from acceptance a where a.task_id=decisions.task_id and instr(choice,a.snapshot)>0)",
		"decisions where actor='orchestrator' and choice='use green'",
		"usage where provider='codex' and model='implementer' and account='codex' and input+output=76 and piece_id='p2' and role='implementer'",
	} {
		var found bool
		if err := db.QueryRow("select exists(select 1 from " + filter + ")").Scan(&found); err != nil || !found {
			t.Errorf("missing %s: %v", filter, err)
		}
	}
	var cmd, files, end, pinned string
	err := db.QueryRow("select a.command,a.file_hashes,p.end_snapshot,a.snapshot from acceptance a join pieces p on a.task_id=p.task_id where p.acceptance=1").Scan(&cmd, &files, &end, &pinned)
	if err != nil || cmd != command || end != pinned || end == "" {
		t.Fatalf("pinned %q %q %q %v", cmd, end, pinned, err)
	}
	internal := filepath.Join(filepath.Dir(filepath.Dir(res.Dir)), "internal.git")
	wantHash := git(t, internal, "rev-parse", pinned+":check.cmd")
	var hashes map[string]string
	if err := json.Unmarshal([]byte(files), &hashes); err != nil || len(hashes) != 2 || hashes["check.cmd"] != wantHash || hashes["fixture.txt"] == "" {
		t.Fatalf("pinned files %s", files)
	}
	checkEventFiles(t, res.Dir)
}
func checkEventFiles(t *testing.T, dir string) {
	t.Helper()
	db := taskDB(t)
	var path string
	if err := db.QueryRow("select transcript_path from events where kind='model_request' and role='implementer' limit 1").Scan(&path); err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestRollbackSnapshot(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	put(t, filepath.Join(g.Repo, ".gitignore"), "*.tmp\nnode_modules/\n")
	git(t, g.Repo, "commit", "-am", "ignore dependencies")
	db := taskDB(t)
	// The first piece turns a file into a folder and another into a hard link
	// to a file under .git; rolling back must restore both without writing through.
	// The dependencies it installs are ignored, so the rollback leaves them.
	reshape := shellLine(`(mkdir .git 2>nul) & echo private>.git\private && del base && mklink /H base .git\private && del CLAUDE.md && mkdir CLAUDE.md && echo inner>CLAUDE.md\inner`,
		"mkdir -p .git && echo private > .git/private && rm base && ln .git/private base && rm CLAUDE.md && mkdir CLAUDE.md && echo inner > CLAUDE.md/inner")
	p.turns = []codex.Response{
		reply(write("base", "unwanted change"), tool("shell", map[string]string{"command": reshape}), install("installed"), report("done", "try once")),
		reply(tool("shell", map[string]string{"command": shellLine(`type .git\private & type node_modules\pkg\index.js`, "cat .git/private node_modules/pkg/index.js")}), tool("read", map[string]string{"path": "CLAUDE.md"})),
		reply(write("final", "published"), report("done", "ready")), reply(reviewPass()),
	}
	var turns int
	o.Orchestrator = model(func(ctx context.Context, r codex.Request) (codex.Response, error) {
		turns++
		switch turns {
		case 1:
			return reply(spawn("try"), call("wait")), nil
		case 2:
			var start string
			if err := db.QueryRow("select start_snapshot from pieces where id='p1'").Scan(&start); err != nil {
				return codex.Response{}, err
			}
			return reply(call("rollback", "snapshot", start)), nil
		case 3:
			if msg := output(r, "rollback"); strings.HasPrefix(msg, "error:") || !strings.Contains(msg, ".git") {
				return codex.Response{}, fmt.Errorf("missing external git notice %q", msg)
			}
			return pieceCycle(), nil
		}
		return codex.Response{}, errors.New("extra turn")
	})
	res, err := run(t.Context(), g.ID, o)
	if err != nil || git(t, g.Repo, "show", res.Commit+":base") != "base" || git(t, g.Repo, "show", res.Commit+":final") != "published" || git(t, g.Repo, "show", res.Commit+":CLAUDE.md") != "source C" {
		t.Fatalf("%+v %v", res, err)
	}
	var reshaped bool
	if err := db.QueryRow("select json_extract(report,'$.commands[0].exit_code')=0 from pieces where id='p1'").Scan(&reshaped); err != nil || !reshaped {
		t.Fatal("first piece did not reshape the files", err)
	}
	expectOutput(t, p.requests[2], "shell", "exit_code=0", "private", "installed")
	expectOutput(t, p.requests[2], "read", "source C")
}
