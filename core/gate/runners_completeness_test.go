package gate

import (
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
)

func TestStructuredRunnerCompleteness(t *testing.T) {
	realVenv := createRealPytestVenv(t, t.TempDir())
	vitestNM := findVitestNodeModules(t)

	t.Run("go_failfast_and_panic_all", checkGoAllFailFastCompleteness)
	t.Run("pytest_exitfirst_all", func(t *testing.T) { checkPytestAllFailFastCompleteness(t, realVenv) })
	t.Run("vitest_bail_all", func(t *testing.T) { checkVitestAllBailCompleteness(t, vitestNM) })
	t.Run("go_executable_example_and_tags", checkGoExecutableDiscoveryAndAll)
}

func checkGoAllFailFastCompleteness(t *testing.T) {
	// Same-package -failfast: Test0Pass runs, Test1Fail fails, Test2Unrun is skipped -> Completed=false.
	dir := t.TempDir()
	writeTestFiles(t, dir, map[string]string{
		"go.mod": "module example.org/ff\n\ngo 1.26\n",
		"a_test.go": `package ff
import "testing"
func Test0Pass(t *testing.T) {}
func Test1Fail(t *testing.T) { t.Fatal("boom") }
func Test2Unrun(t *testing.T) { t.Fatal("unrun must not execute under failfast") }`,
	})
	_, tr := mustFailSingleTest(t, dir, TestOption{Runner: "go", All: true, Args: []string{"-failfast"}}, false, false)
	if !reflect.DeepEqual(tr.Passed, []string{".::Test0Pass"}) || len(tr.Failed) != 1 || tr.Failed[0].ID != ".::Test1Fail" {
		t.Fatalf("go -failfast same-pkg report = %+v", tr)
	}

	// Control: when the failing test is the last test and every test ran, Completed=true even with -failfast.
	lastDir := t.TempDir()
	writeTestFiles(t, lastDir, map[string]string{
		"go.mod": "module example.org/fflast\n\ngo 1.26\n",
		"a_test.go": `package fflast
import "testing"
func Test0Pass(t *testing.T) {}
func Test1Fail(t *testing.T) { t.Fatal("boom") }`,
	})
	_, lastTr := mustFailSingleTest(t, lastDir, TestOption{Runner: "go", All: true, Args: []string{"-failfast"}}, true, false)
	if !reflect.DeepEqual(lastTr.Passed, []string{".::Test0Pass"}) || len(lastTr.Failed) != 1 || lastTr.Failed[0].ID != ".::Test1Fail" {
		t.Fatalf("go -failfast all-ran control report = %+v", lastTr)
	}

	// Multi-package -p 1 -failfast: pkg1 fails before pkg2 starts -> Completed=false.
	multiDir := t.TempDir()
	writeTestFiles(t, multiDir, map[string]string{
		"go.mod":         "module example.org/ffmulti\n\ngo 1.26\n",
		"pkg1/a_test.go": "package pkg1\nimport \"testing\"\nfunc TestFail1(t *testing.T) { t.Fatal(\"p1\") }\n",
		"pkg2/b_test.go": "package pkg2\nimport \"testing\"\nfunc TestUnrun2(t *testing.T) {}\n",
	})
	_, multiTr := mustFailSingleTest(t, multiDir, TestOption{Runner: "go", All: true, Args: []string{"-p", "1", "-failfast"}}, false, false)
	if len(multiTr.Failed) != 1 || multiTr.Failed[0].ID != "pkg1::TestFail1" || len(multiTr.Passed) != 0 {
		t.Fatalf("go -p 1 -failfast multi-pkg report = %+v", multiTr)
	}

	// Mid-package panic without -failfast crashes before Test2Unrun runs -> Completed=false.
	panicDir := t.TempDir()
	writeTestFiles(t, panicDir, map[string]string{
		"go.mod": "module example.org/ffpanic\n\ngo 1.26\n",
		"a_test.go": `package ffpanic
import "testing"
func Test0Pass(t *testing.T) {}
func Test1Panic(t *testing.T) { panic("crash") }
func Test2Unrun(t *testing.T) {}`,
	})
	_, panicTr := mustFailSingleTest(t, panicDir, TestOption{Runner: "go", All: true}, false, false)
	if !reflect.DeepEqual(panicTr.Passed, []string{".::Test0Pass"}) || len(panicTr.Failed) != 1 || panicTr.Failed[0].ID != ".::Test1Panic" {
		t.Fatalf("go panic All report = %+v", panicTr)
	}
}

