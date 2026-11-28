package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestGoalCardDefectOf(t *testing.T) {
	for _, row := range []struct {
		name, target, status, reason string
		valid                        bool
	}{
		{"done", "source/a", "done", "", true},
		{"empty", "", "done", "", true},
		{"reserved", DesignGoal + "/" + DesignTask, "done", "", false},
		{"unknown goal", "absent/a", "done", "", false},
		{"unknown task", "source/absent", "done", "", false},
		{"pending", "source/a", "pending", "", false},
		{"blocked", "source/a", "blocked", "failed", false},
		{"closed", "source/a", "blocked", "closed: stopped", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			noticePastBrief(t, s)
			addGoalText(t, s, seqGoal("source", "a"))
			addGoalText(t, s, seqGoal("fix", "a"))
			if _, err := s.db.Exec("UPDATE tasks SET status=?,blocked_reason=? WHERE goal_id IN ('source',?)", row.status, row.reason, DesignGoal); err != nil {
				t.Fatal(err)
			}
			before := goalUpdateSnapshot(t, s)
			if row.name == "reserved" {
				goal, tasks, edges, err := graph.ParseGoalSpec(defectCard("new-fix", ""))
				if err != nil {
					t.Fatal(err)
				}
				goal.DefectOf = row.target
				err = s.AddGoal(context.Background(), goal, tasks, edges)
				checkDefectResult(t, s, "new-fix", row.target, "$.defect_of", before, err, false)
				return
			}
			goal, tasks, edges, err := graph.ParseGoalSpec(defectCard("new-fix", row.target))
			if err != nil {
				t.Fatal(err)
			}
			err = s.AddGoal(context.Background(), goal, tasks, edges)
			checkDefectResult(t, s, "new-fix", row.target, "$.defect_of", before, err, row.valid)
			before = goalUpdateSnapshot(t, s)
			_, err = s.UpdateGoal(context.Background(), []byte(fmt.Sprintf(`{"id":"fix","goal":{"defect_of":%q,"title":"changed"}}`, row.target)), "human")
			checkDefectResult(t, s, "fix", row.target, "$.goal.defect_of", before, err, row.valid)
		})
	}
	t.Run("patch fields and notes", checkDefectPatch)
	t.Run("durable reads", checkDefectOpen)
	t.Run("write failure", checkDefectWriteFailure)
	t.Run("caller transaction", checkDefectWriterTx)
}

func defectCard(id, target string) []byte {
	return []byte(strings.Replace(seqGoal(id, "a"), `"tasks":`, fmt.Sprintf(`"defect_of":%q,"tasks":`, target), 1))
}

func checkDefectResult(t *testing.T, s *Store, id, target, path, before string, err error, valid bool) {
	if valid {
		if err != nil {
			t.Fatal(err)
		}
		goal, _, _, err := s.GoalCard(context.Background(), id)
		if err != nil || goal.DefectOf != target {
			t.Fatalf("card defect_of = %q, %v; want %q", goal.DefectOf, err, target)
		}
		return
	}
	var spec *graph.SpecError
	if !errors.As(err, &spec) || spec.Rule != "defect_of_unknown" || spec.Path != path {
		t.Fatalf("error = %v; want defect_of_unknown at %s", err, path)
	}
	if after := goalUpdateSnapshot(t, s); after != before {
		t.Fatal("rejected defect_of changed the database")
	}
}

func checkDefectPatch(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	addGoalText(t, s, seqGoal("source", "a", "b"))
	if _, err := s.db.Exec("UPDATE tasks SET status='done' WHERE goal_id='source'"); err != nil {
		t.Fatal(err)
	}
	addGoalText(t, s, string(defectCard("fix", "source/a")))
	run := actionRun(t, s, graph.TaskRef{GoalID: "fix", ID: "a"}, "implement", "")
	for _, row := range []struct {
		patch, want, before string
		count               int
	}{
		{`{"id":"fix","goal":{"defect_of":"source/b"}}`, "source/b", "source/a", 1},
		{`{"id":"fix","goal":{"summary":"keep pointer"}}`, "source/b", "", 1},
		{`{"id":"fix","goal":{"defect_of":"source/b"}}`, "source/b", "", 0},
		{`{"id":"fix","goal":{"defect_of":""}}`, "", "source/b", 1},
		{`{"id":"fix","goal":{"defect_of":"source/a"}}`, "source/a", "", 1},
	} {
		count, err := s.UpdateGoal(ctx, []byte(row.patch), "human")
		if err != nil || count != row.count {
			t.Fatalf("%s: count=%d, %v", row.patch, count, err)
		}
		goal, _, _, err := s.GoalCard(ctx, "fix")
		if err != nil || goal.DefectOf != row.want {
			t.Fatalf("%s: defect_of=%q %v", row.patch, goal.DefectOf, err)
		}
		if !strings.Contains(row.patch, "defect_of") || count == 0 {
			continue
		}
		events, err := s.Events(ctx, run)
		if err != nil {
			t.Fatal(err)
		}
		payload := events[len(events)-1].Payload
		for key, want := range map[string]string{"changed": row.want, "before": row.before} {
			var value string
			if err := s.db.QueryRow("SELECT json_extract(?,?)", payload, "$.operator_action."+key+".goal.defect_of").Scan(&value); err != nil || value != want {
				t.Fatalf("%s defect_of=%q %v, want %q; %s", key, value, err, want, payload)
			}
		}
	}
}

func checkDefectOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	addGoalText(t, s, seqGoal("source", "a"))
	if _, err := s.db.Exec("UPDATE tasks SET status='done' WHERE goal_id='source'"); err != nil {
		t.Fatal(err)
	}
	addGoalText(t, s, string(defectCard("fix", "source/a")))
	if _, err := s.db.Exec("UPDATE goals SET design='defect design' WHERE id='fix'"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	reader, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	for _, store := range []*Store{s, reader} {
		checkDefectReads(t, store)
	}
}

func checkDefectReads(t *testing.T, s *Store) {
	ctx := context.Background()
	goal, err := s.Goal(ctx, "fix")
	if err != nil || goal.DefectOf != "source/a" {
		t.Fatalf("durable Goal=%+v %v", goal, err)
	}
	bySeq, err := s.GoalBySeq(ctx, goal.Seq)
	if err != nil || bySeq.DefectOf != "source/a" {
		t.Fatalf("durable numbered Goal=%+v %v", bySeq, err)
	}
	card, _, _, err := s.GoalCard(ctx, "fix")
	if err != nil || card.DefectOf != "source/a" {
		t.Fatalf("durable card=%+v %v", card, err)
	}
	goals, err := s.Goals(ctx)
	if err != nil || len(goals) != 2 || goals[0].DefectOf != "source/a" {
		t.Fatalf("durable Goals=%+v %v", goals, err)
	}
	checkDefectList(t, s)
}

func checkDefectList(t *testing.T, s *Store) {
	goals, err := s.DefectGoals(t.Context())
	if err != nil || len(goals) != 1 || goals[0].ID != "fix" || goals[0].DefectOf != "source/a" || goals[0].Spec != "" || goals[0].Design != "" {
		t.Fatalf("durable Goals=%+v %v", goals, err)
	}
}

func checkDefectWriteFailure(t *testing.T) {
	s := newStore(t)
	addGoalText(t, s, seqGoal("source", "a"))
	addGoalText(t, s, seqGoal("fix", "a"))
	if _, err := s.db.Exec("UPDATE tasks SET status='done' WHERE goal_id='source'"); err != nil {
		t.Fatal(err)
	}
	actionRun(t, s, graph.TaskRef{GoalID: "fix", ID: "a"}, "implement", "")
	if _, err := s.db.Exec(`CREATE TRIGGER reject_note BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT,'note rejected'); END`); err != nil {
		t.Fatal(err)
	}
	before := goalUpdateSnapshot(t, s)
	_, err := s.UpdateGoal(context.Background(), []byte(`{"id":"fix","goal":{"defect_of":"source/a"}}`), "human")
	if err == nil || !strings.Contains(err.Error(), "note rejected") {
		t.Fatalf("write failure=%v", err)
	}
	if after := goalUpdateSnapshot(t, s); after != before {
		t.Fatal("failed note left a partial defect_of update")
	}
}

func checkDefectWriterTx(t *testing.T) {
	s := newStore(t)
	addGoalText(t, s, seqGoal("source", "a"))
	addGoalText(t, s, seqGoal("fix", "a"))
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE tasks SET status='done' WHERE goal_id='source'"); err != nil {
		t.Fatal(err)
	}
	goal, tasks, edges, err := graph.ParseGoalSpec(defectCard("new-fix", "source/a"))
	if err != nil {
		t.Fatal(err)
	}
	if err := AddGoalTx(ctx, tx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateGoalTx(ctx, tx, []byte(`{"id":"fix","goal":{"defect_of":"source/a"}}`), "human"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"fix", "new-fix"} {
		goal, err := s.Goal(ctx, id)
		if err != nil || goal.DefectOf != "source/a" {
			t.Fatalf("transaction Goal=%+v %v", goal, err)
		}
	}
}
