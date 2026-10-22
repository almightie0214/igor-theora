package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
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
			writeTestFile(t, runtimePath(dir, "child.exe")+".revision", strings.Repeat("a", 40)+"\n")
			opts.skipSupport = func(context.Context, string) error { return nil }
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

func caseReplacementStartup(t *testing.T) {
	t.Setenv("THEORA_REBUILD_SKIP", "inherited-must-not-leak")
	for _, mode := range []string{"ordinary", "added-column", "contract-zero", "write-error", "unsupported-return"} {
		t.Run(mode, func(t *testing.T) { checkReplacementStartup(t, mode) })
	}
}

func checkReplacementStartup(t *testing.T, mode string) {
	ctx := contractContext(t)
	dir, s := executionTestProject(t)
	if mode == "contract-zero" {
		setEndpointContract(t, dir, 0)
	}
	if mode == "write-error" {
		projectionSQL(t, dir, `CREATE TRIGGER fail_startup_goal BEFORE INSERT ON goals BEGIN SELECT RAISE(ABORT,'startup Goal write error'); END`)
	}
	head := strings.Repeat("a", 40)
	old, next, later := "requesting", runtimePath(dir, "next.exe"), runtimePath(dir, "later.exe")
	for _, path := range []string{next, later} {
		writeTestFile(t, path, "fake binary")
		writeTestFile(t, path+".revision", head+"\nwrong stat\n")
	}
	writeTestFile(t, later+".revision", strings.Repeat("b", 64)+"\nwrong stat\n")
	var logs bytes.Buffer
	opts := parentTestOptions(old, io.Discard, &logs)
	opts.skipSupport = func(context.Context, string) error { return nil }
	calls := 0
	opts.support = func(_ context.Context, binary string) (executionSupport, error) {
		child := 1
		if mode == "unsupported-return" && calls >= 2 && binary == old {
			child = 0
		}
		return executionSupport{Parent: 1, Child: child}, nil
	}
	opts.launch = func(binary string, _ []string, launch parentOptions, tail *childStderr) (int, error) {
		step := calls
		calls++
		checkChildLaunchEnv(t, launch.childEnv, []string{"", "", head, head, "", head, ""}[step])
		wantBinary := []string{old, next, old, old, next, old, later}[step]
		if binary != wantBinary || len(tail.data) != 0 {
			t.Fatalf("launch %d: binary=%s want=%s stderr=%q", step, binary, wantBinary, tail.data)
		}
		switch step {
		case 0:
			fmt.Fprint(tail, "earlier-launch-only")
			return runChild(ctx, dir, &engine.ErrRestartInto{Binary: next})
		case 1:
			if mode == "added-column" {
				projectionSQL(t, dir, "ALTER TABLE goals ADD COLUMN extra_startup TEXT")
			}
			fmt.Fprint(tail, "excluded-prefix"+strings.Repeat("x", 8190)+"\n!")
			return 1, errors.New("startup failed")
		case 2:
			checkStartupGoal(t, ctx, s, head, next, mode)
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
			return runChild(ctx, dir, &engine.ErrRestartInto{Binary: next})
		case 4:
			return 2, errors.New("same head failed again")
		case 5:
			checkStartupDuplicate(t, ctx, s, head, mode)
			return runChild(ctx, dir, &engine.ErrRestartInto{Binary: later})
		default:
			return 0, nil
		}
	}
	code, err := superviseChildren(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts)
	if mode == "unsupported-return" {
		if code != 1 || err == nil || !strings.Contains(err.Error(), "database requires 1") || calls != 2 {
			t.Fatal(code, err, calls)
		}
		return
	}
	if code != 0 || err != nil || calls != 7 {
		t.Fatal(code, err, calls, logs.String())
	}
	if !strings.Contains(logs.String(), "WARN") {
		t.Fatal("missing return warning", logs.String())
	}
	switch mode {
	case "write-error", "contract-zero":
		if !strings.Contains(logs.String(), "register replacement startup Goal") {
			t.Fatal("missing registration warning", logs.String())
		}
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
	if err != nil || state.Selected != (mode != "contract-zero") {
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
	for _, mode := range []string{"missing", "short", "nonhex", "unsupported"} {
		t.Run(mode, func(t *testing.T) {
			ctx := contractContext(t)
			dir, s := executionTestProject(t)
			head := strings.Repeat("c", 40)
			next := runtimePath(dir, "candidate.exe")
			writeTestFile(t, next, "fake binary")
			sidecar := map[string]string{"short": "abcd\n", "nonhex": strings.Repeat("z", 40) + "\n", "unsupported": head + "\n"}[mode]
			if sidecar != "" {
				writeTestFile(t, next+".revision", sidecar)
			}
			var logs bytes.Buffer
			opts := parentTestOptions("requesting", io.Discard, &logs)
			probes, calls := 0, 0
			opts.skipSupport = func(context.Context, string) error {
				probes++
				if mode == "unsupported" && probes == 1 {
					return errors.New("exit 2: unknown command")
				}
				return nil
			}
			opts.launch = func(binary string, _ []string, launch parentOptions, _ *childStderr) (int, error) {
				calls++
				if calls > 3 {
					t.Fatal("replacement did not converge")
				}
				wantSkip := ""
				if calls == 2 && mode == "unsupported" {
					wantSkip = head
				}
				checkChildLaunchEnv(t, launch.childEnv, wantSkip)
				if calls < 3 && binary != "requesting" || calls == 3 && binary != next {
					t.Fatal(calls, binary)
				}
				if calls == 2 {
					goals, err := s.Goals(ctx)
					if err != nil || len(goals) != 0 || !strings.Contains(logs.String(), "WARN") {
						t.Fatal(goals, err, logs.String())
					}
					writeTestFile(t, next+".revision", head+"\nstat deliberately wrong\n")
				}
				if calls == 3 {
					return 0, nil
				}
				return runChild(ctx, dir, &engine.ErrRestartInto{Binary: next})
			}
			code, err := superviseChildren(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts)
			if code != 0 || err != nil || calls != 3 {
				t.Fatal(code, err, calls)
			}
		})
	}
}

func caseReplacementWire(t *testing.T) {
	for _, command := range []string{executionContractCommand, "__rebuild-skip"} {
		var out, stderr bytes.Buffer
		code := execute(contractContext(t), []string{command}, filepath.Join(t.TempDir(), "no-project"), &out, &stderr, "")
		want := "1\n"
		if command == executionContractCommand {
			want = "{\"parent\":1,\"child\":1,\"activate\":true}\n"
		}
		if code != 0 || out.String() != want || stderr.Len() != 0 {
			t.Fatal(command, code, out.String(), stderr.String())
		}
		if command == executionContractCommand {
			var old struct {
				Parent   int  `json:"parent"`
				Child    int  `json:"child"`
				Activate bool `json:"activate"`
			}
			decoder := json.NewDecoder(&out)
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&old); err != nil || old.Parent != 1 || old.Child != 1 || !old.Activate {
				t.Fatal(old, err)
			}
		}
	}
}
