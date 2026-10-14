package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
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
func captureCommit(run store.Run) string {
	var value attemptRunResult
	_ = json.Unmarshal([]byte(run.Result), &value)
	return value.CandidateCommit
}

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
func assertLineDone(t *testing.T, f *fixture, g *lineGate, want int) {
	f.done()
	if lineMain(t, f).SQLiteTables != want || f.commitSubject(f.publishedHead()) != "Budget g1/t1" {
		t.Fatalf("budget %v subject %s", lineMain(t, f), f.commitSubject(f.publishedHead()))
	}
	for _, run := range f.runs("t1") {
		if run.Attempt != 1 || run.Round != 1 {
			t.Fatalf("consumed attempt/round %+v", run)
		}
	}
	if f.provider.count("t1/implementer") != 1 || len(runsAt(f.runs("t1"), "capture")) != 1 || g.count() == 0 {
		t.Fatal("did not continue from gate")
	}
}

func TestPacketShowsCodeBudget(t *testing.T) {
	t.Parallel()
	f, _ := newLineFixture(t, []graph.Task{{ID: "t1", Touches: []string{"core/engine/stages.go"}}})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "# Code size budget", "core_lines 90 / 100 (여유 10)", "core_package_lines 80 / 100 (여유 20)", "cmd_theora_lines 100 / 100 (여유 0)", "core_packages 12 / 12 (여유 0)", "sqlite_tables 5 / 5 (여유 0)", "core/engine 80 / 100 (여유 20)", "이 상한은 전역 규칙이다.", "엔진이 재서 기록하고 병합 때 상한에 더한다.", "표(`sqlite_tables`)·패키지 수(`core_packages`)를 늘리면 Maestro가 판단한다.")
		return writeSubmit("t1.txt", "complete"), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "# Code size budget", "Task 증가분:", "sqlite_tables +1")
		return passReview(), nil
	})
	waitLineBlocked(t, f)
	approveLines(t, f, "t1", "human")
	f.done()
}

func TestPacketBudgetUsesBaseInsteadOfWorkingEdits(t *testing.T) {
	t.Parallel()
	f, _ := newLineFixture(t, []graph.Task{{ID: "t1", Touches: []string{"core/"}}})
	_, a := seedTaskImplementRun(t, f, "t1")
	if err := os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("inherited edit"), 0600); err != nil {
		t.Fatal(err)
	}
	a.budgetBase = nil
	if err := f.e.taskPacket(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "core_lines 90 / 100 (여유 10)", "core/engine 80 / 100", "core/store 10 / 100")
		return response(toolCall("submit", map[string]any{"summary": "keep edits", "tests_run": []string{}})), nil
	})
	if result, err := f.e.agent(f.ctx, a, "implementer"); err != nil || result.Kind != "submit" {
		t.Fatal(result, err)
	}
}

func TestLineBudgetBlocksBeforeGate(t *testing.T) {
	t.Parallel()
	f, g := newLineFixture(t, oneTask())
	waitLineBlocked(t, f)
	if g.count() != 0 {
		t.Fatal("gate executed before approval")
	}
	runs := runsAt(f.runs("t1"), "gate")
	if len(runs) != 1 || runs[0].Round != 1 {
		t.Fatal(runs)
	}
	stop := readLineStop(runs[0])
	capture := runsAt(f.runs("t1"), "capture")[0]
	if stop == nil || stop.Stage != "candidate" || stop.Main != f.base || stop.Commit != captureCommit(capture) || stop.Over["sqlite_tables"] != 1 {
		t.Fatalf("stop %+v", stop)
	}
}

func TestLineBudgetGrantCandidate(t *testing.T) {
	t.Parallel()
	for _, by := range []string{"human", "maestro"} {
		t.Run(by, func(t *testing.T) {
			t.Parallel()
			f, g := newLineFixture(t, oneTask())
			approved := make(chan struct{})
			if by == "maestro" {
				f.provider.set("t1/maestro", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
					select {
					case <-approved:
					case <-ctx.Done():
						return codex.Response{}, ctx.Err()
					}
					return response(toolCall("grant_budget", map[string]string{"reason": "needed by the specification"})), nil
				})
			}
			waitLineBlocked(t, f)
			if by == "maestro" {
				close(approved)
			} else {
				approveLines(t, f, "t1", by)
			}
			assertLineDone(t, f, g, 6)
			events, err := f.db.Events(f.ctx, runsAt(f.runs("t1"), "gate")[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, event := range events {
				if event.Kind == "note" && strings.Contains(event.Payload, `"line_grant"`) && strings.Contains(event.Payload, `"by":"`+by+`"`) {
					found = true
				}
			}
			if !found {
				t.Fatal("grant missing on blocked gate", events)
			}
		})
	}
}

func TestLineBudgetFastForwardPath(t *testing.T) {
	t.Parallel()
	f, g := newLineFixture(t, oneTask())
	waitLineBlocked(t, f)
	candidate := captureCommit(runsAt(f.runs("t1"), "capture")[0])
	approveLines(t, f, "t1", "human")
	assertLineDone(t, f, g, 6)
	if parents := f.parents(f.publishedHead()); len(parents) != 1 || parents[0] != candidate {
		t.Fatal("Budget not above candidate", parents)
	}
	if g.count() != 1 || filepath.Base(g.paths[0]) == "integration" {
		t.Fatal("fast path ran merged gate", g.paths)
	}
}

func TestCandidateBudgetFileOutOfScope(t *testing.T) {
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
	if err := f.e.captureCandidate(f.ctx, a); failure(err) != graph.ToolDenied {
		t.Fatalf("capture accepted %v", err)
	}
}
