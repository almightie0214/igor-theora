package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type mergedCheck struct {
	f        *fixture
	failures map[int]gate.CommandResult
	trees    []string
	commits  []string
	after    func(int)
}

func (g *mergedCheck) Run(_ context.Context, tree string, commands [][]string, _ gate.Options) (gate.Report, error) {
	if filepath.Base(tree) != "integration" {
		return gate.Report{Passed: true, Commands: []gate.CommandResult{{Argv: commands[0]}}}, nil
	}
	g.trees = append(g.trees, tree)
	g.commits = append(g.commits, g.f.gitCmd("-C", tree, "rev-parse", "HEAD"))
	n := len(g.trees)
	if g.after != nil {
		g.after(n)
	}
	if command, ok := g.failures[n]; ok {
		return gate.Report{Commands: []gate.CommandResult{command}}, nil
	}
	return gate.Report{Passed: true, Commands: []gate.CommandResult{{Argv: commands[0]}}}, nil
}

func goPackageFailure(stdout, stderr string) gate.CommandResult {
	return gate.CommandResult{Argv: []string{"go", "test", "./...", "-count=1"}, ExitCode: 1, Stdout: []byte(stdout), Stderr: []byte(stderr)}
}

func newMergedCheck(t *testing.T, command gate.CommandResult, changed string) (*fixture, *mergedCheck) {
	f := newFixture(t, oneTask(), nil)
	f.write("go.mod", "module example.org/project\n\ngo 1.26\n")
	f.gitCmd("add", "go.mod")
	f.gitCmd("commit", "-qm", "Set module path")
	f.gitCmd("push", "fixture", "main")
	f.base = f.gitCmd("rev-parse", "HEAD")
	f.setGate(command.Argv)
	g := &mergedCheck{f: f, failures: map[int]gate.CommandResult{1: command}}
	f.e.deps.Gate = g
	f.e.deps.Limits.MaxAttempts = 1
	// These checks isolate rerun decisions and the consuming round-cap path.
	f.e.deps.Limits.MaxFixRounds = 1
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		body := "candidate\n"
		if changed == "go.mod" {
			body = "module example.org/project\n\ngo 1.26\n// candidate\n"
		}
		if changed == "theora.gate.json" {
			body = gateFile([]string{"go", "test", "./changed"})
		}
		return writeSubmit(changed, body), nil
	})
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		f.write("external.txt", "new head\n")
		f.gitCmd("add", "external.txt")
		f.gitCmd("commit", "-qm", "Advance integration before merge")
		f.gitCmd("update-ref", "refs/heads/goal/g1", "HEAD")
		return passReview(), nil
	})
	return f, g
}

func mergedNotes(t *testing.T, f *fixture, merge store.Run) []struct {
	GateRun  int64    `json:"gate_run"`
	Packages []string `json:"packages"`
} {
	events, err := f.db.Events(f.ctx, merge.ID)
	if err != nil {
		t.Fatal(err)
	}
	var notes []struct {
		GateRun  int64    `json:"gate_run"`
		Packages []string `json:"packages"`
	}
	for _, event := range events {
		var payload struct {
			Rerun *struct {
				GateRun  int64    `json:"gate_run"`
				Packages []string `json:"packages"`
			} `json:"merged_gate_rerun"`
		}
		if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &payload) == nil && payload.Rerun != nil {
			notes = append(notes, *payload.Rerun)
		}
	}
	return notes
}

