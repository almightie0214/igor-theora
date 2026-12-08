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

// Each synthetic check starts red and turns green only when the feature file exists.
func outcomeCheck(file string) string {
	return shellLine("@if exist "+file+" exit /b 0\r\n@echo --- FAIL: TestOutcome\r\n@echo FAIL\texample.org/outcome\r\n@exit /b 1\r\n",
		"test -f "+file+" && exit 0\necho '--- FAIL: TestOutcome'\necho 'FAIL\texample.org/outcome'\nexit 1\n")
}

func checkCommand() string { return shellLine("call ./check.cmd", "sh ./check.cmd") }

func TestAcceptanceRoundsAndStore(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	put(t, filepath.Join(g.Repo, "old-input"), "pinned input")
	put(t, filepath.Join(g.Repo, "legacy.test"), "assert old behavior")
	git(t, g.Repo, "add", "old-input", "legacy.test")
	git(t, g.Repo, "commit", "-m", "old behavior tests")
	g.Criteria[0] = gate.Criterion{Text: "result.txt contains green", Verify: "auto"}
	addTask(t, &g, o)
	command := checkCommand()
	testCode := shellLine("@findstr /x green result.txt >nul && exit /b 0\r\n", "grep -qx green result.txt && exit 0\n") + shellLine("@echo --- FAIL: TestOutcome\r\n@echo FAIL\texample.org/outcome\r\n@exit /b 1\r\n", "echo '--- FAIL: TestOutcome'\necho 'FAIL\texample.org/outcome'\nexit 1\n")
	o.Implementer = colorImplementer(command, testCode)
	orchestrator := &script{turns: []codex.Response{
		reply(spawn("no marker"), propose()),
		reply(accept("build checker"), call("wait", "piece", "p1")),
		reply(accept("another checker"), call("answer", "piece", "p1", "text", "yes"), call("wait")),
		reply(accept("late checker"), call("decide", "situation", "color unspecified", "choice", "use green", "reason", "public criterion"), call("handoff", "interpretation", "checker written"), propose()),
		reply(spawn("implement color"), call("wait")),
		reply(propose()),
		reply(tool("fix", map[string]any{"piece": "p1", "findings": []int{1}}), call("review", "piece", "p1", "focus", "change the pin")),
		reply(tool("fix", map[string]any{"piece": "p2", "findings": []int{1, 2, 3, 4}}), call("wait"), propose()),
	}}
	o.Orchestrator = orchestrator
	reviewer := &script{turns: []codex.Response{reply(reviewPass()), reply(tool("report", map[string]any{"checks": []map[string]any{
		{"number": 1, "closed": true, "reason": "check restored"}, {"number": 2, "closed": true, "reason": "input restored"},
		{"number": 3, "closed": true, "reason": "obsolete test absent"}, {"number": 4, "closed": true, "reason": "old input absent"},
	}})), reply(reviewPass())}}
	o.Reviewer = reviewer
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || res.Round != 3 {
		t.Fatalf("%+v %v; verdicts: %+v", res, err, gateResults(t))
	}
	requests := orchestrator.requests
	if len(requests) != 8 {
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
	expectOutput(t, requests[3], "wait", `"pinned":{`, "checker ready", command, "check.cmd", "fixture.txt")
	expectOutput(t, requests[4], "spawn", "error:")
	expectOutput(t, requests[4], "propose_done", "go:example.org/outcome/TestOutcome", "--- FAIL: TestOutcome")
	expectOutput(t, requests[5], "wait", "implementation-command", "feature ready")
	expectOutput(t, requests[6], "propose_done", "acceptance:check.cmd", "acceptance:fixture.txt", "acceptance:legacy.test", "acceptance:old-input", `"number":1`, `"number":2`)
	expectOutput(t, requests[7], "fix", "error:", "stop_acceptance")
	expectOutput(t, requests[7], "review", "error:", "stop_acceptance")
	if strings.Contains(output(requests[5], "wait"), `"pinned"`) {
		t.Fatal("ordinary piece reported an acceptance pin")
	}
	checkPinnedVerdicts(t, g, reviewer.requests[len(reviewer.requests)-1], command)
	checkTaskRows(t, res, command)
}

func colorImplementer(command, testCode string) model {
	return func(ctx context.Context, r codex.Request) (codex.Response, error) {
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
				return reply(write("check.cmd", testCode), call("shell", "command", shellLine("move old-input fixture.txt && del legacy.test", "mv old-input fixture.txt && rm legacy.test")), report("done", "ready without command")), nil
			default:
				return reply(call("ask", "question", "confirm boundary")), nil
			}
		}
		if strings.Contains(toolSpec(r, "report"), "command") {
			return codex.Response{}, errors.New("ordinary piece exposes command")
		}
		if strings.Contains(messages(r), "acceptance:check.cmd") {
			return reply(write("check.cmd", testCode), write("fixture.txt", "pinned input"),
				call("shell", "command", shellLine("del legacy.test old-input", "rm legacy.test old-input")),
				submit(handled(1, "fixed", "restored the original check"), handled(2, "fixed", "restored the original input"), handled(3, "fixed", "removed the obsolete test"), handled(4, "fixed", "removed the obsolete input"))), nil
		}
		// Include resurrected paths from a deletion and a rename.
		resp := reply(call("shell", "command", "echo implementation-command"), write("result.txt", shellLine("green\r\n", "green\n")), write("check.cmd", testCode+shellLine("@rem changed\r\n", "# changed\n")), call("shell", "command", shellLine("del fixture.txt", "rm fixture.txt")), write("legacy.test", "assert old behavior"), write("old-input", "pinned input"), report("done", "feature ready"))
		resp.Usage = codex.Usage{Input: 71, Output: 5, CachedInput: 4, CacheWrite: 8}
		return resp, nil
	}
}

