package engine

import (
	"context"
	"encoding/json"
	"errors"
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

// Measurement stays below the cap until the candidate file exists.
func autoLineFixture(t *testing.T, extra, tables int) (*fixture, *lineGate) {
	f, g := newLineFixture(t, oneTask())
	measure := f.e.deps.MeasureLines
	f.e.deps.MeasureLines = func(root string) (LineBudget, error) {
		b, err := measure(root)
		b.SQLiteTables = 5
		if _, err := os.Stat(filepath.Join(root, "t1.txt")); err == nil {
			b.CoreLines, b.SQLiteTables = 100+extra, 5+tables
		}
		return b, err
	}
	return f, g
}

type engineLineNote struct {
	By, Reason string
	Over       map[string]int
	Run        store.Run
}

func engineLineNotes(t *testing.T, f *fixture) []engineLineNote {
	var notes []engineLineNote
	for _, run := range f.runs("t1") {
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			var value struct {
				Grant *engineLineNote `json:"line_grant"`
			}
			if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &value) == nil && value.Grant != nil && value.Grant.By == "engine" {
				value.Grant.Run = run
				notes = append(notes, *value.Grant)
			}
		}
	}
	return notes
}

func assertEngineLineNote(t *testing.T, note engineLineNote, stage string, over map[string]int) {
	if note.By != "engine" || note.Reason != "auto" || note.Run.Stage != stage || !reflect.DeepEqual(note.Over, over) {
		t.Fatalf("grant %+v, want %s %v", note, stage, over)
	}
}

func TestLineBudgetAutoGrantCandidate(t *testing.T) {
	t.Parallel()
	f, g := autoLineFixture(t, 86, 0)
	f.done()
	notes := engineLineNotes(t, f)
	if len(notes) != 1 {
		t.Fatal(notes)
	}
	assertEngineLineNote(t, notes[0], "gate", map[string]int{"core_lines": 86})
	if notes[0].Run.Status != "succeeded" || readLineStop(notes[0].Run) != nil || g.count() != 1 || g.caps[0].CoreLines != 186 || lineMain(t, f).CoreLines != 186 {
		t.Fatal("candidate grant did not reach gate and main", notes, g.caps, lineMain(t, f))
	}
	if f.provider.count("t1/maestro") != 0 || f.provider.count("t1/implementer") != 1 || f.task("t1").Attempt != 1 || f.task("t1").Status != graph.Done {
		t.Fatal("line growth consumed an attempt or invoked Maestro", f.runs("t1"))
	}
	if f.commitSubject(f.publishedHead()) != "Budget g1/t1" || !strings.Contains(f.commitMessage(f.publishedHead()), "Budget-Grant: core_lines 100→186") {
		t.Fatal("missing budget commit", f.commitMessage(f.publishedHead()))
	}
}

func TestLineBudgetTablesStillBlock(t *testing.T) {
	t.Parallel()
	f, g := autoLineFixture(t, 5, 1)
	waitLineBlocked(t, f)
	if g.count() != 0 {
		t.Fatal("gate ran before table approval")
	}
	run := runsAt(f.runs("t1"), "gate")[0]
	stop := readLineStop(run)
	if stop == nil || !reflect.DeepEqual(stop.Over, map[string]int{"sqlite_tables": 1}) || strings.Contains(f.task("t1").BlockedReason, "core_lines") {
		t.Fatal("line overage leaked into structural stop", stop)
	}
	notes := engineLineNotes(t, f)
	if len(notes) != 1 || notes[0].Run.ID != run.ID {
		t.Fatal(notes)
	}
	assertEngineLineNote(t, notes[0], "gate", map[string]int{"core_lines": 5})
	approveLines(t, f, "t1", "human")
	f.done()
	if lineMain(t, f).CoreLines != 105 || lineMain(t, f).SQLiteTables != 6 || g.caps[0].CoreLines != 105 || g.caps[0].SQLiteTables != 6 || len(engineLineNotes(t, f)) != 1 {
		t.Fatal("mixed grants not applied exactly once", g.caps, lineMain(t, f))
	}
}

// The first merged command can fail in a package untouched by the candidate.
type autoMergedGate struct {
	*lineGate
	failOnce bool
}

func (g *autoMergedGate) Run(ctx context.Context, tree string, commands [][]string, opts gate.Options) (gate.Report, error) {
	report, err := g.lineGate.Run(ctx, tree, commands, opts)
	if err == nil && filepath.Base(tree) == "integration" && g.failOnce {
		g.failOnce = false
		data, readErr := os.ReadFile(filepath.Join(tree, "go.mod"))
		if readErr != nil {
			return gate.Report{}, readErr
		}
		return gate.Report{Commands: []gate.CommandResult{goPackageFailure("FAIL\t"+gateModule(data)+"/other\t0.123s\n", "")}}, nil
	}
	return report, err
}

