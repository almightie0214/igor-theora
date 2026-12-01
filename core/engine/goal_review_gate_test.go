package engine

import (
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestGoalReviewGateFullSuite(t *testing.T) {
	for _, review := range []bool{false, true} {
		name := "selective_task"
		if review {
			name = "full_goal_review"
		}
		t.Run(name, fixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			f.base = f.commit(map[string]string{
				"theora.gate.json": `{"tests":[{"runner":"go"}],"commands":[{"argv":["check","{changed-file}"],"paths":["unmatched/**"]}]}`,
				"unchanged.txt":    "must remain in full inputs\n",
			})
			a := f.e.newAttempt(f.task("T-1"), nil)
			a.task.GoalReview = review
			a.base, a.candidate, a.worktree = f.base, f.base, f.dir
			a.candidate = f.orphanCommit(nil)
			g := &perCommandRecordGate{run: func(_ int, _ [][]string, _ gate.Options) (gate.Report, error) {
				return gate.Report{Passed: true}, nil
			}}
			f.e.deps.Gate = g
			for range 2 {
				_, skipped, _, err := f.e.runGate(f.ctx, a, f.dir, f.base, nil, true, nil)
				designOK(t, err)
				if review && skipped != nil {
					t.Fatal("unexpected reused gate", skipped)
				}
			}
			for _, opts := range g.calls {
				if opts.All != review || len(opts.Tests) != 1 || opts.Tests[0].All != review {
					t.Fatalf("review=%t options=%+v", review, opts)
				}
				if review {
					if opts.Tests[0].Skip != "" || !slices.Contains(opts.Changes, gate.FileChange{Status: "M", Path: "unchanged.txt"}) {
						t.Fatalf("full review omitted unchanged input or tests: %+v", opts)
					}
				} else if opts.Tests[0].Skip != noAffectedTests || len(opts.Changes) != 0 {
					t.Fatalf("ordinary task lost selective execution: %+v", opts)
				}
			}
		}))
	}
}

func TestGoalReviewPassRequiresGate(t *testing.T) {
	for _, pass := range []bool{false, true} {
		name := "failed"
		if pass {
			name = "passed"
		}
		t.Run(name, fixtureBubble(func(t *testing.T) {
			f := newFixture(t, twoReviewTasks(), nil)
			base := f.base
			first := f.commit(map[string]string{"t1.txt": "one\n"})
			last := f.commit(map[string]string{"t2.txt": "two\n"})
			f.moveMain(last)
			seedMissedTask(f, "T-1", base, first)
			seedMissedTask(f, "T-2", first, last)
			g := &perCommandRecordGate{run: func(_ int, commands [][]string, opts gate.Options) (gate.Report, error) {
				if !opts.All {
					t.Error("Goal review pass did not run full gate")
				}
				code := 0
				if !pass {
					code = 1
				}
				return gate.Report{Passed: pass, Commands: []gate.CommandResult{{Argv: commands[0], ExitCode: code}}}, nil
			}}
			f.e.deps.Gate = g
			f.until(func() bool { return f.e.goalReview != nil })
			f.waitJobs()
			if len(g.calls) != 1 {
				t.Fatalf("gate calls = %d, want 1", len(g.calls))
			}
			run := f.runs("T-3")[0]
			if pass {
				designOK(t, f.e.Tick(f.ctx))
				if run.Status != "succeeded" || f.task("T-3").Status != graph.Done {
					t.Fatalf("full gate pass did not complete review: %+v", run)
				}
			} else if run.Status != "failed" || run.Failure != graph.GateFailed || f.task("T-3").Status == graph.Done {
				t.Fatalf("full gate failure completed review: %+v", run)
			}
		}))
	}
}
