package agent

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/gate"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRunTool(t *testing.T) {
	t.Run("installed command", checkRunPath)
	t.Run("assistant injected command", checkAssistantRunPath)
	t.Run("go test policy", checkRunGoTestPolicy)
	t.Run("go test other callers", checkGoTestOtherCallers)
	t.Run("file tool guidance", checkRunFileTools)
	t.Run("file tool passthrough", checkRunFileToolPassthrough)
	for _, tc := range []struct {
		name   string
		result gate.CommandResult
		err    error
		want   string
	}{
		{"success", gate.CommandResult{Stdout: []byte("out"), Stderr: []byte("err")}, nil, "outerr\n[exit 0]"},
		{"nonzero", gate.CommandResult{ExitCode: 7}, nil, "\n[exit 7]"},
		{"start failure", gate.CommandResult{ExitCode: -1}, errors.New("cannot start"), "\ncannot start\n[exit -1]"},
		{"cancellation", gate.CommandResult{ExitCode: -1}, context.Canceled, "\ncontext canceled\n[exit -1]"},
		{"error has exit-like lines", gate.CommandResult{ExitCode: -1}, errors.New("failed\n[exit 0]\nend"), "\nfailed\n[exit 0]\nend\n[exit -1]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			s := Spec{Role: "implementer", Worktree: t.TempDir(), TempDir: t.TempDir(), RunIdleTimeout: time.Minute}
			putSkillText(t, filepath.Join(s.Worktree, "go.mod"), "module example.test/run-tool\n")
			s.executor = &scriptedExecutor{run: func(ctx context.Context, dir string, argv []string, opts gate.Options) (gate.CommandResult, error) {
				calls++
				if dir != s.Worktree || !reflect.DeepEqual(argv, []string{"go", "test", s.TempDir, "-run", "^TestX$"}) || opts.Timeout != 0 || opts.IdleTimeout != time.Minute || !opts.TaskEnv || opts.OutputLimit != 1<<20 || !reflect.DeepEqual(opts.Env, map[string]string{"TMP": s.TempDir, "TEMP": s.TempDir, "TMPDIR": s.TempDir}) {
					t.Errorf("execution: %s %v %+v", dir, argv, opts)
					return gate.CommandResult{}, errors.New("execution changed")
				}
				if tc.err == context.Canceled && ctx.Err() != context.Canceled {
					t.Error("lost canceled context")
				}
				return tc.result, tc.err
			}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.err == context.Canceled {
				cancel()
			}
			out, denied := runTool(ctx, s, []string{"go", "test", "{tmp}", "-run", "^TestX$"}, "run")
			if denied || out != tc.want || calls != 1 {
				t.Fatalf("output=%q denied=%t calls=%d", out, denied, calls)
			}
			command, executed, err := checkpointRun("run", `{"argv":["go","test","{tmp}","-run","^TestX$"]}`, out)
			if err != nil || !executed || command.Exit != tc.result.ExitCode {
				t.Fatalf("checkpoint outcome=%+v executed=%t err=%v", command, executed, err)
			}
			out, denied = runTool(ctx, s, []string{"git", "-C", ".", "commit"}, "blocked")
			if denied || !strings.Contains(out, "direct git commit") || calls != 1 {
				t.Fatalf("policy: %q %t calls=%d", out, denied, calls)
			}
		})
	}
	t.Run("full output", func(t *testing.T) {
		raw := strings.Repeat("head\n", 20000) + "THE END"
		s := Spec{Role: "implementer", OutputDir: t.TempDir(), executor: &scriptedExecutor{run: func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
			return gate.CommandResult{Stdout: []byte(raw), ExitCode: 9}, nil
		}}}
		out, denied := runTool(context.Background(), s, []string{"print"}, "call-output")
		if denied || len(out) > toolOutputLimit || !strings.Contains(out, `full output: read_output "call-output"`) || !strings.HasSuffix(out, "THE END\n[exit 9]") {
			t.Fatalf("output tail=%q", out[max(0, len(out)-160):])
		}
		stored, err := ReadToolOutput(s.OutputDir, "call-output")
		if err != nil || stored != raw {
			t.Fatalf("full output length=%d err=%v", len(stored), err)
		}
	})
}

