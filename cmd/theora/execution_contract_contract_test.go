package main

import (
	"context"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func caseExecutionColdStart(t *testing.T) {
	testHome(t)
	log := parentContractEvidence(t)
	for _, flags := range [][]string{nil, {"--start"}} {
		t.Run(fmt.Sprint(flags), func(t *testing.T) {
			dir, s := executionTestProject(t)
			ctx := context.Background()
			if _, _, err := s.RegisterGoal(ctx, graph.Goal{Title: "other", Spec: "other"}, []graph.Task{{Title: "other", Spec: "other", Status: graph.ReadyStatus, Touches: []string{"other"}}}, nil); err != nil {
				t.Fatal(err)
			}

			second := seedTask(t, s)
			if _, err := s.SelectExecution(ctx, store.ExecutionRequest{Action: "start", Scope: "project"}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.SetExecutionAutoStart(ctx, true, 1); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, runtimePath(dir, "next"), "stale child intent")
			opts := parentTestOptions(t, "supporting", io.Discard, io.Discard)
			calls := 0
			var firstGeneration int64
			opts.launch = func(_ string, args []string, launch parentOptions, _ *childStderr) (int, error) {
				calls++
				if calls == 1 {
					if code, err := coldChildControl(ctx, dir, arguments{coldStart: os.Getpid(), start: len(flags) > 0}, launch); err != nil {
						return code, err
					}
				}
				c, err := s.ExecutionControl(ctx)
				if err != nil || c.AutoStart || c.Generation < 3 {
					t.Fatal(c, err)
				}
				for _, ref := range []graph.TaskRef{{GoalID: "G-1", ID: "T-1"}, second} {
					state, err := s.TaskExecution(ctx, ref)
					want := len(flags) > 0 && (flags[0] == "--start" || ref.GoalID == second.GoalID && ref.ID == second.ID)
					if err != nil || state.Selected != want || state.FirstRequestOrder == 0 {
						t.Fatal(ref, state, want, err)
					}
				}
				if calls == 1 {
					firstGeneration = c.Generation
					return 1, fmt.Errorf("child crash")
				}
				if c.Generation != firstGeneration {
					t.Fatal("automatic restart reset execution intent", firstGeneration, c.Generation)
				}
				return 0, nil
			}
			code, err := runParent(ctx, config.Default(dir, ""), append([]string{"run", "--child"}, flags...), opts)
			if code != 0 || err != nil || calls != 2 {
				t.Fatal(code, err, calls)
			}
			backups, err := filepath.Glob(filepath.Join(dir, ".theora", "backups", "*"))
			if err != nil || len(backups) != 0 {
				t.Fatal("cold start created backup", backups, err)
			}
			log("manual flags=%v: scoped selection checked before both launches; automatic restart retained selection", flags)
		})
	}
}

func parentContractEvidence(t *testing.T) func(string, ...any) { return t.Logf }
