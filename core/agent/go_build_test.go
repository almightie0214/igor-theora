package agent

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
)

func checkRunGoRoot(t *testing.T) {
	t.Setenv("GOENV", "off")
	t.Setenv("GOFLAGS", "")
	for _, tc := range []struct {
		name   string
		result gate.CommandResult
		err    error
		cancel bool
	}{
		{name: "effective directory executable and environment"},
		{name: "nonzero lookup", result: gate.CommandResult{ExitCode: 3}},
		{name: "lookup failure", err: errors.New("cannot query Go")},
		{name: "stdout incomplete", result: gate.CommandResult{StdoutTruncated: true}},
		{name: "stderr incomplete", result: gate.CommandResult{StderrTruncated: true}},
		{name: "cancellation", err: context.Canceled, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, tool := t.TempDir(), filepath.Join(t.TempDir(), "go")
			putSkillText(t, filepath.Join(root, "go.mod"), "module github.com/almightie0214/igor-theora\n")
			s := Spec{Role: "implementer", Worktree: t.TempDir(), TempDir: t.TempDir()}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancel {
				cancel()
			}
			queried, executed := false, false
			effective := []string{"GOROOT=" + tool, "GOFLAGS=", "GOENV=off", "GOTOOLCHAIN=local", "TMPDIR=" + s.TempDir}
			s.executor = &scriptedExecutor{run: func(got context.Context, dir string, args []string, opts gate.Options) (gate.CommandResult, error) {
				if slices.Equal(args, []string{tool, "env", "GOROOT"}) {
					queried = true
					wantEnv := map[string]string{"GOROOT": tool, "GOFLAGS": "", "GOENV": "off", "GOTOOLCHAIN": "local", "TMPDIR": s.TempDir}
					if got != ctx || dir != root || opts.GoRoot != nil || opts.Stdin != "" || !reflect.DeepEqual(opts.Env, wantEnv) {
						t.Errorf("lookup lost execution identity: dir=%q opts=%+v", dir, opts)
						return gate.CommandResult{ExitCode: -1}, errors.New("lookup identity mismatch")
					}
					result := tc.result
					result.Stdout = []byte(root + "\n")
					return result, tc.err
				}
				if opts.GoRoot == nil {
					t.Error("missing Go root lookup")
					return gate.CommandResult{ExitCode: -1}, errors.New("missing Go root lookup")
				}
				goRoot, err := opts.GoRoot(got, dir, args, effective)
				if err != nil {
					return gate.CommandResult{ExitCode: -1}, err
				}
				if goRoot != root {
					t.Errorf("GOROOT=%q; want %q", goRoot, root)
				}
				executed = true
				return gate.CommandResult{}, nil
			}}
			out, denied := runTool(ctx, s, []string{tool, "test", "-C", root, "./..."}, "go-root")
			wantExecution := tc.err == nil && tc.result.ExitCode == 0 && !tc.result.StdoutTruncated && !tc.result.StderrTruncated
			if denied || !queried || executed != wantExecution || strings.Contains(out, "[exit 0]") != wantExecution {
				t.Fatalf("queried=%t executed=%t denied=%t output=%q", queried, executed, denied, out)
			}
			if tc.err != nil && !strings.Contains(out, tc.err.Error()) {
				t.Fatalf("lookup error lost: %q", out)
			}
		})
	}
}
