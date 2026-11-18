package gate

import (
	"encoding/json"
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
			"--- FAIL: TestParent (0.00s)\n    --- FAIL: TestParent/a/leaf (0.00s)\nFAIL\nFAIL\tm/c\t0.04s\nFAIL\n")}
	items := FailureItems(Report{Commands: []CommandResult{command}})
	want := []string{"m/a TestParent/a/leaf", "m/a TestParent/b", "m/b TestParent", "m/c TestParent/a/leaf"}
	var got []string
	seen := map[string]bool{}
	for _, item := range items {
		if item.Kind != FailureGoTest || item.Key == "" || seen[item.Key] {
			t.Fatalf("invalid or duplicate Go failure: %+v", item)
		}
		seen[item.Key] = true
		got = append(got, item.Package+" "+item.Test)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("failures = %v, want %v", got, want)
	}
	command.Stdout = []byte("--- FAIL: TestParent (0.22s)\n    --- FAIL: TestParent/a/leaf (0.20s)\nFAIL\nFAIL\tm/a\t0.23s\n")
	for _, argv := range [][]string{
		{"go", "test", "./a"}, {"/usr/local/go/bin/go", "test", "./a"}, {"go.exe", "test", "./a"}, {`C:\Go\bin\GO.EXE`, "test", "./a"},
		{"go", "-C", "submodule", "test", "./a"}, {"go", "-C=submodule", "test", "./a"},
		{"go", "--C", "submodule", "test", "./a"}, {"go", "--C=submodule", "test", "./a"},
	} {
		command.Argv = argv
		if next := oneFailureItem(t, command); next.Key != items[0].Key {
			t.Errorf("same package/test has different identity: %+v, %+v", items[0], next)
		}
	}
	t.Run("plain result provenance", checkPlainGoFailureProvenance)
}

func checkPlainGoFailureProvenance(t *testing.T) {
	const body = "=== RUN   TestParent\n=== RUN   TestParent/leaf\nPASS\n--- FAIL: TestParent (0.10s)\n" +
		"    --- FAIL: TestParent/leaf (0.10s)\n        fixture_test.go:5: unexpected report:\n            --- FAIL: TestSample (0.00s)\n" +
		"FAIL\n=== RUN   TestCleanup\n--- FAIL: TestCleanup (0.00s)\nFAIL\nFAIL\tm/a\t0.12s\n"
	command := CommandResult{Argv: []string{"go", "test", "-v", "./a"}, ExitCode: 1, Stdout: []byte(body)}
	leaf := oneFailureItem(t, command)
	if leaf.Kind != FailureGoTest || leaf.Package != "m/a" || leaf.Test != "TestParent/leaf" {
		t.Fatalf("want only the reported failing leaf, got %+v", leaf)
	}
	command.Stdout = []byte(strings.Replace(body, "unexpected report", "different diagnostic", 1))
	if item := oneFailureItem(t, command); item.Key != leaf.Key {
		t.Fatalf("same leaf changed key after a diagnostic changed: %+v", item)
	}
	command.Stdout = []byte("=== RUN   TestParserB\n--- FAIL: TestParserB (0.00s)\n    fixture_test.go:9: example\n" +
		"        --- FAIL: TestSample (0.00s)\nFAIL\nFAIL\tm/a\t0.12s\n")
	if item := oneFailureItem(t, command); item.Test != "TestParserB" || item.Key == leaf.Key {
		t.Fatalf("only the new failure should be reported, got %+v", item)
	}
}

