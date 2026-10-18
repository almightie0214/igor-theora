package gate

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func childArgs(mode string, args ...string) []string {
	return append([]string{os.Args[0], "-test.run=TestHelperProcess", "--", mode}, args...)
}

func TestStopsAtFirstFailure(t *testing.T) {
	dir := t.TempDir()
	trace := filepath.Join(dir, "trace")
	commands := [][]string{childArgs("mark", trace, "first", "0"), childArgs("mark", trace, "second", "7"), childArgs("mark", trace, "third", "0")}
	report, err := Run(context.Background(), dir, commands, Options{})
	if err == nil || report.Passed || len(report.Commands) != 2 || report.Commands[1].ExitCode != 7 {
		t.Fatalf("report=%+v, error=%v", report, err)
	}
	data, err := os.ReadFile(trace)
	if err != nil || string(data) != "first\nsecond\n" {
		t.Fatalf("trace=%q, error=%v", data, err)
	}
}

func TestOutputIsCappedAndMarked(t *testing.T) {
	result, err := RunCommand(context.Background(), t.TempDir(), childArgs("output"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Stdout) != 1<<20 || len(result.Stderr) != 1<<20 || !result.StdoutTruncated || !result.StderrTruncated {
		t.Fatalf("output lengths=%d/%d, truncated=%v/%v", len(result.Stdout), len(result.Stderr), result.StdoutTruncated, result.StderrTruncated)
	}
	if !bytes.Equal(result.Stdout, bytes.Repeat([]byte("o"), 1<<20)) || !bytes.Equal(result.Stderr, bytes.Repeat([]byte("e"), 1<<20)) {
		t.Fatal("captured output differs from its prefix")
	}
}

func TestTimeoutKillsProcessTree(t *testing.T) {
	dir := t.TempDir()
	trace := filepath.Join(dir, "heartbeat")
	result, err := RunCommand(context.Background(), dir, childArgs("tree", trace), Options{Timeout: 2 * time.Second})
	if !errors.Is(err, context.DeadlineExceeded) || result.ExitCode == 0 {
		t.Fatalf("exit=%d, error=%v", result.ExitCode, err)
	}
	assertStopped(t, trace)
}

func assertStopped(t *testing.T, trace string) {
	before, err := os.ReadFile(trace)
	if err != nil || len(before) < 2 {
		t.Fatalf("grandchild did not produce repeated heartbeats: %q, %v", before, err)
	}
	observation := time.NewTimer(250 * time.Millisecond)
	defer observation.Stop()
	<-observation.C
	after, err := os.ReadFile(trace)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("grandchild still writing: before=%d, after=%d, error=%v", len(before), len(after), err)
	}
}

func TestEnvironmentIsFiltered(t *testing.T) {
	t.Setenv("SECRET", "1")
	t.Setenv("THEORA_LIVE", "1")
	t.Setenv("THEORA_BUDGET_FILE", "host-budget")
	result, err := RunCommand(context.Background(), t.TempDir(), childArgs("env"), Options{Env: map[string]string{"SECRET": "override", "GOFLAGS": "-mod=readonly", "goflags": "must-not-override", "LocalAppData": "go-build-cache-root"}})
	if err != nil {
		t.Fatal(err)
	}
	output := string(result.Stdout)
	if !strings.Contains(output, "PATH="+os.Getenv("PATH")+"\n") || !strings.Contains(output, "GOFLAGS=-mod=readonly\n") {
		t.Fatalf("missing allowed environment: %q", output)
	}
	// Windows go derives its default build cache from %LocalAppData%\go-build.
	if !strings.Contains(output, "LocalAppData=go-build-cache-root\n") {
		t.Fatalf("LocalAppData not inherited: %q", output)
	}
	if strings.Contains(output, "SECRET=") || strings.Contains(output, "THEORA_LIVE=") || strings.Contains(output, "THEORA_BUDGET_FILE=") {
		t.Fatalf("unexpected environment: %q", output)
	}
}

func TestBudgetEnvironmentOverride(t *testing.T) {
	t.Setenv("THEORA_BUDGET_FILE", "host-budget")
	result, err := RunCommand(context.Background(), t.TempDir(), childArgs("env"), Options{Env: map[string]string{"THEORA_BUDGET_FILE": "candidate-budget"}})
	if err != nil || !strings.Contains(string(result.Stdout), "THEORA_BUDGET_FILE=candidate-budget\n") {
		t.Fatal(string(result.Stdout), err)
	}
}

func TestInheritedEnvironmentUsesOSNameSemantics(t *testing.T) {
	t.Setenv("GOFLAGS", "canonical")
	t.Setenv("goflags", "lowercase")
	// LookupEnv is case sensitive on Unix and case insensitive on Windows.
	// In neither case may filtering promote an unrelated Unix variable.
	expected := os.Getenv("GOFLAGS")
	result, err := RunCommand(context.Background(), t.TempDir(), childArgs("env"), Options{})
	if err != nil || !strings.Contains(string(result.Stdout), "GOFLAGS="+expected+"\n") {
		t.Fatalf("expected GOFLAGS=%q, output=%q, error=%v", expected, result.Stdout, err)
	}
}

func TestCancelReturnsPromptly(t *testing.T) {
	dir := t.TempDir()
	trace := filepath.Join(dir, "heartbeat")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := RunCommand(ctx, dir, childArgs("tree", trace), Options{})
		finished <- err
	}()
	waitForHeartbeats(t, trace)
	started := time.Now()
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) || time.Since(started) >= 2*time.Second {
			t.Fatalf("cancel took %s, error=%v", time.Since(started), err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancel did not return within two seconds")
	}
	assertStopped(t, trace)
}

func TestGateAddsPackages(t *testing.T) {
	for _, tc := range []struct {
		name, selected string
		all            bool
		want           []string
	}{
		{name: "union", selected: "./z\n./b\n./z\n", want: []string{"./a", "./b", "./z"}},
		{name: "empty_selection", want: []string{"./a", "./b"}},
		{name: "all", all: true, want: []string{"./..."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			report, err := Run(context.Background(), dir, [][]string{affectedArgs("args", "{affected}")}, Options{
				Affected: affectedArgs("select", filepath.Join(dir, "stdin"), tc.selected),
				Packages: []string{"./b", "./a", "./b"}, All: tc.all,
			})
			if err != nil || !report.Passed || !reflect.DeepEqual(report.Affected, tc.want) {
				t.Fatalf("report=%+v err=%v", report, err)
			}
			last := report.Commands[len(report.Commands)-1]
			if string(last.Stdout) != strings.Join(tc.want, "\n") || last.Skipped != "" {
				t.Fatalf("consumed=%+v", last)
			}
		})
	}
}

func waitForHeartbeats(t *testing.T, path string) {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(15 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case <-ticker.C:
			data, err := os.ReadFile(path)
			if err == nil && len(data) >= 2 {
				return
			}
		case <-timeout.C:
			t.Fatal("grandchild never became ready")
		}
	}
}
