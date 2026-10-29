package gate

import (
	"bytes"
	"context"
	"encoding/json"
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
	case "killed":
		return killChild()
	case "pipe":
		return pipeChild()
	case "background":
		data, err := os.ReadFile("input")
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stdout, "%s:%s:%s", data, os.Getenv("TMPDIR"), os.Getenv("SECRET"))
		fmt.Fprint(os.Stderr, ":stderr")
	case "select":
		return selectChild(args[1], args[2])
	case "regression":
		return regressionChild()
	case "args":
		fmt.Print(strings.Join(args[1:], "\n"))
	case "fail":
		fmt.Print("selector failed\n")
		fmt.Fprint(os.Stderr, "selector stderr\n")
		os.Exit(7)
	case "tree", "open-tree", "hold-tree", "pipe-tree", "hold-pipe":
		return treeChild(args[0], args[1])
	case "connected", "pipe-connected":
		return connectedChild(args[0], args[1])
	case "delay":
		return delayChild(args[1])
	case "idle", "environment":
		return taskChild(args)
	case "output":
		fmt.Print(strings.Repeat("o", 2<<20))
		fmt.Fprint(os.Stderr, strings.Repeat("e", 2<<20))
	default:
		return fmt.Errorf("unknown child %q", args[0])
	}
	return nil
}

func selectChild(trace, selected string) error {
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	if err := os.WriteFile(trace, data, 0600); err != nil {
		return err
	}
	fmt.Print(selected)
	return nil
}

func regressionChild() error {
	data, err := os.ReadFile("input")
	if err != nil {
		return err
	}
	fmt.Print(string(data))
	if string(data) == "base" {
		os.Exit(7)
	}
	return nil
}

