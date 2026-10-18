package engine

import (
	"github.com/almightie0214/igor-theora/core/gate"
	"reflect"
	"testing"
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
