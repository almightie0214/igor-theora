package taskloop_test

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestPreviousPassCheckTimes(t *testing.T) {
	root := testdir.New(t)
	g, o, impl := fixture(t, root)
	g.Criteria[0].Verify = "auto"
	command := shellLine("call ./check.cmd", "sh ./check.cmd")
	put(t, filepath.Join(g.Repo, gate.Filename), `{"prepare":["echo setup"],"checks":[{"run":"echo check"},{"run":"`+command+`"},{"run":"echo check"}]}`)
	git(t, g.Repo, "commit", "-am", "gate commands")
	first, other := g.Repo, filepath.Join(root, "other")
	git(t, root, "clone", "--local", first, other)
	git(t, other, "remote", "remove", "origin")
	previous := make(map[string]gate.CheckTimes)
	for _, repo := range []string{first, other, first, first} {
		g.ID, g.Repo = "", repo
		addTask(t, &g, o)
		coord := &script{turns: []codex.Response{reply(accept("write acceptance"), call("wait"), propose())}}
		reviewer := &script{turns: []codex.Response{reply(report("done", "criterion met"))}}
		o.Orchestrator, o.Reviewer = coord, reviewer
		impl.turns = []codex.Response{reply(write("check.cmd", shellLine("@echo accepted "+g.ID+"\r\n", "echo accepted "+g.ID+"\n")), call("report", "status", "done", "summary", "checker", "command", command))}
		res, err := taskloop.Run(t.Context(), g.ID, o)
		if err != nil || res.Reason != "passed" {
			t.Fatalf("%s: %+v %v; gate: %s", g.ID, res, err, output(coord.requests[len(coord.requests)-1], "propose_done"))
		}
		prompt := messages(reviewer.requests[0])
		_, tail, ok := strings.Cut(prompt, "# Task and gate evidence\n")
		body, _, _ := strings.Cut(tail, "\n\n# Base to candidate diff")
		var evidence struct {
			Pairs struct {
				Previous json.RawMessage `json:"previous_pass_check_times"`
			}
		}
		if err := json.Unmarshal([]byte(body), &evidence); err != nil || !ok {
			t.Fatalf("review input %q: %v", body, err)
		}
		if want, ok := previous[repo]; ok {
			var got gate.CheckTimes
			if err := json.Unmarshal(evidence.Pairs.Previous, &got); err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("%s previous times %+v, want %+v: %v", g.ID, got, want, err)
			}
		} else if string(evidence.Pairs.Previous) != `"이전 통과 없음"` {
			t.Fatalf("first pass of %s: %s", repo, evidence.Pairs.Previous)
		}
		previous[repo] = checkStoredTimes(t, g.ID)
	}
}

func checkStoredTimes(t *testing.T, id string) gate.CheckTimes {
	t.Helper()
	var raw []byte
	if err := taskDB(t).QueryRow("select verdict from rounds where task_id=? and verdict is not null order by number", id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var v gate.Verdict
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Checks) != 5 {
		t.Fatal(v, err)
	}
	var want gate.CheckTimes
	for _, check := range v.Checks[1:4] {
		if check.Elapsed <= 0 {
			t.Fatal("missing measurement", check)
		}
		want.Checks = append(want.Checks, gate.CommandTime{Command: check.Command, Elapsed: check.Elapsed})
		want.Total += check.Elapsed
	}
	last := v.Checks[4]
	want.Acceptance = &gate.CommandTime{Command: last.Command, Elapsed: last.Elapsed}
	return want
}
