package gate

import (
	"strings"
	"testing"
)

func TestGateOutput(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"capture", checkOutputCapture}, {"failure summary", checkSummaryFailures}, {"build summary", checkSummaryBuild}, {"summary caps", checkSummaryCaps}, {"summary order", checkSummaryOrder},
	} {
		t.Run(tc.name, tc.run)
	}
	var observed []Progress
	p := newCommandProgress(Options{Observe: func(p Progress) { observed = append(observed, p) }}, []string{"go", "test", "{affected}"}, 1, 1, []string{"m/a", "m/b", "m/c"})
	out := cappedOutput{limit: 1, progress: p}
	// Fragmented and duplicate lines must count each package exactly once even
	// when the retained raw output was already capped.
	for _, text := range []string{"o", "k\tm/a\t0.1s\nFAIL\tm/b\t0.2s\nok\tm/a\t0.1s\n", "? m/c [no test files]\n"} {
		if _, err := out.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	p.deliver()
	p.emit(&CommandResult{ExitCode: 1})
	last := observed[len(observed)-1]
	if last.Done != 3 || last.Failed != 1 || last.Next != "" || last.Result == nil || !out.truncated {
		t.Fatalf("progress=%+v", observed)
	}
	if len(observed) != 5 || observed[0].Next != "m/a" || observed[1].Next != "m/b" {
		t.Fatalf("progress sequence=%+v", observed)
	}
}

func TestGateEnvironment(t *testing.T) {
	t.Setenv("SECRET", "must-not-leak")
	t.Setenv("THEORA_LIVE", "1")
	t.Setenv("THEORA_BUDGET_FILE", "host-budget")
	t.Setenv("GOFLAGS", "host-flags")
	env := commandEnvironment(map[string]string{"SECRET": "also-secret", "GOFLAGS": "-mod=readonly", "LocalAppData": "cache-root", "TMP": "run-temp", "TEMP": "run-temp", "TMPDIR": "run-temp"})
	for _, entry := range env {
		if strings.HasPrefix(entry, "SECRET=") || strings.HasPrefix(entry, "THEORA_LIVE=") || strings.HasPrefix(entry, "THEORA_BUDGET_FILE=") {
			t.Fatal("unapproved inheritance", env)
		}
	}
	for _, want := range []string{"GOFLAGS=-mod=readonly", "LocalAppData=cache-root", "TMP=run-temp", "TEMP=run-temp", "TMPDIR=run-temp"} {
		found := false
		for _, entry := range env {
			if entry == want {
				found = true
			}
		}
		if !found {
			t.Fatal("missing", want, env)
		}
	}
	got := commandEnvironment(map[string]string{"THEORA_BUDGET_FILE": "candidate-budget"})
	if !strings.Contains("\n"+strings.Join(got, "\n")+"\n", "\nTHEORA_BUDGET_FILE=candidate-budget\n") {
		t.Fatal(got)
	}
}
