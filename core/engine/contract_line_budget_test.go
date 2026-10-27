package engine

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type lineGate struct {
	mu         sync.Mutex
	paths      []string
	caps       []LineBudget
	failMerged bool
}

func (g *lineGate) Run(_ context.Context, path string, _ [][]string, opts gate.Options) (gate.Report, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.paths = append(g.paths, path)
	file, sent := opts.Env["THEORA_BUDGET_FILE"]
	if filepath.Base(path) == "integration" && sent {
		return gate.Report{}, errors.New("merged-tree gate received budget override")
	}
	if file == "" {
		file = filepath.Join(path, "theora.budget.json")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return gate.Report{}, err
	}
	var cap LineBudget
	if err := json.Unmarshal(data, &cap); err != nil {
		return gate.Report{}, err
	}
	g.caps = append(g.caps, cap)
	passed := !g.failMerged || filepath.Base(path) != "integration"
	return gate.Report{Passed: passed}, nil
}

func (g *lineGate) count() int { g.mu.Lock(); defer g.mu.Unlock(); return len(g.paths) }

func waitLineBlocked(t *testing.T, f *fixture) {
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	if task := f.task("t1"); task.Attempt != 1 || !strings.HasPrefix(task.BlockedReason, "line_budget: ") {
		t.Fatalf("task %+v", task)
	}
}

func approveLines(t *testing.T, f *fixture, id, by string) {
	if err := f.db.GrantBudget(f.ctx, ref(f.task(id)), "needed by the specification", by); err != nil {
		t.Fatal(err)
	}
}

func lineMain(t *testing.T, f *fixture) LineBudget {
	var cap LineBudget
	if err := json.Unmarshal([]byte(f.fileAt(f.publishedHead(), "theora.budget.json")), &cap); err != nil {
		t.Fatal(err)
	}
	return cap
}

func caseCandidateBudgetFileOutOfScope(t *testing.T) {
	t.Parallel()
	f, _ := newLineFixture(t, []graph.Task{{ID: "t1", Allowed: []string{"theora.budget.json"}}})
	_, a := seedTaskImplementRun(t, f, "t1")
	if err := os.WriteFile(filepath.Join(a.worktree, "theora.budget.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	if spec.CheckSubmit() == nil {
		t.Fatal("submit allowed global budget change")
	}
	a.submit = &agent.Submit{Summary: "invalid", TestsRun: []string{}}
	if err := f.e.recordTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	tree, _, err := f.git.SubmitTree(f.ctx, a.worktree, a.base)
	if err != nil {
		t.Fatal(err)
	}
	a.gitSubmitTree = tree
	if err := f.e.captureCandidate(f.ctx, a); failure(err) != graph.ToolDenied {
		t.Fatalf("capture accepted %v", err)
	}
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
