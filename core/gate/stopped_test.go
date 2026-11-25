package gate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// stoppedChildren are the child processes a stopped-command check runs; processChild reaches them by name.
var stoppedChildren = map[string]func([]string) error{
	"flood":    func(args []string) error { return floodChild(args[1], args[2]) },
	"units":    func(args []string) error { return unitsChild(args[1]) },
	"hang":     func(args []string) error { return hangChild(args[1]) },
	"unit-env": func([]string) error { fmt.Print(os.Getenv("THEORA_UNIT_FILE")); return nil },
}

func stoppedChild(args []string) error { return stoppedChildren[args[0]](args) }

func hangChild(address string) error {
	conn, err := net.Dial("tcp", address)
	if err != nil {
		return err
	}
	defer conn.Close()
	_, err = io.Copy(io.Discard, conn)
	return err
}

func floodChild(size, address string) error {
	count, err := strconv.Atoi(size)
	if err != nil {
		return err
	}
	chunk := strings.Repeat("a", 64<<10)
	for total := 0; total < count; total += len(chunk) {
		if _, err := fmt.Print(chunk); err != nil {
			return err
		}
	}
	if _, err := fmt.Print(strings.Repeat("z", tailOutput) + "\nok\texample.org/a\t0.1s\n"); err != nil {
		return err
	}
	return hangChild(address)
}