func checkPinnedVerdicts(t *testing.T, g taskloop.Task, req codex.Request, command string) {
	t.Helper()
	for _, word := range []string{g.Criteria[0].Text, "auto", command, "use green", "public criterion", "acceptance", g.OutOfScope[0], g.Constraints[0], "fixture.txt"} {
		if !strings.Contains(messages(req), word) {
			t.Errorf("final reviewer missing %q", word)
		}
	}
	vs := gateResults(t)
	var pinned []string
	for _, f := range vs[1].Flags {
		if f.Kind == "acceptance" {
			pinned = append(pinned, f.Path)
		}
	}
	if len(vs) != 3 || vs[0].Pass || vs[1].Pass || !vs[2].Pass || !slices.Equal(pinned, []string{"check.cmd", "fixture.txt", "legacy.test", "old-input"}) {
		t.Fatalf("verdicts %+v", vs)
	}
}

func TestAcceptanceReviewClosesBeforePin(t *testing.T) {
	t.Parallel()
	g, o, impl := fixture(t, testdir.New(t))
	g.Criteria[0].Verify = "auto"
	addTask(t, &g, o)
	db := taskDB(t)
	wait := call("wait")
	coord := &script{turns: []codex.Response{
		reply(accept("write checker"), wait),
		reply(propose(), call("answer", "piece", "p1", "text", "continue"), wait),
		pieceCycle(),
	}}
	o.Orchestrator = coord
	done := func(number int, cause string) codex.Item {
		return tool("report", map[string]any{"status": "done", "summary": "checker revised", "command": checkCommand(), "dispositions": []map[string]any{handled(number, "fixed", cause)}})
	}
	impl.turns = []codex.Response{
		reply(write("check.cmd", "echo previously-green"), call("report", "status", "done", "summary", "tests ready", "command", checkCommand())),
		reply(write("check.cmd", shellLine("@echo undefined: oldName\r\n@echo FAIL\texample.org/outcome [build failed]\r\n@exit /b 1\r\n", "echo 'undefined: oldName'\necho 'FAIL\texample.org/outcome [build failed]'\nexit 1\n")), done(1, "the command never exercised the feature")),
		reply(write("check.cmd", outcomeCheck("feature")), done(1, "removed the stale symbol")),
		reply(write("fixture", "incomplete"), done(3, "included the fixture")),
		reply(call("ask", "question", "still working on the missing case")),
		reply(write("fixture", "complete"), done(3, "both cases covered")),
		reply(write("feature", "ready"), report("done", "implemented")),
	}
	jury := &script{turns: []codex.Response{
		reply(findings(finding(3, 0))),
		reply(causeReport(3, false, "missing a second case")), reply(causeReport(3, true, "both cases present")),
		reply(reviewPass()), reply(reviewPass()),
	}}
	o.Reviewer = model(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		if !strings.Contains(messages(req), "# Task and gate evidence") {
			var pinned int
			if err := db.QueryRow("select count(*) from acceptance").Scan(&pinned); err != nil || pinned != 0 {
				return codex.Response{}, fmt.Errorf("pin before clean review: %d, %v", pinned, err)
			}
		}
		return jury.Complete(ctx, req)
	})
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || len(impl.requests) != 7 || len(jury.requests) != 5 || len(coord.requests) != 3 {
		t.Fatalf("result %+v %v, requests %d/%d/%d", res, err, len(impl.requests), len(jury.requests), len(coord.requests))
	}
	checkPreflightFeedback(t, impl.requests)
	expectOutput(t, coord.requests[1], "wait", "still working")
	expectOutput(t, coord.requests[2], "propose_done", "error:")
	expectOutput(t, coord.requests[2], "wait", checkCommand(), "fixture", "check.cmd")
	if jury.requests[0].RunID == jury.requests[3].RunID {
		t.Fatal("full acceptance review reused its session")
	}
	for _, word := range []string{"go:example.org/outcome/TestOutcome", "both cases covered", "both cases present", "+complete", "--- FAIL: TestOutcome", checkCommand()} {
		if !strings.Contains(messages(jury.requests[3]), word) {
			t.Fatalf("new full review missing %s", word)
		}
	}
	var pins int
	if err := db.QueryRow("select count(*) from decisions where choice like '인수 테스트 고정 %'").Scan(&pins); err != nil || pins != 1 {
		t.Fatal("pin decisions", pins, err)
	}
}

