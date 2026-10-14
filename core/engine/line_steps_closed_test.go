package engine

import (
	"errors"
	"fmt"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestLineStepRetiresClosedValidations(t *testing.T) {
	t.Parallel()
	f := growthFixture(t, 4)
	landed := f.commit(map[string]string{"landed.txt": "landed"})
	run, _ := growthValidation(t, f, "t1", landed, 12010)
	for i := 2; i <= 4; i++ {
		growthValidation(t, f, fmt.Sprintf("t%d", i), fmt.Sprintf("absent%d", i), 12010)
	}
	// Much deeper than the 50-entry UI log limit, including intervening designs.
	head := landed
	for i := 0; i < 70; i++ {
		head = f.commit(map[string]string{"docs/design/other.md": fmt.Sprintf("Design %d", i)})
	}
	f.moveMain(head)
	if _, err := f.db.CloseGoal(f.ctx, "g1", "closed", "human"); err != nil {
		t.Fatal(err)
	}
	before := len(f.calls("FirstParents"))
	if err := f.e.publishLineSteps(f.ctx, run, head); err != nil {
		t.Fatal(err)
	}
	if len(f.calls("FirstParents"))-before != 1 {
		t.Fatal(f.calls("FirstParents"))
	}
	rows := growthRows(t, f)
	if len(rows) != 1 || rows[0].Commit != landed || rows[0].Task.ID != "t1" {
		t.Fatal(rows)
	}
	assertGrowthRetired(t, f, run, 3)
	pending, err := f.db.UnpublishedLineMeasures(f.ctx)
	if err != nil || len(pending) != 0 {
		t.Fatal(pending, err)
	}
	if err := f.e.publishLineSteps(f.ctx, run, head); err != nil {
		t.Fatal(err)
	}
	if len(f.calls("FirstParents"))-before != 1 {
		t.Fatal("empty pass unnecessarily read history")
	}
}
func TestLineStepRetryAfterRetire(t *testing.T) {
	t.Parallel()
	f := growthFixture(t, 2)
	base := growthLanding(t, f, "t1", 10050)
	f.transition("t1", graph.Event{Kind: graph.AttemptMerged, Commit: base.merged})
	f.resetHead(base.merged)
	c := f.commit(map[string]string{"C.txt": "candidate"})
	run, _ := growthValidation(t, f, "t2", c, 12010)
	f.failNext("PushCommit", errors.New("rejected"))
	if err := f.git.PushCommit(f.ctx, "fixture", c, "main"); err == nil {
		t.Fatal("push not rejected")
	}
	if _, err := f.db.CloseGoal(f.ctx, "g1", "closed", "human"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.publishLineSteps(f.ctx, run, base.merged); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Retry(f.ctx, ref(f.task("t2")), "human", "try again"); err != nil {
		t.Fatal(err)
	}
	next, _ := growthValidation(t, f, "t2", c, 12010)
	if err := f.git.PushCommit(f.ctx, "fixture", c, "main"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.publishLineSteps(f.ctx, next, c); err != nil {
		t.Fatal(err)
	}
	if err := f.e.publishLineSteps(f.ctx, next, c); err != nil {
		t.Fatal(err)
	}
	rows := growthRows(t, f)
	assertGrowth(t, rows, 10000, 10000, 10000, 12000)
	if rows[1].Commit != c || rows[1].Task.ID != "t2" {
		t.Fatal(rows)
	}
}
func TestLineStepPublicationReadFails(t *testing.T) {
	t.Parallel()
	f := growthFixture(t, 1)
	c := f.commit(map[string]string{"C.txt": "candidate"})
	run, _ := growthValidation(t, f, "t1", c, 12010)
	f.failNext("FirstParents", errors.New("history unavailable"))
	if err := f.e.publishLineSteps(f.ctx, run, c); err == nil {
		t.Fatal("history failure ignored")
	}
	if len(growthRows(t, f)) != 0 {
		t.Fatal("published without history")
	}
	pending, err := f.db.UnpublishedLineMeasures(f.ctx)
	if err != nil || len(pending) != 1 {
		t.Fatal(pending, err)
	}
}
func TestLineStepFastRestartMeasuresTree(t *testing.T) {
	t.Parallel()
	f := growthFixture(t, 1)
	growthCount(f, 12010)
	a := seedLineCandidate(t, f, "t1")
	a.entry = "gate"
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	a.lineMeasure = nil
	var measured bool
	measure := f.e.deps.MeasureLines
	f.e.deps.MeasureLines = func(path string) (LineBudget, error) {
		head, err := f.git.WorktreeHead(f.ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		if head != a.candidate {
			t.Fatal("measured wrong tree", head, a.candidate)
		}
		measured = true
		return measure(path)
	}
	if err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if !measured || len(growthRows(t, f)) != 1 {
		t.Fatal(measured, growthRows(t, f))
	}
}
