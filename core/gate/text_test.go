package gate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func oneFailureItem(t *testing.T, command CommandResult) FailureItem {
	t.Helper()
	items := FailureItems(Report{Commands: []CommandResult{command}})
	if len(items) != 1 || items[0].Key == "" {
		t.Fatalf("expected one comparable failure item, got %+v", items)
	}
	if !reflect.DeepEqual(items[0].Argv, command.Argv) {
		t.Fatalf("failure argv = %q, want %q", items[0].Argv, command.Argv)
	}
	return items[0]
}

func checkGoFailureItems(t *testing.T) {
	command := CommandResult{Argv: []string{"go", "test", "./..."}, ExitCode: 1, Stdout: []byte(
		"--- FAIL: TestParent (0.12s)\n    --- FAIL: TestParent/a (0.12s)\n        --- FAIL: TestParent/a/leaf (0.12s)\n" +
			"    --- FAIL: TestParent/b (0.00s)\nFAIL\nFAIL\tm/a\t0.13s\n" +
			"--- FAIL: TestParent (0.00s)\nFAIL\nFAIL\tm/b\t0.04s\n" +
			"--- FAIL: TestParent (0.00s)\n    --- FAIL: TestParent/a/leaf (0.00s)\nFAIL\nFAIL\tm/c\t0.04s\n" +
			"--- FAIL: TestParent/a (0.00s)\nFAIL\tm/a\n--- FAIL: TestNoPackage (0.00s)\nFAIL\n")}
	items := FailureItems(Report{Commands: []CommandResult{command}})
	want := []string{"m/a TestParent/a/leaf", "m/a TestParent/b", "m/b TestParent", "m/c TestParent/a/leaf"}
	var got []string
	seen := map[string]bool{}
	for _, item := range items {
		if item.Kind != FailureGoTest || item.Key == "" || seen[item.Key] || !reflect.DeepEqual(item.Argv, command.Argv) {
			t.Fatalf("invalid or duplicate Go failure: %+v", item)
		}
		seen[item.Key] = true
		got = append(got, item.Package+" "+item.Test)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("failures = %v, want %v", got, want)
	}

	command.Stdout = []byte("--- FAIL: TestParent (0.22s)\n    --- FAIL: TestParent/a/leaf (0.20s)\n        different diagnostic\nFAIL\nFAIL\tm/a\t0.23s\n")
	if item := oneFailureItem(t, command); item.Key != items[0].Key {
		t.Fatalf("time or diagnostic changed the leaf identity: %+v", item)
	}
	base := oneFailureItem(t, command)
	command.Argv = []string{"go", "test", "-race", "./..."}
	if item := oneFailureItem(t, command); item.Key == base.Key || item.TestKey != base.TestKey {
		t.Fatalf("different argv must change command identity but preserve test identity: %+v", item)
	}
	checkGoTestByteIdentity(t)
	command.Argv = []string{"./checks", "a b"}
	joined := oneFailureItem(t, command)
	command.Argv = []string{"./checks", "a", "b"}
	if split := oneFailureItem(t, command); split.Key == joined.Key {
		t.Fatalf("Go leaf identity lost argv boundaries: %+v, %+v", joined, split)
	}
	checkFailedGoPackages(t)
}

func checkFailedGoPackages(t *testing.T) {
	t.Helper()
	for _, tc := range []struct {
		name string
		cmd  CommandResult
		want []string
	}{
		{"test and panic and build and setup", CommandResult{
			ExitCode: 1,
			Stdout:   []byte("--- FAIL: TestA (0.01s)\nFAIL\tm/a\t0.02s\npanic: boom\nFAIL\tm/b\t0.03s\nFAIL\tm/c [setup failed]\r\n"),
			Stderr:   []byte("# m/d\na.go:1:1: syntax error\nFAIL\tm/d [build failed]\nFAIL\tm/a\t0.02s\n"),
		}, []string{"m/a", "m/b", "m/c", "m/d"}},
		{"no package line", CommandResult{ExitCode: 1, Stdout: []byte("FAIL\nFAIL m/space\n")}, nil},
		{"truncated stdout", CommandResult{ExitCode: 1, Stdout: []byte("FAIL\tm/a\t0.01s\n"), StdoutTruncated: true}, nil},
		{"truncated stderr", CommandResult{ExitCode: 1, Stdout: []byte("FAIL\tm/a\t0.01s\n"), StderrTruncated: true}, nil},
		{"skipped", CommandResult{Skipped: "no affected packages", Stdout: []byte("FAIL\tm/a\t0.01s\n")}, nil},
	} {
		t.Run("packages_"+tc.name, func(t *testing.T) {
			if got := FailedGoPackages(tc.cmd); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("FailedGoPackages = %v; want %v", got, tc.want)
			}
		})
	}
}

func checkGoTestByteIdentity(t *testing.T) {
	t.Helper()
	var items []FailureItem
	for _, pair := range [][2]string{{"m/pkg", "TestX/\x80"}, {"m/pkg", "TestX/\x81"}, {"m/pkg\x80", "TestX"}, {"m/pkg\x81", "TestX"}} {
		command := CommandResult{Argv: []string{"check"}, ExitCode: 1,
			Stdout: []byte("--- FAIL: " + pair[1] + " (0.00s)\nFAIL\t" + pair[0] + "\n")}
		items = append(items, oneFailureItem(t, command))
	}
	data, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	var decoded []FailureItem
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	for _, item := range decoded {
		if item.TestKey == "" || seen[item.TestKey] {
			t.Fatalf("raw package/test identity lost in JSON: %s", data)
		}
		seen[item.TestKey] = true
	}
	if decoded[0].Test != decoded[1].Test || decoded[2].Package != decoded[3].Package {
		t.Fatal("fixture did not exercise lossy display strings")
	}
}

