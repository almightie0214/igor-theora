package engine

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

type lineGate struct {
	mu    sync.Mutex
	paths []string
}

func (g *lineGate) Run(_ context.Context, path string, _ [][]string, _ gate.Options) (gate.Report, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.paths = append(g.paths, path)
	return gate.Report{Passed: true}, nil
}

func (g *lineGate) count() int { g.mu.Lock(); defer g.mu.Unlock(); return len(g.paths) }

// Stored stops remain valid input even though current gates do not create them.
func seedLineBlocked(t *testing.T, f *fixture, where string) {
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	_, a := seedTaskImplementRun(t, f, "t1")
	a.stage = "implement"
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	a.entry = "capture"
	if where == "merged" {
		if err := f.e.roundStages(f.ctx, a); err != nil {
			t.Fatal(err)
		}
		if err := f.e.openStage(f.ctx, a, "merge"); err != nil {
			t.Fatal(err)
		}
	}
	outer := *a
	if where == "candidate" {
		if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureForRound(f.ctx, a) }); err != nil {
			t.Fatal(err)
		}
	} else {
		path, err := f.git.PrepareIntegration(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		a.worktree = path
	}
	if err := f.e.openStage(f.ctx, a, "gate"); err != nil {
		t.Fatal(err)
	}
	a.result = map[string]any{"line_budget": lineStop{where, a.candidate, f.base, map[string]int{"sqlite_tables": 1}}}
	cause := &agent.RunError{Failure: string(graph.LineBudgetExceeded)}
	if err := f.e.closeStage(f.ctx, a, cause, ""); err != nil {
		t.Fatal(err)
	}
	if where == "merged" {
		*a = outer
		if err := f.e.closeStage(f.ctx, a, cause, ""); err != nil {
			t.Fatal(err)
		}
	}
	taskInputSQL(t, f, "UPDATE tasks SET status='blocked',blocked_reason='line_budget: sqlite_tables 6/5' WHERE goal_id='g1' AND id='t1'")
}

func approveLines(t *testing.T, f *fixture, id, by string) {
	runs := f.runs(id)
	if err := f.e.writeNote(f.ctx, runs[len(runs)-1].ID, map[string]any{"line_grant": map[string]string{"by": by, "reason": "needed by the specification"}}); err != nil {
		t.Fatal(err)
	}
	taskInputSQL(t, f, "UPDATE tasks SET status='ready',blocked_reason='' WHERE goal_id='g1' AND id='"+id+"'")
}

func newLineFixture(t *testing.T, tasks []graph.Task) (*fixture, *lineGate) {
	return setLineFixture(t, newFixture(t, tasks, nil))
}

func setLineFixture(t *testing.T, f *fixture) (*fixture, *lineGate) {
	cap := LineBudget{CoreLines: 100, CorePackageLines: 100, CmdTheoraLines: 100, CorePackages: 12, SQLiteTables: 5}
	data, err := json.Marshal(cap)
	if err != nil {
		t.Fatal(err)
	}
	f.base = f.commit(map[string]string{"theora.budget.json": string(data)})
	f.moveMain(f.base)
	g := &lineGate{}
	f.e.deps.Gate = g
	f.e.deps.ReadLineBudget = func(data []byte) (LineBudget, error) {
		var b LineBudget
		err := json.Unmarshal(data, &b)
		return b, err
	}
	f.e.deps.MeasureLines = func(root string) (LineBudget, error) {
		b := cap
		b.CoreLines, b.CorePackageLines = 90, 80
		b.PackageLines = map[string]int{"core/engine": 80, "core/store": 10}
		if _, err := os.Stat(filepath.Join(root, "t1.txt")); err == nil {
			b.SQLiteTables = 6
		}
		if _, err := os.Stat(filepath.Join(root, "t2.txt")); err == nil {
			b.SQLiteTables = 7
		}
		return b, nil
	}
	return f, g
}
