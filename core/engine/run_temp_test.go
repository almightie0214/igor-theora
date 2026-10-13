package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

type runTempGate struct {
	run func(gate.Options) (gate.Report, error)
}

func (g runTempGate) Run(_ context.Context, _ string, _ [][]string, opts gate.Options) (gate.Report, error) {
	return g.run(opts)
}

func TestGateRunGetsRunTemp(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"pass", "budget", "failed", "error", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			f.setGate([]string{"go", "test"})
			task := f.task("t1")
			task.Attempt = 1
			a := &attemptState{task: task, round: 1, base: f.base, candidate: f.base, worktree: f.dir}
			if mode == "budget" {
				a.budgetFile = filepath.Join(f.dir, "budget.json")
			}
			var dir string
			called := false
			runErr := errors.New("gate command error")
			f.e.deps.Gate = runTempGate{run: func(opts gate.Options) (gate.Report, error) {
				called = true
				dir = filepath.Join(f.dir, ".theora", "tmp", fmt.Sprintf("run-%d-gate", a.runID))
				if a.runID == 0 {
					t.Fatal("gate stage did not allocate a run")
				}
				for _, key := range []string{"TMP", "TEMP", "TMPDIR"} {
					if opts.Env[key] != dir {
						t.Fatalf("%s=%q want %q", key, opts.Env[key], dir)
					}
				}
				if opts.Env["THEORA_BUDGET_FILE"] != a.budgetFile {
					t.Fatalf("budget env=%v", opts.Env)
				}
				if info, err := os.Stat(dir); err != nil || !info.IsDir() {
					t.Fatalf("run temp unavailable during gate: %v", err)
				}
				if err := os.WriteFile(filepath.Join(dir, "child.txt"), []byte("temporary"), 0600); err != nil {
					t.Fatal(err)
				}
				if mode == "error" {
					return gate.Report{}, runErr
				}
				if mode == "canceled" {
					f.cancel()
					return gate.Report{}, context.Canceled
				}
				return gate.Report{Passed: mode != "failed"}, nil
			}}
			err := f.e.stage(f.ctx, a, "gate", func() error { return f.e.gate(f.ctx, a, f.dir, f.base, false) })
			wantError := mode == "failed" || mode == "error" || mode == "canceled"
			if !called || (err != nil) != wantError {
				t.Fatalf("called=%v error=%v", called, err)
			}
			if mode == "error" && !errors.Is(err, runErr) || mode == "canceled" && !errors.Is(err, context.Canceled) {
				t.Fatalf("gate cause lost: %v", err)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("run temp remains after gate: %v", err)
			}
		})
	}
}

func TestGateRunTempCreationFailure(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.setGate([]string{"go", "test"})
	f.write(filepath.Join(".theora", "tmp"), "not a directory")
	f.e.deps.Gate = runTempGate{run: func(gate.Options) (gate.Report, error) {
		t.Fatal("gate called without temporary directory")
		return gate.Report{}, nil
	}}
	a := &attemptState{runID: 1, base: f.base, candidate: f.base}
	if _, _, err := f.e.runGate(f.ctx, a, f.dir, f.base, nil, false, nil); err == nil {
		t.Fatal("expected temporary directory creation error")
	}
}

func TestRunTempWithoutRunID(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.setGate([]string{"go", "test"})
	called := false
	f.e.deps.Gate = runTempGate{run: func(opts gate.Options) (gate.Report, error) {
		called = true
		for _, key := range []string{"TMP", "TEMP", "TMPDIR"} {
			if _, ok := opts.Env[key]; ok {
				t.Fatalf("zero run overrides %s", key)
			}
		}
		return gate.Report{Passed: true}, nil
	}}
	a := &attemptState{task: graph.Task{GoalID: "g1", ID: "t1"}, base: f.base, candidate: f.base}
	if _, _, err := f.e.runGate(f.ctx, a, f.dir, f.base, nil, false, nil); err != nil || !called {
		t.Fatalf("called=%v err=%v", called, err)
	}
	if spec := f.e.agentSpec(f.ctx, a, "implementer"); spec.TempDir != "" {
		t.Fatalf("zero run temp=%q", spec.TempDir)
	}
}

func TestAgentSpecGetsRoleTemp(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	a := &attemptState{task: f.task("t1"), runID: 42, worktree: f.dir}
	for _, role := range []string{"implementer", "reviewer", "maestro", "designer", "briefer", "curator", "babysitter"} {
		spec := f.e.agentSpec(f.ctx, a, role)
		if want := filepath.Join(f.dir, ".theora", "tmp", "run-42-"+role); spec.TempDir != want {
			t.Fatalf("%s temp=%q want %q", role, spec.TempDir, want)
		}
	}
}

func TestResetRemovesRunTemp(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	for _, path := range []string{"run-1-gate/x", "run-2-implementer/x", "keep/x", "other-run-3/x"} {
		f.write(filepath.Join(".theora", "tmp", filepath.FromSlash(path)), "temporary")
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"run-1-gate", "run-2-implementer"} {
		if _, err := os.Stat(filepath.Join(f.dir, ".theora", "tmp", name)); !os.IsNotExist(err) {
			t.Fatalf("%s remains after Reset: %v", name, err)
		}
	}
	for _, name := range []string{"keep", "other-run-3"} {
		data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "tmp", name, "x"))
		if err != nil || string(data) != "temporary" {
			t.Fatalf("%s changed: %q %v", name, data, err)
		}
	}
}