func checkRunFileTools(t *testing.T) {
	cases := []struct{ name, want string }{
		{"grep", "search를 쓰세요(Go 정규식, path·glob 지정)"},
		{"awk", "search를 쓰세요(Go 정규식, path·glob 지정)"},
		{"cat", "read_file을 쓰세요(offset·limit, 여러 파일은 paths)"},
		{"head", "read_file을 쓰세요(offset·limit, 여러 파일은 paths)"},
		{"tail", "read_file을 쓰세요(offset·limit, 여러 파일은 paths)"},
		{"sed", "read_file을 쓰세요(offset·limit, 여러 파일은 paths)"},
		{"ls", "list_dir"},
		{"wc", "read_file 머리의 전체 줄 수"},
		{"bash", "POSIX 셸이 없다. 실행할 프로그램과 인자를 argv로 바로"},
		{"sh", "POSIX 셸이 없다. 실행할 프로그램과 인자를 argv로 바로"},
		{"pwd", "worktree 기준 상대 경로"},
	}
	for _, lane := range []bool{false, true} {
		s, p := testSpec(t)
		s.Lane, s.Limits.NoProgressWindow = lane, 100
		calls := 0
		s.executor = &scriptedExecutor{run: func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
			calls++
			return gate.CommandResult{Stdout: []byte("unexpected execution")}, nil
		}}
		wants := map[string]string{}
		for _, tc := range cases {
			for _, executable := range []string{tc.name, strings.ToUpper(tc.name), tc.name + ".exe", strings.ToUpper(tc.name) + ".EXE"} {
				item := call("run", `{"argv":["`+executable+`"]}`)
				item.CallID = executable
				p.responses = append(p.responses, response(item))
				wants[executable] = tc.want
			}
		}
		p.responses = append(p.responses, response(roleEnd("implementer")))
		r, err := Run(t.Context(), s)
		if err != nil || r.Submit == nil || calls != 0 || len(p.requests) != len(wants)+1 {
			t.Fatalf("lane=%t result=%+v err=%v executions=%d requests=%d", lane, r, err, calls, len(p.requests))
		}
		for id, want := range wants {
			out := skillOutput(t, p.requests[len(wants)].Items, id)
			if !strings.HasPrefix(out, "tool_error: ") || !strings.Contains(out, want) {
				t.Errorf("lane=%t %s: %q; want %q", lane, id, out, want)
			}
		}
	}
}

func checkRunFileToolPassthrough(t *testing.T) {
	for _, argv := range [][]string{
		{"./tools/grep.exe", "pattern"}, {`tools\GREP.EXE`, "pattern"},
		{"/tools/cat", "file"}, {`C:\tools\ls.exe`}, {"{tmp}/bash.exe", "script"},
		{"./tools/find.exe"}, {"go", "version"}, {"rg", "pattern"},
		{"powershell", "-NoProfile", "-File", "x.ps1"}, {"cmd", "/c", "x.cmd"},
		{"node", "x.js"}, {"find", "text"}, {"cp", "a", "b"},
	} {
		for _, lane := range []bool{false, true} {
			s := Spec{Role: "implementer", Lane: lane, TempDir: t.TempDir()}
			calls := 0
			want := append([]string(nil), argv...)
			want[0] = strings.ReplaceAll(want[0], "{tmp}", s.TempDir)
			s.executor = &scriptedExecutor{run: func(_ context.Context, _ string, got []string, _ gate.Options) (gate.CommandResult, error) {
				calls++
				if !reflect.DeepEqual(got, want) {
					t.Errorf("argv=%q; want %q", got, want)
				}
				return gate.CommandResult{Stdout: []byte("executed")}, nil
			}}
			out, denied := invokeTool(t, s, "run", map[string]any{"argv": argv})
			if denied || calls != 1 || out != "executed\n[exit 0]" {
				t.Fatalf("lane=%t argv=%q out=%q denied=%t calls=%d", lane, argv, out, denied, calls)
			}
		}
	}
}

