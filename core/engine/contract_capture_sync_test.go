package engine

import (
	"context"
	"encoding/json"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/codex"
)

func syncFixture(t *testing.T) (*fixture, *mergedCheck) {
	f := configureSyncFixture(t, newFixture(t, oneTask(), nil))
	return f, f.e.deps.Gate.(*mergedCheck)
}

func caseCaptureSyncSkipsMergedGate(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseCaptureSyncSkipsMergedGate)
}

// The capture candidate is merged with the moved integration head, and gate and review judge the merge result.
func bubblecaseCaptureSyncSkipsMergedGate(t *testing.T) {

	f, g := syncFixture(t)
	var head string
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		head = moveSyncHead(f, "upstream.txt", "new\n")
		return writeSubmit("t1.txt", "candidate\n"), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		captures := runsAt(f.runs("t1"), "capture")
		var value attemptRunResult
		if len(captures) != 1 || json.Unmarshal([]byte(captures[0].Result), &value) != nil || value.Synced == nil || value.Synced.Base != head {
			t.Fatalf("no synced result: %+v", captures)
		}
		requireText(t, req.Items[0].Text, "Diff: "+head+".."+value.Synced.Candidate)
		// The candidate checks and the review run on the synced candidate before its gate.
		if reviews := runsAt(f.runs("t1"), "review"); len(reviews) != 1 || reviews[0].CandidateCommit != value.Synced.Candidate {
			t.Fatal("final tree not reviewed")
		}
		return passReview(), nil
	})
	f.done()
	if len(g.trees) != 0 {
		t.Fatal("merge tree gate opened")
	}
	gates := runsAt(f.runs("t1"), "gate")
	if len(gates) != 1 || gates[0].Status != "succeeded" {
		t.Fatalf("candidate gate did not run after review: %+v", gates)
	}
	run := runsAt(f.runs("t1"), "capture")[0]
	var value attemptRunResult
	if err := json.Unmarshal([]byte(run.Result), &value); err != nil || value.Synced == nil {
		t.Fatalf("synced tree missing: %s %v", run.Result, err)
	}
	merged := f.task("t1").MergedCommit
	if run.BaseCommit != f.base || value.Synced.Base != head || value.Synced.Candidate != merged {
		t.Fatalf("sync %+v from %s merged %s", value.Synced, run.BaseCommit, merged)
	}
	if parents := f.parents(merged); len(parents) != 2 || parents[1] != head || parents[0] == head {
		t.Fatalf("merged parents %v for sync %+v", parents, value.Synced)
	}
}
