package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/codegraph"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestGraphTestSelect(t *testing.T) {
	t.Run("runner_selection", checkRunnerSelection)
	t.Run("surviving_cases", checkSurvivingCases)
	t.Run("rerun_plan", checkTestRerunPlan)
	t.Run("prior_gate_lifetime", checkPriorGateLifetime)
	t.Run("pending_prune", fixtureBubble(checkPendingPrune))
	t.Run("rounds", fixtureBubble(checkGraphSelectRounds))
	t.Run("all_rerun", checkAllRerun)
	t.Run("shared_base_graph", fixtureBubble(checkSharedBaseGraph))
	t.Run("prepared_dirs", checkPreparedDirs)
}

func selectDecl(id, runner, testCase, hash string) codegraph.Decl {
	file, rest, _ := strings.Cut(id, "#")
	kind, _, _ := strings.Cut(rest, ":")
	return codegraph.Decl{ID: codegraph.DeclID(id), File: file, Kind: codegraph.DeclKind(kind), Runner: runner, TestCase: testCase, BodyHash: hash}
}

// handGraph has one reached and one unreached test per runner; changed marks the production bodies edited.
func handGraph(changed bool) *codegraph.Graph {
	hash := "1"
	if changed {
		hash = "2"
	}
	decls := []codegraph.Decl{
		selectDecl("pkg/a.go#func:A", "", "", hash),
		selectDecl("pkg/a_test.go#test:TestA", "go", "TestA", "t"),
		selectDecl("pkg/a_test.go#test:TestOther", "go", "TestOther", "t"),
		selectDecl("web/src/x.ts#func:x", "", "", hash),
		selectDecl("web/src/x.test.ts#test:works", "vitest", "Suite > works", "t"),
		selectDecl("web/src/z.test.ts#test:other", "vitest", "Other", "t"),
		selectDecl("scripts/y.mjs#func:y", "", "", hash),
		selectDecl("scripts/y.test.mjs#test:cases", "node-test", `re:^case \d+$`, "t"),
		selectDecl("py/m.py#func:m", "", "", hash),
		selectDecl("py/test_m.py#test:test_m", "pytest", "test_m", "t"),
		selectDecl("py/test_n.py#test:test_n", "pytest", "test_n", "t"),
	}
	g := &codegraph.Graph{Decls: map[codegraph.DeclID]codegraph.Decl{}, Reverse: map[codegraph.DeclID][]codegraph.Edge{}}
	for _, d := range decls {
		g.Decls[d.ID] = d
	}
	for to, from := range map[codegraph.DeclID]codegraph.DeclID{
		"pkg/a.go#func:A": "pkg/a_test.go#test:TestA", "web/src/x.ts#func:x": "web/src/x.test.ts#test:works",
		"scripts/y.mjs#func:y": "scripts/y.test.mjs#test:cases", "py/m.py#func:m": "py/test_m.py#test:test_m",
	} {
		g.Reverse[to] = []codegraph.Edge{{From: from, To: to, Kind: codegraph.EdgeResolved}}
	}
	return g
}

var selectTests = []config.GateTest{
	{Runner: "go"},
	{Runner: "vitest", Dir: "web", Include: []string{"src/**"}, Config: []string{"vitest.config.ts", "web/vitest.config.ts"}},
	{Runner: "node-test", Dir: "scripts"},
	{Runner: "pytest", Dir: "py", Exclude: []string{"test_n.py"}},
}

// selection summarizes every entry as All, its skip reason or the selected case IDs.
func selection(tests []gate.TestOption) []string {
	var out []string
	for _, opt := range tests {
		switch {
		case opt.All:
			out = append(out, "all")
		case opt.Skip != "":
			out = append(out, opt.Skip)
		default:
			out = append(out, strings.Join(caseIDs(opt), ","))
		}
	}
	return out
}

func caseIDs(opt gate.TestOption) []string {
	var ids []string
	for _, c := range opt.Cases {
		ids = append(ids, c.ID)
	}
	return ids
}

