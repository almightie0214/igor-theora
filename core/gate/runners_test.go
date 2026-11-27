package gate

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestStructuredRunners(t *testing.T) {
	t.Run("stage_order_and_skip", checkRunnerStageOrder)
	t.Run("go_runner", checkGoStructuredRunner)
	t.Run("vitest_runner", checkVitestStructuredRunner)
	t.Run("node_test_runner", checkNodeTestStructuredRunner)
	t.Run("pytest_runner", checkPytestStructuredRunner)
	t.Run("interruption_and_idle", checkRunnerInterruption)
	t.Run("cache_isolation", checkRunnerCacheIsolation)
}

func writeTestFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func mustPassSingleTest(t *testing.T, dir string, opt TestOption, wantPassed []string) *TestReport {
	t.Helper()
	rep, err := Run(context.Background(), dir, nil, Options{TempDir: t.TempDir(), Tests: []TestOption{opt}})
	if err != nil || !rep.Passed || len(rep.Commands) != 1 {
		t.Fatalf("%s pass run: report=%+v err=%v", opt.Runner, rep, err)
	}
	tr := rep.Commands[0].TestReport
	if tr == nil || !tr.Completed || tr.PreTestError || len(tr.Failed) != 0 {
		t.Fatalf("%s pass TestReport = %+v", opt.Runner, tr)
	}
	if wantPassed != nil && !reflect.DeepEqual(tr.Passed, wantPassed) {
		t.Fatalf("%s Passed = %v; want %v", opt.Runner, tr.Passed, wantPassed)
	}
	return tr
}

func mustFailSingleTest(t *testing.T, dir string, opt TestOption, wantCompleted, wantPreError bool) (Report, *TestReport) {
	t.Helper()
	rep, err := Run(context.Background(), dir, nil, Options{TempDir: t.TempDir(), Tests: []TestOption{opt}})
	if err == nil || rep.Passed || len(rep.Commands) != 1 {
		t.Fatalf("%s expected failure: report=%+v err=%v", opt.Runner, rep, err)
	}
	tr := rep.Commands[0].TestReport
	if tr == nil || tr.Completed != wantCompleted || tr.PreTestError != wantPreError {
		t.Fatalf("%s TestReport = %+v; want Completed=%v PreTestError=%v", opt.Runner, tr, wantCompleted, wantPreError)
	}
	return rep, tr
}

func assertFailureTestItems(t *testing.T, rep Report, wantCount int) []FailureItem {
	t.Helper()
	items := FailureItems(rep)
	if len(items) != wantCount {
		t.Fatalf("FailureItems = %+v; want %d", items, wantCount)
	}
	for _, it := range items {
		if it.Kind != FailureTest || it.TestKey == "" || it.LoopKey == "" {
			t.Fatalf("invalid FailureTest item: %+v", it)
		}
	}
	return items
}

func checkRunnerStageOrder(t *testing.T) {
	dir, cacheRoot := t.TempDir(), filepath.Join(t.TempDir(), "prepare-cache")
	writeTestFiles(t, dir, map[string]string{
		"lock.txt": "v1",
		"tests/order.test.mjs": `import assert from 'node:assert/strict';
import fs from 'node:fs';
import test from 'node:test';
test('sees generated file', () => {
  assert.equal(fs.readFileSync('gen/built.txt', 'utf8'), 'from-pre');
  assert.equal(fs.readFileSync('deps/prep.txt', 'utf8'), 'from-prep');
});
test('always fails', () => { assert.equal(1, 2); });
`,
	})
	commands := [][]string{
		childArgs("mark", "after.log", "post", "0"),
		childArgs("write-file", "gen/built.txt", "from-pre", "0"),
	}
	var doneSteps []struct{ step, steps int }
	opts := Options{
		TempDir:         t.TempDir(),
		PrepareCacheDir: cacheRoot,
		Prepare: []PrepareOption{{
			Argv:    childArgs("write-file", "deps/prep.txt", "from-prep", "0"),
			Keys:    []string{"lock.txt"},
			Outputs: []string{"deps"},
		}},
		CommandOptions: []CommandOptions{{AfterTests: true}, {AfterTests: false}},
		Tests: []TestOption{
			{Runner: "node-test", Cases: []TestCase{{ID: "tests/order.test.mjs::sees generated file", File: "tests/order.test.mjs", Name: "sees generated file"}}},
			{Runner: "go", Skip: "no affected tests"},
		},
		Observe: func(p Progress) {
			if p.Result != nil {
				doneSteps = append(doneSteps, struct{ step, steps int }{p.Step, p.Steps})
			}
		},
	}
	report, err := Run(context.Background(), dir, commands, opts)
	if err != nil || !report.Passed || len(report.Commands) != 5 {
		t.Fatalf("stage order run: report=%+v err=%v", report, err)
	}
	wantSteps := []struct{ step, steps int }{{1, 5}, {2, 5}, {3, 5}, {4, 5}, {5, 5}}
	if !reflect.DeepEqual(doneSteps, wantSteps) {
		t.Fatalf("progress steps = %+v; want %+v", doneSteps, wantSteps)
	}
	assertStageOrderMetadata(t, report)
	assertFileContent(t, filepath.Join(dir, "after.log"), "post\n")

	if err := os.Remove(filepath.Join(dir, "after.log")); err != nil {
		t.Fatal(err)
	}
	opts.Observe = nil
	opts.Tests = []TestOption{{Runner: "node-test", Cases: []TestCase{{ID: "tests/order.test.mjs::always fails", File: "tests/order.test.mjs", Name: "always fails"}}}}
	failReport, failErr := Run(context.Background(), dir, commands, opts)
	if failErr == nil || failReport.Passed || len(failReport.Commands) != 3 {
		t.Fatalf("expected stop on test failure: report=%+v err=%v", failReport, failErr)
	}
	assertPathAbsent(t, filepath.Join(dir, "after.log"))
}