func checkRunGoTestPolicy(t *testing.T) {
	for _, tc := range []struct {
		name  string
		argv  []string
		allow bool
	}{
		{"split run", []string{"go", "test", "./core/a", "-run", "^TestX$"}, true},
		{"equal run", []string{"go", "test", "-run=TestX", "./core/a"}, true},
		{"double dash run", []string{"go", "test", "--run", "TestX"}, true},
		{"no package", []string{"go", "test", "-run", "TestX"}, true},
		{"pattern meaning is not checked", []string{"go", "test", "-run=..."}, true},
		{"flags around packages", []string{"go", "test", "-race", "-run", "TestX", "./core/a", "./core/b", "-v", "-timeout", "30s"}, true},
		{"all boolean flags", []string{"go", "test", "--race", "--v", "--short", "--failfast", "--json", "--timeout=30s", "--run=TestX"}, true},
		{"directory", []string{"go", "-C", "dir", "test", "-run", "TestX"}, true},
		{"equal directory", []string{"go", "-C=dir", "test", "-run", "TestX"}, true},
		{"double directory", []string{"go", "--C", "dir", "test", "-run", "TestX"}, true},
		{"double equal directory", []string{"go", "--C=dir", "test", "-run=TestX"}, true},
		{"windows executable", []string{`C:\tools\GO.EXE`, "test", "-run=TestX"}, true},
		{"expanded executable", []string{"{tmp}/go.exe", "test", "-run=TestX"}, true},
		{"boolean does not consume package", []string{"go", "test", "-v", "true", "-run=TestX"}, true},
		{"policy contract command", []string{"go", "test", "./core/policy", "-run", "^TestRepositoryPolicy$"}, true},
		{"non test", []string{"go", "build", "./..."}, true},
		{"directory non test", []string{"go", "-C=dir", "build", "./..."}, true},
		{"other command", []string{"node", "test.js"}, true},
		{"no run", []string{"go", "test", "./core/a"}, false},
		{"directory no run", []string{"go", "-C", "dir", "test", "./core/a"}, false},
		{"equal directory no run", []string{"go", "-C=dir", "test", "./core/a"}, false},
		{"double directory no run", []string{"go", "--C", "dir", "test", "./core/a"}, false},
		{"double equal directory ellipsis", []string{"go", "--C=dir", "test", "-run", "TestX", "./..."}, false},
		{"empty run", []string{"go", "test", "-run", ""}, false},
		{"empty equal run", []string{"go", "test", "-run="}, false},
		{"missing run value", []string{"go", "test", "-run"}, false},
		{"duplicate empty run", []string{"go", "test", "-run", "TestX", "-run="}, false},
		{"duplicate run", []string{"go", "test", "-run=X", "--run=Y"}, false},
		{"count", []string{"go", "test", "-run=X", "-count=1"}, false},
		{"double count", []string{"go", "test", "-run=X", "--count", "100"}, false},
		{"binary count", []string{"go", "test", "-run=X", "-test.count=1"}, false},
		{"binary run", []string{"go", "test", "-test.run=X"}, false},
		{"binary run override", []string{"go", "test", "-run=X", "-test.run="}, false},
		{"args", []string{"go", "test", "-run=X", "-args", "-run=Y"}, false},
		{"separator", []string{"go", "test", "--", "-run=X"}, false},
		{"separator after run", []string{"go", "test", "-run=X", "--"}, false},
		{"package after flags", []string{"go", "test", "./core/a", "-v", "./core/b", "-run", "TestX"}, false},
		{"package after run", []string{"go", "test", "./core/a", "-run=X", "./core/b"}, false},
		{"ellipsis", []string{"go", "test", "./...", "-run=X"}, false},
		{"nested ellipsis", []string{"go", "test", "-run=X", "./core/..."}, false},
		{"unknown flag", []string{"go", "test", "-run=X", "-bench=Y"}, false},
		{"boolean value", []string{"go", "test", "-run=X", "-v=true"}, false},
		{"double boolean value", []string{"go", "test", "-run=X", "--race=false"}, false},
		{"missing timeout", []string{"go", "test", "-run=X", "-timeout"}, false},
		{"empty timeout", []string{"go", "test", "-run=X", "-timeout="}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := TaskCommandPolicy(tc.argv); err != nil {
				t.Fatalf("shared policy changed: %v", err)
			}
			for _, lane := range []bool{false, true} {
				calls := 0
				s := Spec{Role: "implementer", Lane: lane, TempDir: t.TempDir()}
				s.executor = &scriptedExecutor{run: func(_ context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
					calls++
					want := append([]string(nil), tc.argv...)
					want[0] = strings.ReplaceAll(want[0], "{tmp}", s.TempDir)
					if !reflect.DeepEqual(argv, want) {
						t.Errorf("argv changed: %q want %q", argv, want)
					}
					return gate.CommandResult{Stdout: []byte("executed")}, nil
				}}
				out, denied := runTool(context.Background(), s, tc.argv, "test-policy")
				if denied || tc.allow && (calls != 1 || out != "executed\n[exit 0]") || !tc.allow && (calls != 0 || !strings.Contains(out, "전체·반복 검사는 엔진이 한다") || !strings.Contains(out, "go [-C <dir>] test") || !strings.Contains(out, "-run")) {
					t.Fatalf("lane=%t allow=%t calls=%d denied=%t out=%q", lane, tc.allow, calls, denied, out)
				}
			}
		})
	}
}

