package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

// This child moves the real integration branch after its merged tree was
// checked, making the engine's expected-old comparison fail deterministically.
func moveBranchDuringGate(project, limitText string) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	if filepath.Base(dir) != "integration" {
		return nil
	}
	limit, err := strconv.Atoi(limitText)
	if err != nil {
		return err
	}
	marker := filepath.Join(project, ".theora", "race-count")
	data, err := os.ReadFile(marker)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if len(data) >= limit {
		return nil
	}
	cmd := exec.Command("git", "-C", project, "-c", "core.hooksPath="+filepath.Join(project, ".theora", "hooks"),
		"-c", "commit.gpgsign=false", "commit", "--allow-empty", "-qm", "External head movement")
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("external commit: %w: %s", err, output)
	}
	if err := followGoalRefs(project); err != nil {
		return err
	}
	return os.WriteFile(marker, append(data, 'x'), 0600)
}

func followGoalRefs(project string) error {
	head, err := exec.Command("git", "-C", project, "rev-parse", "HEAD").Output()
	if err != nil {
		return err
	}
	refs, err := exec.Command("git", "-C", project, "for-each-ref", "--format=%(refname)", "refs/heads/goal").Output()
	if err != nil {
		return err
	}
	for _, ref := range strings.Fields(string(refs)) {
		if !strings.HasPrefix(ref, "refs/heads/goal/") {
			continue
		}
		if exec.Command("git", "-C", project, "merge-base", "--is-ancestor", ref, strings.TrimSpace(string(head))).Run() != nil {
			continue
		}
		if output, err := exec.Command("git", "-C", project, "update-ref", ref, strings.TrimSpace(string(head))).CombinedOutput(); err != nil {
			return fmt.Errorf("move %s: %w: %s", ref, err, output)
		}
	}
	return nil
}

func TestE2EMergeRacesStayInOneRun(t *testing.T) {
	t.Parallel()
	for _, races := range []int{1, 3, 4} {
		t.Run(strconv.Itoa(races), func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			f.e.deps.Limits.MaxAttempts = 1
			f.setGate(childArgs("race", f.dir, strconv.Itoa(races)))
			f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
				f.gitCmd("commit", "--allow-empty", "-qm", "Head advanced before merge")
				return passReview(), nil
			})
			f.until(func() bool { s := f.task("t1").Status; return s == graph.Done || s == graph.Blocked })
			merges := runsAt(f.runs("t1"), "merge")
			if len(merges) != 1 {
				t.Fatalf("merge retries created %d runs", len(merges))
			}
			var result mergeResult
			if err := json.Unmarshal([]byte(merges[0].Result), &result); err != nil {
				t.Fatal(err)
			}
			wantHeads := min(races+1, 4)
			if len(result.HeadsTried) != wantHeads || len(runsAt(f.runs("t1"), "gate")) != wantHeads+1 {
				t.Fatalf("wrong retry/gate counts: %+v", result)
			}
			moves, err := os.ReadFile(filepath.Join(f.dir, ".theora", "race-count"))
			if err != nil || len(moves) != races {
				t.Fatalf("external head movements: %d, want %d: %v", len(moves), races, err)
			}
			assertRaceOutcome(t, f, races)
		})
	}
}

func assertRaceOutcome(t *testing.T, f *fixture, races int) {
	task := f.task("t1")
	if races <= 3 {
		if task.Status != graph.Done || f.gitCmd("rev-parse", "refs/heads/goal/g1") != task.MergedCommit {
			t.Fatalf("race retry did not integrate: %+v", task)
		}
		return
	}
	if task.Status != graph.Blocked || task.BlockedReason != string(graph.MergeRaced) {
		t.Fatalf("race exhaustion: %+v", task)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "t1.txt")); !os.IsNotExist(err) {
		t.Fatalf("raced candidate changed primary checkout: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "salvage", "g1--t1--a1.patch")); err != nil {
		t.Fatal(err)
	}
}