func checkGoJSONFailures(t *testing.T) {
	text := "--- FAIL: TestParent (0.12s)\n    --- FAIL: TestParent/leaf (0.10s)\nFAIL\nFAIL\tm/a\t0.13s\n"
	plain := oneFailureItem(t, CommandResult{Argv: []string{"go", "test", "./a"}, ExitCode: 1, Stdout: []byte(text)})
	const example = `{"Action":"start","Package":"sample"}` + "\n" + `{"Action":"fail","Package":"sample","Test":"TestExample"}` + "\n"
	t.Run("plain JSON diagnostics", func(t *testing.T) {
		logs := example + "=== RUN   TestWritesJSON\n--- PASS: TestWritesJSON (0.00s)\nPASS\nok  \tm/log\t0.05s\n"
		runs := "=== RUN   TestParent\n=== RUN   TestParent/leaf\n"
		command := CommandResult{Argv: []string{"go", "test", "-v", "./..."}, ExitCode: 1, Stdout: []byte(logs + runs + text)}
		if item := oneFailureItem(t, command); item.Key != plain.Key {
			t.Fatalf("plain Go diagnostics changed the failed leaf: %+v", item)
		}
	})
	t.Run("truncated plain JSON diagnostics", func(t *testing.T) {
		command := CommandResult{Argv: []string{"go", "test", "-v", "./..."}, ExitCode: 1,
			Stdout: []byte(example + "more diagnostic tex"), StdoutTruncated: true}
		if items := FailureItems(Report{Commands: []CommandResult{command}}); len(items) != 0 {
			t.Fatalf("unverified JSON prefix became failure evidence: %+v", items)
		}
	})
	const stream = `{"ImportPath":"m/other","Action":"build-output","Output":"compiler message\n"}
{"Time":"2026-11-18T00:00:01Z","Action":"start","Package":"m/a"}
{"Time":"2026-11-18T00:00:01Z","Action":"start","Package":"m/b"}
{"Time":"2026-11-18T00:00:01Z","Action":"output","Package":"m/a","Test":"TestParent","Output":"--- FAIL: TestParent (0.12s)\n"}
{"Time":"2026-11-18T00:00:01Z","Action":"fail","Package":"m/a","Test":"TestParent/leaf","Elapsed":0.1}
{"Time":"2026-11-18T00:00:01Z","Action":"fail","Package":"m/b","Test":"TestParent/leaf","Elapsed":0.1}
{"Time":"2026-11-18T00:00:01Z","Action":"fail","Package":"m/a","Test":"TestParent","Elapsed":0.12}
{"Time":"2026-11-18T00:00:01Z","Action":"fail","Package":"m/a","Elapsed":0.13}
{"Time":"2026-11-18T00:00:01Z","Action":"fail","Package":"m/b","Elapsed":0.14}
`
	command := CommandResult{Argv: []string{"go", "test", "-json", "./..."}, ExitCode: 1,
		Stderr: []byte("unrelated toolchain diagnosti"), StderrTruncated: true}
	var otherKey string
	for _, output := range []string{stream, strings.ReplaceAll(stream, "00:00:01Z", "00:00:05Z")} {
		command.Stdout = []byte(output)
		items := FailureItems(Report{Commands: []CommandResult{command}})
		if len(items) != 2 || items[0].Key != plain.Key || items[1].Package != "m/b" || items[1].Test != "TestParent/leaf" || items[1].Key == plain.Key {
			t.Fatalf("Go JSON failures = %+v; want distinct package leaves matching plain text by key", items)
		}
		if otherKey != "" && items[1].Key != otherKey {
			t.Fatalf("JSON event time changed failure identity: %s != %s", items[1].Key, otherKey)
		}
		otherKey = items[1].Key
	}
	t.Run("clipped event stream", func(t *testing.T) {
		checkClippedGoJSONFailures(t, plain.Key)
	})
	t.Run("real Go output", checkRealGoOutput)
}