func pickAll(t *testing.T, sel *caseSelector, changes []string, from *codegraph.Graph) []string {
	t.Helper()
	r := &selectRange{changes: changes, from: func(context.Context) (*codegraph.Graph, error) { return from, nil }}
	tests := GateOptions(config.Gate{Tests: selectTests}).Tests
	for i, test := range selectTests {
		var err error
		if tests[i], err = sel.pick(t.Context(), tests[i], test, r, nil); err != nil {
			t.Fatal(err)
		}
	}
	return selection(tests)
}

func checkRunnerSelection(t *testing.T) {
	definition := config.Gate{Tests: selectTests}
	all := []string{"pkg/a.go", "web/src/x.ts", "scripts/y.mjs", "py/m.py"}
	for _, tc := range []struct {
		name    string
		changes []string
		want    []string
	}{
		{"reached_each_runner", all, []string{"pkg::TestA", "web/src/x.test.ts::Suite > works", `scripts/y.test.mjs::re:^case \d+$`, "py/test_m.py::test_m"}},
		{"unreached_skip", []string{"pkg/a.go"}, []string{"pkg::TestA", noAffectedTests, noAffectedTests, noAffectedTests}},
		{"runner_config", []string{"web/vitest.config.ts"}, []string{noAffectedTests, "all", noAffectedTests, noAffectedTests}},
		{"gate_definition", []string{"theora.gate.json"}, []string{"all", "all", "all", "all"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sel := &caseSelector{definition: definition, cand: handGraph(true)}
			if got := pickAll(t, sel, tc.changes, handGraph(false)); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("selection = %q, want %q", got, tc.want)
			}
		})
	}
	// A missing root fails any graph build, so these results prove no graph was built.
	missing := filepath.Join(t.TempDir(), "missing")
	noGraph := func(context.Context) (*codegraph.Graph, error) { return nil, errors.New("base graph read") }
	for _, tc := range []struct {
		name string
		all  bool
		want string
	}{{"unchanged", false, noAffectedTests}, {"all", true, "all"}} {
		tests, err := SelectTests(t.Context(), TestSelection{Root: missing, Definition: definition, All: tc.all, BaseGraph: noGraph})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := selection(tests); !reflect.DeepEqual(got, []string{tc.want, tc.want, tc.want, tc.want}) {
			t.Fatalf("%s: selection = %q", tc.name, got)
		}
	}
	if _, err := SelectTests(t.Context(), TestSelection{Root: missing, Definition: definition, Changes: []string{"pkg/a.go"}, BaseGraph: noGraph}); err == nil {
		t.Fatal("a changed file selected without building the candidate graph")
	}
}

func checkSurvivingCases(t *testing.T) {
	cases := []testDecl{
		{TestCase: gate.TestCase{ID: ".::TestA"}}, {TestCase: gate.TestCase{ID: "web/x.test.ts::re:^case \\d+$"}},
		{TestCase: gate.TestCase{ID: "py/t.py::Suite"}}, {TestCase: gate.TestCase{ID: "web/y.test.ts::*"}},
		{TestCase: gate.TestCase{ID: "web/z.test.ts::Outer"}},
	}
	for _, tc := range []struct {
		id   string
		want string
	}{
		{".::TestA", ".::TestA"}, {".::TestA/sub", ".::TestA"}, {"pkg::TestA", ""},
		{"web/x.test.ts::case 3", "web/x.test.ts::re:^case \\d+$"}, {"web/x.test.ts::other", ""},
		{"py/t.py::Suite::test_m", "py/t.py::Suite"}, {"web/y.test.ts::anything", "web/y.test.ts::*"},
		{"web/z.test.ts::Outer > inner", "web/z.test.ts::Outer"}, {".::TestGone", ""},
	} {
		got := ""
		if found := survivingCases([]string{tc.id}, cases); len(found) > 0 {
			got = found[0].ID
		}
		if got != tc.want {
			t.Errorf("survivingCases(%q) = %q, want %q", tc.id, got, tc.want)
		}
	}
}

