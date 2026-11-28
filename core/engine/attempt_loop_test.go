package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type loopGate struct {
	call   atomic.Int32
	result func(int, string, [][]string, gate.Options) (gate.Report, error)
}

func (*loopGate) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
}

func (g *loopGate) Run(_ context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	return g.result(int(g.call.Add(1)), dir, commands, opts)
}

func caseAttemptLoopBoundaries(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"new_findings", "resolved_once", "minor", "gate_gap", "candidate_gap"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkReviewLoopBoundary(t, mode) }))
	}
	for _, mode := range []string{"leaf", "leaf_other_argv", "other_leaf", "other_package", "go_pkg_same", "go_pkg_progress", "junit_same", "junit_progress", "raw", "elapsed_changes", "progress_changes", "bytes", "truncated", "checks", "base_passed"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkGateLoopBoundary(t, mode) }))
	}
	for _, leaf := range []bool{false, true} {
		t.Run(fmt.Sprintf("long_split_output/leaf=%t", leaf), parallelFixtureBubble(func(t *testing.T) { checkLongLoopSplit(t, leaf) }))
	}
	t.Run("conflict_files", checkConflictLoopFiles)
	for _, same := range []bool{false, true} {
		t.Run(fmt.Sprintf("merged_last=%t", same), parallelFixtureBubble(func(t *testing.T) { checkMergedLoopBoundary(t, same) }))
	}
}

func loopReview(reraises int, minor bool) codex.Response {
	findings := []agent.Finding{{Severity: "blocking", File: "t1.txt", Rule: "task", Summary: "Current defect", Reason: "Evidence", Trigger: "Run behavior", Reraises: reraises}}
	prior := []agent.PriorFinding{}
	if reraises > 0 {
		prior = append(prior, agent.PriorFinding{Finding: 1, Reason: "Not resolved"})
	}
	if minor {
		findings[0].Reraises = 0
		findings = append(findings, agent.Finding{Severity: "minor", File: "outside.txt", Rule: "task", Summary: "Outside observation", Reason: "Follow-up", Reraises: reraises})
		if reraises > 0 {
			prior = []agent.PriorFinding{{Finding: 1, Resolved: true, Reason: "Fixed"}, {Finding: 2, Reason: "Follow-up"}}
			findings[1].Reraises = 2
		}
	}
	return response(toolCall("submit_review", agent.Review{Verdict: "changes_requested", Findings: findings, Prior: prior, Summary: "Needs correction"}))
}

func loopSubmit(body string, findings int) codex.Response {
	resp := writeSubmit("t1.txt", body)
	dispositions := []agent.Disposition{}
	for i := 1; i <= findings; i++ {
		dispositions = append(dispositions, agent.Disposition{Finding: i, Action: "rejected", Reason: "Fixture evidence"})
	}
	resp.Items[1] = toolCall("submit", agent.Submit{Summary: body, TestsRun: []string{}, Dispositions: dispositions})
	return resp
}

