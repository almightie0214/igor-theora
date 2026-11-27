package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
)

func TestGoalReviewMissed(t *testing.T) {
	t.Parallel()
	t.Run("review-run-boundaries", checkMissedRunBoundaries)
	for _, last := range []string{"t1", "t2", "pass", "ancestry-error"} {
		t.Run(last, parallelFixtureBubble(func(t *testing.T) {

			checkGoalReviewMissed(t, last)
		}))
	}
}

func checkMissedRunBoundaries(t *testing.T) {
	review := store.Run{Attempt: 1, Stage: "review", Status: "succeeded"}
	merge := store.Run{Attempt: 1, Stage: "merge", Status: "succeeded", Result: `{"new":"published"}`}
	for _, tc := range []struct {
		name string
		runs []store.Run
		want int
		bad  bool
	}{
		{name: "matching-commit", runs: []store.Run{review, merge, {Attempt: 2, Stage: "review", Status: "succeeded"}, {Attempt: 2, Stage: "merge", Status: "succeeded", Result: `{"new":"other"}`}}, want: 1},
		{name: "last-matching-merge", runs: []store.Run{review, merge, {Attempt: 2, Stage: "review", Status: "succeeded"}, {Attempt: 2, Stage: "merge", Status: "succeeded", Result: merge.Result}}, want: 3},
		{name: "prepare-boundary", runs: []store.Run{review, {Attempt: 1, Stage: "prepare", Status: "succeeded"}, merge}},
		{name: "attempt-boundary", runs: []store.Run{review, {Attempt: 2, Stage: "gate", Status: "succeeded"}, merge}},
		{name: "independent-review", runs: []store.Run{review, {Attempt: 1, Stage: "review", Status: "succeeded", ParentRun: 1}, merge}, want: 1},
		{name: "no-matching-merge", runs: []store.Run{review, {Attempt: 1, Stage: "merge", Status: "succeeded", Result: `{"new":"other"}`}}},
		{name: "invalid-merge-json", runs: []store.Run{review, {Attempt: 1, Stage: "merge", Status: "succeeded", Result: `{`}}, bad: true},
	} {
		t.Run(tc.name, parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			ids := []int64{0}
			for _, run := range tc.runs {
				run.GoalID, run.TaskID, run.Round, run.StartedAt = "g1", "t1", 1, f.clock.Now()
				started := run
				started.Status, started.Result = "", ""
				id, err := f.db.StartRun(f.ctx, started)
				if err != nil {
					t.Fatal(err)
				}
				if err := f.db.FinishRun(f.ctx, id, run.Status, "", run.Result, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
				ids = append(ids, id)
			}
			task := f.task("t1")
			task.MergedCommit = "published"
			got, err := f.e.goalReviewMissed(f.ctx, []goalReviewMerge{{Task: task, Files: []string{"t1.txt"}}}, []agent.Finding{{Severity: "blocking", File: "t1.txt"}})
			if tc.bad {
				if err == nil {
					t.Fatalf("invalid merge JSON accepted: missed = %+v", got)
				}
				requireText(t, err.Error(), "unexpected end of JSON input")
				return
			}
			want := []goalReviewMiss{{Finding: 1, Task: "t1", ReviewRun: ids[tc.want]}}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("missed = %+v, want %+v: %v", got, want, err)
			}
		}))
	}
}