func checkTestRerunPlan(t *testing.T) {
	test := config.GateTest{Runner: "go"}
	g := handGraph(true)
	failed := []gate.TestFailure{{ID: "pkg::TestA", Test: "TestA/sub", Excerpt: "boom"}}
	for _, tc := range []struct {
		name   string
		record []priorGateTest
		graph  *codegraph.Graph
		want   testReuse
	}{
		{"passed", []priorGateTest{{report: gate.TestReport{Completed: true}}}, g, testReuse{prior: true}},
		{"case_failed", []priorGateTest{{report: gate.TestReport{Completed: true, Failed: failed}}}, g, testReuse{prior: true, survivors: []string{"pkg::TestA"}}},
		{"cut", []priorGateTest{{selected: []string{"pkg::TestA", "pkg::TestOther"}, report: gate.TestReport{Passed: []string{"pkg::TestA"}}}}, g, testReuse{prior: true, survivors: []string{"pkg::TestOther"}}},
		{"cut_after_failure", []priorGateTest{{selected: []string{"pkg::TestA", "pkg::TestOther"}, report: gate.TestReport{Failed: failed}}}, g, testReuse{prior: true, survivors: []string{"pkg::TestA", "pkg::TestOther"}}},
		{"cut_all", []priorGateTest{{all: true, report: gate.TestReport{Passed: []string{"pkg::TestOther"}}}}, g, testReuse{prior: true, unverified: true, passed: []string{"pkg::TestOther"}}},
		{"pre_test_error", []priorGateTest{{report: gate.TestReport{PreTestError: true, Passed: []string{"pkg::TestA"}}}}, g, testReuse{}},
		{"not_reached", nil, g, testReuse{}},
		{"passed_without_graph", []priorGateTest{{all: true, report: gate.TestReport{Completed: true}}}, nil, testReuse{prior: true}},
	} {
		if got := planTestReuse(&priorGate{tests: tc.record, graph: tc.graph}, 0, test); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: planTestReuse = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func checkPriorGateLifetime(t *testing.T) {
	task := graph.Task{GoalID: "G-1", ID: "T-1", Attempt: 2}
	key := taskKey{"G-1", "T-1"}
	for _, tc := range []struct {
		name            string
		prepare         bool
		round, attempt  int
		restored, kept  bool
		replaceResumed  bool
		previouslyKnown bool
	}{
		{name: "resumed_round", round: 3, attempt: 2, restored: true, kept: true},
		{name: "resumed_first_round", round: 1, attempt: 2, kept: true},
		{name: "other_attempt", round: 3, attempt: 1},
		{name: "split_new_tree", prepare: true, round: 1, attempt: 2, previouslyKnown: true},
		{name: "replaced_resume_tree", prepare: true, round: 3, attempt: 2, replaceResumed: true, previouslyKnown: true},
	} {
		e := &Engine{}
		prior := &priorGate{attempt: tc.attempt}
		e.gates.priorGates = map[taskKey]*priorGate{key: prior}
		a := &attemptState{task: task, round: tc.round}
		if tc.previouslyKnown {
			a.priorGate = prior
		}
		if tc.replaceResumed {
			a.prepareFromScratch()
		}
		e.claimPriorGate(a, tc.prepare)
		if restored := a.priorGate == prior; restored != tc.restored {
			t.Errorf("%s: restored = %t", tc.name, restored)
		}
		if _, kept := e.gates.priorGates[key]; kept != tc.kept {
			t.Errorf("%s: kept = %t", tc.name, kept)
		}
	}
	e := &Engine{}
	for i := range maxPriorGates + 1 {
		e.keepPriorGate(&attemptState{task: graph.Task{GoalID: "G-1", ID: fmt.Sprint(i)}, priorGate: &priorGate{}})
	}
	if _, first := e.gates.priorGates[taskKey{"G-1", "0"}]; len(e.gates.priorGates) != maxPriorGates || first {
		t.Fatalf("prior gates after overflow = %d (oldest kept %t)", len(e.gates.priorGates), first)
	}
	e.dropPriorGate(graph.Task{GoalID: "G-1", ID: "1"})
	if _, ok := e.gates.priorGates[taskKey{"G-1", "1"}]; ok {
		t.Fatal("finished Task kept its prior gate")
	}
}

// A Task returned to pending, as a split leaves it with the same attempt number, loses its prior gate on the next tick.
func checkPendingPrune(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	clearSelection(t, f)
	f.e.gates.priorGates = map[taskKey]*priorGate{{"G-1", "T-1"}: {attempt: 1}, {"G-1", "running"}: {attempt: 1}}
	f.tick()
	if _, ok := f.e.gates.priorGates[taskKey{"G-1", "T-1"}]; ok || f.task("T-1").Status != graph.Pending {
		t.Fatalf("pending Task kept its prior gate: %+v", f.e.gates.priorGates)
	}
	if _, ok := f.e.gates.priorGates[taskKey{"G-1", "running"}]; !ok {
		t.Fatal("prune removed a gate whose Task is not listed")
	}
}

// graphGate prepares and runs the four gate stages like gate.Run, scripting each test entry's structured report.
type graphGate struct {
	mu        sync.Mutex
	calls     []gate.Options
	prepared  []string
	released  []string
	entered   chan struct{}
	outcome   func(call int, opt gate.TestOption) (gate.TestReport, bool)
	afterFail int           // gate call whose after_tests command fails
	baseHold  chan struct{} // when set, a base checkout's prepare signals entered and waits for it
}

func (g *graphGate) Prepare(_ context.Context, dir string, items []gate.PrepareOption, opts gate.Options) ([]gate.CommandResult, func() error, error) {
	if g.baseHold != nil && strings.HasSuffix(dir, "-gate-base") {
		closeOnce(g.entered)
		<-g.baseHold
	}
	// Like gate.Prepare, the output is a directory link into an archive under the prepare cache.
	output := items[0].Outputs[0]
	archive, link := filepath.Join(opts.PrepareCacheDir, "h1", "out", output), filepath.Join(dir, output)
	if err := os.MkdirAll(archive, 0o755); err != nil {
		return nil, nil, err
	}
	if err := fileio.LinkDir(archive, link); err != nil {
		return nil, nil, err
	}
	g.mu.Lock()
	g.prepared = append(g.prepared, dir)
	g.mu.Unlock()
	release := func() error {
		if _, err := os.Stat(dir); err != nil {
			return fmt.Errorf("prepare released after its checkout was removed: %w", err)
		}
		if err := fileio.UnlinkDir(link); err != nil {
			return err
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		g.released = append(g.released, dir)
		return nil
	}
	return []gate.CommandResult{{Argv: items[0].Argv, DefinitionArgv: items[0].Argv, DefinitionIndex: -1, Skipped: "prepare cache hit", Stage: "prepare"}}, release, nil
}

func (g *graphGate) Run(ctx context.Context, _ string, commands [][]string, opts gate.Options) (gate.Report, error) {
	g.mu.Lock()
	g.calls = append(g.calls, opts)
	call := len(g.calls)
	g.mu.Unlock()
	var report gate.Report
	emit := func(result gate.CommandResult) {
		report.Commands = append(report.Commands, result)
		if opts.Observe != nil {
			opts.Observe(gate.Progress{Step: len(report.Commands), Argv: result.Argv, Result: &report.Commands[len(report.Commands)-1]})
		}
	}
	for _, result := range opts.PreparedResults {
		emit(result)
	}
	if err := g.commands(emit, commands, opts, false, call); err != nil {
		return report, err
	}
	for _, opt := range opts.Tests {
		rep, block := g.outcome(call, opt)
		if block {
			closeOnce(g.entered)
			<-ctx.Done()
		}
		result := gate.CommandResult{Argv: []string{"go", "test"}, DefinitionIndex: -1, Stage: "test", Skipped: opt.Skip, TestReport: &rep}
		if opt.Skip == "" && (len(rep.Failed) > 0 || rep.PreTestError || !rep.Completed) {
			result.ExitCode, result.Stdout = 1, []byte(fmt.Sprintf("tests failed in call %d\n", call))
		}
		emit(result)
		if ctx.Err() != nil {
			return report, ctx.Err()
		}
		if result.ExitCode != 0 {
			return report, errors.New("test runner failed")
		}
	}
	if err := g.commands(emit, commands, opts, true, call); err != nil {
		return report, err
	}
	report.Passed = true
	return report, nil
}

// The after_tests command fails only in the afterFail call.
func (g *graphGate) commands(emit func(gate.CommandResult), commands [][]string, opts gate.Options, after bool, call int) error {
	for i, argv := range commands {
		if opts.CommandOptions[i].AfterTests != after {
			continue
		}
		result := gate.CommandResult{Argv: argv, DefinitionIndex: i}
		if after && call == g.afterFail {
			result.ExitCode, result.Stderr = 1, []byte("e2e failed\n")
		}
		emit(result)
		if result.ExitCode != 0 {
			return errors.New("command failed")
		}
	}
	return nil
}

const selectGateFile = `{"prepare":[{"argv":["fixture","prep"],"keys":["deps.lock"],"outputs":["deps"]}],
	"tests":[{"runner":"go"}],
	"commands":[{"argv":["fixture","after"],"paths":["**"],"after_tests":true},{"argv":["fixture","pass"],"paths":["**"]}]}`

// Gate calls: a case failure, a failure outside cases, a stopped run, passing tests with a failing after_tests
// command, and a clean pass.
func graphOutcome(call int, opt gate.TestOption) (gate.TestReport, bool) {
	rep := gate.TestReport{Runner: "go", Selected: caseIDs(opt)}
	switch {
	case opt.Skip != "":
		return gate.TestReport{Runner: "go", Completed: true}, false
	case call == 1:
		rep.Completed, rep.Failed = true, []gate.TestFailure{{ID: ".::TestA", Test: "TestA", Excerpt: "boom"}}
	case call == 2:
		rep.PreTestError = true
	case call == 3:
		rep.Passed = []string{".::TestA"}
		return rep, true
	default:
		rep.Completed, rep.Passed = true, rep.Selected
	}
	return rep, false
}

type graphEdit struct{ path, body string }

const (
	selectAGo     = "package project\n\nfunc A() int { return 1 }\n"
	selectBGo     = "package project\n\nfunc B() int { return 2 }\n"
	selectBEdited = "package project\n\nfunc B() int { return 2 + 0 }\n"
)

// selectFiles is a package with TestA reaching A and TestB reaching B, plus the given gate definition.
func selectFiles(gateFile string) map[string]string {
	return map[string]string{
		"theora.gate.json": gateFile,
		"deps.lock":        "v1\n",
		"cfg.txt":          "v1\n",
		"a.go":             selectAGo,
		"b.go":             selectBGo,
		"a_test.go":        "package project\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {\n\tif A() != 1 {\n\t\tt.Fatal(\"A\")\n\t}\n}\n",
		"b_test.go":        "package project\n\nimport \"testing\"\n\nfunc TestB(t *testing.T) {\n\tif B() != 2 {\n\t\tt.Fatal(\"B\")\n\t}\n}\n",
	}
}

func seedGraphSelect(t *testing.T, f *fixture, gateFile string, edits []graphEdit) {
	t.Helper()
	f.base = f.commit(selectFiles(gateFile))
	f.moveMain(f.base)
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		edit := edits[min(n, len(edits)-1)]
		return writeSubmit(edit.path, edit.body), nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return passPacketReview(req), nil
	})
}

func checkGraphSelectRounds(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	seedGraphSelect(t, f, selectGateFile, []graphEdit{
		{"a.go", "package project\n\nfunc A() int { return 1 + 0 }\n"}, {"b.go", selectBEdited},
		{"t1.txt", "round 3\n"}, {"t1.txt", "round 4\n"}, {"t1.txt", "round 5\n"},
	})
	g := &graphGate{entered: make(chan struct{}), outcome: graphOutcome, afterFail: 4}
	f.e.deps.Gate = g
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "G-1/T-1")
	stopAtGate(t, f, g)
	f.done()
	if task := f.task("T-1"); task.Status != graph.Done || task.Attempt != 1 {
		t.Fatalf("task = %+v; %s", task, f.runSummary())
	}
	assertSelectCalls(t, g.calls)
	assertSelectPrepare(t, f, g)
	assertSelectEvents(t, f)
	if len(f.e.gates.priorGates) != 0 {
		t.Fatalf("finished Task kept prior gates: %+v", f.e.gates.priorGates)
	}
}