// unitsChild writes interleaved START/END lines to THEORA_UNIT_FILE, then waits until cancelled.
func unitsChild(address string) error {
	path := os.Getenv("THEORA_UNIT_FILE")
	if path == "" {
		return errors.New("THEORA_UNIT_FILE missing")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	for _, line := range []string{"START z", "START a", "START m", "END a", "START b", "END z"} {
		if _, err := fmt.Fprintln(file, line); err != nil {
			file.Close()
			return err
		}
	}
	if err := file.Close(); err != nil {
		return err
	}
	return hangChild(address)
}

// A cancelled command keeps the last 4 KiB of its streams, its definition argv, and pending affected packages.
func checkStoppedPosition(t *testing.T) {
	ctx, cancel := processContext(t)
	defer cancel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()

	tempDir := t.TempDir()
	trace := filepath.Join(t.TempDir(), "selected")
	defArgv := childArgs("flood", strconv.Itoa(maxOutput), listener.Addr().String(), "{affected}")
	seen := make(chan struct{})
	seenOnce := false
	done := make(chan Report, 1)
	go func() {
		report, _ := Run(ctx, t.TempDir(), [][]string{defArgv}, Options{
			TempDir:  tempDir,
			Affected: childArgs("select", trace, "./a\n./b\n"),
			Changes:  []FileChange{{Status: "M", Path: "a/x.go"}},
			Observe: func(p Progress) {
				if p.Result == nil && p.Done == 1 && !seenOnce {
					seenOnce = true
					close(seen)
				}
			},
		})
		done <- report
	}()
	conn, err := listener.Accept()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	defer conn.Close()
	awaitSignal(t, ctx, seen, "flood package line")
	cancel()
	report := <-done
	command := report.Commands[len(report.Commands)-1]
	if len(command.Stdout) != maxOutput || !command.StdoutTruncated {
		t.Fatalf("capture limit changed: %d bytes truncated=%v", len(command.Stdout), command.StdoutTruncated)
	}
	tail := string(command.Tail)
	wantSuffix := "\nok\texample.org/a\t0.1s\n"
	if len(tail) != tailOutput || !strings.HasSuffix(tail, wantSuffix) || !strings.HasPrefix(tail, "z") {
		t.Fatalf("stopped tail = %d bytes prefix=%q suffix=%q", len(tail), tail[:min(16, len(tail))], tail[max(0, len(tail)-32):])
	}
	stopped := StoppedPosition(report)
	if stopped == nil || len(stopped.Commands) != 1 {
		t.Fatalf("stopped position = %+v", stopped)
	}
	got := stopped.Commands[0]
	if !reflect.DeepEqual(got.Argv, defArgv) || got.Tail != tail || got.Seconds <= 0 || !reflect.DeepEqual(got.PendingPackages, []string{"./b"}) {
		t.Fatalf("stopped command = %+v", got)
	}
	t.Run("zero output", checkStoppedZeroOutput)
}

func checkStoppedZeroOutput(t *testing.T) {
	ctx, cancel := processContext(t)
	defer cancel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()

	defArgv := childArgs("hang", listener.Addr().String())
	done := make(chan Report, 1)
	go func() {
		report, _ := Run(ctx, t.TempDir(), [][]string{defArgv}, Options{TempDir: t.TempDir()})
		done <- report
	}()
	conn, err := listener.Accept()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	defer conn.Close()
	cancel()
	stopped := StoppedPosition(<-done)
	if stopped == nil || len(stopped.Commands) != 1 || !reflect.DeepEqual(stopped.Commands[0].Argv, defArgv) || stopped.Commands[0].Tail != "" || len(stopped.Commands[0].Units) != 0 {
		t.Fatalf("zero-output stopped position = %+v", stopped)
	}
}

// The unit file is per command: only the units that started and never ended stay, sorted, and a missing
// file reports none.
func checkStoppedUnits(t *testing.T) {
	ctx, cancel := processContext(t)
	defer cancel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()

	tempDir := t.TempDir()
	done := make(chan Report, 1)
	go func() {
		report, _ := Run(ctx, t.TempDir(), [][]string{childArgs("units", listener.Addr().String())}, Options{TempDir: tempDir})
		done <- report
	}()
	conn, err := listener.Accept()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	defer conn.Close()
	cancel()
	result := (<-done).Commands[0]
	if !reflect.DeepEqual(result.Units, []string{"b", "m"}) {
		t.Fatalf("unfinished units = %v", result.Units)
	}
	if entries, err := os.ReadDir(tempDir); err != nil || len(entries) != 0 {
		t.Fatalf("unit files left behind: %v %v", entries, err)
	}
	finished, err := Run(context.Background(), t.TempDir(), [][]string{childArgs("args", "done")}, Options{TempDir: tempDir})
	if err != nil || len(finished.Commands) != 1 || finished.Commands[0].Tail != nil || finished.Commands[0].Units != nil || StoppedPosition(finished) != nil {
		t.Fatalf("a command that ended kept a stopped position: %+v %v", finished, err)
	}
	t.Run("table", checkUnfinishedUnitsTable)
	t.Run("environment", checkUnitFileEnvironment)
}

func checkUnfinishedUnitsTable(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name, body string
		missing    bool
		want       []string
	}{
		{"missing", "", true, nil},
		{"empty", "", false, nil},
		{"all finished", "START a\nEND a\n", false, nil},
		{"concurrent sorted", "START beta > test 2\r\nSTART alpha > test 1\nEND alpha > test 1\nSTART gamma > test 3\nSTART alpha > test 2\r\n", false, []string{"alpha > test 2", "beta > test 2", "gamma > test 3"}},
		{"malformed ignored", "NOOP x\nSTART \nEND \nSTART keep\n", false, []string{"keep"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, tc.name+".txt")
			if !tc.missing {
				if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if got := unfinishedUnits(path); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("unfinishedUnits(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func checkUnitFileEnvironment(t *testing.T) {
	// THEORA_UNIT_FILE is added per command, never through the environment allowlist or inherited by RunCommand.
	for _, entry := range Environment(map[string]string{"THEORA_UNIT_FILE": "outside"}) {
		if strings.HasPrefix(entry, "THEORA_UNIT_FILE=") {
			t.Fatalf("unit file entered the environment allowlist: %s", entry)
		}
	}
	t.Setenv("THEORA_UNIT_FILE", "host-leak")
	res, err := RunCommand(context.Background(), t.TempDir(), childArgs("unit-env"), Options{})
	if err != nil || string(res.Stdout) != "" {
		t.Fatalf("RunCommand leaked host THEORA_UNIT_FILE: stdout=%q err=%v", res.Stdout, err)
	}
}
