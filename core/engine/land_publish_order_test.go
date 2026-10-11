package engine

import (
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2EIssueCloseFailureDoesNotBlockOtherLandings(t *testing.T) {
	t.Parallel()
	f, h := mainIssueFixture(t, true)
	run := waitRelease(f, 1)
	addLandGoal(t, f)
	if value := releaseValue(t, run); value.IssueCloseFailed != 9 {
		t.Fatal(value)
	}
	// The failure belongs only to the first Goal's event.
	f.e.deps.Hosting = h.testHosting
	f.until(func() bool { goal, err := f.db.Goal(f.ctx, "g2"); return err == nil && goal.LandedCommit != "" })
	f.waitJobs()
	first, err := f.db.Goal(f.ctx, "g1")
	if err != nil || first.PR != 0 || first.LandedCommit == "" || f.task("t1").Status != graph.Done {
		t.Fatal(first, err)
	}
	second, err := f.db.Goal(f.ctx, "g2")
	if err != nil || second.PR != 0 || second.LandedCommit == "" {
		t.Fatal(second, err)
	}
	if got := f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main"); got != second.LandedCommit {
		t.Fatal(got, second)
	}
}