func checkGoalReviewMissed(t *testing.T, last string) {
	f := newFixture(t, twoReviewTasks(), nil)
	first := "t1"
	if last == "t1" {
		first = "t2"
	}
	other := "t2"
	if first == "t2" {
		other = "t1"
	}
	base := f.base
	early := f.commit(map[string]string{"shared.txt": "early\n", first + ".txt": "early\n"})
	// An unrelated main change must not be attributed to either Task.
	outside := f.commit(map[string]string{"outside.txt": "unrelated\n"})
	late := f.commit(map[string]string{"shared.txt": "late\n", other + ".txt": "late\n"})
	f.moveMain(late)
	// Store later publication first, so run IDs and start order disagree with Git ancestry.
	lateReview := seedMissedTask(f, other, outside, late)
	earlyReview := seedMissedTask(f, first, base, early)
	ids := map[string]int64{first: earlyReview, other: lateReview}
	findings := []agent.Finding{
		{Severity: "minor", File: "follow-up.txt", Summary: "Minor", Reason: "Advice"},
		{Severity: "blocking", File: "shared.txt", Summary: "Shared", Reason: "Defect", Trigger: "Run the shared behavior", Rule: "DESIGN §14"},
		{Severity: "blocking", File: "t1.txt", Summary: "First", Reason: "Defect", Trigger: "Run the first behavior", Rule: "DESIGN §14"},
		{Severity: "blocking", File: "t2.txt", Summary: "Second", Reason: "Defect", Trigger: "Run the second behavior", Rule: "DESIGN §14"},
		{Severity: "blocking", File: "outside.txt", Summary: "Outside", Reason: "Defect", Trigger: "Run the outside behavior", Rule: "DESIGN §14"},
	}
	verdict := "changes_requested"
	want := []goalReviewMiss{{Finding: 2, Task: other, ReviewRun: ids[other]}, {Finding: 3, Task: "t1", ReviewRun: ids["t1"]}, {Finding: 4, Task: "t2", ReviewRun: ids["t2"]}}
	if last == "pass" {
		verdict, findings, want = "pass", findings[:1], []goalReviewMiss{}
	}
	review := agent.Review{Verdict: verdict, Findings: findings, Summary: "Goal verdict", Prior: []agent.PriorFinding{}}
	git := &missedQueryGit{Git: f.git}
	if last == "ancestry-error" {
		clearSelection(t, f)
		selectExecution(t, f, "project", "start", "")
		f.e.deps.Git = git
	}
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requireText(t, requestText(req), "# Goal review", first+" "+base+".."+early, other+" "+outside+".."+late)
		if last == "ancestry-error" && n == 0 {
			git.mu.Lock()
			git.fail = true
			git.mu.Unlock()
		}
		checkMissedReviewDuplicate(f)
		return response(toolCall("submit_review", review)), nil
	})
	f.until(func() bool { return f.e.goalReview != nil })
	f.waitJobs()
	wantRuns := 1
	if last == "ancestry-error" {
		checkMissedQueryFailure(f)
		wantRuns = 2
	}
	checkMissedReviewDuplicate(f)
	runs := f.runs("goal-review")
	if len(runs) != wantRuns {
		t.Fatalf("wrong Goal review run count: %+v", runs)
	}
	run := runs[len(runs)-1]
	if run.Status != "succeeded" {
		t.Fatalf("Goal review failed: %+v; %s", runs, f.log.String())
	}
	var value struct {
		goalReviewResult
		Missed json.RawMessage `json:"missed"`
	}
	if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
		t.Fatal(err)
	}
	var missed []goalReviewMiss
	if err := json.Unmarshal(value.Missed, &missed); err != nil || !reflect.DeepEqual(missed, want) {
		t.Fatalf("missed = %s, want %+v: %v", value.Missed, want, err)
	}
	if value.Verdict != verdict || !reflect.DeepEqual(value.Findings, findings) || value.Summary != review.Summary {
		t.Fatalf("review changed: %+v", value.goalReviewResult)
	}
	if (value.Needs == "fix") != (verdict == "changes_requested") {
		t.Fatalf("fix flow changed: %+v", value.goalReviewResult)
	}
}

type missedQueryGit struct {
	Git
	mu   sync.Mutex
	fail bool
}

func (g *missedQueryGit) IsAncestor(ctx context.Context, from, to string) (bool, error) {
	g.mu.Lock()
	fail := g.fail
	g.fail = false
	g.mu.Unlock()
	if fail {
		return false, fmt.Errorf("missed ancestry query failed")
	}
	return g.Git.IsAncestor(ctx, from, to)
}

