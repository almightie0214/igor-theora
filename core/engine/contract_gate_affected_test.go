package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

type affectedGate struct {
	f      *fixture
	report gate.Report
	calls  int
}

func (g *affectedGate) Run(ctx context.Context, dir string, args [][]string, opts gate.Options) (gate.Report, error) {
	g.calls++
	t, f := g.f.t, g.f
	if !reflect.DeepEqual(opts.Affected, []string{"select"}) || !reflect.DeepEqual(opts.CommandInput(0).Changes, []gate.FileChange{{Status: "M", Path: "t1.txt"}}) || !reflect.DeepEqual(args, [][]string{{"check", "{affected}"}}) {
		err := fmt.Errorf("gate input args=%v options=%+v", args, opts)
		t.Error(err)
		return gate.Report{}, err
	}
	if opts.Observe == nil {
		err := fmt.Errorf("no progress observer")
		t.Error(err)
		return gate.Report{}, err
	}
	for i, command := range g.report.Commands {
		opts.Observe(gate.Progress{Step: i + 1, Steps: len(g.report.Commands), Argv: command.Argv})
		runs, err := f.db.Runs(ctx, graph.TaskRef{GoalID: f.goalID, ID: "t1"}, nil)
		if err != nil {
			t.Error(err)
			return gate.Report{}, err
		}
		rows := runsAt(runs, "gate")
		if len(rows) != 1 || rows[0].Progress == "" {
			err := fmt.Errorf("gate progress was not published: %+v", rows)
			t.Error(err)
			return gate.Report{}, err
		}
		opts.Observe(gate.Progress{Step: i + 1, Steps: len(g.report.Commands), Argv: command.Argv, Result: &command})
	}
	return g.report, nil
}

func caseAffectedAndProgress(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"selected", "empty", "selection failed"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkAffectedAndProgress(t, mode) }))
	}
}

func affectedReport(mode string) gate.Report {
	report := gate.Report{Passed: mode != "selection failed", Affected: []string{"./task"}, Commands: []gate.CommandResult{{Argv: []string{"select"}, Selector: true, Stdout: []byte("./task\n")}, {Argv: []string{"check", "./task"}}}}
	if mode == "empty" {
		report.Affected = []string{}
		report.Commands[0].Stdout = nil
		report.Commands[1] = gate.CommandResult{Argv: []string{"check", "{affected}"}, Skipped: "no affected packages"}
	}
	if mode == "selection failed" {
		report.Commands = report.Commands[:1]
		report.Commands[0].ExitCode = 1
		report.Commands[0].Stderr = []byte("affected selection failed")
	}
	return report
}

func checkAffectedAndProgress(t *testing.T, mode string) {

	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"theora.gate.json": `{"affected":["select"],"commands":[["check","{affected}"]]}`})
	f.moveMain(f.base)
	g := &affectedGate{f: f, report: affectedReport(mode)}

	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		f.moveMain(f.commit(map[string]string{"external.txt": "head moved\n"}))
		return writeSubmit("t1.txt", "candidate\n"), nil
	})
	f.e.deps.Gate = g
	if g.report.Passed {
		f.done()
	} else {
		f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		a := f.e.newAttempt(f.task("t1"), nil)
		designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
		cause := f.e.roundStages(f.ctx, a)
		designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	}
	if g.calls != 1 {
		t.Fatal("gate did not execute exactly once", g.calls)
	}
	rows := runsAt(f.runs("t1"), "gate")
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	checkGateRecord(t, f, rows[0], g.report)
	// A failed affected selection is a gate failure that follows a passing review.
	if !g.report.Passed && (rows[0].Failure != graph.GateFailed || f.provider.count("t1/reviewer") != 1) {
		t.Fatal("failed selection reached the wrong stage", rows[0])
	}
}

