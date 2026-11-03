package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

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
	if !reflect.DeepEqual(opts.Affected, []string{"select"}) || !reflect.DeepEqual(opts.ChangedFiles, []string{"t1.txt"}) || !reflect.DeepEqual(args, [][]string{{"check", "{affected}"}}) {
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
	report := gate.Report{Passed: mode != "selection failed", Affected: []string{"./task"}, Commands: []gate.CommandResult{{Argv: []string{"select"}, Stdout: []byte("./task\n")}, {Argv: []string{"check", "./task"}}}}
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
	f.e.deps.Limits.MaxFixRounds = 1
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
		cause := f.e.runAttemptStages(f.ctx, a, true)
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
	if !g.report.Passed && (rows[0].Failure != graph.GateFailed || f.provider.count("t1/reviewer") != 0) {
		t.Fatal("failed selection reached review", rows[0])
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
	if !reflect.DeepEqual(results, want.Commands) {
		t.Fatalf("raw results=%+v want=%+v", results, want.Commands)
	}
}

func TestGateTaskChecks(t *testing.T) {
	isolateGoDefaults(t)
	t.Run("inherited_go_flags", checkInheritedGoFlags)
	t.Run("saved_go_flags", checkSavedGoFlags)
	t.Run("module_mappings", caseGoModuleChecks)
	for _, mode := range []string{"pass", "check_failure", "gate_failure", "absent", "merged"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkTaskChecks(t, mode) }))
	}
	for _, mode := range []string{"same", "argv", "file", "base", "reason", "order"} {
		t.Run("unchanged_"+mode, parallelFixtureBubble(func(t *testing.T) { checkUnchangedChecks(t, mode) }))
	}
	t.Run("packages", checkTaskCheckPackages)
	t.Run("combined", caseCombinedTaskChecks)
	for _, mode := range []string{"review_pass", "review_fail", "requestless_fix"} {
		t.Run("restart_"+mode, parallelFixtureBubble(func(t *testing.T) { checkTaskChecksRestart(t, mode) }))
	}
	t.Run("earlier_results", checkEarlierCheckResults)
	for _, check := range []string{"A", "B"} {
		t.Run("reused_review_restart_"+check, parallelFixtureBubble(func(t *testing.T) { checkReusedReviewRestart(t, check) }))
	}
}

func checkTaskChecks(t *testing.T, mode string) {

	tasks := oneTask()
	tasks[0].Checks = [][]string{gateArgs("pass"), gateArgs("pass")}
	if mode == "check_failure" {
		tasks[0].Checks[0] = gateArgs("fail")
	}
	f := newFixture(t, tasks, nil)
	f.e.deps.Limits.MaxFixRounds = 1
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
		if mode == "absent" {
			requireText(t, requestText(req), "(gate 없음: 실행하지 않음)")
		}
		return writeSubmit("t1.txt", "candidate\n"), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 1 {
			requireText(t, req.Items[len(req.Items)-1].Output, "gate passed", "showing 1-2")
			return passReview(), nil
		}
		requireText(t, requestText(req), "Task checks:")
		if mode == "absent" {
			requireText(t, requestText(req), "(gate 없음: 실행하지 않음)")
			return passReview(), nil
		}
		rows := runsAt(f.runs("t1"), "gate")
		requireText(t, requestText(req), fmt.Sprintf(`read_output "gate-%d-3"`, rows[0].ID))
		if mode == "merged" {
			f.moveMain(f.commit(map[string]string{"external.txt": "moved\n"}))
		}
		return response(toolCall("read_output", map[string]any{"call_id": fmt.Sprintf("gate-%d-2", rows[0].ID)})), nil
	})
	failed := mode == "check_failure" || mode == "gate_failure"
	if failed {
		f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		a := f.e.newAttempt(f.task("t1"), nil)
		cause := f.e.runAttemptStages(f.ctx, a, true)
		designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	} else {
		f.done()
	}
	if failed && (runsAt(f.runs("t1"), "gate")[0].Failure != graph.GateFailed || f.provider.count("t1/reviewer") != 0) {
		t.Fatal("failed task check reached reviewer")
	}
	checkTaskCheckRuns(t, f, mode)
}

