package gate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 3 && os.Args[1] == "-test.run=^$" && os.Args[2] == "--" {
		if err := processChild(os.Args[3:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(99)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}
func childArgs(mode string, args ...string) []string {
	return append([]string{os.Args[0], "-test.run=^$", "--", mode}, args...)
}
func processChild(args []string) error {
	switch args[0] {
	case "mark":
		return markChild(args)
	case "select":
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		if err := os.WriteFile(args[1], data, 0600); err != nil {
			return err
		}
		fmt.Print(args[2])
	case "args":
		fmt.Print(strings.Join(args[1:], "\n"))
	case "fail":
		fmt.Print("selector failed\n")
		fmt.Fprint(os.Stderr, "selector stderr\n")
		os.Exit(7)
	case "tree", "open-tree", "hold-tree":
		return treeChild(args[0], args[1])
	case "connected":
		conn, err := net.Dial("tcp", args[1])
		if err != nil {
			return err
		}
		defer conn.Close()
		_, err = io.Copy(io.Discard, conn)
		return err
	case "delay":
		duration, err := time.ParseDuration(args[1])
		if err != nil {
			return err
		}
		timer := time.NewTimer(duration)
		defer timer.Stop()
		<-timer.C
	case "output":
		fmt.Print(strings.Repeat("o", 2<<20))
		fmt.Fprint(os.Stderr, strings.Repeat("e", 2<<20))
	default:
		return fmt.Errorf("unknown child %q", args[0])
	}
	return nil
}

// treeChild runs one launcher step: tree waits for the grandchild, open-tree
// starts it and exits, and hold-tree keeps running until its group ends it.
func treeChild(mode, address string) error {
	argv := childArgs("connected", address)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if mode == "tree" {
		return cmd.Run()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if mode == "hold-tree" {
		<-make(chan struct{})
	}
	return nil
}

func markChild(args []string) error {
	f, err := os.OpenFile(args[1], os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(f, args[2])
	closed := f.Close()
	if err != nil || closed != nil {
		return errors.Join(err, closed)
	}
	code, err := strconv.Atoi(args[3])
	if err != nil {
		return err
	}
	os.Exit(code)
	return nil
}

func TestGateCommands(t *testing.T) {
	for _, exit := range []int{0, 7} {
		t.Run(strconv.Itoa(exit), func(t *testing.T) {
			dir := t.TempDir()
			text := "spaces ; $(literal) && |"
			commands := [][]string{childArgs("mark", "trace", text, "0"), childArgs("mark", "trace", "second", strconv.Itoa(exit)), childArgs("mark", "trace", "third", "0")}
			report, err := Run(context.Background(), dir, commands, Options{})
			want := text + "\nsecond\nthird\n"
			count := 3
			if exit != 0 {
				want = text + "\nsecond\n"
				count = 2
			}
			if (err != nil) != (exit != 0) || report.Passed != (exit == 0) || len(report.Commands) != count {
				t.Fatalf("report=%+v err=%v", report, err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "trace"))
			if err != nil || string(data) != want {
				t.Fatalf("trace=%q err=%v", data, err)
			}
			if !reflect.DeepEqual(report.Commands[0].Argv, commands[0]) {
				t.Fatal("argv changed")
			}
		})
	}
	for _, tc := range []struct {
		argv []string
		opts Options
	}{{nil, Options{}}, {[]string{""}, Options{}}, {[]string{filepath.Join(t.TempDir(), "absent")}, Options{}}, {childArgs("args"), Options{Timeout: -1}}, {childArgs("args"), Options{OutputLimit: -1}}} {
		result, err := RunCommand(context.Background(), t.TempDir(), tc.argv, tc.opts)
		if err == nil || result.ExitCode != -1 {
			t.Fatalf("invalid command: %+v %v", result, err)
		}
	}
}

func TestGateAffected(t *testing.T) {
	for _, tc := range []struct {
		name, selected       string
		fail, truncated, all bool
	}{
		{name: "expanded", selected: "./one\r\n\n./two\n"},
		{name: "empty"}, {name: "failed", fail: true}, {name: "truncated", selected: strings.Repeat("x", 64), truncated: true},
		{name: "all", all: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			trace := filepath.Join(dir, "stdin")
			selector := childArgs("select", trace, tc.selected)
			if tc.fail {
				selector = childArgs("fail")
			}
			opts := Options{Affected: selector, ChangedFiles: []string{"old.go", "new.go"}, All: tc.all}
			if tc.truncated {
				opts.OutputLimit = 8
			}
			command := childArgs("args", "before", "{affected}", "after")
			report, err := Run(context.Background(), dir, [][]string{command}, opts)
			if tc.fail || tc.truncated {
				if err == nil || report.Passed || len(report.Commands) != 1 {
					t.Fatalf("report=%+v err=%v", report, err)
				}
				if tc.truncated && !report.Commands[0].StdoutTruncated {
					t.Fatal("missing truncation")
				}
				return
			}
			if err != nil || !report.Passed {
				t.Fatalf("report=%+v err=%v", report, err)
			}
			checkAffectedResult(t, report, trace, tc.selected, tc.all)
		})
	}
	report, err := Run(context.Background(), t.TempDir(), [][]string{{"not-started", "{affected}"}}, Options{})
	if err == nil || len(report.Commands) != 0 {
		t.Fatalf("missing selector: %+v %v", report, err)
	}
}

func checkAffectedResult(t *testing.T, report Report, trace, selected string, all bool) {
	last := report.Commands[len(report.Commands)-1]
	if all {
		if string(last.Stdout) != "before\n./...\nafter" {
			t.Fatal(string(last.Stdout))
		}
		return
	}
	data, err := os.ReadFile(trace)
	if err != nil || string(data) != "old.go\nnew.go\n" {
		t.Fatalf("stdin=%q err=%v", data, err)
	}
	if selected == "" {
		if last.Skipped != "no affected packages" {
			t.Fatal(last)
		}
		return
	}
	if !reflect.DeepEqual(report.Affected, []string{"./one", "./two"}) || string(last.Stdout) != "before\n./one\n./two\nafter" {
		t.Fatal(report)
	}
}

func TestGateProcess(t *testing.T) {
	for _, mode := range []string{"cancel", "deadline", "open-output"} {
		t.Run(mode, func(t *testing.T) { checkProcessTree(t, mode) })
	}
	t.Run("desktop", checkDesktopStop)
	t.Run("whole list deadline", func(t *testing.T) {
		dir := t.TempDir()
		report, err := Run(context.Background(), dir, [][]string{childArgs("delay", "500ms"), childArgs("delay", "2s"), childArgs("mark", "never", "bad", "0")}, Options{Timeout: 2500 * time.Millisecond})
		if !errors.Is(err, context.DeadlineExceeded) || report.Passed || len(report.Commands) != 2 || report.Commands[0].ExitCode != 0 || report.Commands[1].ExitCode == 0 {
			t.Fatalf("report=%+v err=%v", report, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "never")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("ran after deadline", err)
		}
	})
}

func checkDesktopStop(t *testing.T) {
	checkDesktopGrandchild(t, "open-tree", nil)
	// A launcher that is still running when stop is called proves the launcher is
	// collected: only a Wait reports its killed exit status.
	checkDesktopGrandchild(t, "hold-tree", errLauncherKilled)
}

// errLauncherKilled stands for any exit error; the launcher's own status is a
// platform detail, but a nil return would mean Wait never saw it.
var errLauncherKilled = errors.New("launcher not collected")

func checkDesktopGrandchild(t *testing.T, mode string, wantExit error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The child starts a grandchild and returns at once, the way a browser
	// launcher hands its window to another process and exits.
	argv := childArgs(mode, listener.Addr().String())
	stop, err := StartDesktop(ctx, argv[0], argv[1:])
	if err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if deadline, ok := t.Deadline(); ok {
		if err := conn.SetReadDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}
	// stop owns the group and the launcher's collection: the grandchild outlives
	// its parent, so only the group termination can end it.
	if err := stop(); (err != nil) != (wantExit != nil) {
		t.Fatalf("%s: stop = %v; want exit error %v", mode, err, wantExit != nil)
	}
	checkDisconnected(t, conn)
	// The handle is released after the launcher is collected, so a context that
	// ends now must not reach a freed group.
	cancel()
	if err := stop(); err != nil {
		t.Fatalf("%s: second stop = %v; want nothing", mode, err)
	}
}

func checkProcessTree(t *testing.T, mode string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if deadline, ok := t.Deadline(); ok {
		var stop context.CancelFunc
		ctx, stop = context.WithDeadline(ctx, deadline)
		defer stop()
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	child := "tree"
	opts := Options{}
	if mode == "deadline" {
		opts.Timeout = 2 * time.Second
	}
	if mode == "open-output" {
		child = "open-tree"
	}
	done := make(chan error, 1)
	go func() {
		_, err := RunCommand(ctx, t.TempDir(), childArgs(child, listener.Addr().String()), opts)
		done <- err
	}()
	conn, err := listener.Accept()
	if err != nil {
		cancel()
		<-done
		t.Fatal(err)
	}
	defer conn.Close()
	if deadline, ok := t.Deadline(); ok {
		if err := conn.SetReadDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}
	if mode == "cancel" {
		cancel()
	}
	err = <-done
	want := error(context.Canceled)
	if mode == "deadline" {
		want = context.DeadlineExceeded
	}
	if mode == "open-output" {
		want = exec.ErrWaitDelay
	}
	if !errors.Is(err, want) {
		t.Fatalf("mode=%s err=%v want=%v", mode, err, want)
	}
	checkDisconnected(t, conn)
}

func checkDisconnected(t *testing.T, conn net.Conn) {
	// EOF or a non-timeout network failure means the descendant's socket was
	// disconnected, not merely that its parent exited. A live descendant stays
	// in io.Copy and holds the socket until this test's deadline.
	data, err := io.ReadAll(conn)
	if err != nil {
		var network net.Error
		if !errors.As(err, &network) || network.Timeout() {
			t.Fatalf("descendant socket did not disconnect: %v", err)
		}
	}
	if len(data) != 0 {
		t.Fatalf("unexpected descendant data %q", data)
	}
}

func checkOutputCapture(t *testing.T) {
	result, err := RunCommand(context.Background(), t.TempDir(), childArgs("output"), Options{OutputLimit: 17})
	if err != nil || !bytes.Equal(result.Stdout, bytes.Repeat([]byte("o"), 17)) || !bytes.Equal(result.Stderr, bytes.Repeat([]byte("e"), 17)) || !result.StdoutTruncated || !result.StderrTruncated {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
