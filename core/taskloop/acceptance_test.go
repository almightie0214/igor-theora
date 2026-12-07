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
				return reply(write("check.cmd", testCode), report("done", "ready without command")), nil
			default:
				return reply(call("ask", "question", "confirm boundary")), nil
			}
		}
		if strings.Contains(toolSpec(r, "report"), "command") {
			return codex.Response{}, errors.New("ordinary piece exposes command")
		}
		resp := reply(call("shell", "command", "echo implementation-command"), write("result.txt", shellLine("green\r\n", "green\n")), write("check.cmd", testCode+shellLine("@rem changed\r\n", "# changed\n")), report("done", "feature ready"))
		resp.Provider, resp.Model, resp.Account = "sample-provider", "sample-model", "sample-account"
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
	reviewer := &script{turns: []codex.Response{reply(report("done", "test remains effective"))}}
	o.Reviewer = reviewer
	res, err := taskloop.Run(t.Context(), g.ID, o)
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
	for _, word := range []string{g.Criteria[0].Text, "auto", command, "use green", "public criterion", "acceptance"} {
		if !strings.Contains(messages(req), word) {
			t.Errorf("final reviewer missing %q", word)
		}
	}
	vs := gateResults(t)
	if len(vs) != 2 || vs[0].Pass || !vs[1].Pass || !slices.ContainsFunc(vs[1].Flags, func(f gate.Flag) bool { return f.Kind == "acceptance" && f.Path == "check.cmd" }) {
		t.Fatalf("verdicts %+v", vs)
	}
	checkTaskRows(t, res, command)
}

func checkTaskRows(t *testing.T, res taskloop.Result, command string) {
	t.Helper()
	db := taskDB(t)
	for _, filter := range []string{
		"tasks where status='stopped' and end_reason='passed'",
		"pieces where id='p2' and json_extract(report,'$.tokens')=76 and json_extract(report,'$.commands[0].command')='echo implementation-command' and json_extract(report,'$.commands[0].exit_code')=0",
		"decisions where actor='harness' and exists(select 1 from acceptance a where a.task_id=decisions.task_id and instr(choice,a.snapshot)>0)",
		"decisions where actor='orchestrator' and choice='use green'",
		"usage where provider='sample-provider' and model='sample-model' and account='sample-account' and input+output=76 and piece_id='p2' and role='implementer' and round=2",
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
	if err := json.Unmarshal([]byte(files), &hashes); err != nil || len(hashes) != 1 || hashes["check.cmd"] != wantHash {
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
	g, o, p := fixture(t, testdir.New(t))
	db := taskDB(t)
	p.turns = []codex.Response{
		reply(write("base", "unwanted change"), report("done", "try once")),
		reply(write("final", "published"), report("done", "ready")), reply(report("done", "accepted")),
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
	res, err := taskloop.Run(t.Context(), g.ID, o)
	if err != nil || git(t, g.Repo, "show", res.Commit+":base") != "base" || git(t, g.Repo, "show", res.Commit+":final") != "published" {
		t.Fatalf("%+v %v", res, err)
	}
}