func TestLineBudgetAutoGrantMerged(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"ordinary", "rerun", "ack-lost", "cas", "repair"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f, g := autoLineFixture(t, 10, 0)
			if mode == "rerun" {
				f.base = f.commit(map[string]string{"go.mod": "module example.org/project\n\ngo 1.26\n"})
				f.moveMain(f.base)
			}
			a := seedLineCandidate(t, f, "t1")
			a.entry = "gate"
			if err := f.e.roundStages(f.ctx, a); err != nil {
				t.Fatal(err)
			}
			if a.lineMeasure == nil || a.lineMeasure.CoreLines != 110 {
				t.Fatal("candidate measurement missing")
			}
			advanceLineMain(f, 100)
			measure := f.e.deps.MeasureLines
			f.e.deps.MeasureLines = func(root string) (LineBudget, error) {
				b, err := measure(root)
				if filepath.Base(root) == "integration" {
					b.CoreLines = 130
				}
				return b, err
			}
			if mode == "rerun" {
				f.e.deps.Gate = &autoMergedGate{lineGate: g, failOnce: true}
			}
			if mode == "ack-lost" {
				f.e.deps.Git = &lineAckGit{Git: f.git, fail: true}
			}
			if mode == "cas" {
				f.failNext("PushCommit", errors.New("push rejected"))
			}
			g.failMerged = mode == "repair"
			err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) })
			if mode == "repair" {
				a = repairAutoMerged(t, f, g, a, err)
			} else if err != nil {
				t.Fatal(err)
			}
			assertAutoMergedResult(t, f, g, a, mode)
		})
	}
}

func repairAutoMerged(t *testing.T, f *fixture, g *lineGate, a *attemptState, cause error) *attemptState {
	if failure(cause) != graph.MergedGateFailed {
		t.Fatal(cause)
	}
	next := a.result.(*mergeResult).Continue
	if next == nil || f.fileAt(next.Candidate, "theora.budget.json") != f.fileAt(next.Base, "theora.budget.json") {
		t.Fatal("engine Budget commit entered the repair candidate", next)
	}
	if err := f.e.closeStage(f.ctx, a, cause, ""); err != nil {
		t.Fatal(err)
	}
	g.failMerged = false
	f.e = New(f.e.deps)
	a, err := f.e.restartAttempt(f.ctx, f.task("t1"))
	if err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("submit", map[string]any{"summary": "unchanged external gate failure", "tests_run": []string{}})), nil
	})
	out := f.e.runAttempt(f.ctx, a, false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged || a.round != 2 || a.task.Attempt != 1 {
		t.Fatal(out, a.round)
	}
	return a
}

func assertAutoMergedResult(t *testing.T, f *fixture, g *lineGate, a *attemptState, mode string) {
	if a.lineMeasure == nil || a.lineMeasure.CoreLines != 130 {
		t.Fatal("merged measurement missing")
	}
	notes := engineLineNotes(t, f)
	if len(notes) != 2 {
		t.Fatal(notes)
	}
	assertEngineLineNote(t, notes[0], "gate", map[string]int{"core_lines": 10})
	assertEngineLineNote(t, notes[1], "merge", map[string]int{"core_lines": 20})
	for i, cap := range g.caps {
		want := 130
		if i == 0 {
			want = 110
		}
		if cap.CoreLines != want {
			t.Fatal("gate used stale budget", g.caps)
		}
	}
	wantGates := 2
	if mode == "rerun" || mode == "cas" || mode == "repair" {
		wantGates = 3
	}
	if g.count() != wantGates || lineMain(t, f).CoreLines != 130 || !strings.Contains(f.commitMessage(f.publishedHead()), "Budget-Grant: core_lines 100→130") {
		t.Fatal("merged budget not committed before gate", g.caps, lineMain(t, f))
	}
	if mode == "rerun" && len(mergedNotes(t, f, runsAt(f.runs("t1"), "merge")[0])) != 1 {
		t.Fatal("no merged gate rerun")
	}
	assertAutoMergedRestart(t, f, g, wantGates)
}

func assertAutoMergedRestart(t *testing.T, f *fixture, g *lineGate, wantGates int) {
	published, commits := f.publishedHead(), len(f.calls("CommitBudget"))
	// Restart after publication but before the Task done transition.
	f.e = New(f.e.deps)
	f.done()
	if f.publishedHead() != published || len(f.calls("CommitBudget")) != commits || len(engineLineNotes(t, f)) != 2 || g.count() != wantGates {
		t.Fatal("restart repeated grants or gate", engineLineNotes(t, f), f.calls("CommitBudget"))
	}
}

func TestLineBudgetRetryDropsEngineGrant(t *testing.T) {
	t.Parallel()
	f, g := autoLineFixture(t, 5, 1)
	a := seedLineCandidate(t, f, "t1")
	blockLineStage(t, f, a, "gate", func() error { return f.e.gate(f.ctx, a, a.worktree, a.base, false) })
	if len(engineLineNotes(t, f)) != 1 {
		t.Fatal("initial engine grant missing")
	}
	if err := f.db.Retry(f.ctx, ref(f.task("t1")), "human", "new approach"); err != nil {
		t.Fatal(err)
	}
	grants, err := f.e.lineGrants(f.ctx, f.task("t1"))
	if err != nil || len(grants) != 0 {
		t.Fatal("retry retained engine grant", grants, err)
	}
	measure := f.e.deps.MeasureLines
	f.e.deps.MeasureLines = func(root string) (LineBudget, error) {
		b, err := measure(root)
		b.SQLiteTables = 5
		if _, err := os.Stat(filepath.Join(root, "t1.txt")); err == nil {
			b.CoreLines = 108
		}
		return b, err
	}
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("t1.txt", "new approach"), nil
	})
	f.done()
	notes := engineLineNotes(t, f)
	if len(notes) != 2 {
		t.Fatal(notes)
	}
	assertEngineLineNote(t, notes[1], "gate", map[string]int{"core_lines": 8})
	if lineMain(t, f).CoreLines != 108 || g.caps[0].CoreLines != 108 {
		t.Fatal("retry used stale grant", lineMain(t, f), g.caps)
	}
}
