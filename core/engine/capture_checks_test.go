package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

func checkDurableCapture(t *testing.T, durable store.Run, intent captureSyncNote, clean bool) {
	if clean {
		var value attemptRunResult
		if json.Unmarshal([]byte(durable.Result), &value) != nil || value.Synced == nil || value.Synced.Base != intent.To {
			t.Fatal("clean sync not recorded")
		}
	} else {
		next := conflictContinue(durable)
		if next == nil || next.PreviousCandidate != intent.Candidate || next.PreviousBase != intent.From || next.Base != intent.To || len(next.Files) != 1 {
			t.Fatalf("wrong durable conflict: %+v", durable)
		}
	}
}

func checkSecondConflictRestart(t *testing.T, f *fixture, a *attemptState, head, point string) {
	if a.round != 2 || a.entry != "implement" || a.base != head || !f.git.PendingMerge(f.ctx, a.worktree) {
		t.Fatalf("second restart: %+v", a)
	}
	if point == "before_request" && !strings.Contains(a.feedback, "# Merge conflict") {
		t.Fatal("round message lost")
	}
	if point == "after_request" && a.continuedFrom == 0 {
		t.Fatal("conversation not continued")
	}
}
