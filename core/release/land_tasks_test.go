package release

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestLandHistoryCarriesFindingsAcrossSyncAndInterruption(t *testing.T) {
	t.Parallel()
	s, err := store.Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	tasks := []graph.Task{{GoalID: "g", ID: "t", Title: "t", Spec: "t", Status: graph.ReadyStatus}, {GoalID: "g", ID: "fix-1", Title: "fix", Spec: "fix", Status: graph.ReadyStatus}, {GoalID: "g", ID: "sync-1", Title: "sync", Spec: "sync", Status: graph.ReadyStatus}}
	if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "g", Spec: "g"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(tasks[1], graph.Event{Kind: graph.AttemptStarted})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, graph.TaskRef{GoalID: "g", ID: "fix-1"}, tr, testClock{}.Now()); err != nil {
		t.Fatal(err)
	}
	save := func(task, stage, status, result string, failure graph.Failure) int64 {
		id, err := s.StartRun(ctx, store.Run{GoalID: "g", TaskID: task, Attempt: 1, Round: 1, Stage: stage, StartedAt: testClock{}.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(ctx, id, status, failure, result, store.Usage{}, testClock{}.Now()); err != nil {
			t.Fatal(err)
		}
		return id
	}
	save("t", "land", "succeeded", `{"needs":"fix","added_task":"fix-1","findings":[{"severity":"blocking","file":"a.go","summary":"original finding","reason":"missing behavior"}]}`, "")
	save("fix-1", "implement", "succeeded", `{"summary":"original fix","dispositions":[{"finding":1,"action":"fixed","reason":"verified original behavior"}]}`, "")
	save("fix-1", "land", "succeeded", `{"needs":"sync","added_task":"sync-1"}`, "")
	last := save("sync-1", "land", "interrupted", "", graph.Interrupted)
	rn := Runner{Store: s}
	in := Input{Goals: []Goal{{Goal: graph.Goal{ID: "g"}}}}
	if err := rn.prior(ctx, last+1, &in); err != nil {
		t.Fatal(err)
	}
	if len(in.PriorFindings) != 1 || in.PriorFindings[0].Summary != "original finding" || len(in.ImplementerClaims) != 1 || !strings.Contains(in.ImplementerClaims[0], "verified original behavior") {
		t.Fatalf("prior lost through sync %+v", in)
	}
}

type priorReviewHost struct {
	Host
	count  int
	packet string
}

func (h *priorReviewHost) Review(_ context.Context, r *Run, packet string) (agent.Review, store.Usage, error) {
	h.count, h.packet = r.PriorFindings, packet
	return agent.Review{Verdict: "pass", Prior: []agent.PriorFinding{}}, store.Usage{}, nil
}

func TestLandReviewPriorStopsAtEmptyPass(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"failed", "interrupted"} {
		t.Run(status, func(t *testing.T) {
			rn, row := newLandGateStore(t)
			first := row.ID
			row.ID = 0
			rn.Clock = testClock{}
			host := &priorReviewHost{}
			rn.Host = host
			ctx := context.Background()
			rejection := `{"verdict":"changes_requested","findings":[{"severity":"blocking","file":"a.go","summary":"old finding","reason":"missing behavior"}]}`
			if err := rn.Store.FinishRun(ctx, first, "succeeded", "", rejection, store.Usage{}, rn.Clock.Now()); err != nil {
				t.Fatal(err)
			}
			save := func(result string, failure graph.Failure) {
				if status == "interrupted" {
					failure = graph.Interrupted
				}
				id, err := rn.Store.StartRun(ctx, row)
				if err != nil {
					t.Fatal(err)
				}
				if err := rn.Store.FinishRun(ctx, id, status, failure, result, store.Usage{}, rn.Clock.Now()); err != nil {
					t.Fatal(err)
				}
			}
			check := func(want int, summary string) {
				id, err := rn.Store.StartRun(ctx, row)
				if err != nil {
					t.Fatal(err)
				}
				r := &Run{RunID: id}
				in := Input{Goals: []Goal{{Goal: graph.Goal{ID: "g"}}}}
				if _, err := rn.review(ctx, r, &in); err != nil {
					t.Fatal(err)
				}
				if host.count != want || len(in.PriorFindings) != want || strings.Contains(host.packet, "# Prior findings") != (want > 0) || !strings.Contains(host.packet, summary) {
					t.Fatalf("prior count=%d want=%d input=%+v packet=%s", host.count, want, in, host.packet)
				}
				if want == 0 && (strings.Contains(host.packet, "old finding") || strings.Contains(host.packet, "# Implementer claims") || len(in.ImplementerClaims) != 0) {
					t.Fatal("empty pass resurrected old review context", host.packet)
				}
				if err := rn.Store.FinishRun(ctx, id, "interrupted", graph.Interrupted, "", store.Usage{}, rn.Clock.Now()); err != nil {
					t.Fatal(err)
				}
			}
			save(`{"needs":"sync","added_task":"sync-1"}`, graph.Interrupted)
			check(1, "old finding")
			// A skipped Goal review authorizes a retry, not a new prior review.
			save(`{"gate":"pass","verdict":"pass","findings":[],"review_skipped":true}`, graph.Failure("release_failed"))
			check(1, "old finding")
			// A same-run retry keeps its actual review even if the final pass is synthetic.
			save(`{"verdict":"pass","findings":[],"review_skipped":true,"last_review":{"verdict":"pass","findings":[{"severity":"minor","file":"a.go","summary":"snapshot finding","reason":"actual review"}]}}`, graph.Failure("release_failed"))
			check(1, "snapshot finding")
			// An actual empty snapshot must end the search, not resurrect older findings.
			save(`{"verdict":"pass","findings":[],"review_skipped":true,"last_review":{"verdict":"pass","findings":[]}}`, graph.Failure("release_failed"))
			check(0, "")
			// The review completed, but push failed or the process stopped afterward.
			save(`{"gate":"pass","verdict":"pass","findings":[],"prior":[{"finding":1,"resolved":true,"reason":"fixed"}]}`, graph.Failure("release_failed"))
			for _, result := range []string{`{"needs":"sync"}`, `{"gate":"fail","needs":"fix"}`, ""} {
				save(result, graph.Interrupted)
			}
			check(0, "")
			// A subsequent rejection, not the older rejection, becomes the next prior.
			save(strings.ReplaceAll(rejection, "old finding", "new finding"), graph.Interrupted)
			check(1, "new finding")
		})
	}
}
