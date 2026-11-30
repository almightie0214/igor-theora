//theora:reads theora.gate.json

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
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/codegraph"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func repositoryGate(t *testing.T) string {
	data, err := os.ReadFile(filepath.Join(repoRoot(), "theora.gate.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func repositoryDefinition(t *testing.T) config.Gate {
	t.Helper()
	definition, err := config.ParseGate([]byte(repositoryGate(t)))
	if err != nil {
		t.Fatal(err)
	}
	return definition
}

func caseRepositoryGateDefinition(t *testing.T) {
	if strings.Contains(repositoryGate(t), "affected") {
		t.Fatal("repository gate still declares the affected selector")
	}
	definition := repositoryDefinition(t)
	want := [][]string{
		{"npm", "--prefix", "web", "run", "build"},
		{"go", "build", "./..."},
		{"go", "vet", "./..."},
		{"go", "run", "./cmd/structurecheck", "-root", "."},
		{"npm", "--prefix", "web", "run", "typecheck"},
		{"npm", "--prefix", "web", "run", "gate", "--", "lint", "{changed-file}"},
		{"npm", "--prefix", "web", "run", "gate", "--", "e2e", "{changed-file}"},
		{"npm", "--prefix", "web", "run", "gate", "--", "uicheck", "{changed-file}"},
	}
	if !reflect.DeepEqual(definition.CommandArgvs(), want) {
		t.Fatalf("gate commands = %v; want %v", definition.CommandArgvs(), want)
	}
	for i, cmd := range definition.Commands {
		// Only e2e and uicheck wait for every test entry to pass.
		if cmd.AfterTests != (i >= 6) || len(cmd.Paths) == 0 {
			t.Fatalf("command %v after_tests=%t paths=%v", cmd.Argv, cmd.AfterTests, cmd.Paths)
		}
	}
	if junit := definition.Commands[6].JUnit; junit == nil || *junit != (config.GateJUnit{Path: "web/test-results/junit/e2e.xml", Root: "web/e2e"}) {
		t.Fatalf("e2e junit = %+v", junit)
	}
	// The embedded dist directories are built by the first command, never linked by prepare.
	wantPrepare := []config.GatePrepare{{
		Argv:    []string{"npm", "--prefix", "web", "ci", "--prefer-offline", "--no-audit", "--no-fund"},
		Keys:    []string{"web/package-lock.json"},
		Outputs: []string{"web/node_modules"},
	}}
	if !reflect.DeepEqual(definition.Prepare, wantPrepare) {
		t.Fatalf("prepare = %+v", definition.Prepare)
	}
	wantUnread := [][]string{nil, nil, {"web/src/**/*.css"}, nil}
	if len(definition.Tests) != len(wantUnread) {
		t.Fatalf("tests = %d, want %d", len(definition.Tests), len(wantUnread))
	}
	for i, test := range definition.Tests {
		if !reflect.DeepEqual(test.Unread, wantUnread[i]) {
			t.Fatalf("tests[%d] (%s) unread = %v, want %v", i, test.Runner, test.Unread, wantUnread[i])
		}
	}
	checkRepositoryPatternSyntax(t, definition)
	t.Run("command_paths", func(t *testing.T) { checkRepositoryCommandPaths(t, definition) })
	t.Run("test_config", func(t *testing.T) { checkRepositoryTestConfig(t, definition) })
	t.Run("test_partition", func(t *testing.T) { checkRepositoryTestPartition(t, definition) })
	t.Run("sources", func(t *testing.T) { checkRepositorySources(t, definition) })
	t.Run("fixture_readers", func(t *testing.T) { checkRepositoryFixtureReaders(t, definition) })
}

// Gate path patterns match one segment with path.Match, which has no brace alternatives.
func checkRepositoryPatternSyntax(t *testing.T, definition config.Gate) {
	patterns := append([]string(nil), definition.Sources.Exclude...)
	for _, test := range definition.Tests {
		patterns = append(patterns, test.Include...)
		patterns = append(patterns, test.Exclude...)
		patterns = append(patterns, test.Config...)
		patterns = append(patterns, test.Unread...)
	}
	for _, cmd := range definition.Commands {
		patterns = append(patterns, cmd.Paths...)
	}
	for _, pattern := range patterns {
		if strings.ContainsAny(pattern, "{}") {
			t.Errorf("pattern %q uses a brace alternative", pattern)
		}
	}
}

// Columns follow the command order: build, go build, go vet, structurecheck, typecheck, lint, e2e, uicheck.
func checkRepositoryCommandPaths(t *testing.T, definition config.Gate) {
	marks := "BGVSTLEU"
	for _, tc := range []struct{ file, want string }{
		{"core/policy/tests_test.go", "B-VS----"},
		{"core/policy/contracts.go", "BGVS----"},
		{"core/engine/gate_run.go", "BGVS--EU"},
		{"core/engine/contract_gate_repository_test.go", "B-VS----"},
		{"cmd/theora/gate.go", "BGVS--EU"},
		{"cmd/e2eselect/main.go", "BGVS--EU"},
		{"cmd/e2eselect/owners_test.go", "B-VS----"},
		{"cmd/e2eselect/README.md", "--------"},
		{"contracts.go", "BGVS--EU"},
		{"go.mod", "BGVS--EU"},
		{"roles/implementer/agent.md", "BGV---EU"},
		{"theora.gate.json", "BGVSTLEU"},
		{"theora.check.json", "B-----EU"},
		{"docs/core/DESIGN.md", "--------"},
		{"README.md", "--------"},
		{"docs/brand/logo/icon-64.png", "--------"},
		{"cmd/structurecheck/main.go", "-GVS----"},
		{"internal/structurecheck/check.go", "-GVS----"},
		{"web/src/screens/chat/Progress.tsx", "B---TLEU"},
		{"web/src/screens/board/Navigation.test.tsx", "B---TL--"},
		{"web/e2e/usage.spec.ts", "B---TLE-"},
		{"web/scripts/gate.mjs", "B----LEU"},
		{"web/scripts/gate.test.mjs", "B----L--"},
		{"web/README.md", "--------"},
	} {
		got := []byte(strings.Repeat("-", len(definition.Commands)))
		for i, cmd := range definition.Commands {
			if gate.MatchPaths(cmd.Paths, tc.file) {
				got[i] = marks[i]
			}
		}
		if string(got) != tc.want {
			t.Errorf("%s selects %s, want %s", tc.file, got, tc.want)
		}
	}
}

func emptyGraph() *codegraph.Graph {
	return &codegraph.Graph{Decls: map[codegraph.DeclID]codegraph.Decl{}, Reverse: map[codegraph.DeclID][]codegraph.Edge{}}
}

// Columns follow the test entries: go, node-test, unit vitest, browser vitest; A runs every case.
func checkRepositoryTestConfig(t *testing.T, definition config.Gate) {
	empty := emptyGraph()
	for _, tc := range []struct{ file, want string }{
		{"web/src/test-setup.ts", "--AA"},
		{"web/src/styles/tokens.css", "---A"},
		{"web/src/screens/chat/chat.css", "---A"},
		{"web/scripts/build-codegraph-ts.mjs", "-A--"},
		{"web/scripts/codegraph-ts/host.mjs", "-A--"},
		{"web/src/screens/accounts/accounts.browser.test.ts", "-A--"},
		{"web/src/screens/accounts/accounts-fixture.tsx", "-A--"},
		{"web/e2e/owners.json", "-A--"},
		{"web/vitest.config.ts", "-AAA"},
		{"web/package-lock.json", "-AAA"},
		{"go.sum", "A---"},
		{"theora.gate.json", "AAAA"},
		{"core/engine/gate_run.go", "----"},
		{"web/src/screens/chat/Progress.tsx", "----"},
	} {
		sel := &caseSelector{definition: definition, cand: empty}
		r := &selectRange{changes: []string{tc.file}, from: func(context.Context) (*codegraph.Graph, error) { return empty, nil }}
		tests := GateOptions(definition).Tests
		got := ""
		for i, test := range definition.Tests {
			opt, err := sel.pick(t.Context(), tests[i], test, r, nil)
			if err != nil {
				t.Fatal(err)
			}
			got += map[bool]string{true: "A", false: "-"}[opt.All]
		}
		if got != tc.want {
			t.Errorf("%s runs %s, want %s", tc.file, got, tc.want)
		}
	}
}

// Include and exclude split the Vitest cases so a browser test belongs only to the browser entry.
func checkRepositoryTestPartition(t *testing.T, definition config.Gate) {
	g := emptyGraph()
	for _, d := range []codegraph.Decl{
		selectDecl("core/p/a_test.go#test:TestA", "go", "TestA", "t"),
		selectDecl("web/scripts/y.test.mjs#test:script", "node-test", "script", "t"),
		selectDecl("web/scripts/codegraph-ts/z.test.mjs#test:nested", "node-test", "nested", "t"),
		selectDecl("web/src/x.test.ts#test:unit", "vitest", "unit", "t"),
		selectDecl("web/src/x.test.tsx#test:view", "vitest", "view", "t"),
		selectDecl("web/src/x.browser.test.ts#test:browser", "vitest", "browser", "t"),
	} {
		g.Decls[d.ID] = d
	}
	want := [][]string{
		{"core/p::TestA"},
		{"web/scripts/y.test.mjs::script"},
		{"web/src/x.test.ts::unit", "web/src/x.test.tsx::view"},
		{"web/src/x.browser.test.ts::browser"},
	}
	for i, test := range definition.Tests {
		var got []string
		for _, c := range allCases("", nil, g, test) {
			got = append(got, c.ID)
		}
		if !reflect.DeepEqual(got, want[i]) {
			t.Errorf("%s entry %d cases = %q, want %q", test.Runner, i, got, want[i])
		}
	}
}

// Every excluded file would need Python or the TS analyzer bundle, so the graph builds from Go alone
// only when the source scope drops them.
func checkRepositorySources(t *testing.T, definition config.Gate) {
	root := t.TempDir()
	files := map[string]string{
		"go.mod":                                "module example.org/project\n",
		"core/keep/keep.go":                     "package keep\n\nfunc Keep() int { return 1 }\n",
		"benchmarks/swebench/run.py":            "def run():\n    return 1\n",
		"docs/evaluation/score.py":              "def score():\n    return 1\n",
		"core/codegraph/py_analyzer.py":         "def analyze():\n    return 1\n",
		"core/gate/runners/pytest_runner.py":    "def main():\n    return 1\n",
		"core/gate/runners/vitest_runner.mjs":   "export function run() { return 1; }\n",
		".claude/worktrees/w/web/src/a.ts":      "export const a = 1;\n",
		"docs/site/app.ts":                      "export const app = 1;\n",
		"core/claude/testdata/case.ts":          "export const c = 1;\n",
		"core/codex/testdata/text.sse":          "data: {}\n",
		"cmd/theora/console/dist/index.js":      "export const shell = 1;\n",
		"web/test-results/junit/report.ts":      "export const report = 1;\n",
		"web/playwright-report/trace/index.mjs": "export const trace = 1;\n",
	}
	for name, body := range files {
		full := filepath.Join(root, filepath.FromSlash(name))
		designOK(t, os.MkdirAll(filepath.Dir(full), 0o755))
		designOK(t, os.WriteFile(full, []byte(body), 0o600))
	}
	g, err := BuildGraph(t.Context(), root, t.TempDir(), definition, PreparedLinks{}, codegraph.BuildOptions{})
	if err != nil {
		t.Fatalf("graph outside the excluded sources: %v", err)
	}
	if len(g.Decls) == 0 {
		t.Fatal("graph lost the Go source")
	}
	for _, d := range g.Decls {
		if d.File != "core/keep" && !strings.HasPrefix(d.File, "core/keep/") {
			t.Errorf("excluded source reached the graph: %s", d.ID)
		}
	}
}

//theora:reads go.mod core/fileio/*.go core/gate/*.go core/gate/testdata/pytest-wheels/**
func checkRepositoryFixtureReaders(t *testing.T, definition config.Gate) {
	baseDir, candDir, cacheDir := t.TempDir(), t.TempDir(), t.TempDir()
	wheelRel := copyRepositoryGateFixture(t, baseDir)
	copyRepositoryGateFixture(t, candDir)
	baseGraph, err := BuildGraph(t.Context(), baseDir, cacheDir, definition, PreparedLinks{}, codegraph.BuildOptions{})
	if err != nil {
		t.Fatalf("build base graph: %v", err)
	}
	manifestRel := "core/gate/testdata/pytest-wheels/manifest.json"
	wantBoth := []string{"core/gate::TestStructuredRunnerCompleteness", "core/gate::TestStructuredRunners"}
	for _, tc := range []struct {
		name, rel string
		mutate    func(string)
		want      []string
	}{
		{"manifest_modified", manifestRel, func(p string) { designOK(t, os.WriteFile(p, []byte(`{"wheels":[]}`), 0o600)) }, wantBoth},
		{"manifest_deleted", manifestRel, func(p string) { designOK(t, os.Remove(p)) }, wantBoth},
		{"wheel_modified", wheelRel, func(p string) { designOK(t, os.WriteFile(p, []byte("mutated-wheel"), 0o600)) }, wantBoth},
		{"wheel_deleted", wheelRel, func(p string) { designOK(t, os.Remove(p)) }, wantBoth},
		{"vitest_package_modified", "web/package.json", nil, wantBoth},
		{"unrelated_testdata", "core/claude/testdata/text.sse", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.mutate != nil {
				target := filepath.Join(candDir, filepath.FromSlash(tc.rel))
				orig, err := os.ReadFile(target)
				designOK(t, err)
				t.Cleanup(func() { designOK(t, os.WriteFile(target, orig, 0o600)) })
				tc.mutate(target)
			}
			opts, err := SelectTests(t.Context(), TestSelection{
				Root: candDir, CacheDir: cacheDir, Definition: definition, Changes: []string{tc.rel},
				BaseGraph: func(context.Context) (*codegraph.Graph, error) { return baseGraph, nil },
			})
			if err != nil {
				t.Fatalf("SelectTests(%s): %v", tc.rel, err)
			}
			got := caseIDs(opts[0])
			if opts[0].All || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("SelectTests(%s) = All:%t Skip:%q Cases:%v; want %v", tc.rel, opts[0].All, opts[0].Skip, got, tc.want)
			}
		})
	}
}

