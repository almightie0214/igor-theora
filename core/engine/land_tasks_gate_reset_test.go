package engine

import (
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestLandAdditionResetClosesOpenGate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	r, task := plannedLand(t, f, "sync")
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 1, Stage: "gate", BaseCommit: r.Base, CandidateCommit: r.Candidate, Worktree: r.Worktree, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	reopenLand(t, f)
	gates := runsAt(f.runs("t1"), "gate")
	last := gates[len(gates)-1]
	if last.ID != id || last.Status != "interrupted" {
		t.Fatalf("source finalization abandoned open gate: %+v", last)
	}
	checkLandOrigin(t, f, r, task)
	scriptAfterLandReset(t, f, r, "sync")
	f.done()
}
