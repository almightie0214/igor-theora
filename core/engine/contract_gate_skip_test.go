package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

type reusePlanCase struct {
	name  string
	prior priorGate
	index int
	want  commandReuse
}

func runReusePlanCases(t *testing.T, lookup candidateLookup, cases []reusePlanCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := planCommandReuse(tc.prior, tc.index, lookup)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("planCommandReuse = %+v; want %+v", got, tc.want)
			}
		})
	}
}

func caseGateSkipPlan(t *testing.T) {
	t.Parallel()
	lookup := candidateLookup{
		fileExists: func(name string) bool { return name != "web/src/gone.test.tsx" },
	}
	t.Run("junit_and_general", func(t *testing.T) { checkGeneralReusePlan(t, lookup) })
}

func checkGeneralReusePlan(t *testing.T, lookup candidateLookup) {
	webArgv := []string{"npm", "run", "gate", "--", "e2e", "{changed-file}"}
	runReusePlanCases(t, lookup, []reusePlanCase{
		{"passed", priorGate{results: []priorGateCommand{{result: gate.CommandResult{Argv: webArgv}}}}, 0, commandReuse{incremental: true}},
		{"skipped_no_match", priorGate{results: []priorGateCommand{{result: gate.CommandResult{Skipped: "no matching changes"}}}}, 0, commandReuse{incremental: true}},
		{"unexecuted", priorGate{results: []priorGateCommand{{failed: true}}}, 1, commandReuse{}},
		{"junit_covered", priorGate{results: []priorGateCommand{{
			failed: true,
			items: []gate.FailureItem{
				{Kind: gate.FailureJUnit, Key: "k1", File: "web/src/b.test.tsx"},
				{Kind: gate.FailureJUnit, Key: "k2", File: "web/src/a.test.tsx"},
			},
		}}}, 0, commandReuse{incremental: true, units: []string{"web/src/a.test.tsx", "web/src/b.test.tsx"}}},
		{"junit_truncated_output_still_covered", priorGate{results: []priorGateCommand{{
			failed: true,
			result: gate.CommandResult{ExitCode: 1, StdoutTruncated: true, StderrTruncated: true},
			items:  []gate.FailureItem{{Kind: gate.FailureJUnit, Key: "k1", File: "web/src/a.test.tsx"}},
		}}}, 0, commandReuse{incremental: true, units: []string{"web/src/a.test.tsx"}}},
		{"junit_missing_file_uncovered", priorGate{results: []priorGateCommand{{
			failed: true,
			items: []gate.FailureItem{
				{Kind: gate.FailureJUnit, Key: "k1", File: "web/src/a.test.tsx"},
				{Kind: gate.FailureJUnit, Key: "k2", File: ""},
			},
		}}}, 0, commandReuse{}},
		{"junit_deleted_file_dropped", priorGate{results: []priorGateCommand{{
			failed: true,
			items: []gate.FailureItem{
				{Kind: gate.FailureJUnit, Key: "k1", File: "web/src/gone.test.tsx"},
				{Kind: gate.FailureJUnit, Key: "k2", File: "web/src/a.test.tsx"},
			},
		}}}, 0, commandReuse{incremental: true, units: []string{"web/src/a.test.tsx"}}},
		{"command_item_only_uncovered", priorGate{results: []priorGateCommand{{
			failed: true,
			items:  []gate.FailureItem{{Kind: gate.FailureCommand, Key: "cmd"}},
		}}}, 0, commandReuse{}},
	})
}

type perCommandRecordGate struct {
	calls []gate.Options
	run   func(call int, commands [][]string, opts gate.Options) (gate.Report, error)
}

func (*perCommandRecordGate) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
}

func (g *perCommandRecordGate) Run(_ context.Context, _ string, commands [][]string, opts gate.Options) (gate.Report, error) {
	g.calls = append(g.calls, opts)
	return g.run(len(g.calls), commands, opts)
}

func caseGateSelectRounds(t *testing.T) {
	synctest.Test(t, bubbleCaseGateSelectRounds)
}

