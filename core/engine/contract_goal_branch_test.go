package engine

import (
	"database/sql"
	"github.com/almightie0214/igor-theora/core/graph"
	"net/url"
	"path/filepath"
	"testing"
)

func goalTask(t *testing.T, f *fixture, goal, id string) graph.Task {
	task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: goal, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func execGoal(t *testing.T, f *fixture, query string, args ...any) error {
	abs, err := filepath.Abs(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Error(err)
		return err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs), OmitHost: true}
	q := url.Values{"_pragma": {"busy_timeout(5000)"}}
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		t.Error(err)
		return err
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		t.Error(err)
		return err
	}
	return nil
}