func commandInput(t *testing.T, opts gate.Options, i int) []string {
	t.Helper()
	input := opts.CommandInput(i)
	var paths []string
	for _, change := range input.Changes {
		paths = append(paths, change.Path)
	}
	slices.Sort(paths)
	return paths
}

func assertSelectCalls(t *testing.T, calls []gate.Options) {
	t.Helper()
	if len(calls) != 5 {
		t.Fatalf("gate calls = %d", len(calls))
	}
	want := []struct {
		tests         []string
		before, after []string
	}{
		{[]string{".::TestA"}, []string{"a.go"}, []string{"a.go"}},
		{[]string{".::TestA,.::TestB"}, []string{"b.go"}, []string{"a.go", "b.go"}},
		{[]string{".::TestA,.::TestB"}, []string{"t1.txt"}, []string{"a.go", "b.go", "t1.txt"}},
		{[]string{".::TestB"}, []string{"t1.txt"}, []string{"a.go", "b.go", "t1.txt"}},
		{[]string{noAffectedTests}, []string{"t1.txt"}, []string{"a.go", "b.go", "t1.txt"}},
	}
	for i, w := range want {
		opts := calls[i]
		if got := selection(opts.Tests); !reflect.DeepEqual(got, w.tests) {
			t.Errorf("call %d tests = %q, want %q", i+1, got, w.tests)
		}
		if got := commandInput(t, opts, 1); !reflect.DeepEqual(got, w.before) {
			t.Errorf("call %d command input = %q, want %q", i+1, got, w.before)
		}
		if got := commandInput(t, opts, 0); !reflect.DeepEqual(got, w.after) {
			t.Errorf("call %d after_tests input = %q, want %q", i+1, got, w.after)
		}
		if !opts.Prepared || len(opts.PreparedResults) != 1 || !opts.CommandOptions[0].AfterTests {
			t.Errorf("call %d options = %+v", i+1, opts)
		}
	}
}

