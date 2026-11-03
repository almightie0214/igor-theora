package engine

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

func caseMergedGrowth(t *testing.T) {
	t.Parallel()
	for _, outcome := range []string{"pass", "structure violation", "gate failure"} {
		t.Run(outcome, parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			g := &mergedCheck{f: f, failures: map[int]gate.CommandResult{}}
			f.e.deps.Gate = g
			f.e.deps.Limits.MaxFixRounds = 1
			if outcome != "pass" {
				argv := []string{"fixture", "fail"}
				if outcome == "structure violation" {
					argv = []string{"go", "run", "./cmd/structurecheck", "-root", "."}
				}
				g.failures[1] = gate.CommandResult{Argv: argv, ExitCode: 1, Stderr: []byte(outcome)}
			}
			f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
				f.moveMain(f.commit(map[string]string{"external.txt": "moved\n"}))
				return passReview(), nil
			})
			if outcome == "pass" {
				f.until(func() bool { return f.task("t1").Status == graph.Done || f.task("t1").Status == graph.Blocked })
				if task := f.task("t1"); task.Status != graph.Done || task.Attempt != 1 || len(g.trees) != 1 || task.MergedCommit != g.commits[0] {
					t.Fatalf("merged growth was not published: %+v runs=%+v", task, f.runs("t1"))
				}
			} else {
				assertNoMergedRerun(t, f, g)
			}
		}))
	}
}
