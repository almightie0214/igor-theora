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

	"github.com/almightie0214/igor-theora/core/fileio"
)

func repoRoot() string {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	return root
}

//theora:reads web/package.json web/package-lock.json
func findVitestNodeModules(t *testing.T) string {
	t.Helper()
	root := repoRoot()
	for _, base := range []string{root, worktreeMainRoot(root)} {
		if nm := filepath.Join(base, "web", "node_modules"); base != "" && hasVitestPackage(nm) {
			return nm
		}
	}
	t.Fatalf("vitest fixture unavailable: pre-installed web/node_modules/vitest not found under %s (run npm --prefix web ci before testing)", root)
	return ""
}

func hasVitestPackage(nodeModules string) bool {
	info, err := os.Stat(filepath.Join(nodeModules, "vitest", "package.json"))
	return err == nil && !info.IsDir()
}

func worktreeMainRoot(root string) string {
	data, err := os.ReadFile(filepath.Join(root, ".git"))
	if err != nil {
		return ""
	}
	rest, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !ok {
		return ""
	}
	gitDir := strings.TrimSpace(rest)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(root, gitDir)
	}
	for cur := filepath.Clean(gitDir); ; cur = filepath.Dir(cur) {
		if filepath.Base(cur) == ".git" {
			return filepath.Dir(cur)
		}
		if filepath.Dir(cur) == cur {
			return ""
		}
	}
}

func linkDirForTest(t *testing.T, linkPath, target string) {
	t.Helper()
	if err := fileio.LinkDir(target, linkPath); err != nil {
		t.Fatalf("link %s -> %s: %v", linkPath, target, err)
	}
	t.Cleanup(func() { _ = fileio.UnlinkDir(linkPath) })
}

func findHostPython(t *testing.T) string {
	t.Helper()
	names := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		names = []string{"python", "python3"}
	}
	for _, name := range names {
		if p := lookPathWithEnv(name, nil); p != "" {
			return p
		}
	}
	t.Fatal("python interpreter required for pytest tests")
	return ""
}

//theora:reads core/gate/testdata/pytest-wheels/**
func pytestWheelDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(repoRoot(), "core", "gate", "testdata", "pytest-wheels")
	if info, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil || info.IsDir() {
		t.Fatalf("offline pytest wheel manifest missing under %s: %v", dir, err)
	}
	return dir
}

func preparePytestVenvArgv(py, wheelDir string) []string {
	script := `import hashlib, json, os, pathlib, subprocess, sys, venv, zipfile
wheel_dir = pathlib.Path(sys.argv[1])
wheels = json.loads((wheel_dir / 'manifest.json').read_text(encoding='utf-8')).get('wheels') or []
if not wheels: raise SystemExit('empty pytest wheel manifest')
venv.create('.venv', system_site_packages=False, with_pip=False)
vdir = pathlib.Path('.venv').resolve()
vpy = vdir / ('Scripts/python.exe' if os.name == 'nt' else 'bin/python')
site = pathlib.Path(subprocess.check_output([str(vpy), '-c', 'import sysconfig; print(sysconfig.get_path("purelib"))'], text=True).strip()).resolve()
site.mkdir(parents=True, exist_ok=True)
for entry in wheels:
    whl = wheel_dir / entry['file']
    if not whl.is_file(): raise SystemExit(f'missing wheel: {whl}')
    got = hashlib.sha256(whl.read_bytes()).hexdigest()
    if got != entry['sha256']: raise SystemExit(f'sha256 mismatch for {whl.name}: got {got}, want {entry["sha256"]}')
    with zipfile.ZipFile(whl) as zf:
        for info in zf.infolist():
            if info.is_dir(): continue
            target = (site / info.filename).resolve()
            if not str(target).startswith(str(site) + os.sep): raise SystemExit(f'unsafe wheel member: {info.filename}')
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(zf.read(info))`
	return []string{py, "-c", script, wheelDir}
}

func createRealPytestVenv(t *testing.T, baseDir string) string {
	t.Helper()
	ctx, cancel := processContext(t)
	defer cancel()
	rep, err := Run(ctx, baseDir, [][]string{preparePytestVenvArgv(findHostPython(t), pytestWheelDir(t))}, Options{TempDir: t.TempDir()})
	if err != nil || !rep.Passed {
		t.Fatalf("create pytest venv: report=%+v err=%v", rep, err)
	}
	return filepath.Join(baseDir, ".venv")
}