func assertSelectPrepare(t *testing.T, f *fixture, g *graphGate) {
	t.Helper()
	tree, _ := f.e.taskTree(f.task("T-1"), 1)
	var bases []string
	for _, call := range f.calls("AddWorktree") {
		if strings.Contains(call, "-gate-base") {
			bases = append(bases, call)
		}
	}
	if len(bases) != 1 {
		t.Fatalf("base graph checkouts = %q; the cached base graph must serve later rounds", bases)
	}
	released := slices.Sorted(slices.Values(g.released))
	if len(g.prepared) != 6 || g.prepared[0] != tree || !strings.HasSuffix(g.prepared[1], "-gate-base") || !slices.Equal(released, slices.Sorted(slices.Values(g.prepared))) {
		t.Fatalf("prepared = %q released = %q (tree %s)", g.prepared, g.released, tree)
	}
	for _, dir := range g.prepared[2:] {
		if dir != tree {
			t.Fatalf("candidate prepare ran outside the task tree: %q", g.prepared)
		}
	}
	if _, err := os.Lstat(filepath.Join(tree, "deps")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("prepare link left in the task tree: %v", err)
	}
}

// Only a declared output linked to its own archive output reaches the graph build as a prepared directory.
func checkPreparedDirs(t *testing.T) {
	root, cache := t.TempDir(), t.TempDir()
	link := func(target, rel string) {
		t.Helper()
		designOK(t, os.MkdirAll(target, 0o755))
		designOK(t, os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o755))
		designOK(t, fileio.LinkDir(target, filepath.Join(root, rel)))
		t.Cleanup(func() { _ = fileio.UnlinkDir(filepath.Join(root, rel)) })
	}
	archive := filepath.Join(cache, "h1", "out", "web", "node_modules")
	link(archive, "web/node_modules")
	link(t.TempDir(), "foreign")
	link(archive, "lib")
	designOK(t, os.MkdirAll(filepath.Join(root, "real"), 0o755))
	dirs, err := preparedDirs(root, PreparedLinks{CacheDir: cache, Items: []config.GatePrepare{{Outputs: []string{"web/node_modules", "real", "missing"}}}})
	designOK(t, err)
	target, err := filepath.EvalSymlinks(archive)
	designOK(t, err)
	if want := []codegraph.PreparedDir{{Rel: "web/node_modules", Target: target}}; !reflect.DeepEqual(dirs, want) {
		t.Fatalf("prepared dirs = %+v, want %+v", dirs, want)
	}
	for _, output := range []string{"foreign", "lib"} {
		if _, err := preparedDirs(root, PreparedLinks{CacheDir: cache, Items: []config.GatePrepare{{Outputs: []string{output}}}}); err == nil {
			t.Errorf("%s: a link outside its own archive output was accepted", output)
		}
	}
	// A shallow workspace overlay keeps workspace links local while allowing archive sub-links into cache.
	pkgArchive := filepath.Join(cache, "h1", "out", "node_modules", "pkg")
	scopedArchive := filepath.Join(cache, "h1", "out", "node_modules", "@scope", "ext")
	wsTarget := filepath.Join(root, "packages", "lib")
	link(pkgArchive, "node_modules/pkg")
	link(scopedArchive, "node_modules/@scope/ext")
	link(wsTarget, "node_modules/lib")
	overlayDirs, err := preparedDirs(root, PreparedLinks{CacheDir: cache, Items: []config.GatePrepare{{Outputs: []string{"node_modules"}}}})
	designOK(t, err)
	pkgTarget, err := filepath.EvalSymlinks(pkgArchive)
	designOK(t, err)
	scopedTarget, err := filepath.EvalSymlinks(scopedArchive)
	designOK(t, err)
	wantOverlay := []codegraph.PreparedDir{{Rel: "node_modules/@scope/ext", Target: scopedTarget}, {Rel: "node_modules/pkg", Target: pkgTarget}}
	if !reflect.DeepEqual(overlayDirs, wantOverlay) {
		t.Fatalf("overlay prepared dirs = %+v, want %+v", overlayDirs, wantOverlay)
	}
	link(pkgArchive, "bad_overlay/wrong")
	if _, err := preparedDirs(root, PreparedLinks{CacheDir: cache, Items: []config.GatePrepare{{Outputs: []string{"bad_overlay"}}}}); err == nil {
		t.Error("bad_overlay: archive sub-link with mismatched path was accepted")
	}
	if dirs, err := preparedDirs(root, PreparedLinks{CacheDir: cache}); err != nil || dirs != nil {
		t.Fatalf("no prepare items = %+v, %v", dirs, err)
	}
}