func checkReviewLoopBoundary(t *testing.T, mode string) {
	tasks := oneTask()
	if mode == "candidate_gap" {
		tasks[0].Checks = [][]string{{"fixture", "pass"}}
	}
	f := newFixture(t, tasks, nil)
	prepareAttemptChoices(t, f)
	if mode == "gate_gap" || mode == "candidate_gap" {
		f.e.deps.Gate = &loopGate{result: func(n int, _ string, cmds [][]string, _ gate.Options) (gate.Report, error) {
			fail := mode == "gate_gap" && n == 1 || mode == "candidate_gap" && n == 3
			cmd := gate.CommandResult{Argv: cmds[0]}
			if fail {
				cmd.ExitCode = 1
				cmd.Stderr = []byte("single gate gap")
			}
			return gate.Report{Passed: !fail, Commands: []gate.CommandResult{cmd}}, nil
		}}
	}
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		count := 0
		if currentRoundHasFindings(req) {
			count = 1
			if mode == "minor" {
				count = 2
			}
		}
		return loopSubmit(fmt.Sprintf("change %d", n), count), nil
	})
	reviews := 0
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		n := reviews
		reviews++
		if mode == "gate_gap" && (n == 1 || n >= 3) {
			return passPacketReview(req), nil
		}
		if n >= 6 || mode == "resolved_once" && n == 2 || f.task("T-1").Attempt == 2 {
			return passPacketReview(req), nil
		}
		reraises := 0
		if n > 0 && mode != "new_findings" && !(mode == "gate_gap" && n == 2) {
			reraises = 1
		}
		resp := loopReview(reraises, mode == "minor")
		if mode == "new_findings" && n > 0 {
			var value agent.Review
			designOK(t, json.Unmarshal([]byte(resp.Items[0].Arguments), &value))
			value.Prior = []agent.PriorFinding{{Finding: 1, Resolved: true, Reason: "Fixed before new defect"}}
			resp = response(toolCall("submit_review", value))
		}
		return resp, nil
	})
	f.done()
	want := 1
	if mode == "candidate_gap" {
		want = 2
	}
	if task := f.task("T-1"); task.Attempt != want || task.Status != graph.Done {
		t.Fatalf("%s: %+v", mode, task)
	}
	expected := map[string]int{"new_findings": 7, "minor": 7, "resolved_once": 3, "candidate_gap": 4, "gate_gap": 4}[mode]
	if reviews != expected {
		t.Fatalf("%s: review calls=%d want=%d", mode, reviews, expected)
	}
	wantRuns := expected
	if mode == "candidate_gap" {
		wantRuns++
	}
	if rows := runsAt(f.runs("T-1"), "review"); len(rows) != wantRuns {
		t.Fatalf("%s: completed review runs=%d want=%d", mode, len(rows), wantRuns)
	}
	if want == 2 {
		assertLoopRun(t, f, "review", "review")
	}
}

func gateLoopCommand(mode string, argv []string, n int) gate.CommandResult {
	cmd := gate.CommandResult{Argv: argv, ExitCode: 1, Stderr: []byte("same error")}
	switch mode {
	case "leaf", "leaf_other_argv", "other_leaf", "other_package":
		name, pkg := "TestA/sub1", "m/pkg"
		if mode == "other_leaf" {
			name = fmt.Sprintf("TestA/sub%d", n)
		}
		if mode == "other_package" {
			pkg = fmt.Sprintf("m/pkg%d", n)
		}
		if mode == "leaf_other_argv" {
			cmd.Argv = append(append([]string(nil), argv...), fmt.Sprintf("./p%d", n))
		}
		cmd.Stdout = []byte(fmt.Sprintf("--- FAIL: TestA (0.01s)\n  --- FAIL: %s (0.0%ds)\nFAIL\t%s\n", name, n, pkg))
	case "go_pkg_same":
		cmd.Stderr = []byte("FAIL\tm/pkg [build failed]\n")
	case "go_pkg_progress":
		cmd.Stderr = []byte(fmt.Sprintf("FAIL\tm/pkg%d [build failed]\n", n))
	case "junit_same":
		xml := fmt.Sprintf(`<testsuite><testcase classname="vitest unhandled errors" file="src/a.test.tsx" name="Unhandled Rejection: port %d"><error/></testcase></testsuite>`, 5000+n)
		cmd.JUnit = &gate.JUnitResult{Root: "web", Data: []byte(xml)}
	case "junit_progress":
		xml := fmt.Sprintf(`<testsuite><testcase classname="src/a.test.tsx" file="src/a.test.tsx" name="case %d"><failure/></testcase></testsuite>`, n)
		cmd.JUnit = &gate.JUnitResult{Root: "web", Data: []byte(xml)}
	case "elapsed_changes":
		cmd.Stderr = []byte(fmt.Sprintf("failed in 0.%ds", n))
	case "progress_changes":
		cmd.Stderr = []byte(fmt.Sprintf("vet: file%d.go:1: error", n))
	case "bytes":
		cmd.Stderr = []byte{'b', 'a', 'd', byte(0x7f + n)}
	case "truncated":
		cmd.StderrTruncated = true
	}
	return cmd
}

