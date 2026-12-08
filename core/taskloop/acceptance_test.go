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
	expectOutput(t, requests[7], "fix", "error:", "일반 조각")
	expectOutput(t, requests[7], "review", "error:", "일반 조각")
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
	const path, design = "outcome.md", "Exercise the public entry point.\nInclude both fixture cases."
	g.Design = []string{path}
	put(t, filepath.Join(g.Repo, path), design)
	addTask(t, &g, o)
	put(t, filepath.Join(g.Repo, path), "Unregistered instructions from the working tree.")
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
	pieceReports := jury.turns[:3]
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
	checkRegisteredDesign(t, path, design, coord.requests, impl.requests, jury.requests)
	checkPieceReviewTurns(t, jury.requests, pieceReports, impl.requests[0].RunID)
	for _, word := range []string{"go:example.org/outcome/TestOutcome", "both cases covered", "both cases present", "+complete", "--- FAIL: TestOutcome", checkCommand()} {
		if !strings.Contains(jury.requests[3].Items[len(jury.requests[3].Items)-1].Text, word) {
			t.Fatalf("new full review missing %s", word)
		}
	}
	var final struct {
		PieceReports map[string]json.RawMessage `json:"piece_reports"`
	}
	readGateEvidence(t, jury.requests[4], &final)
	if _, present := final.PieceReports["p1"]; present {
		t.Fatal("pre-pin findings were assigned to the final reviewer")
	}
	var pins int
	if err := db.QueryRow("select count(*) from decisions where choice like '인수 테스트 고정 %'").Scan(&pins); err != nil || pins != 1 {
		t.Fatal("pin decisions", pins, err)
	}
}

func checkPieceReviewTurns(t *testing.T, reviews []codex.Request, reports []codex.Response, implementerID string) {
	t.Helper()
	first := reviews[0]
	for i, response := range reports {
		next := reviews[i+1]
		checkPreviousReport(t, reviews[i], next, response.Items[0])
		if next.Instructions != first.Instructions || toolSpec(next, "report") != toolSpec(first, "report") {
			t.Fatal("piece reviewer changed its contract or report schema between turns")
		}
	}
	if first.RunID == implementerID || first.RunID == reviews[len(reviews)-1].RunID {
		t.Fatal("piece review shared its session with the implementer or the final reviewer")
	}
}

func checkRegisteredDesign(t *testing.T, path, design string, roles ...[]codex.Request) {
	t.Helper()
	head := roles[0][0].Items[0].Text
	if !strings.Contains(head, path) || !strings.Contains(head, design) {
		t.Fatal("task brief is missing the registered design")
	}
	for _, requests := range roles {
		for _, req := range requests {
			if len(req.Items) == 0 || req.Items[0].Text != head || strings.Contains(messages(req), "Unregistered instructions from the working tree.") {
				t.Fatalf("%s did not receive the same fixed design", req.Model)
			}
		}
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
