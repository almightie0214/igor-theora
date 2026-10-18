package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func caseExecutionActivation(t *testing.T) {
	t.Run("rollback-and-endpoints", testActivationRollback)
}

func caseExecutionColdStart(t *testing.T) {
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
			opts := parentTestOptions("supporting", io.Discard, io.Discard)
			calls := 0
			var firstGeneration int64
			opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
				calls++
				c, err := s.ExecutionControl(ctx)
				if err != nil || c.AutoStart || c.Contract != 1 || c.Generation < 3 {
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
					return runChild(ctx, dir, &engine.ErrRestartInto{Binary: runtimePath(dir, "child.exe")})
				}
				if c.Generation != firstGeneration {
					t.Fatal("automatic replacement reset execution intent", firstGeneration, c.Generation)
				}
				return 0, nil
			}
			writeTestFile(t, runtimePath(dir, "child.exe"), "fake executable")
			code, err := runParent(ctx, config.Default(dir, ""), append([]string{"run"}, flags...), opts)
			if code != 0 || err != nil || calls != 2 {
				t.Fatal(code, err, calls)
			}
			log("manual flags=%v: scoped selection checked before both launches; automatic replacement retained selection", flags)
		})
	}
}

func checkActivationComparison(t *testing.T, s *store.Store, h http.Handler) {
	ctx := context.Background()
	goal := "theora-compare-endpoint"
	ref := graph.TaskRef{GoalID: goal, ID: "a", Isolated: true}
	if err := s.AddGoal(ctx, graph.Goal{ID: goal}, []graph.Task{{GoalID: goal, ID: "a", Status: graph.ReadyStatus, Compare: `{"pair":1}`}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"start", "stop"} {
		body := fmt.Sprintf(`{"goal":%q,"action":%q}`, goal, action)
		out := projectRequest(h, "POST", "/run/goal", "application/json", body)
		state, err := s.TaskExecution(ctx, ref)
		if out.Code != 200 || err != nil || state.Selected != (action == "start") {
			t.Fatal("comparison control changed", out.Code, out.Body, state, err)
		}
	}
}

func checkActivationEndpoints(t *testing.T, dir string, s *store.Store, log func(string, ...any)) {
	ctx := context.Background()
	control := newConsoleControl(ctx, dir, "127.0.0.1:1", newConsoleSignals())
	launches := 0
	control.start = func(string, []string, string, string) (int, func() error, error) {
		launches++
		return 0, func() error { return nil }, nil
	}
	h := uiHandlerControl(s, dir, "127.0.0.1:1234", "127.0.0.1:1", nil, control)
	for _, path := range []string{"/run/control"} {
		body := `{}`
		if path == "/run/control" {
			body = `{"action":"start"}`
		}
		before := projectDBImage(t, dir)
		out := projectRequest(h, "POST", path, "application/json", body)
		if out.Code != 409 || !strings.Contains(out.Body.String(), "/execution") || launches != 0 || before != projectDBImage(t, dir) {
			t.Fatal("old endpoint changed activated DB or launched", path, out.Code, out.Body, launches)
		}
		log("%s -> HTTP %d %s; no DB writes or launch", path, out.Code, out.Body.String())
		setEndpointContract(t, dir, 0)
		out = projectRequest(h, "POST", path, "application/json", body)
		if out.Code != 200 || launches != 1 {
			t.Fatal("contract 0 control changed", path, out.Code, out.Body, launches)
		}
		launches = 0
		setEndpointContract(t, dir, 1)
	}

	control.support = func(context.Context, string) (executionSupport, error) {
		return executionSupport{Parent: 1, Child: 1}, nil
	}
	control.start = func(string, []string, string, string) (int, func() error, error) {
		launches++
		return 0, nil, errors.New("injected engine launch failure")
	}
	before := projectDBImage(t, dir)
	out := consolePost(h, "/engine/start", `{}`)
	if out.Code != 500 || launches != 1 || before != projectDBImage(t, dir) {
		t.Fatal(out.Code, out.Body, launches)
	}
	checkActivationComparison(t, s, h)
}

func parentContractEvidence(t *testing.T) func(string, ...any) { return t.Logf }

func testActivationRollback(t *testing.T) {
	log := parentContractEvidence(t)
	ctx := context.Background()
	dir, s := executionTestProject(t)
	setEndpointContract(t, dir, 0)
	seedTask(t, s)
	projectionSQL(t, dir, `CREATE TRIGGER fail_activation BEFORE UPDATE OF auto_start ON run_control BEGIN SELECT RAISE(ABORT,'activation failure'); END`)
	opts := parentTestOptions("fixture", io.Discard, io.Discard)
	calls := 0
	opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) { calls++; return 0, nil }
	code, err := runParent(ctx, config.Default(dir, ""), []string{"run"}, opts)
	c, readErr := s.ExecutionControl(ctx)
	backups, globErr := filepath.Glob(filepath.Join(dir, ".theora", "backups", "*.sqlite3"))
	if code != 1 || err == nil || readErr != nil || globErr != nil || c.Contract != 0 || calls != 0 || len(backups) != 1 {
		t.Fatal("activation failure launched or committed", code, err, c, readErr, calls, backups, globErr)
	}
	log("injected migration failure: code=%d, contract=%d, launches=%d, backup=%s, error=%v", code, c.Contract, calls, filepath.Base(backups[0]), err)
	projectionSQL(t, dir, `DROP TRIGGER fail_activation`)
	if code, err := runParent(ctx, config.Default(dir, ""), []string{"run"}, opts); code != 0 || err != nil {
		t.Fatal(code, err)
	}
	checkActivationEndpoints(t, dir, s, log)
}
