package engine

import (
	"context"
	"database/sql"
	"net/url"
	"path/filepath"

	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	_ "modernc.org/sqlite"
)

func (f *fixture) gitOK(args ...string) bool {
	_, err := f.gitResult(context.Background(), args...)
	return err == nil
}

func goalTask(t *testing.T, f *fixture, goal, id string) graph.Task {
	task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: goal, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func goalAttemptRuns(t *testing.T, f *fixture, goal, id string) []store.Run {
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: goal, ID: id}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func remoteMainAhead(f *fixture) (string, string) {
	remote := f.t.TempDir()
	f.gitCmd("init", "--bare", remote)
	f.gitCmd("remote", "add", "origin", remote)
	f.gitCmd("push", "-u", "origin", "main")
	f.write("remote.txt", "remote\n")
	f.gitCmd("add", "remote.txt")
	f.gitCmd("commit", "-qm", "Remote only")
	head := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("push", "origin", "main")
	f.gitCmd("reset", "--hard", f.base)
	return remote, head
}

func danglingCommit(f *fixture) string {
	f.write("side.txt", "side\n")
	f.gitCmd("add", "side.txt")
	f.gitCmd("commit", "-qm", "Side")
	side := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("reset", "--hard", f.base)
	return side
}

func execGoal(t *testing.T, f *fixture, query string, args ...any) {
	abs, err := filepath.Abs(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs), OmitHost: true}
	q := url.Values{"_pragma": {"busy_timeout(5000)"}}
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}
