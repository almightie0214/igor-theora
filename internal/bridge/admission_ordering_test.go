package bridge

import (
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestStudioAdmissionRequiresCommittedFlowRun(t *testing.T) {
	rt, committed, binding, _ := workAdmissionFixture(t)
	for _, tt := range []struct {
		name   string
		change func(*flow.ExecutionRequest)
	}{
		{"initial", func(q *flow.ExecutionRequest) { q.RunID = "uncommitted-initial" }},
		{"retry", func(q *flow.ExecutionRequest) {
			q.RunID = "uncommitted-retry"
			q.Ordinal++
			q.ReplacedRuns = []string{committed.RunID}
		}},
		{"continuation", func(q *flow.ExecutionRequest) {
			q.RunID = "uncommitted-continuation"
			q.Ordinal++
			q.ContinuationRun = committed.RunID
		}},
		{"recovery", func(q *flow.ExecutionRequest) {
			q.ResumeExisting = true
			q.Epoch++
			q.ClaimToken = "uncommitted-takeover"
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			q := committed
			tt.change(&q)
			if _, err := rt.agents.admit(t.Context(), q, binding); !errors.Is(err, flow.ErrStaleRun) {
				t.Fatal("Studio admission preceded Flow Run commit", err)
			}
			if _, err := rt.agents.store.NodeRunManifest(t.Context(), string(q.Project), q.RunID); err == nil {
				t.Fatal("uncommitted Flow Run created a Studio manifest")
			}
		})
	}
}