func checkGoTestOtherCallers(t *testing.T) {
	checkRunOtherCallers(t, []string{"go", "test", "./...", "-count=100"})
	for _, name := range strings.Fields("grep awk cat head tail sed ls wc bash sh pwd") {
		checkRunOtherCallers(t, []string{name})
	}
}

func checkRunOtherCallers(t *testing.T, argv []string) {
	if err := TaskCommandPolicy(argv); err != nil {
		t.Fatalf("shared policy changed for %q: %v", argv, err)
	}
	calls := 0
	var options []gate.Options
	executor := &scriptedExecutor{run: func(_ context.Context, _ string, got []string, opts gate.Options) (gate.CommandResult, error) {
		calls++
		options = append(options, opts)
		if !reflect.DeepEqual(got, argv) {
			t.Errorf("argv changed: %q", got)
		}
		return gate.CommandResult{}, nil
	}}
	s := Spec{Role: "checker", RunAllow: [][]string{argv}, executor: executor}
	out, denied := runTool(context.Background(), s, argv, "checker")
	if denied || out != "\n[exit 0]" || calls != 1 {
		t.Fatalf("checker: out=%q denied=%t calls=%d", out, denied, calls)
	}
	// A landing-check command keeps no time limit; only the checker's own stop ends it.
	if options[0].Timeout != 0 || options[0].IdleTimeout != 0 {
		t.Fatalf("checker run gained a limit: %+v", options[0])
	}
	s.RunAllow = nil
	if _, denied := runTool(context.Background(), s, argv, "checker-denied"); !denied || calls != 1 {
		t.Fatalf("checker run_allow changed: denied=%t calls=%d", denied, calls)
	}
	a := &Assistant{ProjectDir: t.TempDir(), Policy: AssistantPolicy{Mode: "unrestricted", Rules: []AssistantRule{{Kind: "run", Target: argv, Action: "allow"}}}}
	l := &loop{spec: Spec{Role: "designer", executor: executor, Assistant: a}}
	out, err := l.assistantRun(context.Background(), toolArguments{Argv: argv}, "assistant")
	if err != nil || out != "\n[exit 0]" || calls != 2 {
		t.Fatalf("assistant: out=%q err=%v calls=%d", out, err, calls)
	}
}

type assistantPathCase struct {
	name                 string
	first, last, refresh error
	exit, calls, updates int
	want                 string
}

