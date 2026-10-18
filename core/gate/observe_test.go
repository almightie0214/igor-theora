package gate

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestGateObserveSlowExit(t *testing.T) {
	var reports []Report
	for _, delay := range []time.Duration{0, 2 * time.Second} {
		dir := t.TempDir()
		marker := filepath.Join(dir, "exit")
		calls := 0
		opts := Options{All: true, Affected: []string{"unused"}, Observe: func(p Progress) {
			if p.Result == nil && p.Done == 1 {
				calls++
				// The child exits only after this callback enters. Only the
				// package callback waits longer than the unchanged WaitDelay.
				if err := os.WriteFile(marker, nil, 0600); err != nil {
					t.Error(err)
				}
				time.Sleep(delay)
			}
		}}
		report, err := Run(context.Background(), dir, [][]string{childArgs("observe", marker, "exit", "{affected}")}, opts)
		result := report.Commands[0]
		t.Logf("delay=%s passed=%v exit=%d stdout=%q stderr=%q ErrWaitDelay=%v err=%v", delay, report.Passed, result.ExitCode, result.Stdout, result.Stderr, errors.Is(err, exec.ErrWaitDelay), err)
		if err != nil || !report.Passed || result.ExitCode != 0 || calls != 1 {
			t.Fatalf("calls=%d report=%+v err=%v", calls, report, err)
		}
		if string(result.Stdout) != "ok\tprobe\t0.001s\n" || string(result.Stderr) != "probe stderr\n" {
			t.Fatalf("output=%+v", result)
		}
		report.Commands[0].Duration = 0
		// The synchronization paths differ, not the command semantics.
		report.Commands[0].Argv = nil
		reports = append(reports, report)
	}
	if !reflect.DeepEqual(reports[0], reports[1]) {
		t.Fatalf("slow observer changed report: %+v", reports)
	}
}

func TestGateObserveOrderAndFinal(t *testing.T) {
	for _, mode := range []string{"progress", "large", "empty", "start-error", "select-error"} {
		t.Run(mode, func(t *testing.T) { checkObserveOrder(t, mode) })
	}
}

func checkObserveOrder(t *testing.T, mode string) {
	dir := t.TempDir()
	commands, opts := observeInputs(dir, mode)
	var mu sync.Mutex
	var calls []Progress
	active, returned := false, false
	opts.Observe = func(p Progress) {
		mu.Lock()
		if active || returned {
			t.Error("concurrent callback or callback after return")
		}
		active = true
		mu.Unlock()
		// Let stdout produce the whole burst while a callback is in flight.
		time.Sleep(10 * time.Millisecond)
		mu.Lock()
		calls = append(calls, p)
		active = false
		mu.Unlock()
	}
	report, err := Run(context.Background(), dir, commands, opts)
	mu.Lock()
	returned = true
	atReturn := append([]Progress(nil), calls...)
	if active {
		t.Error("returned during callback")
	}
	mu.Unlock()
	wantError := mode == "start-error" || mode == "select-error"
	if (err != nil) != wantError || report.Passed == wantError {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	assertObserveCalls(t, atReturn, commands, opts, mode)
	assertObserveOrder(t, atReturn, report)
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	if len(calls) != len(atReturn) {
		t.Error("additional calls after return")
	}
	mu.Unlock()
	opts.Observe = nil
	plain, plainErr := Run(context.Background(), dir, commands, opts)
	for i := range report.Commands {
		report.Commands[i].Duration, plain.Commands[i].Duration = 0, 0
	}
	if !reflect.DeepEqual(report, plain) || (plainErr != nil) != wantError {
		t.Fatalf("nil observer changed report: %+v %v", plain, plainErr)
	}
}

func assertObserveOrder(t *testing.T, calls []Progress, report Report) {
	index := 0
	for i, result := range report.Commands {
		if index >= len(calls) || calls[index].Step != i+1 || calls[index].Done != 0 || calls[index].Result != nil {
			t.Fatalf("missing start for command %d: %+v", i+1, calls)
		}
		index++
		done := 0
		for index < len(calls) && calls[index].Result == nil {
			done++
			if calls[index].Step != i+1 || calls[index].Done != done {
				t.Fatalf("out of order package: %+v", calls[index])
			}
			index++
		}
		if index >= len(calls) || calls[index].Step != i+1 || !reflect.DeepEqual(calls[index].Result, &result) {
			t.Fatalf("missing or out of order Result for command %d: %+v", i+1, calls)
		}
		index++
	}
	if index != len(calls) {
		t.Fatalf("extra calls: %+v", calls[index:])
	}
}

func TestGateObserveSlowFailures(t *testing.T) {
	for _, mode := range []string{"nonzero", "timeout", "cancel"} {
		t.Run(mode, func(t *testing.T) { checkSlowFailure(t, mode) })
	}
}

func checkSlowFailure(t *testing.T, mode string) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "continue")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls, results := 0, 0
	opts := Options{All: true, Affected: []string{"unused"}}
	if mode == "timeout" {
		opts.Timeout = time.Second
	}
	opts.Observe = func(p Progress) {
		if p.Result != nil {
			results++
		} else if p.Done == 1 {
			calls++
			if err := os.WriteFile(marker, nil, 0600); err != nil {
				t.Error(err)
			}
			if mode == "cancel" {
				cancel()
			}
			time.Sleep(2 * time.Second)
		}
	}
	childMode := "delay"
	if mode == "nonzero" {
		childMode = mode
	}
	report, err := Run(ctx, dir, [][]string{childArgs("observe", marker, childMode, "{affected}"), childArgs("mark", "never", "bad", "0")}, opts)
	if err == nil || report.Passed || len(report.Commands) != 1 || calls != 1 || results != 1 {
		t.Fatalf("calls=%d results=%d report=%+v err=%v", calls, results, report, err)
	}
	assertSlowFailureResult(t, mode, report.Commands[0], err)
	if _, err := os.Stat(filepath.Join(dir, "never")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("command ran after failure: %v", err)
	}
}

