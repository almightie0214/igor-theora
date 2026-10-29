package main

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
)

func checkGateGoBuild(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(key, home)
	}
	t.Setenv("GOFLAGS", "")
	for _, module := range []string{"github.com/almightie0214/igor-theora", "example.test/other"} {
		t.Run(module, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "source with spaces")
			writeTestFile(t, filepath.Join(root, "go.mod"), "module "+module+"\n")
			commands := [][]string{{"go", "test", "{affected}", "-count=1", "-timeout=45m"}}
			opts := gate.Options{Affected: []string{"go", "run", "./cmd/affected"}, ChangedFiles: []string{"core/a.go"}, Timeout: time.Minute}
			calls := 0
			_, err := runNativeGate(t.Context(), root, commands, opts, func(_ context.Context, dir string, args [][]string, options gate.Options) (gate.Report, error) {
				calls++
				if dir != root || options.Timeout != opts.Timeout || !slices.Equal(options.ChangedFiles, opts.ChangedFiles) {
					t.Error("gate context changed", dir, options)
				}
				for i, actual := range [][]string{options.Affected, args[0]} {
					raw := opts.Affected
					if i == 1 {
						raw = commands[0]
					}
					if module == "example.test/other" {
						if !slices.Equal(actual, raw) {
							t.Error("other module rewritten", actual)
						}
					} else if !slices.Contains(actual, "-trimpath") || !strings.Contains(strings.Join(actual, " "), "config.BuildSourceRoot="+root) || !slices.Equal(actual[len(actual)-len(raw)+2:], raw[2:]) {
						t.Error("native command not prepared", actual)
					}
				}
				return gate.Report{Passed: true, Commands: []gate.CommandResult{{Argv: args[0]}}}, nil
			})
			if err != nil || calls != 1 || !slices.Equal(commands[0], []string{"go", "test", "{affected}", "-count=1", "-timeout=45m"}) || !slices.Equal(opts.Affected, []string{"go", "run", "./cmd/affected"}) {
				t.Fatal("declaration or run changed", err, calls, commands, opts)
			}
		})
	}
	t.Run("unused selectors", checkUnusedGoSelector)
}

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
			if !slices.Equal(options.Affected, opts.Affected) || !slices.Contains(args[0], "-trimpath") {
				t.Error("unused selector changed or test not prepared", args, options)
			}
			return gate.Report{Passed: true}, nil
		})
		if err != nil || calls != 1 {
			t.Fatal("unused conflicting selector blocked gate", all, err, calls)
		}
	}
}