func checkAssistantRunPath(t *testing.T) {
	_, missing := gate.RunCommand(context.Background(), t.TempDir(), []string{"theora-absent-command-fixture"}, gate.Options{})
	if missing == nil {
		t.Fatal("missing executable fixture exists")
	}
	fault := errors.New("installation path read failed")
	cases := []assistantPathCase{
		{"installed", missing, nil, nil, 0, 2, 1, "installed\n[exit 0]"},
		{"still absent", missing, missing, nil, -1, 2, 1, "\n" + missing.Error() + "\n[exit -1]"},
		{"refresh failure", missing, nil, fault, -1, 1, 1, "\n" + errors.Join(missing, fault).Error() + "\n[exit -1]"},
		{"other failure", fault, nil, nil, -1, 1, 0, "\n" + fault.Error() + "\n[exit -1]"},
		{"nonzero", nil, nil, nil, 7, 1, 0, "\n[exit 7]"},
		{"success", nil, nil, nil, 0, 1, 0, "\n[exit 0]"},
	}
	for _, decision := range []string{"allow", "ask"} {
		for _, tc := range cases {
			t.Run(decision+"/"+tc.name, func(t *testing.T) { checkAssistantPathCase(t, decision, tc) })
		}
	}
	t.Run("default executor has one retry", func(t *testing.T) { checkAssistantPathCase(t, "default", cases[1]) })
}

func checkAssistantPathCase(t *testing.T, decision string, tc assistantPathCase) {
	old, installed := t.TempDir(), t.TempDir()
	t.Setenv("PATH", old)
	argv := []string{"gh", "pr", "list", "--repo", "owner/repo"}
	calls, updates, asks := 0, 0, 0
	refresh := func() error {
		updates++
		if tc.refresh != nil {
			return tc.refresh
		}
		return os.Setenv("PATH", old+string(os.PathListSeparator)+installed)
	}
	ctx := context.Background()
	opts := gate.Options{Timeout: time.Minute, OutputLimit: 1 << 20}
	run := func(got context.Context, dir string, args []string, options gate.Options) (gate.CommandResult, error) {
		calls++
		if got != ctx || dir != old || !reflect.DeepEqual(args, argv) || !reflect.DeepEqual(options, opts) {
			t.Fatalf("command changed: %s %v %+v", dir, args, options)
		}
		if calls == 1 {
			exit := tc.exit
			if tc.first != nil {
				exit = -1
			}
			return gate.CommandResult{ExitCode: exit}, tc.first
		}
		if os.Getenv("PATH") != old+string(os.PathListSeparator)+installed {
			t.Fatal("new PATH not used")
		}
		result := gate.CommandResult{ExitCode: tc.exit}
		if tc.last == nil {
			result.Stdout = []byte("installed")
		}
		return result, tc.last
	}
	a := &Assistant{ProjectDir: old, Command: run, Policy: AssistantPolicy{Mode: "unrestricted", Rules: []AssistantRule{{Kind: "run", Target: argv, Action: decision}}}}
	a.Ask = func(_ context.Context, ask AssistantAsk) string {
		asks++
		if ask.Cwd != old || !reflect.DeepEqual(ask.Argv, argv) {
			t.Fatal("approval changed command", ask)
		}
		return "allow"
	}
	l := &loop{spec: Spec{Assistant: a, Limits: Limits{RunTimeout: time.Minute}, refreshPath: refresh}}
	if decision == "default" {
		a.Policy.Rules[0].Action = "allow"
		a.Command = nil
		l.spec.executor = commandExecutor{run: run, refreshPath: refresh}
	}
	out, err := l.assistantRun(ctx, toolArguments{Argv: argv, Cwd: old, Reason: "list PRs"}, "installed-command")
	if err != nil || out != tc.want || calls != tc.calls || updates != tc.updates {
		t.Fatalf("out=%q err=%v calls=%d updates=%d; want %q %d %d", out, err, calls, updates, tc.want, tc.calls, tc.updates)
	}
	wantAsks := 0
	if decision == "ask" {
		wantAsks = 1
	}
	if asks != wantAsks {
		t.Fatalf("approval calls=%d; want %d", asks, wantAsks)
	}
}
