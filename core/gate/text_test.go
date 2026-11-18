package gate

import (
	"encoding/json"
	"fmt"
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
	command.Argv = []string{"go", "test", "./a"}
	command.Stdout = []byte("--- FAIL: TestParent (0.22s)\n    --- FAIL: TestParent/a/leaf (0.20s)\nFAIL\nFAIL\tm/a\t0.23s\n")
	if next := oneFailureItem(t, command); next.Key != items[0].Key {
		t.Fatalf("same package/test has different identity: %+v, %+v", items[0], next)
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
	check := []string{"go", "test", "./pkg", "-run", "TestRegression"}
	base := CommandResult{Argv: check, ExpectFailure: true}
	item := oneFailureItem(t, base)
	if item.Kind != "base_passed" {
		t.Fatalf("base pass classified as %+v", item)
	}
	base.Stdout, base.StdoutTruncated = []byte("different successful output"), true
	if next := oneFailureItem(t, base); next.Key != item.Key {
		t.Fatalf("base pass identity depends on output: %+v, %+v", item, next)
	}
	if next := oneFailureItem(t, CommandResult{Argv: []string{"go", "test", "./other"}, ExpectFailure: true}); next.Key == item.Key {
		t.Fatalf("different base command has the same identity: %+v, %+v", item, next)
	}
	report := Report{Commands: []CommandResult{
		{Argv: check, ExpectFailure: true, ExitCode: 1, Stdout: []byte("--- FAIL: TestRegression (0.00s)\nFAIL\tm/pkg\t0.01s\n")},
		{Argv: check, ExpectFailure: true, Skipped: "no affected packages"},
		{Argv: check, ExitCode: 0},
	}}
	if got := FailureItems(report); len(got) != 0 {
		t.Fatalf("expected failure, skip or candidate success counted as failure: %+v", got)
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
	for _, tc := range []struct {
		name, base, changedTime, changedFailure string
		argv                                    []string
	}{
		{"pytest count", "1 failed in 0.12s", "1 failed in 1.46s", "2 failed in 1.46s", []string{"pytest", "-q"}},
		{"pytest filename", "FAILED test_1s.py::test_x\n=== 1 failed, 2 passed in 0.12s ===\n", "FAILED test_1s.py::test_x\n=== 1 failed, 2 passed in 1.46s ===\n", "FAILED test_2s.py::test_x\n=== 1 failed, 2 passed in 1.46s ===\n", []string{"python", "-m", "pytest"}},
		{"uicheck value", "uicheck: 2 screens, 3 questions, 7s, 454 tokens\r\nscreen question 0.72!\r\n", "uicheck: 2 screens, 3 questions, 17s, 454 tokens\r\nscreen question 0.72!\r\n", "uicheck: 2 screens, 3 questions, 17s, 454 tokens\r\nscreen question 0.73!\r\n", []string{"go", "run", "./cmd/theora", "uicheck"}},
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
