package taskloop_test

import (
	"bytes"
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
	const command = "call ./check.cmd"
	put(t, filepath.Join(g.Repo, gate.Filename), `{"prepare":["echo setup"],"checks":["echo check","call ./check.cmd","echo check"]}`)
	git(t, g.Repo, "commit", "-am", "gate commands")
	first, other := g.Repo, filepath.Join(root, "other")
	git(t, root, "clone", "--local", first, other)
	git(t, other, "remote", "remove", "origin")
	previous := make(map[string]gate.CheckTimes)
	for i, repo := range []string{first, other, first, first} {
		g.ID, g.Repo = []string{"first", "other", "second", "third"}[i], repo
		addTask(t, g, o)
		coord := &script{turns: []codex.Response{reply(accept("write acceptance"), call("wait"), propose())}}
		reviewer := &script{turns: []codex.Response{reply(report("done", "criterion met"))}}
		o.Orchestrator, o.Reviewer = coord, reviewer
		impl.turns = []codex.Response{reply(write("check.cmd", "@echo accepted "+g.ID+"\r\n"), call("report", "status", "done", "summary", "checker", "command", command))}
		res, err := taskloop.Run(t.Context(), g.ID, o)
		if err != nil || res.Reason != "passed" {
			t.Fatalf("%s: %+v %v; gate: %s", g.ID, res, err, output(coord.requests[len(coord.requests)-1], "propose_done"))
		}
		prompt := messages(reviewer.requests[0])
		_, tail, ok := strings.Cut(prompt, "# Task and gate evidence\n")
		body, _, _ := strings.Cut(tail, "\n\n# Base to candidate diff")
		var evidence struct {
			Pairs struct {
				gate.PairMetrics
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
		previous[repo] = checkStoredTimes(t, g, evidence.Pairs.PairMetrics)
	}
}

func checkStoredTimes(t *testing.T, g taskloop.Task, reviewed gate.PairMetrics) gate.CheckTimes {
	t.Helper()
	key, err := taskloop.ProjectKey(g.Repo)
	if err != nil {
		t.Fatal(err)
	}
	var pairs, verdict []byte
	var count int
	err = taskDB(t).QueryRow(`select count(*), p.metrics, v.verdict from pair_metrics p join verdicts v on v.task_id=p.task_id
		where p.task_id=? and p.project=? and p.recorded_at<>''`, g.ID, key).Scan(&count, &pairs, &verdict)
	if err != nil || count != 1 {
		t.Fatalf("metrics rows %d: %v", count, err)
	}
	var stored gate.PairMetrics
	if err := json.Unmarshal(pairs, &stored); err != nil || !reflect.DeepEqual(stored, reviewed) {
		t.Fatalf("stored metrics %s vs reviewer %+v: %v", pairs, reviewed, err)
	}
	var v gate.Verdict
	if err := json.Unmarshal(verdict, &v); err != nil || len(v.Checks) != 5 || !v.Pass {
		t.Fatalf("verdict %s: %v", verdict, err)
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
	if !reflect.DeepEqual(stored.Times, want) || stored.Added == 0 || bytes.Contains(pairs, []byte("previous_pass")) {
		t.Fatalf("stored %s, expected current times %+v", pairs, want)
	}
	return want
}