func assertSelectEvents(t *testing.T, f *fixture) {
	t.Helper()
	first := runsAt(f.runs("T-1"), "gate")[0]
	events, err := f.db.Events(f.ctx, first.ID)
	designOK(t, err)
	var stages []string
	for _, event := range events {
		if event.Kind == "tool_result" {
			var command gate.CommandResult
			designOK(t, json.Unmarshal([]byte(event.Payload), &command))
			stages = append(stages, command.Stage+":"+strings.Join(command.Argv, " "))
		}
	}
	if want := []string{"prepare:fixture prep", ":fixture pass", "test:go test"}; !reflect.DeepEqual(stages, want) {
		t.Fatalf("tool_result order = %q, want %q", stages, want)
	}
	var result struct {
		Output string `json:"output"`
	}
	designOK(t, json.Unmarshal([]byte(first.Result), &result))
	for k := 1; k <= 3; k++ {
		if !strings.Contains(result.Output, fmt.Sprintf("read_output %q", fmt.Sprintf("gate-%d-%d", first.ID, k))) {
			t.Fatalf("summary lacks reference %d: %s", k, result.Output)
		}
	}
}

const allGateFile = `{"tests":[{"runner":"go","config":["cfg.txt"]}],
	"commands":[{"argv":["fixture","after"],"paths":["**"],"after_tests":true},{"argv":["fixture","pass"],"paths":["**"]}]}`