func assertSlowFailureResult(t *testing.T, mode string, result CommandResult, err error) {
	switch mode {
	case "nonzero":
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 7 || result.ExitCode != 7 {
			t.Fatalf("nonzero: %+v %v", result, err)
		}
	case "timeout":
		if !errors.Is(err, context.DeadlineExceeded) || result.ExitCode == 0 {
			t.Fatalf("timeout: %+v %v", result, err)
		}
	case "cancel":
		if !errors.Is(err, context.Canceled) || result.ExitCode == 0 {
			t.Fatalf("cancel: %+v %v", result, err)
		}
	}
	if string(result.Stdout) != "ok\tprobe\t0.001s\n" || string(result.Stderr) != "probe stderr\n" {
		t.Fatalf("lost failure output: %+v", result)
	}
}

func TestGateObserveProgress(t *testing.T) {
	for _, mode := range []string{"progress", "large", "empty", "all", "start-error", "select-error"} {
		t.Run(mode, func(t *testing.T) { checkGateObserve(t, mode) })
	}
}

func observeInputs(dir, mode string) ([][]string, Options) {
	selection := "./a\n./b\n./c\n"
	commands := [][]string{affectedArgs("args", "build"), affectedArgs("progress", "{affected}")}
	opts := Options{}
	switch mode {
	case "large":
		commands[1] = affectedArgs("large", "{affected}")
	case "empty":
		selection = ""
	case "all":
		opts.All = true
	case "start-error":
		commands[1] = []string{filepath.Join(dir, "missing"), "{affected}"}
	}
	opts.Affected = affectedArgs("select", filepath.Join(dir, "input"), selection)
	if mode == "select-error" {
		opts.Affected = affectedArgs("fail")
	}
	return commands, opts
}

