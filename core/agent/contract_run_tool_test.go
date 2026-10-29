package agent

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/gate"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRunTool(t *testing.T) {
	t.Run("Go build preparation", checkRunGoBuild)
	t.Run("Go build root", checkRunGoRoot)
	t.Run("installed command", checkRunPath)
	t.Run("assistant injected command", checkAssistantRunPath)
	for _, tc := range []struct {
		name   string
		result gate.CommandResult
		err    error
		want   string
	}{
		{"success", gate.CommandResult{Stdout: []byte("out"), Stderr: []byte("err")}, nil, "outerr\n[exit 0]"},
		{"nonzero", gate.CommandResult{ExitCode: 7}, nil, "\n[exit 7]"},
		{"start failure", gate.CommandResult{ExitCode: -1}, errors.New("cannot start"), "\n[exit -1]\ncannot start"},
		{"cancellation", gate.CommandResult{ExitCode: -1}, context.Canceled, "\n[exit -1]\ncontext canceled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			s := Spec{Role: "implementer", Worktree: t.TempDir(), TempDir: t.TempDir(), RunIdleTimeout: time.Minute}
			putSkillText(t, filepath.Join(s.Worktree, "go.mod"), "module example.test/run-tool\n")
			s.executor = &scriptedExecutor{run: func(ctx context.Context, dir string, argv []string, opts gate.Options) (gate.CommandResult, error) {
				calls++
				if dir != s.Worktree || !reflect.DeepEqual(argv, []string{"go", "test", s.TempDir}) || opts.Timeout != 0 || opts.IdleTimeout != time.Minute || !opts.TaskEnv || opts.OutputLimit != 1<<20 || !reflect.DeepEqual(opts.Env, map[string]string{"TMP": s.TempDir, "TEMP": s.TempDir, "TMPDIR": s.TempDir}) {
					t.Fatalf("execution: %s %v %+v", dir, argv, opts)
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
			out, denied := runTool(ctx, s, []string{"go", "test", "{tmp}"}, "run")
			if denied || out != tc.want || calls != 1 {
				t.Fatalf("output=%q denied=%t calls=%d", out, denied, calls)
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
		stored, err := readFullOutput(s.OutputDir, "call-output.txt")
		if err != nil || stored != raw {
			t.Fatalf("full output length=%d err=%v", len(stored), err)
		}
	})
}

func checkRunGoBuild(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(key, home)
	}
	t.Setenv("GOENV", "off")
	t.Setenv("GOFLAGS", "")
	for _, tc := range []struct {
		name, module, role string
		conflict           bool
	}{
		{"source", "github.com/almightie0214/igor-theora", "implementer", false},
		{"checker allow uses declaration", "github.com/almightie0214/igor-theora", "checker", false},
		{"other project", "example.test/other", "implementer", false},
		{"conflict stops execution", "github.com/almightie0214/igor-theora", "implementer", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			putSkillText(t, filepath.Join(root, "go.mod"), "module "+tc.module+"\n")
			argv := []string{"go", "test", "./...", "-count=1", "-run=Chosen", "-timeout=45m"}
			if tc.conflict {
				argv = append(argv, "-trimpath=false")
			}
			before := slices.Clone(argv)
			s := Spec{Role: tc.role, Worktree: root, RunAllow: [][]string{argv}}
			calls, lookups := 0, 0
			wantRoot := root
			if tc.module == "example.test/other" {
				wantRoot = ""
			}
			s.executor = &scriptedExecutor{run: func(ctx context.Context, dir string, args []string, opts gate.Options) (gate.CommandResult, error) {
				if slices.Equal(args, []string{"go", "env", "GOROOT"}) {
					lookups++
					if dir != root || opts.GoRoot != nil {
						t.Errorf("root lookup: %s %+v", dir, opts)
					}
					return gate.CommandResult{Stdout: []byte(root + "\n")}, nil
				}
				if opts.GoRoot == nil {
					t.Error("missing root preparation")
					return gate.CommandResult{ExitCode: -1}, errors.New("missing root preparation")
				}
				gotRoot, err := opts.GoRoot(ctx, dir, args, gate.Environment(opts.Env))
				if err != nil || gotRoot != wantRoot {
					t.Errorf("root=%q error=%v", gotRoot, err)
				}
				calls++
				if dir != root || !slices.Equal(args[len(args)-len(argv)+2:], argv[2:]) {
					t.Errorf("command arguments changed: %s %q", dir, args)
				}
				if tc.module == "example.test/other" {
					if !slices.Equal(args, argv) {
						t.Error("other module rewritten", args)
					}
				} else if !slices.Contains(args, "-trimpath") || !strings.Contains(strings.Join(args, " "), "config.BuildSourceRoot="+root) {
					t.Error("source build not prepared", args)
				}
				return gate.CommandResult{}, nil
			}}
			out, denied := runTool(t.Context(), s, argv, "go-build")
			if denied || !slices.Equal(argv, before) {
				t.Fatalf("declaration changed: %q %t", argv, denied)
			}
			if tc.conflict {
				if calls != 0 || !strings.HasPrefix(out, "tool_error:") {
					t.Fatalf("conflicting build executed: %d %q", calls, out)
				}
			} else if calls != 1 || !strings.Contains(out, "[exit 0]") {
				t.Fatalf("build not executed: %d %q", calls, out)
			}
			wantLookups := 0
			if !tc.conflict && tc.module != "example.test/other" {
				wantLookups = 1
			}
			if lookups != wantLookups {
				t.Fatalf("root lookups=%d; want %d", lookups, wantLookups)
			}
		})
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
		{"still absent", missing, missing, nil, -1, 2, 1, "\n[exit -1]\n" + missing.Error()},
		{"refresh failure", missing, nil, fault, -1, 1, 1, "\n[exit -1]\n" + errors.Join(missing, fault).Error()},
		{"other failure", fault, nil, nil, -1, 1, 0, "\n[exit -1]\n" + fault.Error()},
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