// passingTests completes every selected case.
func passingTests(_ int, opt gate.TestOption) (gate.TestReport, bool) {
	return gate.TestReport{Runner: "go", Selected: caseIDs(opt), Passed: caseIDs(opt), Completed: true}, false
}

// A runner config change runs every case without building a graph; the next round still reuses that report.
func checkAllRerun(t *testing.T) {
	cfg := graphEdit{"cfg.txt", "v2\n"}
	for _, tc := range []struct {
		name      string
		edits     []graphEdit
		outcome   func(int, gate.TestOption) (gate.TestReport, bool)
		afterFail int
		stop      bool
		want      [][]string
	}{
		{name: "after_tests_failed", edits: []graphEdit{cfg, {"b.go", selectBEdited}}, outcome: passingTests, afterFail: 1,
			want: [][]string{{"all"}, {".::TestB"}}},
		{name: "case_failed", edits: []graphEdit{cfg, {"b.go", selectBEdited}}, outcome: func(call int, opt gate.TestOption) (gate.TestReport, bool) {
			if call == 1 {
				return gate.TestReport{Runner: "go", Completed: true, Failed: []gate.TestFailure{{ID: ".::TestA", Test: "TestA", Excerpt: "boom"}}}, false
			}
			return passingTests(call, opt)
		}, want: [][]string{{"all"}, {".::TestA,.::TestB"}}},
		{name: "cut", edits: []graphEdit{{"b.go", selectBEdited}, cfg, {"t1.txt", "round 3\n"}}, stop: true, outcome: func(call int, opt gate.TestOption) (gate.TestReport, bool) {
			switch call {
			case 1:
				return gate.TestReport{Runner: "go", Selected: caseIDs(opt), Completed: true, Failed: []gate.TestFailure{{ID: ".::TestB", Test: "TestB", Excerpt: "boom"}}}, false
			case 2:
				return gate.TestReport{Runner: "go", Passed: []string{".::TestB"}}, true
			}
			return passingTests(call, opt)
		}, want: [][]string{{".::TestB"}, {"all"}, {".::TestA"}}},
	} {
		t.Run(tc.name, fixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			seedGraphSelect(t, f, allGateFile, tc.edits)
			g := &graphGate{entered: make(chan struct{}), outcome: tc.outcome, afterFail: tc.afterFail}
			f.e.deps.Gate = g
			clearSelection(t, f)
			selectExecution(t, f, "task", "start", "G-1/T-1")
			if tc.stop {
				stopAtGate(t, f, g)
			}
			f.done()
			if task := f.task("T-1"); task.Status != graph.Done {
				t.Fatalf("task = %+v; %s", task, f.runSummary())
			}
			for i, want := range tc.want {
				if i >= len(g.calls) {
					t.Fatalf("gate calls = %d, want at least %d", len(g.calls), len(tc.want))
				}
				if got := selection(g.calls[i].Tests); !reflect.DeepEqual(got, want) {
					t.Errorf("call %d tests = %q, want %q", i+1, got, want)
				}
			}
		}))
	}
}