func checkGateLoopBoundary(t *testing.T, mode string) {
	tasks := oneTask()
	if mode == "checks" {
		tasks[0].Checks = [][]string{{"fixture", "check"}}
	}
	f := newFixture(t, tasks, nil)
	prepareAttemptChoices(t, f)
	if mode == "base_passed" {
		f.base = f.commit(map[string]string{"pkg/cause.go": "bad\n"})
		f.moveMain(f.base)
	}
	f.e.deps.Gate = &loopGate{result: func(n int, dir string, cmds [][]string, opts gate.Options) (gate.Report, error) {
		if mode == "base_passed" && len(opts.CommandOptions) > 0 && n <= 2 {
			return scriptGate{}.Run(f.ctx, dir, cmds, opts)
		}
		if n > 2 {
			return gate.Report{Passed: true, Commands: []gate.CommandResult{{Argv: cmds[0]}}}, nil
		}
		return gate.Report{Commands: []gate.CommandResult{gateLoopCommand(mode, cmds[0], n)}}, nil
	}}
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if mode == "base_passed" && n < 2 {
			return adjacentSubmit("base_pass"), nil
		}
		return writeSubmit("t1.txt", fmt.Sprintf("version %d", n)), nil
	})
	f.done()
	loops := map[string]bool{
		"leaf": true, "leaf_other_argv": true, "go_pkg_same": true, "junit_same": true,
		"raw": true, "elapsed_changes": true, "checks": true, "base_passed": true,
	}
	want := 1
	if loops[mode] {
		want = 2
	}
	if task := f.task("T-1"); task.Attempt != want {
		t.Fatalf("%s: attempt=%d want=%d", mode, task.Attempt, want)
	}
	if want == 2 {
		assertGateLoopStored(t, f, mode)
	}
}

func assertGateLoopStored(t *testing.T, f *fixture, mode string) {
	t.Helper()
	stage := "gate"
	if mode == "checks" || mode == "base_passed" {
		stage = "review"
	}
	assertLoopRun(t, f, stage, "gate")
	if mode != "base_passed" {
		return
	}
	for _, r := range runsAt(f.runs("T-1"), "review")[:2] {
		var value attemptRunResult
		designOK(t, json.Unmarshal([]byte(r.Result), &value))
		if len(value.FailureItems) != 1 || value.FailureItems[0].Kind != gate.FailureBasePassed {
			t.Fatalf("base pass lost in stored run: %+v", value)
		}
	}
}

func assertLoopRun(t *testing.T, f *fixture, stage, kind string) {
	t.Helper()
	for _, r := range runsAt(f.runs("T-1"), stage) {
		var value attemptRunResult
		designOK(t, json.Unmarshal([]byte(r.Result), &value))
		if value.AttemptEnd != nil && value.AttemptEnd.Loop == kind {
			return
		}
	}
	t.Fatalf("missing %s loop in %s", kind, stage)
}