func copyRepositoryGateFixture(t *testing.T, dst string) string {
	t.Helper()
	root := repoRoot()
	copyRepoFile(t, filepath.Join(root, "go.mod"), filepath.Join(dst, "go.mod"))
	copyRepoGoDir(t, filepath.Join(root, "core", "fileio"), filepath.Join(dst, "core", "fileio"), false)
	copyRepoGoDir(t, filepath.Join(root, "core", "gate"), filepath.Join(dst, "core", "gate"), true)
	wheelDir := filepath.Join(root, "core", "gate", "testdata", "pytest-wheels")
	dstWheelDir := filepath.Join(dst, "core", "gate", "testdata", "pytest-wheels")
	copyRepoFile(t, filepath.Join(wheelDir, "manifest.json"), filepath.Join(dstWheelDir, "manifest.json"))
	entries, err := os.ReadDir(wheelDir)
	designOK(t, err)
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".whl") {
			copyRepoFile(t, filepath.Join(wheelDir, entry.Name()), filepath.Join(dstWheelDir, entry.Name()))
			return "core/gate/testdata/pytest-wheels/" + entry.Name()
		}
	}
	t.Fatalf("no .whl file under %s", wheelDir)
	return ""
}

func copyRepoGoDir(t *testing.T, srcDir, dstDir string, includeTests bool) {
	t.Helper()
	entries, err := os.ReadDir(srcDir)
	designOK(t, err)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || (!includeTests && strings.HasSuffix(name, "_test.go")) {
			continue
		}
		copyRepoFile(t, filepath.Join(srcDir, name), filepath.Join(dstDir, name))
	}
}