func checkMissedReviewDuplicate(f *fixture) {
	id, _, err := f.db.StartGoalReviewRun(f.ctx, "g1", "goal-review", store.DesignHash(""), f.clock.Now())
	if err != nil || id != 0 {
		f.t.Errorf("duplicate Goal review admitted: id=%d err=%v", id, err)
	}
}

func checkMissedQueryFailure(f *fixture) {
	runs := f.runs("goal-review")
	if len(runs) != 1 || runs[0].Status != "failed" || runs[0].Failure != graph.InternalError {
		f.t.Fatalf("metadata failure left run open: %+v", runs)
	}
	run := runs[0]
	requireText(f.t, run.Result, `"error"`, "missed ancestry query failed")
	if strings.Contains(run.Result, `"verdict"`) || runUsage(f.t, f, run.ID).Input == 0 {
		f.t.Fatalf("metadata failure published verdict or lost usage: %+v", run)
	}
	path := filepath.Join(f.dir, ".theora", "worktrees", "release")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		f.t.Fatalf("failed review snapshot still exists: %v", err)
	}
	if task := f.task("goal-review"); task.Attempt != 0 || task.Status != graph.ReadyStatus {
		f.t.Fatalf("metadata failure admitted a fix: %+v", task)
	}
	f.until(func() bool { return f.e.goalReview != nil && f.e.goalReview.runID != run.ID })
	f.waitJobs()
	if runs := f.runs("goal-review"); len(runs) != 2 || runs[1].Status != "succeeded" || runs[0].Result != run.Result {
		f.t.Fatalf("review did not run again: %+v", runs)
	}
}

func seedMissedTask(f *fixture, task, from, to string) int64 {
	f.transition(task, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition(task, graph.Event{Kind: graph.AttemptStarted})
	writeMissedRun(f, task, 1, "review", "succeeded", "", `{"verdict":"pass"}`)
	// Publication attribution needs stored attempt history, not a live failure decision.
	scopeSQL(f.t, f, "UPDATE tasks SET attempt=2 WHERE goal_id='g1' AND id=?", task)
	writeMissedRun(f, task, 2, "prepare", "succeeded", "", `{}`)
	writeMissedRun(f, task, 2, "review", "failed", graph.ReviewRejected, `{"verdict":"changes_requested"}`)
	var passed int64
	if task == "t1" {
		writeMissedRun(f, task, 2, "review", "succeeded", "", `{"verdict":"pass"}`)
		passed = writeMissedRun(f, task, 2, "review", "succeeded", "", `{"verdict":"pass"}`)
	}
	writeMissedRun(f, task, 2, "merge", "succeeded", "", `{"expected_old":"`+from+`","new":"`+to+`"}`)
	f.transition(task, graph.Event{Kind: graph.AttemptMerged, Commit: to})
	// A later run on another attempt cannot have approved this publication.
	writeMissedRun(f, task, 3, "review", "succeeded", "", `{"verdict":"pass"}`)
	return passed
}

func writeMissedRun(f *fixture, task string, attempt int, stage, status string, kind graph.Failure, result string) int64 {
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: task, Attempt: attempt, Round: 1, Stage: stage, StartedAt: f.clock.Now()})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, status, kind, result, f.clock.Now()); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func twoReviewTasks() []graph.Task {
	return []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}
}

func caseGoalReviewPassCompletesTask(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseGoalReviewPassCompletesTask)
}

