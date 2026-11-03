package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/gate"
	"reflect"
	"testing"
	"testing/synctest"
)

func caseGateSkipPlan(t *testing.T) {
	t.Parallel()
	module := "github.com/example/project"
	command := gate.CommandResult{Argv: []string{"go", "test", "./..."}, ExitCode: 1,
		Stdout: []byte("ok  \tgithub.com/example/project/core/store\t0.4s\n--- FAIL: TestBad (0.00s)\nFAIL\tgithub.com/example/project/core/engine\t0.5s\nFAIL\n")}
	prior := priorGate{base: "base", report: gate.Report{Affected: []string{"./core/store", "./core/engine", "./missing"}, Commands: []gate.CommandResult{command}}}
	cases := []struct {
		name        string
		base        string
		files       []string
		change      func(*gate.Report)
		incremental bool
		packages    []string
	}{
		{name: "complete_failure", incremental: true, packages: []string{"./core/engine", "./missing"}},
		{name: "changed_base", base: "new"},
		{name: "non_go", files: []string{"core/engine/a.go", "core/claude/testdata/input.json"}},
		{name: "module", files: []string{"go.mod"}},
		{name: "gate_definition", files: []string{"theora.gate.json"}},
		{name: "skipped", change: func(r *gate.Report) { r.Commands[0].Skipped = "no affected packages" }},
		{name: "stdout_cut", change: func(r *gate.Report) { r.Commands[0].StdoutTruncated = true }},
		{name: "stderr_cut", change: func(r *gate.Report) { r.Commands[0].StderrTruncated = true }},
		{name: "build_failed", change: func(r *gate.Report) { r.Commands[0].Stderr = []byte("FAIL\tx [build failed]\n") }},
		{name: "setup_failed", change: func(r *gate.Report) { r.Commands[0].Stdout = []byte("FAIL\tx [setup failed]\n") }},
		{name: "panic", change: func(r *gate.Report) { r.Commands[0].Stderr = []byte("panic: broken\n") }},
		{name: "timeout", change: func(r *gate.Report) {
			r.Commands[0].Stdout = []byte("ok  \tgithub.com/example/project/core/store\t0.4s\npanic: test timed out after 1m\n")
		}},
		{name: "no_test", change: func(r *gate.Report) { r.Commands[0].Argv = []string{"go", "build"} }},
		{name: "last_test_incomplete", change: func(r *gate.Report) {
			r.Commands = append(r.Commands, gate.CommandResult{Argv: []string{"go", "test"}, Skipped: "no affected packages"})
		}},
		{name: "later_structure_command", change: func(r *gate.Report) {
			r.Commands = append(r.Commands, gate.CommandResult{Argv: []string{"go", "run", "./cmd/structurecheck"}})
		}, incremental: true, packages: []string{"./core/engine", "./missing"}},
		{name: "all_passed", change: func(r *gate.Report) {
			r.Passed = true
			r.Affected = []string{"./core/store"}
			r.Commands[0].ExitCode = 0
		}, incremental: true},
		{name: "unlisted_output", change: func(r *gate.Report) {
			r.Commands[0].Stdout = []byte("? github.com/example/project/core/store [no test files]\nok  \tother/module/core/store\t0.4s\n")
		}, incremental: true, packages: []string{"./core/engine", "./core/store", "./missing"}},
		{name: "stderr_ok", change: func(r *gate.Report) { r.Commands[0].Stderr, r.Commands[0].Stdout = r.Commands[0].Stdout, nil }, incremental: true, packages: []string{"./core/engine", "./missing"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := prior
			p.report.Commands = append([]gate.CommandResult(nil), prior.report.Commands...)
			if tc.change != nil {
				tc.change(&p.report)
			}
			base, files := tc.base, tc.files
			if base == "" {
				base = "base"
			}
			if files == nil {
				files = []string{"core/engine/fix.go"}
			}
			incremental, packages := gateSkipPlan(p, base, module, files)
			if incremental != tc.incremental || !reflect.DeepEqual(packages, tc.packages) {
				t.Fatalf("plan=%v %v want=%v %v", incremental, packages, tc.incremental, tc.packages)
			}
		})
	}
	if incremental, _ := gateSkipPlan(prior, "base", "", nil); incremental {
		t.Fatal("missing module used incremental selection")
	}
}

type taskCheckPackagesGate struct {
	commands [][]string
	opts     gate.Options
}

func (g *taskCheckPackagesGate) Run(_ context.Context, _ string, commands [][]string, opts gate.Options) (gate.Report, error) {
	g.commands, g.opts = commands, opts
	return gate.Report{Affected: []string{"./passed", "./missing"}, Commands: []gate.CommandResult{
		{Argv: []string{"select"}},
		{Argv: []string{"go", "test", "./passed", "./missing"}, Stdout: []byte("ok example.org/project/passed 0.01s\n? example.org/project/missing [no test files]\n")},
		{Argv: []string{"go", "test", "./check"}, ExitCode: 1, Stdout: []byte("ok example.org/project/missing 0.01s\nFAIL example.org/project/check 0.01s\n")},
	}}, nil
}

func checkTaskCheckPackages(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecheckTaskCheckPackages)
}

func bubblecheckTaskCheckPackages(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"go.mod": "module example.org/project\n", "theora.gate.json": `{"affected":["select"],"commands":[["go","test","{affected}"]]}`})
	f.moveMain(f.base)
	first := f.commit(map[string]string{"a.go": "first\n"})
	g := &taskCheckPackagesGate{}
	f.e.deps.Gate = g
	a := &attemptState{task: f.task("t1"), worktree: f.dir, base: f.base, candidate: first}
	a.task.Checks = [][]string{{"go", "test", "./check"}}
	if _, _, _, err := f.e.runGate(f.ctx, a, f.dir, a.base, nil, true, nil); err != nil {
		t.Fatal(err)
	}
	a.candidate = f.commit(map[string]string{"b.go": "next\n"})
	if _, _, _, err := f.e.runGate(f.ctx, a, f.dir, a.base, nil, true, nil); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g.opts.ChangedFiles, []string{"b.go"}) || !reflect.DeepEqual(g.opts.Packages, []string{"./missing"}) {
		t.Fatalf("checks changed package reuse: %+v", g.opts)
	}
	if !reflect.DeepEqual(g.commands, [][]string{{"go", "test", "{affected}"}, {"go", "test", "./check"}}) {
		t.Fatal("task checks were not appended", g.commands)
	}
}
