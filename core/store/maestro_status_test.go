package store

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestMaestroNoticesIncludeDestination(t *testing.T) {
	t.Parallel()
	for _, to := range []string{"", "human", "designer"} {
		t.Run("to="+to, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			ref := addTasks(t, s)
			result := `{"action":"escalate","reason":"Decision"`
			if to != "" {
				result += `,"to":"` + to + `"`
			}
			id := endedMaestro(t, s, ref, "succeeded", "", result+`}`)
			notices, err := s.MaestroNotices(context.Background(), ref.GoalID)
			if err != nil || len(notices) != 1 {
				t.Fatal(notices, err)
			}
			n := notices[0]
			if n.RunID != id || n.Action != "escalate" || n.Text != "Decision" || n.To != to {
				t.Fatalf("destination lost from notice: %+v", n)
			}
		})
	}
}

func TestMaestroNoticesUseLatestRunAndEventOrder(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	old := actionRun(t, s, ref, "implement", "")
	check := func(action, text string, limit bool) {
		notices, err := s.MaestroNotices(ctx, ref.GoalID)
		if err != nil {
			t.Fatal(err)
		}
		if action == "" && !limit {
			if len(notices) != 0 {
				t.Fatalf("unexpected notices: %+v", notices)
			}
			return
		}
		if len(notices) != 1 || notices[0].Task.GoalID != ref.GoalID || notices[0].Task.ID != ref.ID || notices[0].Action != action || notices[0].Text != text || notices[0].Limit != limit {
			t.Fatalf("notices: %+v", notices)
		}
	}
	check("", "", false)
	newRun := func(result string) int64 {
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "maestro", Attempt: 1, Round: 1, StartedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AppendEvent(ctx, id, "tool_call", result, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(ctx, id, "succeeded", "", result, Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		return id
	}
	newRun(`{"action":"reply","text":"First line\nSecond line"}`)
	check("reply", "First line\nSecond line", false)
	// Append on an older run with an older time. Only global seq is relevant.
	if err := s.AppendEvent(ctx, old, "note", `{"maestro":"limit reached"}`, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	check("reply", "First line\nSecond line", true)
	newRun(`{"action":"answer","text":"Use text"}`)
	check("answer", "Use text", false)
	newRun(`{"action":"escalate","reason":"Human decision\nDetails"}`)
	check("escalate", "Human decision\nDetails", false)
	if notices, err := s.MaestroNotices(ctx, "missing"); err != nil || len(notices) != 0 {
		t.Fatalf("goal filter: %+v %v", notices, err)
	}
}

func TestMaestroHandedOverNeedsEscalateAfterBlockOrLimitNote(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	early := endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","reason":"too early"}`)
	blockingID := actionRun(t, s, ref, "implement", graph.NeedsInput)
	blocking := Run{ID: blockingID, GoalID: ref.GoalID, TaskID: ref.ID}
	check := func(run Run, want bool) {
		got, err := s.MaestroHandedOver(ctx, run)
		if err != nil || got != want {
			t.Fatalf("handover run %d = %v, %v; want %v", run.ID, got, err, want)
		}
	}
	check(Run{}, false)
	check(blocking, false)
	if early >= blockingID {
		t.Fatal("early escalate must precede the blocking run")
	}
	endedMaestro(t, s, ref, "succeeded", "", `{"action":"answer","text":"not a handover"}`)
	endedMaestro(t, s, ref, "succeeded", "", `{"action":"retry"}`)
	endedMaestro(t, s, ref, "failed", graph.InternalError, `{"action":"escalate","reason":"not finished"}`)
	check(blocking, false)
	endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","reason":"person"}`)
	check(blocking, true)
	laterID := actionRun(t, s, ref, "implement", graph.GateFailed)
	later := Run{ID: laterID, GoalID: ref.GoalID, TaskID: ref.ID}
	check(later, false)
	if err := s.AppendEvent(ctx, blockingID, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	check(later, false)
	if err := s.AppendEvent(ctx, laterID, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	check(later, true)
}

func TestMaestroHandedOverByDestination(t *testing.T) {
	for _, tc := range []struct {
		name, result string
		want         bool
	}{
		{"old", `{"action":"escalate","reason":"old"}`, true},
		{"human", `{"action":"escalate","to":"human"}`, true},
		{"designer", `{"action":"escalate","to":"designer"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			ref := addTasks(t, s)
			blocking := Run{ID: actionRun(t, s, ref, "implement", graph.NeedsInput), GoalID: ref.GoalID, TaskID: ref.ID}
			endedMaestro(t, s, ref, "succeeded", "", tc.result)
			checkHandedOver(t, s, blocking, tc.want)
		})
	}
	t.Run("two replies then third escalation", func(t *testing.T) {
		s := newStore(t)
		ref := addTasks(t, s)
		ctx := context.Background()
		blocking := Run{ID: actionRun(t, s, ref, "implement", graph.NeedsInput), GoalID: ref.GoalID, TaskID: ref.ID}
		for i := 0; i < 2; i++ {
			origin := endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"designer"}`)
			checkHandedOver(t, s, blocking, false)
			id := startConsult(t, s, ref, origin)
			checkHandedOver(t, s, blocking, false)
			if err := s.FinishConsultReply(ctx, id, `{"action":"reply","text":"decision"}`, Usage{}, "decision"); err != nil {
				t.Fatal(err)
			}
			checkHandedOver(t, s, blocking, false)
		}
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "maestro", StartedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		checkHandedOver(t, s, blocking, false)
		if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"escalate","to":"designer"}`, Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		checkHandedOver(t, s, blocking, true)
	})
	t.Run("consult escalation", func(t *testing.T) {
		s := newStore(t)
		ref := addTasks(t, s)
		ctx := context.Background()
		blocking := Run{ID: actionRun(t, s, ref, "implement", graph.NeedsInput), GoalID: ref.GoalID, TaskID: ref.ID}
		origin := endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"designer"}`)
		id := startConsult(t, s, ref, origin)
		if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"escalate","to":"human"}`, Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		checkHandedOver(t, s, blocking, true)
	})
	t.Run("limit on a later run", func(t *testing.T) {
		s := newStore(t)
		ref := addTasks(t, s)
		blocking := Run{ID: actionRun(t, s, ref, "implement", graph.NeedsInput), GoalID: ref.GoalID, TaskID: ref.ID}
		id := endedMaestro(t, s, ref, "failed", graph.NoProgress, "")
		if err := s.AppendEvent(context.Background(), id, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
			t.Fatal(err)
		}
		checkHandedOver(t, s, blocking, true)
	})
}

func checkHandedOver(t *testing.T, s *Store, blocking Run, want bool) {
	got, err := s.MaestroHandedOver(context.Background(), blocking)
	if err != nil || got != want {
		t.Fatalf("handed over=%v err=%v want=%v", got, err, want)
	}
}

func TestConsultDecisionsOutliveNextMaestro(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	origin := endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"designer"}`)
	id := startConsult(t, s, ref, origin)
	if err := s.FinishConsultReply(ctx, id, `{"action":"reply","text":"Decision\nDetails"}`, Usage{}, "Decision\nDetails"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "maestro", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	decisions, err := s.ConsultDecisions(ctx, ref.GoalID)
	if err != nil || len(decisions) != 1 || decisions[0].Task.GoalID != ref.GoalID || decisions[0].Task.ID != ref.ID || decisions[0].RunID != id || decisions[0].Text != "Decision\nDetails" || decisions[0].At == "" {
		t.Fatalf("decisions=%+v err=%v", decisions, err)
	}
	if decisions, err := s.ConsultDecisions(ctx, "missing"); err != nil || len(decisions) != 0 {
		t.Fatalf("goal filter=%+v %v", decisions, err)
	}
}

func TestHandedOverSpentByResult(t *testing.T) {
	for _, outcome := range []string{"result", "denial"} {
		t.Run(outcome, func(t *testing.T) {
			s := newStore(t)
			ref, blockID := askedTask(t, s)
			blocking := Run{ID: blockID, GoalID: ref.GoalID, TaskID: ref.ID}
			request := addRunRequest(t, s, ref)
			ctx := context.Background()
			checkHandedOver(t, s, blocking, true)
			if open, err := s.RunRequestOpen(ctx, ref); err != nil || !open {
				t.Fatalf("request not open: %v %v", open, err)
			}
			if err := s.ApproveRun(ctx, ref, request.Seq, outcome == "result", "human"); err != nil {
				t.Fatal(err)
			}
			if outcome == "result" {
				checkHandedOver(t, s, blocking, true)
				if open, err := s.RunRequestOpen(ctx, ref); err != nil || !open {
					t.Fatalf("approved request not open: %v %v", open, err)
				}
				if err := s.RecordRunResult(ctx, ref, request.Seq, RunResult{Output: "checked"}); err != nil {
					t.Fatal(err)
				}
			}
			checkHandedOver(t, s, blocking, false)
			if open, err := s.RunRequestOpen(ctx, ref); err != nil || open {
				t.Fatalf("spent request open: %v %v", open, err)
			}
			endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"human","reason":"new decision"}`)
			checkHandedOver(t, s, blocking, true)
		})
	}
	for _, kind := range []string{"no request", "consult escalation", "consult limit", "limit note"} {
		t.Run(kind, func(t *testing.T) {
			s := newStore(t)
			ref, blockID := askedTask(t, s)
			blocking := Run{ID: blockID, GoalID: ref.GoalID, TaskID: ref.ID}
			request := addRunRequest(t, s, ref)
			ctx := context.Background()
			if err := s.ApproveRun(ctx, ref, request.Seq, false, "human"); err != nil {
				t.Fatal(err)
			}
			checkHandedOver(t, s, blocking, false)
			switch kind {
			case "no request":
				endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","reason":"human"}`)
			case "consult escalation":
				origin := endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"designer"}`)
				id := startConsult(t, s, ref, origin)
				if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"escalate","to":"human"}`, Usage{}, time.Now()); err != nil {
					t.Fatal(err)
				}
			case "consult limit":
				for i := 0; i < 2; i++ {
					origin := endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"designer"}`)
					id := startConsult(t, s, ref, origin)
					if err := s.FinishConsultReply(ctx, id, `{"action":"reply","text":"decision"}`, Usage{}, "decision"); err != nil {
						t.Fatal(err)
					}
				}
				checkHandedOver(t, s, blocking, false)
				endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"designer"}`)
			case "limit note":
				if err := s.AppendEvent(ctx, blockID, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			checkHandedOver(t, s, blocking, true)
		})
	}
}

func endedMaestro(t *testing.T, s *Store, ref graph.TaskRef, status string, failure graph.Failure, result string) int64 {
	ctx := context.Background()
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "maestro", Attempt: 1, Round: 1, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, status, failure, result, Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}
