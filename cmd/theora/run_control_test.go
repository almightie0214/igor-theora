package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestExecutionCommandScopes(t *testing.T) {
	log := consoleExecutionEvidence(t)
	a, sa, b, sb, _, _, _ := consoleExecutionFixture(t)
	wake := readyConsoleExecution(t, a)
	readyConsoleExecution(t, b)
	goal, err := sa.Goal(context.Background(), "g")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		keys []string
	}{
		{[]string{"start", "other"}, []string{"other/a"}},
		{[]string{"start", "g/b"}, []string{"g/a", "g/b", "other/a"}},
		{[]string{"stop", "g/b"}, []string{"g/a", "other/a"}},
		{[]string{"stop", "g"}, []string{"other/a"}},
		{[]string{"start", "g"}, []string{"g/a", "g/b", "other/a"}},
		{[]string{"stop"}, nil},
		{[]string{"start"}, []string{"g/a", "g/b", "other/a"}},
		{[]string{"goal", "stop", "g"}, []string{"other/a"}},
		{[]string{"goal", "start", fmt.Sprintf("G-%d", goal.Seq)}, []string{"g/a", "g/b", "other/a"}},
		{[]string{"stop"}, nil},
		{[]string{"start", "g/a"}, []string{"g/a"}},
	} {
		code, out, stderr := invoke(t, a, tc.args...)
		log("CLI %q: exit=%d stdout=%q stderr=%q", tc.args, code, out, stderr)
		if code != 0 || stderr != "" || !strings.Contains(out, "명령 세대") {
			t.Fatal(code, out, stderr)
		}
		selectedConsoleExecution(t, sa, tc.keys...)
		selectedConsoleExecution(t, sb)
		awaitSignal(t, wake)
	}
	before, err := sa.ExecutionControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"start", "g", "extra"}, {"stop", "g", "extra"}, {"start", "g/"}, {"stop", "g/a/x"}, {"stop", "G"}, {"stop", ""}, {"start", "missing"}, {"stop", "g/missing"}, {"start", "g/done"}, {"stop", "closed"}, {"start", "theora-compare-test"}} {
		code, out, stderr := invoke(t, a, args...)
		log("rejected CLI %q: exit=%d stdout=%q stderr=%q", args, code, out, stderr)
		if code == 0 || out != "" || stderr == "" {
			t.Fatal(args, code, out, stderr)
		}
		selectedConsoleExecution(t, sa, "g/a")
	}
	after, err := sa.ExecutionControl(context.Background())
	if err != nil || before != after {
		t.Fatal(before, after, err)
	}
	runConsoleExecutionProvider(t, a, sa, log)
}

func TestExecutionRemovedCommands(t *testing.T) {
	log := consoleExecutionEvidence(t)
	a, sa, _, sb, _, _, _ := consoleExecutionFixture(t)
	readyConsoleExecution(t, a)
	before, err := sa.ExecutionControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"run", "--until", "g"}, {"run", "--until=g/a"}, {"stop", "--now"}, {"stop", "g/a", "--now=false"}} {
		code, out, stderr := invoke(t, a, args...)
		log("removed CLI %q: exit=%d stdout=%q stderr=%q", args, code, out, stderr)
		if code != 2 || out != "" || !strings.Contains(stderr, "제거") {
			t.Fatal(args, code, out, stderr)
		}
	}
	b := newTelegram(context.Background(), a, "", "http://unused.invalid", newConsoleSignals())
	text := b.control(context.Background(), sa, "/halt")
	log("Telegram /halt: %s", text)
	if !strings.Contains(text, "제거") {
		t.Fatal(text)
	}
	after, err := sa.ExecutionControl(context.Background())
	if err != nil || before != after {
		t.Fatal(before, after, err)
	}
	selectedConsoleExecution(t, sa)
	selectedConsoleExecution(t, sb)
	if _, err := os.Stat(runtimePath(a, "halt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("removed command wrote halt", err)
	}
}

func TestExecutionComparisonCommands(t *testing.T) {
	a, sa, _, _, _, _, _ := consoleExecutionFixture(t)
	ctx := context.Background()
	for _, action := range []string{"start", "start", "stop", "stop"} {
		code, out, stderr := invoke(t, a, "goal", action, "theora-compare-test")
		if code != 0 || stderr != "" || !strings.Contains(out, "theora-compare-test") {
			t.Fatal(code, out, stderr)
		}
		state, err := sa.TaskExecution(ctx, graph.TaskRef{GoalID: "theora-compare-test", ID: "arm"})
		if err != nil || state.Selected != (action == "start") {
			t.Fatal(state, err)
		}
	}
	selectedConsoleExecution(t, sa)
}