func copyRepoFile(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	designOK(t, err)
	designOK(t, os.MkdirAll(filepath.Dir(dst), 0o755))
	designOK(t, os.WriteFile(dst, data, 0o600))
}

func repoGoFunc(pkg, name, body string) string {
	return fmt.Sprintf("package %s\n\nfunc %s() int { return %s }\n", pkg, name, body)
}

func repoGoTest(pkg, name string) string {
	return fmt.Sprintf("package %s\n\nimport \"testing\"\n\nfunc Test%s(t *testing.T) {\n\tif %s() == 0 {\n\t\tt.Fatal(%q)\n\t}\n}\n", pkg, name, name, name)
}

const (
	repoChangedCase = "core/changed::TestChanged"
	repoBothCases   = "core/changed::TestChanged,core/quiet::TestQuiet"
)

// repoFirstEdit changes both packages; TestChanged fails in the first gate call and TestQuiet passes.
var repoFirstEdit = map[string]string{
	"core/quiet/a.go":   repoGoFunc("quiet", "Quiet", "1 + 0"),
	"core/changed/a.go": repoGoFunc("changed", "Changed", "1 + 0"),
}

func repositoryOutcome(call int, opt gate.TestOption) (gate.TestReport, bool) {
	if opt.Skip != "" {
		return gate.TestReport{Runner: opt.Runner, Completed: true}, false
	}
	rep := gate.TestReport{Runner: opt.Runner, Selected: caseIDs(opt), Completed: true}
	for _, id := range rep.Selected {
		if call == 1 && id == repoChangedCase {
			rep.Failed = append(rep.Failed, gate.TestFailure{ID: id, Test: "TestChanged", Excerpt: "changed package failed"})
		} else {
			rep.Passed = append(rep.Passed, id)
		}
	}
	return rep, false
}

