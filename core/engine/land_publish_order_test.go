package engine

import (
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2EPublishFailureDoesNotBlockOtherLandings(t *testing.T) {
	t.Parallel()
	f := newIssueFixture(t, oneTask(), nil, 0)
	seedIssueAttempt(f)
	prepareRelease(f)
	addLandGoal(t, f)
	h := newPublishHosting(f, "g1")
	h.fail, h.failTitle = "issue", "Fixture"
	f.until(func() bool { goal, err := f.db.Goal(f.ctx, "g2"); return err == nil && goal.LandedCommit != "" })
	f.waitJobs()
	first, err := f.db.Goal(f.ctx, "g1")
	if err != nil || first.PR != 0 || first.LandedCommit != "" || f.task("t1").Status != graph.Done {
		t.Fatalf("first Goal=%+v err=%v", first, err)
	}
	second, err := f.db.Goal(f.ctx, "g2")
	if err != nil || second.PR != 7 || second.Issue != 9 || second.LandedCommit == "" {
		t.Fatalf("second Goal=%+v err=%v", second, err)
	}
	if got := f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main"); got != second.LandedCommit {
		t.Fatalf("main=%s, landed=%s", got, second.LandedCommit)
	}
	requireText(t, f.log.String(), "Goal publication failed")
}