func checkGateRecord(t *testing.T, f *fixture, run store.Run, want gate.Report) {
	var got struct {
		Passed   bool
		Affected []string
		Commands []struct {
			Argv    []string
			Exit    int `json:"exit_code"`
			Skipped string
		}
	}
	if err := json.Unmarshal([]byte(run.Result), &got); err != nil {
		t.Fatal(err)
	}
	if got.Passed != want.Passed || !reflect.DeepEqual(got.Affected, want.Affected) || len(got.Commands) != len(want.Commands) {
		t.Fatalf("stored=%+v want=%+v", got, want)
	}
	for i, command := range got.Commands {
		if !reflect.DeepEqual(command.Argv, want.Commands[i].Argv) || command.Exit != want.Commands[i].ExitCode || command.Skipped != want.Commands[i].Skipped {
			t.Fatal("incorrect command summary", command)
		}
	}
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	var results []gate.CommandResult
	for _, event := range events {
		if event.Kind == "tool_result" {
			var command gate.CommandResult
			if err := json.Unmarshal([]byte(event.Payload), &command); err != nil {
				t.Fatal(err)
			}
			results = append(results, command)
		}
	}
	gotWire, err := json.Marshal(results)
	designOK(t, err)
	wantWire, err := json.Marshal(want.Commands)
	designOK(t, err)
	if string(gotWire) != string(wantWire) {
		t.Fatalf("raw results=%s want=%s", gotWire, wantWire)
	}
	assertGateFailureItems(t, run, want.Commands...)
}

func assertGateFailureItems(t *testing.T, run store.Run, commands ...gate.CommandResult) {
	t.Helper()
	var result struct {
		Items []gate.FailureItem `json:"failure_items"`
	}
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatal(err)
	}
	want := gate.FailureItems(gate.Report{Commands: commands})
	if !reflect.DeepEqual(result.Items, want) {
		t.Fatalf("run %d (%s) failure_items = %+v; want %+v", run.ID, run.Stage, result.Items, want)
	}
}

func TestGateTaskChecks(t *testing.T) {
	isolateGoDefaults(t)
	for _, mode := range []string{"pass", "check_failure", "gate_failure", "absent", "merged"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkTaskChecks(t, mode) }))
	}
	for _, mode := range []string{"same", "argv", "file", "base", "reason", "order"} {
		t.Run("unchanged_"+mode, parallelFixtureBubble(func(t *testing.T) { checkUnchangedChecks(t, mode) }))
	}
	t.Run("packages", checkTaskCheckPackages)
	t.Run("metric_byte_identity", parallelFixtureBubble(checkGateMetricByteIdentity))
	for _, mode := range []string{"valid", "absent", "invalid"} {
		t.Run("timeout_"+mode, parallelFixtureBubble(func(t *testing.T) { checkCandidateTimeout(t, mode) }))
	}
	for _, mode := range []string{"review_pass", "review_fail", "requestless_fix"} {
		t.Run("restart_"+mode, parallelFixtureBubble(func(t *testing.T) { checkTaskChecksRestart(t, mode) }))
	}
	t.Run("earlier_results", checkEarlierCheckResults)
	for _, check := range []string{"A", "B"} {
		t.Run("reused_review_restart_"+check, parallelFixtureBubble(func(t *testing.T) { checkReusedReviewRestart(t, check) }))
	}
}

func checkGateMetricByteIdentity(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	var ids []int64
	for i, suffix := range []string{"\x80", "\x81", "\x80", "\x81"} {
		goal := fmt.Sprintf("bytes-%d", i)
		addExecutionGoal(t, f, goal, []graph.Task{{ID: "t1"}}, nil)
		task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: goal, ID: "t1"})
		if err != nil {
			t.Fatal(err)
		}
		task.Attempt = 1
		a := f.e.newAttempt(task, nil)
		command := gate.CommandResult{Argv: []string{"check", fmt.Sprint(i)}, ExitCode: 1,
			Stdout: []byte("--- FAIL: TestX/" + suffix + " (0.00s)\nFAIL\tm/pkg\n")}
		f.e.deps.Gate = adviceDiagnosticGate{command}
		f.setGate(command.Argv)
		a.base = f.base
		cause := f.e.roundGate(f.ctx, a)
		if failure(cause) != graph.GateFailed {
			t.Fatalf("gate did not fail: %v", cause)
		}
		ids = append(ids, a.runID)
		designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	}
	metrics, err := f.db.RetroMetrics(f.ctx, f.clock.Now(), f.clock.Now().Add(time.Minute), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]bool)
	for key, metric := range metrics.Values {
		if strings.HasPrefix(key, "test_failed_goals@") {
			if metric.Value != 2 {
				t.Fatalf("different raw names combined: %s = %+v", key, metric)
			}
			got[fmt.Sprint(metric.Runs)] = true
		}
	}
	if len(got) != 2 || !got[fmt.Sprint([]int64{ids[0], ids[2]})] || !got[fmt.Sprint([]int64{ids[1], ids[3]})] {
		t.Fatalf("test identity must ignore argv and retain raw names: got %v from runs %v", got, ids)
	}
}