func bubbleCaseGateSelectRounds(t *testing.T) {
	definition := `{
		"commands": [
			{"argv": ["web-lint", "{changed-file}"], "paths": ["web/**"]},
			{"argv": ["web-test", "{changed-file}"], "paths": ["web/**"]},
			{"argv": ["go-check", "{changed-file}"], "paths": ["core/**"]}
		]
	}`
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{
		"go.mod":             "module example.org/project\n",
		"theora.gate.json":   definition,
		"web/src/a.test.tsx": "test\n",
	})
	f.moveMain(f.base)

	g := &perCommandRecordGate{run: func(call int, commands [][]string, opts gate.Options) (gate.Report, error) {
		if call == 1 {
			return gate.Report{Passed: false, Commands: []gate.CommandResult{
				{Argv: commands[0], ExitCode: 0, DefinitionIndex: 0},
				{Argv: commands[1], ExitCode: 1, DefinitionIndex: 1},
			}}, nil
		}
		return gate.Report{Passed: true, Commands: []gate.CommandResult{
			{Argv: commands[0], ExitCode: 0, DefinitionIndex: 0},
			{Argv: commands[1], ExitCode: 0, DefinitionIndex: 1},
			{Argv: commands[2], ExitCode: 0, DefinitionIndex: 2},
		}}, nil
	}}
	f.e.deps.Gate = g
	a := f.e.newAttempt(f.task("T-1"), nil)
	a.worktree, a.base = f.dir, f.base
	a.runID = 101
	a.candidate = f.commit(map[string]string{"web/src/a.ts": "first\n", "core/a.go": "package core\n"})
	if _, _, _, err := f.e.runGate(f.ctx, a, f.dir, a.base, nil, true, nil); err != nil {
		t.Fatal(err)
	}
	if a.priorGate == nil || len(a.priorGate.results) != 3 || !a.priorGate.results[2].unexecuted || a.priorGate.results[1].unexecuted {
		t.Fatalf("priorGate results = %+v", a.priorGate)
	}
	// Record a covered JUnit unit on the failed command to exercise per-command unit reuse.
	a.priorGate.results[1].items = []gate.FailureItem{{Kind: gate.FailureJUnit, Key: "k1", File: "web/src/a.test.tsx"}}

	// Round 2 runs under a different runID (different TMP/TEMP/TMPDIR) and changes only an unrelated Go file.
	a.runID = 102
	a.candidate = f.commit(map[string]string{"core/b.go": "package core\n"})
	_, skipped, _, err := f.e.runGate(f.ctx, a, f.dir, a.base, nil, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertGateSelectRound2(t, g.calls, skipped)
}

func assertGateSelectRound2(t *testing.T, calls []gate.Options, skipped *gateSkipRecord) {
	t.Helper()
	if len(calls) != 2 {
		t.Fatalf("gate calls = %d", len(calls))
	}
	if calls[0].Env["TMP"] == calls[1].Env["TMP"] || calls[0].Env["TMP"] == "" {
		t.Fatalf("rounds did not use distinct run TMP directories: %q vs %q", calls[0].Env["TMP"], calls[1].Env["TMP"])
	}
	wantInputs := []*gate.CommandInput{
		{Changes: []gate.FileChange{{Status: "M", Path: "core/b.go"}}},
		{Changes: []gate.FileChange{{Status: "M", Path: "core/b.go"}}, Units: []string{"web/src/a.test.tsx"}},
		{Changes: []gate.FileChange{
			{Status: "M", Path: "core/a.go"},
			{Status: "M", Path: "core/b.go"},
			{Status: "M", Path: "web/src/a.ts"},
		}},
	}
	second := calls[1]
	for i, want := range wantInputs {
		if !reflect.DeepEqual(second.CommandOptions[i].Input, want) {
			t.Fatalf("command %d input = %+v; want %+v", i, second.CommandOptions[i].Input, want)
		}
	}
	if gate.MatchPaths(second.CommandOptions[1].Paths, "core/b.go") {
		t.Fatal("fixture assumption: core/b.go should not match web/**")
	}
	wantSkip := []gateSkipCommand{
		{Argv: []string{"web-lint", "{changed-file}"}, Range: "prior..candidate"},
		{Argv: []string{"web-test", "{changed-file}"}, Range: "prior..candidate", Units: 1},
		{Argv: []string{"go-check", "{changed-file}"}, Range: "base..candidate"},
	}
	if skipped == nil || skipped.GateRun != 101 || !reflect.DeepEqual(skipped.Commands, wantSkip) {
		data, _ := json.Marshal(skipped)
		t.Fatalf("unexpected skip record: %s", data)
	}
}