func TestMergedGateRerunsUntouchedPackage(t *testing.T) {
	t.Parallel()
	// The summary exceeds the feedback cap; the decision must use full streams.
	command := goPackageFailure(strings.Repeat("log\n", 20000)+"--- FAIL: TestOther\nFAIL\nFAIL\texample.org/project/other\t0.123s\n", "FAIL\texample.org/project/second\t1.200s\n")
	f, g := newMergedCheck(t, command, "changed/file.go")
	g.after = func(n int) {
		if n == 2 {
			assertRetryNotePresent(t, f)
		}
	}
	f.done()
	merges := runsAt(f.runs("t1"), "merge")
	gates := runsAt(f.runs("t1"), "gate")
	if len(merges) != 1 || len(gates) != 3 || len(g.trees) != 2 {
		t.Fatalf("wrong merge/gate counts: %+v", f.runs("t1"))
	}
	if gates[1].Failure != graph.MergedGateFailed || gates[2].Status != "succeeded" || merges[0].Status != "succeeded" {
		t.Fatalf("wrong gate outcomes: %+v", gates)
	}
	notes := mergedNotes(t, f, merges[0])
	if len(notes) != 1 || notes[0].GateRun != gates[1].ID || !reflect.DeepEqual(notes[0].Packages, []string{"other", "second"}) {
		t.Fatalf("wrong retry note: %+v", notes)
	}
	if g.trees[0] != g.trees[1] || g.commits[0] != g.commits[1] || f.task("t1").MergedCommit != g.commits[1] {
		t.Fatal("retry did not check and integrate the same merged tree")
	}
	assertMergedGateRows(t, gates[1:], merges[0], g.trees[0])
}

func assertRetryNotePresent(t *testing.T, f *fixture) {
	merges := runsAt(f.runs("t1"), "merge")
	if len(merges) != 1 || len(mergedNotes(t, f, merges[0])) != 1 {
		t.Error("retry began before merge note was stored")
	}
}

func assertMergedGateRows(t *testing.T, gates []store.Run, merge store.Run, tree string) {
	for _, run := range gates {
		if run.Worktree != tree || run.Attempt != merge.Attempt || run.Round != merge.Round || run.ID <= merge.ID {
			t.Fatalf("retry gate is outside merge: %+v", run)
		}
	}
}

func TestMergedGateNoRerunForTouchedPackage(t *testing.T) {
	t.Parallel()
	for _, changed := range []string{"other/file.go", "other/sub/file.go", "root.txt"} {
		t.Run(changed, func(t *testing.T) {
			t.Parallel()
			pkg := "example.org/project/other"
			if changed == "root.txt" {
				pkg = "example.org/project"
			}
			f, g := newMergedCheck(t, goPackageFailure("FAIL\t"+pkg+"\t0.100s\n", ""), changed)
			assertNoMergedRerun(t, f, g)
		})
	}
}

func assertNoMergedRerun(t *testing.T, f *fixture, g *mergedCheck) {
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	merges := runsAt(f.runs("t1"), "merge")
	gates := runsAt(f.runs("t1"), "gate")
	if len(merges) != 1 || len(gates) != 2 || len(g.trees) != 1 || len(mergedNotes(t, f, merges[0])) != 0 {
		t.Fatalf("unexpected retry: %+v", f.runs("t1"))
	}
	if f.task("t1").BlockedReason != string(graph.MergedGateFailed) || merges[0].Failure != graph.MergedGateFailed || gates[1].Failure != graph.MergedGateFailed {
		t.Fatalf("wrong failure: %+v", f.task("t1"))
	}
	if f.gitCmd("rev-parse", "main") == g.commits[0] {
		t.Fatal("failed tree advanced integration")
	}
}