func checkTaskCheckRuns(t *testing.T, f *fixture, mode string) {
	rows := runsAt(f.runs("t1"), "gate")
	if mode == "absent" {
		if len(rows) != 0 {
			t.Fatal("checks ran without a gate", rows)
		}
		return
	}
	commands := append([][]string{gateArgs("pass")}, f.task("t1").Checks...)
	if mode == "gate_failure" {
		commands = [][]string{gateArgs("fail")}
	}
	wantRuns := 1
	if mode == "merged" {
		wantRuns = 2
	}
	if len(rows) != wantRuns {
		t.Fatal("gate runs", rows)
	}
	for i, run := range rows {
		var result struct {
			ChecksKey string `json:"checks_key"`
		}
		if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			commands = [][]string{gateArgs("pass")}
			if result.ChecksKey != "" || !integrationGate(run) {
				t.Fatal("task checks leaked into merged gate", run)
			}
		} else if len(result.ChecksKey) != 64 {
			t.Fatal("missing checks key", run)
		}
		want, err := (scriptGate{}).Run(f.ctx, f.dir, commands, gate.Options{})
		if err != nil {
			t.Fatal(err)
		}
		checkGateRecord(t, f, run, want)
	}
}

func checkUnchangedChecks(t *testing.T, mode string) {

	tasks := oneTask()
	tasks[0].Checks = [][]string{gateArgs("pass")}
	f := newFixture(t, tasks, nil)
	_, a := seedTaskImplementRun(t, f, "t1")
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
	previous := a.candidate
	changeTaskCheckInput(f, a, mode)
	a.round, a.entry, a.fromReview = 2, "capture", true
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	want := 1
	if mode == "argv" || mode == "file" || mode == "base" {
		want = 2
	}
	rows := runsAt(f.runs("t1"), "gate")
	if len(rows) != want {
		t.Fatalf("gate runs=%d want=%d: %+v", len(rows), want, rows)
	}
	if a.candidate != previous {
		t.Fatal("test unexpectedly changed candidate")
	}
	if want == 2 && rows[0].CandidateCommit != rows[1].CandidateCommit {
		t.Fatal("checks were not rerun on the same candidate")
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
	if rows := runsAt(f.runs("t1"), "gate"); len(rows) != 1 {
		t.Fatal("unchanged sorted inputs reran gate", rows)
	}
	a.submit.Adjacent[0].Check = gateArgs("fail")
	a.round, a.entry, a.fromReview = 3, "capture", true
	if err := f.e.roundStages(f.ctx, a); failure(err) != graph.GateFailed {
		t.Fatalf("changed test check must rerun gate and fail candidate: %v; gate runs=%d", err, len(runsAt(f.runs("t1"), "gate")))
	}
}

type adjacentGate struct {
	f    *fixture
	mode string
}

func (g *adjacentGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	if len(opts.CommandOptions) == 0 {
		return (scriptGate{}).Run(ctx, dir, commands, opts)
	}
	t := g.f.t
	if len(commands) != 7 || len(opts.CommandOptions) != 6 {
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
	f.e.deps.Limits.MaxFixRounds = 1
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
			requireText(t, text, "Adjacent base checks:", "[base]", "[candidate]", "exit 1", "gate expected corrected content")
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
		cause := f.e.runAttemptStages(f.ctx, a, true)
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
	rows := runsAt(f.runs("t1"), "gate")
	if mode == "absent" {
		if len(rows) != 0 || len(f.calls("BaseCheckCommit")) != 0 {
			t.Fatal("base checks ran without gate")
		}
		return
	}
	wantRuns := 1
	if mode == "merged" {
		wantRuns = 2
	}
	if len(rows) != wantRuns {
		t.Fatal("gate runs", rows)
	}
	if failed {
		if rows[0].Failure != graph.GateFailed || f.provider.count("t1/reviewer") != 0 {
			t.Fatal("bad check reached review", rows[0])
		}
		if mode == "base_pass" {
			requireText(t, rows[0].Result, "regression check passes without fix")
		}
	} else if mode != "missing_check" {
		requireText(t, rows[0].Result, `"label":"[base]"`, `"label":"[candidate]"`, `"expect_failure":true`)
		raw, err := f.db.ToolOutput(f.ctx, ref(f.task("t1")), fmt.Sprintf("gate-%d-1", rows[0].ID))
		if err != nil {
			t.Fatal(err)
		}
		requireText(t, raw, "gate expected corrected content")
	}
	if mode == "merged" && strings.Contains(rows[1].Result, "[base]") {
		t.Fatal("adjacent checks leaked into merge gate")
	}
	checkAdjacentBaseCleanup(t, f, rows[0], mode, failed)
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
		a.base = f.commit(map[string]string{"external.txt": "new base\n"})
		f.moveMain(a.base)
	case "reason":
		a.submit.Adjacent[0].Reason = "clearer cause"
	case "order":
		a.submit.Adjacent[0], a.submit.Adjacent[1] = a.submit.Adjacent[1], a.submit.Adjacent[0]
	}
}