// The fixture is a module with one test per package under core/, gated by the repository definition.
func repositoryGateFixture(t *testing.T, g *graphGate) *fixture {
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{
		"go.mod":                 "module example.org/project\n",
		"theora.gate.json":       repositoryGate(t),
		"web/package-lock.json":  "{}\n",
		"core/changed/a.go":      repoGoFunc("changed", "Changed", "1"),
		"core/changed/a_test.go": repoGoTest("changed", "Changed"),
		"core/quiet/a.go":        repoGoFunc("quiet", "Quiet", "1"),
		"core/quiet/a_test.go":   repoGoTest("quiet", "Quiet"),
	})
	f.moveMain(f.base)
	f.deps.Gate, f.e.deps.Gate = g, g
	return f
}

// goSelection is the Go entry's selection in one gate call.
func goSelection(t *testing.T, calls []gate.Options, call int) string {
	t.Helper()
	if call >= len(calls) {
		t.Fatalf("gate calls = %d, want more than %d", len(calls), call)
	}
	return selection(calls[call].Tests)[0]
}

func caseRepositoryGateRounds(t *testing.T) {
	for _, mode := range []string{"same", "root", "flags", "saved"} {
		bubble := func(t *testing.T) { checkPreparedGateReuse(t, mode) }
		t.Run("prepared_"+mode, func(t *testing.T) { synctest.Test(t, bubble) })
	}
	t.Run("rounds", caseRepositoryGateRoundsLeaf)
}

