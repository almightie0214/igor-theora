package gate

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestGateDescendantOutputOpen(t *testing.T) {
	for _, delay := range []time.Duration{0, 2 * time.Second} {
		dir := t.TempDir()
		trace := filepath.Join(dir, "heartbeat")
		opts := Options{All: true, Affected: []string{"unused"}}
		if delay > 0 {
			opts.Observe = func(p Progress) {
				if p.Result == nil && p.Done == 1 {
					time.Sleep(delay)
				}
			}
		}
		report, err := Run(context.Background(), dir, [][]string{childArgs("open-tree", trace, "{affected}"), childArgs("mark", "never", "bad", "0")}, opts)
		if !errors.Is(err, exec.ErrWaitDelay) || report.Passed || len(report.Commands) != 1 || report.Commands[0].ExitCode != 0 {
			t.Fatalf("delay=%s report=%+v err=%v", delay, report, err)
		}
		if string(report.Commands[0].Stdout) != "ok\tprobe\t0.001s\n" || string(report.Commands[0].Stderr) != "probe stderr\n" {
			t.Fatalf("lost descendant case output: %+v", report.Commands[0])
		}
		if _, err := os.Stat(filepath.Join(dir, "never")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("command ran after open output failure: %v", err)
		}
		assertStopped(t, trace)
	}
}

func TestSuccessfulCommandsUseDirectoryAndLiteralArguments(t *testing.T) {
	dir := t.TempDir()
	text := "spaces ; $(literal) && |"
	argv := childArgs("mark", "trace", text, "0")
	report, err := Run(context.Background(), dir, [][]string{argv, childArgs("mark", "trace", "next", "0")}, Options{})
	if err != nil || !report.Passed || len(report.Commands) != 2 {
		t.Fatalf("report=%+v, error=%v", report, err)
	}
	result := report.Commands[0]
	if !reflect.DeepEqual(result.Argv, argv) || result.ExitCode != 0 || result.Duration <= 0 {
		t.Fatalf("result=%+v", result)
	}
	argv[0] = "changed"
	if result.Argv[0] == argv[0] {
		t.Fatal("result argv aliases caller input")
	}
	data, err := os.ReadFile(filepath.Join(dir, "trace"))
	if err != nil || string(data) != text+"\nnext\n" {
		t.Fatalf("trace=%q, error=%v", data, err)
	}
}

func TestInvalidCommandInputs(t *testing.T) {
	for _, tc := range []struct {
		name string
		argv []string
		opts Options
	}{
		{"empty", nil, Options{}},
		{"empty executable", []string{""}, Options{}},
		{"missing executable", []string{filepath.Join(t.TempDir(), "absent")}, Options{}},
		{"negative timeout", childArgs("env"), Options{Timeout: -1}},
		{"negative limit", childArgs("env"), Options{OutputLimit: -1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := RunCommand(context.Background(), t.TempDir(), tc.argv, tc.opts)
			if err == nil || result.ExitCode != -1 {
				t.Fatalf("exit=%d, error=%v", result.ExitCode, err)
			}
		})
	}
}

func TestExitErrorAndCanceledContext(t *testing.T) {
	dir := t.TempDir()
	_, err := RunCommand(context.Background(), dir, childArgs("mark", "trace", "exit", "3"), Options{})
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("expected exit 3, got %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := RunCommand(ctx, dir, childArgs("mark", "never", "bad", "0"), Options{})
	if !errors.Is(err, context.Canceled) || result.ExitCode != -1 {
		t.Fatalf("exit=%d, error=%v", result.ExitCode, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "never")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled command was launched: %v", err)
	}
}

func TestOutputLimitOptions(t *testing.T) {
	for _, limit := range []int{17, 64 << 10, 4 << 20} {
		result, err := RunCommand(context.Background(), t.TempDir(), childArgs("output"), Options{OutputLimit: limit})
		if err != nil || len(result.Stdout) != min(limit, 1<<20) || len(result.Stderr) != min(limit, 1<<20) || !result.StdoutTruncated || !result.StderrTruncated {
			t.Fatalf("limit=%d, output=%d/%d, error=%v", limit, len(result.Stdout), len(result.Stderr), err)
		}
	}
	for _, count := range []int{0, 16, 17, 18} {
		out := cappedOutput{limit: 17}
		n, err := out.Write(make([]byte, count))
		if err != nil || n != count || len(out.data) != min(count, 17) || out.truncated != (count > 17) {
			t.Fatalf("count=%d, output=%+v, n=%d, error=%v", count, out, n, err)
		}
	}
}

func TestTimeoutAppliesToWholeList(t *testing.T) {
	for _, tc := range []struct {
		name        string
		delay       string
		secondDelay string
		timeout     time.Duration
	}{
		// Leave startup margin for the first command under gate load.
		{"startup margin", "50ms", "3s", time.Second},
		// A shared 2.5s deadline cuts off the second command (500ms + 2s
		// plus startup time). A fresh timeout per command lets it finish
		// and the third command creates never, failing the assertions.
		{"shared deadline", "500ms", "2s", 2500 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			commands := [][]string{childArgs("delay", tc.delay), childArgs("delay", tc.secondDelay), childArgs("mark", "never", "bad", "0")}
			report, err := Run(context.Background(), dir, commands, Options{Timeout: tc.timeout})
			if !errors.Is(err, context.DeadlineExceeded) || report.Passed || len(report.Commands) != 2 {
				t.Fatalf("report=%+v, error=%v", report, err)
			}
			if report.Commands[0].ExitCode != 0 || report.Commands[1].ExitCode == 0 {
				t.Fatalf("expected first command to succeed and second to time out: %+v", report.Commands)
			}
			if _, err := os.Stat(filepath.Join(dir, "never")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("command ran after timeout: %v", err)
			}
		})
	}
}
