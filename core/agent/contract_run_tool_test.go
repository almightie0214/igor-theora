package agent

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/gate"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRunTool(t *testing.T) {
	t.Run("installed command", checkRunPath)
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
			s := Spec{Role: "implementer", Worktree: t.TempDir(), TempDir: t.TempDir(), RunAllow: [][]string{{"go", "test"}}, Limits: Limits{RunTimeout: time.Minute}}
			s.executor = &scriptedExecutor{run: func(ctx context.Context, dir string, argv []string, opts gate.Options) (gate.CommandResult, error) {
				calls++
				if dir != s.Worktree || !reflect.DeepEqual(argv, []string{"go", "test", s.TempDir}) || opts.Timeout != time.Minute || opts.OutputLimit != 1<<20 || !reflect.DeepEqual(opts.Env, map[string]string{"TMP": s.TempDir, "TEMP": s.TempDir, "TMPDIR": s.TempDir}) {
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
			out, denied = runTool(ctx, s, []string{"go", "run", "bad"}, "blocked")
			if !denied || !strings.HasPrefix(out, "tool_denied:") || calls != 1 {
				t.Fatalf("allow list: %q %t calls=%d", out, denied, calls)
			}
		})
	}
	t.Run("full output", func(t *testing.T) {
		raw := strings.Repeat("head\n", 20000) + "THE END"
		s := Spec{Role: "implementer", OutputDir: t.TempDir(), RunAllow: [][]string{{"print"}}, executor: &scriptedExecutor{run: func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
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
