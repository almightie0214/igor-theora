package agent

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
)

func checkRunPath(t *testing.T) {
	fault := errors.New("installation registry unavailable")
	for _, tc := range []struct {
		name                    string
		initial, refresh, final error
		calls                   int
	}{
		{"installed", nil, nil, nil, 2},
		{"still absent", nil, nil, fault, 2},
		{"refresh failure", nil, fault, nil, 1},
		{"other failure", fault, nil, nil, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old, installed := t.TempDir(), t.TempDir()
			t.Setenv("PATH", old)
			ctx := context.Background()
			argv := []string{"theora-test-new-tool"}
			_, missing := gate.RunCommand(ctx, old, argv, gate.Options{})
			if missing == nil {
				t.Fatal("missing executable succeeded")
			}
			initial := tc.initial
			if initial == nil {
				initial = missing
			}
			calls := 0
			commands := commandExecutor{
				refreshPath: func() error {
					if tc.refresh != nil {
						return tc.refresh
					}
					return os.Setenv("PATH", old+string(os.PathListSeparator)+installed)
				},
				run: func(_ context.Context, dir string, args []string, _ gate.Options) (gate.CommandResult, error) {
					calls++
					if dir != old || len(args) != 1 || args[0] != argv[0] {
						t.Fatalf("retry changed command: %q %q", dir, args)
					}
					if calls == 1 {
						return gate.CommandResult{ExitCode: -1}, initial
					}
					if os.Getenv("PATH") != old+string(os.PathListSeparator)+installed {
						t.Fatal("retry did not see refreshed PATH")
					}
					return gate.CommandResult{Stdout: []byte("installed")}, tc.final
				},
			}
			result, err := commands.RunCommand(ctx, old, argv, gate.Options{})
			want := tc.final
			if tc.calls == 1 {
				want = initial
			}
			if calls != tc.calls || !errors.Is(err, want) || (tc.refresh != nil && !errors.Is(err, tc.refresh)) {
				t.Fatalf("calls=%d result=%+v error=%v; want calls=%d error=%v", calls, result, err, tc.calls, want)
			}
			if err == nil && string(result.Stdout) != "installed" {
				t.Fatal("retry output lost", result)
			}
		})
	}
}
