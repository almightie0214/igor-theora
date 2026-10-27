package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func caseExecutionColdStart(t *testing.T) {
	testHome(t)
	log := parentContractEvidence(t)
	for _, flags := range [][]string{nil, {"--start"}} {
		t.Run(fmt.Sprint(flags), func(t *testing.T) {
			dir, s := executionTestProject(t)
			ctx := context.Background()
			if err := s.AddGoal(ctx, graph.Goal{ID: "other", Title: "other", Spec: "other"}, []graph.Task{{GoalID: "other", ID: "t", Title: "other", Spec: "other", Status: graph.ReadyStatus, Touches: []string{"other"}}}, nil); err != nil {
				t.Fatal(err)
			}

			seedTask(t, s)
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
				for _, goal := range []string{"g", "other"} {
					state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: goal, ID: "t"})
					want := len(flags) > 0 && (flags[0] == "--start" || goal == "g")
					if err != nil || state.Selected != want || state.FirstRequestOrder == 0 {
						t.Fatal(goal, state, want, err)
					}
				}
				if calls == 1 {
					firstGeneration = c.Generation
					return runChild(ctx, dir, &engine.ErrRestartInto{})
				}
				if c.Generation != firstGeneration {
					t.Fatal("automatic replacement reset execution intent", firstGeneration, c.Generation)
				}
				return 0, nil
			}
			writeTestFile(t, opts.binary+".new", strings.Repeat("a", 40))
			code, err := runParent(ctx, config.Default(dir, ""), append([]string{"run", "--child"}, flags...), opts)
			if code != 0 || err != nil || calls != 2 {
				t.Fatal(code, err, calls)
			}
			backups, err := filepath.Glob(filepath.Join(dir, ".theora", "backups", "*"))
			if err != nil || len(backups) != 0 {
				t.Fatal("cold start created backup", backups, err)
			}
			log("manual flags=%v: scoped selection checked before both launches; automatic replacement retained selection", flags)
		})
	}
}

func parentContractEvidence(t *testing.T) func(string, ...any) { return t.Logf }

func caseReplacementStartup(t *testing.T) {
	testHome(t)
	t.Setenv("THEORA_REBUILD_SKIP", "inherited-must-not-leak")
	for _, mode := range []string{"ordinary", "added-column", "write-error"} {
		t.Run(mode, func(t *testing.T) { checkReplacementStartup(t, mode) })
	}
}