func checkGateObserve(t *testing.T, mode string) {
	dir := t.TempDir()
	commands, opts := observeInputs(dir, mode)
	var calls []Progress
	var results []CommandResult
	opts.Observe = func(p Progress) {
		calls = append(calls, p)
		if p.Result != nil {
			results = append(results, *p.Result)
		}
	}
	report, err := Run(context.Background(), dir, commands, opts)
	wantError := mode == "start-error" || mode == "select-error"
	if (err != nil) != wantError || report.Passed == wantError {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if !reflect.DeepEqual(results, report.Commands) {
		t.Fatalf("results=%+v report=%+v", results, report.Commands)
	}
	assertObserveCalls(t, calls, commands, opts, mode)
	assertObserveReport(t, report, mode)
	// Durations vary, but observation must not change the report or error.
	opts.Observe = nil
	plain, plainErr := Run(context.Background(), dir, commands, opts)
	for i := range report.Commands {
		report.Commands[i].Duration = 0
		plain.Commands[i].Duration = 0
	}
	if !reflect.DeepEqual(report, plain) || (plainErr != nil) != wantError {
		t.Fatalf("nil observer changed report: %+v %v", plain, plainErr)
	}
}

func assertObserveCalls(t *testing.T, calls []Progress, commands [][]string, opts Options, mode string) {
	var starts, lines []Progress
	for _, p := range calls {
		if p.Steps != 3 {
			t.Fatalf("steps=%+v", p)
		}
		if p.Result != nil {
			continue
		}
		if p.Done == 0 {
			starts = append(starts, p)
		} else {
			lines = append(lines, p)
		}
	}
	wantArgv := append([][]string{opts.Affected}, commands...)
	if mode == "all" {
		wantArgv = commands
	}
	if mode == "select-error" {
		wantArgv = wantArgv[:1]
	}
	if len(starts) != len(wantArgv) {
		t.Fatalf("starts=%+v want=%v", starts, wantArgv)
	}
	for i, p := range starts {
		if p.Step != i+1 || !reflect.DeepEqual(p.Argv, wantArgv[i]) {
			t.Fatalf("start=%+v want argv=%v", p, wantArgv[i])
		}
	}
	assertPackageProgress(t, lines, commands[1], mode)
}

func assertPackageProgress(t *testing.T, lines []Progress, argv []string, mode string) {
	switch mode {
	case "empty", "start-error", "select-error":
		if len(lines) != 0 {
			t.Fatalf("unexpected package results: %+v", lines)
		}
		return
	}
	if len(lines) != 3 {
		t.Fatalf("package calls=%+v", lines)
	}
	packages, step := 3, 3
	next := []string{"./b", "./c", ""}
	if mode == "all" {
		packages, step = 0, 2
		next = []string{"", "", ""}
	}
	for i, p := range lines {
		want := Progress{Step: step, Steps: 3, Argv: argv, Packages: packages, Done: i + 1, Failed: []int{0, 1, 1}[i], Next: next[i]}
		if !reflect.DeepEqual(p, want) {
			t.Fatalf("progress=%+v want=%+v", p, want)
		}
	}
}

func assertObserveReport(t *testing.T, report Report, mode string) {
	switch mode {
	case "large":
		if !report.Commands[2].StdoutTruncated {
			t.Fatal("large output not truncated")
		}
	case "empty":
		if report.Commands[2].Skipped != "no affected packages" {
			t.Fatal("not skipped")
		}
	case "start-error":
		if report.Commands[2].ExitCode != -1 {
			t.Fatal("not start failure")
		}
	case "select-error":
		if len(report.Commands) != 1 || report.Commands[0].ExitCode != 7 {
			t.Fatalf("selector failure=%+v", report)
		}
	}
}

func TestGateObserveStreamsBeforeExit(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "continue")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	progress := make(chan Progress, 1)
	finished := make(chan error, 1)
	opts := Options{Affected: affectedArgs("select", filepath.Join(dir, "input"), "./a\n./b\n./c\n"), Observe: func(p Progress) {
		if p.Result == nil && p.Done == 1 {
			progress <- p
		}
	}}
	go func() {
		_, err := Run(ctx, dir, [][]string{affectedArgs("stream", marker, "{affected}")}, opts)
		finished <- err
	}()
	select {
	case p := <-progress:
		if p.Done != 1 || p.Next != "./b" {
			t.Fatalf("progress=%+v", p)
		}
	case err := <-finished:
		t.Fatalf("returned before progress: %v", err)
	case <-ctx.Done():
		t.Fatal("no streaming progress before exit")
	}
	select {
	case err := <-finished:
		t.Fatalf("returned before release: %v", err)
	default:
	}
	if err := os.WriteFile(marker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