func bubblecaseGoalReviewPassCompletesTask(t *testing.T) {

	f := newFixture(t, twoReviewTasks(), nil)
	h := &testHosting{f: f}
	f.e.deps.Hosting = h
	f.until(func() bool { runs := f.runs("goal-review"); return len(runs) > 0 && runs[0].Status != "running" })
	if runs := f.runs("goal-review"); runs[0].Status != "succeeded" {
		t.Fatalf("first review failed: %+v logs=%s", runs[0], f.log.String())
	}
	f.done()
	waitIssueCopy(f)
	task := f.task("goal-review")
	runs := f.runs(task.ID)
	if task.Status != graph.Done || task.Attempt != 0 || len(runs) != 1 || runs[0].Stage != "goal_review" || runs[0].Status != "succeeded" || task.MergedCommit != f.remoteHead() {
		t.Fatalf("pass: %+v %+v", task, runs)
	}
	path, _ := f.e.taskTree(task, 1)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("attempt tree exists: %v", err)
	}
	calls, body := h.snapshot()
	requireText(t, calls, "comment")
	requireText(t, body, "Task merged: g1/goal-review")
	goal, err := f.e.goalDefinition(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(goal.JSON), &data); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"id": data["id"], "goal": map[string]any{"design": "changed after review"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.UpdateGoal(f.ctx, raw, "human"); err == nil || !strings.Contains(err.Error(), "goal_completed") {
		t.Fatal(err)
	}
}

func (*goalFixGate) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
}

func (g *goalFixGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	if strings.Contains(dir, "goal-review") {
		g.mu.Lock()
		g.calls++
		fail := g.calls <= g.failures
		g.mu.Unlock()
		if fail {
			return gate.Report{Commands: []gate.CommandResult{{Argv: commands[0], ExitCode: 1, Stderr: []byte("goal fix gate failed")}}}, nil
		}
	}
	return scriptGate{}.Run(ctx, dir, commands, opts)
}

func caseGoalReviewFindingsFixedInRounds(t *testing.T) {
	t.Parallel()
	for _, allowed := range []bool{true, false} {
		t.Run(fmt.Sprintf("minor-scope/allowed=%t", allowed), parallelFixtureBubble(func(t *testing.T) {
			checkGoalReviewMinorScope(t, allowed)
		}))
	}
	for _, retry := range []bool{false, true} {
		t.Run(fmt.Sprint(retry), fixtureBubble(func(t *testing.T) {
			f := newFixture(t, twoReviewTasks(), nil)
			g := &goalFixGate{failures: 1}
			f.deps.Gate = g

			if retry {
				g.failures = 2
			}
			f.e = New(f.deps)
			if retry {
				continueAttemptChoices(t, f)
			}
			setGoalFindings(f)
			f.provider.set("goal-review/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				text := requestText(req)

				first := currentRoundHasFindings(req)
				if n == 0 {
					requireText(t, text, "# Findings", "Check behavior")
				}
				if n == 0 {

					return writeSubmit("t1.txt", "fixed first\n"), nil
				}
				if n == 1 {
					requireText(t, text, "dispositions")
				}
				return goalFixedSubmit(fmt.Sprintf("fixed %d\n", n), first), nil
			})
			f.done()
			task := f.task("goal-review")
			if task.Attempt < 1 || (retry && task.Attempt != 2) {
				t.Fatal(task)
			}
			runs := f.runs(task.ID)
			if len(runsAt(runs, "goal_review")) != 1 || len(runsAt(runs, "gate")) < 2 || len(runsAt(runs, "review")) < 1 || len(runsAt(runs, "merge")) != 1 {
				t.Fatal(runs)
			}
			if f.remoteHead() != task.MergedCommit {
				t.Fatal("fix not in remote main")
			}
		}))
	}
}

