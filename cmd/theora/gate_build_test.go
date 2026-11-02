package main

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
)

func checkUnusedGoSelector(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "go.mod"), "module github.com/almightie0214/igor-theora\n")
	for _, all := range []bool{false, true} {
		commands := [][]string{{"go", "test", "./..."}}
		if all {
			commands[0][2] = "{affected}"
		}
		opts := gate.Options{All: all, Affected: []string{"go", "run", "-trimpath=false", "./cmd/affected"}}
		calls := 0
		_, err := runNativeGate(t.Context(), root, commands, opts, func(_ context.Context, _ string, args [][]string, options gate.Options) (gate.Report, error) {
			calls++
			if !slices.Equal(options.Affected, opts.Affected) || !slices.Equal(args[0], commands[0]) {
				t.Error("unused selector or test command changed", args, options)
			}
			return gate.Report{Passed: true}, nil
		})
		if err != nil || calls != 1 {
			t.Fatal("unused conflicting selector blocked gate", all, err, calls)
		}
	}
}
