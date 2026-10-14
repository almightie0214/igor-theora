package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func addSeqGoal(t *testing.T, s *Store, data string) {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func seqGoal(id string, ids ...string) string {
	parts := []string{}
	for _, id := range ids {
		parts = append(parts, fmt.Sprintf(`{"id":%q,"title":%q,"spec":"s","touches":["core/store/"]}`, id, id))
	}
	return fmt.Sprintf(`{"id":%q,"title":"short","spec":"s","tasks":[%s]}`, id, strings.Join(parts, ","))
}

func seqRows(t *testing.T, s *Store, query string) string {
	rows, err := s.db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	parts := []string{}
	for rows.Next() {
		var part string
		if err := rows.Scan(&part); err != nil {
			t.Fatal(err)
		}
		parts = append(parts, part)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(parts, ",")
}

func seqState(t *testing.T, s *Store) string {
	return seqRows(t, s, "SELECT printf('%d:%s',seq,id) FROM goals ORDER BY seq") + "\n" + seqRows(t, s, "SELECT printf('%d:%s/%s',seq,goal_id,id) FROM tasks ORDER BY seq")
}

func TestStoreRunProgressOldDB(t *testing.T) {
	for _, concurrent := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "old.sqlite3")
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(strings.Replace(schema, "  progress TEXT,\n", "", 1)); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		count := 1
		if concurrent {
			count = 2
		}
		start, results := make(chan struct{}), make(chan error, count)
		for range count {
			go func() {
				<-start
				s, err := Open(path)
				if err == nil {
					found, readErr := columnExists(s.db, "runs", "progress")
					if readErr != nil {
						err = readErr
					} else if !found {
						err = fmt.Errorf("progress column absent")
					}
					err = errors.Join(err, s.Close())
				}
				results <- err
			}()
		}
		close(start)
		for range count {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		found, err := columnExists(s.db, "runs", "progress")
		if err != nil || !found {
			t.Fatalf("second open column=%v err=%v", found, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGoalSeqAssignedInOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	assertReservedSeq(t, s)
	addSeqGoal(t, s, seqGoal("g", "c", "a", "b"))
	addSeqGoal(t, s, seqGoal("h", "e", "d"))
	before := seqState(t, s)
	want := "1:theora-briefer,2:theora-babysitter,3:theora-designer,4:theora-retro,5:g,6:h\n1:theora-briefer/briefer,2:theora-babysitter/babysitter,3:theora-designer/designer,4:theora-retro/retro,5:g/c,6:g/a,7:g/b,8:g/goal-review,9:h/e,10:h/d,11:h/goal-review"
	if before != want {
		t.Fatalf("%s; want %s", before, want)
	}
	ref := graph.TaskRef{GoalID: "g", ID: "c"}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
	if err := s.Retry(ctx, ref, "human"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseGoal(ctx, "h", "finished", "human"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateGoal(ctx, []byte(strings.Replace(string(reviewGoalJSON(t, s, "g", "")), "\"title\":\"Goal\"", "\"title\":\"new title\"", 1)), "human"); err != nil {
		t.Fatal(err)
	}
	if after := seqState(t, s); after != before {
		t.Fatal(after)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if after := seqState(t, s); after != before {
		t.Fatal(after)
	}
	addSeqGoal(t, s, seqGoal("i", "t"))
	goal, err := s.GoalBySeq(ctx, 7)
	task, taskErr := s.TaskBySeq(ctx, 12)
	if err != nil || taskErr != nil || goal.ID != "i" || task.GoalID != "i" {
		t.Fatal(goal, task, err, taskErr)
	}
}

func assertReservedSeq(t *testing.T, s *Store) {
	ctx := context.Background()
	goal, err := s.GoalBySeq(ctx, 1)
	task, taskErr := s.TaskBySeq(ctx, 1)
	if err != nil || taskErr != nil || goal.ID != BriefGoal || task.GoalID != BriefGoal || task.ID != BriefTask {
		t.Fatal(goal, task, err, taskErr)
	}
}

func TestGoalUpdateKeepsSummary(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	base := seqGoal("g", "t")
	addSeqGoal(t, s, strings.Replace(base, `"spec":"s"`, `"summary":"explain","spec":"s"`, 1))
	for _, by := range []string{"human", "maestro"} {
		count, err := s.UpdateGoal(ctx, []byte(base), by)
		g, readErr := s.Goal(ctx, "g")
		if err != nil || readErr != nil || count != 0 || g.Summary != "explain" {
			t.Fatalf("%s omitted: %+v %d %v %v", by, g, count, err, readErr)
		}
	}
	clear := strings.Replace(base, `"spec":"s"`, `"summary":"","spec":"s"`, 1)
	count, err := s.UpdateGoal(ctx, []byte(clear), "maestro")
	g, readErr := s.Goal(ctx, "g")
	if err != nil || readErr != nil || count != 1 || g.Summary != "" || g.Seq != 5 {
		t.Fatalf("clear: %+v %d %v %v", g, count, err, readErr)
	}
}

func oldSeqDB(t *testing.T) string {
	path := filepath.Join(t.TempDir(), "old.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old := strings.NewReplacer("  summary TEXT NOT NULL DEFAULT '',\n", "", "  seq INTEGER,\n", "").Replace(schema)
	if _, err := db.Exec(old); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO goals(id,title,spec,created_at) VALUES
		('later','L','s','2020-02'),('early','E','s','2020-01'),('tie-a','A','s','2020-03'),('tie-b','B','s','2020-03');
		INSERT INTO tasks(goal_id,id,title,spec,status,created_at,updated_at) VALUES
		('later','old','o','s','ready','2019','2019'),('early','new','n','s','ready','2021','2021'),
		('early','tie','t','s','ready','2021','2021'),('tie-a','t','t','s','ready','2020','2020'),('tie-b','t','t','s','ready','2020','2020');`); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSeqColumnsAddedToOldDB(t *testing.T) {
	path := oldSeqDB(t)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	before := seqState(t, s)
	want := "1:early,2:later,3:tie-a,4:tie-b,5:theora-briefer,6:theora-babysitter,7:theora-designer,8:theora-retro\n1:early/new,2:early/tie,3:later/old,4:tie-a/t,5:tie-b/t,6:theora-briefer/briefer,7:theora-babysitter/babysitter,8:theora-designer/designer,9:theora-retro/retro"
	if before != want {
		t.Fatalf("%s; want %s", before, want)
	}
	if bad := seqRows(t, s, "SELECT id FROM goals WHERE summary IS NULL OR summary!='' OR seq IS NULL UNION ALL SELECT id FROM tasks WHERE seq IS NULL"); bad != "" {
		t.Fatal(bad)
	}
	if indexes := seqRows(t, s, "SELECT name FROM sqlite_master WHERE name IN ('goals_seq','tasks_seq') ORDER BY name"); indexes != "goals_seq,tasks_seq" {
		t.Fatal(indexes)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if after := seqState(t, s); after != before {
		t.Fatal(after)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		openSeqPair(t, oldSeqDB(t), want)
	}
}

func openSeqPair(t *testing.T, path, want string) {
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			s, err := Open(path)
			if err == nil {
				err = s.Close()
			}
			results <- err
		}()
	}
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := seqState(t, s); got != want {
		t.Fatal(got)
	}
	if _, err := s.GoalBySeq(context.Background(), 99); !errors.Is(err, ErrGoalNotFound) {
		t.Fatal(err)
	}
	if _, err := s.TaskBySeq(context.Background(), 99); !errors.Is(err, ErrTaskNotFound) {
		t.Fatal(err)
	}
}

func TestSeqFillStartsAfterMaximum(t *testing.T) {
	s := newStore(t)
	addSeqGoal(t, s, seqGoal("g", "a", "b"))
	if _, err := s.db.Exec("UPDATE goals SET seq=20 WHERE id='g'; UPDATE tasks SET seq=30 WHERE id='a'; UPDATE tasks SET seq=NULL WHERE id='b'"); err != nil {
		t.Fatal(err)
	}
	longTitle := strings.Repeat("가", 100)
	if _, err := s.db.Exec("INSERT INTO goals(id,title,spec,created_at) VALUES('older',?,'s','2010')", longTitle); err != nil {
		t.Fatal(err)
	}
	if err := fillNullSeq(s.db); err != nil {
		t.Fatal(err)
	}
	goal, err := s.GoalBySeq(context.Background(), 21)
	if err != nil || goal.ID != "older" || goal.Title != longTitle {
		t.Fatal(goal, err)
	}
	task, err := s.TaskBySeq(context.Background(), 31)
	if err != nil || task.ID != "b" {
		t.Fatal(task, err)
	}
	if _, err := s.db.Exec("UPDATE tasks SET seq=30 WHERE id='b'"); err == nil {
		t.Fatal("seq index accepted duplicate")
	}
}
