package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestNoWatchRunDuringImplement(t *testing.T) {
	t.Parallel()
	for _, outside := range []bool{false, true} {
		t.Run(map[bool]string{false: "allowed", true: "outside"}[outside], func(t *testing.T) {
			t.Parallel()
			tasks := oneTask()
			tasks[0].Allowed = []string{"t1.txt"}
			f := newGitFixture(t, tasks, nil)
			// An offline test package keeps the actual run tool on the write/test/submit path.
			f.base = f.commit(map[string]string{"go.mod": "module fixture\n\ngo 1.25\n", "task_test.go": "package fixture\nimport \"testing\"\nfunc TestTask(t *testing.T) {}\n"})
			f.gitCmd("push", "fixture", "main")
			f.e.deps.RunAllow = [][]string{{"go", "test"}}
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					path := "t1.txt"
					if outside {
						path = "outside.txt"
					}
					return response(toolCall("write_file", map[string]any{"path": path, "content": strings.Repeat("implementation\n", 250)})), nil
				}
				items := req.Items
				directions := 0
				for _, item := range items {
					if strings.HasPrefix(item.Text, "# Direction check") {
						directions++
					}
				}
				want := 0
				if outside {
					want = 1
				}
				if directions != want {
					t.Errorf("request %d directions=%d want=%d", n, directions, want)
				}
				if n == 1 {
					if outside && !strings.Contains(items[len(items)-1].Text, "outside.txt은 이 Task의 변경 허용 경로 밖이다") {
						t.Error(items[len(items)-1])
					}
					return response(toolCall("run", map[string]any{"argv": []string{"go", "test", "-run", "^TestTask$", "-count=1"}})), nil
				}
				if n != 2 || !strings.Contains(items[len(items)-1].Output, "[exit 0]") {
					t.Errorf("test result: %+v", items[len(items)-1])
				}
				return response(toolCall("submit", map[string]any{"summary": "Implement task", "tests_run": []string{"go test -run ^TestTask$ -count=1"},
					"adjacent": []agent.Adjacent{{File: "outside.txt", Rule: "1", Reason: "Synthetic outside-path write exercises the direction notice; scope validity is not under test here"}}})), nil
			})
			f.done()
			if f.provider.count("t1/implementer") != 3 {
				t.Fatal("submit opened another request")
			}
			rows, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "theora-babysitter", ID: "babysitter"}, nil)
			if err != nil || len(rows) != 0 {
				t.Fatal(rows, err)
			}
			for _, run := range f.runs("t1") {
				if run.Stage == "watch" {
					t.Fatal(run)
				}
			}
			runs := runsAt(f.runs("t1"), "implement")
			if len(runs) != 1 || runs[0].Status != "succeeded" {
				t.Fatal(runs)
			}
			events, err := f.db.Events(f.ctx, runs[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			notes := 0
			for _, event := range events {
				if event.Kind != "note" {
					continue
				}
				var note struct{ Watch struct{ Rule string } }
				if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
					t.Fatal(err)
				}
				if note.Watch.Rule == "allowed" {
					notes++
				}
			}
			want := 0
			if outside {
				want = 1
			}
			if notes != want {
				t.Fatal("rule notes", notes, want)
			}
		})
	}
}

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