func checkPytestAllFailFastCompleteness(t *testing.T, realVenv string) {
	dir := t.TempDir()
	linkDirForTest(t, filepath.Join(dir, ".venv"), realVenv)
	writeTestFiles(t, dir, map[string]string{
		"tests/test_ff.py": `def test_0_pass():
    assert True

def test_1_fail():
    assert 1 == 2

def test_2_unrun():
    assert False
`,
	})
	_, tr := mustFailSingleTest(t, dir, TestOption{Runner: "pytest", All: true, Args: []string{"-x"}}, false, false)
	if !reflect.DeepEqual(tr.Passed, []string{"tests/test_ff.py::test_0_pass"}) || len(tr.Failed) != 1 || tr.Failed[0].ID != "tests/test_ff.py::test_1_fail" {
		t.Fatalf("pytest -x All report = %+v", tr)
	}

	// Control: when -x fails on the last collected test, all collected tests ran -> Completed=true.
	lastDir := t.TempDir()
	linkDirForTest(t, filepath.Join(lastDir, ".venv"), realVenv)
	writeTestFiles(t, lastDir, map[string]string{
		"tests/test_last.py": "def test_0_pass():\n    assert True\ndef test_1_fail():\n    assert 1 == 2\n",
	})
	_, lastTr := mustFailSingleTest(t, lastDir, TestOption{Runner: "pytest", All: true, Args: []string{"-x"}}, true, false)
	if !reflect.DeepEqual(lastTr.Passed, []string{"tests/test_last.py::test_0_pass"}) || len(lastTr.Failed) != 1 {
		t.Fatalf("pytest -x all-ran control report = %+v", lastTr)
	}
}

func checkVitestAllBailCompleteness(t *testing.T, vitestNM string) {
	dir := t.TempDir()
	linkDirForTest(t, filepath.Join(dir, "node_modules"), vitestNM)
	writeTestFiles(t, dir, map[string]string{
		"package.json": `{"type":"module"}`,
		"a.test.mjs": `import { describe, test, expect } from 'vitest';
test('a0', () => { expect(1).toBe(1); });
test.skip('a_skip', () => {});
test('a1', () => { expect(1).toBe(2); });
test('a2', () => { expect(1).toBe(1); });
describe('S2', () => {
  test('b2', () => { expect(1).toBe(1); });
});`,
		"b.test.mjs": `import { test, expect } from 'vitest';
test('b1', () => { expect(1).toBe(1); });`,
	})
	_, tr := mustFailSingleTest(t, dir, TestOption{Runner: "vitest", All: true, Args: []string{"--bail", "1", "--no-file-parallelism"}}, false, false)
	if !reflect.DeepEqual(tr.Passed, []string{"a.test.mjs::a0"}) || len(tr.Failed) != 1 || tr.Failed[0].ID != "a.test.mjs::a1" {
		t.Fatalf("vitest --bail=1 All report = %+v; want only a0 passed (no bail-skipped/pending cases)", tr)
	}
	for _, unrun := range []string{"a.test.mjs::a2", "a.test.mjs::S2 > b2", "b.test.mjs::b1"} {
		if slices.Contains(tr.Passed, unrun) {
			t.Fatalf("unrun vitest case %q wrongly marked Passed: %+v", unrun, tr.Passed)
		}
	}

	// Normal completed run without bail still accounts for explicit test.skip as Passed.
	skipDir := t.TempDir()
	linkDirForTest(t, filepath.Join(skipDir, "node_modules"), vitestNM)
	writeTestFiles(t, skipDir, map[string]string{
		"package.json": `{"type":"module"}`,
		"s.test.mjs":   `import { test, expect } from 'vitest'; test('ok', () => { expect(1).toBe(1); }); test.skip('explicit', () => {});`,
	})
	mustPassSingleTest(t, skipDir, TestOption{Runner: "vitest", All: true}, []string{"s.test.mjs::explicit", "s.test.mjs::ok"})
}