type candidateTimeoutGate struct{ timeouts []time.Duration }

func (g *candidateTimeoutGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	g.timeouts = append(g.timeouts, opts.Timeout)
	return (scriptGate{}).Run(ctx, dir, commands, opts)
}

func checkCandidateTimeout(t *testing.T, mode string) {
	tasks := oneTask()
	tasks[0].Checks = [][]string{gateArgs("pass")}
	f := newFixture(t, tasks, nil)
	definition := `{"timeout":"60m","commands":[["fixture","pass"]]}`
	if mode == "invalid" {
		definition = `{"timeout":"60m","commands":[]}`
	}
	f.base = f.commit(map[string]string{"theora.gate.json": definition})
	f.moveMain(f.base)
	if mode == "absent" {
		removeFixtureGate(t, f)
	}
	g := &candidateTimeoutGate{}
	f.e.deps.Gate = g

	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("t1"), nil)
	designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
	cause := f.e.roundStages(f.ctx, a)
	designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	want := []time.Duration{0}
	if mode == "valid" {
		want = []time.Duration{time.Hour, time.Hour}
	}
	if !reflect.DeepEqual(g.timeouts, want) {
		t.Fatalf("candidate checks and project gate timeouts=%v want=%v", g.timeouts, want)
	}
	reviews := runsAt(f.runs("t1"), "review")
	if len(reviews) != 1 || reviews[0].Status != "succeeded" || f.provider.count("t1/reviewer") != 1 {
		t.Fatalf("definition prevented candidate checks or review: %+v", reviews)
	}
	requireText(t, reviews[0].Result, `"argv":["fixture","pass"]`, `"exit_code":0`)
	if mode == "invalid" {
		gates := runsAt(f.runs("t1"), "gate")
		if failure(cause) != graph.GateFailed || len(gates) != 1 || gates[0].Failure != graph.GateFailed {
			t.Fatalf("invalid definition did not fail after review: %+v %v", gates, cause)
		}
		requireText(t, gates[0].Result, "gate.commands must contain at least one command")
	} else if cause != nil {
		t.Fatal(cause)
	}
}

func checkTaskChecks(t *testing.T, mode string) {

	tasks := oneTask()
	tasks[0].Checks = [][]string{gateArgs("pass"), gateArgs("pass")}
	if mode == "check_failure" {
		tasks[0].Checks[0] = gateArgs("fail")
	}
	f := newFixture(t, tasks, nil)

	if mode == "gate_failure" {
		f.setGate(gateArgs("fail"))
	}
	if mode == "absent" {
		if err := os.Remove(filepath.Join(f.dir, "theora.gate.json")); err != nil {
			t.Fatal(err)
		}
		f.base = f.commit(nil)
		f.moveMain(f.base)
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "Task checks:", `["fixture","pass"]`)
		return writeSubmit("t1.txt", "candidate\n"), nil
	})
	// The reviewer sees the candidate-only results of this candidate; the gate runs afterwards.
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			requireText(t, req.Items[len(req.Items)-1].Output, "gate passed")
			return passReview(), nil
		}
		rows := runsAt(f.runs("t1"), "review")
		// The first review reads candidate results; this implementer cited no executions.
		requireText(t, requestText(req), "Candidate checks:", `["fixture" "pass"]: exit 0`, "# Implementer checks\n\n(없음)\n", fmt.Sprintf(`read_output "gate-%d-1"`, rows[0].ID))
		if mode == "merged" {
			f.moveMain(f.commit(map[string]string{"external.txt": "moved\n"}))
		}
		return response(toolCall("read_output", map[string]any{"call_id": fmt.Sprintf("gate-%d-1", rows[0].ID)})), nil
	})
	failed := mode == "check_failure" || mode == "gate_failure"
	if failed {
		f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		a := f.e.newAttempt(f.task("t1"), nil)
		designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
		cause := f.e.roundStages(f.ctx, a)
		designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	} else {
		f.done()
	}
	if mode == "check_failure" && (f.provider.count("t1/reviewer") != 0 || len(runsAt(f.runs("t1"), "gate")) != 0) {
		t.Fatal("a failed candidate check reached the reviewer or the gate")
	}
	if mode == "gate_failure" && (f.provider.count("t1/reviewer") < 1 || runsAt(f.runs("t1"), "gate")[0].Failure != graph.GateFailed) {
		t.Fatal("the gate did not run after review passed")
	}
	checkTaskCheckRuns(t, f, mode)
}