// Task checks never reach the gate: its command reuse and commands depend only on the definition.
type taskCheckPackagesGate struct {
	calls    int
	commands [][]string
	opts     gate.Options
}

func (*taskCheckPackagesGate) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
}

func (g *taskCheckPackagesGate) Run(_ context.Context, _ string, commands [][]string, opts gate.Options) (gate.Report, error) {
	g.calls++
	g.commands, g.opts = commands, opts
	return gate.Report{Passed: true, Commands: []gate.CommandResult{
		{Argv: commands[0], DefinitionIndex: 0},
	}}, nil
}

func checkTaskCheckPackages(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecheckTaskCheckPackages)
}

func bubblecheckTaskCheckPackages(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"go.mod": "module example.org/project\n", "theora.gate.json": `{"commands":[{"argv":["check","{changed-file}"],"paths":["**/*.go"]}]}`})
	f.moveMain(f.base)
	first := f.commit(map[string]string{"a.go": "first\n"})
	g := &taskCheckPackagesGate{}
	f.e.deps.Gate = g
	a := &attemptState{task: f.task("T-1"), worktree: f.dir, base: f.base, candidate: first}
	a.task.Checks = [][]string{{"go", "test", "./check"}}
	if _, _, _, err := f.e.runGate(f.ctx, a, f.dir, a.base, nil, true, nil); err != nil {
		t.Fatal(err)
	}
	a.candidate = f.commit(map[string]string{"b.go": "next\n"})
	if _, _, _, err := f.e.runGate(f.ctx, a, f.dir, a.base, nil, true, nil); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g.opts.CommandInput(0).Changes, []gate.FileChange{{Status: "M", Path: "b.go"}}) {
		t.Fatalf("candidate checks changed gate command reuse: %+v", g.opts)
	}
	if !reflect.DeepEqual(g.commands, [][]string{{"check", "{changed-file}"}}) {
		t.Fatal("candidate checks were appended to the gate", g.commands)
	}
	if g.calls != 2 {
		t.Fatal("gate calls", g.calls)
	}
}

type junitFileGate struct {
	t     *testing.T
	calls []gate.Options
	xml   []string
}

func (*junitFileGate) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
}

func (g *junitFileGate) Run(_ context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	idx := len(g.calls)
	g.calls = append(g.calls, opts)
	opt := opts.CommandOptions[0]
	if opt.JUnit == nil {
		g.t.Fatal("gate_run did not forward JUnit options")
	}
	if err := gate.PrepareJUnit(dir, opt.JUnit); err != nil {
		return gate.Report{}, err
	}
	target := filepath.Join(dir, filepath.FromSlash(opt.JUnit.Path))
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		g.t.Fatalf("PrepareJUnit left stale file behind: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return gate.Report{}, err
	}
	if err := os.WriteFile(target, []byte(g.xml[idx]), 0600); err != nil {
		return gate.Report{}, err
	}
	cmd := gate.CommandResult{
		Argv:           append([]string(nil), commands[0]...),
		DefinitionArgv: append([]string(nil), commands[0]...),
		ExitCode:       1,
	}
	if err := gate.CollectJUnit(dir, opt.JUnit, &cmd); err != nil {
		return gate.Report{}, err
	}
	return gate.Report{Passed: false, Commands: []gate.CommandResult{cmd}}, nil
}

