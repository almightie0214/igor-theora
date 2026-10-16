package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
)

type oldControlResult struct {
	code int
	err  error
}

// The request has read contract 0 and is blocked on the console mutex. A new
// parent, with its own Store, then activates before that request can proceed.
func TestExecutionControlTransition(t *testing.T) {
	for _, action := range []string{"start", "until", "stop", "halt"} {
		t.Run(action, func(t *testing.T) {
			log := parentContractEvidence(t)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			project, s := executionTestProject(t)
			setEndpointContract(t, project, 0)
			seedTask(t, s)
			c := newConsoleControl(ctx, project, "127.0.0.1:1", newConsoleSignals())
			launches := 0
			c.executable = func() (string, error) { return "fixture", nil }
			c.start = func(string, []string, string, string) (int, func() error, error) {
				launches++
				return 0, func() error { return nil }, nil
			}
			c.mu.Lock()
			locked := true
			defer func() {
				if locked {
					c.mu.Unlock()
				}
			}()
			target := ""
			if action == "until" {
				target = "g"
			}
			done := make(chan oldControlResult, 1)
			go func() {
				_, code, err := c.runControl(ctx, []byte(fmt.Sprintf(`{"action":%q,"target":%q}`, action, target)), s)
				done <- oldControlResult{code, err}
			}()
			awaitOldControl(t, ctx)
			opts := parentTestOptions("fixture", io.Discard, io.Discard)
			opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
				writeTestFile(t, filepath.Join(project, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
				return 0, nil
			}
			if code, err := runParent(ctx, config.Default(project, ""), []string{"run"}, opts); code != 0 || err != nil {
				t.Fatal(code, err)
			}
			before := projectDBImage(t, project)
			c.mu.Unlock()
			locked = false
			select {
			case result := <-done:
				if result.code != 409 || result.err == nil || !strings.Contains(result.err.Error(), "/execution") {
					t.Fatal("old request crossed activation", result)
				}
			case <-ctx.Done():
				t.Fatal("old request did not finish", ctx.Err())
			}
			if projectDBImage(t, project) != before || launches != 0 {
				t.Fatal("old request wrote or launched after activation", launches)
			}
			if _, err := os.Stat(runtimePath(project, "halt")); !os.IsNotExist(err) {
				t.Fatal("old request emitted halt", err)
			}
			log("%s read contract 0; independent cold parent activated; HTTP 409, no writes/halt/launch", action)
		})
	}
}

func awaitOldControl(t *testing.T, ctx context.Context) {
	stack := make([]byte, 1<<20)
	for {
		for _, trace := range strings.Split(string(stack[:runtime.Stack(stack, true)]), "goroutine ") {
			if strings.Contains(trace, "(*consoleControl).runControl") && strings.Contains(trace, "Mutex).lockSlow") {
				return
			}
		}
		if err := (clock{}).Wait(ctx, time.Millisecond); err != nil {
			t.Fatal("request never reached console mutex after contract read", err)
		}
	}
}

// The opposite ordering must hold the cross-process boundary through launch,
// not merely re-read the contract once under the local console mutex.
func TestExecutionControlSerial(t *testing.T) {
	log := parentContractEvidence(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	project, s := executionTestProject(t)
	setEndpointContract(t, project, 0)
	c := newConsoleControl(ctx, project, "127.0.0.1:1", newConsoleSignals())
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	c.executable = func() (string, error) { return "fixture", nil }
	c.start = func(string, []string, string, string) (int, func() error, error) {
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return 0, func() error { return nil }, nil
	}
	old := make(chan oldControlResult, 1)
	oldFinished, parentFinished := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
		cancel()
		for _, finished := range []<-chan struct{}{oldFinished, parentFinished} {
			select {
			case <-finished:
			case <-time.After(5 * time.Second):
				t.Error("boundary operation did not join")
			}
		}
	}()
	go func() {
		defer close(oldFinished)
		_, code, err := c.runControl(ctx, []byte(`{"action":"start"}`), s)
		old <- oldControlResult{code, err}
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		close(parentFinished)
		t.Fatal(ctx.Err())
	}
	parent := make(chan oldControlResult, 1)
	support := make(chan struct{})
	opts := parentTestOptions("fixture", io.Discard, io.Discard)
	opts.support = func(context.Context, string) (executionSupport, error) {
		close(support)
		return executionSupport{Parent: 1, Child: 1, Activate: true}, nil
	}
	go func() {
		defer close(parentFinished)
		code, err := coldParentControl(ctx, project, []string{"run"}, opts)
		parent <- oldControlResult{code, err}
	}()
	select {
	case <-support:
		t.Fatal("cold parent crossed an in-flight old launch")
	case <-time.After(100 * time.Millisecond):
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil || control.Contract != 0 {
		t.Fatal(control, err)
	}
	close(release)
	for _, done := range []<-chan oldControlResult{old, parent} {
		select {
		case result := <-done:
			if result.err != nil || result.code != 200 && result.code != 0 {
				t.Fatal(result)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	control, err = s.ExecutionControl(ctx)
	if err != nil || control.Contract != 1 {
		t.Fatal(control, err)
	}
	log("old launch completed before independent cold parent support/backup/activation; final contract=1")
}

func executionOrder(t *testing.T, f *executionScene, key string, want int64) int64 {
	ref, err := taskReference(key)
	if err != nil {
		t.Fatal(err)
	}
	state, err := f.store.TaskExecution(context.Background(), ref)
	if err != nil || state.FirstRequestOrder == 0 || want != 0 && state.FirstRequestOrder != want {
		t.Fatal("first request order changed", key, want, state, err)
	}
	return state.FirstRequestOrder
}

func testExecutionDispatch(t *testing.T, f *executionScene) (executionCall, executionCall, int64) {
	order := executionOrder(t, f, "g5/first", 0)
	if later := executionOrder(t, f, "g2/later", 0); later <= order {
		t.Fatal("request priority fixture", order, later)
	}
	calls := make(map[string]executionCall)
	for i := 0; i < 2; i++ {
		select {
		case call := <-f.calls:
			if call.role != "implementer" || call.key != "g5/first" && call.key != "g5/peer" {
				t.Fatal("dispatch ignored request order", call.key, call.role)
			}
			calls[call.key] = call
		case <-time.After(15 * time.Second):
			t.Fatal("requested G5 did not fill both slots")
		}
	}
	if len(calls) != 2 {
		t.Fatal("duplicate dispatch", calls)
	}
	task, err := f.store.Task(context.Background(), graph.TaskRef{GoalID: "g2", ID: "later"})
	if err != nil || task.Attempt != 0 {
		t.Fatal("older registered Goal dispatched ahead of G5", task, err)
	}
	f.finishTask(t, calls["g5/peer"])
	return calls["g5/first"], f.call(t, "g2/later", "implementer"), order
}

func testExecutionSameID(t *testing.T, a, b *executionScene, local executionCall, command func(string, string, string, string)) executionCall {
	command("B", "goal", "start", "g2")
	cancel, done := startComparisonChild(t, b.deps)
	defer stopComparisonChild(t, cancel, done)
	foreign := b.call(t, "g2/later", "implementer")
	ref := graph.TaskRef{GoalID: "g2", ID: "later"}
	before, err := b.store.OpenRuns(context.Background(), ref)
	if err != nil || len(before) != 1 {
		t.Fatal("foreign provider run missing", before, err)
	}
	control, err := b.store.ExecutionControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	command("A", "task", "stop", "g2/later")
	a.status(t, "g2/later", graph.Paused)
	if local.ctx.Err() == nil {
		t.Fatal("local same-ID provider was not canceled")
	}
	checkExecutionForeignRun(t, b, foreign, before[0].ID, control.Generation)
	command("A", "task", "start", "g2/later")
	local = a.call(t, "g2/later", "implementer")
	checkExecutionForeignRun(t, b, foreign, before[0].ID, control.Generation)
	b.finishTask(t, foreign)
	return local
}

// Own the same startup lock as coldParentControl while invoking its real
// support/backup/activation writer. Release stale commands only after the new
// engine has entered a provider, so an unguarded halt targets an active job.
func TestExecutionCommandTransition(t *testing.T) {
	for _, source := range []string{"cli", "telegram"} {
		t.Run(source, func(t *testing.T) {
			log := parentContractEvidence(t)
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			t.Setenv("HOME", t.TempDir())
			t.Setenv("USERPROFILE", t.TempDir())
			t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
			project, s := executionTestProject(t)
			readyConsoleExecution(t, project)
			setEndpointContract(t, project, 0)
			f := newExecutionScene(t, project, s)
			seedExecutionScene(t, f, "g2", []string{"later"}, nil)
			lock, err := lockExecutionControl(ctx, project)
			if err != nil {
				t.Fatal(err)
			}
			locked := true
			defer func() {
				if locked {
					if err := errors.Join(lock.Close(), os.Remove(lock.Name())); err != nil {
						t.Error(err)
					}
				}
			}()
			done := staleExecutionCommand(ctx, source, f)
			t.Cleanup(func() {
				cancel()
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Error("stale command did not finish")
				}
			})
			awaitStaleExecutionCommand(t, ctx, done)
			opts := parentTestOptions("fixture", io.Discard, io.Discard)
			if code, err := writeParentControl(ctx, project, []string{"run", "--start"}, opts); code != 0 || err != nil {
				t.Fatal(code, err)
			}
			childCancel, childDone := startComparisonChild(t, f.deps)
			defer stopComparisonChild(t, childCancel, childDone)
			call := f.call(t, "g2/later", "implementer")
			runs, err := s.OpenRuns(ctx, graph.TaskRef{GoalID: "g2", ID: "later"})
			if err != nil || len(runs) != 1 {
				t.Fatal(runs, err)
			}
			control, err := s.ExecutionControl(ctx)
			if err != nil || control.Contract != 1 {
				t.Fatal(control, err)
			}
			before := projectDBImage(t, project)
			err = errors.Join(lock.Close(), os.Remove(lock.Name()))
			locked = false
			if err != nil {
				t.Fatal(err)
			}
			var result oldCommandResult
			select {
			case result = <-done:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			checkStaleCommand(t, source, result, project, before, log)
			signals := &childSignals{project: project, ctx: ctx, cancel: childCancel}
			signals.check()
			checkExecutionForeignRun(t, f, call, runs[0].ID, control.Generation)
			log("active provider and durable run %d unchanged after child signal check", runs[0].ID)
		})
	}
}

func checkStaleCommand(t *testing.T, source string, result oldCommandResult, project, before string, log func(string, ...any)) {
	_, haltErr := os.Stat(runtimePath(project, "halt"))
	unchanged := projectDBImage(t, project) == before
	log("%s stale contract-0 request after cold activation: code=%d text=%s DB_unchanged=%t halt_absent=%t", source, result.code, result.text, unchanged, os.IsNotExist(haltErr))
	if !unchanged || !os.IsNotExist(haltErr) {
		t.Fatal("stale command changed activated project", haltErr)
	}
	if !strings.Contains(result.text, "제거") || source == "cli" && result.code != 2 {
		t.Fatal("missing removed-command guidance", result)
	}
}

type oldCommandResult struct {
	code int
	text string
}

func staleExecutionCommand(ctx context.Context, source string, f *executionScene) <-chan oldCommandResult {
	done := make(chan oldCommandResult, 1)
	go func() {
		defer close(done)
		if source == "cli" {
			code, err := runControlCommand(ctx, arguments{command: "stop", now: true, nowSet: true, wakeAt: "invalid-test-address"}, f.deps.ProjectPath, io.Discard, 100*time.Millisecond)
			done <- oldCommandResult{code, fmt.Sprint(err)}
			return
		}
		b := newTelegram(ctx, f.deps.ProjectPath, "", "invalid-test-address", newConsoleSignals())
		done <- oldCommandResult{text: b.control(ctx, f.store, "/halt")}
	}()
	return done
}

func awaitStaleExecutionCommand(t *testing.T, ctx context.Context, done <-chan oldCommandResult) {
	stack := make([]byte, 1<<20)
	for {
		for _, trace := range strings.Split(string(stack[:runtime.Stack(stack, true)]), "goroutine ") {
			if strings.Contains(trace, ".controlRun(") && strings.Contains(trace, ".lockExecutionControl(") {
				return
			}
		}
		select {
		case result := <-done:
			t.Fatal("old command did not wait for cold startup", result)
		default:
		}
		if err := (clock{}).Wait(ctx, time.Millisecond); err != nil {
			t.Fatal("command never reached contract boundary after contract-0 read", err)
		}
	}
}

func checkExecutionForeignRun(t *testing.T, f *executionScene, call executionCall, id, generation int64) {
	ref := graph.TaskRef{GoalID: "g2", ID: "later"}
	runs, err := f.store.OpenRuns(context.Background(), ref)
	if call.ctx.Err() != nil || err != nil || len(runs) != 1 || runs[0].ID != id {
		t.Fatal("other project same-ID run changed", call.ctx.Err(), runs, err)
	}
	task, err := f.store.Task(context.Background(), ref)
	if err != nil || task.Status != graph.Running || task.Attempt != 1 {
		t.Fatal(task, err)
	}
	control, err := f.store.ExecutionControl(context.Background())
	if err != nil || control.Generation != generation {
		t.Fatal("foreign control changed", control, err)
	}
	state, err := f.store.TaskExecution(context.Background(), ref)
	if err != nil || !state.Selected {
		t.Fatal("foreign selection changed", state, err)
	}
}