func checkGoalReviewMinorScope(t *testing.T, allowed bool) {
	tasks := twoReviewTasks()
	file := "t1.txt"
	if allowed {
		tasks[0].Allowed = []string{"t1.txt", "allowed-only.txt"}
		tasks[1].Allowed = []string{"t2.txt"}
		file = "allowed-only.txt"
	}
	f := newFixture(t, tasks, nil)
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if !strings.Contains(req.Items[0].Text, "# Goal review\n") {
			return passPacketReview(req), nil
		}
		packet := req.Items[0].Text
		if allowed {
			want, _ := json.Marshal(f.task("goal-review").Allowed)
			requireText(t, packet, "Allowed paths: "+string(want))
		} else {
			if strings.Contains(packet, "# Files now") {
				t.Error("Goal review packet must not embed # Files now file list")
			}
			indexPath := filepath.Join(f.dir, ".theora", "goal-review", "g1", "index.md")
			requireText(t, packet, indexPath)
			data, err := os.ReadFile(indexPath)
			if err != nil {
				t.Errorf("read Goal review index file: %v", err)
			} else {
				requireText(t, string(data), "# Changed files\n", file)
			}
			if strings.Contains(packet, "Allowed paths:") {
				t.Error("empty Goal allowed must not produce an Allowed paths line")
			}
		}
		finding := agent.Finding{Severity: "minor", File: file, Summary: "Scope defect", Reason: "Broken interaction", Trigger: "Run the Goal interaction", Rule: "DESIGN §14"}
		verdict := "pass"
		if n > 0 {
			requireText(t, producerOutput(req, "submit_review"), "submit_review rejected", "review scope", "blocking", file)
			finding.Severity, verdict = "blocking", "changes_requested"
		}
		return response(toolCall("submit_review", agent.Review{Verdict: verdict, Findings: []agent.Finding{finding}, Summary: "Goal scope verdict", Prior: []agent.PriorFinding{}})), nil
	})
	f.provider.set("goal-review/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			requireText(t, requestText(req), "# Findings", file, "Scope defect")
			runs := runsAt(f.runs("goal-review"), "implement")
			if len(runs) != 1 || runs[0].Round != 1 || runs[0].Attempt != 1 || !currentRoundHasFindings(req) {
				t.Error("Goal blocking did not enter round 1 findings", runs)
			}
		}
		return goalFixedSubmit("fixed Goal scope defect\n", currentRoundHasFindings(req)), nil
	})
	f.done()
	runs := f.runs("goal-review")
	reviews := runsAt(runs, "goal_review")
	var review goalReviewResult
	if len(reviews) != 1 || json.Unmarshal([]byte(reviews[0].Result), &review) != nil || review.Verdict != "changes_requested" || len(review.Findings) != 1 || review.Findings[0].Severity != "blocking" || review.Findings[0].File != file {
		t.Fatal("Goal scope rejection did not persist blocking", reviews, review)
	}
	if len(runsAt(runs, "implement")) != 1 || f.task("goal-review").Attempt != 1 || len(runsAt(runs, "merge")) != 1 {
		t.Fatal("Goal minor bypassed a fix round", runs)
	}
}

type goalFixGate struct {
	mu       sync.Mutex
	calls    int
	failures int
}

// The Goal review findings reach the round 1 packet. A later round after a gate failure carries that review's own
// findings, which are empty when it passed; the reviewer answers whatever prior list its packet has.
func setGoalFindings(f *fixture) {
	first := false
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			return response(attemptAdviceReply(id, "continue")), nil
		}
		if strings.Contains(req.Items[0].Text, "# Goal review\n") {
			return rejectReview(), nil
		}
		if !first {
			first = true
			requireText(f.t, req.Items[0].Text, "# Prior findings", "Check behavior")
		}
		return passPacketReview(req), nil
	})
}

func goalFileFindings(files ...string) codex.Response {
	findings := make([]agent.Finding, 0, len(files))
	for _, file := range files {
		findings = append(findings, agent.Finding{Severity: "blocking", File: file, Summary: "Check behavior", Reason: "Needs evidence", Trigger: "Run the requested behavior without evidence", Rule: "DESIGN §14 requires evidence"})
	}
	return response(toolCall("submit_review", agent.Review{Verdict: "changes_requested", Findings: findings, Summary: "Requires correction", Prior: []agent.PriorFinding{}}))
}

func currentRoundHasFindings(req codex.Request) bool {
	for i := len(req.Items) - 1; i >= 0; i-- {
		item := req.Items[i]
		if item.Kind == "message" && item.Role == "user" {
			if strings.HasPrefix(item.Text, "직전 요청이 끊겼다(") || strings.HasPrefix(item.Text, "# Files differing from HEAD\n") {
				continue
			}
			return strings.Contains("\n"+item.Text, "\n# Findings\n")
		}
	}
	return false
}