// The candidate checks run inside the review stage, so a candidate gate never carries them.
func checkTaskCheckRuns(t *testing.T, f *fixture, mode string) {
	reviews := runsAt(f.runs("t1"), "review")
	if len(reviews) != 1 {
		t.Fatalf("review runs=%d want=1", len(reviews))
	}
	// Each review row carries the candidate check result the reviewer read.
	requireText(t, reviews[0].Result, `"checks_key"`, `"commands"`)
	if mode == "check_failure" {
		if reviews[0].Status != "failed" || reviews[0].Failure != graph.GateFailed {
			t.Fatalf("candidate check run did not fail: %+v", reviews[0])
		}
		requireText(t, reviews[0].Result, `"argv":["fixture","fail"]`, `"exit_code":1`)
		command, err := scriptCommand(f.dir, gateArgs("fail"))
		if err != nil {
			t.Fatal(err)
		}
		assertGateFailureItems(t, reviews[0], command)
	} else {
		requireText(t, reviews[0].Result, `"argv":["fixture","pass"]`, `"exit_code":0`)
		assertGateFailureItems(t, reviews[0])
	}
	rows := runsAt(f.runs("t1"), "gate")
	want := map[string][][]string{
		"pass":          {gateArgs("pass")},
		"check_failure": {},
		"gate_failure":  {gateArgs("fail")},
		"absent":        {},
		"merged":        {gateArgs("pass"), gateArgs("pass")},
	}[mode]
	if len(rows) != len(want) {
		t.Fatalf("gate runs=%d want=%d: %+v", len(rows), len(want), rows)
	}
	for i, run := range rows {
		var result struct {
			ChecksKey string `json:"checks_key"`
		}
		if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
			t.Fatal(err)
		}
		if integrationGate(run) {
			if result.ChecksKey != "" {
				t.Fatal("candidate checks leaked into the merged gate", run)
			}
		} else if len(result.ChecksKey) != 64 {
			t.Fatal("missing checks key", run)
		}
		what, err := (scriptGate{}).Run(f.ctx, f.dir, [][]string{want[i]}, gate.Options{})
		if (err == nil) != what.Passed {
			t.Fatal(err)
		}
		checkGateRecord(t, f, run, what)
	}
}

// A fix round with an unchanged candidate still runs the candidate checks again: they live in the review stage, not
// in the gate, so a changed check input reruns them on the same candidate and an unchanged one returns no new gate.
func checkUnchangedChecks(t *testing.T, mode string) {

	tasks := oneTask()
	tasks[0].Checks = [][]string{gateArgs("pass")}
	f := newFixture(t, tasks, nil)
	_, a := seedTaskImplementRun(t, f, "t1")
	if mode == "base" {
		// Capture C above the future base without advancing the remote yet.
		f.resetTree(a.worktree, f.commit(map[string]string{"external.txt": "new base\n"}))
	}
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	a.submit.Adjacent = []agent.Adjacent{{File: "a.go", Rule: "2a", Reason: "cause"}, {File: "b.go", Rule: "2a", Reason: "cause"}}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	a.entry = "capture"
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	previous, previousBase := a.candidate, a.base
	changeTaskCheckInput(f, a, mode)
	if mode == "base" {
		included, err := f.git.IsAncestor(f.ctx, a.base, previous)
		if err != nil || !included || a.base == previousBase || a.base == previous {
			t.Fatalf("base change must preserve candidate ancestry: old=%s new=%s candidate=%s included=%t err=%v", previousBase, a.base, previous, included, err)
		}
	}
	a.round, a.entry, a.fromReview = 2, "capture", true
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if a.candidate != previous {
		t.Fatal("test unexpectedly changed candidate")
	}
	if len(runsAt(f.runs("t1"), "review")) != 2 {
		t.Fatal("candidate checks were not rerun on the same candidate")
	}
}