// stopAtGate stops the Task while a gate call holds and starts it again.
func stopAtGate(t *testing.T, f *fixture, g *graphGate) {
	t.Helper()
	f.tick()
	awaitSignal(t, f.waitCtx, g.entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	selectExecution(t, f, "task", "stop", "G-1/T-1")
	f.tick()
	awaitAttempt(f, j)
	f.until(func() bool { return f.task("T-1").Status == graph.Paused })
	selectExecution(t, f, "task", "start", "G-1/T-1")
}

// Two runs asking for the same base graph at once share one checkout, prepare and build.
func checkSharedBaseGraph(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(selectFiles(selectGateFile))
	g := &graphGate{entered: make(chan struct{}), baseHold: make(chan struct{})}
	f.e.deps.Gate = g
	definition, err := config.ParseGate([]byte(selectGateFile))
	designOK(t, err)
	type built struct {
		graph *codegraph.Graph
		err   error
	}
	results := make(chan built, 2)
	start := func(runID int64) {
		go func() {
			graph, err := f.e.baseGraph(f.ctx, &attemptState{runID: runID}, f.base, definition, gate.Options{PrepareCacheDir: f.e.gateCacheDir("prepare")})
			results <- built{graph, err}
		}()
	}
	start(11)
	awaitSignal(t, f.waitCtx, g.entered)
	start(12)
	synctest.Wait()
	close(g.baseHold)
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || first.graph == nil || first.graph != second.graph {
		t.Fatalf("base graphs = %+v, %+v", first, second)
	}
	var checkouts []string
	for _, call := range f.calls("AddWorktree") {
		if strings.Contains(call, "-gate-base") {
			checkouts = append(checkouts, call)
		}
	}
	if len(checkouts) != 1 || len(g.prepared) != 1 || len(f.e.gates.baseGraphs) != 1 || len(f.e.gates.baseBuilds) != 0 {
		t.Fatalf("checkouts = %q prepared = %q cached = %d building = %d", checkouts, g.prepared, len(f.e.gates.baseGraphs), len(f.e.gates.baseBuilds))
	}
}