func assertStageOrderMetadata(t *testing.T, report Report) {
	t.Helper()
	wantStages := []string{"prepare", "", "test", "test", ""}
	wantDefIdx := []int{-1, 1, -1, -1, 0}
	for i, cmd := range report.Commands {
		if cmd.Stage != wantStages[i] || cmd.DefinitionIndex != wantDefIdx[i] {
			t.Fatalf("cmd[%d] stage=%q defIdx=%d; want stage=%q defIdx=%d", i, cmd.Stage, cmd.DefinitionIndex, wantStages[i], wantDefIdx[i])
		}
	}
	if skip := report.Commands[3]; skip.Skipped != "no affected tests" || skip.TestReport == nil || !skip.TestReport.Completed {
		t.Fatalf("skipped test result = %+v", skip)
	}
}

func checkGoStructuredRunner(t *testing.T) {
	dir := t.TempDir()
	longCases, longTestBody := buildLargeGoTestFixture(220)
	writeTestFiles(t, dir, map[string]string{
		"go.mod": "module example.org/demo\n\ngo 1.26\n",
		"pkg1/a_test.go": `package pkg1
import "testing"
func TestShared(t *testing.T) {}
func TestTable(t *testing.T) {
	t.Run("subA", func(t *testing.T) {})
	t.Run("subB", func(t *testing.T) { t.Fatal("subB failed reason") })
}
func TestFail(t *testing.T) { t.Fatal("boom-123 at 12:34:56") }
`,
		"pkg2/b_test.go": `package pkg2
import "testing"
func TestShared(t *testing.T) { t.Fatal("unselected pkg2 TestShared ran") }
func FuzzShared(f *testing.F) { f.Fuzz(func(t *testing.T, _ string) { t.Fatal("unselected fuzz ran") }) }
func TestOnly2(t *testing.T) {}
`,
		"pkg3/many_test.go": longTestBody,
	})
	checkGoSelectionAndBatching(t, dir, longCases)
	checkGoAllAndSingleAuthority(t, dir)
	checkGoPreTestErrors(t)
}

func buildLargeGoTestFixture(count int) ([]TestCase, string) {
	var b strings.Builder
	b.WriteString("package pkg3\nimport \"testing\"\n")
	cases := make([]TestCase, 0, count)
	for i := range count {
		name := fmt.Sprintf("TestLongBatchCaseName_%04d_%s", i, strings.Repeat("X", 80))
		fmt.Fprintf(&b, "func %s(t *testing.T) {}\n", name)
		cases = append(cases, TestCase{ID: "pkg3::" + name, File: "pkg3/many_test.go", Name: name})
	}
	return cases, b.String()
}

func checkGoSelectionAndBatching(t *testing.T, dir string, longCases []TestCase) {
	selected := []TestCase{
		{ID: "pkg1::TestShared", File: "pkg1/a_test.go", Name: "TestShared"},
		{ID: "pkg1::TestTable/subA", File: "pkg1/a_test.go", Name: "TestTable/subA"},
		{ID: "pkg2::TestOnly2", File: "pkg2/b_test.go", Name: "TestOnly2"},
	}
	batches, err := planGoTestBatches(dir, dir, TestOption{Runner: "go", Cases: selected})
	if err != nil || len(batches) < 3 {
		t.Fatalf("expected collision + subtest batch split (>=3), got %+v err=%v", batches, err)
	}
	mustPassSingleTest(t, dir, TestOption{Runner: "go", Cases: selected}, []string{"pkg1::TestShared", "pkg1::TestTable/subA", "pkg2::TestOnly2"})

	longBatches, err := planGoTestBatches(dir, dir, TestOption{Runner: "go", Cases: longCases})
	if err != nil || len(longBatches) < 2 {
		t.Fatalf("expected >16 KiB -run batch split (>=2), got %d err=%v", len(longBatches), err)
	}
	for _, b := range longBatches {
		if len(b.runPattern) > maxGoRunRegexBytes {
			t.Fatalf("batch -run exceeded 16 KiB: %d bytes", len(b.runPattern))
		}
	}
	tr := mustPassSingleTest(t, dir, TestOption{Runner: "go", Cases: longCases}, nil)
	if len(tr.Passed) != len(longCases) {
		t.Fatalf("go >16KiB passed=%d want=%d", len(tr.Passed), len(longCases))
	}
}

func checkGoAllAndSingleAuthority(t *testing.T, dir string) {
	mustPassSingleTest(t, dir, TestOption{Runner: "go", All: true, Include: []string{"pkg3/**"}}, nil)
	failCases := []TestCase{
		{ID: "pkg1::TestShared", File: "pkg1/a_test.go", Name: "TestShared"},
		{ID: "pkg1::TestFail", File: "pkg1/a_test.go", Name: "TestFail"},
		{ID: "pkg1::TestTable/subB", File: "pkg1/a_test.go", Name: "TestTable/subB"},
	}
	failRep, tr := mustFailSingleTest(t, dir, TestOption{Runner: "go", Cases: failCases}, true, false)
	if !reflect.DeepEqual(tr.Passed, []string{"pkg1::TestShared"}) || len(tr.Failed) != 2 {
		t.Fatalf("go failure TestReport = %+v", tr)
	}
	items := assertFailureTestItems(t, failRep, 2)
	for _, it := range items {
		if it.Package != "example.org/demo/pkg1" {
			t.Fatalf("unexpected FailureTest package: %+v", it)
		}
	}
}