func checkGoFailureGrammar(t *testing.T) {
	const sample = "\t  --- FAIL: TestX/leaf (diagnostic example\n"
	for _, tc := range []struct {
		name, stdout, stderr string
		wantKind, wantPkg    string
		wantCount            int
	}{
		{"wrapper diagnostic", "diagnostic:\n" + sample + "FAIL\nFAIL\tm/pkg\r\nFAIL\tm/other\n", "", FailureGoTest, "m/pkg", 2},
		{"stderr only", "", sample + "FAIL\tm/pkg\n", FailureGoPackage, "m/pkg", 1},
		{"package in stderr", sample, "FAIL\tm/pkg\n", FailureGoPackage, "m/pkg", 1},
		{"no package line", sample + "FAIL\nFAIL m/pkg\n", "", FailureCommand, "", 1},
		{"package before test", "FAIL\tm/pkg\n" + sample, "", FailureGoPackage, "m/pkg", 1},
		{"no name delimiter", "--- FAIL: TestX/leaf\nFAIL\tm/pkg\n", "", FailureGoPackage, "m/pkg", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := CommandResult{Argv: []string{"go", "test", "./a"}, ExitCode: 1, Stdout: []byte(tc.stdout), Stderr: []byte(tc.stderr)}
			if tc.name == "wrapper diagnostic" {
				command.Argv = []string{"./checks"}
			}
			items := FailureItems(Report{Commands: []CommandResult{command}})
			if len(items) != tc.wantCount {
				t.Fatalf("items = %+v; want count %d", items, tc.wantCount)
			}
			first := items[0]
			if tc.name == "wrapper diagnostic" {
				if items[0].Kind != FailureGoPackage || items[0].Package != "m/other" || items[1].Kind != FailureGoTest || items[1].Package != "m/pkg" || items[1].Test != "TestX/leaf" {
					t.Fatalf("wrapper diagnostic items = %+v", items)
				}
				return
			}
			if first.Kind != tc.wantKind || first.Package != tc.wantPkg || first.Key == "" {
				t.Fatalf("want kind=%s pkg=%q, got %+v", tc.wantKind, tc.wantPkg, first)
			}
		})
	}
}

func checkGoPackageFailureItems(t *testing.T) {
	command := CommandResult{
		Argv:           []string{"go", "test", "./a", "./b", "./c", "./d"},
		DefinitionArgv: []string{"go", "test", "{affected}"},
		ExitCode:       1,
		Stdout:         []byte("--- FAIL: TestA (0.01s)\nFAIL\tm/a\t0.02s\npanic: boom\nFAIL\tm/b\t0.03s\nFAIL\tm/c [setup failed]\r\n"),
		Stderr:         []byte("# m/d\na.go:1:1: syntax error\nFAIL\tm/d [build failed]\n"),
	}
	items := FailureItems(Report{Commands: []CommandResult{command}})
	want := []struct{ kind, pkg, test string }{
		{FailureGoTest, "m/a", "TestA"},
		{FailureGoPackage, "m/b", ""},
		{FailureGoPackage, "m/c", "[setup failed]"},
		{FailureGoPackage, "m/d", "[build failed]"},
	}
	if len(items) != len(want) {
		t.Fatalf("items = %+v; want %d", items, len(want))
	}
	seenKey := map[string]bool{}
	for i, w := range want {
		got := items[i]
		if got.Kind != w.kind || got.Package != w.pkg || got.Test != w.test {
			t.Fatalf("item[%d] = %+v; want %+v", i, got, w)
		}
		if got.Key == "" || got.TestKey == "" || seenKey[got.Key] || !reflect.DeepEqual(got.Argv, command.DefinitionArgv) {
			t.Fatalf("item[%d] identity/argv = %+v", i, got)
		}
		seenKey[got.Key] = true
	}
	checkGoPackageKeyVariations(t)
}

func checkGoPackageKeyVariations(t *testing.T) {
	t.Helper()
	base := oneFailureItem(t, CommandResult{Argv: []string{"go", "test", "./b"}, ExitCode: 1, Stdout: []byte("panic: x\nFAIL\tm/b\t0.11s\n")})
	sameTime := oneFailureItem(t, CommandResult{Argv: []string{"go", "test", "./b"}, ExitCode: 1, Stdout: []byte("panic: x\nFAIL\tm/b\t0.99s\n")})
	buildFail := oneFailureItem(t, CommandResult{Argv: []string{"go", "test", "./b"}, ExitCode: 1, Stderr: []byte("FAIL\tm/b [build failed]\n")})
	otherArgv := oneFailureItem(t, CommandResult{Argv: []string{"go", "test", "-race", "./b"}, ExitCode: 1, Stdout: []byte("FAIL\tm/b\t0.11s\n")})
	if base.Kind != FailureGoPackage || base.Key != sameTime.Key || base.TestKey != sameTime.TestKey {
		t.Fatalf("elapsed time changed go_package identity: %+v vs %+v", base, sameTime)
	}
	if buildFail.Key == base.Key || buildFail.TestKey == base.TestKey {
		t.Fatalf("marker change kept go_package identity: %+v vs %+v", base, buildFail)
	}
	if otherArgv.Key == base.Key || otherArgv.TestKey != base.TestKey {
		t.Fatalf("argv change must alter Key and keep TestKey: %+v vs %+v", base, otherArgv)
	}
}

