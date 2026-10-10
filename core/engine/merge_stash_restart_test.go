package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestMergeStashAnswerBeforeCommandSurvivesRestart(t *testing.T) {
	t.Parallel()
	f := newDirtyMerge(t, false, false)
	if f.task("t1").Status != graph.Done || f.gitCmd("stash", "list") != "" || f.gitCmd("rev-parse", "main") != f.base {
		t.Fatalf("dirty checkout stashed or moved project branch: %s", f.gitCmd("stash", "list"))
	}
}

func TestMergeCompletedStashDoesNotRepeatAfterRestart(t *testing.T) {
	t.Parallel()
	f := newDirtyMerge(t, false, false)
	merged := f.task("t1").MergedCommit
	f.write("base.txt", "human changes after merge\n")
	if f.gitCmd("rev-parse", "refs/heads/goal/g1") != merged || f.gitCmd("stash", "list") != "" {
		t.Fatal("completed goal merge stashed the project checkout")
	}
	data, err := os.ReadFile(filepath.Join(f.dir, "base.txt"))
	if err != nil || string(data) != "human changes after merge\n" {
		t.Fatalf("later human edits: %q %v", data, err)
	}
}

func restartMergeStash(t *testing.T, f *fixture) {
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next := f.e.continued[taskKey{"g1", "t1"}]
	if next == nil || next.entry != "merge" {
		t.Fatalf("merge not selected: %+v %s", next, f.log.String())
	}
}

func checkOneRestartStash(t *testing.T, f *fixture) {
	if got := f.gitCmd("stash", "list"); strings.Count(got, "stash@{") != 1 || !strings.Contains(got, "theora g1/t1 a1") {
		t.Fatalf("stash list: %s", got)
	}
	if got := f.gitCmd("show", "stash@{0}^3:t1.txt"); got != "operator changes" {
		t.Fatalf("stashed user file: %s", got)
	}
}
