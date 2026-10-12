package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

// StartRun is durable, but no capture function (and hence no sync note) has
// run yet. Repeated interruptions at this point must retain the older intent.
func interruptCaptureBeforeNote(t *testing.T, f *fixture, a *attemptState, intent captureSyncNote) *attemptState {
	for i := 0; i < 2; i++ {
		if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
			t.Fatal(err)
		}
		if events := syncEvents(t, f, a.runID); len(events) != 0 {
			t.Fatal("capture already wrote events")
		}
		a = restartSync(t, f)
		if a.captureSync == nil || *a.captureSync != intent {
			t.Fatal("replacement interruption before note lost intent")
		}
	}
	return a
}

func TestCaptureSyncDoesNotCrossRunBoundary(t *testing.T) {
	t.Parallel()
	for _, boundary := range []string{"completed_capture", "stage", "round"} {
		t.Run(boundary, func(t *testing.T) {
			t.Parallel()
			f, _ := fakeSyncFixture(t)
			a, _ := seedCaptureSync(t, f, "before_merge")
			if boundary == "completed_capture" {
				if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
					t.Fatal(err)
				}
			} else if err := f.e.interruptOpenRuns(f.ctx, f.task("t1")); err != nil {
				t.Fatal(err)
			}
			if boundary == "stage" {
				if err := f.e.openStage(f.ctx, a, "gate"); err != nil {
					t.Fatal(err)
				}
				if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
					t.Fatal(err)
				}
			}
			if boundary == "round" {
				a.round++
			}
			if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
				t.Fatal(err)
			}
			if err := f.e.interruptOpenRuns(f.ctx, f.task("t1")); err != nil {
				t.Fatal(err)
			}
			runs := f.runs("t1")
			selected, err := f.e.captureSyncEntry(f.ctx, a, runs[len(runs)-1])
			if err != nil || selected {
				t.Fatalf("old capture intent crossed %s: selected=%v err=%v", boundary, selected, err)
			}
		})
	}
}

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