func checkGoExecutableDiscoveryAndAll(t *testing.T) {
	otherOS := "linux"
	if runtime.GOOS == "linux" {
		otherOS = "windows"
	}
	dir := t.TempDir()
	writeTestFiles(t, dir, map[string]string{
		"go.mod": "module example.org/ex\n\ngo 1.26\n",
		"ex_test.go": `package ex
import (
	"fmt"
	"testing"
)
func TestReal(t *testing.T) {}
func Example_doc() {
	fmt.Println("doc only, no output comment")
}
func Example_exec() {
	fmt.Println("ok")
	// Output: ok
}
func Example_empty() {
	// Output:
}
func Example_unordered() {
	fmt.Println("a")
	// Unordered output:
	// a
}`,
		"ignored_test.go":   "//go:build ignore\n\npackage ex\nimport \"testing\"\nfunc TestIgnored(t *testing.T) { t.Fatal(\"ignored\") }\n",
		"other_test.go":     "//go:build " + otherOS + "\n\npackage ex\nimport \"testing\"\nfunc TestOtherOS(t *testing.T) { t.Fatal(\"other os\") }\n",
		"tagged_test.go":    "//go:build customtag\n\npackage ex\nimport \"testing\"\nfunc TestTagged(t *testing.T) {}\n",
		"not_race_test.go":  "//go:build !race\n\npackage ex\nimport \"testing\"\nfunc TestNotRace(t *testing.T) {}\n",
		"integ_test.go":     "//go:build integration\n\npackage ex\nimport \"testing\"\nfunc TestInteg(t *testing.T) {}\n",
		"not_integ_test.go": "//go:build !integration\n\npackage ex\nimport \"testing\"\nfunc TestNotInteg(t *testing.T) {}\n",
	})
	assertGoDiscoveryCases(t, dir)
	badDir := t.TempDir()
	writeTestFiles(t, badDir, map[string]string{
		"bad_build_test.go": "//go:build (\n\npackage ex\nimport \"testing\"\nfunc TestBrokenTag(t *testing.T) {}\n",
	})
	if got, err := GoFileExecutableTests(badDir, "bad_build_test.go", nil, nil); err == nil {
		t.Fatalf("malformed //go:build must return error, got %v, nil", got)
	}
	if got, err := GoFileExecutableTests(dir, "ex_test.go", []string{"-skip", "["}, nil); err == nil {
		t.Fatalf("invalid -skip regex must return error, got %v, nil", got)
	}
	if got, err := GoFileExecutableTests(dir, "ex_test.go", []string{"-skip", "^TestReal$|^Example_exec$/["}, nil); err == nil {
		t.Fatalf("invalid alternation -skip regex must return error, got %v, nil", got)
	}

	// All mode without customtag passes cleanly without expecting doc-only Example or excluded files.
	mustPassSingleTest(t, dir, TestOption{Runner: "go", All: true}, []string{
		".::Example_empty", ".::Example_exec", ".::Example_unordered", ".::TestNotInteg", ".::TestNotRace", ".::TestReal",
	})
	// All mode with -tags=customtag includes TestTagged and passes.
	mustPassSingleTest(t, dir, TestOption{Runner: "go", All: true, Args: []string{"-tags=customtag"}}, []string{
		".::Example_empty", ".::Example_exec", ".::Example_unordered", ".::TestNotInteg", ".::TestNotRace", ".::TestReal", ".::TestTagged",
	})
	// All mode with GOFLAGS=-tags=integration runs TestInteg and excludes TestNotInteg.
	rep, err := Run(t.Context(), dir, nil, Options{
		TempDir: t.TempDir(), Env: map[string]string{"GOFLAGS": "-tags=integration"},
		Tests: []TestOption{{Runner: "go", All: true}},
	})
	if err != nil || !rep.Passed || len(rep.Commands) != 1 || rep.Commands[0].TestReport == nil || !rep.Commands[0].TestReport.Completed {
		t.Fatalf("go All with GOFLAGS=-tags=integration: rep=%+v err=%v", rep, err)
	}
	wantInteg := []string{".::Example_empty", ".::Example_exec", ".::Example_unordered", ".::TestInteg", ".::TestNotRace", ".::TestReal"}
	if !reflect.DeepEqual(rep.Commands[0].TestReport.Passed, wantInteg) {
		t.Fatalf("go All GOFLAGS Passed = %v; want %v", rep.Commands[0].TestReport.Passed, wantInteg)
	}
	assertGoInvalidRunPreTestError(t, dir)
}