func caseRepositoryGateRoundsLeaf(t *testing.T) { synctest.Test(t, bubbleCaseRepositoryGateRoundsLeaf) }

func bubbleCaseRepositoryGateRoundsLeaf(t *testing.T) {
	g := &graphGate{outcome: repositoryOutcome}
	f := repositoryGateFixture(t, g)
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("write_file", map[string]any{"path": "core/quiet/a.go", "content": repoFirstEdit["core/quiet/a.go"]}),
				toolCall("write_file", map[string]any{"path": "core/changed/a.go", "content": repoFirstEdit["core/changed/a.go"]}),
				toolCall("submit", map[string]any{"summary": "first", "tests_run": []string{}})), nil
		}
		requireText(t, requestText(req), "test runner failed", "tests failed in call 1")
		return writeSubmit("core/changed/a.go", repoGoFunc("changed", "Changed", "2")), nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(requestText(req), "reused gate run") {
			t.Error("a gate skip audit reached the reviewer packet")
		}
		return passPacketReview(req), nil
	})
	f.done()
	if len(g.calls) != 2 {
		t.Fatalf("gate calls = %d; %s", len(g.calls), f.runSummary())
	}
	if first, second := goSelection(t, g.calls, 0), goSelection(t, g.calls, 1); first != repoBothCases || second != repoChangedCase {
		t.Fatalf("go selections = %q, %q", first, second)
	}
	// Passed commands read prior..candidate; e2e and uicheck never ran, so they read base..candidate.
	if before, after := commandInput(t, g.calls[1], 0), commandInput(t, g.calls[1], 6); !reflect.DeepEqual(before, []string{"core/changed/a.go"}) ||
		!reflect.DeepEqual(after, []string{"core/changed/a.go", "core/quiet/a.go"}) {
		t.Fatalf("second gate inputs: build=%q e2e=%q", before, after)
	}
	rows := runsAt(f.runs("T-1"), "gate")
	if len(rows) != 2 || rows[0].Failure != graph.GateFailed || rows[1].Status != "succeeded" {
		t.Fatal("gate rounds", rows)
	}
	checkRepositorySkipAudit(t, f, rows)
}