func delayChild(value string) error {
	duration, err := time.ParseDuration(value)
	if err != nil {
		return err
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	<-timer.C
	return nil
}

func killChild() error {
	process, err := os.FindProcess(os.Getpid())
	if err != nil {
		return err
	}
	return process.Kill()
}

func treeChild(mode, address string) error {
	child := "connected"
	if mode == "pipe-tree" || mode == "hold-pipe" {
		child = "pipe-connected"
	}
	argv := childArgs(child, address)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if mode == "tree" {
		return cmd.Run()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if mode == "hold-pipe" {
		return cmd.Wait()
	}
	if mode == "hold-tree" {
		<-make(chan struct{})
	}
	return nil
}

func pipeChild() error {
	data, err := os.ReadFile("input")
	if err != nil {
		return err
	}
	for {
		var message string
		_, err = fmt.Fscan(os.Stdin, &message)
		if errors.Is(err, io.EOF) {
			_, err = fmt.Fprint(os.Stderr, "stderr")
			return err
		}
		if err != nil {
			return err
		}
		if _, err = fmt.Fprintf(os.Stdout, "%s|%s|%s|%s|%s\n", data, os.Getenv("PIPE_VALUE"), os.Getenv("SECRET"), os.Getenv("PARENT_ONLY"), message); err != nil {
			return err
		}
	}
}

func connectedChild(mode, address string) error {
	conn, err := net.Dial("tcp", address)
	if err != nil {
		return err
	}
	defer conn.Close()
	if mode == "pipe-connected" {
		var value string
		if _, err := fmt.Fscan(os.Stdin, &value); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(os.Stdout, value); err != nil {
			return err
		}
	}
	_, err = io.Copy(io.Discard, conn)
	return err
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
	t.Run("expected exit", checkCommandExpectations)
	t.Run("command directories", checkCommandDirectories)
	t.Run("literal checks", checkLiteralChecks)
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
	}{{nil, Options{}}, {[]string{""}, Options{}}, {[]string{filepath.Join(t.TempDir(), "absent")}, Options{}}, {childArgs("args"), Options{Timeout: -1}}, {childArgs("args"), Options{IdleTimeout: -1}}, {childArgs("args"), Options{OutputLimit: -1}}} {
		result, err := RunCommand(context.Background(), t.TempDir(), tc.argv, tc.opts)
		if err == nil || result.ExitCode != -1 {
			t.Fatalf("invalid command: %+v %v", result, err)
		}
	}
}

func checkLiteralChecks(t *testing.T) {
	argv := childArgs("args", "{affected}")
	report, err := Run(context.Background(), t.TempDir(), [][]string{argv}, Options{
		Affected: childArgs("fail"), CommandOptions: []CommandOptions{{LiteralArgs: true}},
	})
	if err != nil || !report.Passed || len(report.Commands) != 1 {
		t.Fatalf("literal check report=%+v err=%v", report, err)
	}
	if got := string(report.Commands[0].Stdout); got != "{affected}" {
		t.Fatalf("literal argv changed: %q", got)
	}
}

func checkCommandDirectories(t *testing.T) {
	base, candidate := t.TempDir(), t.TempDir()
	for dir, text := range map[string]string{base: "base", candidate: "candidate"} {
		if err := os.WriteFile(filepath.Join(dir, "input"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	commands := [][]string{childArgs("regression"), childArgs("regression"), childArgs("args", "{affected}"), childArgs("mark", "trace", "check", "0")}
	opts := Options{
		Affected: childArgs("select", "selected", "./chosen\n"), ChangedFiles: []string{"changed.go"},
		CommandOptions: []CommandOptions{{Dir: base, Label: "[base]", ExpectFailure: true}, {Label: "[candidate]"}},
	}
	opts.Plan = func(selected []string) ([][]string, []string) {
		if !reflect.DeepEqual(selected, []string{"./chosen"}) {
			t.Errorf("selected=%q", selected)
		}
		return commands, nil
	}
	report, err := Run(context.Background(), candidate, commands, opts)
	if err != nil || !report.Passed || len(report.Commands) != 5 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	for i, want := range []string{"./chosen\n", "base", "candidate", "./chosen"} {
		if string(report.Commands[i].Stdout) != want {
			t.Fatalf("command %d output=%q, want %q", i, report.Commands[i].Stdout, want)
		}
	}
	if report.Commands[1].Label != "[base]" || report.Commands[1].ExitCode != 7 || report.Commands[2].Label != "[candidate]" {
		t.Fatalf("wrong pair results: %+v", report)
	}
	for name, want := range map[string]string{"selected": "changed.go\n", "trace": "check\n"} {
		data, err := os.ReadFile(filepath.Join(candidate, name))
		if err != nil || string(data) != want {
			t.Fatalf("candidate %s=%q err=%v", name, data, err)
		}
		if _, err := os.Stat(filepath.Join(base, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("base %s unexpectedly written: %v", name, err)
		}
	}
}

func checkCommandExpectations(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		wantError  string
	}{
		{"nonzero", "fail", ""},
		{"process terminated", "killed", ""},
		{"zero", "args", "regression check passes without fix"},
		{"start error", "absent", "execute"},
		{"cancel", "args", "context canceled"},
		{"timeout", "delay", "context deadline exceeded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			argv := childArgs(tc.mode, "1m")
			if tc.mode == "absent" {
				argv = []string{filepath.Join(t.TempDir(), "absent")}
			}
			if tc.name == "cancel" {
				cancel()
			}
			var observed []CommandResult
			opts := Options{CommandOptions: []CommandOptions{{Label: "[base]", ExpectFailure: true}}, Observe: func(p Progress) {
				if p.Result != nil {
					observed = append(observed, *p.Result)
				}
			}}
			if tc.mode == "delay" {
				opts.Timeout = time.Millisecond
			}
			report, err := Run(ctx, t.TempDir(), [][]string{argv, childArgs("args", "next")}, opts)
			if (err != nil) != (tc.wantError != "") || (err != nil && !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatalf("report=%+v err=%v, want %q", report, err, tc.wantError)
			}
			checkExpectedReport(t, report, observed, tc.wantError == "")
			if tc.mode == "fail" && report.Commands[0].ExitCode != 7 {
				t.Fatal("exit code changed", report.Commands[0])
			}
		})
	}
}

func TestGateAffected(t *testing.T) {
	t.Run("planned commands", checkAffectedPlan)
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
			command := childArgs("args", "before", "{affected}", "after")
			planned := 0
			opts := Options{Affected: selector, ChangedFiles: []string{"old.go", "new.go"}, All: tc.all, CommandOptions: []CommandOptions{{Label: "[candidate]"}}}
			opts.Plan = func(selected []string) ([][]string, []string) {
				planned++
				if tc.all {
					return [][]string{command}, []string{"./ignored-plan"}
				}
				return [][]string{command}, nil
			}
			if tc.all {
				opts.Packages = []string{"./ignored"}
			}
			if tc.truncated {
				opts.OutputLimit = 8
			}
			report, err := Run(context.Background(), dir, [][]string{command}, opts)
			if tc.fail || tc.truncated {
				if err == nil || report.Passed || len(report.Commands) != 1 || planned != 0 {
					t.Fatalf("report=%+v err=%v plan calls=%d", report, err, planned)
				}
				if tc.truncated && !report.Commands[0].StdoutTruncated {
					t.Fatal("missing truncation")
				}
				return
			}
			if err != nil || !report.Passed || planned != 1 {
				t.Fatalf("report=%+v err=%v plan calls=%d", report, err, planned)
			}
			checkAffectedResult(t, report, trace, tc.selected, tc.all)
		})
	}
	report, err := Run(context.Background(), t.TempDir(), [][]string{{"not-started", "{affected}"}}, Options{})
	if err == nil || len(report.Commands) != 0 {
		t.Fatalf("missing selector: %+v %v", report, err)
	}
}

