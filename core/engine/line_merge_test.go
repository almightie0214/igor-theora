package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func seedLineCandidate(t *testing.T, f *fixture, id string) *attemptState {
	_, a := seedTaskImplementRun(t, f, id)
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	return a
}
func blockLineStage(t *testing.T, f *fixture, a *attemptState, stage string, execute func() error) {
	err := f.e.stage(f.ctx, a, stage, execute)
	if failure(err) != graph.LineBudgetExceeded {
		t.Fatalf("did not block: %v", err)
	}
	out := f.e.fail(f.ctx, a, err)
	if out.err != nil {
		t.Fatal(out.err)
	}
	f.transition(a.task.ID, out.event)
}
func continueLineGate(t *testing.T, f *fixture, a *attemptState) *attemptState {
	blockLineStage(t, f, a, "gate", func() error { return f.e.gate(f.ctx, a, a.worktree, a.base, false) })
	approveLines(t, f, a.task.ID, "human")
	next, err := f.e.grantedLinesEntry(f.ctx, f.task(a.task.ID))
	if err != nil || next == nil || next.entry != "gate" {
		t.Fatalf("entry %+v %v", next, err)
	}
	f.transition(a.task.ID, graph.Event{Kind: graph.AttemptStarted})
	next.task = f.task(a.task.ID)
	if err := f.e.roundStages(f.ctx, next); err != nil {
		t.Fatal(err)
	}
	return next
}
func advanceLineMain(f *fixture, cap int) string {
	budget := LineBudget{CoreLines: cap, CorePackageLines: 100, CmdTheoraLines: 100, CorePackages: 12, SQLiteTables: 5}
	data, _ := json.Marshal(budget)
	head := f.commit(map[string]string{"other.txt": fmt.Sprint(cap), "theora.budget.json": string(data)})
	f.moveMain(head)
	return head
}

