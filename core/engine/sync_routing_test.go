package engine

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
)

func TestSyncAfterRequestlessReviewEntry(t *testing.T) {
	t.Parallel()
	f, g := fakeSyncFixture(t)
	first := seedSyncReviewFix(t, f)
	if err := f.e.interruptOpenRuns(f.ctx, f.task("t1")); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, first, "implement"); err != nil {
		t.Fatal(err)
	}
	head := moveSyncHead(f, "upstream.txt", "new\n")
	a := restartSync(t, f)
	if a.entry != "review" {
		t.Fatalf("expected trigger retry: %s", a.entry)
	}
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 1 {
			return rejectReview(1), nil
		}
		requireText(t, req.Items[0].Text, "base_commit: "+head)
		gates := runsAt(f.runs("t1"), "gate")
		if len(gates) != 2 || gates[1].BaseCommit != head {
			t.Fatal("sync after rerouted review skipped gate")
		}
		return passReview(1), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[len(req.Items)-1].Text, "diff의 기준은 이제", head)
		return unchangedSubmit(agent.Disposition{Finding: 1, Action: "rejected", Reason: "already correct"}), nil
	})
	out := f.e.runAttempt(f.ctx, a, false)
	if out.err != nil || out.event.Commit == "" || len(g.trees) != 0 {
		t.Fatalf("completion: %+v", out)
	}
}