func checkAffectedPlan(t *testing.T) {
	for _, selected := range []string{"./b\n./a\n", "unknown\n"} {
		t.Run(strings.TrimSpace(selected), func(t *testing.T) {
			commands := [][]string{childArgs("args", "{affected}"), childArgs("args", "literal", "{affected}")}
			var observed []CommandResult
			var last Progress
			calls := 0
			opts := Options{
				Affected: childArgs("select", "selected", selected), Packages: []string{"./b", "./c", "./b"},
				CommandOptions: []CommandOptions{{Label: "[candidate]"}, {LiteralArgs: true}},
				Observe: func(p Progress) {
					last = p
					if p.Result != nil {
						observed = append(observed, *p.Result)
					}
				},
				Plan: func(packages []string) ([][]string, []string) {
					calls++
					if strings.Contains(selected, "unknown") {
						return commands, nil
					}
					if !reflect.DeepEqual(packages, []string{"./a", "./b", "./c"}) {
						t.Errorf("selected plus Packages=%q", packages)
					}
					return commands[:1], []string{"./d", "./c", "./d"}
				},
			}
			report, err := Run(context.Background(), t.TempDir(), commands, opts)
			want, count := []string{"./a", "./b", "./c", "./d"}, 2
			if strings.Contains(selected, "unknown") {
				want, count = []string{"./b", "./c", "unknown"}, 3
			}
			if err != nil || !report.Passed || calls != 1 || len(report.Commands) != count {
				t.Fatalf("report=%+v err=%v plan calls=%d", report, err, calls)
			}
			if !reflect.DeepEqual(report.Affected, want) || string(report.Commands[1].Stdout) != strings.Join(want, "\n") {
				t.Fatalf("affected=%q command output=%q want=%q", report.Affected, report.Commands[1].Stdout, want)
			}
			if report.Commands[1].Label != "[candidate]" || !reflect.DeepEqual(observed, report.Commands) || last.Step != count || last.Steps != count {
				t.Fatalf("report=%+v observed=%+v progress=%+v", report, observed, last)
			}
			if count == 3 && string(report.Commands[2].Stdout) != "literal\n{affected}" {
				t.Fatalf("literal check changed: %+v", report.Commands[2])
			}
		})
	}
}

