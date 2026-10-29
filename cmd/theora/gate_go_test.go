package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
)

func checkNativeGoRoot(t *testing.T) {
	testHome(t)
	t.Setenv("GOFLAGS", "")
	root, next, toolchain := t.TempDir(), t.TempDir(), t.TempDir()
	for _, dir := range []string{root, next} {
		writeTestFile(t, filepath.Join(dir, "go.mod"), "module github.com/almightie0214/igor-theora\n")
	}
	commands := [][]string{{"go", "test", "{affected}"}}
	planned := [][]string{{filepath.Join(root, "tool", "go"), "-C", next, "build", "./..."}, {"node", "test.mjs"}}
	opts := gate.Options{Env: map[string]string{"GOFLAGS": "-tags=native"}, Timeout: time.Minute, Affected: []string{"go", "run", "./cmd/affected"}}
	plans, lookups, executed := 0, 0, 0
	opts.Plan = func(packages []string) ([][]string, []string) {
		plans++
		if !slices.Equal(packages, []string{"./core/config"}) {
			t.Error("plan selection changed", packages)
		}
		return planned, nil
	}
	lookup := func(dir string, args [][]string, options gate.Options) (gate.Report, error) {
		lookups++
		wantDir, executable, flags := root, "go", "-tags=selector"
		if lookups == 2 {
			wantDir, executable, flags = next, planned[0][0], "-tags=planned"
		}
		if options.Plan != nil || options.Affected != nil || options.Timeout != opts.Timeout || options.Env["GOFLAGS"] != flags {
			t.Error("lookup options changed", options)
		}
		if dir != wantDir || len(args) != 1 || !slices.Equal(args[0], []string{executable, "env", "GOROOT"}) {
			t.Error("lookup command changed", dir, args)
		}
		return gate.Report{Passed: true, Commands: []gate.CommandResult{{ExitCode: 0, Stdout: []byte(toolchain + "\n")}}}, nil
	}
	_, err := runNativeGate(t.Context(), root, commands, opts, func(ctx context.Context, dir string, args [][]string, options gate.Options) (gate.Report, error) {
		if options.GoRoot == nil {
			return lookup(dir, args, options)
		}
		if dir != root || !slices.Contains(args[0], "-trimpath") || options.GoRoot == nil {
			t.Error("native preparation missing", dir, args)
			return gate.Report{}, errors.New("native preparation missing")
		}
		env := gate.Environment(map[string]string{"GOFLAGS": "-tags=selector"})
		if value, err := options.GoRoot(ctx, dir, options.Affected, env); err != nil || value != toolchain {
			t.Error("selector GOROOT", value, err)
			return gate.Report{}, errors.New("selector GOROOT missing")
		}
		args, _ = options.Plan([]string{"./core/config"})
		env = gate.Environment(map[string]string{"GOFLAGS": "-tags=planned"})
		for i, argv := range args {
			value, err := options.GoRoot(ctx, dir, argv, env)
			want := toolchain
			if i == 1 {
				want = ""
			}
			if err != nil || value != want {
				t.Error("planned GOROOT", argv, value, err)
				return gate.Report{}, errors.New("planned GOROOT changed")
			}
			executed++
		}
		return gate.Report{Passed: true}, nil
	})
	if err != nil || lookups != 2 || plans != 1 || executed != 2 || !slices.Equal(commands[0], []string{"go", "test", "{affected}"}) {
		t.Fatal("native GOROOT execution", err, lookups, plans, executed, commands)
	}
}

func checkNativeGoRootFailures(t *testing.T) {
	testHome(t)
	t.Setenv("GOFLAGS", "")
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "go.mod"), "module github.com/almightie0214/igor-theora\n")
	for _, row := range []struct {
		name   string
		result gate.CommandResult
		err    error
	}{
		{"exit", gate.CommandResult{ExitCode: 2, Stderr: []byte("lookup denied")}, nil},
		{"stdout truncated", gate.CommandResult{Stdout: []byte(root), StdoutTruncated: true}, nil},
		{"stderr truncated", gate.CommandResult{Stdout: []byte(root), StderrTruncated: true}, nil},
		{"execution error", gate.CommandResult{}, errors.New("lookup unavailable")},
		{"empty root", gate.CommandResult{}, nil},
		{"relative root", gate.CommandResult{Stdout: []byte("relative")}, nil},
	} {
		t.Run(row.name, func(t *testing.T) {
			lookups, executed := 0, false
			_, err := runNativeGate(t.Context(), root, [][]string{{"go", "build", "./..."}}, gate.Options{}, func(ctx context.Context, dir string, args [][]string, options gate.Options) (gate.Report, error) {
				if options.GoRoot == nil {
					lookups++
					return gate.Report{Passed: true, Commands: []gate.CommandResult{row.result}}, row.err
				}
				if _, err := options.GoRoot(ctx, dir, args[0], gate.Environment(options.Env)); err != nil {
					return gate.Report{}, err
				}
				executed = true
				return gate.Report{Passed: true}, nil
			})
			if err == nil || lookups != 1 || executed {
				t.Fatal("failed GOROOT query allowed command", err, lookups, executed)
			}
			if row.err != nil && !errors.Is(err, row.err) {
				t.Fatal("lookup cause lost", err)
			}
			if row.name == "exit" && !strings.Contains(err.Error(), "lookup denied") {
				t.Fatal("lookup diagnostic lost", err)
			}
		})
	}
}