func TestAdjacentBaseCheck(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"pass", "base_pass", "candidate_fail", "build_exit", "missing_check", "absent", "merged", "add_error", "remove_error", "execution_error", "denied", "upper_new", "upper_existing"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkAdjacentBase(t, mode) }))
	}
	t.Run("reset", checkAdjacentBaseReset)
	t.Run("test_argv_changed", checkAdjacentTestArgv)
	t.Run("stored_denied", checkAdjacentStoredDenied)
	t.Run("prepare_feedback", parallelFixtureBubble(checkAdjacentPrepareFeedback))
}

func checkAdjacentPrepareFeedback(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"pkg/cause.go": "bad\n", "pkg/other.go": "bad\n"})
	f.moveMain(f.base)
	f.e.deps.Git = adjacentGit{Git: f.git, mode: "add_error"}

	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 1 {
			requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "# Gate output", "base worktree creation failed")
		}
		return adjacentSubmit("pass"), nil
	})
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("t1"), nil)
	designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
	cause := f.e.roundStages(f.ctx, a)
	designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	f.e.continueFixRound(a, failure(cause))
	cause = f.e.roundStages(f.ctx, a)
	designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	reviews := runsAt(f.runs("t1"), "review")
	if failure(cause) != graph.GateFailed || len(reviews) != 2 || f.provider.count("t1/implementer") != 2 {
		t.Fatalf("preparation failure did not open its fix round: %+v %v", reviews, cause)
	}
	for _, run := range reviews {
		requireText(t, run.Result, "candidate_checks", "base worktree creation failed")
	}
	if f.provider.count("t1/reviewer") != 0 || len(runsAt(f.runs("t1"), "gate")) != 0 {
		t.Fatal("failed preparation reached a reviewer or project gate")
	}
}

func checkAdjacentStoredDenied(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecheckAdjacentStoredDenied)
}

func bubblecheckAdjacentStoredDenied(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	a := &attemptState{runID: 1, submit: &agent.Submit{Adjacent: []agent.Adjacent{{File: "pkg/cause.go", Rule: "2a", Check: []string{"git", "-C", ".", "push"}}}}}
	var opts gate.Options
	commands, path, err := f.e.gateBaseCommands(f.ctx, a, &opts)
	if err == nil || len(commands) != 0 || path != "" || len(f.calls("BaseCheckCommit")) != 0 {
		t.Fatalf("stored denied command reached gate preparation: %v %q %v", commands, path, err)
	}
}

func checkAdjacentTestArgv(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecheckAdjacentTestArgv) }

func bubblecheckAdjacentTestArgv(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"pkg/cause.go": "bad\n", "pkg/other.go": "bad\n"})
	f.moveMain(f.base)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return adjacentSubmit("upper_new"), nil
	})
	_, a := seedTaskImplementRun(t, f, "t1")
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	a.submit.Adjacent[2].Check = gateArgs("content", "pkg/other.go", "fixed\n")
	a.entry = "capture"
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	a.submit.Adjacent[0], a.submit.Adjacent[2] = a.submit.Adjacent[2], a.submit.Adjacent[0]
	a.submit.Adjacent[0].File = `PKG\nested\..\cause_TEST.js`
	a.round, a.entry, a.fromReview = 2, "capture", true
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if rows := runsAt(f.runs("t1"), "gate"); len(rows) != 2 {
		t.Fatal("each round's gate ran once", rows)
	}
	a.submit.Adjacent[0].Check = gateArgs("fail")
	a.round, a.entry, a.fromReview = 3, "capture", true
	if err := f.e.roundStages(f.ctx, a); failure(err) != graph.GateFailed {
		t.Fatalf("changed test check must rerun and fail the candidate: %v", err)
	}
}

