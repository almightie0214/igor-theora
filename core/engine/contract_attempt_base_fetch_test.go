package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAttemptBaseFetch(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"fresh", "inherited", "compare", "fetch failure"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			checkAttemptBaseFetch(t, kind)
		})
	}
}

func checkAttemptBaseFetch(t *testing.T, kind string) {
	var f *fixture
	if kind == "compare" {
		f = newCompareFixture(t, "t1")
	} else {
		f = newFixture(t, oneTask(), nil)
	}
	if kind == "inherited" {
		continueAttemptChoices(t, f)
		f.e.deps.Limits.MaxFixRounds = 1
		f.setGate(gateArgs("fail"))
		f.tick()
		f.waitJobs()
		if err := f.e.collect(f.ctx); err != nil {
			t.Fatal(err)
		}
		if task := f.task("t1"); task.Status != graph.ReadyStatus || task.Attempt != 2 {
			t.Fatal("first attempt not failed", task)
		}
	}
	old := f.remoteHead()
	next := f.commit(map[string]string{"outside.txt": "external push\n"})
	f.git.(*fakeGit).moveRemote("main", next) // Do not refresh the engine's tracking ref.
	want := next
	model := "implementer"
	if kind == "compare" {
		want, model = f.base, "arm-a"
	}
	if kind == "fetch failure" {
		want = old
		f.e.deps.Git = publicationGit{Git: f.git, fetch: func(context.Context, string, string) (gitops.CommandResult, error) {
			return gitops.CommandResult{}, errors.New("offline")
		}}
	}
	entered := make(chan struct{})
	f.provider.set("t1/"+model, func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		rows, err := f.db.Runs(ctx, graph.TaskRef{GoalID: f.goalID, ID: "t1"}, nil)
		runs := runsAt(rows, "implement")
		if err != nil || len(runs) == 0 {
			err := fmt.Errorf("implement run missing: %v", err)
			t.Error(err)
			close(entered)
			return codex.Response{}, err
		}
		run := runs[len(runs)-1]
		if run.BaseCommit != want || !strings.Contains(requestText(req), "base_commit: "+want) {
			t.Error("attempt did not consume the selected base", run, requestText(req))
		}
		if kind == "inherited" {
			data, err := os.ReadFile(filepath.Join(run.Worktree, "t1.txt"))
			if err != nil || string(data) != "implemented\n" {
				t.Error("inherited edit lost", string(data), err)
			}
		}
		if want == next {
			data, err := os.ReadFile(filepath.Join(run.Worktree, "outside.txt"))
			if err != nil || string(data) != "external push\n" {
				t.Error("external push missing from worktree", string(data), err)
			}
		}
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	if kind == "compare" && len(f.calls("Fetch")) != 0 {
		t.Fatal("fixed comparison base fetched upstream")
	}
	if kind == "fetch failure" {
		requireText(t, f.log.String(), "attempt base fetch failed")
	}
}
