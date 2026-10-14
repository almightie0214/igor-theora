package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestBudgetNumberFormatting(t *testing.T) {
	t.Parallel()
	for value, want := range map[int]string{-100: "-100", -1000: "-1,000", -1000000: "-1,000,000", 23262: "23,262", 0: "0"} {
		if got := lineNumber(value); got != want {
			t.Fatalf("%d: %s, want %s", value, got, want)
		}
	}
}

func TestLineBudgetEveryKey(t *testing.T) {
	t.Parallel()
	f, g := newLineFixture(t, oneTask())
	f.e.deps.MeasureLines = func(string) (LineBudget, error) {
		return LineBudget{CoreLines: 110, CorePackageLines: 120, CmdTheoraLines: 130, CorePackages: 13, SQLiteTables: 6}, nil
	}
	waitLineBlocked(t, f)
	want := map[string]int{"core_packages": 1, "sqlite_tables": 1}
	stop := readLineStop(runsAt(f.runs("t1"), "gate")[0])
	for key, count := range want {
		if stop.Over[key] != count {
			t.Fatal("wrong overage", stop)
		}
	}
	if len(stop.Over) != len(want) || g.count() != 0 || !strings.Contains(f.task("t1").BlockedReason, "sqlite_tables 6/5") {
		t.Fatal(stop)
	}
	approveLines(t, f, "t1", "human")
	f.done()
	want["core_lines"], want["core_package_lines"], want["cmd_theora_lines"] = 10, 20, 30
	cap := lineMain(t, f).values()
	for key, count := range want {
		if cap[key]-g.caps[0].values()[key] != 0 || cap[key] != (LineBudget{100, 100, 100, 12, 5, nil}).values()[key]+count {
			t.Fatal("missing grant", cap)
		}
	}
}

func TestLineBudgetGrantsStopAtRetry(t *testing.T) {
	t.Parallel()
	f, _ := newLineFixture(t, oneTask())
	a := seedLineCandidate(t, f, "t1")
	blockLineStage(t, f, a, "gate", func() error { return f.e.gate(f.ctx, a, a.worktree, a.base, false) })
	approveLines(t, f, "t1", "human")
	next, err := f.e.grantedLinesEntry(f.ctx, f.task("t1"))
	if err != nil {
		t.Fatal(err)
	}
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	next.task = f.task("t1")
	f.e.deps.MeasureLines = func(string) (LineBudget, error) { return LineBudget{SQLiteTables: 7}, nil }
	blockLineStage(t, f, next, "gate", func() error { return f.e.gate(f.ctx, next, next.worktree, next.base, false) })
	grants, err := f.e.lineGrants(f.ctx, f.task("t1"))
	if err != nil || grants["sqlite_tables"] != 1 {
		t.Fatal(grants, err)
	}
	approveLines(t, f, "t1", "human")
	grants, err = f.e.lineGrants(f.ctx, f.task("t1"))
	if err != nil || grants["sqlite_tables"] != 2 {
		t.Fatal(grants, err)
	}
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	next.task = f.task("t1")
	f.e.deps.MeasureLines = func(string) (LineBudget, error) { return LineBudget{SQLiteTables: 8}, nil }
	blockLineStage(t, f, next, "gate", func() error { return f.e.gate(f.ctx, next, next.worktree, next.base, false) })
	if err := f.db.Retry(f.ctx, ref(f.task("t1")), "human", "new approach"); err != nil {
		t.Fatal(err)
	}
	grants, err = f.e.lineGrants(f.ctx, f.task("t1"))
	if err != nil || len(grants) != 0 {
		t.Fatal("retry retained grants", grants, err)
	}
}

func TestBudgetSubmitRejectsDeletionAndDirectories(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"delete", "directory"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f, _ := newLineFixture(t, []graph.Task{{ID: "t1", Allowed: []string{"theora.budget.json"}}})
			_, a := seedTaskImplementRun(t, f, "t1")
			path := filepath.Join(a.worktree, "theora.budget.json")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if mode == "directory" {
				// A directory is also nonregular and rejected on every platform.
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := f.e.agentSpec(f.ctx, a, "implementer").CheckSubmit(); err == nil {
				t.Fatal("accepted", mode)
			}
		})
	}
}
