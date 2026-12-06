package goalloop_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/goalloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func snapshotRef(goal, dir string) string {
	return "refs/theora/" + goal + "/" + strings.TrimPrefix(filepath.Base(dir), goal+"-") + "/snapshots"
}

func TestProjectKey(t *testing.T) {
	root := testdir.New(t)
	abs := filepath.Join(root, "Repo")
	t.Chdir(root)
	hash := sha256.Sum256([]byte(strings.ToLower(abs)))
	want := fmt.Sprintf("repo-%x", hash[:6])
	for _, path := range []string{abs, strings.ToUpper(abs), filepath.ToSlash(abs) + "/", "Repo"} {
		if got, err := goalloop.ProjectKey(path); err != nil || got != want {
			t.Fatalf("%q: %s %v, want %s", path, got, err, want)
		}
	}
	if other, err := goalloop.ProjectKey(filepath.Join(root, "other", "repo")); err != nil || other == want {
		t.Fatal(other, err)
	}
}

func TestConcurrentGoals(t *testing.T) {
	g, o, _ := fixture(t, testdir.New(t))
	goals := []string{"first", "second"}
	var results [2]goalloop.Result
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, id := range goals {
		goal, opts := g, o
		goal.ID = id
		opts.Orchestrator = &script{turns: []codex.Response{pieceCycle()}}
		p := &script{turns: []codex.Response{reply(write(id, id), report("done", "ready")), reply(report("done", "pass"))}}
		opts.Implementer, opts.Reviewer = p, p
		wg.Go(func() {
			<-start
			res, err := goalloop.Run(t.Context(), goal, opts)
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
	key, err := goalloop.ProjectKey(g.Repo)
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
	if len(refs) != 2 {
		t.Fatal(refs)
	}
	for i, id := range goals {
		dir := results[i].Dir
		ref := snapshotRef(id, dir)
		if filepath.Dir(dir) != runs || !slices.Contains(refs, ref) {
			t.Fatal(dir, refs)
		}
		files := git(t, store, "ls-tree", "--name-only", ref, "--", goals[0], goals[1])
		if files != id || git(t, store, "show", ref+":"+id) != id {
			t.Fatal(ref, files)
		}
	}
}