func caseReviewLoopRestarts(t *testing.T) {
	t.Parallel()
	t.Run("stored_chain", parallelFixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		prepareAttemptChoices(t, f)
		f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
			return loopSubmit(fmt.Sprintf("version %d", n), min(n, 1)), nil
		})
		f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
			if n > 0 {
				requireText(t, requestText(req), "# Prior findings", "Current defect")
			}
			return loopReview(min(n, 1), false), nil
		})
		f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
		a := f.e.newAttempt(f.task("T-1"), nil)
		designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
		for round := 1; round <= 3; round++ {
			cause := f.e.roundStages(f.ctx, a)
			if failure(cause) != graph.ReviewRejected {
				t.Fatal(cause)
			}
			end, err := f.e.detectAttemptLoop(f.ctx, a, cause)
			designOK(t, err)
			if (end != nil) != (round == 3) {
				t.Fatalf("round %d end=%+v", round, end)
			}
			a.roundEnd = end
			designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
			f.e = New(f.deps)
			a, err = f.e.resume(f.ctx, f.task("T-1"))
			designOK(t, err)
			if a == nil {
				t.Fatal("lost resumed attempt")
			}
		}
		if a.entry != "loop" {
			t.Fatalf("exhausted restart entry=%s", a.entry)
		}
		out := f.e.runAttempt(f.ctx, a, false)
		if out.err != nil || f.task("T-1").Attempt != 2 {
			t.Fatalf("retry: %+v %+v", out, f.task("T-1"))
		}
	}))
}

func caseRepeatedHeadMoves(t *testing.T) {
	t.Parallel()
	t.Run("six_new_heads", parallelFixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
			return writeSubmit("base.txt", fmt.Sprintf("candidate %d\n", n)), nil
		})
		f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
			if n < 6 {
				f.moveMain(f.commit(map[string]string{"base.txt": fmt.Sprintf("upstream %d\n", n)}))
			}
			return passReview(), nil
		})
		f.done()
		if task := f.task("T-1"); task.Attempt != 1 || len(runsAt(f.runs("T-1"), "implement")) != 7 {
			t.Fatalf("new heads exhausted attempt: %+v", task)
		}
		for _, r := range f.runs("T-1") {
			if loopEnd(r) {
				t.Fatalf("new head recorded loop: %+v", r)
			}
		}
	}))
}

func checkConflictLoopFiles(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"same", "different", "head_moves"} {
		t.Run(mode, func(t *testing.T) {
			makeRun := func(round int, file, kind string) store.Run {
				data, _ := json.Marshal(map[string]any{"continue": mergedNext{Kind: kind, Markers: []conflictMarker{{File: file}}}})
				failure := graph.ConflictUnresolved
				if kind == "conflict" {
					failure = graph.MergeConflict
				}
				return store.Run{Stage: "capture", Status: "failed", Failure: failure, Round: round, Result: string(data)}
			}
			first := makeRun(1, "a.go", "conflict_unresolved")
			next := makeRun(2, "a.go", "conflict_unresolved")
			if mode == "different" {
				next = makeRun(2, "b.go", "conflict_unresolved")
			}
			if mode == "head_moves" {
				first = makeRun(1, "a.go", "conflict")
				next = makeRun(2, "a.go", "conflict")
			}
			end, err := attemptLoop([]store.Run{first}, next)
			if err != nil || (end != nil) != (mode == "same") {
				t.Fatalf("%s: %+v %v", mode, end, err)
			}
		})
	}
}

func checkMergedLoopBoundary(t *testing.T, same bool) {
	command := goPackageFailure("--- FAIL: TestFirst (0.01s)\nFAIL\texample.org/project/other\t0.1s\n", "")
	f, g := newMergedCheck(t, command, "changed/file.go")
	prepareAttemptChoices(t, f)
	last := goPackageFailure("--- FAIL: TestLast (0.02s)\nFAIL\texample.org/project/other\t0.1s\n", "")
	g.failures[2] = last
	next := command
	if same {
		next = last
	}
	g.failures[3], g.failures[4] = next, next
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		return writeSubmit("changed/file.go", fmt.Sprintf("change %d", n)), nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n < 2 {
			f.moveMain(f.commit(map[string]string{"external.txt": fmt.Sprintf("move %d", n)}))
		}
		return passReview(), nil
	})
	f.done()
	want := 1
	if same {
		want = 2
	}
	if task := f.task("T-1"); task.Attempt != want {
		t.Fatalf("merged last=%t: %+v", same, task)
	}
	merges := runsAt(f.runs("T-1"), "merge")
	if len(merges) < 2 || loopEnd(merges[0]) || (loopEnd(merges[1]) != same) {
		t.Fatalf("merged round/rerun comparison: %+v", merges)
	}
}

