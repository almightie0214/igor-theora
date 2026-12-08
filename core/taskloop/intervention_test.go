package taskloop_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestRoundInterventions(t *testing.T) {
	t.Parallel()
	g, o, impl := fixture(t, testdir.New(t))
	checkWorkerShutdown(t, &o)
	check := shellLine("type work & findstr /x A work >nul", "cat work; grep -qx A work")
	put(t, filepath.Join(g.Repo, "work"), "A"+shellLine("\r\n", "\n"))
	git(t, g.Repo, "add", "work")
	setChecks(t, g.Repo, check)
	coord, review := new(script), new(script)
	o.Orchestrator, o.Reviewer = coord, review
	var progress bytes.Buffer
	o.Progress = &progress
	for i, contents := range []string{"A", "A", "B", "C", "A", "A", "B"} {
		desc := fmt.Sprintf("attempt-%d", i+1)
		turn := reply(spawn(desc), call("wait"), call("handoff", "interpretation", "strategy "+desc), propose())
		if i == 4 || i == 6 {
			turn.Items = append(turn.Items, spawn("after-proposal"))
		}
		coord.turns = append(coord.turns, turn)
		impl.turns = append(impl.turns, reply(write("work", contents+shellLine("\r\n", "\n")), report("done", "result "+desc)))
		if contents == "A" {
			review.turns = append(review.turns, reply(tool("report", map[string]any{"findings": []map[string]any{{
				"number": 1, "location": "work", "observation": "review " + desc + ": file contains A", "expected": "file contains a complete result",
			}}})))
		}
	}
	firstReport := review.turns[0].Items[0]
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "no_progress" || res.Round != 7 || res.Commit != "" || res.CleanupError != "" {
		t.Fatalf("stopped Task %+v: %v", res, err)
	}
	if !strings.Contains(progress.String(), "no_progress") || evidence(t, res.Dir, "result.json")["reason"] != res.Reason {
		t.Fatal("stop missing from progress or result", progress.String())
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
	checkPreviousReport(t, review.requests[0], review.requests[1], firstReport)
	var current struct {
		Previous []struct{ Observation string } `json:"previous_findings"`
	}
	readGateEvidence(t, review.requests[1], &current)
	if len(current.Previous) != 1 || !strings.Contains(current.Previous[0].Observation, "review attempt-1") {
		t.Fatal("round two reviewer is missing the current evidence", current)
	}
	checkRoundMessages(t, coord.requests, check)
	checkRoundHistory(t)
	checkStoppedTask(t)
}

type observedWorker struct {
	taskloop.Worker
	closed bool
}

func (w *observedWorker) Close() error {
	err := w.Worker.Close()
	w.closed = err == nil
	return err
}

func checkWorkerShutdown(t *testing.T, opts *options) {
	t.Helper()
	start := opts.StartWorker
	opts.StartWorker = func(ctx context.Context, exe, dir string, policy sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
		worker, err := start(ctx, exe, dir, policy, env)
		if err != nil {
			return nil, err
		}
		w := &observedWorker{Worker: worker}
		t.Cleanup(func() {
			if !w.closed || ctx.Err() == nil {
				t.Errorf("worker %s after stop: closed=%t context=%v", dir, w.closed, ctx.Err())
			}
		})
		return w, nil
	}
}

func checkRoundMessages(t *testing.T, req []codex.Request, check string) {
	t.Helper()
	if req[0].RunID == req[5].RunID {
		t.Fatal("new_session reused coordinator")
	}
	for i := range req {
		if i != 0 && i != 5 && req[i].RunID != req[i-1].RunID {
			t.Fatalf("unexpected session change at round %d", i+1)
		}
	}
	expectOutput(t, req[2], "propose_done", "no_diff", `"repeat_count":1`, "review attempt-1", "result attempt-2")
	expectOutput(t, req[4], "propose_done", "same_failure", "result attempt-3", "result attempt-4")
	checkFeedbackAttempts(t, output(req[4], "propose_done"), check)
	if output(req[5], "propose_done") != "" || !strings.Contains(messages(req[5]), "strategy attempt-5") ||
		!strings.Contains(messages(req[5]), `"intervention_stage":"new_session"`) || !strings.Contains(messages(req[5]), `"repeat_count":2`) {
		t.Fatal("new coordinator lacks fresh Task and handoff", messages(req[5]))
	}
	expectOutput(t, req[6], "propose_done", "나눠", "result attempt-1", "result attempt-5", "result attempt-6")
}

func checkFeedbackAttempts(t *testing.T, summary, check string) {
	t.Helper()
	var feedback struct {
		Attempts []struct {
			Snapshot string
			Keys     []string `json:"new_failures"`
		}
	}
	if err := json.Unmarshal([]byte(summary), &feedback); err != nil || len(feedback.Attempts) != 2 {
		t.Fatalf("feedback attempts %+v: %v", feedback, err)
	}
	for _, a := range feedback.Attempts {
		if a.Snapshot == "" || !slices.Equal(a.Keys, []string{"cmd:" + check}) {
			t.Fatal("attempt missing candidate or failure keys", a)
		}
	}
	if strings.Contains(summary, "result attempt-1") {
		t.Fatal("reset retained attempts from earlier streak")
	}
}

func checkRoundHistory(t *testing.T) {
	t.Helper()
	db := taskDB(t)
	rows, err := db.Query("SELECT verdict FROM rounds ORDER BY number")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	signals := [][]string{nil, {"no_diff"}, nil, {"same_failure"}, {"returned_to_tree"}, {"no_diff", "returned_to_tree"}, {"returned_to_tree"}}
	for i, want := range signals {
		var verdict string
		if !rows.Next() {
			t.Fatalf("missing round %d: %v", i+1, rows.Err())
		}
		if err := rows.Scan(&verdict); err != nil {
			t.Fatal(err)
		}
		checkSignals(t, verdict, want, []int{0, 1, 0, 1, 2, 3, 4}[i])
	}
	vs := gateResults(t)
	if vs[2].Checks[0].Tail == vs[3].Checks[0].Tail {
		t.Fatal("expected different output for the same failure keys")
	}
}

func checkSignals(t *testing.T, raw string, signals []string, count int) {
	t.Helper()
	var got struct {
		Signals []string
		Count   int `json:"repeat_count"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil || !slices.Equal(got.Signals, signals) || got.Count != count {
		t.Fatalf("signals/count %+v, want %v/%d: %v", got, signals, count, err)
	}
}

func checkStoppedTask(t *testing.T) {
	t.Helper()
	db := taskDB(t)
	var choices string
	err := db.QueryRow(`select group_concat(choice, ',' order by round) from decisions where actor='harness'
		and kind='intervention' and reason <> ''`).Scan(&choices)
	if err != nil || choices != "feedback,reset,feedback,new_session,split,stop" {
		t.Fatal("harness decisions", choices, err)
	}
	for query, want := range map[string]int{
		"select count(*) from tasks where status='stopped' and end_reason='no_progress'":                       1,
		"select count(*) from sessions where ended_at is null":                                                 0,
		"select count(*) from pieces where status<>'done' or description='after-proposal'":                     0,
		"select count(*) from last_pass_check_times":                                                           0,
		"select count(*) from handoffs where round=7 and json_extract(facts,'$.decisions[#-1].choice')='stop'": 1,
	} {
		var got int
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %d, %v", query, got, err)
		}
	}

}
