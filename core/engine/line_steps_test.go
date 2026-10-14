package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func growthFixture(t *testing.T, n int) *fixture {
	var tasks []graph.Task
	for i := 1; i <= n; i++ {
		tasks = append(tasks, graph.Task{ID: fmt.Sprintf("t%d", i)})
	}
	f, _ := newLineFixture(t, tasks)
	cap := LineBudget{CoreLines: 50000, CorePackageLines: 50000, CmdTheoraLines: 50000, CorePackages: 12, SQLiteTables: 5}
	data, _ := json.Marshal(cap)
	f.base = f.commit(map[string]string{"theora.budget.json": string(data)})
	f.moveMain(f.base)
	return f
}
func growthCount(f *fixture, lines int) {
	f.e.deps.MeasureLines = func(string) (LineBudget, error) {
		return LineBudget{CoreLines: 10000, CorePackageLines: lines, CmdTheoraLines: 10000, PackageLines: map[string]int{"core/engine": lines}}, nil
	}
}
func growthLanding(t *testing.T, f *fixture, id string, lines int) *attemptState {
	growthCount(f, lines)
	a := seedLineCandidate(t, f, id)
	a.entry = "gate"
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	return a
}
func growthRows(t *testing.T, f *fixture) []store.LineStep {
	rows, err := f.db.LineSteps(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var result []store.LineStep
	for _, row := range rows {
		if row.Key == "core_package_lines" {
			result = append(result, row)
		}
	}
	return result
}
func assertGrowth(t *testing.T, rows []store.LineStep, bands ...int) {
	if len(rows)*2 != len(bands) {
		t.Fatal(rows, bands)
	}
	for i, row := range rows {
		if row.From != bands[2*i] || row.To != bands[2*i+1] {
			t.Fatal(rows, bands)
		}
	}
}
func TestLineStepNoteOnLanding(t *testing.T) {
	t.Parallel()
	f := growthFixture(t, 3)
	for i, lines := range []int{10050, 10300, 12010} {
		growthLanding(t, f, fmt.Sprintf("t%d", i+1), lines)
	}
	rows := growthRows(t, f)
	assertGrowth(t, rows, 10000, 10000, 10000, 10000, 10000, 12000)
	if rows[2].Package != "core/engine" || rows[2].Task.ID != "t3" || rows[2].Lines != 12010 {
		t.Fatal(rows)
	}
}
func TestLineStepDownAfterShrink(t *testing.T) {
	t.Parallel()
	f := growthFixture(t, 3)
	for i, lines := range []int{10050, 12010, 11900} {
		growthLanding(t, f, fmt.Sprintf("t%d", i+1), lines)
	}
	rows := growthRows(t, f)
	assertGrowth(t, rows, 10000, 10000, 10000, 12000, 12000, 10000)
	if len(store.ActiveLineSteps(rows)) != 0 {
		t.Fatal(rows)
	}
}
func TestLineStepSameBandKeepsCard(t *testing.T) {
	t.Parallel()
	f := growthFixture(t, 4)
	for i, lines := range []int{10050, 12010, 12050} {
		growthLanding(t, f, fmt.Sprintf("t%d", i+1), lines)
	}
	rows := growthRows(t, f)
	assertGrowth(t, rows, 10000, 10000, 10000, 12000, 12000, 12000)
	active := store.ActiveLineSteps(rows)
	if len(active) != 1 || active[0].Task.ID != "t2" || active[0].Lines != 12010 {
		t.Fatal(active)
	}
	growthLanding(t, f, "t4", 11900)
	if len(store.ActiveLineSteps(growthRows(t, f))) != 0 {
		t.Fatal("shrink kept card")
	}
}

func growthValidation(t *testing.T, f *fixture, id, commit string, lines int) (int64, mergeValidated) {
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: id, Stage: "merge", Attempt: 1, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	b := LineBudget{CoreLines: 10000, CorePackageLines: lines, CmdTheoraLines: 10000, PackageLines: map[string]int{"core/engine": lines}}
	v := mergeValidated{Head: f.base, Commit: commit, Measure: landingMeasure(&b)}
	if err := f.e.writeNote(f.ctx, run, map[string]any{"merge_validated": v}); err != nil {
		t.Fatal(err)
	}
	return run, v
}
func TestLineStepLateRestartKeepsNewer(t *testing.T) {
	t.Parallel()
	f := growthFixture(t, 3)
	baseline := growthLanding(t, f, "t1", 10050)
	// A is pushed, but dies before publication. B's pre-validation pass must publish A first.
	f.resetHead(baseline.merged)
	aCommit := f.commit(map[string]string{"A.txt": "A"})
	f.moveMain(aCommit)
	aRun, v := growthValidation(t, f, "t2", aCommit, 12010)
	b := growthLanding(t, f, "t3", 11900)
	rows := growthRows(t, f)
	assertGrowth(t, rows, 10000, 10000, 10000, 12000, 12000, 10000)
	if rows[1].Task.ID != "t2" || rows[2].Task.ID != "t3" || len(store.ActiveLineSteps(rows)) != 0 {
		t.Fatal(rows)
	}
	f.e = New(f.e.deps)
	a := &attemptState{runID: aRun, validated: []mergeValidated{v}, result: &mergeResult{}}
	if ok, err := f.e.finishPublished(f.ctx, a, b.merged); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := f.e.finishPublished(f.ctx, a, b.merged); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if len(growthRows(t, f)) != 3 || baseline.merged == aCommit {
		t.Fatal(growthRows(t, f))
	}
}
func TestLineStepClosedGoalStillPublishes(t *testing.T) {
	t.Parallel()
	f := growthFixture(t, 2)
	baseline := growthLanding(t, f, "t1", 10050)
	f.transition("t1", graph.Event{Kind: graph.AttemptMerged, Commit: baseline.merged})
	f.resetHead(baseline.merged)
	aCommit := f.commit(map[string]string{"A.txt": "A"})
	f.moveMain(aCommit)
	_, _ = growthValidation(t, f, "t2", aCommit, 12010)
	if _, err := f.db.CloseGoal(f.ctx, "g1", "closed", "human"); err != nil {
		t.Fatal(err)
	}
	// Another Goal lands and owns the publishing run.
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "other", Title: "Other", Spec: "Other"}, []graph.Task{{GoalID: "other", ID: "b", Title: "B", Spec: "B", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: "other", TaskID: "b", Stage: "merge", Attempt: 1, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.publishLineSteps(f.ctx, run, aCommit); err != nil {
		t.Fatal(err)
	}
	rows := growthRows(t, f)
	assertGrowth(t, rows, 10000, 10000, 10000, 12000)
	if rows[1].Task.GoalID != "g1" || rows[1].Task.ID != "t2" || rows[1].TaskSeq != f.task("t2").Seq {
		t.Fatal(rows)
	}
	bCommit := f.commit(map[string]string{"B.txt": "B"})
	bMeasure := LineBudget{CoreLines: 10000, CorePackageLines: 11900, CmdTheoraLines: 10000}
	if err := f.e.writeNote(f.ctx, run, map[string]any{"merge_validated": mergeValidated{Head: aCommit, Commit: bCommit, Measure: landingMeasure(&bMeasure)}}); err != nil {
		t.Fatal(err)
	}
	f.moveMain(bCommit)
	if err := f.e.publishLineSteps(f.ctx, run, bCommit); err != nil {
		t.Fatal(err)
	}
	rows = growthRows(t, f)
	assertGrowth(t, rows, 10000, 10000, 10000, 12000, 12000, 10000)
	if rows[2].Task.GoalID != "other" || len(store.ActiveLineSteps(rows)) != 0 {
		t.Fatal(rows)
	}
}
func TestLineStepPushRejected(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"merged", "same", "accepted-error"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := growthFixture(t, 2)
			baseline := growthLanding(t, f, "t1", 10050)
			f.transition("t1", graph.Event{Kind: graph.AttemptMerged, Commit: baseline.merged})
			f.resetHead(baseline.merged)
			growthCount(f, 12010)
			a := seedLineCandidate(t, f, "t2")
			a.entry = "gate"
			if err := f.e.roundStages(f.ctx, a); err != nil {
				t.Fatal(err)
			}
			calls := 0
			g := publicationGit{Git: f.git}
			g.push = func(ctx context.Context, remote, commit, branch string) error {
				calls++
				if calls == 1 {
					if mode == "accepted-error" {
						if err := f.git.PushCommit(ctx, remote, commit, branch); err != nil {
							return err
						}
					}
					if mode == "merged" {
						head := f.commit(map[string]string{"other.txt": "advanced"})
						f.moveMain(head)
						growthCount(f, 11900)
					}
					return errors.New("push rejected or response lost")
				}
				return f.git.PushCommit(ctx, remote, commit, branch)
			}
			f.e.deps.Git = g
			if err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) }); err != nil {
				t.Fatal(err)
			}
			rows := growthRows(t, f)
			if len(rows) != 2 || rows[1].Commit != a.merged {
				t.Fatal(rows, a.merged)
			}
			want := 12000
			if mode == "merged" {
				want = 10000
				parents, err := f.git.CommitParents(f.ctx, a.merged)
				if err != nil || len(parents) != 2 || parents[1] != a.candidate {
					t.Fatal(parents, err)
				}
			}
			assertGrowth(t, rows, 10000, 10000, 10000, want)
			active := store.ActiveLineSteps(rows)
			if (len(active) == 0) != (mode == "merged") {
				t.Fatal(active)
			}
		})
	}
}
func TestLineStepPushAckLost(t *testing.T) {
	t.Parallel()
	f := growthFixture(t, 1)
	growthCount(f, 12010)
	a := seedLineCandidate(t, f, "t1")
	a.entry = "gate"
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	offline := false
	g := publicationGit{Git: f.git}
	g.push = func(ctx context.Context, remote, commit, branch string) error {
		if err := f.git.PushCommit(ctx, remote, commit, branch); err != nil {
			return err
		}
		offline = true
		return errors.New("ack lost")
	}
	g.fetch = func(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
		if offline {
			return gitops.CommandResult{}, errors.New("offline")
		}
		return f.git.Fetch(ctx, remote, branch)
	}
	f.e.deps.Git = g
	err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) })
	if failure(err) != graph.Interrupted || len(growthRows(t, f)) != 0 {
		t.Fatal(err, growthRows(t, f))
	}
	offline = false
	f.e = New(f.e.deps)
	next, err := f.e.restartAttempt(f.ctx, f.task("t1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, next, "merge", func() error { return f.e.merge(f.ctx, next) }); err != nil {
		t.Fatal(err)
	}
	rows := growthRows(t, f)
	if len(rows) != 1 || rows[0].Lines != 12010 {
		t.Fatal(rows)
	}
	if err := f.e.stage(f.ctx, next, "merge", func() error { return f.e.merge(f.ctx, next) }); err != nil {
		t.Fatal(err)
	}
	if len(growthRows(t, f)) != 1 || len(f.calls("PushCommit")) != 1 {
		t.Fatal("duplicate landing")
	}
}