func caseGateJUnitRun(t *testing.T) {
	synctest.Test(t, bubbleCaseGateJUnitRun)
}

func bubbleCaseGateJUnitRun(t *testing.T) {
	const definition = `{
		"commands": [{
			"argv": ["web-test", "{changed-file}"],
			"paths": ["web/**"],
			"junit": {"path": "web/test-results/junit/vitest.xml", "root": "web"}
		}]
	}`
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{
		"theora.gate.json":                          definition,
		"web/src/screens/board/Navigation.test.tsx": "test\n",
	})
	f.moveMain(f.base)
	g := &junitFileGate{
		t: t,
		xml: []string{
			`<testsuites><testsuite><testcase classname="src/screens/board/Navigation.test.tsx" file="src/screens/board/Navigation.test.tsx" name="renders board"><failure message="bad"/></testcase></testsuite></testsuites>`,
			`<testsuites><testsuite><testcase classname="src/screens/board/Navigation.test.tsx" file="src/screens/board/Navigation.test.tsx" name="renders board"><failure/></testcase><testcase classname="(outside tests)" name="Error: fixture"><error/></testcase></testsuite></testsuites>`,
		},
	}
	f.e.deps.Gate = g
	a := f.e.newAttempt(f.task("T-1"), nil)
	a.task.Attempt, a.round = 1, 1
	a.worktree, a.base = f.dir, f.base
	a.candidate = f.commit(map[string]string{"web/src/app.ts": "first\n"})

	junitAbs := filepath.Join(f.dir, "web", "test-results", "junit", "vitest.xml")
	if err := os.MkdirAll(filepath.Dir(junitAbs), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(junitAbs, []byte("<stale/>"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := recordedRepositoryGate(f, a, false); failure(err) != graph.GateFailed {
		t.Fatalf("expected gate failure, got %v", err)
	}
	if _, err := os.Stat(junitAbs); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("junit file remained in worktree after gate: %v", err)
	}
	assertStoredJUnitItem(t, f, "web/src/screens/board/Navigation.test.tsx", "renders board")
	// Round 2 reuses the failing JUnit file as a unit; round 2 also emits an (outside tests) item so round 3 falls back to base..candidate.
	a.round = 2
	a.candidate = f.commit(map[string]string{"core/unrelated.go": "package core\n"})
	if err := recordedRepositoryGate(f, a, false); failure(err) != graph.GateFailed {
		t.Fatalf("expected round 2 gate failure, got %v", err)
	}
	wantUnits := []string{"web/src/screens/board/Navigation.test.tsx"}
	if gotInput := g.calls[1].CommandOptions[0].Input; gotInput == nil || !reflect.DeepEqual(gotInput.Units, wantUnits) {
		t.Fatalf("round 2 junit units = %+v; want %v", gotInput, wantUnits)
	}
	if plan := planCommandReuse(*a.priorGate, 0, candidateLookup{fileExists: func(string) bool { return true }}); plan.incremental {
		t.Fatalf("mixed (outside tests) junit failure must not be covered: %+v", plan)
	}
}

func assertStoredJUnitItem(t *testing.T, f *fixture, wantFile, wantTest string) {
	t.Helper()
	gates := runsAt(f.runs("T-1"), "gate")
	if len(gates) != 1 {
		t.Fatalf("gate runs = %d; want 1", len(gates))
	}
	var stored attemptRunResult
	if err := json.Unmarshal([]byte(gates[0].Result), &stored); err != nil {
		t.Fatal(err)
	}
	if len(stored.FailureItems) != 1 {
		t.Fatalf("stored failure_items = %+v; want 1", stored.FailureItems)
	}
	got := stored.FailureItems[0]
	if got.Kind != gate.FailureJUnit || got.File != wantFile || got.Test != wantTest || got.Key == "" || got.TestKey == "" {
		t.Fatalf("unexpected stored junit item: %+v", got)
	}
}