func checkJUnitFailureItems(t *testing.T) {
	defArgv := []string{"npm", "--prefix", "web", "run", "gate", "--", "test", "{changed-file}"}
	xmlData := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<testsuites>
  <testsuite name="suite1">
    <testcase classname="src/screens/board/Navigation.test.tsx" file="src\screens\board\Navigation.test.tsx" name="passes"/>
    <testcase classname="src/screens/board/Navigation.test.tsx" file="src\screens\board\Navigation.test.tsx" name="skips"><skipped/></testcase>
    <testcase classname="src/screens/board/Navigation.test.tsx" file="src\screens\board\Navigation.test.tsx" name="fails with failure"><failure message="boom">trace</failure></testcase>
    <testcase classname="src/screens/board/Search.test.tsx" file="src/screens/board/Search.test.tsx" name="fails with error"><error message="err">trace</error></testcase>
    <testcase classname="e2e/detail-return.spec.ts" name="restores scroll"><failure message="28 != 48"/></testcase>
  </testsuite>
</testsuites>`)
	cmd := CommandResult{
		Argv:            []string{"npm", "--prefix", "web", "run", "gate", "--", "test", "/tmp/run-1/changed-1.txt"},
		DefinitionArgv:  defArgv,
		ExitCode:        1,
		StdoutTruncated: true, // JUnit is parsed before truncation checks.
		JUnit:           &JUnitResult{Root: "web", Data: xmlData},
	}
	items := FailureItems(Report{Commands: []CommandResult{cmd}})
	if len(items) != 3 {
		t.Fatalf("junit items = %+v; want 3", items)
	}
	wantFiles := []string{"web/src/screens/board/Navigation.test.tsx", "web/src/screens/board/Search.test.tsx", "web/e2e/detail-return.spec.ts"}
	wantNames := []string{"fails with failure", "fails with error", "restores scroll"}
	keys := map[string]bool{}
	for i, item := range items {
		if item.Kind != FailureJUnit || item.Key == "" || item.TestKey == "" || keys[item.Key] {
			t.Fatalf("invalid or duplicate junit item[%d]: %+v", i, item)
		}
		if item.File != wantFiles[i] || item.Test != wantNames[i] || !reflect.DeepEqual(item.Argv, defArgv) {
			t.Fatalf("junit item[%d] = %+v; want file=%q test=%q argv=%q", i, item, wantFiles[i], wantNames[i], defArgv)
		}
		keys[item.Key] = true
	}
	checkJUnitSpecialCases(t, defArgv)
}

func checkJUnitSpecialCases(t *testing.T, defArgv []string) {
	t.Helper()
	// Vitest unhandled error keeps TestKey across changing error messages, and leaves File empty when file attr is absent.
	unhandled := func(fileAttr, msg string) FailureItem {
		xml := fmt.Sprintf(`<testsuite><testcase classname="vitest unhandled errors"%s name="Unhandled Rejection: %s"><error/></testcase></testsuite>`, fileAttr, msg)
		items := FailureItems(Report{Commands: []CommandResult{{DefinitionArgv: defArgv, ExitCode: 1, JUnit: &JUnitResult{Root: "web", Data: []byte(xml)}}}})
		if len(items) != 1 {
			t.Fatalf("unhandled items = %+v", items)
		}
		return items[0]
	}
	u1 := unhandled(` file="src/app.test.tsx"`, "port 51234 refused")
	u2 := unhandled(` file="src/app.test.tsx"`, "port 59999 refused")
	uNoFile := unhandled("", "port 51234 refused")
	if u1.File != "web/src/app.test.tsx" || u1.TestKey != u2.TestKey || u1.Key == "" || uNoFile.File != "" {
		t.Fatalf("unhandled identity: u1=%+v u2=%+v noFile=%+v", u1, u2, uNoFile)
	}
	// (outside tests) without file attribute produces empty File so reuse treats the command as uncovered.
	outsideXML := `<testsuites><testsuite><testcase classname="(outside tests)" name="Error: fixture boom"><error/></testcase></testsuite></testsuites>`
	outside := FailureItems(Report{Commands: []CommandResult{{DefinitionArgv: defArgv, ExitCode: 1, JUnit: &JUnitResult{Root: "web/e2e", Data: []byte(outsideXML)}}}})
	if len(outside) != 1 || outside[0].Kind != FailureJUnit || outside[0].File != "" || outside[0].Key == "" {
		t.Fatalf("outside tests item = %+v", outside)
	}
	// Missing file, malformed XML, or zero failed testcases fall back to a command item (or nil when truncated).
	for _, tc := range []struct {
		name      string
		res       *JUnitResult
		truncated bool
		wantCount int
	}{
		{"missing file", &JUnitResult{Root: "web", Err: os.ErrNotExist}, false, 1},
		{"malformed xml", &JUnitResult{Root: "web", Data: []byte("<testsuites><broken")}, false, 1},
		{"wrong root", &JUnitResult{Root: "web", Data: []byte("<html/>")}, false, 1},
		{"zero failures", &JUnitResult{Root: "web", Data: []byte(`<testsuite><testcase classname="a.test.ts" name="ok"/></testsuite>`)}, false, 1},
		{"fallback truncated", &JUnitResult{Root: "web", Err: os.ErrNotExist}, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := CommandResult{Argv: defArgv, ExitCode: 1, Stderr: []byte("runner crashed"), StdoutTruncated: tc.truncated, JUnit: tc.res}
			items := FailureItems(Report{Commands: []CommandResult{cmd}})
			if len(items) != tc.wantCount {
				t.Fatalf("items = %+v; want %d", items, tc.wantCount)
			}
			if tc.wantCount == 1 && (items[0].Kind != FailureCommand || items[0].Key == "") {
				t.Fatalf("expected command fallback, got %+v", items[0])
			}
		})
	}
}

func assertFileAbsent(t *testing.T, target string) {
	t.Helper()
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file %q still present: %v", target, err)
	}
}

func checkJUnitRunLifecycle(t *testing.T) {
	const relPath = "web/test-results/junit/vitest.xml"
	const freshXML = `<testsuite><testcase classname="src/a.test.tsx" file="src/a.test.tsx" name="case1"><failure/></testcase></testsuite>`
	junitOpt := &JUnitOptions{Path: relPath, Root: "web"}
	t.Run("stale removed before run", func(t *testing.T) {
		dir := t.TempDir()
		absPath := filepath.Join(dir, filepath.FromSlash(relPath))
		if err := os.MkdirAll(filepath.Dir(absPath), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(absPath, []byte(freshXML), 0600); err != nil {
			t.Fatal(err)
		}
		report, err := Run(context.Background(), dir, [][]string{childArgs("fail")}, Options{CommandOptions: []CommandOptions{{JUnit: junitOpt}}})
		if err == nil || report.Passed {
			t.Fatalf("expected failure: report=%+v err=%v", report, err)
		}
		assertFileAbsent(t, absPath)
		if items := FailureItems(report); len(items) != 1 || items[0].Kind != FailureCommand {
			t.Fatalf("stale junit file leaked into failure items: %+v", items)
		}
	})
	t.Run("truncated fail reads and cleans", func(t *testing.T) {
		dir := t.TempDir()
		cmdDef := childArgs("write-file", relPath, freshXML, "1", "truncate")
		report, err := Run(context.Background(), dir, [][]string{cmdDef}, Options{OutputLimit: 16, CommandOptions: []CommandOptions{{JUnit: junitOpt}}})
		if err == nil || report.Passed || !report.Commands[0].StdoutTruncated {
			t.Fatalf("expected truncated failing run: report=%+v err=%v", report, err)
		}
		assertFileAbsent(t, filepath.Join(dir, filepath.FromSlash(relPath)))
		items := FailureItems(report)
		if len(items) != 1 || items[0].Kind != FailureJUnit || items[0].File != "web/src/a.test.tsx" || items[0].Test != "case1" {
			t.Fatalf("junit items = %+v", items)
		}
	})
	t.Run("pass cleans", func(t *testing.T) {
		dir := t.TempDir()
		report, err := Run(context.Background(), dir, [][]string{childArgs("write-file", relPath, freshXML, "0")}, Options{CommandOptions: []CommandOptions{{JUnit: junitOpt}}})
		if err != nil || !report.Passed {
			t.Fatalf("expected passing run: report=%+v err=%v", report, err)
		}
		assertFileAbsent(t, filepath.Join(dir, filepath.FromSlash(relPath)))
	})
}

func checkGoJSONFailures(t *testing.T) {
	const stream = `{"Action":"start","Package":"m/a"}
{"Action":"output","Package":"m/a","Test":"TestX","Output":"--- FAIL: TestX (0.12s)\n"}
{"Action":"fail","Package":"m/a","Test":"TestX","Elapsed":0.12}
{"Action":"fail","Package":"m/a","Elapsed":0.13}
`
	command := CommandResult{Argv: []string{"go", "test", "-json", "./a"}, ExitCode: 1, Stdout: []byte(stream)}
	base := oneFailureItem(t, command)
	command.Stdout = []byte(strings.Replace(stream, "0.13", "0.14", 1))
	next := oneFailureItem(t, command)
	if base.Kind != FailureCommand || next.Kind != FailureCommand || base.Key == next.Key {
		t.Fatalf("JSON must yield a command fingerprint that changes with the bytes: %+v, %+v", base, next)
	}
}

func checkTruncatedFailureItems(t *testing.T) {
	const goOutput = "--- FAIL: TestX (0.00s)\nFAIL\tm/pkg\t0.01s\n"
	for _, tc := range []struct {
		name, stdout, stderr             string
		stdoutTruncated, stderrTruncated bool
	}{
		{"command stdout", "partial diagnostic", "", true, false},
		{"command stderr", "", "partial diagnostic", false, true},
		{"complete Go block before clipped stdout", goOutput + "--- FAIL: TestY (0.", "", true, false},
		{"complete Go stdout with clipped stderr", goOutput, "partial diagnostic", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := CommandResult{Argv: []string{"go", "test", "./..."}, ExitCode: 1, Stdout: []byte(tc.stdout), Stderr: []byte(tc.stderr),
				StdoutTruncated: tc.stdoutTruncated, StderrTruncated: tc.stderrTruncated}
			if items := FailureItems(Report{Commands: []CommandResult{command}}); len(items) != 0 {
				t.Fatalf("truncated command produced items: %+v", items)
			}
		})
	}
}

func checkBaseFailureItems(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name     string
		argv     []string
		wantKind string
	}{
		{"base fails", childArgs("fail"), ""},
		{"base process terminated", childArgs("killed"), ""},
		{"base fails to start", []string{filepath.Join(dir, "absent")}, FailureCommand},
		{"base passes", childArgs("args", "base output"), "base_passed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := processContext(t)
			defer cancel()
			opts := Options{CommandOptions: []CommandOptions{{ExpectFailure: true}}}
			report, err := Run(ctx, dir, [][]string{tc.argv}, opts)
			if ctx.Err() != nil || len(report.Commands) != 1 || (err != nil) != (tc.wantKind != "") {
				t.Fatalf("unexpected run: report=%+v err=%v ctx=%v", report, err, ctx.Err())
			}
			if tc.wantKind == "" {
				if items := FailureItems(report); len(items) != 0 {
					t.Fatalf("expected failure counted: %+v", items)
				}
				return
			}
			item := oneFailureItem(t, report.Commands[0])
			if item.Kind != tc.wantKind {
				t.Fatalf("item = %+v; want one %s for %q", item, tc.wantKind, tc.argv)
			}
			if tc.wantKind == "base_passed" {
				checkBasePassIdentity(t, report.Commands[0], item.Key)
			}
		})
	}
	report := Report{Commands: []CommandResult{
		{Argv: []string{"check", "{affected}"}, ExpectFailure: true, Skipped: "no affected packages"},
		{Argv: []string{"check"}, ExitCode: 0},
	}}
	if got := FailureItems(report); len(got) != 0 {
		t.Fatalf("skipped or successful command counted as failure: %+v", got)
	}
}

func checkBasePassIdentity(t *testing.T, base CommandResult, key string) {
	t.Helper()
	base.Stdout, base.Stderr = []byte("different successful output"), []byte("partial diagnostic")
	base.StdoutTruncated, base.StderrTruncated = true, true
	if next := oneFailureItem(t, base); next.Kind != FailureBasePassed || next.Key != key {
		t.Fatalf("base pass identity depends on output: %+v, want key %s", next, key)
	}
	base.Argv = childArgs("args", "other check")
	if next := oneFailureItem(t, base); next.Key == key {
		t.Fatalf("different base command has the same identity: %+v", next)
	}
}

func checkCommandFailureIdentity(t *testing.T) {
	argv := []string{"checker", "a b"}
	for _, tc := range []struct {
		name string
		a, b CommandResult
	}{
		{"same bytes", CommandResult{Argv: argv, ExitCode: 1, Stdout: []byte("same\n"), Stderr: []byte("same\x80\n")}, CommandResult{Argv: argv, ExitCode: 1, Stdout: []byte("same\n"), Stderr: []byte("same\x80\n")}},
		{"non-UTF-8 output", CommandResult{Argv: argv, ExitCode: 1, Stderr: []byte("diagnostic: \x80\n")}, CommandResult{Argv: argv, ExitCode: 1, Stderr: []byte("diagnostic: \x81\n")}},
		{"stream boundary", CommandResult{Argv: argv, ExitCode: 1, Stdout: []byte("a\nb"), Stderr: []byte("c")}, CommandResult{Argv: argv, ExitCode: 1, Stdout: []byte("a"), Stderr: []byte("b\nc")}},
		{"argv boundary", CommandResult{Argv: argv, ExitCode: 1}, CommandResult{Argv: []string{"checker", "a", "b"}, ExitCode: 1}},
		{"exit code", CommandResult{Argv: argv, ExitCode: 1}, CommandResult{Argv: argv, ExitCode: 2}},
		{"before summary tail", CommandResult{Argv: argv, ExitCode: 1, Stdout: []byte("first\n" + strings.Repeat("x", 20<<10))}, CommandResult{Argv: argv, ExitCode: 1, Stdout: []byte("other\n" + strings.Repeat("x", 20<<10))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := oneFailureItem(t, tc.a), oneFailureItem(t, tc.b)
			data, err := json.Marshal([]FailureItem{a, b})
			if err != nil {
				t.Fatal(err)
			}
			var decoded []FailureItem
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatal(err)
			}
			if a.Kind != FailureCommand || b.Kind != FailureCommand || !reflect.DeepEqual(decoded, []FailureItem{a, b}) {
				t.Fatalf("command failures did not survive JSON: %s", data)
			}
			if equal := decoded[0].Key == decoded[1].Key; equal != (tc.name == "same bytes") {
				t.Fatalf("unexpected identity comparison after JSON: %s", data)
			}
		})
	}
}

func checkFailureTextNormalization(t *testing.T) {
	for _, tc := range []struct {
		name, base, next string
		argv             []string
		same             bool
	}{
		{"vitest start and duration",
			" Start at  15:02:03\n Duration  1.23s (transform 120ms, setup 0ms, collect 45ms, tests 890ms)\nFAIL src/a.test.tsx\n",
			" Start at  16:44:59\n Duration  4.56s (transform 99ms, setup 2ms, collect 12ms, tests 3.12s)\nFAIL src/a.test.tsx\n",
			[]string{"npm", "--prefix", "web", "run", "test"}, true},
		{"playwright duration",
			"  1 failed\n    detail-return.spec.ts:171 (28.5s)\n",
			"  1 failed\n    detail-return.spec.ts:171 (31.2s)\n",
			[]string{"npx", "playwright", "test"}, true},
		{"go ok elapsed",
			"ok  \tm/a\t1.23s\nvet: a.go:1: error\n",
			"ok  \tm/a\t0.45s\nvet: a.go:1: error\n",
			[]string{"go", "vet", "./..."}, true},
		{"micro and nano and minutes",
			"step 500ns 12µs 13μs 1m2.3s 2.5m failed\n",
			"step 999ns 44µs 88μs 3m9.1s 4.0m failed\n",
			[]string{"checker"}, true},
		{"rfc3339 timestamp",
			`{"time":"2026-11-25T15:02:03Z","msg":"boom"}` + "\n",
			`{"time":"2026-11-25T16:10:00.123456+09:00","msg":"boom"}` + "\n",
			[]string{"checker"}, true},
		{"engine temp paths windows and unix",
			`open I:\project\igor-theora\.theora\tmp\run-5289-gate\changed-1.txt: denied` + "\n",
			`open /home/dev/repo/.theora/tmp/run-5290-gate/changed-2.txt: denied` + "\n",
			[]string{"checker"}, true},
		{"engine temp path relative",
			`open .theora/tmp/run-1-checks/input.txt: denied` + "\n",
			`open .theora\tmp\run-2-gate\other.txt: denied` + "\n",
			[]string{"checker"}, true},
		{"loopback ports",
			"connect http://127.0.0.1:51234/api http://localhost:4173/ http://[::1]:8080/health refused\n",
			"connect http://127.0.0.1:59999/api http://localhost:4174/ http://[::1]:9090/health refused\n",
			[]string{"npx", "playwright", "test"}, true},
		{"uicheck evidence and elapsed",
			"uicheck: 2 screens, 3 questions, 7s, 454 tokens\nuicheck: captures I:\\project\\igor-theora\\.theora\\evidence\\uicheck\\cc08b5cac-1732512000\nuicheck: FAIL\n",
			"uicheck: 2 screens, 3 questions, 14s, 454 tokens\nuicheck: captures /work/.theora/evidence/uicheck/deadbeef-9999999999\nuicheck: FAIL\n",
			[]string{"go", "run", "./cmd/theora", "uicheck"}, true},
		{"ansi escape codes",
			"\x1b[31mFAIL\x1b[0m \x1b[1;33mhttp://127.0.0.1:51234\x1b[0m\n",
			"FAIL http://127.0.0.1:59999\n",
			[]string{"checker"}, true},
		{"progress changes key",
			"vet: a.go:10: unreachable code\n",
			"vet: b.go:20: unreachable code\n",
			[]string{"go", "vet", "./..."}, false},
		{"unit boundary preserves words",
			"allocated 100mb in v1s\n",
			"allocated 200mb in v2s\n",
			[]string{"checker"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := CommandResult{Argv: tc.argv, ExitCode: 1, Stdout: []byte(tc.base)}
			base := oneFailureItem(t, command)
			command.Stdout = []byte(tc.next)
			next := oneFailureItem(t, command)
			if base.Kind != FailureCommand || next.Kind != FailureCommand {
				t.Fatalf("expected command items, got %+v, %+v", base, next)
			}
			if (base.Key == next.Key) != tc.same {
				t.Fatalf("same=%v, got key match=%v\nbase=%q\nnext=%q", tc.same, base.Key == next.Key, normalizeFailureText(tc.base), normalizeFailureText(tc.next))
			}
		})
	}
	// Unexpanded definition argv keeps command identity stable across expanded temp paths.
	def := []string{"npm", "--prefix", "web", "run", "gate", "--", "lint", "{changed-file}"}
	r1 := FailureItems(Report{Commands: []CommandResult{{Argv: append(def[:7:7], "/tmp/run-1/changed-1.txt"), DefinitionArgv: def, ExitCode: 1, Stderr: []byte("lint error\n")}}})
	r2 := FailureItems(Report{Commands: []CommandResult{{Argv: append(def[:7:7], "/tmp/run-2/changed-1.txt"), DefinitionArgv: def, ExitCode: 1, Stderr: []byte("lint error\n")}}})
	if len(r1) != 1 || len(r2) != 1 || r1[0].Key != r2[0].Key || !reflect.DeepEqual(r1[0].Argv, def) {
		t.Fatalf("expanded argv changed command key: %+v vs %+v", r1, r2)
	}
}

func failedSummary(argv []string, stdout, stderr string) string {
	return Summary(Report{Commands: []CommandResult{{Argv: argv, ExitCode: 1, Stdout: []byte(stdout), Stderr: []byte(stderr)}}}, 6197, "", nil)
}

func checkSummaryFailures(t *testing.T) {
	t.Parallel()
	noise := strings.Repeat("{\"level\":\"INFO\",\"msg\":\"slog noise\"}\n", 3000)
	first := "--- FAIL: TestFirst (0.00s)\n    a_test.go:2: wrong value\n"
	second := "    --- FAIL: TestSecond/sub (0.00s)\n        b_test.go:3: wrong color\n"
	stdout := noise + first + noise + second + noise + "FAIL\nFAIL\tpkg\t1.23s\nok  \tother\t0.5s\n"
	got := failedSummary([]string{"go", "test", "./..."}, stdout, "")
	header := fmt.Sprintf("[\"go\" \"test\" \"./...\"]: exit 1; stdout %d bytes; stderr 0 bytes; read_output \"gate-6197-1\"\n", len(stdout))
	if want := header + first + second + "FAIL\nFAIL\tpkg\t1.23s\n"; got != want {
		t.Fatalf("summary=%q, want=%q", got, want)
	}
}

func checkSummaryBuild(t *testing.T) {
	t.Parallel()
	panicText := "panic: test timed out after 25m0s\n\trunning tests:\n\t\tTestSlow (25m0s)\n\ngoroutine 1 [running]:\ntesting.(*M).startAlarm.func1()\n\tgo/src/testing/testing.go:1\n"
	input := "noise\n" + panicText + "\ngoroutine 2 [sleeping]:\ntime.Sleep(1)\n\nFAIL\tpkg\t1500s\n"
	got := failedSummary([]string{"go", "test"}, input, "")
	if excerpt := got[strings.IndexByte(got, '\n')+1:]; excerpt != panicText+"FAIL\tpkg\t1500s\n" {
		t.Fatalf("panic excerpt=%q", excerpt)
	}
	build := "# pkg\na.go:3:5: undefined: x\nFAIL\tpkg [build failed]\n"
	got = failedSummary([]string{"go", "test"}, "stdout noise\n", build)
	if excerpt := got[strings.IndexByte(got, '\n')+1:]; excerpt != build {
		t.Fatalf("build excerpt=%q", excerpt)
	}
}

func checkSummaryCaps(t *testing.T) {
	t.Parallel()
	t.Run("selected lines", func(t *testing.T) {
		marker := "[5 more lines; read_output \"gate-6197-1\"]\n"
		line := "--- FAIL:" + strings.Repeat("x", excerptLimit-len(marker)-len("--- FAIL:")-1)
		omitted := []string{"--- FAIL:" + strings.Repeat("y", excerptLimit), "FAIL a", "FAIL b", "FAIL c", "FAIL d"}
		input := line + "\n" + strings.Join(omitted, "\n")
		got := failedSummary([]string{"go", "test"}, input, "")
		excerpt := got[strings.IndexByte(got, '\n')+1:]
		if len(excerpt) != excerptLimit || excerpt != line+"\n"+marker {
			t.Fatalf("bad boundary excerpt: bytes=%d tail=%q", len(excerpt), excerpt[max(0, len(excerpt)-100):])
		}
	})
	t.Run("tails", func(t *testing.T) {
		for _, argv := range [][]string{{"go", "test"}, {"structurecheck"}} {
			input := "{\"report\":\"" + strings.Repeat("界", 7000) + "\"}"
			got := failedSummary(argv, input, "")
			excerpt := got[strings.IndexByte(got, '\n')+1:]
			if len(excerpt) > excerptLimit || !utf8.ValidString(excerpt) || !strings.HasPrefix(excerpt, "[first ") {
				t.Fatalf("invalid tail: %d bytes", len(excerpt))
			}
			markerEnd := strings.IndexByte(excerpt, '\n')
			n, err := strconv.Atoi(strings.Fields(excerpt[:markerEnd])[1])
			if err != nil || excerpt[markerEnd+1:] != (input + "\n")[n:]+"\n" {
				t.Fatalf("wrong omitted byte count: %d, %v", n, err)
			}
		}
	})
	t.Run("small and passed", func(t *testing.T) {
		got := failedSummary([]string{"go", "vet"}, "first", "last")
		if !strings.HasSuffix(got, "\nfirst\nlast\n") {
			t.Fatalf("small output lost: %q", got)
		}
		report := Report{Passed: true, Commands: []CommandResult{{Argv: []string{"go", "test"}, Stdout: []byte("--- FAIL: not really")}}}
		got = Summary(report, 1, "", nil)
		if strings.Contains(got, "--- FAIL:") || strings.Count(got, "\n") != 1 {
			t.Fatalf("passed output included: %q", got)
		}
	})
}

func checkSummaryOrder(t *testing.T) {
	t.Parallel()
	report := Report{Commands: []CommandResult{
		{Argv: []string{"affected"}},
		{Argv: []string{"go", "test", "{affected}"}, Skipped: "no affected packages"},
		{Argv: []string{"go", "vet"}, ExitCode: -1, Stderr: []byte("start failed")},
	}}
	got := Summary(report, 20, "skipped 2 packages passed in gate run 10: a, b\n", fmt.Errorf("gate error"))
	for _, want := range []string{"skipped 2 packages", "gate error", `read_output "gate-20-1"`, `read_output "gate-20-2"`, `read_output "gate-20-3"`, "no affected packages", "start failed"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "gate-20-4") {
		t.Fatal("summary invented an unexecuted command")
	}
	if strings.Contains(got, "unfinished units:") {
		t.Fatalf("summary invented unfinished units: %q", got)
	}
	for _, exit := range []int{0, 1} {
		report := Report{Commands: []CommandResult{{Argv: []string{"go", "test"}, Label: "[base]", ExpectFailure: true, ExitCode: exit, Stdout: []byte("--- FAIL: TestRegression\n    check_test.go:1: wrong result\nFAIL\n")}}}
		got := Summary(report, 21, "", nil)
		for _, want := range []string{`[base] ["go" "test"]`, fmt.Sprintf("exit %d; expected nonzero exit", exit), "--- FAIL: TestRegression", "check_test.go:1: wrong result", `read_output "gate-21-1"`} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %q", want, got)
			}
		}
	}
	cut := Report{Commands: []CommandResult{{
		Argv:     []string{"npm", "--prefix", "web", "run", "gate", "--", "e2e", "changed.txt"},
		ExitCode: -1,
		Stdout:   []byte("hanging output"),
		Units:    []string{"e2e/a.spec.ts > first", "e2e/b.spec.ts > second"},
	}}}
	cutGot := Summary(cut, 22, "", fmt.Errorf("no output for 30m0s: %w", context.DeadlineExceeded))
	cmdLine := "[\"npm\" \"--prefix\" \"web\" \"run\" \"gate\" \"--\" \"e2e\" \"changed.txt\"]: exit -1; stdout 14 bytes; stderr 0 bytes; read_output \"gate-22-1\"\n"
	unitsLine := "cut before finishing; unfinished units: e2e/a.spec.ts > first, e2e/b.spec.ts > second\n"
	if !strings.Contains(cutGot, cmdLine+unitsLine+"hanging output") {
		t.Fatalf("missing unfinished units line before excerpt: %q", cutGot)
	}
}

func TestFailureLoopKey(t *testing.T) {
	t.Parallel()
	const (
		volatileA = "\x1b[31m2026-11-25T15:02:03Z at 15:02:03 connect http://127.0.0.1:51234 http://localhost:4173 http://[::1]:8080 failed in 1.23s at I:\\repo\\.theora\\tmp\\run-10-gate\\f.txt (.theora/evidence/uicheck/abc-123)\x1b[0m"
		volatileB = "\x1b[1;33m2026-11-25T16:44:59.5+09:00 at 16:44:59 connect http://127.0.0.1:59999 http://localhost:4174 http://[::1]:9090 failed in 4.56s at /work/.theora/tmp/run-99-gate/other.txt (/repo/.theora/evidence/uicheck/def-456)\x1b[0m"
		different = "expected status 200, got 500"
	)
	t.Run("FailureTest", func(t *testing.T) {
		a := testFailureItem([]string{"go", "test", "-run", "^TestA$", "./pkg"}, "go", "m/pkg", "pkg/a_test.go", "TestA", volatileA)
		b := testFailureItem([]string{"go", "test", "-run", "^TestA$|^TestB$", "./pkg"}, "go", "m/pkg", "pkg/a_test.go", "TestA", volatileB)
		c := testFailureItem([]string{"go", "test", "-run", "^TestA$", "./pkg"}, "go", "m/pkg", "pkg/a_test.go", "TestA", different)
		if a.Kind != FailureTest || a.Key == b.Key {
			t.Fatalf("argv must change Key on FailureTest: a=%+v b=%+v", a, b)
		}
		assertLoopKeyPair(t, "volatile+argv", a, b, true, true)
		assertLoopKeyPair(t, "different reason", a, c, true, false)

		v1 := testFailureItem([]string{"vitest", "run", "-t", "renders"}, "vitest", "", "web/src/a.test.tsx", "Suite > renders", volatileA)
		v2 := testFailureItem([]string{"vitest", "run", "-t", "renders|other"}, "vitest", "", "web/src/a.test.tsx", "Suite > renders", volatileB)
		v3 := testFailureItem([]string{"vitest", "run", "-t", "renders"}, "node-test", "", "web/src/a.test.tsx", "Suite > renders", volatileA)
		assertLoopKeyPair(t, "file target volatile", v1, v2, true, true)
		assertLoopKeyPair(t, "different runner", v1, v3, false, false)

		raw1 := testFailureItem([]string{"check"}, "pytest", "", "tests/t.py", "test_x", "bad \x80")
		raw2 := testFailureItem([]string{"check"}, "pytest", "", "tests/t.py", "test_x", "bad \x81")
		data, err := json.Marshal([]FailureItem{raw1, raw2})
		if err != nil {
			t.Fatal(err)
		}
		var decoded []FailureItem
		if err := json.Unmarshal(data, &decoded); err != nil {
			t.Fatal(err)
		}
		assertLoopKeyPair(t, "raw bytes after JSON", decoded[0], decoded[1], true, false)
	})
	t.Run("FailureGoTest", func(t *testing.T) {
		mk := func(argv []string, out string) FailureItem {
			return oneFailureItem(t, CommandResult{Argv: argv, ExitCode: 1, Stdout: []byte(out)})
		}
		a := mk([]string{"go", "test", "-run", "^TestA$", "./pkg"}, "--- FAIL: TestA (0.10s)\n    a_test.go:10: "+volatileA+"\nFAIL\nFAIL\tm/pkg\t0.11s\n")
		b := mk([]string{"go", "test", "-run", "^TestA$|^TestB$", "./pkg"}, "=== RUN   TestA\n    a_test.go:10: "+volatileB+"\n--- FAIL: TestA (0.20s)\nFAIL\nFAIL\tm/pkg\t0.21s\n")
		c := mk([]string{"go", "test", "-run", "^TestA$", "./pkg"}, "--- FAIL: TestA (0.10s)\n    a_test.go:10: "+different+"\nFAIL\nFAIL\tm/pkg\t0.11s\n")
		assertLoopKeyPair(t, "volatile+verbose+argv", a, b, true, true)
		assertLoopKeyPair(t, "different reason", a, c, true, false)
	})
	t.Run("FailureGoPackage", func(t *testing.T) { checkGoPackageLoopKeys(t, volatileA, volatileB, different) })
	t.Run("FailureJUnit", func(t *testing.T) { checkJUnitLoopKeys(t, volatileA, volatileB, different) })
}

func assertLoopKeyPair(t *testing.T, name string, a, b FailureItem, sameTestKey, sameLoopKey bool) {
	t.Helper()
	if a.Key == "" || b.Key == "" || a.TestKey == "" || b.TestKey == "" || a.LoopKey == "" || b.LoopKey == "" {
		t.Fatalf("%s: missing key(s): a=%+v b=%+v", name, a, b)
	}
	if (a.TestKey == b.TestKey) != sameTestKey {
		t.Fatalf("%s: TestKey match=%v want %v: a=%+v b=%+v", name, a.TestKey == b.TestKey, sameTestKey, a, b)
	}
	if (a.LoopKey == b.LoopKey) != sameLoopKey {
		t.Fatalf("%s: LoopKey match=%v want %v: a=%+v b=%+v", name, a.LoopKey == b.LoopKey, sameLoopKey, a, b)
	}
}

func checkGoPackageLoopKeys(t *testing.T, volatileA, volatileB, different string) {
	mk := func(argv []string, stdout, stderr string) FailureItem {
		return oneFailureItem(t, CommandResult{Argv: argv, ExitCode: 1, Stdout: []byte(stdout), Stderr: []byte(stderr)})
	}
	a := mk([]string{"go", "test", "./pkg"}, "", "# m/pkg\npkg/a.go:1:1: "+volatileA+"\nFAIL\tm/pkg [build failed]\n")
	b := mk([]string{"go", "test", "-race", "./pkg"}, "", "# m/pkg\npkg/a.go:1:1: "+volatileB+"\nFAIL\tm/pkg [build failed]\n")
	c := mk([]string{"go", "test", "./pkg"}, "", "# m/pkg\npkg/a.go:1:1: "+different+"\nFAIL\tm/pkg [build failed]\n")
	assertLoopKeyPair(t, "build volatile+argv", a, b, true, true)
	assertLoopKeyPair(t, "build different reason", a, c, true, false)

	dep1 := mk([]string{"go", "test", "./pkg"}, "ok  \tm/a\t0.01s\n?   \tm/c\t[no test files]\nFAIL\tm/pkg [build failed]\n", "# m/dep\ndep/x.go:4:2: undefined: foo\n")
	dep1Alone := mk([]string{"go", "test", "./pkg"}, "FAIL\tm/pkg [build failed]\n", "# m/dep\ndep/x.go:4:2: undefined: foo\n")
	dep2 := mk([]string{"go", "test", "./pkg"}, "ok  \tm/a\t(cached)\nFAIL\tm/pkg [build failed]\n", "# m/dep\ndep/x.go:4:2: undefined: bar\n")
	assertLoopKeyPair(t, "dep build ignores prior ok/?", dep1, dep1Alone, true, true)
	assertLoopKeyPair(t, "dep build different reason", dep1, dep2, true, false)

	// Passing and no-test-file package lines must not pollute a subsequent failing package's LoopKey.
	multiRun := mk([]string{"go", "test", "./..."}, "ok  \tm/a\t0.01s\n?   \tm/c\t[no test files]\nfixture unavailable\nFAIL\tm/b\t0.02s\n", "")
	multiCached := mk([]string{"go", "test", "./..."}, "ok  \tm/a\t(cached)\n?   \tm/c\t[no tests to run]\nfixture unavailable\nFAIL\tm/b\t0.03s\n", "")
	singleRun := mk([]string{"go", "test", "./b"}, "fixture unavailable\nFAIL\tm/b\t0.02s\n", "")
	multiDiff := mk([]string{"go", "test", "./..."}, "ok  \tm/a\t0.01s\nother fixture error\nFAIL\tm/b\t0.02s\n", "")
	assertLoopKeyPair(t, "multi vs cached", multiRun, multiCached, true, true)
	assertLoopKeyPair(t, "multi vs single", multiRun, singleRun, true, true)
	assertLoopKeyPair(t, "multi different reason", multiRun, multiDiff, true, false)

	// Same boundary rule applies on stderr, while non-tab "ok ..." diagnostics remain part of the excerpt.
	stderrMulti := mk([]string{"go", "test", "./..."}, "", "ok  \tm/a\t0.01s\n?   \tm/c\t[no test files]\nsetup error\nFAIL\tm/b [setup failed]\n")
	stderrSingle := mk([]string{"go", "test", "./b"}, "", "setup error\nFAIL\tm/b [setup failed]\n")
	assertLoopKeyPair(t, "stderr multi vs single", stderrMulti, stderrSingle, true, true)

	okDiag := mk([]string{"go", "test", "./b"}, "ok state corrupted\nFAIL\tm/b\t0.01s\n", "")
	emptyDiag := mk([]string{"go", "test", "./b"}, "FAIL\tm/b\t0.01s\n", "")
	assertLoopKeyPair(t, "non-tab ok diagnostic kept", okDiag, emptyDiag, true, false)

	p1 := mk([]string{"go", "test", "./pkg"}, "panic: "+volatileA+"\nFAIL\tm/pkg\t0.10s\n", "")
	p2 := mk([]string{"go", "test", "./pkg"}, "panic: "+different+"\nFAIL\tm/pkg\t0.10s\n", "")
	assertLoopKeyPair(t, "panic different reason", p1, p2, true, false)
}

func checkJUnitLoopKeys(t *testing.T, volatileA, volatileB, different string) {
	def := []string{"npm", "--prefix", "web", "run", "gate", "--", "test", "{changed-file}"}
	mk := func(msg, body string) FailureItem {
		xml := fmt.Sprintf(`<testsuite><testcase classname="src/a.test.tsx" file="src/a.test.tsx" name="renders"><failure message=%q>%s</failure></testcase></testsuite>`, msg, body)
		items := FailureItems(Report{Commands: []CommandResult{{DefinitionArgv: def, ExitCode: 1, JUnit: &JUnitResult{Root: "web", Data: []byte(xml)}}}})
		if len(items) != 1 || items[0].Kind != FailureJUnit {
			t.Fatalf("junit items = %+v", items)
		}
		return items[0]
	}
	// XML 1.0 forbids raw ESC (0x1b); strip ANSI control bytes for JUnit XML fixtures.
	xmlA := reANSI.ReplaceAllString(volatileA, "")
	xmlB := reANSI.ReplaceAllString(volatileB, "")
	a := mk("failed", xmlA)
	b := mk("failed", xmlB)
	c := mk("failed", different)
	d := mk("other message", xmlA)
	assertLoopKeyPair(t, "volatile", a, b, true, true)
	assertLoopKeyPair(t, "different body", a, c, true, false)
	assertLoopKeyPair(t, "different message", a, d, true, false)
}