func assertGoInvalidRunPreTestError(t *testing.T, dir string) {
	t.Helper()
	// Selected mode must preserve invalid -run from Args or GOFLAGS as PreTestError instead of overwriting it.
	selCase := []TestCase{{ID: ".::TestReal", File: "ex_test.go", Name: "TestReal"}}
	mustFailSingleTest(t, dir, TestOption{Runner: "go", Args: []string{"-run", "["}, Cases: selCase}, false, true)
	badRunRep, badRunErr := Run(t.Context(), dir, nil, Options{
		TempDir: t.TempDir(), Env: map[string]string{"GOFLAGS": "-run=["},
		Tests: []TestOption{{Runner: "go", Cases: selCase}},
	})
	if badRunErr == nil || badRunRep.Passed || len(badRunRep.Commands) != 1 || badRunRep.Commands[0].TestReport == nil || !badRunRep.Commands[0].TestReport.PreTestError {
		t.Fatalf("selected Go with invalid GOFLAGS=-run=[: rep=%+v err=%v; want PreTestError", badRunRep, badRunErr)
	}
}

func assertGoDiscoveryCases(t *testing.T, dir string) {
	t.Helper()
	goflagsEnv := map[string]string{"GOFLAGS": "-tags=integration"}
	for _, tc := range []struct {
		file string
		args []string
		env  map[string]string
		want map[string]bool
	}{
		{"ex_test.go", nil, nil, map[string]bool{"TestReal": true, "Example_exec": true, "Example_empty": true, "Example_unordered": true}},
		{"ignored_test.go", nil, nil, map[string]bool{}},
		{"other_test.go", nil, nil, map[string]bool{}},
		{"tagged_test.go", nil, nil, map[string]bool{}},
		{"integ_test.go", nil, nil, map[string]bool{}},
		{"tagged_test.go", []string{"-tags=customtag"}, nil, map[string]bool{"TestTagged": true}},
		{"not_race_test.go", []string{"-race"}, nil, map[string]bool{}},
		{"integ_test.go", nil, goflagsEnv, map[string]bool{"TestInteg": true}},
		{"not_integ_test.go", nil, goflagsEnv, map[string]bool{}},
		{"integ_test.go", []string{"-tags=customtag"}, goflagsEnv, map[string]bool{}},
		{"ex_test.go", []string{"-skip", "^TestReal$"}, nil, map[string]bool{"Example_exec": true, "Example_empty": true, "Example_unordered": true}},
		{"ex_test.go", []string{"-skip="}, nil, map[string]bool{"TestReal": true, "Example_exec": true, "Example_empty": true, "Example_unordered": true}},
		{"ex_test.go", []string{"-skip", "^TestReal$/^sub$"}, nil, map[string]bool{"TestReal": true, "Example_exec": true, "Example_empty": true, "Example_unordered": true}},
		{"ex_test.go", []string{"-run", "^TestReal$"}, nil, map[string]bool{"TestReal": true}},
		{"ex_test.go", []string{"-run", "^TestReal$/^sub$|^Example_exec$"}, nil, map[string]bool{"TestReal": true, "Example_exec": true}},
		{"ex_test.go", []string{"-skip", "^TestReal$|^Example_exec$/^sub$"}, nil, map[string]bool{"Example_exec": true, "Example_empty": true, "Example_unordered": true}},
		{"ex_test.go", []string{"-skip", "^Example_exec$/^sub$|^TestReal$"}, nil, map[string]bool{"Example_exec": true, "Example_empty": true, "Example_unordered": true}},
		{"ex_test.go", nil, map[string]string{"GOFLAGS": "-skip=^TestReal$"}, map[string]bool{"Example_exec": true, "Example_empty": true, "Example_unordered": true}},
	} {
		got, err := GoFileExecutableTests(dir, tc.file, tc.args, tc.env)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("GoFileExecutableTests(%s, %v, %v) = %v, %v; want %v", tc.file, tc.args, tc.env, got, err, tc.want)
		}
	}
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