func checkGoPreTestErrors(t *testing.T) {
	for _, tc := range []struct {
		name     string
		files    map[string]string
		opt      TestOption
		wantKind string
	}{
		{
			name:     "invalid_go_flag",
			files:    map[string]string{"go.mod": "module example.org/err\n\ngo 1.26\n", "a_test.go": "package err\nimport \"testing\"\nfunc TestOK(t *testing.T) {}\n"},
			opt:      TestOption{Runner: "go", Args: []string{"-mod=bogus"}, Cases: []TestCase{{ID: ".::TestOK", File: "a_test.go", Name: "TestOK"}}},
			wantKind: FailureCommand,
		},
		{
			name:     "invalid_test_flag",
			files:    map[string]string{"go.mod": "module example.org/err\n\ngo 1.26\n", "a_test.go": "package err\nimport \"testing\"\nfunc TestOK(t *testing.T) {}\n"},
			opt:      TestOption{Runner: "go", Args: []string{"-nonexistent-flag"}, Cases: []TestCase{{ID: ".::TestOK", File: "a_test.go", Name: "TestOK"}}},
			wantKind: FailureGoPackage,
		},
		{
			name:     "compile_error",
			files:    map[string]string{"go.mod": "module example.org/err\n\ngo 1.26\n", "a_test.go": "package err\nimport \"testing\"\nfunc TestOK(t *testing.T) { _ = undefinedSymbol }\n"},
			opt:      TestOption{Runner: "go", Cases: []TestCase{{ID: ".::TestOK", File: "a_test.go", Name: "TestOK"}}},
			wantKind: FailureGoPackage,
		},
		{
			name:     "testmain_nonzero_after_pass",
			files:    map[string]string{"go.mod": "module example.org/err\n\ngo 1.26\n", "a_test.go": "package err\nimport (\"os\"; \"testing\")\nfunc TestMain(m *testing.M) { _ = m.Run(); os.Exit(2) }\nfunc TestOK(t *testing.T) {}\n"},
			opt:      TestOption{Runner: "go", Cases: []TestCase{{ID: ".::TestOK", File: "a_test.go", Name: "TestOK"}}},
			wantKind: FailureGoPackage,
		},
		{
			name:     "early_os_exit_zero",
			files:    map[string]string{"go.mod": "module example.org/err\n\ngo 1.26\n", "a_test.go": "package err\nimport (\"fmt\"; \"os\"; \"testing\")\nfunc TestMain(m *testing.M) { fmt.Println(\"PASS\"); os.Exit(0) }\nfunc TestEarly(t *testing.T) {}\n"},
			opt:      TestOption{Runner: "go", Cases: []TestCase{{ID: ".::TestEarly", File: "a_test.go", Name: "TestEarly"}}},
			wantKind: FailureCommand,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTestFiles(t, dir, tc.files)
			rep, _ := mustFailSingleTest(t, dir, tc.opt, false, true)
			items := FailureItems(rep)
			if len(items) == 0 || items[0].Kind != tc.wantKind {
				t.Fatalf("%s: FailureItems = %+v; want kind %q", tc.name, items, tc.wantKind)
			}
			for _, it := range items {
				if it.Kind == FailureGoTest {
					t.Fatalf("%s: unexpected FailureGoTest in %+v", tc.name, items)
				}
			}
		})
	}
}

const vitestNodeShimSource = `import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

export function parseCLI(argv) {
  const options = {};
  const list = argv.slice(2);
  for (let i = 0; i < list.length; i++) {
    const a = list[i];
    if (a === '--configLoader') { options.configLoader = list[++i]; continue; }
    if (a === '--silent') { options.silent = true; continue; }
    throw new Error('Unknown option: ' + a);
  }
  return { filter: [], options };
}

function walkTests(dir, out = []) {
  for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
    if (e.name === 'node_modules' || e.name.startsWith('.')) continue;
    const full = path.join(dir, e.name);
    if (e.isDirectory()) walkTests(full, out);
    else if (e.name.endsWith('.test.mjs')) out.push(full);
  }
  return out.sort();
}

export async function startVitest(_mode, filters, testOpts, viteOverrides) {
  const cwd = process.cwd();
  const cacheDir = viteOverrides?.cacheDir || path.join(cwd, 'node_modules', '.vite');
  fs.mkdirSync(cacheDir, { recursive: true });
  fs.writeFileSync(path.join(cacheDir, 'vitest.stamp'), 'ok', 'utf8');
  process.stdout.write('VITEST_CACHE_DIR=' + cacheDir + '\n');
  const reporters = (testOpts.reporters || []).filter(r => r && typeof r === 'object');
  let files = filters.length > 0 ? filters.map(f => path.resolve(cwd, f)) : walkTests(cwd);
  if (filters.length === 0 && testOpts.exclude?.length > 0) {
    files = files.filter(f => !testOpts.exclude.some(ex => path.relative(cwd, f).replace(/\\/g, '/').includes(ex.replace(/\*/g, ''))));
  }
  const pattern = testOpts.testNamePattern ? new RegExp(testOpts.testNamePattern) : null;
  for (const file of files) {
    const modErrors = [];
    const mod = { moduleId: file, errors: () => modErrors };
    let spec;
    try {
      spec = await import(pathToFileURL(file).href + '?v=' + Math.random());
    } catch (err) {
      modErrors.push(err);
      process.exitCode = 1;
      for (const r of reporters) r.onTestModuleEnd?.(mod);
      continue;
    }
    for (const tc of spec.cases || []) {
      const fullTitle = tc.titlePath.join(' > ');
      if (pattern && !pattern.test(fullTitle)) continue;
      let outcome = { state: 'passed', errors: [] };
      const item = { module: mod, titlePath: tc.titlePath, name: tc.titlePath[tc.titlePath.length - 1], result: () => outcome };
      for (const r of reporters) r.onTestCaseReady?.(item);
      try { await tc.fn(); } catch (err) { outcome = { state: 'failed', errors: [err] }; process.exitCode = 1; }
      for (const r of reporters) r.onTestCaseResult?.(item);
    }
    if (typeof spec.afterAll === 'function') {
      try { await spec.afterAll(); } catch (err) { modErrors.push(err); process.exitCode = 1; }
    }
    for (const r of reporters) r.onTestModuleEnd?.(mod);
  }
  for (const r of reporters) r.onTestRunEnd?.([], []);
  return { async close() {} };
}
`