func checkLongLoopSplit(t *testing.T, leaf bool) {
	f := flowFixture(t)
	command := gate.CommandResult{Argv: []string{"fixture", "large"}, ExitCode: 1, Stdout: []byte("FIRST-RAW-ONLY\n" + strings.Repeat("diagnostic line\n", 35000) + "LAST-RAW-ONLY\n")}
	rawMarker := "FIRST-RAW-ONLY"
	if leaf {
		rawMarker = "TestReallyLong"
		command.Stdout = []byte("--- FAIL: " + rawMarker + strings.Repeat("x", 525000) + " (0.01s)\nFAIL\tm/pkg\t0.1s\n")
	}
	f.setGate(command.Argv)
	f.e.deps.Gate = adviceDiagnosticGate{command}
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		return writeSubmit("t1.txt", fmt.Sprintf("change %d", n)), nil
	})
	var source int64
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if flowRequestID(req) == 0 {
			return passPacketReview(req), nil
		}
		text := requestText(req)
		if source == 0 {
			if strings.Contains(text, "FIRST-RAW-ONLY") || len(text) > 100000 {
				t.Errorf("split first request copied raw diagnostic (%d bytes)", len(text))
			}
			runs := runsAt(f.runs("T-1"), "gate")
			source = runs[len(runs)-1].ID
			return response(toolCall("read_output", map[string]any{"call_id": fmt.Sprintf("gate-%d-1", source), "limit": 2})), nil
		}
		requireText(t, req.Items[len(req.Items)-1].Output, rawMarker)
		return response(attemptAdviceReply(flowRequestID(req), "split")), nil
	})
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	for range 3 {
		f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
		out := f.e.attempt(f.ctx, f.task("T-1"), nil)
		if out.err != nil {
			t.Fatal(out.err)
		}
	}
	if task := f.task("T-1"); task.Status != graph.Pending || task.Attempt != 3 {
		t.Fatalf("long repeated failures did not split: %+v", task)
	}
	gates := runsAt(f.runs("T-1"), "gate")
	if len(gates) != 6 {
		t.Fatalf("gate count=%d", len(gates))
	}
	for _, r := range []store.Run{gates[1], gates[3], gates[5]} {
		if !loopEnd(r) {
			t.Fatalf("missing durable gate loop: %+v", r)
		}
	}
}

func caseReviewLineageBoundary(t *testing.T) {
	t.Parallel()
	runs := []store.Run{
		{ID: 1, Stage: "review", Status: "failed", Failure: graph.ReviewRejected, Result: `{"verdict":"changes_requested","findings":[{"severity":"blocking","summary":"Original problem"}]}`},
		{ID: 2, Stage: "implement", Status: "succeeded", Result: `{"summary":"First submit","tests_run":[],"dispositions":[{"finding":1,"action":"rejected","reason":"Earlier response"}]}`},
		{ID: 3, Stage: "implement", Status: "interrupted", Failure: graph.Interrupted, Result: `{"summary":"Submitted before interruption","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"Later response","cause":"Corrected original rule"}]}`},
		{ID: 4, Stage: "implement", Status: "interrupted", Failure: graph.Interrupted, Result: `null`},
		{ID: 5, Stage: "capture", Status: "failed", Failure: graph.ConflictUnresolved},
		{ID: 6, Stage: "implement", Status: "succeeded", Result: `{"summary":"Resolve conflict","tests_run":[]}`},
		{ID: 7, Stage: "review", Status: "succeeded", Result: `{"verdict":"pass","findings":[{"severity":"minor","summary":"Follow-up"}]}`},
		{ID: 8, Stage: "review", Status: "interrupted", Failure: graph.Interrupted, Result: `{"verdict":"pass","findings":[]}`},
	}
	for _, tc := range []struct {
		name     string
		before   int64
		wantRun  int64
		finding  string
		response string
	}{
		{name: "latest accepted review", wantRun: 7, finding: "Follow-up"},
		{name: "input to the earlier review", before: 7, wantRun: 1, finding: "Original problem", response: "Later response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := readReviewLineage(runs, tc.before)
			if err != nil || got.runID != tc.wantRun || len(got.findings) != 1 || got.findings[0].Summary != tc.finding {
				t.Fatalf("review lineage = %+v, %v", got, err)
			}
			if tc.response == "" {
				if len(got.dispositions) != 0 {
					t.Fatalf("older response crossed the PASS: %+v", got.dispositions)
				}
			} else if len(got.dispositions) != 1 || got.dispositions[0].Finding != 1 || got.dispositions[0].Reason != tc.response {
				t.Fatalf("wrong response for original finding 1: %+v", got.dispositions)
			}
		})
	}
}