func checkPreflightFeedback(t *testing.T, requests []codex.Request) {
	t.Helper()
	if got := messages(requests[1]); !strings.Contains(got, "previously-green") || !strings.Contains(got, checkCommand()) || !strings.Contains(got, "이미 통과") {
		t.Fatal("missing evidence of success on base", got)
	}
	if got := messages(requests[2]); !strings.Contains(got, "cmd:"+checkCommand()) || !strings.Contains(got, "undefined: oldName") || !strings.Contains(got, "명령 단위") {
		t.Fatal("missing command failure and compiler output", got)
	}
}

func TestWrongAcceptanceStopsTask(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"orchestrator", "final reviewer"} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			g, o, impl := fixture(t, testdir.New(t))
			g.Criteria[0].Verify = "auto"
			addTask(t, &g, o)
			const test, reason = "TestOutcome", "expects the wrong color"
			wait := call("wait")
			coord := &script{turns: []codex.Response{reply(accept("write check"), wait)}}
			jury := &script{turns: []codex.Response{reply(reviewPass())}}
			code := shellLine("@if exist feature exit /b 0\r\n@echo FAIL  src/color.test.ts ^> "+test+"\r\n@exit /b 1\r\n",
				"test -f feature && exit 0\necho 'FAIL  src/color.test.ts > "+test+"'\nexit 1\n")
			impl.turns = []codex.Response{reply(write("check.cmd", code), call("report", "status", "done", "summary", "ready", "command", checkCommand()))}
			if source == "orchestrator" {
				coord.turns = append(coord.turns, reply(spawn("implement"), wait), reply(call("stop_acceptance", "test", test, "reason", reason)))
				impl.turns = append(impl.turns, reply(call("ask", "question", "is this assertion correct?")))
			} else {
				coord.turns = append(coord.turns, pieceCycle())
				impl.turns = append(impl.turns, reply(write("feature", "ready"), report("done", "implemented")))
				jury.turns = append(jury.turns, reply(tool("report", map[string]any{"findings": []any{}, "acceptance_wrong": map[string]string{"test": test, "reason": reason}})))
			}
			o.Orchestrator, o.Reviewer = coord, jury
			res := recoverAcceptanceStop(t, g.ID, o)
			if got := messages(jury.requests[0]); !strings.Contains(got, "src/color.test.ts") || !strings.Contains(got, "cmd:"+checkCommand()) {
				t.Fatal("reviewer did not receive unrecognized failure output", got)
			}
			result := get(t, res.Dir, "result.json")
			db := taskDB(t)
			var stops int
			if err := db.QueryRow("select count(*) from decisions where kind='stop' and instr(reason,?)>0 and instr(reason,?)>0", test, reason).Scan(&stops); err != nil || stops != 1 || !strings.Contains(result, test) || !strings.Contains(result, reason) {
				t.Fatal(stops, err, result)
			}
			if source == "final reviewer" {
				resumeWithPin(t, g.ID, o, res.Dir)
			}
			if source == "orchestrator" {
				var status string
				if err := db.QueryRow("select status from pieces where id='p2'").Scan(&status); err != nil || status != "canceled" {
					t.Fatal(status, err)
				}
			}
		})
	}
}