func vitestShimFiles() map[string]string {
	return map[string]string{
		"package.json":                     `{"type":"module"}`,
		"node_modules/vitest/package.json": `{"name":"vitest","type":"module","exports":{"./node":"./node.mjs"}}`,
		"node_modules/vitest/node.mjs":     vitestNodeShimSource,
	}
}

func checkVitestStructuredRunner(t *testing.T) {
	dir := t.TempDir()
	files := vitestShimFiles()
	files["src/app.test.mjs"] = `export const cases = [
  { titlePath: ['API', 'loads user'], fn: () => {} },
  { titlePath: ['API', 'handles fast mode'], fn: () => {} },
  { titlePath: ['API', 'handles slow mode'], fn: () => {} },
  { titlePath: ['API', 'ignored'], fn: () => { throw new Error('must not run'); } },
];`
	files["src/dyn.test.mjs"] = `export const cases = [{ titlePath: ['Dyn', 'one'], fn: () => {} }, { titlePath: ['Dyn', 'two'], fn: () => {} }];`
	files["src/fail.test.mjs"] = `export const cases = [{ titlePath: ['FailSuite', 'passes'], fn: () => {} }, { titlePath: ['FailSuite', 'breaks'], fn: () => { throw new Error('expected 1 got 2'); } }];`
	files["src/syntax.test.mjs"] = `export const broken = {{{`
	files["src/afterall.test.mjs"] = `export const cases = [{ titlePath: ['S', 'ok'], fn: () => {} }]; export function afterAll() { throw new Error('afterAll boom'); }`
	files["src/exit0.test.mjs"] = `export const cases = [{ titlePath: ['S', 'early'], fn: () => { process.exit(0); } }];`
	writeTestFiles(t, dir, files)

	selected := []TestCase{
		{ID: "src/app.test.mjs::API > loads user", File: "src/app.test.mjs", Name: "API > loads user"},
		{ID: "src/app.test.mjs::re:^API > handles .* mode$", File: "src/app.test.mjs", Name: "re:^API > handles .* mode$"},
		{ID: "src/dyn.test.mjs::*", File: "src/dyn.test.mjs", Name: "*"},
	}
	mustPassSingleTest(t, dir, TestOption{Runner: "vitest", Args: []string{"--configLoader", "native"}, Cases: selected}, []string{
		"src/app.test.mjs::API > loads user", "src/app.test.mjs::re:^API > handles .* mode$", "src/dyn.test.mjs::*",
	})
	mustPassSingleTest(t, dir, TestOption{Runner: "vitest", All: true, Exclude: []string{"app.test.mjs", "fail.test.mjs", "syntax.test.mjs", "afterall.test.mjs", "exit0.test.mjs"}}, []string{
		"src/dyn.test.mjs::Dyn > one", "src/dyn.test.mjs::Dyn > two",
	})
	failRep, ftr := mustFailSingleTest(t, dir, TestOption{Runner: "vitest", Cases: []TestCase{
		{ID: "src/fail.test.mjs::FailSuite > passes", File: "src/fail.test.mjs", Name: "FailSuite > passes"},
		{ID: "src/fail.test.mjs::FailSuite > breaks", File: "src/fail.test.mjs", Name: "FailSuite > breaks"},
	}}, true, false)
	if !reflect.DeepEqual(ftr.Passed, []string{"src/fail.test.mjs::FailSuite > passes"}) || len(ftr.Failed) != 1 || !strings.Contains(ftr.Failed[0].Excerpt, "expected 1 got 2") {
		t.Fatalf("vitest failure report = %+v", ftr)
	}
	assertFailureTestItems(t, failRep, 1)
	for _, tc := range []struct {
		name string
		opt  TestOption
	}{
		{"invalid_flag", TestOption{Runner: "vitest", Args: []string{"--bad-vitest-flag"}, Cases: []TestCase{{ID: "src/dyn.test.mjs::*", File: "src/dyn.test.mjs", Name: "*"}}}},
		{"syntax_error", TestOption{Runner: "vitest", Cases: []TestCase{{ID: "src/syntax.test.mjs::*", File: "src/syntax.test.mjs", Name: "*"}}}},
		{"afterall_error", TestOption{Runner: "vitest", Cases: []TestCase{{ID: "src/afterall.test.mjs::S > ok", File: "src/afterall.test.mjs", Name: "S > ok"}}}},
		{"early_exit_zero", TestOption{Runner: "vitest", Cases: []TestCase{{ID: "src/exit0.test.mjs::S > early", File: "src/exit0.test.mjs", Name: "S > early"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) { mustFailSingleTest(t, dir, tc.opt, false, true) })
	}
}

func checkNodeTestStructuredRunner(t *testing.T) {
	dir := t.TempDir()
	writeTestFiles(t, dir, map[string]string{
		"scripts/app.test.mjs": `import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
describe('Suite', () => {
  it('loads', () => { assert.equal(1, 1); });
  it('handles fast mode', () => {});
  it('handles slow mode', () => {});
  it('ignored', () => { throw new Error('must not run'); });
});`,
		"scripts/wild.test.mjs":     `import test from 'node:test'; test('w1', () => {}); test('w2', () => {});`,
		"scripts/fail.test.mjs":     `import assert from 'node:assert/strict'; import test from 'node:test'; test('ok', () => {}); test('bad', () => { assert.equal('a', 'b'); });`,
		"scripts/syntax.test.mjs":   `export const x = {{{`,
		"scripts/afterall.test.mjs": `import { describe, it, after } from 'node:test'; describe('S', () => { after(() => { throw new Error('after boom'); }); it('ok', () => {}); });`,
		"scripts/exit0.test.mjs":    `import test from 'node:test'; test('early', () => { process.exit(0); });`,
		"scripts/midcrash.test.mjs": `import assert from 'node:assert/strict'; import test from 'node:test'; test('first', () => { assert.fail('boom1'); }); test('second', () => { process.exit(2); }); test('third', () => {});`,
	})
	selected := []TestCase{
		{ID: "scripts/app.test.mjs::Suite > loads", File: "scripts/app.test.mjs", Name: "Suite > loads"},
		{ID: "scripts/app.test.mjs::re:^Suite > handles .* mode$", File: "scripts/app.test.mjs", Name: "re:^Suite > handles .* mode$"},
		{ID: "scripts/wild.test.mjs::*", File: "scripts/wild.test.mjs", Name: "*"},
	}
	mustPassSingleTest(t, dir, TestOption{Runner: "node-test", Cases: selected}, []string{
		"scripts/app.test.mjs::Suite > loads", "scripts/app.test.mjs::re:^Suite > handles .* mode$", "scripts/wild.test.mjs::*",
	})
	mustPassSingleTest(t, dir, TestOption{Runner: "node-test", All: true, Include: []string{"scripts/wild.test.mjs"}}, []string{
		"scripts/wild.test.mjs::w1", "scripts/wild.test.mjs::w2",
	})
	failRep, _ := mustFailSingleTest(t, dir, TestOption{Runner: "node-test", Cases: []TestCase{
		{ID: "scripts/fail.test.mjs::ok", File: "scripts/fail.test.mjs", Name: "ok"},
		{ID: "scripts/fail.test.mjs::bad", File: "scripts/fail.test.mjs", Name: "bad"},
	}}, true, false)
	assertFailureTestItems(t, failRep, 1)

	for _, tc := range []struct {
		name         string
		opt          TestOption
		wantPreError bool
	}{
		{"invalid_flag", TestOption{Runner: "node-test", Args: []string{"--bad-node-flag"}, Cases: []TestCase{{ID: "scripts/wild.test.mjs::*", File: "scripts/wild.test.mjs", Name: "*"}}}, true},
		{"syntax_error", TestOption{Runner: "node-test", Cases: []TestCase{{ID: "scripts/syntax.test.mjs::*", File: "scripts/syntax.test.mjs", Name: "*"}}}, true},
		{"after_hook_error", TestOption{Runner: "node-test", Cases: []TestCase{{ID: "scripts/afterall.test.mjs::S > ok", File: "scripts/afterall.test.mjs", Name: "S > ok"}}}, true},
		{"early_exit_zero", TestOption{Runner: "node-test", Cases: []TestCase{{ID: "scripts/exit0.test.mjs::early", File: "scripts/exit0.test.mjs", Name: "early"}}}, true},
		{"mid_crash_after_failure", TestOption{Runner: "node-test", Cases: []TestCase{
			{ID: "scripts/midcrash.test.mjs::first", File: "scripts/midcrash.test.mjs", Name: "first"},
			{ID: "scripts/midcrash.test.mjs::second", File: "scripts/midcrash.test.mjs", Name: "second"},
			{ID: "scripts/midcrash.test.mjs::third", File: "scripts/midcrash.test.mjs", Name: "third"},
		}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) { mustFailSingleTest(t, dir, tc.opt, false, tc.wantPreError) })
	}
}

const pytestShimSource = `import importlib, importlib.util, inspect, os, sys, traceback

class _PM:
    def __init__(self): self.plugins = []
    def register(self, p, name=""): self.plugins.append(p)
    def call(self, hook, **kw):
        for p in self.plugins:
            fn = getattr(p, hook, None)
            if fn is not None: fn(**kw)

class _Item:
    def __init__(self, nodeid, fn, args=()):
        self.nodeid, self.fn, self.args = nodeid, fn, args

class _Rep:
    def __init__(self, nodeid, when, failed, longreprtext=""):
        self.nodeid, self.when, self.failed, self.longreprtext = nodeid, when, failed, longreprtext

class _Cfg:
    def __init__(self, pm):
        self.pluginmanager = pm
        self.hook = type("H", (), {"pytest_deselected": lambda self, items: None})()

def main():
    args = sys.argv[1:]
    cache_dir, plugins, targets = ".pytest_cache", [], []
    i = 0
    while i < len(args):
        a = args[i]
        if a == "-o":
            k, _, v = args[i+1].partition("=")
            if k == "cache_dir": cache_dir = v
            i += 2
        elif a == "-p":
            plugins.append(args[i+1]); i += 2
        elif a in ("-q", "-v", "-s"):
            i += 1
        elif a.startswith("-"):
            sys.stderr.write(f"ERROR: unrecognized arguments: {a}\n")
            return 4
        else:
            targets.append(a); i += 1
    os.makedirs(cache_dir, exist_ok=True)
    with open(os.path.join(cache_dir, "pytest.stamp"), "w", encoding="utf-8") as fh:
        fh.write("ok")
    sys.stdout.write("PYTEST_CACHE_DIR=" + os.path.abspath(cache_dir) + "\n")
    pm = _PM()
    cfg = _Cfg(pm)
    for name in plugins:
        mod = importlib.import_module(name)
        mod.pytest_configure(cfg)
    if not targets:
        for root, dirs, files in os.walk("."):
            dirs[:] = [d for d in dirs if not d.startswith(".") and d != "__pycache__"]
            for fn in sorted(files):
                if fn.startswith("test_") and fn.endswith(".py"):
                    targets.append(os.path.relpath(os.path.join(root, fn), ".").replace("\\", "/"))
    items, mods, collect_err = [], [], False
    for target in sorted(targets):
        rel = target.replace("\\", "/")
        spec = importlib.util.spec_from_file_location("mod_" + str(len(mods)), os.path.abspath(target))
        mod = importlib.util.module_from_spec(spec)
        try:
            spec.loader.exec_module(mod)
        except Exception:
            collect_err = True
            pm.call("pytest_collectreport", report=_Rep(rel, "collect", True, traceback.format_exc()))
            continue
        mods.append(mod)
        for name, obj in inspect.getmembers(mod):
            if inspect.isfunction(obj) and name.startswith("test_"):
                params = getattr(obj, "_params", None)
                if params:
                    for label, pvals in params:
                        items.append(_Item(f"{rel}::{name}[{label}]", obj, pvals))
                else:
                    items.append(_Item(f"{rel}::{name}", obj))
            elif inspect.isclass(obj) and name.startswith("Test"):
                inst = obj()
                for mname, mobj in inspect.getmembers(inst, predicate=inspect.ismethod):
                    if mname.startswith("test_"):
                        items.append(_Item(f"{rel}::{name}::{mname}", mobj))
    pm.call("pytest_collection_modifyitems", session=None, config=cfg, items=items)
    any_fail = collect_err
    for item in items:
        pm.call("pytest_runtest_logstart", nodeid=item.nodeid, location=None)
        pm.call("pytest_runtest_logreport", report=_Rep(item.nodeid, "setup", False))
        try:
            item.fn(*item.args)
            pm.call("pytest_runtest_logreport", report=_Rep(item.nodeid, "call", False))
        except Exception:
            any_fail = True
            pm.call("pytest_runtest_logreport", report=_Rep(item.nodeid, "call", True, traceback.format_exc()))
        pm.call("pytest_runtest_logreport", report=_Rep(item.nodeid, "teardown", False))
    for mod in mods:
        td = getattr(mod, "teardown_module", None)
        if callable(td):
            try:
                td()
            except Exception:
                any_fail = True
                sys.stderr.write(traceback.format_exc())
    code = 1 if any_fail else 0
    pm.call("pytest_sessionfinish", session=None, exitstatus=code)
    return code

if __name__ == "__main__":
    sys.exit(main())
`

func installPytestVenvShim(t *testing.T, workDir string) {
	t.Helper()
	pythonExe := lookPathWithEnv("python3", nil)
	if pythonExe == "" {
		pythonExe = lookPathWithEnv("python", nil)
	}
	if pythonExe == "" {
		t.Fatal("python interpreter required for pytest shim test")
	}
	shimPath := filepath.Join(workDir, ".venv", "shim_pytest.py")
	writeTestFiles(t, workDir, map[string]string{
		".venv/shim_pytest.py":     pytestShimSource,
		".venv/Scripts/pytest.cmd": fmt.Sprintf("@echo off\r\n\"%s\" \"%s\" %%*\r\n", pythonExe, shimPath),
		".venv/bin/pytest":         fmt.Sprintf("#!/bin/sh\nexec \"%s\" \"%s\" \"$@\"\n", pythonExe, shimPath),
	})
	if runtime.GOOS != "windows" {
		if err := os.Chmod(filepath.Join(workDir, ".venv", "bin", "pytest"), 0755); err != nil {
			t.Fatal(err)
		}
	}
}

func checkPytestStructuredRunner(t *testing.T) {
	dir := t.TempDir()
	installPytestVenvShim(t, dir)
	writeTestFiles(t, dir, map[string]string{
		"tests/test_math.py": `def test_top():
    assert 1 + 1 == 2

def test_param(x):
    assert x > 0
test_param._params = [("1", (1,)), ("2", (2,))]

def test_param_fail(x):
    assert x > 0
test_param_fail._params = [("ok", (1,)), ("bad", (-1,))]

class TestCalc:
    def test_mul(self):
        assert 2 * 3 == 6
    def test_unused(self):
        raise AssertionError("unselected ran")
`,
		"tests/test_ok_only.py":  "def test_only():\n    assert True\n",
		"tests/test_syntax.py":   "def broken(:\n",
		"tests/test_teardown.py": "def test_ok(): pass\ndef teardown_module(): raise RuntimeError('teardown boom')\n",
		"tests/test_exit0.py":    "import os\ndef test_early(): os._exit(0)\n",
	})
	selected := []TestCase{
		{ID: "tests/test_math.py::test_top", File: "tests/test_math.py", Name: "test_top"},
		{ID: "tests/test_math.py::test_param", File: "tests/test_math.py", Name: "test_param"},
		{ID: "tests/test_math.py::TestCalc::test_mul", File: "tests/test_math.py", Name: "TestCalc::test_mul"},
	}
	mustPassSingleTest(t, dir, TestOption{Runner: "pytest", Cases: selected}, []string{
		"tests/test_math.py::TestCalc::test_mul", "tests/test_math.py::test_param", "tests/test_math.py::test_top",
	})
	mustPassSingleTest(t, dir, TestOption{Runner: "pytest", All: true, Include: []string{"tests/test_ok_only.py"}}, []string{"tests/test_ok_only.py::test_only"})

	pfRep, ptr := mustFailSingleTest(t, dir, TestOption{Runner: "pytest", Cases: []TestCase{
		{ID: "tests/test_math.py::test_top", File: "tests/test_math.py", Name: "test_top"},
		{ID: "tests/test_math.py::test_param_fail", File: "tests/test_math.py", Name: "test_param_fail"},
	}}, true, false)
	if !reflect.DeepEqual(ptr.Passed, []string{"tests/test_math.py::test_top"}) || len(ptr.Failed) != 1 || ptr.Failed[0].Test != "tests/test_math.py::test_param_fail[bad]" {
		t.Fatalf("pytest parametrized fail report = %+v", ptr)
	}
	assertFailureTestItems(t, pfRep, 1)

	for _, tc := range []struct {
		name string
		opt  TestOption
	}{
		{"invalid_flag", TestOption{Runner: "pytest", Args: []string{"--bad-pytest-flag"}, Cases: []TestCase{{ID: "tests/test_math.py::test_top", File: "tests/test_math.py", Name: "test_top"}}}},
		{"collect_syntax_error", TestOption{Runner: "pytest", Cases: []TestCase{{ID: "tests/test_syntax.py::test_x", File: "tests/test_syntax.py", Name: "test_x"}}}},
		{"teardown_error_after_pass", TestOption{Runner: "pytest", Cases: []TestCase{{ID: "tests/test_teardown.py::test_ok", File: "tests/test_teardown.py", Name: "test_ok"}}}},
		{"early_os_exit_zero", TestOption{Runner: "pytest", Cases: []TestCase{{ID: "tests/test_exit0.py::test_early", File: "tests/test_exit0.py", Name: "test_early"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) { mustFailSingleTest(t, dir, tc.opt, false, true) })
	}
}

func checkRunnerInterruption(t *testing.T) {
	for _, name := range []string{"THEORA_TEST_INPUT", "THEORA_TEST_EVENTS", "THEORA_UNIT_FILE", "PYTHONDONTWRITEBYTECODE"} {
		for _, entry := range Environment(map[string]string{name: "leaked"}) {
			if strings.HasPrefix(entry, name+"=") {
				t.Fatalf("%s entered gate.Environment allowlist", name)
			}
		}
	}
	t.Run("go_cancel", func(t *testing.T) { checkGoInterruptMode(t, false) })
	t.Run("go_idle", func(t *testing.T) { checkGoInterruptMode(t, true) })
	t.Run("node_test_cancel", func(t *testing.T) { checkNodeTestInterruptMode(t, false) })
	t.Run("node_test_idle", func(t *testing.T) { checkNodeTestInterruptMode(t, true) })
}

func checkGoInterruptMode(t *testing.T, idleMode bool) {
	ctx, cancel := processContext(t)
	defer cancel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	defer context.AfterFunc(ctx, func() { ln.Close() })()

	dir := t.TempDir()
	writeTestFiles(t, dir, map[string]string{
		"go.mod": "module example.org/intr\n\ngo 1.26\n",
		"a_test.go": fmt.Sprintf(`package intr
import ("io"; "net"; "testing")
func Test1Pass(t *testing.T) {}
func Test2Block(t *testing.T) {
	c, err := net.Dial("tcp", %q)
	if err != nil { t.Fatal(err) }
	defer c.Close()
	_, _ = io.Copy(io.Discard, c)
}
`, ln.Addr().String()),
	})
	clock := newTestClock()
	opts := Options{
		TempDir: t.TempDir(),
		Tests: []TestOption{{Runner: "go", Cases: []TestCase{
			{ID: ".::Test1Pass", File: "a_test.go", Name: "Test1Pass"},
			{ID: ".::Test2Block", File: "a_test.go", Name: "Test2Block"},
		}}},
	}
	if idleMode {
		opts.IdleTimeout, opts.Clock = time.Second, clock
	}
	runInterruptAndAssert(t, ctx, cancel, ln, dir, opts, clock, idleMode, ".::Test1Pass", ".::Test2Block")
}

func checkNodeTestInterruptMode(t *testing.T, idleMode bool) {
	ctx, cancel := processContext(t)
	defer cancel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	defer context.AfterFunc(ctx, func() { ln.Close() })()

	host, port, _ := net.SplitHostPort(ln.Addr().String())
	dir := t.TempDir()
	writeTestFiles(t, dir, map[string]string{
		"block.test.mjs": fmt.Sprintf(`import net from 'node:net';
import test from 'node:test';
test('first pass', () => {});
test('second block', () => new Promise(resolve => {
  const sock = net.createConnection({ host: %q, port: %s });
  sock.on('close', resolve);
}));
`, host, port),
	})
	clock := newTestClock()
	opts := Options{
		TempDir: t.TempDir(),
		Tests: []TestOption{{Runner: "node-test", Cases: []TestCase{
			{ID: "block.test.mjs::first pass", File: "block.test.mjs", Name: "first pass"},
			{ID: "block.test.mjs::second block", File: "block.test.mjs", Name: "second block"},
		}}},
	}
	if idleMode {
		opts.IdleTimeout, opts.Clock = time.Second, clock
	}
	runInterruptAndAssert(t, ctx, cancel, ln, dir, opts, clock, idleMode, "block.test.mjs::first pass", "block.test.mjs > second block")
}

func runInterruptAndAssert(t *testing.T, ctx context.Context, cancel context.CancelFunc, ln net.Listener, dir string, opts Options, clock *testClock, idleMode bool, wantPassed, wantUnit string) {
	t.Helper()
	type res struct {
		report Report
		err    error
	}
	done := make(chan res, 1)
	go func() {
		r, e := Run(ctx, dir, nil, opts)
		done <- res{r, e}
		ln.Close()
	}()
	conn, err := ln.Accept()
	if err != nil {
		cancel()
		t.Fatal(errors.Join(err, (<-done).err))
	}
	defer conn.Close()
	if idleMode {
		awaitSignal(t, ctx, clock.calls, "idle timer setup")
		clock.advance(opts.IdleTimeout)
		awaitSignal(t, ctx, clock.wakes, "idle timer wake")()
	} else {
		cancel()
	}
	out := <-done
	if out.err == nil || out.report.Passed || len(out.report.Commands) != 1 {
		t.Fatalf("expected interrupted failure: report=%+v err=%v", out.report, out.err)
	}
	cmd := out.report.Commands[0]
	if cmd.TestReport == nil || cmd.TestReport.Completed || cmd.TestReport.PreTestError {
		t.Fatalf("want Completed=false PreTestError=false, got %+v", cmd.TestReport)
	}
	if !slices.Contains(cmd.TestReport.Passed, wantPassed) {
		t.Fatalf("incremental Passed=%v missing %q", cmd.TestReport.Passed, wantPassed)
	}
	if !slices.Contains(cmd.Units, wantUnit) {
		t.Fatalf("unfinished Units=%v missing %q", cmd.Units, wantUnit)
	}
}

func checkRunnerCacheIsolation(t *testing.T) {
	dir, prepCache, tempDir, seedDir := t.TempDir(), filepath.Join(t.TempDir(), "prepare-cache"), t.TempDir(), t.TempDir()
	writeTestFiles(t, seedDir, vitestShimFiles())
	installPytestVenvShim(t, seedDir)

	copyScript := filepath.Join(t.TempDir(), "seed.mjs")
	writeTestFiles(t, filepath.Dir(copyScript), map[string]string{
		filepath.Base(copyScript): fmt.Sprintf(`import fs from 'node:fs';
fs.cpSync(%q, 'node_modules', { recursive: true });
fs.cpSync(%q, '.venv', { recursive: true });
`, filepath.Join(seedDir, "node_modules"), filepath.Join(seedDir, ".venv")),
	})
	writeTestFiles(t, dir, map[string]string{
		"lock.txt":          "shared-v1",
		"package.json":      `{"type":"module"}`,
		"src/iso.test.mjs":  `export const cases = [{ titlePath: ['Iso', 'ok'], fn: () => {} }];`,
		"tests/test_iso.py": "def test_iso():\n    assert True\n",
	})
	report, err := Run(context.Background(), dir, nil, Options{
		TempDir:         tempDir,
		PrepareCacheDir: prepCache,
		Prepare: []PrepareOption{{
			Argv:    []string{"node", copyScript},
			Keys:    []string{"lock.txt"},
			Outputs: []string{"node_modules", ".venv"},
		}},
		Tests: []TestOption{
			{Runner: "vitest", Cases: []TestCase{{ID: "src/iso.test.mjs::Iso > ok", File: "src/iso.test.mjs", Name: "Iso > ok"}}},
			{Runner: "pytest", Cases: []TestCase{{ID: "tests/test_iso.py::test_iso", File: "tests/test_iso.py", Name: "test_iso"}}},
		},
	})
	if err != nil || !report.Passed || len(report.Commands) != 3 {
		t.Fatalf("cache isolation run: report=%+v err=%v", report, err)
	}
	absTemp, _ := filepath.Abs(tempDir)
	for i, prefix := range []string{"VITEST_CACHE_DIR=", "PYTEST_CACHE_DIR="} {
		out := string(report.Commands[i+1].Stdout)
		_, rest, ok := strings.Cut(out, prefix)
		usedDir, _, _ := strings.Cut(strings.TrimSpace(rest), "\n")
		if !ok || !strings.HasPrefix(strings.ToLower(filepath.Clean(usedDir)), strings.ToLower(absTemp+string(os.PathSeparator))) {
			t.Fatalf("runner[%d] cache dir %q not isolated inside TempDir %q (stdout=%q)", i, usedDir, absTemp, out)
		}
	}
	for _, forbidden := range []string{
		filepath.Join(dir, ".pytest_cache"), filepath.Join(dir, "tests", "__pycache__"),
		filepath.Join(dir, "node_modules"), filepath.Join(dir, ".venv"),
	} {
		assertPathAbsent(t, forbidden)
	}
	for _, h := range prepareHashDirs(t, prepCache) {
		assertPathAbsent(t, filepath.Join(prepCache, h, "out", "node_modules", ".vite"))
		assertPathAbsent(t, filepath.Join(prepCache, h, "out", ".venv", "__pycache__"))
	}
	if entries, err := os.ReadDir(tempDir); err != nil || len(entries) != 0 {
		t.Fatalf("runner temp files left behind in TempDir: %v %v", entries, err)
	}
}