func TestGateProcess(t *testing.T) {
	for _, mode := range []string{"cancel", "deadline", "idle", "open-output"} {
		t.Run(mode, func(t *testing.T) { checkProcessTree(t, mode) })
	}
	t.Run("desktop", checkDesktopStop)
	t.Run("background output", checkBackgroundOutput)
	t.Run("pipe output", checkPipeOutput)
	for _, mode := range []string{"stop", "cancel", "early"} {
		t.Run("background "+mode, func(t *testing.T) { checkBackgroundTree(t, mode) })
		t.Run("pipe "+mode, func(t *testing.T) { checkPipeTree(t, mode) })
	}
	t.Run("pipe invalid", checkPipeInvalid)
	t.Run("background invalid", func(t *testing.T) {
		for _, argv := range [][]string{nil, {""}, {filepath.Join(t.TempDir(), "absent")}} {
			if b, err := Start(context.Background(), t.TempDir(), argv, nil, nil); err == nil || b != nil {
				t.Fatalf("Start(%q) = %v, %v", argv, b, err)
			}
		}
	})
	t.Run("whole list deadline", func(t *testing.T) {
		dir := t.TempDir()
		commands := [][]string{childArgs("delay", "500ms"), childArgs("delay", "2s"), childArgs("mark", "never", "bad", "0")}
		opts := Options{Timeout: 2500 * time.Millisecond, Plan: func([]string) ([][]string, []string) { return commands, nil }}
		report, err := Run(context.Background(), dir, commands[:1], opts)
		if !errors.Is(err, context.DeadlineExceeded) || report.Passed || len(report.Commands) != 2 || report.Commands[0].ExitCode != 0 || report.Commands[1].ExitCode == 0 {
			t.Fatalf("report=%+v err=%v", report, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "never")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("ran after deadline", err)
		}
	})
}

