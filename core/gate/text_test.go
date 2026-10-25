package gate

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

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