func checkRealGoOutput(t *testing.T) {
	project := writeGoOutputFixture(t)
	for _, tc := range []struct {
		name, flags   string
		args          []string
		clipped, leaf bool
	}{
		{"environment", `-json`, []string{"-p=1", "./a", "./b"}, true, true},
		{"quoted GOFLAGS and last value", `-json=false "--json=true"`, []string{"-p=1", "./a", "./b"}, true, true},
		{"argv disables JSON", `-json`, []string{"-json=false", "./b"}, true, false},
		{"a quoted flag value is not JSON", `'-ldflags=-X "example.test/report.fake= -json"'`, []string{"./b"}, true, false},
		{"verbose diagnostics in a failing test", `-trimpath`, []string{"-v", "./a"}, false, true},
		{"quiet diagnostics in a failing test", `-trimpath`, []string{"./a"}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := processContext(t)
			defer cancel()
			argv := append([]string{"go", "test", "-run", "^TestFixture$"}, tc.args...)
			options := Options{Env: map[string]string{"GOFLAGS": tc.flags, "GOTOOLCHAIN": "local"}, OutputLimit: 4096}
			report, err := Run(ctx, project, [][]string{argv}, options)
			if err == nil || len(report.Commands) != 1 || report.Commands[0].StdoutTruncated != tc.clipped {
				t.Fatalf("want failed gate with stdout truncated=%t: report=%+v err=%v", tc.clipped, report, err)
			}
			items := FailureItems(report)
			if tc.leaf {
				if len(items) != 1 || items[0].Package != "example.test/report/a" || items[0].Test != "TestFixture/leaf" {
					t.Fatalf("only package A has a proven failing leaf, got %+v", items)
				}
			} else if len(items) != 0 {
				t.Fatalf("plain JSON-like diagnostics became failure evidence: %+v", items)
			}
		})
	}
}

func writeGoOutputFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	const first = `package a
import ("fmt"; "testing")
func TestFixture(t *testing.T) {
    t.Run("leaf", func(t *testing.T) {
        fmt.Println("PASS")
        t.Fatal("unexpected report:\n--- FAIL: TestSample (0.00s)")
    })
}
`
	const second = `package b
import ("fmt"; "os"; "strings"; "testing")
func TestMain(m *testing.M) {
    fmt.Println("{\"Action\":\"start\",\"Package\":\"sample\"}")
    fmt.Println("{\"Action\":\"fail\",\"Package\":\"sample\",\"Test\":\"TestFake\"}")
    fmt.Println("{\"Action\":\"fail\",\"Package\":\"sample\"}")
    fmt.Println(strings.Repeat("x", 16<<10))
    os.Exit(m.Run())
}
func TestFixture(t *testing.T) { t.Fatal("failure after clipping") }
`
	for file, contents := range map[string]string{"go.mod": "module example.test/report\n\ngo 1.26.0\n", "a/fixture_test.go": first, "b/fixture_test.go": second} {
		path := filepath.Join(dir, file)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func checkClippedGoJSONFailures(t *testing.T, plainKey string) {
	const stream = `{"Action":"start","Package":"m/a"}
{"Action":"start","Package":"m/b"}
{"Action":"fail","Package":"m/a","Test":"TestParent/leaf"}
{"Action":"fail","Package":"m/a"}
{"Action":"fail","Package":"m/b","Test":"TestUnfinished"}
{"Action":"output","Package":"m/b","Output":"partial`
	for _, tc := range []struct {
		argv       []string
		recognized bool
	}{
		{[]string{"go", "test", "-json", "./..."}, true},
		{[]string{"go", "test", "-p=1", "-json", "./..."}, true},
		{[]string{"go", "test", "-p", "1", "-mod", "readonly", "-test.coverprofile=cover.out", "-json", "./..."}, true},
		{[]string{"go.exe", "-C=sub", "test", "./...", "-run", "TestParent", "--json=true"}, true},
		{[]string{"go", "test", "./a", "./b", "-mode=integration", "-json"}, true},
		{[]string{"go", "test", "./a", "./b", "-mode", "integration", "-json"}, true},
		{[]string{"go", "test", "./a", "./b", "-mode=integration", "literal", "-json"}, false},
		{[]string{"go", "test", "./a", "./b", "-mode=integration", "-args", "-json"}, false},
		{[]string{"go", "test", "./...", "-args", "-json"}, false},
		{[]string{"go", "test", "-run", "-json", "./..."}, false},
		{[]string{"go", "test", "-json", "-json=false", "./..."}, false},
		{[]string{"go", "test", "-custom=value", "first-test-arg", "-json"}, false},
	} {
		command := CommandResult{Argv: tc.argv, ExitCode: 1, Stdout: []byte(stream), StdoutTruncated: true}
		items := FailureItems(Report{Commands: []CommandResult{command}})
		if !tc.recognized {
			if len(items) != 0 {
				t.Errorf("%q: unverified JSON prefix produced items: %+v", tc.argv, items)
			}
		} else if len(items) != 1 || items[0].Key != plainKey {
			t.Errorf("%q: want only the completed package's leaf, got %+v", tc.argv, items)
		}
	}
}

func checkTruncatedFailureItems(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		argv         []string
		stderr, leaf bool
	}{
		{"command stdout", "error: diagnostic", []string{"tool"}, false, false},
		{"command stderr", "error: diagnostic", []string{"tool"}, true, false},
		{"missing package", "--- FAIL: TestX (0.00s)\nFAIL\tpart/of/pkg", []string{"go", "test", "./..."}, false, false},
		{"complete package", "--- FAIL: TestX (0.00s)\nFAIL\tm/pkg\t0.01s\n--- FAIL: TestY (0.", []string{"go", "test", "./..."}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := CommandResult{Argv: tc.argv, ExitCode: 1}
			if tc.stderr {
				command.Stderr, command.StderrTruncated = []byte(tc.output), true
			} else {
				command.Stdout, command.StdoutTruncated = []byte(tc.output), true
			}
			if tc.leaf {
				if item := oneFailureItem(t, command); item.Kind != FailureGoTest || item.Package != "m/pkg" || item.Test != "TestX" {
					t.Fatalf("wrong retained failure: %+v", item)
				}
			} else if items := FailureItems(Report{Commands: []CommandResult{command}}); len(items) != 0 {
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
			items := FailureItems(report)
			if tc.wantKind == "" {
				if len(items) != 0 {
					t.Fatalf("expected failure counted: %+v", items)
				}
				return
			}
			if len(items) != 1 || items[0].Kind != tc.wantKind || items[0].Key == "" || !reflect.DeepEqual(items[0].Argv, tc.argv) {
				t.Fatalf("items = %+v; want one %s for %q", items, tc.wantKind, tc.argv)
			}
			if tc.wantKind == "base_passed" {
				checkBasePassIdentity(t, report.Commands[0], items[0].Key)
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
	base.Stdout, base.StdoutTruncated = []byte("different successful output"), true
	if next := oneFailureItem(t, base); next.Key != key {
		t.Fatalf("base pass identity depends on output: %s != %s", next.Key, key)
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
		{"non-UTF-8 output", CommandResult{Argv: argv, Stderr: []byte("diagnostic: \x80\n")}, CommandResult{Argv: argv, Stderr: []byte("diagnostic: \x81\n")}},
		{"stream boundary", CommandResult{Argv: argv, Stdout: []byte("a\nb"), Stderr: []byte("c")}, CommandResult{Argv: argv, Stdout: []byte("a"), Stderr: []byte("b\nc")}},
		{"argv boundary", CommandResult{Argv: argv}, CommandResult{Argv: []string{"checker", "a", "b"}}},
		{"before summary tail", CommandResult{Argv: argv, Stdout: []byte("first\n" + strings.Repeat("x", 20<<10))}, CommandResult{Argv: argv, Stdout: []byte("other\n" + strings.Repeat("x", 20<<10))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.a.ExitCode, tc.b.ExitCode = 1, 1
			a, b := oneFailureItem(t, tc.a), oneFailureItem(t, tc.b)
			data, err := json.Marshal([]FailureItem{a, b})
			if err != nil {
				t.Fatal(err)
			}
			var decoded []FailureItem
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatal(err)
			}
			if a.Kind != FailureCommand || b.Kind != FailureCommand || !reflect.DeepEqual(decoded, []FailureItem{a, b}) || decoded[0].Key == decoded[1].Key {
				t.Fatalf("different commands or output lost identity after JSON: %s", data)
			}
		})
	}
}

func checkFailureTimeIdentity(t *testing.T) {
	const durationSample = "---- Captured stdout call ----\r\n=== slowest 1 durations ===\r\n0.13s call diagnostic before table\r\n"
	const durationSummary = "=== short test summary info ===\r\nFAILED tests/test_1s.py::test_x - 0.14s call diagnostic after table\r\n"
	const durations = durationSample + "=== slowest 1 durations ===\r\n0.12s call     tests/test_1s.py::test_x\r\n" + durationSummary + "1 failed in 0.12s\r\n"
	const nextDurations = durationSample + "=== slowest 1 durations ===\r\n0.15s call     tests/test_1s.py::test_x\r\n" + durationSummary + "1 failed in 0.15s\r\n"
	const sampleOnly = durationSample + durationSummary + "1 failed in 0.12s\r\n"
	const nextSampleOnly = durationSample + durationSummary + "1 failed in 0.15s\r\n"
	const hiddenDurations = durationSample + durationSummary + "=== slowest 1 durations ===\r\n\r\n(1 durations < 999s hidden.)\r\n"
	const hiddenTable = hiddenDurations + "1 failed in 0.12s\r\n"
	const nextHiddenTable = hiddenDurations + "1 failed in 0.15s\r\n"
	const decorated = "=== diagnostic value 9.99s ===\n=============================== 1 failed in 9.99s ===============================\n"
	const nextDecorated = "=== diagnostic value 9.99s ===\n=============================== 1 failed in 10.00s ==============================\n"
	const captured = "---- Captured stdout call ----\n1 failed in 0.12s\n==== short test summary info ====\nFAILED tests/test_x.py::test_x\n1 failed in 0.12s\n"
	const nextCaptured = "---- Captured stdout call ----\n1 failed in 0.12s\n==== short test summary info ====\nFAILED tests/test_x.py::test_x\n1 failed in 0.15s\n"
	const goJSON = `{"Time":"2026-11-18T00:00:01Z","Action":"start","Package":"m/a"}
{"Action":"run","Package":"m/a","Test":"TestOK"}
{"Action":"output","Package":"m/a","Test":"TestOK","Output":"--- PASS: TestOK (0.44s)\n"}
{"Action":"output","Package":"m/a","Test":"TestOK","Output":"--- PASS: TestOK (0.01s)\n"}
{"Action":"output","Package":"m/a","Test":"TestOK","Output":"    --- PASS: TestOK (0.01s)\n"}
{"Action":"output","Package":"m/a","Test":"TestOK","Output":"    buffered diagnostic\n"}
{"Action":"pass","Package":"m/a","Test":"TestOK","Elapsed":0.01}
{"Time":"2026-11-18T00:00:01Z","Action":"output","Package":"m/a","Output":"FAIL\tm/a\t0.777s\n"}
{"Time":"2026-11-18T00:00:01Z","Action":"output","Package":"m/a","Output":"init failed: {\"Elapsed\":0.12}\n"}
{"Time":"2026-11-18T00:00:01Z","Action":"output","Package":"m/a","Output":"FAIL\tm/a\t0.013s\n"}
{"ImportPath":"m/other","Action":"build-output","Output":"compiler message\n"}
{"Time":"2026-11-18T00:00:01Z","Action":"fail","Package":"m/a","Elapsed": 0.1}
`
	nextJSON := strings.NewReplacer("00:00:01Z", "00:00:05Z", `"Elapsed": 0.1`, `"Elapsed": 10.001`, `\t0.013s`, `\t0.014s`, `"Output":"--- PASS: TestOK (0.01s)`, `"Output":"--- PASS: TestOK (0.02s)`, `"Elapsed":0.01`, `"Elapsed":0.02`).Replace(goJSON)
	goTest := []string{"go", "test", "-json", "./a"}
	pytest := []string{"pytest", "-q", "--durations=1"}
	const goVerbose = "=== RUN   TestOK\n--- PASS: TestOK (0.44s)\n--- PASS: TestOK (0.01s)\n    --- PASS: TestOK (0.01s)\nPASS\n--- PASS: TestOK (0.88s)\n=== RUN   TestOK\n--- PASS: TestOK (0.77s)\n--- FAIL: TestFake (0.66s)\ncleanup failed\nFAIL\tm/a\t0.11s\n"
	nextVerbose := strings.NewReplacer("\n--- PASS: TestOK (0.01s)", "\n--- PASS: TestOK (0.02s)", "\t0.11s", "\t0.12s").Replace(goVerbose)
	const uicheck = "uicheck: 2 screens, 3 questions, 7s, 454 tokens\r\nscreen         question     noul\r\nsettings       density      0.72!\r\nuicheck: FAIL\r\n"
	nextUICheck := strings.Replace(uicheck, "7s", "17s", 1)
	const capturedUICheck = "---- Captured stdout call ----\r\n" + uicheck + "1 failed in 0.12s\r\n"
	const nextCapturedUICheck = "---- Captured stdout call ----\r\n" + uicheck + "1 failed in 0.15s\r\n"
	for _, tc := range []struct {
		name, base, changedTime, changedFailure string
		argv                                    []string
	}{
		{"pytest count", "1 failed in 0.12s", "1 failed in 1.46s", "2 failed in 1.46s", []string{"pytest", "-q"}},
		{"pytest summary padding", decorated, nextDecorated, strings.Replace(nextDecorated, "1 failed", "2 failed", 1), []string{"pytest"}},
		{"pytest decorated diagnostic", decorated, nextDecorated, strings.Replace(nextDecorated, "value 9.99s", "value 10.00s", 1), []string{"pytest"}},
		{"pytest captured timing diagnostic", captured, nextCaptured, strings.Replace(nextCaptured, "1 failed in 0.12s", "1 failed in 0.90s", 1), pytest},
		{"Go JSON diagnostic", goJSON, nextJSON, strings.Replace(nextJSON, `\"Elapsed\":0.12`, `\"Elapsed\":0.90`, 1), goTest},
		{"Go JSON package", goJSON, nextJSON, strings.ReplaceAll(nextJSON, "m/a", "m/b"), goTest},
		{"Go JSON footer-shaped diagnostic", goJSON, nextJSON, strings.Replace(nextJSON, `\t0.777s`, `\t0.888s`, 1), goTest},
		{"Go JSON pass-shaped diagnostic", goJSON, nextJSON, strings.Replace(nextJSON, "(0.44s)", "(0.90s)", 1), goTest},
		{"Go JSON buffered pass-shaped diagnostic", goJSON, nextJSON, strings.Replace(nextJSON, "    --- PASS: TestOK (0.01s)", "    --- PASS: TestOK (0.90s)", 1), goTest},
		{"Go JSON diagnostic bytes", goJSON, nextJSON, strings.Replace(nextJSON, "init failed", `init fail\u0065d`, 1), goTest},
		{"pytest filename", "FAILED test_1s.py::test_x\n=== 1 failed, 2 passed in 0.12s ===\n", "FAILED test_1s.py::test_x\n=== 1 failed, 2 passed in 1.46s ===\n", "FAILED test_2s.py::test_x\n=== 1 failed, 2 passed in 1.46s ===\n", []string{"python", "-m", "pytest"}},
		{"pytest captured table without durations flag", sampleOnly, nextSampleOnly, strings.Replace(nextSampleOnly, "0.13s call", "0.90s call", 1), []string{"pytest", "-q"}},
		{"pytest captured report with real rows hidden", hiddenTable, nextHiddenTable, strings.Replace(nextHiddenTable, "0.13s call", "0.90s call", 1), []string{"pytest", "-q", "-rN", "--disable-warnings", "--durations=1", "--durations-min=999"}},
		{"pytest duration file", durations, nextDurations, strings.Replace(nextDurations, "test_1s.py", "test_2s.py", 1), pytest},
		{"pytest duration test", durations, nextDurations, strings.Replace(nextDurations, "::test_x", "::test_y", 1), pytest},
		{"pytest duration phase", durations, nextDurations, strings.Replace(nextDurations, "0.15s call", "0.15s setup", 1), pytest},
		{"pytest diagnostic before table", durations, nextDurations, strings.Replace(nextDurations, "0.13s call", "0.16s call", 1), pytest},
		{"pytest diagnostic after table", durations, nextDurations, strings.Replace(nextDurations, "0.14s call", "0.16s call", 1), pytest},
		{"uicheck go run value", uicheck, nextUICheck, strings.Replace(nextUICheck, "0.72!", "0.73!", 1), []string{"go", "run", "./cmd/theora", "uicheck"}},
		{"uicheck binary value", uicheck, nextUICheck, strings.Replace(nextUICheck, "0.72!", "0.73!", 1), []string{"theora.exe", "uicheck"}},
		{"uicheck sample in pytest", capturedUICheck, nextCapturedUICheck, strings.Replace(nextCapturedUICheck, "7s", "17s", 1), []string{"pytest", "-q"}},
		{"plain Go pass-shaped diagnostic", goVerbose, nextVerbose, strings.Replace(nextVerbose, "(0.44s)", "(0.55s)", 1), []string{"go", "test", "-v", "./a"}},
		{"plain Go buffered diagnostic", goVerbose, nextVerbose, strings.Replace(nextVerbose, "    --- PASS: TestOK (0.01s)", "    --- PASS: TestOK (0.55s)", 1), []string{"go", "test", "-v", "./a"}},
		{"plain Go cleanup diagnostic", goVerbose, nextVerbose, strings.Replace(nextVerbose, "(0.88s)", "(0.99s)", 1), []string{"go", "test", "-v", "./a"}},
		{"plain Go cleanup diagnostic looks like a run", goVerbose, nextVerbose, strings.Replace(nextVerbose, "(0.77s)", "(0.99s)", 1), []string{"go", "test", "-v", "./a"}},
		{"Go package time", "panic: bad value 3s\nFAIL\tm/a\t0.11s\n", "panic: bad value 3s\nFAIL\tm/a\t0.12s\n", "panic: bad value 4s\nFAIL\tm/a\t0.12s\n", []string{"go", "test", "./a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := CommandResult{Argv: tc.argv, ExitCode: 1, Stdout: []byte(tc.base)}
			base := oneFailureItem(t, command)
			command.Stdout = []byte(tc.changedTime)
			if got := oneFailureItem(t, command); got.Key != base.Key {
				t.Errorf("elapsed time changed failure identity: %+v, %+v", base, got)
			}
			command.Stdout = []byte(tc.changedFailure)
			if got := oneFailureItem(t, command); got.Key == base.Key {
				t.Errorf("changed failure retained the same identity: %+v, %+v", base, got)
			}
		})
	}
	t.Run("pytest stderr diagnostic", func(t *testing.T) {
		command := CommandResult{Argv: []string{"pytest", "-s", "-q"}, ExitCode: 1,
			Stdout: []byte("FAILED tests/test_x.py::test_x\n1 failed in 0.12s\n"), Stderr: []byte("1 failed in 0.12s\n")}
		base := oneFailureItem(t, command)
		command.Stdout = []byte("FAILED tests/test_x.py::test_x\n1 failed in 0.90s\n")
		if got := oneFailureItem(t, command); got.Key != base.Key {
			t.Errorf("terminal summary time changed the key: %+v, %+v", base, got)
		}
		command.Stderr = []byte("1 failed in 0.90s\n")
		if got := oneFailureItem(t, command); got.Key == base.Key {
			t.Errorf("uncaptured stderr diagnostic did not change the key: %+v, %+v", base, got)
		}
	})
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
	for _, exit := range []int{0, 1} {
		report := Report{Commands: []CommandResult{{Argv: []string{"go", "test"}, Label: "[base]", ExpectFailure: true, ExitCode: exit, Stdout: []byte("--- FAIL: TestRegression\n    check_test.go:1: wrong result\nFAIL\n")}}}
		got := Summary(report, 21, "", nil)
		for _, want := range []string{`[base] ["go" "test"]`, fmt.Sprintf("exit %d; expected nonzero exit", exit), "--- FAIL: TestRegression", "check_test.go:1: wrong result", `read_output "gate-21-1"`} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %q", want, got)
			}
		}
	}
}