// The candidate checks run the declared regression pairs in the review stage; the gate then runs its own
// definition alone. The fake inspects both, so the pair order and its two trees stay asserted.
type adjacentGate struct {
	f    *fixture
	mode string
}

func (g *adjacentGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	if !slices.ContainsFunc(opts.CommandOptions, func(option gate.CommandOptions) bool { return option.LiteralArgs }) {
		return (scriptGate{}).Run(ctx, dir, commands, opts)
	}
	t := g.f.t
	if len(commands) != 6 || len(opts.CommandOptions) != 6 {
		err := fmt.Errorf("check pair order: %v %+v", commands, opts.CommandOptions)
		t.Error(err)
		return gate.Report{}, err
	}
	if err := checkAdjacentOptions(t, opts); err != nil {
		return gate.Report{}, err
	}
	base := opts.CommandOptions[0].Dir
	for _, path := range []string{"pkg/cause.go", "pkg/other.go"} {
		data, err := os.ReadFile(filepath.Join(base, path))
		if err != nil || string(data) == "fixed\n" {
			err := fmt.Errorf("base %s=%q: %v", path, data, err)
			t.Error(err)
			return gate.Report{}, err
		}
	}
	for _, tree := range []string{base, dir} {
		data, err := os.ReadFile(filepath.Join(tree, adjacentTestFile(g.mode)))
		if err != nil || string(data) != "new regression\n" {
			return gate.Report{}, fmt.Errorf("candidate regression lost in %s: %q %v", tree, data, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "pkg/other.go"))
	if err != nil || string(data) != "fixed\n" {
		err := fmt.Errorf("candidate changed during base check: %q %v", data, err)
		t.Error(err)
		return gate.Report{}, err
	}
	if g.mode == "execution_error" {
		return gate.Report{}, context.Canceled
	}
	return (scriptGate{}).Run(ctx, dir, commands, opts)
}

func checkAdjacentOptions(t *testing.T, opts gate.Options) error {
	for _, option := range opts.CommandOptions {
		if !option.LiteralArgs || !option.TaskEnv {
			err := fmt.Errorf("check argv must be literal and use task environment: %+v", option)
			t.Error(err)
			return err
		}
	}
	if opts.TaskEnv {
		err := fmt.Errorf("task environment leaked to gate commands")
		t.Error(err)
		return err
	}
	return nil
}

func checkAdjacentBase(t *testing.T, mode string) {

	tasks := oneTask()
	tasks[0].Allowed = []string{"pkg/target.go"}
	f := newFixture(t, tasks, nil)
	bad := "bad\n"
	if mode == "build_exit" {
		bad = "# example\ncause.go:1:1: invalid declaration\nFAIL example [build failed]\n"
	}
	files := map[string]string{"pkg/cause.go": bad, "pkg/other.go": "bad\n"}
	if mode == "upper_existing" {
		files[adjacentTestFile(mode)] = "old regression\n"
	}
	f.base = f.commit(files)
	if mode == "absent" {
		if err := os.Remove(filepath.Join(f.dir, "theora.gate.json")); err != nil {
			t.Fatal(err)
		}
		f.base = f.commit(nil)
	}
	f.moveMain(f.base)

	g := &adjacentGate{f: f, mode: mode}
	f.e.deps.Gate = g
	if mode == "add_error" || mode == "remove_error" {
		f.e.deps.Git = adjacentGit{Git: f.git, mode: mode}
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if mode == "denied" && n > 0 {
			var outputs strings.Builder
			for _, item := range req.Items {
				outputs.WriteString(item.Output)
			}
			requireText(t, outputs.String(), "git")
			return adjacentSubmit("pass"), nil
		}
		return adjacentSubmit(mode), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		text := requestText(req)
		if mode == "missing_check" {
			requireText(t, text, "pkg/cause.go [same-dir] — §3.5 밖")
			if strings.Contains(text, "Adjacent base checks:") || strings.Contains(text, "[base]") || strings.Contains(text, "[candidate]") || len(f.calls("BaseCheckCommit")) != 0 {
				t.Fatal("missing check ran a regression pair", text)
			}
		} else if mode != "absent" {
			requireText(t, text, "Adjacent base checks:", "Candidate checks:", "[base]", "[candidate]", "exit 1", "gate expected corrected content")
		}
		if mode == "build_exit" {
			requireText(t, text, "[build failed]")
		}
		if strings.HasPrefix(mode, "upper_") {
			requireText(t, text, "- pkg/cause_TEST.js [test] — rule 2a: regression")
		}
		if mode == "merged" {
			f.moveMain(f.commit(map[string]string{"external.txt": "moved\n"}))
		}
		return passReview(), nil
	})
	failed := mode == "base_pass" || mode == "candidate_fail" || mode == "add_error" || mode == "remove_error" || mode == "execution_error"
	if failed {
		f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		a := f.e.newAttempt(f.task("t1"), nil)
		designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
		cause := f.e.roundStages(f.ctx, a)
		designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	} else {
		f.until(func() bool { status := f.task("t1").Status; return status == graph.Done || status == graph.Blocked })
		if f.task("t1").Status != graph.Done {
			t.Fatalf("valid regression check blocked: %+v", f.runs("t1"))
		}
	}
	checkAdjacentBaseRuns(t, f, mode, failed)
}