func checkPipeOutput(t *testing.T) {
	t.Setenv("PIPE_VALUE", "parent")
	t.Setenv("SECRET", "host-secret")
	t.Setenv("PARENT_ONLY", "not-supplied")
	for _, tc := range []struct {
		name   string
		env    []string
		value  string
		secret string
	}{
		{"supplied", []string{"PIPE_VALUE=configured", "SECRET=selected"}, "configured", "selected"},
		{"empty", nil, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "input"), []byte("cwd"), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := processContext(t)
			defer cancel()
			var stderr bytes.Buffer
			b, stdin, stdout, err := StartPipe(ctx, dir, childArgs("pipe"), tc.env, &stderr)
			if err != nil {
				t.Fatal(err)
			}
			defer b.Stop()
			defer stdin.Close()
			defer stdout.Close()
			for _, message := range []string{"first", "second"} {
				checkPipeRoundTrip(t, stdin, stdout, message, "cwd|"+tc.value+"|"+tc.secret+"||"+message)
			}
			if err := stdin.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case <-b.Done():
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if stderr.String() != "stderr" {
				t.Fatalf("stderr = %q", stderr.String())
			}
			if err := b.Stop(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func checkPipeRoundTrip(t *testing.T, stdin io.Writer, stdout io.Reader, message, want string) {
	if _, err := fmt.Fprintln(stdin, message); err != nil {
		t.Fatal(err)
	}
	var got string
	if _, err := fmt.Fscan(stdout, &got); err != nil || got != want {
		t.Fatalf("pipe response = %q, err = %v, want %q", got, err, want)
	}
}

func checkPipeInvalid(t *testing.T) {
	for _, argv := range [][]string{nil, {""}, {filepath.Join(t.TempDir(), "absent")}} {
		b, stdin, stdout, err := StartPipe(context.Background(), t.TempDir(), argv, nil, nil)
		if err == nil || b != nil || stdin != nil || stdout != nil {
			t.Fatalf("StartPipe(%q) = %v, %v, %v, %v", argv, b, stdin, stdout, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b, stdin, stdout, err := StartPipe(ctx, t.TempDir(), childArgs("pipe"), nil, nil)
	if !errors.Is(err, context.Canceled) || b != nil || stdin != nil || stdout != nil {
		t.Fatalf("canceled StartPipe = %v, %v, %v, %v", b, stdin, stdout, err)
	}
}

func checkPipeTree(t *testing.T, mode string) {
	ctx, cancel := processContext(t)
	defer cancel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	end := context.AfterFunc(ctx, func() { listener.Close() })
	defer end()
	child := "hold-pipe"
	if mode == "early" {
		child = "pipe-tree"
	}
	b, stdin, stdout, err := StartPipe(ctx, t.TempDir(), childArgs(child, listener.Addr().String()), os.Environ(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Stop()
	defer stdin.Close()
	defer stdout.Close()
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
	if mode == "early" {
		select {
		case <-b.Done():
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	checkPipeRoundTrip(t, stdin, stdout, "grandchild", "grandchild")
	if mode == "cancel" {
		cancel()
		<-b.Done()
	}
	if err := b.Stop(); err != nil {
		t.Fatalf("Stop = %v", err)
	}
	checkDisconnected(t, conn)
	if data, err := io.ReadAll(stdout); err != nil || strings.TrimSpace(string(data)) != "" {
		t.Fatalf("stdout after Stop = %q, %v", data, err)
	}
	if err := b.Stop(); err != nil {
		t.Fatalf("second Stop = %v", err)
	}
}

func checkBackgroundOutput(t *testing.T) {
	t.Setenv("SECRET", "host-secret")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "input"), []byte("cwd"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := processContext(t)
	defer cancel()
	var out bytes.Buffer
	b, err := Start(ctx, dir, childArgs("background"), map[string]string{"TMPDIR": "run-temp", "SECRET": "override-secret"}, &out)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Stop()
	select {
	case <-b.Done():
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if out.String() != "cwd:run-temp::stderr" {
		t.Fatalf("output = %q", out.String())
	}
	if err := b.Stop(); err != nil {
		t.Fatal(err)
	}
}

func processContext(t *testing.T) (context.Context, context.CancelFunc) {
	if deadline, ok := t.Deadline(); ok {
		return context.WithDeadline(context.Background(), deadline)
	}
	return context.WithCancel(context.Background())
}

func checkBackgroundTree(t *testing.T, mode string) {
	ctx, cancel := processContext(t)
	defer cancel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	end := context.AfterFunc(ctx, func() { listener.Close() })
	defer end()
	child := "tree"
	if mode == "early" {
		child = "open-tree"
	}
	b, err := Start(ctx, t.TempDir(), childArgs(child, listener.Addr().String()), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Stop()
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
	if mode == "cancel" {
		cancel()
	}
	if mode != "stop" {
		select {
		case <-b.Done():
		case <-ctx.Done():
			if mode != "cancel" {
				t.Fatal(ctx.Err())
			}
			<-b.Done()
		}
	}
	if err := b.Stop(); err != nil {
		t.Fatalf("Stop = %v", err)
	}
	select {
	case <-b.Done():
	default:
		t.Fatal("Stop returned before launcher exit")
	}
	checkDisconnected(t, conn)
	cancel()
	if err := b.Stop(); err != nil {
		t.Fatalf("second Stop = %v", err)
	}
}

func checkDesktopStop(t *testing.T) {
	checkDesktopGrandchild(t, "open-tree", nil)
	// A still-running launcher proves collection only if Wait reports its killed exit.
	checkDesktopGrandchild(t, "hold-tree", errLauncherKilled)
}

// Any exit error; nil would mean Wait never saw the launcher.
var errLauncherKilled = errors.New("launcher not collected")

func checkDesktopGrandchild(t *testing.T, mode string, wantExit error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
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
	// The grandchild outlives its parent, so only group termination can end it.
	if err := stop(); (err != nil) != (wantExit != nil) {
		t.Fatalf("%s: stop = %v; want exit error %v", mode, err, wantExit != nil)
	}
	checkDisconnected(t, conn)
	// The handle is released, so Cancel must not reach it.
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
	if mode == "idle" {
		opts.IdleTimeout = time.Second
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
	if mode == "deadline" || mode == "idle" {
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
	// A socket EOF is the descendant disconnecting, not its parent exiting.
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

func taskChild(args []string) error {
	if args[0] == "idle" {
		return idleChild(args[1])
	}
	return environmentChild()
}

func environmentChild() error {
	if dir := os.Getenv("GH_CONFIG_DIR"); dir != "" {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			return fmt.Errorf("gh directory not empty: %v", err)
		}
	}
	return json.NewEncoder(os.Stdout).Encode(os.Environ())
}

func idleChild(address string) error {
	conn, err := net.Dial("tcp", address)
	if err != nil {
		return err
	}
	defer conn.Close()
	for {
		var command string
		if _, err := fmt.Fscan(conn, &command); err != nil {
			return err
		}
		switch command {
		case "stdout":
			fmt.Fprint(os.Stdout, "aa")
		case "stderr":
			fmt.Fprint(os.Stderr, "bb")
		case "exit":
			return nil
		}
	}
}

func TestGateCommandIdle(t *testing.T) {
	t.Run("empty write", checkEmptyIdleWrite)
	for _, mode := range []string{"stdout", "stderr", "capped", "silent", "cancel", "exit"} {
		t.Run(mode, func(t *testing.T) { checkIdleCommand(t, mode) })
	}
}

func checkIdleCommand(t *testing.T, mode string) {
	ctx, cancel := processContext(t)
	defer cancel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	clock := newTestClock()
	done := make(chan error, 1)
	dir := t.TempDir()
	go func() {
		_, err := RunCommand(ctx, dir, childArgs("idle", listener.Addr().String()), Options{IdleTimeout: 10 * time.Second, Clock: clock, OutputLimit: 1})
		done <- err
	}()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	<-clock.calls
	fire := <-clock.wakes
	for len(clock.reads) > 0 {
		<-clock.reads
	}
	if mode == "stdout" || mode == "stderr" || mode == "capped" {
		checkIdleActivity(t, ctx, conn, clock, fire, mode)
		fmt.Fprintln(conn, "exit")
	} else if mode == "silent" {
		clock.advance(10 * time.Second)
		fire()
	} else if mode == "cancel" {
		cancel()
	} else {
		fmt.Fprintln(conn, "exit")
	}
	err = <-done
	select {
	case <-clock.ended:
	default:
		t.Fatal("command returned before timer joined")
	}
	checkIdleResult(t, mode, err)
}

func checkTaskEnvironment(t *testing.T) {
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0", "GH_CONFIG_DIR"} {
		t.Setenv(name, "host-secret")
	}
	for _, mode := range []string{"normal", "task", "per-command", "bad-temp"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			opts := Options{Env: map[string]string{"TMPDIR": root}, GoRoot: func(context.Context, string, []string, []string) (string, error) { return root, nil }}
			if mode == "task" || mode == "bad-temp" {
				opts.TaskEnv = true
			}
			if mode == "bad-temp" {
				opts.Env["TMPDIR"] = filepath.Join(root, "missing")
			}
			if mode == "per-command" {
				opts.CommandOptions = []CommandOptions{{TaskEnv: true}}
			}
			report, err := Run(context.Background(), root, [][]string{childArgs("environment")}, opts)
			if mode == "bad-temp" {
				if err == nil || len(report.Commands) != 1 || report.Commands[0].ExitCode != -1 {
					t.Fatalf("report=%+v err=%v", report, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			checkTaskValues(t, report.Commands[0].Stdout, root, mode)
		})
	}
}

func checkOutputCapture(t *testing.T) {
	result, err := RunCommand(context.Background(), t.TempDir(), childArgs("output"), Options{OutputLimit: 17})
	if err != nil || !bytes.Equal(result.Stdout, bytes.Repeat([]byte("o"), 17)) || !bytes.Equal(result.Stderr, bytes.Repeat([]byte("e"), 17)) || !result.StdoutTruncated || !result.StderrTruncated {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