func TestRunControlCommands(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	wake, accepted := quotaListener(t)
	ctx := context.Background()
	for _, tc := range []struct {
		args []string
		want store.RunControl
		line string
	}{
		{[]string{"start"}, store.RunControl{Mode: store.ControlRunning}, "실행 상태: 실행 중\n"},
		{[]string{"start", "g/t"}, store.RunControl{Mode: store.ControlUntil, Target: "g/t"}, "실행 상태: 여기까지 실행 중 (g/t)\n"},
		{[]string{"stop"}, store.RunControl{Mode: store.ControlDraining}, "실행 상태: 종료 중\n"},
		{[]string{"stop"}, store.RunControl{Mode: store.ControlDraining}, "실행 상태: 종료 중\n"},
		{[]string{"start", "g"}, store.RunControl{Mode: store.ControlUntil, Target: "g"}, "실행 상태: 여기까지 실행 중 (g)\n"},
		{[]string{"start"}, store.RunControl{Mode: store.ControlRunning}, "실행 상태: 실행 중\n"},
	} {
		var out, stderr bytes.Buffer
		code := execute(ctx, tc.args, dir, &out, &stderr, wake)
		if code != 0 || out.String() != tc.line {
			t.Fatal(tc.args, code, out.String(), stderr.String())
		}
		got, err := s.RunControl(ctx)
		if err != nil || got != tc.want {
			t.Fatal(got, err, tc.want)
		}
		awaitSignal(t, accepted)
	}
	checkRunControlNow(t, dir, s, wake, accepted)
}

func checkRunControlNow(t *testing.T, dir string, s *store.Store, wake string, accepted <-chan struct{}) {
	ctx := context.Background()
	a, err := parseArguments([]string{"stop", "--now"}, dir)
	if err != nil || !a.now {
		t.Fatal(a, err)
	}
	a.wakeAt = wake
	var out bytes.Buffer
	code, err := runControlCommand(ctx, a, dir, &out, time.Millisecond)
	if code != 1 || err == nil || !strings.Contains(err.Error(), fmt.Sprintf("긴급종료가 아직 끝나지 않았습니다 (자식 pid %d)", os.Getpid())) || out.Len() != 0 {
		t.Fatal(code, err, out.String())
	}
	got, err := s.RunControl(ctx)
	if err != nil || got != (store.RunControl{Mode: store.ControlStopped}) {
		t.Fatal(got, err)
	}
	if _, err := os.Stat(runtimePath(dir, "halt")); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, accepted)
	// stop is idempotent when already stopped; it must not restart work.
	if result, err := controlRun(ctx, s, dir, wake, "stop", ""); err != nil || result.Control.Mode != store.ControlStopped {
		t.Fatal(result, err)
	}
	awaitSignal(t, accepted)
}

func TestRunControlCommandErrors(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	ctx := context.Background()
	wake, accepted := quotaListener(t)
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"start"}, 1}, {[]string{"stop"}, 1}, {[]string{"stop", "--now"}, 1},
		{[]string{"start", "g", "t"}, 2}, {[]string{"stop", "g"}, 2},
		{[]string{"start", "g/"}, 2}, {[]string{"start", "g/t/x"}, 2},
		{[]string{"start", "--now"}, 2}, {[]string{"status", "--now"}, 2},
	} {
		var out, stderr bytes.Buffer
		if code := execute(ctx, tc.args, dir, &out, &stderr, wake); code != tc.code || out.Len() != 0 {
			t.Fatal(tc.args, code, out.String(), stderr.String())
		}
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	for _, target := range []string{"missing", "g/missing"} {
		var out, stderr bytes.Buffer
		if code := execute(ctx, []string{"start", target}, dir, &out, &stderr, wake); code != 1 || !strings.Contains(stderr.String(), store.ErrControlTargetUnknown.Error()) {
			t.Fatal(target, code, stderr.String())
		}
	}
	if _, err := s.CloseGoal(ctx, "g", "finished", "human"); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := execute(ctx, []string{"start", "g/t"}, dir, &out, &stderr, wake); code != 1 || !strings.Contains(stderr.String(), store.ErrControlTargetDone.Error()) {
		t.Fatal(code, stderr.String())
	}
	got, err := s.RunControl(ctx)
	if err != nil || got != (store.RunControl{Mode: store.ControlRunning}) {
		t.Fatal(got, err)
	}
	select {
	case <-accepted:
		t.Fatal("rejected command sent wake")
	default:
	}
}

func TestRunControlHaltWriteFailure(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	if err := os.MkdirAll(runtimePath(dir, "halt"), 0700); err != nil {
		t.Fatal(err)
	}
	wake, accepted := quotaListener(t)
	if _, err := controlRun(context.Background(), s, dir, wake, "halt", ""); err == nil {
		t.Fatal("halt file write succeeded over a directory")
	}
	got, err := s.RunControl(context.Background())
	if err != nil || got.Mode != store.ControlStopped {
		t.Fatal(got, err)
	}
	select {
	case <-accepted:
		t.Fatal("failed halt sent wake")
	default:
	}
}

