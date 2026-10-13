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
	"github.com/almightie0214/igor-theora/core/gate"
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
	cmd = exec.Command("git", "-C", project, "push", "fixture", "HEAD:main")
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("move goal head: %w: %s", err, output)
	}
	return os.WriteFile(marker, append(data, 'x'), 0600)
}

// Fake variants inject the same remote movement after a successful integration
// gate. The real representative keeps the child that moves the on-disk ref.
type raceGate struct {
	Gate
	f            *fixture
	limit, moves int
}

func (g *raceGate) Run(ctx context.Context, tree string, commands [][]string, opts gate.Options) (gate.Report, error) {
	report, err := g.Gate.Run(ctx, tree, commands, opts)
	if err != nil || !report.Passed || filepath.Base(tree) != "integration" || g.moves >= g.limit {
		return report, err
	}
	g.f.emptyCommit()
	g.f.moveMain("HEAD")
	g.moves++
	if err := os.WriteFile(filepath.Join(g.f.dir, ".theora", "race-count"), []byte(strings.Repeat("x", g.moves)), 0600); err != nil {
		return report, err
	}
	return report, nil
}

func raceFixtureFrom(t *testing.T, makeFixture fixtureMaker, races int) *fixture {
	f := makeFixture(t, oneTask(), nil)
	if _, fake := f.git.(*fakeGit); fake {
		f.e.deps.Gate = &raceGate{Gate: f.e.deps.Gate, f: f, limit: races}
	} else {
		f.setGate(childArgs("race", f.dir, strconv.Itoa(races)))
	}
	return f
}

func TestE2EMergeRetriesWhenRemoteMainMoved(t *testing.T) {
	t.Parallel()
	for _, variant := range gitVariantRows("TestE2EMergeRetriesWhenRemoteMainMoved") {
		t.Run(variant.name, func(t *testing.T) {
			t.Parallel()
			races, err := strconv.Atoi(variant.name)
			if err != nil {
				t.Fatal(err)
			}
			f := raceFixtureFrom(t, variant.maker(), races)
			f.e.deps.Limits.MaxAttempts = 1
			f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
				f.emptyCommit()
				f.moveMain("HEAD")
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
		if task.Status != graph.Done || f.remoteHead() != task.MergedCommit {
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