type attemptLoopReasonCase struct {
	name     string
	wantLoop bool
	cmd      func(argv []string, n int) gate.CommandResult
}

func attemptLoopReasonCases() []attemptLoopReasonCase {
	const (
		ansiVolatile = "\x1b[31m2026-11-25T15:02:03Z connect http://127.0.0.1:51234 failed in 1.2s at .theora/tmp/run-10-gate/f\x1b[0m"
		xmlVolatile1 = "2026-11-25T15:02:03Z connect http://127.0.0.1:51234 failed in 1.2s at .theora/tmp/run-10-gate/f"
		volatile2    = "2026-11-25T16:44:59Z connect http://127.0.0.1:59999 failed in 4.5s at .theora/tmp/run-11-gate/g"
	)
	pick := func(n int, first, second string) string {
		if n == 2 {
			return second
		}
		return first
	}
	return []attemptLoopReasonCase{
		{"go_test_progress", false, func(argv []string, n int) gate.CommandResult {
			return gate.CommandResult{Argv: argv, ExitCode: 1, Stdout: []byte(fmt.Sprintf("--- FAIL: TestA (0.01s)\n    a_test.go:10: got %d, want 9\nFAIL\nFAIL\tm/pkg\t0.02s\n", n))}
		}},
		{"go_test_same_normalized", true, func(argv []string, n int) gate.CommandResult {
			return gate.CommandResult{
				Argv:     append(append([]string(nil), argv...), "-run", pick(n, "^TestA$", "^TestA$|^TestB$")),
				ExitCode: 1,
				Stdout:   []byte(fmt.Sprintf("--- FAIL: TestA (0.0%ds)\n    a_test.go:10: %s\nFAIL\nFAIL\tm/pkg\t0.0%ds\n", n, pick(n, ansiVolatile, volatile2), n)),
			}
		}},
		{"go_pkg_progress", false, func(argv []string, n int) gate.CommandResult {
			return gate.CommandResult{Argv: argv, ExitCode: 1, Stderr: []byte(fmt.Sprintf("# m/pkg\na.go:%d:1: undefined: sym%d\nFAIL\tm/pkg [build failed]\n", n, n))}
		}},
		{"go_pkg_same_normalized", true, func(argv []string, n int) gate.CommandResult {
			return gate.CommandResult{
				Argv:     append(append([]string(nil), argv...), fmt.Sprintf("./p%d", n)),
				ExitCode: 1,
				Stderr:   []byte(fmt.Sprintf("# m/pkg\na.go:1:1: %s\nFAIL\tm/pkg [build failed]\n", pick(n, ansiVolatile, volatile2))),
			}
		}},
		{"junit_progress", false, func(argv []string, n int) gate.CommandResult {
			xml := fmt.Sprintf(`<testsuite><testcase classname="src/a.test.tsx" file="src/a.test.tsx" name="renders"><failure message="expected %d to be 9"/></testcase></testsuite>`, n)
			return gate.CommandResult{DefinitionArgv: argv, Argv: argv, ExitCode: 1, JUnit: &gate.JUnitResult{Root: "web", Data: []byte(xml)}}
		}},
		{"junit_same_normalized", true, func(argv []string, n int) gate.CommandResult {
			xml := fmt.Sprintf(`<testsuite><testcase classname="src/a.test.tsx" file="src/a.test.tsx" name="renders"><failure message="err">%s</failure></testcase></testsuite>`, pick(n, xmlVolatile1, volatile2))
			return gate.CommandResult{DefinitionArgv: argv, Argv: argv, ExitCode: 1, JUnit: &gate.JUnitResult{Root: "web", Data: []byte(xml)}}
		}},
	}
}

