package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func parentContractEvidence(t *testing.T) func(string, ...any) {
	path := filepath.Join("..", "..", ".theora", "evidence", "parent-contract", t.Name()+".txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(file, "%s; %s/%s %s; temporary projects; injected launches or fixture executables; no external provider; no fixed ports\n", t.Name(), runtime.GOOS, runtime.GOARCH, runtime.Version())
	t.Cleanup(func() {
		fmt.Fprintf(file, "failed=%t\n", t.Failed())
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	return func(format string, args ...any) { t.Logf(format, args...); fmt.Fprintf(file, format+"\n", args...) }
}

func TestExecutionParentContract(t *testing.T) {
	log := parentContractEvidence(t)
	ctx := context.Background()
	dir, s := executionTestProject(t)
	setEndpointContract(t, dir, 0)
	seedTask(t, s)
	writeTestFile(t, runtimePath(dir, "next"), "child activation intent is not a manual start")
	old := parentState{PID: os.Getpid()}
	if err := writeParentState(dir, old); err != nil {
		t.Fatal(err)
	}
	// The old parent's replacement has no authority to reset or activate, even
	// when the replacement code itself understands the new contract.
	for i := 0; i < 2; i++ {
		if err := checkChildExecution(ctx, dir); err != nil {
			t.Fatal(err)
		}
		if code, err := runChild(ctx, dir, &engine.ErrRestartInto{Binary: runtimePath(dir, "new.exe")}); code != 3 || err != nil {
			t.Fatal(code, err)
		}
		control, err := s.ExecutionControl(ctx)
		if err != nil || control.Contract != 0 {
			t.Fatal(control, err)
		}
	}
	log("old parent automatic child replacements: contract=0")
	// A new parent is still preparation-only: it ignores next and does not
	// turn old work or a child's persisted intent into a project-wide start.
	opts := parentTestOptions("prepared", io.Discard, io.Discard)
	calls := 0
	opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
		calls++
		c, err := s.ExecutionControl(ctx)
		ctl, readErr := s.RunControl(ctx)
		if err != nil || readErr != nil || c.Contract != 0 || ctl.Mode != store.ControlStopped {
			t.Fatal(c, ctl, err, readErr)
		}
		return 0, nil
	}
	if code, err := runParent(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts); code != 0 || err != nil || calls != 1 {
		t.Fatal(code, err, calls)
	}
	log("prepared new parent cold start: contract=0, control=stopped, launches=%d, activation-ready=%t", calls, executionActivationReady)
	if executionActivationReady {
		t.Fatal("preparation must not enable activation")
	}
	t.Run("supporting parent required for active contract", testExecutionSupportingParent)
}

func testExecutionSupportingParent(t *testing.T) {
	ctx := context.Background()
	dir, _ := executionTestProject(t)
	old := parentState{PID: os.Getpid()}
	opts := parentTestOptions("supporting", io.Discard, io.Discard)
	// An active DB is a test fixture, not an operational 0 -> 1 transition.
	if err := writeParentState(dir, old); err != nil {
		t.Fatal(err)
	}
	if err := checkChildExecution(ctx, dir); err == nil {
		t.Fatal("contract-1 child accepted an old parent")
	}
	cfg := config.Default(dir, "")
	code, err := startRun(ctx, cfg, arguments{child: true}, io.Discard, io.Discard, opts.logger, nil)
	if code != 1 || err == nil || !strings.Contains(err.Error(), "requires a supported running parent") {
		t.Fatal("child startup bypassed parent check", code, err)
	}
	code, err = runCommand(ctx, cfg, arguments{child: true}, io.Discard, io.Discard, opts.logger)
	if code != 1 || err == nil || !strings.Contains(err.Error(), "requires a supported running parent") {
		t.Fatal("child command bypassed parent check", code, err)
	}
	calls := 0
	opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
		calls++
		if err := checkChildExecution(ctx, dir); err != nil {
			t.Fatal(err)
		}
		return 0, nil
	}
	if code, err := runParent(ctx, config.Default(dir, ""), []string{"run"}, opts); code != 0 || err != nil || calls != 1 {
		t.Fatal(code, err, calls)
	}
	t.Log("contract-1 fixture: old parent refused; supporting cold parent admitted child")
}

func TestExecutionFallbackVersion(t *testing.T) {
	log := parentContractEvidence(t)
	for _, failure := range []string{"initial", "replacement", "fallback", "probe error"} {
		t.Run(failure, func(t *testing.T) {
			dir, _ := executionTestProject(t)
			first, next := runtimePath(dir, "first.exe"), runtimePath(dir, "next.exe")
			writeTestFile(t, next, "fake executable")
			writeTestFile(t, runtimePath(dir, "next"), next)
			opts := parentTestOptions(first, io.Discard, io.Discard)
			var launched, probed []string
			opts.support = func(_ context.Context, path string) (executionSupport, error) {
				probed = append(probed, path)
				if failure == "probe error" {
					return executionSupport{}, fmt.Errorf("unreadable support information")
				}
				child := 1
				if failure == "initial" || failure == "replacement" && path == next || failure == "fallback" && len(launched) == 2 {
					child = 0
				}
				return executionSupport{Parent: 1, Child: child}, nil
			}
			opts.launch = func(path string, _ []string, _ parentOptions, _ *childStderr) (int, error) {
				launched = append(launched, path)
				if len(launched) == 1 {
					return 3, nil
				}
				if len(launched) > 2 {
					t.Fatal("unsupported fallback launched", path)
				}
				return 1, fmt.Errorf("new child failed")
			}
			code, err := runParent(context.Background(), config.Default(dir, ""), []string{"run"}, opts)
			want := map[string]int{"initial": 0, "replacement": 1, "fallback": 2, "probe error": 0}[failure]
			if code != 1 || err == nil || len(launched) != want {
				t.Fatal(code, err, launched, probed)
			}
			log("%s: launched=%d, probes=%d, refused=%v", failure, len(launched), len(probed), err)
		})
	}
}

func TestExecutionColdStart(t *testing.T) {
	log := parentContractEvidence(t)
	for _, flags := range [][]string{nil, {"--start"}, {"--until", "g/t"}, {"--until", "g"}} {
		t.Run(fmt.Sprint(flags), func(t *testing.T) {
			dir, s := executionTestProject(t)
			ctx := context.Background()
			if err := s.AddGoal(ctx, graph.Goal{ID: "other", Title: "other", Spec: "other"}, []graph.Task{{GoalID: "other", ID: "t", Title: "other", Spec: "other", Status: graph.ReadyStatus, Touches: []string{"other"}}}, nil); err != nil {
				t.Fatal(err)
			}
			// Earlier registration is not part of an explicit Goal/Task start.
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

func TestExecutionBinarySupport(t *testing.T) {
	log := parentContractEvidence(t)
	dir, _ := executionTestProject(t)
	binary := runtimePath(dir, "theora.exe")
	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build actual CLI: %v\n%s", err, output)
	}
	support, err := readExecutionSupport(context.Background(), binary)
	if err != nil || support != (executionSupport{Parent: 1, Child: 1, Activate: false}) {
		t.Fatal(support, err)
	}
	var output bytes.Buffer
	if code := execute(context.Background(), []string{executionContractCommand}, dir, &output, io.Discard, ""); code != 0 {
		t.Fatal(code)
	}
	var decoded executionSupport
	if err := json.Unmarshal(output.Bytes(), &decoded); err != nil || !reflect.DeepEqual(decoded, support) {
		t.Fatal(decoded, support, err)
	}
	log("real executable capability probe: %s", strings.TrimSpace(output.String()))
}

func TestExecutionUnsupportedBinary(t *testing.T) {
	log := parentContractEvidence(t)
	dir, s := executionTestProject(t)
	ctx := context.Background()
	if _, err := s.SetExecutionAutoStart(ctx, true, 0); err != nil {
		t.Fatal(err)
	}
	path, binary := runtimePath(dir, "old.go"), runtimePath(dir, "old.exe")
	report, launched := runtimePath(dir, "support.json"), runtimePath(dir, "launched")
	writeTestFile(t, path, fmt.Sprintf(`package main
import("os")
func main(){if len(os.Args)==2 && os.Args[1]==%q { data,_:=os.ReadFile(%q);os.Stdout.Write(data);return };os.WriteFile(%q,[]byte("launched"),0600)}`, executionContractCommand, report, launched))
	if output, err := exec.Command("go", "build", "-o", binary, path).CombinedOutput(); err != nil {
		t.Fatalf("build old fixture: %v %s", err, output)
	}
	for _, data := range []string{`{"parent":1,"child":0,"activate":false}`, `{}`, `not JSON`} {
		writeTestFile(t, report, data)
		opts := parentTestOptions(binary, io.Discard, io.Discard)
		opts.support = nil // Exercise the actual executable query, not a fake answer.
		code, err := runParent(ctx, config.Default(dir, ""), []string{"run"}, opts)
		if code != 1 || err == nil {
			t.Fatal(code, err)
		}
		if _, err := os.Stat(launched); !os.IsNotExist(err) {
			t.Fatal("old binary executed work", err)
		}
		control, readErr := s.ExecutionControl(ctx)
		if readErr != nil || !control.AutoStart || control.Generation != 1 {
			t.Fatal("unsupported binary changed intent", control, readErr)
		}
		log("real binary report=%s: refused before work/reset: %v", data, err)
	}
}

func TestExecutionColdStartRejectsLiveChild(t *testing.T) {
	dir, s := executionTestProject(t)
	ctx := context.Background()
	if _, err := s.SetExecutionAutoStart(ctx, true, 0); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	opts := parentTestOptions("unused", io.Discard, io.Discard)
	opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
		t.Fatal("launched over a live child")
		return 0, nil
	}
	if code, err := runParent(ctx, config.Default(dir, ""), []string{"run"}, opts); code != 1 || err == nil {
		t.Fatal(code, err)
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil || !control.AutoStart || control.Generation != 1 {
		t.Fatal("live execution intent changed", control, err)
	}
}