func checkRepositorySkipAudit(t *testing.T, f *fixture, rows []store.Run) {
	t.Helper()
	var result struct{ Skipped *gateSkipRecord }
	designOK(t, json.Unmarshal([]byte(rows[1].Result), &result))
	wantSkip := &gateSkipRecord{GateRun: rows[0].ID, Diff: rows[0].CandidateCommit + ".." + rows[1].CandidateCommit}
	for i, argv := range repositoryDefinition(t).CommandArgvs() {
		r := "prior..candidate"
		if i >= 6 {
			r = "base..candidate"
		}
		wantSkip.Commands = append(wantSkip.Commands, gateSkipCommand{Argv: argv, Range: r})
	}
	// The Go entry failed in the first call, which stopped before reaching the other entries.
	wantSkip.Commands = append(wantSkip.Commands,
		gateSkipCommand{Argv: []string{"go"}, Range: "prior..candidate", Units: 1},
		gateSkipCommand{Argv: []string{"node-test"}, Range: "base..candidate"},
		gateSkipCommand{Argv: []string{"vitest"}, Range: "base..candidate"},
		gateSkipCommand{Argv: []string{"vitest"}, Range: "base..candidate"})
	if !reflect.DeepEqual(result.Skipped, wantSkip) {
		t.Fatalf("skip audit=%+v want=%+v", result.Skipped, wantSkip)
	}
	requireText(t, rows[1].Result, fmt.Sprintf("reused gate run %d (%s..%s)", rows[0].ID, rows[0].CandidateCommit, rows[1].CandidateCommit))
}

