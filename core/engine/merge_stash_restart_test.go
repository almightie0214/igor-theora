package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMergeStashAnswerBeforeCommandSurvivesRestart(t *testing.T) {
	t.Parallel()
	f := newDirtyMerge(t, false, false)
	f.waitJobs()
	// Model a second task holding integration while the answered merge row opens.
	f.e.mergeMu.Lock()
	held := true
	defer func() {
		if held {
			f.e.mergeMu.Unlock()
		}
	}()
	answerMerge(t, f, " StAsH ")
	f.until(func() bool { return len(runsAt(f.runs("t1"), "merge")) == 2 })
	f.cancel()
	f.e.mergeMu.Unlock()
	held = false
	f.waitJobs()
	if got := f.gitCmd("stash", "list"); got != "" {
		t.Fatalf("stash ran before cancellation: %s", got)
	}
	restartMergeStash(t, f)
	next := f.e.continued[taskKey{"g1", "t1"}]
	if !next.stashCheckout {
		t.Fatal("accepted stash answer was lost")
	}
	f.done()
	checkMergeOnly(t, f, 1, 3)
	checkOneRestartStash(t, f)
	if f.task("t1").Attempt != 1 {
		t.Fatal("restart consumed attempt")
	}
}

func TestMergeCompletedStashDoesNotRepeatAfterRestart(t *testing.T) {
	t.Parallel()
	f := newDirtyMerge(t, false, false)
	f.waitJobs()
	// Head movement opens an integration gate after stash, before the fast-forward.
	f.write("external.txt", "external\n")
	f.gitCmd("add", "external.txt")
	f.gitCmd("commit", "-qm", "Human head advancement")
	gate := &restartGate{blocked: make(chan struct{})}
	f.deps.Gate, f.e.deps.Gate = gate, gate
	answerMerge(t, f, "stash")
	f.tick()
	awaitSignal(t, gate.blocked)
	checkOneRestartStash(t, f)
	f.cancel()
	f.waitJobs()
	// New non-overlapping human changes must not be included in another stash.
	f.write("base.txt", "human changes after stash\n")
	restartMergeStash(t, f)
	next := f.e.continued[taskKey{"g1", "t1"}]
	if next.stashCheckout {
		t.Fatal("completed stash was selected again")
	}
	f.done()
	checkMergeOnly(t, f, 3, 3)
	checkOneRestartStash(t, f)
	data, err := os.ReadFile(filepath.Join(f.dir, "base.txt"))
	if err != nil || string(data) != "human changes after stash\n" {
		t.Fatalf("later human edits: %q %v", data, err)
	}
	if f.task("t1").Attempt != 1 {
		t.Fatal("restart consumed attempt")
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