func TestMergedGateNoRerunForBuildFailure(t *testing.T) {
	t.Parallel()
	valid := "FAIL\texample.org/project/other\t0.100s\n"
	for _, test := range []struct {
		name, stdout, stderr, changed string
		argv                          []string
		outCut, errCut                bool
	}{
		{name: "build", stdout: "FAIL\texample.org/project/other [build failed]\n"},
		{name: "mixed build", stdout: valid, stderr: "FAIL\texample.org/project/bad [build failed]\n"},
		{name: "setup", stdout: valid, stderr: "[setup failed]\n"},
		{name: "bad summary", stdout: valid + "FAIL\texample.org/project/bad\n"},
		{name: "bad time", stdout: valid + "FAIL\texample.org/project/bad\tunknown\n"},
		{name: "no packages", stdout: "--- FAIL: TestOther\nFAIL\n"},
		{name: "not Go", stdout: valid, argv: []string{"other", "test"}},
		{name: "not test", stdout: valid, argv: []string{"go", "build"}},
		{name: "stdout cut", stdout: valid, outCut: true},
		{name: "stderr cut", stdout: valid, errCut: true},
		{name: "module changed", stdout: valid, changed: "go.mod"},
		{name: "sum changed", stdout: valid, changed: "go.sum"},
		{name: "gate changed", stdout: valid, changed: "theora.gate.json"},
		{name: "external module", stdout: valid + "FAIL\texample.net/project/other\t0.100s\n"},
		{name: "module prefix", stdout: "FAIL\texample.org/project-other\t0.100s\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			command := goPackageFailure(test.stdout, test.stderr)
			command.StdoutTruncated, command.StderrTruncated = test.outCut, test.errCut
			if test.argv != nil {
				command.Argv = test.argv
			}
			changed := test.changed
			if changed == "" {
				changed = "changed/file.go"
			}
			f, g := newMergedCheck(t, command, changed)
			assertNoMergedRerun(t, f, g)
		})
	}
}

func TestMergedGateRerunOncePerMerge(t *testing.T) {
	t.Parallel()
	command := goPackageFailure("FAIL\texample.org/project/other\t0.100s\n", "")
	f, g := newMergedCheck(t, command, "changed/file.go")
	g.failures[3] = command
	g.after = func(n int) {
		if n == 2 {
			f.gitCmd("commit", "--allow-empty", "-qm", "Move head after rerun")
			f.gitCmd("update-ref", "refs/heads/goal/g1", "HEAD")
		}
	}
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	merges := runsAt(f.runs("t1"), "merge")
	gates := runsAt(f.runs("t1"), "gate")
	if len(merges) != 1 || len(gates) != 4 || len(g.trees) != 3 || len(mergedNotes(t, f, merges[0])) != 1 {
		t.Fatalf("retry allowance was reset by CAS: %+v", f.runs("t1"))
	}
	var result mergeResult
	if err := json.Unmarshal([]byte(merges[0].Result), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.HeadsTried) != 2 || result.HeadsTried[0] == result.HeadsTried[1] || g.commits[0] != g.commits[1] || g.commits[1] == g.commits[2] {
		t.Fatalf("did not check two different integration heads: %+v", result)
	}
	if gates[2].Status != "succeeded" || gates[3].Failure != graph.MergedGateFailed || merges[0].Failure != graph.MergedGateFailed {
		t.Fatalf("unexpected CAS gate outcomes: %+v", gates)
	}
}

func TestMergedGateRerunFailureEndsMerge(t *testing.T) {
	t.Parallel()
	first := goPackageFailure("FAIL\texample.org/project/other\t0.100s\n", "")
	f, g := newMergedCheck(t, first, "changed/file.go")
	g.failures[2] = goPackageFailure("FAIL\texample.org/project/second\t0.200s\n", "second failure")
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	gates := runsAt(f.runs("t1"), "gate")
	merges := runsAt(f.runs("t1"), "merge")
	if len(gates) != 3 || len(merges) != 1 || gates[2].Failure != graph.MergedGateFailed || merges[0].Failure != graph.MergedGateFailed {
		t.Fatalf("retry failure did not end merge: %+v", f.runs("t1"))
	}
	if !strings.Contains(gates[2].Result, "second failure") || len(mergedNotes(t, f, merges[0])) != 1 {
		t.Fatal("retry failure output or note missing")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "changed", "file.go")); !os.IsNotExist(err) {
		t.Fatalf("failed tree changed primary: %v", err)
	}
}
