package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"

	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
)

type mergedCheck struct {
	f        *fixture
	failures map[int]gate.CommandResult
	trees    []string
	commits  []string
	before   func(int) error
}

func (g *mergedCheck) Run(ctx context.Context, tree string, commands [][]string, _ gate.Options) (gate.Report, error) {
	if filepath.Base(tree) != "integration" {
		return gate.Report{Passed: true, Commands: []gate.CommandResult{{Argv: commands[0]}}}, nil
	}
	g.trees = append(g.trees, tree)
	// head 확인이 실패해도 호출자의 진입 통지를 잃지 않는다.
	n := len(g.trees)
	if g.before != nil {
		if err := g.before(n); err != nil {
			return gate.Report{}, err
		}
	}
	head, err := g.f.git.WorktreeHead(ctx, tree)
	if err != nil {
		g.f.t.Error(err)
		return gate.Report{}, err
	}
	g.commits = append(g.commits, head)
	if command, ok := g.failures[n]; ok {
		return gate.Report{Commands: []gate.CommandResult{command}}, nil
	}
	return gate.Report{Passed: true, Commands: []gate.CommandResult{{Argv: commands[0]}}}, nil
}

func goPackageFailure(stdout, stderr string) gate.CommandResult {
	return gate.CommandResult{Argv: []string{"go", "test", "./...", "-count=1"}, ExitCode: 1, Stdout: []byte(stdout), Stderr: []byte(stderr)}
}

func caseMergedGateRerunRecordsTree(t *testing.T) {
	t.Parallel()
	t.Run("rerun records tree", caseMergedGateRerunLeaf)
	t.Run("ineligible", caseMergedGateIneligible)
}

func caseMergedGateRerunLeaf(t *testing.T) { synctest.Test(t, bubbleCaseMergedGateRerunLeaf) }

func bubbleCaseMergedGateRerunLeaf(t *testing.T) {
	command := goPackageFailure(strings.Repeat("log\n", 20000)+"--- FAIL: TestOther\nFAIL\nFAIL\texample.org/project/other\t0.123s\n", "FAIL\texample.org/project/second\t1.200s\n")
	f, g := newMergedCheck(t, command, "changed/file.go")
	g.before = func(n int) error {
		if n == 2 {
			return assertRetryNotePresent(t, f)
		}
		return nil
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

func caseMergedGateIneligible(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubbleCaseMergedGateIneligible)
}

func bubbleCaseMergedGateIneligible(t *testing.T) {
	f, g := newMergedCheck(t, goPackageFailure("FAIL\texample.org/project/other\t0.100s\n", ""), "other/file.go")
	assertNoMergedRerun(t, f, g)
}

func assertNoMergedRerun(t *testing.T, f *fixture, g *mergedCheck) {
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("t1"), nil)
	cause := f.e.runAttemptStages(f.ctx, a, true)
	designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	merges := runsAt(f.runs("t1"), "merge")
	gates := runsAt(f.runs("t1"), "gate")
	if len(merges) != 1 || len(gates) != 2 || len(g.trees) != 1 || len(mergedNotes(t, f, merges[0])) != 0 {
		t.Fatalf("unexpected retry: %+v", f.runs("t1"))
	}
	if merges[0].Failure != graph.MergedGateFailed || gates[1].Failure != graph.MergedGateFailed {
		t.Fatalf("wrong failure: %+v", f.task("t1"))
	}
	if f.branchHead("main") == g.commits[0] {
		t.Fatal("failed tree advanced integration")
	}
}

func assertRetryNotePresent(t *testing.T, f *fixture) error {
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: f.goalID, ID: "t1"}, nil)
	if err != nil {
		t.Error(err)
		return err
	}
	merges := runsAt(runs, "merge")
	if len(merges) != 1 || len(mergedNotes(t, f, merges[0])) != 1 {
		err := fmt.Errorf("retry began before merge note was stored")
		t.Error(err)
		return err
	}
	return nil
}

func assertMergedGateRows(t *testing.T, gates []store.Run, merge store.Run, tree string) {
	for _, run := range gates {
		if run.Worktree != tree || run.Attempt != merge.Attempt || run.Round != merge.Round || run.ID <= merge.ID {
			t.Fatalf("retry gate is outside merge: %+v", run)
		}
	}
}

func newMergedCheck(t *testing.T, command gate.CommandResult, changed string) (*fixture, *mergedCheck) {
	return mergedCheckFixture(t, newFixture(t, oneTask(), nil), command, changed)
}

func mergedCheckFixture(t *testing.T, f *fixture, command gate.CommandResult, changed string) (*fixture, *mergedCheck) {
	f.write("go.mod", "module example.org/project\n\ngo 1.26\n")
	f.commit(nil)
	f.moveMain("HEAD")
	f.base = f.head()
	f.setGate(command.Argv)
	g := &mergedCheck{f: f, failures: map[int]gate.CommandResult{1: command}}
	f.e.deps.Gate = g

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
		f.commit(nil)
		f.moveMain("HEAD")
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
		t.Error(err)
		return nil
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