func goalFixedSubmit(body string, roundOne bool, extra ...int) codex.Response {
	dispositions := []agent.Disposition{}
	if roundOne {
		for _, index := range append([]int{1}, extra...) {
			dispositions = append(dispositions, agent.Disposition{Finding: index, Action: "fixed", Reason: "Corrected Goal interaction", Cause: "Task interaction assumption was wrong at shared source; corrected there with no other instances"})
		}
	}
	return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": body}), toolCall("submit", map[string]any{"summary": "Correct Goal interaction", "tests_run": []string{}, "dispositions": dispositions}))
}

func caseGoalReviewUnchangedFix(t *testing.T) {
	t.Parallel()
	synctest.Test(t, checkGoalReviewUnchangedFix)
}

func checkGoalReviewUnchangedFix(t *testing.T) {
	f := newFixture(t, twoReviewTasks(), nil)
	var base, candidate string
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(req.Items[0].Text, "# Goal review\n") {
			return rejectReview(), nil
		}
		requireText(t, req.Items[0].Text, "이 fix Task는 변경 없이 제출됐다.", "Diff: "+base+".."+candidate)
		return passPacketReview(req), nil
	})
	f.until(func() bool { return f.e.goalReview != nil })
	f.waitJobs()
	g := &goalFixGate{failures: 1}
	f.e.deps.Gate = g
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("goal-review"), nil)
	designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
	candidate = syncUnchangedWorktree(t, f, a)
	base = a.base
	f.provider.set("goal-review/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		dispositions := []agent.Disposition{}
		if n == 0 {
			requireText(t, requestText(req), "# Findings", "Check behavior")
			dispositions = append(dispositions, agent.Disposition{Finding: 1, Action: "rejected", Reason: "Existing behavior already satisfies the requirement"})
		} else {
			requireText(t, requestText(req), "# Round 2")
		}
		return response(toolCall("submit", agent.Submit{Summary: "No correction needed", TestsRun: []string{}, Dispositions: dispositions})), nil
	})
	out := f.e.runAttempt(f.ctx, a, false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged || out.event.Commit != candidate {
		t.Fatalf("unchanged Goal fix did not finish: %+v; %s", out, f.log.String())
	}
	runs := f.runs("goal-review")
	captures, gates := runsAt(runs, "capture"), runsAt(runs, "gate")
	if len(captures) != 2 || len(gates) != 2 || gates[0].Failure != graph.GateFailed || gates[1].Status != "succeeded" || len(runsAt(runs, "review")) != 2 {
		t.Fatalf("unchanged gate retry changed: %+v", runs)
	}
	for i, run := range captures {
		requireCapturedCandidate(t, run, i+1, candidate)
	}
	if len(runsAt(runs, "implement")) != 2 || f.task("goal-review").Attempt != 1 {
		t.Fatal("gate retry consumed an attempt", runs)
	}
	// A failed content read must not turn into an unchanged notice or silently continue review preparation.
	cause := errors.New("Goal fix content comparison failed")
	f.e.deps.Git = contentErrorGit{Git: f.git, err: cause}
	if err := f.e.goalFixReview(f.ctx, a); err != cause || a.packet.UnchangedFix {
		t.Fatalf("content error was not propagated unchanged: %v, notice=%t", err, a.packet.UnchangedFix)
	}
}

func caseGoalDefinitionRelated(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseGoalDefinitionRelated)
}

func bubblecaseGoalDefinitionRelated(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	for _, id := range []string{"related-b", "related-a"} {
		if err := f.db.AddGoal(f.ctx, graph.Goal{ID: id, Title: "Related", Spec: "Context"}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g1","goal":{"related_goals":["related-b","related-a"]}}`), "human"); err != nil {
		t.Fatal(err)
	}

	goal, err := f.e.goalDefinition(f.ctx, "g1")
	designOK(t, err)
	var data map[string]any
	designOK(t, json.Unmarshal([]byte(goal.JSON), &data))
	if got := data["related_goals"]; !reflect.DeepEqual(got, []any{"related-b", "related-a"}) {
		t.Fatal("registered Goal lost related context or order", got)
	}
}