// Explicitly run the same stopped Task again, without changing its specification.
func resumeWithPin(t *testing.T, id string, o options, dir string) {
	t.Helper()
	coord := &script{turns: []codex.Response{reply(accept("replace checker")), reply(propose())}}
	reviewer := &script{turns: []codex.Response{reply(reviewPass())}}
	o.Orchestrator, o.Reviewer = coord, reviewer
	res, err := run(t.Context(), id, o)
	if err != nil || res.Reason != "passed" || res.Dir != dir || len(coord.requests) != 2 || len(reviewer.requests) != 1 {
		t.Fatal(res, err, len(coord.requests), len(reviewer.requests))
	}
	expectOutput(t, coord.requests[1], "spawn", "already pinned")
}

// Fail just the final stop transaction. The tool result or verdict has been
// recorded, and restarting must deliver it even with every model unavailable.
func recoverAcceptanceStop(t *testing.T, id string, o options) taskloop.Result {
	t.Helper()
	db := taskDB(t)
	if _, err := db.Exec("create trigger interrupt_stop before update of status on tasks when new.status='stopped' begin select raise(abort,'interrupted stop'); end"); err != nil {
		t.Fatal(err)
	}
	first, err := run(t.Context(), id, o)
	if err == nil || !strings.Contains(err.Error(), "interrupted stop") {
		t.Fatal(first, err)
	}
	if _, err := db.Exec("drop trigger interrupt_stop"); err != nil {
		t.Fatal(err)
	}
	unavailable := new(script)
	o.Orchestrator, o.Implementer, o.Reviewer = unavailable, unavailable, unavailable
	res, err := run(t.Context(), id, o)
	if err != nil || res.Reason != "acceptance_wrong" || res.Dir != first.Dir || res.Commit != "" || len(unavailable.requests) != 0 {
		t.Fatal(res, err, len(unavailable.requests))
	}
	return res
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
	if err := json.Unmarshal([]byte(files), &hashes); err != nil || len(hashes) != 4 || hashes["check.cmd"] != wantHash || hashes["fixture.txt"] == "" {
		t.Fatalf("pinned files %s", files)
	}
	for _, path := range []string{"legacy.test", "old-input"} {
		if hash, pinned := hashes[path]; !pinned || hash != "" {
			t.Fatal("missing pinned deletion", path, hashes)
		}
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