func adjacentTestFile(mode string) string {
	if strings.HasPrefix(mode, "upper_") {
		return "pkg/cause_TEST.js"
	}
	return "pkg/cause_test.go"
}

func adjacentSubmit(mode string) codex.Response {
	check := gateArgs("content", "pkg/cause.go", "fixed\n")
	if strings.HasPrefix(mode, "upper_") {
		check = append(check, adjacentTestFile(mode))
	}
	if mode == "base_pass" {
		check = gateArgs("pass")
	}
	if mode == "candidate_fail" {
		check = gateArgs("fail")
	}
	if mode == "missing_check" {
		check = nil
	}
	if mode == "denied" {
		check = []string{"git", "push"}
	}
	body := "fixed\n"
	return response(
		toolCall("write_file", map[string]any{"path": "pkg/cause.go", "content": body}),
		toolCall("write_file", map[string]any{"path": "pkg/other.go", "content": body}),
		toolCall("write_file", map[string]any{"path": adjacentTestFile(mode), "content": "new regression\n"}),
		toolCall("submit", map[string]any{"summary": "Fix adjacent cause", "tests_run": []string{}, "adjacent": []agent.Adjacent{
			{File: "pkg/cause.go", Rule: "2a", Reason: "gate cause", Check: check},
			{File: "pkg/other.go", Rule: "2a", Reason: "same cause", Check: check},
			{File: adjacentTestFile(mode), Rule: "2a", Reason: "regression", Check: check},
		}}))
}

func checkAdjacentBaseRuns(t *testing.T, f *fixture, mode string, failed bool) {
	checks := runsAt(f.runs("t1"), "review")
	rows := runsAt(f.runs("t1"), "gate")
	if mode == "absent" {
		if len(rows) != 0 || len(f.calls("BaseCheckCommit")) == 0 || len(checks) != 1 {
			t.Fatal("candidate checks did not run without a definition", rows)
		}
		return
	}
	if len(checks) != 1 {
		t.Fatal("candidate checks did not run once in the review stage", checks)
	}
	if failed {
		if len(rows) != 0 || checks[0].Failure != graph.GateFailed || f.provider.count("t1/reviewer") != 0 {
			t.Fatalf("bad check reached the gate or review: %+v %+v", rows, checks[0])
		}
		if mode == "base_pass" {
			requireText(t, checks[0].Result, "regression check passes without fix")
		}
		if mode == "add_error" {
			requireText(t, checks[0].Result, "base worktree creation failed")
		}
	} else {
		checkAdjacentPassingRuns(t, f, mode, checks[0], rows)
	}
	checkAdjacentBaseCleanup(t, f, checks[0], mode, failed)
}

