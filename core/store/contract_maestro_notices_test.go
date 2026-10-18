package store

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing"
	"time"
)

func TestMaestroNotices(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"MaestroNoticesIncludeAnsweredQuestion", checkMaestroNoticesIncludeAnsweredQuestion},
		{"MaestroNoticeSourceIDs", checkMaestroNoticeSourceIDs},
		{"FinishConsultAtomic", checkFinishConsultAtomic},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkMaestroNoticesIncludeAnsweredQuestion(t *testing.T) {
	s := newStore(t)
	ref, _ := askedTask(t, s)
	ctx := context.Background()
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "maestro", Attempt: 1, Round: 1, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(ctx, ref, "Proceed\nDetails", "maestro"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"answer","text":"Proceed\nDetails"}`, Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	notices, err := s.MaestroNotices(ctx, ref.GoalID)
	if err != nil || len(notices) != 1 {
		t.Fatal(notices, err)
	}
	n := notices[0]
	if n.Action != "answer" || n.Text != "Proceed\nDetails" || n.RunID != id || n.Task.GoalID != ref.GoalID || n.Task.ID != ref.ID {
		t.Fatal(n)
	}
}

func checkMaestroNoticeSourceIDs(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	old := actionRun(t, s, ref, "implement", "")
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "maestro", StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"escalate","reason":"choose"}`, Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, old, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	notices, err := s.MaestroNotices(ctx, "")
	if err != nil || len(notices) != 1 {
		t.Fatalf("notices: %+v %v", notices, err)
	}
	n := notices[0]
	if n.RunID != id || !n.Limit || n.LimitSeq != events[len(events)-1].Seq || n.At != events[len(events)-1].At.Format(time.RFC3339) {
		t.Fatal(n)
	}
}

func checkFinishConsultAtomic(t *testing.T) {
	for _, failure := range []bool{false, true} {
		t.Run(map[bool]string{false: "reply", true: "failure"}[failure], func(t *testing.T) {
			s := newStore(t)
			ref := addTasks(t, s)
			ctx := context.Background()
			origin := actionRun(t, s, ref, "maestro", "")
			id := startConsult(t, s, ref, origin)
			usage := Usage{Input: 31, Output: 7, CachedInput: 13}
			finish := func() error {
				if failure {
					return s.FinishConsultFailure(ctx, id, graph.NoProgress, usage)
				}
				return s.FinishConsultReply(ctx, id, `{"action":"reply","text":"decision"}`, usage, "decision")
			}
			if _, err := s.db.Exec(`CREATE TRIGGER reject_consult BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.operator_message')='object' BEGIN SELECT RAISE(ABORT,'note refused'); END`); err != nil {
				t.Fatal(err)
			}
			if err := finish(); err == nil {
				t.Fatal("note failure ignored")
			}
			run, err := s.LastRun(ctx, ref, "maestro")
			if err != nil || run.Status != "running" || run.Result != "" || run.Usage != (Usage{}) || !run.FinishedAt.IsZero() {
				t.Fatalf("partial finish: %+v %v", run, err)
			}
			if messages, err := s.OperatorMessages(ctx, ref); err != nil || len(messages) != 0 {
				t.Fatalf("partial message: %+v %v", messages, err)
			}
			if _, err := s.db.Exec("DROP TRIGGER reject_consult"); err != nil {
				t.Fatal(err)
			}
			if err := finish(); err != nil {
				t.Fatal(err)
			}
			checkConsultFinished(t, s, ref, id, usage, failure)
			if err := finish(); !errors.Is(err, ErrRunAlreadyFinished) {
				t.Fatalf("second finish=%v", err)
			}
		})
	}
}

func checkConsultFinished(t *testing.T, s *Store, ref graph.TaskRef, id int64, usage Usage, failure bool) {
	run, err := s.LastRun(context.Background(), ref, "maestro")
	status, result, by, text := "succeeded", `{"action":"reply","text":"decision"}`, "designer", "decision"
	var wantFailure graph.Failure
	if failure {
		status, result, by, text = "failed", `{"failure":"no_progress"}`, "engine", "consult failed: no_progress"
		wantFailure = graph.NoProgress
	}
	if err != nil || run.Status != status || run.Result != result || run.Failure != wantFailure || run.Usage != usage || run.FinishedAt.IsZero() {
		t.Fatalf("finished run=%+v err=%v", run, err)
	}
	checkActionNote(t, s, id, "operator_message", map[string]any{"by": by, "text": text}, 2)
}

func startConsult(t *testing.T, s *Store, ref graph.TaskRef, origin int64) int64 {
	ctx := context.Background()
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "maestro", StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordMaestroTrigger(ctx, id, "consult", 0, time.Now(), origin); err != nil {
		t.Fatal(err)
	}
	return id
}