func checkPreparedGateReuse(t *testing.T, mode string) {
	g := &graphGate{outcome: repositoryOutcome}
	f := repositoryGateFixture(t, g)
	a := f.e.newAttempt(f.task("T-1"), nil)
	a.worktree, a.base, a.runID = f.dir, f.base, 1
	a.candidate = f.commit(repoFirstEdit)
	if _, _, _, err := f.e.runGate(f.ctx, a, f.dir, a.base, nil, true, nil); err == nil {
		t.Fatal("first gate must fail")
	}
	a.candidate = f.commit(map[string]string{"core/changed/a.go": repoGoFunc("changed", "Changed", "2")})
	if mode == "flags" || mode == "saved" {
		checkGoDefaults(t, writeGoDefaults(t, "-tags=changed", mode == "saved"), "-tags=changed")
	}
	root := f.dir
	if mode == "root" {
		root = t.TempDir() + "/other"
		if err := f.git.AddWorktree(f.ctx, root, "", a.candidate); err != nil {
			t.Fatal(err)
		}
	}
	_, skipped, _, err := f.e.runGate(f.ctx, a, root, a.base, nil, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := repoChangedCase
	if mode != "same" {
		want = repoBothCases
	}
	if got := goSelection(t, g.calls, 1); got != want || (skipped != nil) != (mode == "same") {
		t.Fatalf("prepared reuse: selected=%q skipped=%+v", got, skipped)
	}
}

func caseRepositoryGateBoundaries(t *testing.T) {
	for _, mode := range []string{"base", "non_go", "merged", "new_attempt", "restart", "new_check"} {
		bubble := func(t *testing.T) { checkRepositoryGateBoundary(t, mode) }
		t.Run(mode, func(t *testing.T) { synctest.Test(t, bubble) })
	}
}

func checkRepositoryGateBoundary(t *testing.T, mode string) {
	g := &graphGate{outcome: repositoryOutcome}
	f := repositoryGateFixture(t, g)
	a := f.e.newAttempt(f.task("T-1"), nil)
	a.task.Attempt = 1
	a.worktree, a.base, a.round = f.dir, f.base, 1
	a.candidate = f.commit(repoFirstEdit)
	if err := recordedRepositoryGate(f, a, false); failure(err) != graph.GateFailed {
		t.Fatal("first gate must fail", err)
	}
	first := a.priorGate
	if mode == "base" {
		f.resetHead(f.base)
		a.base = f.commit(map[string]string{"external.go": "package project\n"})
		f.resetHead(a.candidate)
	}
	files := map[string]string{"core/changed/a.go": repoGoFunc("changed", "Changed", "2")}
	if mode == "non_go" {
		files["input.json"] = "{}\n"
	}
	if mode == "new_check" {
		// A changed Task check changes only the candidate checks, never the gate's case reuse.
		a.task.Checks = [][]string{{"go", "test", "./core/quiet", "-run=TestRequired", "-timeout=0"}}
	}
	a.candidate, a.round = f.commit(files), 2
	if mode == "new_attempt" || mode == "restart" {
		if mode == "restart" {
			f.e = New(f.deps)
		}
		next := f.e.newAttempt(a.task, nil)
		if mode == "new_attempt" {
			next.task.Attempt++
		}
		next.worktree, next.base, next.candidate, next.round = a.worktree, a.base, a.candidate, 2
		a = next
	}
	if err := recordedRepositoryGate(f, a, mode == "merged"); err != nil {
		t.Fatal(err)
	}
	want := repoBothCases
	// Non-Go edits and changed Task checks still reuse prior candidate gate results.
	if mode == "new_check" || mode == "non_go" {
		want = repoChangedCase
	}
	if got := goSelection(t, g.calls, 1); got != want {
		t.Fatalf("unsafe reuse at %s: %q %s", mode, got, a.gateOutput)
	}
	if mode == "merged" && a.priorGate != first {
		t.Fatal("merged gate changed candidate memory")
	}
}

func isolateGoDefaults(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(name, home)
	}
	t.Setenv("GOFLAGS", "")
}

func writeGoDefaults(t *testing.T, flags string, saved bool) string {
	if !saved {
		t.Setenv("GOFLAGS", flags)
		return ""
	}
	isolateGoDefaults(t)
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(dir, "go", "env")
	if err := os.MkdirAll(filepath.Dir(settings), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte("GOFLAGS="+flags+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return settings
}

func checkGoDefaults(t *testing.T, settings, flags string) {
	if settings == "" {
		requireText(t, strings.Join(gate.Environment(nil), "\n"), "GOFLAGS="+flags)
		return
	}
	data, err := os.ReadFile(settings)
	if err != nil || string(data) != "GOFLAGS="+flags+"\n" || os.Getenv("GOFLAGS") != "" {
		t.Fatal("saved defaults or environment changed", string(data), err)
	}
}

func recordedRepositoryGate(f *fixture, a *attemptState, merged bool) error {
	if err := f.e.openStage(f.ctx, a, "gate"); err != nil {
		return err
	}
	err := f.e.gate(f.ctx, a, f.dir, a.base, merged)
	if closeErr := f.e.closeStage(f.ctx, a, err, ""); closeErr != nil {
		return closeErr
	}
	return err
}
