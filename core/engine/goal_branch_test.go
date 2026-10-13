package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	_ "modernc.org/sqlite"
)

func TestMainRemoteRemembered(t *testing.T) {
	t.Parallel()
	t.Run("success and moving head", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, nil, nil)
		next := f.commit(map[string]string{"next.txt": "next\n"})
		for i, want := range []string{f.base, next, next} {
			if i == 1 {
				f.moveMain(next)
			}
			head, err := f.e.goalHead(f.ctx, "g1")
			if err != nil || head != want {
				t.Fatalf("goalHead call %d = %q, %v; want %q", i+1, head, err, want)
			}
		}
		if calls := f.calls("Upstream"); len(calls) != 1 {
			t.Fatalf("Upstream calls = %v; want one", calls)
		}
		calls := f.calls("RemoteHead")
		if len(calls) != 3 {
			t.Fatalf("RemoteHead calls = %v; want three", calls)
		}
		for _, call := range calls {
			if call != "RemoteHead [fixture main]" {
				t.Fatalf("unexpected remote lookup: %s", call)
			}
		}
	})
	t.Run("upstream error is not remembered", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, nil, nil)
		wantErr := errors.New("upstream lookup failed")
		f.failNext("Upstream", wantErr)
		if head, err := f.e.goalHead(f.ctx, "g1"); head != "" || !errors.Is(err, wantErr) {
			t.Fatalf("first goalHead = %q, %v; want upstream error", head, err)
		}
		if calls := f.calls("RemoteHead"); len(calls) != 0 {
			t.Fatalf("RemoteHead called after upstream error: %v", calls)
		}
		for i := 0; i < 2; i++ {
			if head, err := f.e.goalHead(f.ctx, "g1"); err != nil || head != f.base {
				t.Fatalf("goalHead after error = %q, %v; want %q", head, err, f.base)
			}
		}
		if calls := f.calls("Upstream"); len(calls) != 2 {
			t.Fatalf("Upstream calls = %v; want failed lookup and one successful lookup", calls)
		}
	})
	t.Run("absent upstream is not remembered", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, nil, nil)
		g := f.git.(*fakeGit)
		g.state.mu.Lock()
		delete(g.state.tracking, "main")
		g.state.mu.Unlock()
		if head, err := f.e.goalHead(f.ctx, "g1"); head != "" || err == nil || err.Error() != "main requires an upstream for main" {
			t.Fatalf("goalHead without upstream = %q, %v", head, err)
		}
		if calls := f.calls("RemoteHead"); len(calls) != 0 {
			t.Fatalf("RemoteHead called without upstream: %v", calls)
		}
		f.moveMain(f.base)
		if head, err := f.e.goalHead(f.ctx, "g1"); err != nil || head != f.base {
			t.Fatalf("goalHead after upstream added = %q, %v; want %q", head, err, f.base)
		}
		if calls := f.calls("Upstream"); len(calls) != 2 {
			t.Fatalf("Upstream calls = %v; want absent lookup and successful lookup", calls)
		}
	})
}

func TestMainRemoteConcurrent(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil, nil)
	start := make(chan struct{})
	results := make(chan error, 8)
	for i := 0; i < cap(results); i++ {
		go func() {
			<-start
			head, err := f.e.goalHead(f.ctx, "g1")
			if err == nil && head != f.base {
				err = fmt.Errorf("head = %q; want %q", head, f.base)
			}
			results <- err
		}()
	}
	close(start)
	for i := 0; i < cap(results); i++ {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if calls := f.calls("Upstream"); len(calls) != 1 {
		t.Fatalf("concurrent Upstream calls = %v; want one", calls)
	}
	if calls := f.calls("RemoteHead"); len(calls) != cap(results) {
		t.Fatalf("concurrent RemoteHead calls = %v; want %d", calls, cap(results))
	}
}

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