func TestRunControlHaltCompletes(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	// Keep another actual pid alive without sleeping or using host services.
	binary := buildChild(t, `package main
import("fmt";"io";"os")
func main(){fmt.Println("ready");io.Copy(io.Discard,os.Stdin)}`)
	cmd := exec.Command(binary)
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		input.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}()
	reader := bufio.NewScanner(output)
	if !reader.Scan() || reader.Text() != "ready" {
		t.Fatal("pid fixture did not start", reader.Err())
	}
	lock := filepath.Join(dir, ".theora", "data", "run.lock")
	writeTestFile(t, lock, fmt.Sprint(os.Getpid()))
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	type observedControl struct {
		c    store.RunControl
		halt bool
		err  error
	}
	observed := make(chan observedControl, 1)
	go port.serve(func() {
		c, err := s.RunControl(context.Background())
		_, fileErr := os.Stat(runtimePath(dir, "halt"))
		writeErr := os.WriteFile(lock, []byte(fmt.Sprint(cmd.Process.Pid)), 0600)
		observed <- observedControl{c, fileErr == nil, errors.Join(err, fileErr, writeErr)}
	})
	defer port.close()
	var out bytes.Buffer
	code, err := runControlCommand(context.Background(), arguments{command: "stop", now: true, wakeAt: port.listener.Addr().String()}, dir, &out, 5*time.Second)
	if code != 0 || err != nil || out.String() != "실행 상태: 정지\n" {
		t.Fatal(code, err, out.String())
	}
	seen := <-observed
	if seen.err != nil || !seen.halt || seen.c != (store.RunControl{Mode: store.ControlStopped}) {
		t.Fatal(seen)
	}
}

func TestControlHaltWait(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ctx := context.Background()
	if _, err := s.SetRunControl(ctx, store.RunControl{Mode: store.ControlStopped}, nil); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, ".theora", "data", "run.lock")
	writeTestFile(t, lock, fmt.Sprint(os.Getpid()))
	// A different live child plus stopped control satisfies the completion rule.
	if err := waitControlHalt(ctx, s, dir, os.Getpid()+1, time.Second); err != nil {
		t.Fatal(err)
	}
	// A changed pid alone does not suffice when control changed back to running.
	if _, err := s.SetRunControl(ctx, store.RunControl{Mode: store.ControlRunning}, nil); err != nil {
		t.Fatal(err)
	}
	if err := waitControlHalt(ctx, s, dir, os.Getpid()+1, time.Millisecond); err == nil {
		t.Fatal("completed with running control")
	}
	if _, err := s.SetRunControl(ctx, store.RunControl{Mode: store.ControlStopped}, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := writeParentState(dir, parentState{PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	if err := waitControlHalt(ctx, s, dir, os.Getpid()+1, time.Millisecond); err == nil {
		t.Fatal("completed while restarting")
	}
	if err := clearParentPID(dir); err != nil {
		t.Fatal(err)
	}
	if err := waitControlHalt(ctx, s, dir, os.Getpid()+1, time.Millisecond); err == nil {
		t.Fatal("completed with engine off")
	}
}

func TestStatusShowsRunControl(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	for _, tc := range []struct {
		c    store.RunControl
		line string
	}{
		{store.RunControl{Mode: store.ControlStopped}, "실행 상태: 정지"},
		{store.RunControl{Mode: store.ControlRunning}, "실행 상태: 실행 중"},
		{store.RunControl{Mode: store.ControlDraining}, "실행 상태: 종료 중"},
		{store.RunControl{Mode: store.ControlUntil, Target: "g/t"}, "실행 상태: 여기까지 실행 중 (g/t)"},
	} {
		if tc.c.Mode == store.ControlUntil {
			seedTask(t, s)
		}
		if _, err := s.SetRunControl(context.Background(), tc.c, nil); err != nil {
			t.Fatal(err)
		}
		var out, stderr bytes.Buffer
		if code := execute(context.Background(), []string{"status"}, dir, &out, &stderr, testWakeAddress(t)); code != 0 || !strings.HasPrefix(out.String(), tc.line+"\n") {
			t.Fatal(code, out.String(), stderr.String())
		}
	}
	if err := statusOutput(context.Background(), s, nil, failingControlWriter{}); err == nil {
		t.Fatal("status ignored output error")
	}
}

type failingControlWriter struct{}

func (failingControlWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestRunControlClosedStore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	if _, err := controlRun(context.Background(), s, dir, testWakeAddress(t), "start", ""); err == nil || errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