func TestLineBudgetGrantMerged(t *testing.T) {
	t.Parallel()
	f, g := newLineFixture(t, oneTask())
	a := continueLineGate(t, f, seedLineCandidate(t, f, "t1"))
	advanceLineMain(f, 100)
	measure := f.e.deps.MeasureLines
	f.e.deps.MeasureLines = func(root string) (LineBudget, error) {
		b, err := measure(root)
		if filepath.Base(root) == "integration" {
			b.SQLiteTables = 7
		}
		return b, err
	}
	blockLineStage(t, f, a, "merge", func() error { return f.e.merge(f.ctx, a) })
	runs := runsAt(f.runs("t1"), "gate")
	stop := readLineStop(runs[len(runs)-1])
	if stop == nil || stop.Stage != "merged" || stop.Over["sqlite_tables"] != 1 || g.count() != 1 {
		t.Fatalf("stop %+v gates %d", stop, g.count())
	}
	// Another Task uses the detached integration tree while this one is blocked.
	path, err := f.git.PrepareGoalDesign(f.ctx, f.base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.git.CommitGoalDesign(f.ctx, path, "other", "other design"); err != nil {
		t.Fatal(err)
	}
	approveLines(t, f, "t1", "human")
	deps := f.e.deps
	f.e = New(deps)
	next, err := f.e.grantedLinesEntry(f.ctx, f.task("t1"))
	if err != nil || next == nil || next.entry != "merge" || next.round != 1 {
		t.Fatalf("restart %+v %v", next, err)
	}
	assertLineDone(t, f, g, 7)
	if g.count() != 2 {
		t.Fatal("merged grant reran candidate gate", g.paths)
	}
}

func TestLineBudgetGrantsAddUp(t *testing.T) {
	t.Parallel()
	f, _ := newLineFixture(t, []graph.Task{{ID: "t1"}, {ID: "t2"}})
	for _, id := range []string{"t1", "t2"} {
		a := seedLineCandidate(t, f, id)
		blockLineStage(t, f, a, "gate", func() error { return f.e.gate(f.ctx, a, a.worktree, a.base, false) })
		approveLines(t, f, id, "human")
	}
	f.e.deps.Limits.MaxParallelTasks = 1
	f.done()
	if cap := lineMain(t, f); cap.SQLiteTables != 8 {
		t.Fatal("grants not additive", cap)
	}
	for _, id := range []string{"t1", "t2"} {
		if f.provider.count(id+"/implementer") != 1 {
			t.Fatal("reimplemented", id)
		}
	}
}

type lineAckGit struct {
	Git
	fail bool
}

func (g *lineAckGit) PushCommit(ctx context.Context, remote, commit, branch string) error {
	if err := g.Git.PushCommit(ctx, remote, commit, branch); err != nil {
		return err
	}
	if g.fail {
		g.fail = false
		return fmt.Errorf("lost push acknowledgement")
	}
	return nil
}
func TestLineBudgetPushAckLost(t *testing.T) {
	t.Parallel()
	f, g := newLineFixture(t, oneTask())
	a := continueLineGate(t, f, seedLineCandidate(t, f, "t1"))
	advanceLineMain(f, 100)
	f.e.deps.Git = &lineAckGit{Git: f.git, fail: true}
	if err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	published := f.publishedHead()
	if lineMain(t, f).SQLiteTables != 6 || f.commitSubject(published) != "Budget g1/t1" {
		t.Fatal("lost budget publication")
	}
	// Simulate death after the merge result but before the Task done transition.
	deps := f.e.deps
	f.e = New(deps)
	f.done()
	if f.publishedHead() != published || len(f.calls("CommitBudget")) != 1 || g.count() != 2 {
		t.Fatal("restart added budget twice", f.calls("CommitBudget"))
	}
}

func TestLineBudgetMergedRepairExcludesBudget(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"unchanged", "edited", "restart", "main-raised"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f, g := newLineFixture(t, oneTask())
			a := continueLineGate(t, f, seedLineCandidate(t, f, "t1"))
			advanceLineMain(f, 100)
			g.failMerged = true
			err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) })
			if failure(err) != graph.MergedGateFailed {
				t.Fatal(err)
			}
			result := a.result.(*mergeResult)
			if result.Continue == nil {
				t.Fatal("missing continuation")
			}
			code := result.Continue.Candidate
			if f.commitSubject(code) == "Budget g1/t1" || f.fileAt(code, "theora.budget.json") != f.fileAt(result.Continue.Base, "theora.budget.json") {
				t.Fatal("continued budget commit")
			}
			if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
				t.Fatal(err)
			}
			if mode == "main-raised" {
				head := f.commit(map[string]string{"other.txt": "tables raised", "theora.budget.json": `{"core_lines":100,"core_package_lines":100,"cmd_theora_lines":100,"core_packages":12,"sqlite_tables":8}`})
				f.moveMain(head)
			}
			if mode == "restart" || mode == "main-raised" {
				next, err := f.e.restartAttempt(f.ctx, f.task("t1"))
				if err != nil {
					t.Fatal(err)
				}
				a = next
			} else {
				f.e.continueMergedRound(a)
			}
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				path := a.worktree
				data, err := os.ReadFile(filepath.Join(path, "theora.budget.json"))
				if err != nil || string(data) != f.fileAt(a.base, "theora.budget.json") {
					t.Errorf("worktree contains engine budget edit: %s %v", data, err)
				}
				if mode == "edited" {
					return writeSubmit("t1.txt", "repair"), nil
				}
				return response(toolCall("submit", map[string]any{"summary": "unchanged failure was external", "tests_run": []string{}})), nil
			})
			g.failMerged = false
			out := f.e.runAttempt(f.ctx, a, false)
			if out.err != nil || out.event.Kind != graph.AttemptMerged {
				t.Fatalf("out %+v logs %s", out, f.log.String())
			}
			f.transition("t1", out.event)
			wantTables := map[string]int{"unchanged": 6, "edited": 6, "restart": 6, "main-raised": 9}[mode]
			if lineMain(t, f).CoreLines != 100 || lineMain(t, f).SQLiteTables != wantTables || !strings.Contains(f.commitMessage(f.publishedHead()), "Budget-Grant: sqlite_tables") {
				t.Fatal("wrong final budget", lineMain(t, f))
			}
		})
	}
}

func TestLineBudgetGrantTables(t *testing.T) {
	t.Parallel()
	f, g := newLineFixture(t, oneTask())
	measure := f.e.deps.MeasureLines
	f.e.deps.MeasureLines = func(root string) (LineBudget, error) {
		b, err := measure(root)
		b.CoreLines = 90
		if _, err := os.Stat(filepath.Join(root, "t1.txt")); err == nil {
			b.SQLiteTables = 6
		}
		return b, err
	}
	waitLineBlocked(t, f)
	stop := readLineStop(runsAt(f.runs("t1"), "gate")[0])
	if stop.Over["sqlite_tables"] != 1 || len(stop.Over) != 1 {
		t.Fatal(stop)
	}
	approveLines(t, f, "t1", "human")
	f.done()
	if lineMain(t, f).SQLiteTables != 6 || g.caps[0].SQLiteTables != 6 {
		t.Fatal("table grant absent from candidate gate", g.caps)
	}
}