func checkAttemptLoopReasonCase(t *testing.T, tc attemptLoopReasonCase) {
	f := newFixture(t, oneTask(), nil)
	prepareAttemptChoices(t, f)
	f.e.deps.Gate = &loopGate{result: func(n int, _ string, cmds [][]string, _ gate.Options) (gate.Report, error) {
		if n > 2 {
			return gate.Report{Passed: true, Commands: []gate.CommandResult{{Argv: cmds[0]}}}, nil
		}
		return gate.Report{Commands: []gate.CommandResult{tc.cmd(cmds[0], n)}}, nil
	}}
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		return writeSubmit("t1.txt", fmt.Sprintf("version %d", n)), nil
	})
	f.done()
	wantAttempt := 1
	if tc.wantLoop {
		wantAttempt = 2
	}
	if task := f.task("T-1"); task.Attempt != wantAttempt || task.Status != graph.Done {
		t.Fatalf("%s: task=%+v want attempt=%d done", tc.name, task, wantAttempt)
	}
	if tc.wantLoop {
		assertLoopRun(t, f, "gate", "gate")
		return
	}
	for _, r := range runsAt(f.runs("T-1"), "gate") {
		if loopEnd(r) {
			t.Fatalf("%s: different failure reason triggered loop: %+v", tc.name, r)
		}
	}
}

func checkAttemptLoopTestKind(t *testing.T) {
	t.Parallel()
	makeRun := func(round int, key, testKey, loopKey string) store.Run {
		data, _ := json.Marshal(attemptRunResult{FailureItems: []gate.FailureItem{{
			Kind:    gate.FailureTest,
			Key:     key,
			TestKey: testKey,
			LoopKey: loopKey,
			Argv:    []string{"go", "test", "-run", fmt.Sprintf("^TestA$|^Test%d$", round)},
			Package: "m/pkg",
			Test:    "TestA",
		}}})
		return store.Run{Stage: "gate", Status: "failed", Failure: graph.GateFailed, Round: round, Result: string(data)}
	}
	first := makeRun(1, "k1", "tk1", "lk1")
	if end, err := attemptLoop([]store.Run{first}, makeRun(2, "k2", "tk1", "lk2")); err != nil || end != nil {
		t.Fatalf("different LoopKey triggered loop: end=%+v err=%v", end, err)
	}
	end, err := attemptLoop([]store.Run{first}, makeRun(2, "k2", "tk1", "lk1"))
	if err != nil || end == nil || end.Loop != "gate" {
		t.Fatalf("same LoopKey did not trigger gate loop: end=%+v err=%v", end, err)
	}
	ev, ok := end.Evidence.([]gateRepeatEvidence)
	if !ok || len(ev) != 1 || ev[0].Kind != gate.FailureTest || ev[0].Key != "lk1" {
		t.Fatalf("unexpected evidence: %+v", end.Evidence)
	}
}

func TestAttemptLoopReason(t *testing.T) {
	t.Parallel()
	for _, tc := range attemptLoopReasonCases() {
		t.Run(tc.name, parallelFixtureBubble(func(t *testing.T) { checkAttemptLoopReasonCase(t, tc) }))
	}
	t.Run("failure_test_kind", checkAttemptLoopTestKind)
}
