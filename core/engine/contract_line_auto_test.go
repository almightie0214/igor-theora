package engine

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

func caseCandidateGrowth(t *testing.T) {
	t.Parallel()
	f, g := newLineFixture(t, oneTask())
	f.e.deps.MeasureLines = func(string) (LineBudget, error) {
		return LineBudget{CoreLines: 500, CorePackageLines: 400, CmdTheoraLines: 300, CorePackages: 20, SQLiteTables: 8}, nil
	}
	f.until(func() bool { return f.task("t1").Status == graph.Done || f.task("t1").Status == graph.Blocked })
	if task := f.task("t1"); task.Status != graph.Done || task.Attempt != 1 || g.count() != 1 {
		t.Fatalf("growth did not pass candidate gate and publish: %+v runs=%+v", task, f.runs("t1"))
	}
	if f.fileAt(f.publishedHead(), "t1.txt") != "implemented\n" {
		t.Fatal("candidate content was not published")
	}
}

func caseHistoricalLineGrant(t *testing.T) {
	t.Parallel()
	f, g := newLineFixture(t, oneTask())
	seedLineBlocked(t, f, "candidate")
	approveLines(t, f, "t1", "human")
	f.e.deps.MeasureLines = func(string) (LineBudget, error) {
		return LineBudget{CoreLines: 500, CorePackageLines: 400, CmdTheoraLines: 300, CorePackages: 20, SQLiteTables: 8}, nil
	}
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		f.moveMain(f.commit(map[string]string{"external.txt": "moved\n"}))
		return passReview(), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Done || f.task("t1").Status == graph.Blocked })
	if task := f.task("t1"); task.Status != graph.Done || task.Attempt != 1 || g.count() != 2 {
		t.Fatalf("stored grant did not finish candidate and moved main: %+v runs=%+v", task, f.runs("t1"))
	}
	budget := lineMain(t, f)
	if budget.CoreLines != 100 || budget.CorePackageLines != 100 || budget.CmdTheoraLines != 100 || budget.CorePackages != 12 || budget.SQLiteTables != 6 {
		t.Fatal("publication did not apply exactly the stored grant", budget)
	}
	if f.commitSubject(f.publishedHead()) != "Budget g1/t1" || f.fileAt(f.publishedHead(), "external.txt") != "moved\n" {
		t.Fatal("historical publication lost the moved main")
	}
}

func caseMergedGrowth(t *testing.T) {
	t.Parallel()
	for _, outcome := range []string{"pass", "structure violation", "gate failure"} {
		t.Run(outcome, func(t *testing.T) {
			t.Parallel()
			f, _ := newLineFixture(t, oneTask())
			f.e.deps.MeasureLines = func(root string) (LineBudget, error) {
				b := LineBudget{CoreLines: 90, CorePackageLines: 80, CmdTheoraLines: 90, CorePackages: 12, SQLiteTables: 5}
				if filepath.Base(root) == "integration" {
					b = LineBudget{CoreLines: 500, CorePackageLines: 400, CmdTheoraLines: 300, CorePackages: 20, SQLiteTables: 8}
				}
				return b, nil
			}
			g := &mergedCheck{f: f, failures: map[int]gate.CommandResult{}}
			f.e.deps.Gate = g
			f.e.deps.Limits.MaxFixRounds, f.e.deps.Limits.MaxAttempts = 1, 1
			if outcome != "pass" {
				argv := []string{"fixture", "fail"}
				if outcome == "structure violation" {
					argv = []string{"go", "run", "./cmd/structurecheck", "-root", "."}
				}
				g.failures[1] = gate.CommandResult{Argv: argv, ExitCode: 1, Stderr: []byte(outcome)}
			}
			f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
				f.moveMain(f.commit(map[string]string{"external.txt": "moved\n"}))
				return passReview(), nil
			})
			f.until(func() bool { return f.task("t1").Status == graph.Done || f.task("t1").Status == graph.Blocked })
			if outcome == "pass" {
				if task := f.task("t1"); task.Status != graph.Done || task.Attempt != 1 || len(g.trees) != 1 || task.MergedCommit != g.commits[0] {
					t.Fatalf("merged growth was not published: %+v runs=%+v", task, f.runs("t1"))
				}
			} else {
				assertNoMergedRerun(t, f, g)
			}
		})
	}
}
