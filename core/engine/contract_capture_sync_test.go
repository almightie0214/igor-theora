package engine

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"strings"
	"testing"
	"testing/synctest"
)

func caseCaptureSyncSkipsMergedGate(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseCaptureSyncSkipsMergedGate)
}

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
		gates := runsAt(f.runs("t1"), "gate")
		if len(gates) != 1 || gates[0].CandidateCommit != value.Synced.Candidate || gates[0].Status != "succeeded" {
			t.Fatal("final tree not gated")
		}
		return passReview(), nil
	})
	f.done()
	if len(g.trees) != 0 {
		t.Fatal("merge tree gate opened")
	}
	run := runsAt(f.runs("t1"), "capture")[0]
	intent := readCaptureSync(syncEvents(t, f, run.ID))
	if intent == nil || intent.From != run.BaseCommit || intent.To != head || intent.Candidate == f.task("t1").MergedCommit {
		t.Fatalf("intent: %+v", intent)
	}
	if parents := strings.Join(f.parents(f.task("t1").MergedCommit), " "); parents != intent.Candidate+" "+head {
		t.Fatal(parents)
	}
}
