package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func attachPushGit(f *fixture, upstream bool) (*pushGit, string) {
	remote := f.t.TempDir()
	if upstream {
		f.gitCmd("init", "--bare", remote)
		f.gitCmd("remote", "add", "origin", remote)
		f.gitCmd("push", "-u", "origin", "main")
	}
	g := &pushGit{Git: f.git, engine: f.e}
	f.e.deps.Git = g
	return g, remote
}

func TestPushAfterMergeWhenUpstreamSet(t *testing.T) {
	t.Parallel()
	for _, upstream := range []bool{true, false} {
		t.Run(fmt.Sprint(upstream), func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, oneTask(), nil)
			g, remote := attachPushGit(f, upstream)
			if !upstream {
				f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
					// Initial prepare used the remote. Only publication has no upstream.
					f.gitCmd("branch", "--unset-upstream", "main")
					return writeSubmit("t1.txt", "candidate\n"), nil
				})
			}
			f.done()
			task := f.task("t1")
			g.mu.Lock()
			defer g.mu.Unlock()
			want := 0
			if upstream {
				want = 1
			}
			if g.calls != want {
				t.Fatalf("Push calls=%d, want %d", g.calls, want)
			}
			if upstream {
				if g.locked || g.head != task.MergedCommit || g.head == f.base || g.remote != "origin" || g.branch != "goal/g1" {
					t.Fatalf("Push was not after unlocked ref update: %+v", g)
				}
				if got := f.gitCmd("--git-dir="+filepath.Clean(remote), "rev-parse", "refs/heads/goal/g1"); got != task.MergedCommit {
					t.Fatalf("remote head=%s, merged=%s", got, task.MergedCommit)
				}
				if f.gitCmd("rev-parse", "main") != f.base {
					t.Fatal("project branch moved")
				}
			}
		})
	}
}

func TestPushFailureKeepsTaskDone(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	// Isolate publication warnings from the optional local digest read.
	f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=0 -->\n# Lessons\n")
	g, _ := attachPushGit(f, true)
	argv := childArgs("fail")
	err := exec.Command(argv[0], argv[1:]...).Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("expected process exit: %v", err)
	}
	exit.Stderr = []byte("secret-credential-in-git-stderr")
	g.pushErr = fmt.Errorf("git push secret-credential-in-error: %w", exit)
	f.done()
	assertMergeDone(t, f)
	g.mu.Lock()
	calls, locked := g.calls, g.locked
	g.mu.Unlock()
	if calls != 1 || locked {
		t.Fatalf("Push calls=%d, locked=%v", calls, locked)
	}
	var warning map[string]any
	warnings := 0
	for _, line := range strings.Split(strings.TrimSpace(f.log.String()), "\n") {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		if record["level"] == "WARN" {
			warning = record
			warnings++
		}
	}
	if warnings != 1 {
		t.Fatalf("expected one warning, got %d: %s", warnings, f.log.String())
	}
	for key, want := range map[string]any{"level": "WARN", "msg": "push failed", "remote": "origin", "branch": "goal/g1", "exit_code": float64(1), "task": "g1/t1", "stage": "merge"} {
		if warning[key] != want {
			t.Errorf("log %s=%v, want %v", key, warning[key], want)
		}
	}
	merge := runsAt(f.runs("t1"), "merge")[0]
	if warning["run"] != float64(merge.ID) || strings.Contains(f.log.String(), "secret-credential") {
		t.Fatalf("unsafe or misattributed warning: %s", f.log.String())
	}
}

func TestUpstreamFailureKeepsTaskDone(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	g, _ := attachPushGit(f, true)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		// The lookup fault starts after prepare has fetched and created the Goal.
		g.mu.Lock()
		g.upstreamErr = errors.New("secret-credential-in-error")
		g.mu.Unlock()
		return writeSubmit("t1.txt", "candidate\n"), nil
	})
	f.done()
	assertMergeDone(t, f)
	g.mu.Lock()
	calls := g.calls
	g.mu.Unlock()
	if calls != 0 || strings.Contains(f.log.String(), "secret-credential") {
		t.Fatalf("lookup failure leaked or pushed: calls=%d log=%s", calls, f.log.String())
	}
	requireText(t, f.log.String(), `"level":"WARN"`, `"msg":"upstream lookup failed"`)
}

func assertMergeDone(t *testing.T, f *fixture) {
	task := f.task("t1")
	if task.Status != graph.Done || task.Attempt != 1 || task.MergedCommit == "" || f.gitCmd("rev-parse", "refs/heads/goal/g1") != task.MergedCommit || f.gitCmd("rev-parse", "main") == task.MergedCommit {
		t.Fatalf("Task was affected by publication failure: %+v", task)
	}
	merges := runsAt(f.runs("t1"), "merge")
	if len(merges) != 1 || merges[0].Status != "succeeded" || merges[0].Failure != "" {
		t.Fatalf("merge result was affected: %+v", merges)
	}
	var result mergeResult
	if err := json.Unmarshal([]byte(merges[0].Result), &result); err != nil || result.New != task.MergedCommit {
		t.Fatalf("merge result=%s, err=%v", merges[0].Result, err)
	}
}