func checkReplacementStartup(t *testing.T, mode string) {
	ctx := contractContext(t)
	dir, s := executionTestProject(t)
	if mode == "write-error" {
		projectionSQL(t, dir, `CREATE TRIGGER fail_startup_goal BEFORE INSERT ON goals BEGIN SELECT RAISE(ABORT,'startup Goal write error'); END`)
	}
	head := strings.Repeat("a", 40)
	var logs bytes.Buffer
	opts := parentTestOptions(t, "theora.exe", io.Discard, &logs)
	old := opts.binary
	calls := 0
	opts.launch = func(binary string, _ []string, launch parentOptions, tail *childStderr) (int, error) {
		step := calls
		calls++
		checkChildLaunchEnv(t, launch.childEnv, []string{"", "", head, head, "", head, ""}[step])
		wantBinary := old
		if binary != wantBinary || len(tail.data) != 0 {
			t.Fatalf("launch %d: binary=%s want=%s stderr=%q", step, binary, wantBinary, tail.data)
		}
		switch step {
		case 0:
			fmt.Fprint(tail, "earlier-launch-only")
			writeTestFile(t, old+".new", head)
			return runChild(ctx, dir, &engine.ErrRestartInto{})
		case 1:
			if mode == "added-column" {
				projectionSQL(t, dir, "ALTER TABLE goals ADD COLUMN extra_startup TEXT")
			}
			fmt.Fprint(tail, "excluded-prefix"+strings.Repeat("x", 8190)+"\n!")
			return 1, errors.New("startup failed")
		case 2:
			registerChildFailure(t, ctx, dir, opts)
			checkStartupGoal(t, ctx, s, head, old, mode)
			if mode == "ordinary" {
				control, err := s.ExecutionControl(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.SelectExecution(ctx, store.ExecutionRequest{Scope: "goal", Action: "stop", Target: "replace-" + head[:12], ExpectedGeneration: control.Generation}); err != nil {
					t.Fatal(err)
				}
			}
			return 1, errors.New("returning child retry")
		case 3:
			writeTestFile(t, old+".new", head)
			return runChild(ctx, dir, &engine.ErrRestartInto{})
		case 4:
			return 2, errors.New("same head failed again")
		case 5:
			registerChildFailure(t, ctx, dir, opts)
			checkStartupDuplicate(t, ctx, s, head, mode)
			writeTestFile(t, old+".new", strings.Repeat("b", 64))
			return runChild(ctx, dir, &engine.ErrRestartInto{})
		default:
			return 0, nil
		}
	}
	code, err := superviseChildren(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts)
	if code != 0 || err != nil || calls != 7 {
		t.Fatal(code, err, calls, logs.String())
	}
	if !strings.Contains(logs.String(), "WARN") {
		t.Fatal("missing return warning", logs.String())
	}
	if mode == "write-error" && !strings.Contains(logs.String(), "register replacement startup Goal") {
		t.Fatal("missing registration warning", logs.String())
	}
}

func checkChildLaunchEnv(t *testing.T, env []string, want string) {
	var found []string
	for _, entry := range env {
		if strings.HasPrefix(entry, "THEORA_REBUILD_SKIP=") {
			found = append(found, entry)
		}
	}
	var expected []string
	if want != "" {
		expected = []string{"THEORA_REBUILD_SKIP=" + want}
	}
	if !reflect.DeepEqual(found, expected) {
		t.Fatalf("skip environment: %v want %v", found, expected)
	}
}

func checkStartupGoal(t *testing.T, ctx context.Context, s *store.Store, head, binary, mode string) {
	id := "replace-" + head[:12]
	goal, err := s.Goal(ctx, id)
	if mode == "write-error" {
		if !errors.Is(err, store.ErrGoalNotFound) {
			t.Fatal(goal, err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := s.Tasks(ctx, id)
	if err != nil || len(tasks) != 1 || tasks[0].ID != "startup-fix" || goal.Design != "" || goal.Issue != 0 {
		t.Fatal(goal, tasks, err)
	}
	checkStartupEvidence(t, []string{goal.Spec, tasks[0].Spec}, head, binary)
	paths := []string{"core", "cmd/theora", "docs/core", "roles"}
	if !reflect.DeepEqual(tasks[0].Touches, paths) || !reflect.DeepEqual(tasks[0].Allowed, paths) || tasks[0].Brief == "" || !strings.Contains(tasks[0].Spec, "재현 테스트의 go test") {
		t.Fatal(tasks[0])
	}
	state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: id, ID: "startup-fix"})
	if err != nil || !state.Selected {
		t.Fatal(state, err)
	}
}

func checkStartupEvidence(t *testing.T, specs []string, head, binary string) {
	for _, spec := range specs {
		for _, text := range []string{head, binary, "exit=1", strings.Repeat("x", 8190) + "\n!", "전체 검사는 gate가 한다"} {
			if !strings.Contains(spec, text) {
				t.Fatalf("missing evidence %q", text)
			}
		}
		if strings.Contains(spec, "earlier-launch-only") || strings.Contains(spec, "excluded-prefix") {
			t.Fatal("stderr not scoped to final launch tail")
		}
	}
}

func checkStartupDuplicate(t *testing.T, ctx context.Context, s *store.Store, head, mode string) {
	goals, err := s.Goals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, goal := range goals {
		if goal.ID == "replace-"+head[:12] {
			count++
		}
	}
	want := 1
	if mode == "write-error" {
		want = 0
	}
	if count != want {
		t.Fatal("duplicate startup Goals", count, want)
	}
	if want == 0 {
		return
	}
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "replace-" + head[:12], ID: "startup-fix"})
	if err != nil || !strings.Contains(task.Spec, "exit=1") {
		t.Fatal(task, err)
	}
	if mode == "ordinary" {
		state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID})
		if err != nil || state.Selected {
			t.Fatal("duplicate registration restarted stopped Task", state, err)
		}
	}
}

func caseReplacementAdmission(t *testing.T) {
	testHome(t)
	for _, mode := range []string{"missing", "short", "nonhex", "unsupported"} {
		t.Run(mode, func(t *testing.T) {
			ctx := contractContext(t)
			dir, s := executionTestProject(t)
			head := strings.Repeat("c", 40)
			var logs bytes.Buffer
			opts := parentTestOptions(t, "theora.exe", io.Discard, &logs)
			bad := map[string]string{"missing": "", "short": "abcd", "nonhex": strings.Repeat("z", 40), "unsupported": "unknown command"}[mode]
			writeTestFile(t, opts.binary+".new", bad)
			calls := 0
			opts.launch = func(binary string, _ []string, launch parentOptions, _ *childStderr) (int, error) {
				calls++
				if calls > 3 {
					t.Fatal("replacement did not converge")
				}
				checkChildLaunchEnv(t, launch.childEnv, "")
				if binary != opts.binary {
					t.Fatal(calls, binary)
				}
				if calls == 2 {
					goals, err := s.Goals(ctx)
					if err != nil || len(goals) != 0 || !strings.Contains(logs.String(), "WARN") {
						t.Fatal(goals, err, logs.String())
					}
					writeTestFile(t, opts.binary+".new", head)
				}
				if calls == 3 {
					return 0, nil
				}
				return runChild(ctx, dir, &engine.ErrRestartInto{})
			}
			code, err := superviseChildren(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts)
			if code != 0 || err != nil || calls != 3 {
				t.Fatal(code, err, calls)
			}
		})
	}
}

func caseReplacementWire(t *testing.T) {
	testHome(t)
	for _, command := range []string{"__rebuild-skip"} {
		var out, stderr bytes.Buffer
		code := execute(contractContext(t), []string{command}, filepath.Join(t.TempDir(), "no-project"), &out, &stderr, "")
		want := "1\n"
		if code != 0 || out.String() != want || stderr.Len() != 0 {
			t.Fatal(command, code, out.String(), stderr.String())
		}
	}
}
