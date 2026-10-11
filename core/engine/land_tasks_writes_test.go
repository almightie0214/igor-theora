package engine

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func stopLandWrite(t *testing.T, f *fixture, id int64, which string) *sql.DB {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	statement := fmt.Sprintf("CREATE TRIGGER stop_land_write BEFORE UPDATE OF result ON runs WHEN OLD.id=%d BEGIN SELECT RAISE(FAIL,'controlled result failure'); END", id)
	if which == "task" {
		statement = "CREATE TRIGGER stop_land_write BEFORE INSERT ON tasks WHEN NEW.id='fix-1' BEGIN SELECT RAISE(FAIL,'controlled Task failure'); END"
	}
	if _, err := db.ExecContext(f.ctx, statement); err != nil {
		t.Fatal(err)
	}
	return db
}

func checkFailedLandWrite(t *testing.T, f *fixture, which string) {
	tasks, err := f.db.Tasks(f.ctx, "g1")
	if err != nil || len(tasks) != 1 {
		t.Fatalf("Task published before durable result: %+v %v", tasks, err)
	}
	rows := releaseRuns(f)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	if which == "result" && (rows[0].Status != "running" || rows[0].Result != "") {
		t.Fatalf("result write did not fail: %+v", rows[0])
	}
	if which == "task" && (rows[0].Status == "running" || rows[0].Result == "") {
		t.Fatalf("result not written before Task: %+v", rows[0])
	}
}

func TestLandFinishWriteFailuresKeepTaskSource(t *testing.T) {
	t.Parallel()
	for _, which := range []string{"result", "task"} {
		t.Run(which, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, oneTask(), nil)
			prepareRelease(f)
			// This fixture tests landing admission, not pending publication.
			rn := f.e.releaser()
			rn.Hosting = &testHosting{f: f}
			rn.Publish(f.ctx)
			r := landRunForTask(t, f, "review")
			db := stopLandWrite(t, f, r.RunID, which)
			if err := (releaseHost{f.e}).Finish(f.ctx, r, nil); err == nil {
				t.Fatal("controlled failure was ignored")
			}
			checkFailedLandWrite(t, f, which)
			if _, err := db.ExecContext(f.ctx, "DROP TRIGGER stop_land_write"); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if which == "task" {
				rn := f.e.releaser()
				rn.Hosting = &testHosting{f: f}
				if _, ready, err := rn.Next(f.ctx, false); err != nil || ready {
					t.Fatalf("unfinished addition did not prevent landing: %v %v", ready, err)
				}
			}
			reopenLand(t, f)
			task := f.task("fix-1")
			checkLandOrigin(t, f, r, &task)
			scriptAfterLandReset(t, f, r, "review")
			f.done()
			if task := f.task("fix-1"); task.Status != graph.Done {
				t.Fatalf("fix did not run after failed write: %+v", task)
			}
			if f.provider.count("fix-1/implementer") != 2 {
				t.Fatal("missing findings validation after failed write")
			}
		})
	}
}
