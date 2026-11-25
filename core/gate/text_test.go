package gate

import (
	"encoding/json"
	"fmt"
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
		name, stdout, stderr, pkg string
	}{
		{"wrapper diagnostic", "diagnostic:\n" + sample + "FAIL\nFAIL\tm/pkg\r\nFAIL\tm/other\n", "", "m/pkg"},
		{"stderr only", "", sample + "FAIL\tm/pkg\n", ""},
		{"package in stderr", sample, "FAIL\tm/pkg\n", ""},
		{"no package line", sample + "FAIL\nFAIL m/pkg\n", "", ""},
		{"package before test", "FAIL\tm/pkg\n" + sample, "", ""},
		{"no name delimiter", "--- FAIL: TestX/leaf\nFAIL\tm/pkg\n", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := CommandResult{Argv: []string{"go", "test", "./a"}, ExitCode: 1, Stdout: []byte(tc.stdout), Stderr: []byte(tc.stderr)}
			if tc.name == "wrapper diagnostic" {
				command.Argv = []string{"./checks"}
			}
			item := oneFailureItem(t, command)
			if tc.pkg == "" {
				if item.Kind != FailureCommand || item.Package != "" || item.Test != "" {
					t.Fatalf("want a command fingerprint, got %+v", item)
				}
			} else if item.Kind != FailureGoTest || item.Package != tc.pkg || item.Test != "TestX/leaf" {
				t.Fatalf("want %s TestX/leaf, got %+v", tc.pkg, item)
			}
		})
	}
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

func checkFailureTimeIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, base, next string
		argv             []string
	}{
		{"pytest", "1 failed in 0.12s\n", "1 failed in 0.15s\n", []string{"pytest", "-q"}},
		{"Go package time", "panic: bad value\nFAIL\tm/a\t0.11s\n", "panic: bad value\nFAIL\tm/a\t0.12s\n", []string{"go", "test", "./a"}},
		{"uicheck", "uicheck: 2 screens, 3 questions, 7s, 454 tokens\nscreen question noul\nuicheck: FAIL\n", "uicheck: 2 screens, 3 questions, 8s, 454 tokens\nscreen question noul\nuicheck: FAIL\n", []string{"go", "run", "./cmd/theora", "uicheck"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := CommandResult{Argv: tc.argv, ExitCode: 1, Stdout: []byte(tc.base)}
			base := oneFailureItem(t, command)
			command.Stdout = []byte(tc.next)
			if next := oneFailureItem(t, command); base.Kind != FailureCommand || next.Kind != FailureCommand || next.Key == base.Key {
				t.Fatalf("one elapsed-time byte must change the command fingerprint: %+v, %+v", base, next)
			}
		})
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