// A passing candidate check leaves the gate to its own definition alone, and a moved head still adds its merged-tree gate.
func checkAdjacentPassingRuns(t *testing.T, f *fixture, mode string, check store.Run, rows []store.Run) {
	t.Helper()
	want := 1
	if mode == "merged" {
		want = 2
	}
	if len(rows) != want {
		t.Fatalf("gate runs=%d want=%d", len(rows), want)
	}
	if mode != "missing_check" {
		requireText(t, check.Result, `"label":"[base]"`, `"label":"[candidate]"`, `"expect_failure":true`)
		raw, err := f.db.ToolOutput(f.ctx, ref(f.task("t1")), fmt.Sprintf("gate-%d-1", check.ID))
		if err != nil {
			t.Fatal(err)
		}
		requireText(t, raw, "gate expected corrected content")
	}
	if mode == "merged" && strings.Contains(rows[1].Result, "[base]") {
		t.Fatal("adjacent checks leaked into merge gate")
	}
}

func checkAdjacentBaseCleanup(t *testing.T, f *fixture, run store.Run, mode string, failed bool) {
	path := f.e.runTemp(run.ID, "gate-base")
	if mode == "remove_error" {
		return
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("base worktree remains: %v", err)
	}
	if _, registered, err := f.git.RegisteredBranch(f.ctx, path); err != nil || registered {
		t.Fatal("base worktree registration remains")
	}
	if failed {
		candidate := run.Worktree
		data, err := os.ReadFile(filepath.Join(candidate, "pkg/other.go"))
		if err != nil || string(data) != "fixed\n" {
			t.Fatalf("failed gate changed candidate: %q %v", data, err)
		}
	}
}

type adjacentGit struct {
	Git
	mode string
}

func (g adjacentGit) AddWorktree(ctx context.Context, path, branch, commit string) error {
	if g.mode == "add_error" && strings.HasSuffix(path, "-gate-base") {
		return fmt.Errorf("base worktree creation failed")
	}
	return g.Git.AddWorktree(ctx, path, branch, commit)
}
func (g adjacentGit) RemoveWorktree(ctx context.Context, path, branch string) error {
	if g.mode == "remove_error" && strings.HasSuffix(path, "-gate-base") {
		return fmt.Errorf("base worktree removal failed")
	}
	return g.Git.RemoveWorktree(ctx, path, branch)
}

func checkAdjacentBaseReset(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecheckAdjacentBaseReset)
}

func bubblecheckAdjacentBaseReset(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	base := f.e.runTemp(31, "gate-base")
	other := filepath.Join(f.dir, ".theora", "worktrees", "check")
	for _, path := range []string{base, other} {
		if err := f.git.AddWorktree(f.ctx, path, "", f.base); err != nil {
			t.Fatal(err)
		}
	}
	f.e.resetRunTemp(f.ctx)
	if _, err := os.Stat(base); !os.IsNotExist(err) {
		t.Fatal("leftover base worktree remains", err)
	}
	if _, registered, err := f.git.RegisteredBranch(f.ctx, base); err != nil || registered {
		t.Fatal("leftover base registration remains")
	}
	if _, registered, err := f.git.RegisteredBranch(f.ctx, other); err != nil || !registered {
		t.Fatal("unrelated registration removed", err)
	}
	if len(f.calls("RemoveWorktree")) == 0 {
		t.Fatal("base cleanup bypassed ownership check")
	}
}

func changeTaskCheckInput(f *fixture, a *attemptState, mode string) {
	switch mode {
	case "argv":
		a.task.Checks = append(a.task.Checks, gateArgs("pass"))
	case "file":
		a.submit.Adjacent[0].File = "c.go"
	case "base":
		a.base = f.parents(a.candidate)[0]
		f.moveMain(a.base)
	case "reason":
		a.submit.Adjacent[0].Reason = "clearer cause"
	case "order":
		a.submit.Adjacent[0], a.submit.Adjacent[1] = a.submit.Adjacent[1], a.submit.Adjacent[0]
	}
}