func TestStructuredRunners(t *testing.T) {
	realVenv := createRealPytestVenv(t, t.TempDir())
	vitestNM := findVitestNodeModules(t)

	t.Run("stage_order_and_skip", checkRunnerStageOrder)
	t.Run("go_runner", checkGoStructuredRunner)
	t.Run("vitest_runner", func(t *testing.T) { checkVitestStructuredRunner(t, vitestNM) })
	t.Run("node_test_runner", checkNodeTestStructuredRunner)
	t.Run("pytest_runner", func(t *testing.T) { checkPytestStructuredRunner(t, realVenv) })
	t.Run("interruption_and_idle", func(t *testing.T) { checkRunnerInterruption(t, vitestNM, realVenv) })
	t.Run("cache_isolation", func(t *testing.T) { checkRunnerCacheIsolation(t, vitestNM) })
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
		"lock.txt":             "v1",
		"tests/order.test.mjs": `import assert from 'node:assert/strict'; import fs from 'node:fs'; import test from 'node:test'; test('sees generated file', () => { assert.equal(fs.readFileSync('gen/built.txt', 'utf8'), 'from-pre'); assert.equal(fs.readFileSync('deps/prep.txt', 'utf8'), 'from-prep'); }); test('always fails', () => { assert.equal(1, 2); });`,
	})
	commands := [][]string{childArgs("mark", "after.log", "post", "0"), childArgs("write-file", "gen/built.txt", "from-pre", "0")}
	var doneSteps []struct{ step, steps int }
	opts := Options{
		TempDir:         t.TempDir(),
		PrepareCacheDir: cacheRoot,
		Prepare:         []PrepareOption{{Argv: childArgs("write-file", "deps/prep.txt", "from-prep", "0"), Keys: []string{"lock.txt"}, Outputs: []string{"deps"}}},
		CommandOptions:  []CommandOptions{{AfterTests: true}, {AfterTests: false}},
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
func TestTable(t *testing.T) { t.Run("subA", func(t *testing.T) {}); t.Run("subB", func(t *testing.T) { t.Fatal("subB failed reason") }) }
func TestFail(t *testing.T) { t.Fatal("boom-123 at 12:34:56") }`,
		"pkg2/b_test.go": `package pkg2
import "testing"
func TestShared(t *testing.T) { t.Run("subA", func(t *testing.T) {}); t.Run("subB", func(t *testing.T) { t.Fatal("unselected pkg2 TestShared/subB ran") }) }
func TestOnly2(t *testing.T) {}`,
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
		{ID: "pkg2::TestOnly2", File: "pkg2/b_test.go", Name: "TestOnly2"},
		{ID: "pkg2::TestShared/subA", File: "pkg2/b_test.go", Name: "TestShared/subA"},
	}
	batches, err := planGoTestBatches(dir, dir, TestOption{Runner: "go", Cases: selected}, nil)
	if err != nil || len(batches) < 3 {
		t.Fatalf("expected partial-subtest collision split (>=3), got %+v err=%v", batches, err)
	}
	mustPassSingleTest(t, dir, TestOption{Runner: "go", Cases: selected}, []string{"pkg1::TestShared", "pkg2::TestOnly2", "pkg2::TestShared/subA"})

	longBatches, err := planGoTestBatches(dir, dir, TestOption{Runner: "go", Cases: longCases}, nil)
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
	mustPassSingleTest(t, dir, TestOption{Runner: "go", All: true, Include: []string{"pkg[3]/**"}}, nil)
	distDir := t.TempDir()
	writeTestFiles(t, distDir, map[string]string{
		"go.mod":            "module example.org/distpkg\n\ngo 1.26\n",
		"dist/a_test.go":    "package dist\nimport \"testing\"\nfunc TestDistFail(t *testing.T) { t.Fatal(\"dist fail\") }\n",
		"ignored/b_test.go": "package ignored\nimport \"testing\"\nfunc TestIgn(t *testing.T) { t.Fatal(\"ign\") }\n",
	})
	if _, dtr := mustFailSingleTest(t, distDir, TestOption{Runner: "go", All: true, Exclude: []string{"ignored/**"}}, true, false); len(dtr.Failed) != 1 || dtr.Failed[0].ID != "dist::TestDistFail" {
		t.Fatalf("go All + Exclude dist pkg report = %+v", dtr)
	}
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
	const goErrMod = "module example.org/err\n\ngo 1.26\n"
	okCase := []TestCase{{ID: ".::TestOK", File: "a_test.go", Name: "TestOK"}}
	for _, tc := range []struct {
		name, src, wantKind string
		opt                 TestOption
	}{
		{"invalid_go_flag", "package err\nimport \"testing\"\nfunc TestOK(t *testing.T) {}\n", FailureCommand, TestOption{Runner: "go", Args: []string{"-mod=bogus"}, Cases: okCase}},
		{"invalid_test_flag", "package err\nimport \"testing\"\nfunc TestOK(t *testing.T) {}\n", FailureGoPackage, TestOption{Runner: "go", Args: []string{"-nonexistent-flag"}, Cases: okCase}},
		{"compile_error", "package err\nimport \"testing\"\nfunc TestOK(t *testing.T) { _ = undefinedSymbol }\n", FailureGoPackage, TestOption{Runner: "go", Cases: okCase}},
		{"testmain_nonzero_after_pass", "package err\nimport (\"os\"; \"testing\")\nfunc TestMain(m *testing.M) { _ = m.Run(); os.Exit(2) }\nfunc TestOK(t *testing.T) {}\n", FailureGoPackage, TestOption{Runner: "go", Cases: okCase}},
		{"early_os_exit_zero_selected", "package err\nimport (\"fmt\"; \"os\"; \"testing\")\nfunc TestMain(m *testing.M) { fmt.Println(\"PASS\"); os.Exit(0) }\nfunc TestEarly(t *testing.T) {}\n", FailureCommand, TestOption{Runner: "go", Cases: []TestCase{{ID: ".::TestEarly", File: "a_test.go", Name: "TestEarly"}}}},
		{"early_os_exit_zero_all", "package err\nimport (\"os\"; \"testing\")\nfunc TestMain(m *testing.M) { os.Exit(0) }\nfunc TestOK(t *testing.T) {}\n", FailureCommand, TestOption{Runner: "go", All: true}},
		{"early_os_exit_zero_all_fake_pass", "package err\nimport (\"fmt\"; \"os\"; \"testing\")\nfunc TestMain(m *testing.M) { fmt.Println(\"PASS\"); os.Exit(0) }\nfunc TestOK(t *testing.T) {}\n", FailureCommand, TestOption{Runner: "go", All: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTestFiles(t, dir, map[string]string{"go.mod": goErrMod, "a_test.go": tc.src})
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

func checkVitestStructuredRunner(t *testing.T, vitestNM string) {
	dir := t.TempDir()
	linkDirForTest(t, filepath.Join(dir, "node_modules"), vitestNM)
	writeTestFiles(t, dir, map[string]string{
		"package.json": `{"type":"module"}`,
		"src/app.test.mjs": `import fs from 'node:fs';
import { describe, it, expect } from 'vitest';
describe('API', () => {
  it('loads user', () => { expect(1).toBe(1); });
  it('handles fast mode', () => { expect('fast').toContain('f'); });
  it('handles slow mode', () => { expect('slow').toContain('s'); });
  it('ignored', () => { fs.writeFileSync('unselected.ran', 'app'); throw new Error('must not run'); });
});`,
		"src/a.test.mjs":        `import fs from 'node:fs'; import { describe, it } from 'vitest'; describe('S', () => { it('A', () => {}); it('B', () => { fs.writeFileSync('unselected.ran', 'a::B'); throw new Error('a::B must not run'); }); });`,
		"src/b.test.mjs":        `import fs from 'node:fs'; import { describe, it } from 'vitest'; describe('S', () => { it('A', () => { fs.writeFileSync('unselected.ran', 'b::A'); throw new Error('b::A must not run'); }); it('B', () => {}); });`,
		"src/ambig.test.mjs":    `import fs from 'node:fs'; import { describe, it, beforeAll } from 'vitest'; describe('A', () => { it('B', () => {}); }); describe('Unselected', () => { beforeAll(() => { fs.writeFileSync('unselected.ran', 'beforeAll'); throw new Error('unselected hook ran'); }); it('x', () => {}); }); it('A B', () => { fs.writeFileSync('unselected.ran', 'flat-AB'); throw new Error('flat A B must not run'); });`,
		"src/dyn.test.mjs":      `import { describe, it } from 'vitest'; describe('Dyn', () => { it('one', () => {}); it('two', () => {}); });`,
		"src/fail.test.mjs":     `import { describe, it, expect } from 'vitest'; describe('FailSuite', () => { it('passes', () => {}); it('breaks', () => { expect(1).toBe(2); }); });`,
		"src/syntax.test.mjs":   `export const broken = {{{`,
		"src/afterall.test.mjs": `import { describe, it, afterAll } from 'vitest'; describe('S', () => { afterAll(() => { throw new Error('afterAll boom'); }); it('ok', () => {}); });`,
		"exit0.config.mjs":      `process.exit(0); export default {};`,
	})
	selected := []TestCase{
		{ID: "src/app.test.mjs::API > loads user", File: "src/app.test.mjs", Name: "API > loads user"},
		{ID: "src/app.test.mjs::re:^API > handles .* mode$", File: "src/app.test.mjs", Name: "re:^API > handles .* mode$"},
		{ID: "src/a.test.mjs::S > A", File: "src/a.test.mjs", Name: "S > A"},
		{ID: "src/b.test.mjs::S > B", File: "src/b.test.mjs", Name: "S > B"},
		{ID: "src/ambig.test.mjs::A > B", File: "src/ambig.test.mjs", Name: "A > B"},
		{ID: "src/dyn.test.mjs::*", File: "src/dyn.test.mjs", Name: "*"},
	}
	mustPassSingleTest(t, dir, TestOption{Runner: "vitest", Args: []string{"--configLoader", "native"}, Cases: selected}, []string{
		"src/a.test.mjs::S > A", "src/ambig.test.mjs::A > B", "src/app.test.mjs::API > loads user",
		"src/app.test.mjs::re:^API > handles .* mode$", "src/b.test.mjs::S > B", "src/dyn.test.mjs::*",
	})
	assertPathAbsent(t, filepath.Join(dir, "unselected.ran"))
	mustPassSingleTest(t, dir, TestOption{Runner: "vitest", All: true, Include: []string{"src/[ad]*.test.mjs"}, Exclude: []string{"src/a*.test.mjs"}}, []string{
		"src/dyn.test.mjs::Dyn > one", "src/dyn.test.mjs::Dyn > two",
	})
	failRep, ftr := mustFailSingleTest(t, dir, TestOption{Runner: "vitest", Cases: []TestCase{
		{ID: "src/fail.test.mjs::FailSuite > passes", File: "src/fail.test.mjs", Name: "FailSuite > passes"},
		{ID: "src/fail.test.mjs::FailSuite > breaks", File: "src/fail.test.mjs", Name: "FailSuite > breaks"},
	}}, true, false)
	if !reflect.DeepEqual(ftr.Passed, []string{"src/fail.test.mjs::FailSuite > passes"}) || len(ftr.Failed) != 1 || ftr.Failed[0].Excerpt == "" {
		t.Fatalf("vitest failure report = %+v", ftr)
	}
	assertFailureTestItems(t, failRep, 1)
	cfgDir := t.TempDir()
	linkDirForTest(t, filepath.Join(cfgDir, "node_modules"), vitestNM)
	writeTestFiles(t, cfgDir, map[string]string{
		"package.json":                    `{"type":"module"}`,
		"vitest.config.mjs":               `export default { test: { include: ['testdata/**/*.check.mjs'] } };`,
		"testdata/math.check.mjs":         `import { test, expect } from 'vitest'; test('fails', () => { expect(1).toBe(2); });`,
		"testdata/ignored/skip.check.mjs": `import { test, expect } from 'vitest'; test('skip', () => { expect(1).toBe(3); });`,
	})
	_, cfgTr := mustFailSingleTest(t, cfgDir, TestOption{Runner: "vitest", All: true, Exclude: []string{"testdata/ignored/**"}}, true, false)
	if len(cfgTr.Failed) != 1 || cfgTr.Failed[0].ID != "testdata/math.check.mjs::fails" {
		t.Fatalf("vitest custom include + exclude report = %+v", cfgTr)
	}
	checkVitestPreTestErrors(t, dir)
}

func checkVitestPreTestErrors(t *testing.T, dir string) {
	for _, tc := range []struct {
		name string
		opt  TestOption
	}{
		{"invalid_flag", TestOption{Runner: "vitest", Args: []string{"--bad-vitest-flag"}, Cases: []TestCase{{ID: "src/dyn.test.mjs::*", File: "src/dyn.test.mjs", Name: "*"}}}},
		{"syntax_error", TestOption{Runner: "vitest", Cases: []TestCase{{ID: "src/syntax.test.mjs::*", File: "src/syntax.test.mjs", Name: "*"}}}},
		{"afterall_error", TestOption{Runner: "vitest", Cases: []TestCase{{ID: "src/afterall.test.mjs::S > ok", File: "src/afterall.test.mjs", Name: "S > ok"}}}},
		{"early_exit_zero", TestOption{Runner: "vitest", Args: []string{"--config", "exit0.config.mjs"}, Cases: []TestCase{{ID: "src/dyn.test.mjs::*", File: "src/dyn.test.mjs", Name: "*"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) { mustFailSingleTest(t, dir, tc.opt, false, true) })
	}
	t.Run("missing_parseCLI_fails", func(t *testing.T) {
		noParseDir := t.TempDir()
		writeTestFiles(t, noParseDir, map[string]string{
			"package.json":                     `{"type":"module"}`,
			"node_modules/vitest/package.json": `{"name":"vitest","type":"module","exports":{"./node":"./node.mjs"}}`,
			"node_modules/vitest/node.mjs":     `export async function startVitest() { throw new Error('must not run'); }`,
			"src/a.test.mjs":                   `export {};`,
		})
		mustFailSingleTest(t, noParseDir, TestOption{Runner: "vitest", Cases: []TestCase{{ID: "src/a.test.mjs::*", File: "src/a.test.mjs", Name: "*"}}}, false, true)
	})
}

func checkNodeTestStructuredRunner(t *testing.T) {
	dir := t.TempDir()
	writeTestFiles(t, dir, map[string]string{
		"scripts/app.test.mjs": `import assert from 'node:assert/strict';
import fs from 'node:fs';
import test, { describe, it, before } from 'node:test';
describe('Suite', () => {
  it('loads', () => { assert.equal(1, 1); });
  it('handles fast mode', () => {});
  it('handles slow mode', () => {});
  it('ignored', () => { fs.writeFileSync('unselected.ran', 'ignored'); throw new Error('must not run'); });
  it('ignored_ctx', _t => { fs.writeFileSync('unselected.ran', 'ignored_ctx'); throw new Error('must not run'); });
});
describe('OtherSuite', () => {
  before(() => { fs.writeFileSync('unselected.ran', 'before'); throw new Error('OtherSuite before must not run'); });
  it('loads', () => { fs.writeFileSync('unselected.ran', 'other'); throw new Error('OtherSuite > loads must not run'); });
});
test('Parent', async t => {
  await t.test('handles one mode', () => {});
  await t.test('ignored_sub', _t => { fs.writeFileSync('unselected.ran', 'sub'); throw new Error('sub must not run'); });
});
test.only('unselected_only', () => { fs.writeFileSync('unselected.ran', 'only'); throw new Error('test.only must not run'); });`,
		"scripts/only_suite.test.mjs":  `import fs from 'node:fs'; import { describe, it } from 'node:test'; describe.only('OnlySuite', () => { it('selected', () => {}); it('unselected', () => { fs.writeFileSync('unselected.ran', 'only-suite'); throw new Error('describe.only unselected must not run'); }); });`,
		"scripts/parent_fail.test.mjs": `import test from 'node:test'; test('WholeParent', async t => { await t.test('child', () => { throw new Error('child must fail'); }); });`,
		"scripts/a.test.mjs":           `import test from 'node:test'; test('a1', () => {});`,
		"scripts/b.test.mjs":           `import test from 'node:test'; test('b1', () => { throw new Error('b must be excluded'); });`,
		"scripts/wild.test.mjs":        `import test from 'node:test'; test('w1', () => {}); test('w2', () => {});`,
		"scripts/fail.test.mjs":        `import assert from 'node:assert/strict'; import test from 'node:test'; test('ok', () => {}); test('bad', () => { assert.equal('a', 'b'); });`,
		"scripts/syntax.test.mjs":      `export const x = {{{`,
		"scripts/afterall.test.mjs":    `import { describe, it, after } from 'node:test'; describe('S', () => { after(() => { throw new Error('after boom'); }); it('ok', () => {}); });`,
		"scripts/exitcode.test.mjs":    `import { describe, it, after } from 'node:test'; describe('S', () => { after(() => { process.exitCode = 2; }); it('ok', () => {}); });`,
		"scripts/exit0.test.mjs":       `import test from 'node:test'; test('early', () => { process.exit(0); });`,
		"scripts/midcrash.test.mjs":    `import assert from 'node:assert/strict'; import test from 'node:test'; test('first', () => { assert.fail('boom1'); }); test('second', () => { process.exit(2); }); test('third', () => {});`,
	})
	selected := []TestCase{
		{ID: "scripts/app.test.mjs::Suite > loads", File: "scripts/app.test.mjs", Name: "Suite > loads"},
		{ID: "scripts/app.test.mjs::re:^Suite > handles .* mode$", File: "scripts/app.test.mjs", Name: "re:^Suite > handles .* mode$"},
		{ID: "scripts/app.test.mjs::re:^Parent > handles .* mode$", File: "scripts/app.test.mjs", Name: "re:^Parent > handles .* mode$"},
		{ID: "scripts/only_suite.test.mjs::OnlySuite > selected", File: "scripts/only_suite.test.mjs", Name: "OnlySuite > selected"},
		{ID: "scripts/wild.test.mjs::*", File: "scripts/wild.test.mjs", Name: "*"},
	}
	mustPassSingleTest(t, dir, TestOption{Runner: "node-test", Cases: selected}, []string{
		"scripts/app.test.mjs::Suite > loads", "scripts/app.test.mjs::re:^Parent > handles .* mode$",
		"scripts/app.test.mjs::re:^Suite > handles .* mode$", "scripts/only_suite.test.mjs::OnlySuite > selected", "scripts/wild.test.mjs::*",
	})
	assertPathAbsent(t, filepath.Join(dir, "unselected.ran"))
	pfRep, pfTr := mustFailSingleTest(t, dir, TestOption{Runner: "node-test", Cases: []TestCase{{ID: "scripts/parent_fail.test.mjs::WholeParent", File: "scripts/parent_fail.test.mjs", Name: "WholeParent"}}}, true, false)
	if len(pfTr.Failed) != 1 || !strings.Contains(pfTr.Failed[0].Excerpt, "child must fail") {
		t.Fatalf("whole parent subtest failure = %+v", pfTr)
	}
	assertFailureTestItems(t, pfRep, 1)
	mustPassSingleTest(t, dir, TestOption{Runner: "node-test", All: true, Include: []string{"scripts/[ab].test.mjs"}, Exclude: []string{"scripts/b.test.mjs"}}, []string{"scripts/a.test.mjs::a1"})
	failRep, _ := mustFailSingleTest(t, dir, TestOption{Runner: "node-test", Cases: []TestCase{
		{ID: "scripts/fail.test.mjs::ok", File: "scripts/fail.test.mjs", Name: "ok"},
		{ID: "scripts/fail.test.mjs::bad", File: "scripts/fail.test.mjs", Name: "bad"},
	}}, true, false)
	assertFailureTestItems(t, failRep, 1)
	checkNodeTestDefaultPatternsAndErrors(t, dir)
}

func checkNodeTestDefaultPatternsAndErrors(t *testing.T, dir string) {
	stdDir := t.TempDir()
	writeTestFiles(t, stdDir, map[string]string{
		"test-math.mjs":          `import assert from 'node:assert/strict'; import test from 'node:test'; test('f1', () => { assert.equal(1, 2); });`,
		"math-test.mjs":          `import assert from 'node:assert/strict'; import test from 'node:test'; test('f2', () => { assert.equal(1, 2); });`,
		"math_test.mjs":          `import assert from 'node:assert/strict'; import test from 'node:test'; test('f3', () => { assert.equal(1, 2); });`,
		"testdata/math.test.mjs": `import assert from 'node:assert/strict'; import test from 'node:test'; test('f4', () => { assert.equal(1, 2); });`,
	})
	if _, stdAll := mustFailSingleTest(t, stdDir, TestOption{Runner: "node-test", All: true}, true, false); len(stdAll.Failed) != 4 {
		t.Fatalf("node-test All default patterns = %+v; want 4 failures", stdAll)
	}
	if _, stdExcl := mustFailSingleTest(t, stdDir, TestOption{Runner: "node-test", All: true, Exclude: []string{"math_test.mjs"}}, true, false); len(stdExcl.Failed) != 3 {
		t.Fatalf("node-test All + Exclude default patterns = %+v; want 3 failures", stdExcl)
	}
	incDir := t.TempDir()
	writeTestFiles(t, incDir, map[string]string{
		"tests/math.test.mjs": `import assert from 'node:assert/strict'; import test from 'node:test'; import { add } from './helper.mjs'; test('ok', () => { assert.equal(add(1, 2), 3); });`,
		"tests/helper.mjs":    `export const add = (a, b) => a + b;`,
		"tests/fixture.json":  `{"ok": true}`,
	})
	mustPassSingleTest(t, incDir, TestOption{Runner: "node-test", All: true, Include: []string{"tests/**"}}, []string{"tests/math.test.mjs::ok"})
	for _, pc := range []struct {
		name, body string
		wantPass   bool
	}{
		{"all_process_top_exit0", `process.exit(0);`, false},
		{"all_process_body_exit0", `import test from 'node:test'; test('early', () => { process.exit(0); });`, false},
		{"all_process_normal_pass", `import test from 'node:test'; test('ok', () => {});`, true},
	} {
		t.Run(pc.name, func(t *testing.T) {
			pdir := t.TempDir()
			writeTestFiles(t, pdir, map[string]string{"sub/case.test.mjs": pc.body})
			opt := TestOption{Runner: "node-test", All: true, Args: []string{"--test-isolation=process"}}
			if pc.wantPass {
				mustPassSingleTest(t, pdir, opt, []string{"sub/case.test.mjs::ok"})
			} else {
				mustFailSingleTest(t, pdir, opt, false, true)
			}
		})
	}
	for _, tc := range []struct {
		name         string
		opt          TestOption
		wantPreError bool
	}{
		{"invalid_flag", TestOption{Runner: "node-test", Args: []string{"--bad-node-flag"}, Cases: []TestCase{{ID: "scripts/wild.test.mjs::*", File: "scripts/wild.test.mjs", Name: "*"}}}, true},
		{"syntax_error", TestOption{Runner: "node-test", Cases: []TestCase{{ID: "scripts/syntax.test.mjs::*", File: "scripts/syntax.test.mjs", Name: "*"}}}, true},
		{"after_hook_error", TestOption{Runner: "node-test", Cases: []TestCase{{ID: "scripts/afterall.test.mjs::S > ok", File: "scripts/afterall.test.mjs", Name: "S > ok"}}}, true},
		{"nonzero_exitcode_after_pass", TestOption{Runner: "node-test", Cases: []TestCase{{ID: "scripts/exitcode.test.mjs::S > ok", File: "scripts/exitcode.test.mjs", Name: "S > ok"}}}, true},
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

func checkPytestStructuredRunner(t *testing.T, realVenv string) {
	dir := t.TempDir()
	linkDirForTest(t, filepath.Join(dir, ".venv"), realVenv)
	writeTestFiles(t, dir, map[string]string{
		"tests/test_math.py": `import pytest
def test_top(): assert 1 + 1 == 2
@pytest.mark.parametrize("x", [1, 2])
def test_param(x): assert x > 0
@pytest.mark.parametrize("x", [1, -1], ids=["ok", "bad"])
def test_param_fail(x): assert x > 0
class TestCalc:
    def test_mul(self): assert 2 * 3 == 6
    def test_unused(self): raise AssertionError("unselected ran")
`,
		"tests/test_a.py":        "def test_only_a():\n    assert True\n",
		"tests/test_b.py":        "def test_only_b():\n    raise AssertionError('b must be excluded')\n",
		"tests/test_syntax.py":   "def broken(:\n",
		"tests/test_teardown.py": "def test_ok():\n    assert True\ndef teardown_module():\n    raise RuntimeError('teardown boom')\n",
		"tests/test_exit0.py":    "import os\ndef test_early():\n    os._exit(0)\n",
	})
	selected := []TestCase{
		{ID: "tests/test_math.py::test_top", File: "tests/test_math.py", Name: "test_top"},
		{ID: "tests/test_math.py::test_param", File: "tests/test_math.py", Name: "test_param"},
		{ID: "tests/test_math.py::TestCalc::test_mul", File: "tests/test_math.py", Name: "TestCalc::test_mul"},
	}
	mustPassSingleTest(t, dir, TestOption{Runner: "pytest", Cases: selected}, []string{
		"tests/test_math.py::TestCalc::test_mul", "tests/test_math.py::test_param", "tests/test_math.py::test_top",
	})
	mustPassSingleTest(t, dir, TestOption{Runner: "pytest", All: true, Include: []string{"tests/test_[ab].py"}, Exclude: []string{"tests/test_b.py"}}, []string{
		"tests/test_a.py::test_only_a",
	})

	pfRep, ptr := mustFailSingleTest(t, dir, TestOption{Runner: "pytest", Cases: []TestCase{
		{ID: "tests/test_math.py::test_top", File: "tests/test_math.py", Name: "test_top"},
		{ID: "tests/test_math.py::test_param_fail", File: "tests/test_math.py", Name: "test_param_fail"},
	}}, true, false)
	if !reflect.DeepEqual(ptr.Passed, []string{"tests/test_math.py::test_top"}) || len(ptr.Failed) != 1 || ptr.Failed[0].Test != "tests/test_math.py::test_param_fail[bad]" {
		t.Fatalf("pytest parametrized fail report = %+v", ptr)
	}
	assertFailureTestItems(t, pfRep, 1)

	checkPytestRootpathAndErrors(t, dir, realVenv)
}

func checkPytestRootpathAndErrors(t *testing.T, dir, realVenv string) {
	t.Run("root_ini_subdir", func(t *testing.T) {
		subRepo := t.TempDir()
		linkDirForTest(t, filepath.Join(subRepo, ".venv"), realVenv)
		writeTestFiles(t, subRepo, map[string]string{
			"pytest.ini":                 "[pytest]\n",
			"outside/test_out.py":        "def test_out():\n    raise AssertionError('outside dir ran')\n",
			"backend/tests/test_math.py": "def test_top():\n    assert 2 + 2 == 4\n",
		})
		mustPassSingleTest(t, subRepo, TestOption{
			Runner: "pytest", Dir: "backend",
			Cases: []TestCase{{ID: "backend/tests/test_math.py::test_top", File: "backend/tests/test_math.py", Name: "test_top"}},
		}, []string{"backend/tests/test_math.py::test_top"})
		mustPassSingleTest(t, subRepo, TestOption{Runner: "pytest", Dir: "backend", All: true}, []string{"backend/tests/test_math.py::test_top"})
	})
	t.Run("custom_python_files_exclude", func(t *testing.T) {
		cfgRepo := t.TempDir()
		linkDirForTest(t, filepath.Join(cfgRepo, ".venv"), realVenv)
		writeTestFiles(t, cfgRepo, map[string]string{
			"pytest.ini":                    "[pytest]\npython_files = check_*.py\n",
			"testdata/check_math.py":        "def test_fail():\n    assert 1 == 2\n",
			"testdata/ignored/check_bad.py": "def test_skip():\n    assert 1 == 3\n",
		})
		_, tr := mustFailSingleTest(t, cfgRepo, TestOption{Runner: "pytest", All: true, Exclude: []string{"testdata/ignored/**"}}, true, false)
		if len(tr.Failed) != 1 || tr.Failed[0].ID != "testdata/check_math.py::test_fail" {
			t.Fatalf("pytest custom python_files + exclude report = %+v", tr)
		}
	})
	t.Run("venv_launcher_priority", func(t *testing.T) {
		vroot := t.TempDir()
		writeTestFiles(t, vroot, map[string]string{
			".venv/Scripts/pytest.cmd": "@echo off\r\n",
			".venv/Scripts/python.exe": "stub",
			".venv/bin/pytest":         "#!/bin/sh\n",
			".venv/bin/python3":        "#!/bin/sh\n",
		})
		if runtime.GOOS != "windows" {
			if err := os.Chmod(filepath.Join(vroot, ".venv", "bin", "python3"), 0755); err != nil {
				t.Fatal(err)
			}
		}
		got := findVenvPytest(vroot)
		want := []string{filepath.Join(vroot, ".venv", "bin", "python3"), "-m", "pytest"}
		if runtime.GOOS == "windows" {
			want = []string{filepath.Join(vroot, ".venv", "Scripts", "python.exe"), "-m", "pytest"}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("findVenvPytest = %v; want %v", got, want)
		}
	})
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

func checkRunnerInterruption(t *testing.T, vitestNM, realVenv string) {
	for _, name := range []string{"THEORA_TEST_INPUT", "THEORA_TEST_EVENTS", "THEORA_UNIT_FILE", "PYTHONDONTWRITEBYTECODE"} {
		for _, entry := range Environment(map[string]string{name: "leaked"}) {
			if strings.HasPrefix(entry, name+"=") {
				t.Fatalf("%s entered gate.Environment allowlist", name)
			}
		}
	}
	for _, m := range []struct {
		s    string
		idle bool
	}{{"cancel", false}, {"idle", true}} {
		t.Run("go_"+m.s, func(t *testing.T) { checkGoInterruptMode(t, m.idle) })
		t.Run("vitest_"+m.s, func(t *testing.T) { checkVitestInterruptMode(t, vitestNM, m.idle) })
		t.Run("node_test_"+m.s, func(t *testing.T) { checkNodeTestInterruptMode(t, m.idle) })
		t.Run("pytest_"+m.s, func(t *testing.T) { checkPytestInterruptMode(t, realVenv, m.idle) })
	}
}

func openInterruptListener(t *testing.T, ctx context.Context) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	t.Cleanup(func() { stop() })
	return ln
}

func checkGoInterruptMode(t *testing.T, idleMode bool) {
	ctx, cancel := processContext(t)
	defer cancel()
	ln := openInterruptListener(t, ctx)
	dir := t.TempDir()
	writeTestFiles(t, dir, map[string]string{
		"go.mod":    "module example.org/intr\n\ngo 1.26\n",
		"a_test.go": fmt.Sprintf("package intr\nimport (\"io\"; \"net\"; \"testing\")\nfunc Test1Pass(t *testing.T) {}\nfunc Test2Block(t *testing.T) {\n\tc, err := net.Dial(\"tcp\", %q)\n\tif err != nil { t.Fatal(err) }\n\tdefer c.Close()\n\t_, _ = io.Copy(io.Discard, c)\n}\n", ln.Addr().String()),
	})
	opt := TestOption{Runner: "go", Cases: []TestCase{
		{ID: ".::Test1Pass", File: "a_test.go", Name: "Test1Pass"},
		{ID: ".::Test2Block", File: "a_test.go", Name: "Test2Block"},
	}}
	runInterruptCase(t, ctx, cancel, ln, dir, opt, idleMode, ".::Test1Pass", ".::Test2Block")
}

func checkVitestInterruptMode(t *testing.T, vitestNM string, idleMode bool) {
	ctx, cancel := processContext(t)
	defer cancel()
	ln := openInterruptListener(t, ctx)
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	dir := t.TempDir()
	linkDirForTest(t, filepath.Join(dir, "node_modules"), vitestNM)
	writeTestFiles(t, dir, map[string]string{
		"package.json":       `{"type":"module"}`,
		"src/block.test.mjs": fmt.Sprintf("import fs from 'node:fs'; import net from 'node:net'; import path from 'node:path'; import { describe, it } from 'vitest';\ndescribe('S', () => {\n  it('first pass', () => {});\n  it('second block', () => new Promise(resolve => {\n    const uf = process.env.THEORA_UNIT_FILE;\n    const ready = () => { try { return fs.readFileSync(uf, 'utf8').includes('START src/block.test.mjs > S > second block'); } catch { return false; } };\n    let done = false;\n    const go = () => { if (done) return; done = true; net.createConnection({ host: %q, port: %s }).on('close', resolve); };\n    if (ready()) { go(); return; }\n    const w = fs.watch(path.dirname(uf), () => { if (ready()) { w.close(); go(); } });\n    if (ready()) { w.close(); go(); }\n  }));\n});", host, port),
	})
	opt := TestOption{Runner: "vitest", Cases: []TestCase{
		{ID: "src/block.test.mjs::S > first pass", File: "src/block.test.mjs", Name: "S > first pass"},
		{ID: "src/block.test.mjs::S > second block", File: "src/block.test.mjs", Name: "S > second block"},
	}}
	runInterruptCase(t, ctx, cancel, ln, dir, opt, idleMode, "src/block.test.mjs::S > first pass", "src/block.test.mjs > S > second block")
}

func checkNodeTestInterruptMode(t *testing.T, idleMode bool) {
	ctx, cancel := processContext(t)
	defer cancel()
	ln := openInterruptListener(t, ctx)
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	dir := t.TempDir()
	writeTestFiles(t, dir, map[string]string{
		"block.test.mjs": fmt.Sprintf(`import net from 'node:net'; import test from 'node:test';
test('first pass', () => {});
test('second block', () => new Promise(r => { net.createConnection({ host: %q, port: %s }).on('close', r); }));`, host, port),
	})
	opt := TestOption{Runner: "node-test", Cases: []TestCase{
		{ID: "block.test.mjs::first pass", File: "block.test.mjs", Name: "first pass"},
		{ID: "block.test.mjs::second block", File: "block.test.mjs", Name: "second block"},
	}}
	runInterruptCase(t, ctx, cancel, ln, dir, opt, idleMode, "block.test.mjs::first pass", "block.test.mjs > second block")
}

func checkPytestInterruptMode(t *testing.T, realVenv string, idleMode bool) {
	ctx, cancel := processContext(t)
	defer cancel()
	ln := openInterruptListener(t, ctx)
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	dir := t.TempDir()
	linkDirForTest(t, filepath.Join(dir, ".venv"), realVenv)
	writeTestFiles(t, dir, map[string]string{
		"tests/test_block.py": fmt.Sprintf("import socket\ndef test_1_pass():\n    assert True\ndef test_2_block():\n    with socket.create_connection((%q, %s)) as s:\n        s.recv(1)\n", host, port),
	})
	opt := TestOption{Runner: "pytest", Cases: []TestCase{
		{ID: "tests/test_block.py::test_1_pass", File: "tests/test_block.py", Name: "test_1_pass"},
		{ID: "tests/test_block.py::test_2_block", File: "tests/test_block.py", Name: "test_2_block"},
	}}
	runInterruptCase(t, ctx, cancel, ln, dir, opt, idleMode, "tests/test_block.py::test_1_pass", "tests/test_block.py::test_2_block")
}

func runInterruptCase(t *testing.T, ctx context.Context, cancel context.CancelFunc, ln net.Listener, dir string, opt TestOption, idleMode bool, wantPassed, wantUnit string) {
	t.Helper()
	clock := newTestClock()
	opts := Options{TempDir: t.TempDir(), Tests: []TestOption{opt}}
	if idleMode {
		opts.IdleTimeout, opts.Clock = time.Second, clock
	}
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

func checkRunnerCacheIsolation(t *testing.T, vitestNM string) {
	checkPytestRelocatedVenvCache(t)
	checkVitestCacheIsolation(t, vitestNM)
}

func checkPytestRelocatedVenvCache(t *testing.T) {
	ctx, cancel := processContext(t)
	defer cancel()
	prepCache := filepath.Join(t.TempDir(), "prepare-cache")
	prepOpt := PrepareOption{Argv: preparePytestVenvArgv(findHostPython(t), pytestWheelDir(t)), Keys: []string{"requirements.txt"}, Outputs: []string{".venv"}}
	pyCase := []TestOption{{Runner: "pytest", Cases: []TestCase{{ID: "tests/test_one.py::test_one", File: "tests/test_one.py", Name: "test_one"}}}}
	pyFiles := map[string]string{"requirements.txt": "pytest==9.1.0\n", "tests/test_one.py": "def test_one():\n    assert 1 == 1\n"}

	// Worktree A installs isolated .venv from offline wheels via Prepare, runs pytest, then is deleted completely.
	dirA := filepath.Join(t.TempDir(), "wt-a")
	writeTestFiles(t, dirA, pyFiles)
	if repA, err := Run(ctx, dirA, nil, Options{TempDir: t.TempDir(), PrepareCacheDir: prepCache, Prepare: []PrepareOption{prepOpt}, Tests: pyCase}); err != nil || !repA.Passed {
		t.Fatalf("worktree A prepare+pytest failed: report=%+v err=%v", repA, err)
	}
	assertPathAbsent(t, filepath.Join(dirA, ".venv"))
	assertPathAbsent(t, filepath.Join(dirA, ".pytest_cache"))
	if err := os.RemoveAll(dirA); err != nil {
		t.Fatal(err)
	}

	// Worktree B reuses cached .venv after worktree A is deleted (cache hit; prepare command must not execute).
	dirB := filepath.Join(t.TempDir(), "wt-b")
	writeTestFiles(t, dirB, pyFiles)
	repB, err := Run(ctx, dirB, nil, Options{TempDir: t.TempDir(), PrepareCacheDir: prepCache, Prepare: []PrepareOption{prepOpt}, Tests: pyCase})
	if err != nil || !repB.Passed || len(repB.Commands) != 2 || repB.Commands[0].Skipped == "" {
		t.Fatalf("worktree B relocated .venv pytest failed: report=%+v err=%v", repB, err)
	}
	if len(repB.Commands[1].Argv) < 3 || repB.Commands[1].Argv[1] != "-m" || repB.Commands[1].Argv[2] != "pytest" {
		t.Fatalf("worktree B expected venv python -m pytest, got %v", repB.Commands[1].Argv)
	}
	assertPathAbsent(t, filepath.Join(dirB, ".venv"))
	assertPathAbsent(t, filepath.Join(dirB, ".pytest_cache"))
	assertPathAbsent(t, filepath.Join(dirB, "tests", "__pycache__"))
}

func checkVitestCacheIsolation(t *testing.T, vitestNM string) {
	// Real vitest isolates Vite cacheDir, config loading (.vite-temp), and fsModuleCache (.vitest-cache) from linked node_modules.
	outer, tmpV := t.TempDir(), t.TempDir()
	linkDirForTest(t, filepath.Join(outer, "node_modules"), vitestNM)
	sharedNM, dirV, dirCTS := filepath.Join(outer, "shared-nm"), filepath.Join(outer, "proj"), filepath.Join(outer, "proj-cts")
	testBody := `import { test, expect } from 'vitest'; test('ok', () => { expect(1).toBe(1); });`
	writeTestFiles(t, dirV, map[string]string{
		"package.json":      `{"type":"module"}`,
		"vitest.config.mjs": "import fs from 'node:fs'; import path from 'node:path';\nexport default { plugins: [{ name: 'probe-cache', configResolved(cfg) { fs.writeFileSync('resolved-cache.txt', path.resolve(cfg.cacheDir)); fs.mkdirSync(cfg.cacheDir, { recursive: true }); fs.writeFileSync(path.join(cfg.cacheDir, 'probe.txt'), 'ok'); } }] };",
		"cjs.config.cjs":    `module.exports = { test: { include: ['src/**/*.test.mjs'] } };`,
		"src/c.test.mjs":    testBody,
	})
	writeTestFiles(t, dirCTS, map[string]string{
		"package.json":      `{"type":"module"}`,
		"vitest.config.cts": `const inc: string[] = ['src/**/*.test.mjs']; export default { test: { include: inc } };`,
		"src/c.test.mjs":    testBody,
	})
	if err := os.MkdirAll(sharedNM, 0755); err != nil {
		t.Fatal(err)
	}
	linkDirForTest(t, filepath.Join(dirV, "node_modules"), sharedNM)
	linkDirForTest(t, filepath.Join(dirCTS, "node_modules"), sharedNM)
	absTmpV, _ := filepath.Abs(tmpV)
	for _, tc := range []struct {
		name, dir  string
		probeCache bool
		opt        TestOption
	}{
		{"default_selected", dirV, true, TestOption{Runner: "vitest", Cases: []TestCase{{ID: "src/c.test.mjs::ok", File: "src/c.test.mjs", Name: "ok"}}}},
		{"explicit_bundle_fs_cache", dirV, true, TestOption{Runner: "vitest", All: true, Args: []string{"--configLoader", "bundle", "--fsModuleCache"}}},
		{"cjs_config", dirV, false, TestOption{Runner: "vitest", All: true, Args: []string{"--config", "cjs.config.cjs"}}},
		{"cts_default", dirCTS, false, TestOption{Runner: "vitest", All: true}},
		{"cts_bundle", dirCTS, false, TestOption{Runner: "vitest", All: true, Args: []string{"--configLoader", "bundle"}}},
	} {
		_ = os.Remove(filepath.Join(tc.dir, "resolved-cache.txt"))
		if repV, err := Run(context.Background(), tc.dir, nil, Options{TempDir: tmpV, Tests: []TestOption{tc.opt}}); err != nil || !repV.Passed {
			t.Fatalf("vitest cache isolation (%s) failed: report=%+v err=%v", tc.name, repV, err)
		}
		if entries, err := os.ReadDir(sharedNM); err != nil || len(entries) != 0 {
			t.Fatalf("vitest (%s) wrote into shared node_modules %q: entries=%v err=%v", tc.name, sharedNM, entries, err)
		}
		if !tc.probeCache {
			continue
		}
		rawCache, err := os.ReadFile(filepath.Join(tc.dir, "resolved-cache.txt"))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		resolvedCache := filepath.Clean(strings.TrimSpace(string(rawCache)))
		if relCache, relErr := filepath.Rel(absTmpV, resolvedCache); relErr != nil || relCache == ".." || strings.HasPrefix(relCache, ".."+string(filepath.Separator)) {
			t.Fatalf("vitest (%s) cacheDir %q escaped opts.TempDir %q", tc.name, resolvedCache, absTmpV)
		}
		assertPathAbsent(t, resolvedCache)
	}
	assertPathAbsent(t, filepath.Join(dirV, ".vite"))
	if matches, _ := filepath.Glob(filepath.Join(dirV, "vitest.config.*timestamp*")); len(matches) != 0 {
		t.Fatalf("vitest left config temp files in worktree: %v", matches)
	}
}
