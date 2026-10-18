package engine

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func watchDB(t *testing.T, f *fixture) *sql.DB {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func seedWatchRows(t *testing.T, db *sql.DB, f *fixture) {
	at := f.clock.Now().Format("2006-01-02T15:04:05Z07:00")
	if _, err := db.Exec(`INSERT INTO goals(id,title,spec,created_at,seq) VALUES('theora-babysitter','Direction checks','Reserved for watch runs',?,(SELECT max(seq)+1 FROM goals))`, at); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,created_at,updated_at,seq) VALUES('theora-babysitter','babysitter','Direction checks','Reserved for watch runs','blocked','closed: reserved for watch runs',?,?,(SELECT max(seq)+1 FROM tasks))`, at, at); err != nil {
		t.Fatal(err)
	}
}

func checkWatchReset(t *testing.T, db *sql.DB, f *fixture, id int64) {
	rows, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "theora-babysitter", ID: "babysitter"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := 3
	if id != 0 {
		want = 4
		if len(rows) != 1 || rows[0].ID != id || rows[0].Status != "interrupted" || rows[0].Failure != graph.Interrupted || rows[0].FinishedAt.IsZero() {
			t.Fatal(rows)
		}
	} else if len(rows) != 0 {
		t.Fatal(rows)
	}
	for _, query := range []string{`SELECT count(*) FROM goals WHERE id LIKE 'theora-%'`, `SELECT count(*) FROM tasks WHERE goal_id LIKE 'theora-%'`} {
		var count int
		if err := db.QueryRow(query).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != want {
			t.Fatal("reserved rows", count, want)
		}
	}
}

func TestResetClosesOpenWatchRun(t *testing.T) {
	t.Parallel()
	for _, old := range []bool{false, true} {
		t.Run(map[bool]string{false: "fresh", true: "old"}[old], func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			db := watchDB(t, f)
			if old {
				seedWatchRows(t, db, f)
			}
			_, a := seedRestartAttempt(t, f)
			appendRestartEvent(t, f, a.runID, agent.ModelResponse, response(codex.Item{Kind: "message", Role: "assistant", Text: "Inspecting task"}), f.clock.Now())
			var id int64
			if old {
				var err error
				id, err = f.db.StartRun(f.ctx, store.Run{GoalID: "theora-babysitter", TaskID: "babysitter", Stage: "watch", Round: 1, Worktree: a.worktree, BaseCommit: a.base, StartedAt: f.clock.Now()})
				if err != nil {
					t.Fatal(err)
				}
			}
			f.e = New(f.deps)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			checkWatchReset(t, db, f, id)
			next := f.e.continued[taskKey{"g1", "t1"}]
			if next == nil || next.continuedFrom != a.runID || next.worktree != a.worktree || next.task.Attempt != 1 || next.conversation == nil {
				t.Fatal("implement continuation changed", next)
			}
			f.done()
		})
	}
}
