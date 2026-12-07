package taskloop_test

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func snapshotRef(task, dir string) string {
	return "refs/theora/" + task + "/" + strings.TrimPrefix(filepath.Base(dir), task+"-") + "/snapshots"
}

func TestConcurrentTasks(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	var tasks [2]string
	var results [2]taskloop.Result
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range tasks {
		task, opts := g, o
		task.ID = ""
		if i == 1 {
			// The same project named another way shares the project folder.
			task.Repo += string(filepath.Separator)
			if runtime.GOOS == "windows" {
				task.Repo = strings.ToUpper(task.Repo)
			}
		}
		addTask(t, &task, opts)
		id := task.ID
		tasks[i] = id
		opts.Orchestrator = &script{turns: []codex.Response{pieceCycle()}}
		opts.Implementer = &script{turns: []codex.Response{reply(write(id, id), report("done", "ready"))}}
		opts.Reviewer = &script{turns: []codex.Response{reply(report("done", "pass")), reply(report("done", "pass after catch-up"))}}
		wg.Go(func() {
			<-start
			res, err := run(t.Context(), task.ID, opts)
			results[i] = res
			if err != nil || res.Reason != "passed" {
				t.Errorf("%s: %+v %v", id, res, err)
			}
		})
	}
	close(start)
	wg.Wait()
	if t.Failed() {
		return
	}
	key, err := taskloop.ProjectKey(g.Repo)
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(o.Home, "projects", key)
	runs := filepath.Join(project, "runs")
	store := filepath.Join(project, "internal.git")
	entries, err := os.ReadDir(runs)
	if err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
	refs := strings.Fields(git(t, store, "for-each-ref", "--format=%(refname)"))
	for i, id := range tasks {
		dir := results[i].Dir
		ref := snapshotRef(id, dir)
		if filepath.Dir(dir) != runs || !slices.Contains(refs, ref) {
			t.Fatal(dir, refs)
		}
		if git(t, store, "show", ref+":"+id) != id || get(t, g.Repo, id) != id {
			t.Fatal("missing Task result", ref, id)
		}
	}
}
