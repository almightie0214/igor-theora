package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestGateSkipDefinition(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		commands [][]string
		want     bool
	}{
		{name: "single", commands: [][]string{{"go", "test", "{affected}", "-count=1"}}, want: true},
		{name: "full_checks", commands: [][]string{{"go", "build", "./..."}, {"go", "vet", "./..."}, {"go", "test", "{affected}"}, {"go", "run", "./cmd/structurecheck"}}, want: true},
		{name: "two_tests", commands: [][]string{{"go", "test", "{affected}", "-run", "Unit"}, {"go", "test", "{affected}", "-run", "Integration"}}},
		{name: "other_affected_check", commands: [][]string{{"go", "vet", "{affected}"}, {"go", "test", "{affected}"}}},
		{name: "unrelated_test", commands: [][]string{{"go", "test", "{affected}"}, {"go", "test", "./fixed"}}},
		{name: "only_other_affected", commands: [][]string{{"go", "vet", "{affected}"}, {"go", "test", "./..."}}},
		{name: "no_tests", commands: [][]string{{"go", "vet", "{affected}"}}},
		{name: "no_affected", commands: [][]string{{"go", "test", "./..."}}},
		{name: "empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := gateSkipDefinition(tc.commands); got != tc.want {
				t.Fatalf("eligible=%v want=%v for %v", got, tc.want, tc.commands)
			}
		})
	}
}

func TestGateSkipPlan(t *testing.T) {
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

// Echo stdin through the existing affected process before interpreting it. The
// trace is the input consumed by selection, not a reconstructed expected diff.
func TestGateSkipProcess(t *testing.T) {
	for i, arg := range os.Args {
		if arg != "--" {
			continue
		}
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			os.Exit(9)
		}
		echo, err := gate.RunCommand(context.Background(), ".", engineAffectedArgs("select"), gate.Options{Stdin: string(data)})
		if err != nil || os.WriteFile(os.Args[i+1], echo.Stdout, 0600) != nil {
			os.Exit(9)
		}
		selected := make(map[string]bool)
		for _, file := range strings.Fields(string(echo.Stdout)) {
			if !strings.HasSuffix(file, ".go") {
				selected["./a"], selected["./b"] = true, true
			} else {
				selected["./"+path.Dir(file)] = true
			}
		}
		for _, pkg := range []string{"./a", "./b"} {
			if selected[pkg] {
				fmt.Println(pkg)
			}
		}
		os.Exit(0)
	}
}

type skipGateInputs struct{ options []gate.Options }

func (g *skipGateInputs) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	g.options = append(g.options, opts)
	return gate.Run(ctx, dir, commands, opts)
}

func newSkipFixture(t *testing.T, tests ...[]string) (*fixture, *attemptState, string) {
	f := newFixture(t, oneTask(), nil)
	inputs := &skipGateInputs{}
	f.deps.Gate, f.e.deps.Gate = inputs, inputs
	setAffectedGate(t, f, "select")
	trace := filepath.Join(t.TempDir(), "stdin")
	if len(tests) == 0 {
		tests = [][]string{{"go", "test", "{affected}", "-count=1"}}
	}
	commands := append([][]string{{"go", "build", "./..."}, {"go", "vet", "./..."}}, tests...)
	commands = append(commands, engineAffectedArgs("args", "structure ran"))
	definition := map[string]any{
		"affected": []string{os.Args[0], "-test.run=^TestGateSkipProcess$", "--", trace},
		"commands": commands,
	}
	data, err := json.Marshal(definition)
	if err != nil {
		t.Fatal(err)
	}
	f.write("theora.gate.json", string(data))
	f.write("go.mod", "module example.test/skip\n\ngo 1.23\n")
	f.write("a/a.go", "package a\nconst Value = 0\n")
	f.write("b/b.go", "package b\nconst Value = 0\n")
	f.write("a/a_test.go", "package a\nimport \"testing\"\nfunc TestValue(t *testing.T) { if Value < 0 { t.Fatal(Value) } }\n")
	f.write("b/b_test.go", "package b\nimport \"testing\"\nfunc TestValue(t *testing.T) { if Value == 1 { t.Fatal(Value) } }\n")
	f.base = f.commit(nil)
	f.moveMain(f.base)
	a := seedSubmittedAttempt(t, f)
	writeSkipTree(t, a, "a/a.go", "package a\nconst Value = 1\n")
	writeSkipTree(t, a, "b/b.go", "package b\nconst Value = 1\n")
	captureSkip(t, f, a)
	return f, a, trace
}

func writeSkipTree(t *testing.T, a *attemptState, file, text string) {
	if err := os.WriteFile(filepath.Join(a.worktree, file), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func captureSkip(t *testing.T, f *fixture, a *attemptState) {
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
}

func runSkipGate(t *testing.T, f *fixture, a *attemptState, tree string, merged bool, compared ...string) store.Run {
	err := f.e.stage(f.ctx, a, "gate", func() error { return f.e.gate(f.ctx, a, tree, a.candidate, merged, compared...) })
	if err != nil {
		if failure(err) != graph.GateFailed {
			t.Fatal(err)
		}
		if closeErr := f.e.closeStage(f.ctx, a, err, ""); closeErr != nil {
			t.Fatal(closeErr)
		}
	}
	runs := runsAt(f.runs("t1"), "gate")
	return runs[len(runs)-1]
}

func TestGateSkipsPassedPackages(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"incremental", "capture_sync", "gate_changed", "restart"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f, a, trace := newSkipFixture(t)
			first := runSkipGate(t, f, a, a.worktree, false)
			if first.Failure != graph.GateFailed || a.priorGate == nil || a.priorGate.runID != first.ID {
				t.Fatalf("first gate: %+v", first)
			}
			previous := a.candidate
			if mode == "restart" {
				f.e = New(f.deps)
				var err error
				a, err = f.e.restartAttempt(f.ctx, f.task("t1"))
				if err != nil {
					t.Fatal(err)
				}
				if a.priorGate != nil {
					t.Fatal("restart retained prior gate")
				}
			}
			a.round = 2
			writeSkipTree(t, a, "b/b.go", "package b\nconst Value = 2\n")
			if mode == "capture_sync" {
				f.write("external.txt", "upstream\n")
				f.commit(nil)
				f.moveMain("HEAD")
			}
			if mode == "gate_changed" {
				data, err := os.ReadFile(filepath.Join(a.worktree, "theora.gate.json"))
				if err != nil {
					t.Fatal(err)
				}
				writeSkipTree(t, a, "theora.gate.json", string(data)+"\n")
			}
			captureSkip(t, f, a)
			if mode == "capture_sync" && a.base == first.BaseCommit {
				t.Fatal("capture did not sync base")
			}
			second := runSkipGate(t, f, a, a.worktree, false)
			if a.priorGate.runID != second.ID || !a.priorGate.report.Passed {
				t.Fatal("successful candidate gate was not remembered")
			}
			assertSkipRun(t, f, a, first, second, trace, previous, mode == "incremental")
		})
	}
}

func assertSkipRun(t *testing.T, f *fixture, a *attemptState, first, second store.Run, trace, previous string, incremental bool) {
	var result struct {
		Skipped  *gateSkipRecord `json:"skipped"`
		Affected []string        `json:"affected"`
		Output   string          `json:"output"`
		Passed   bool            `json:"passed"`
	}
	if err := json.Unmarshal([]byte(second.Result), &result); err != nil {
		t.Fatal(err)
	}
	base, packages := a.base, []string{"./a", "./b"}
	if incremental {
		base, packages = previous, []string{"./b"}
	}
	files, err := f.git.ChangedFiles(f.ctx, base, a.candidate)
	if err != nil {
		t.Fatal(err)
	}
	input, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	if string(input) != strings.Join(files, "\n")+"\n" {
		t.Fatalf("consumed stdin=%q want paths=%v", input, files)
	}
	if !result.Passed || !reflect.DeepEqual(result.Affected, packages) {
		t.Fatalf("second result: %+v", result)
	}
	assertSkipRecord(t, result.Skipped, result.Output, first.ID, previous+".."+a.candidate, incremental)
	if incremental {
		assertSkipCommands(t, f, second.ID)
	}
	assertSkipOptions(t, f, files, incremental)
}

func assertSkipOptions(t *testing.T, f *fixture, files []string, incremental bool) {
	options := f.e.deps.Gate.(*skipGateInputs).options
	opts := options[len(options)-1]
	var packages []string
	if incremental {
		packages = []string{"./b"}
	}
	if !reflect.DeepEqual(opts.ChangedFiles, files) || !reflect.DeepEqual(opts.Packages, packages) {
		t.Fatalf("consumed opts: %+v, want files=%v packages=%v", opts, files, packages)
	}
}

func assertSkipRecord(t *testing.T, record *gateSkipRecord, output string, firstID int64, diff string, incremental bool) {
	if !incremental {
		if record != nil || strings.HasPrefix(output, "skipped ") {
			t.Fatalf("unexpected skip: %+v %s", record, output)
		}
		return
	}
	if record == nil {
		t.Fatal("missing skip")
	}
	if record.GateRun != firstID || record.Diff != diff || !reflect.DeepEqual(record.Packages, []string{"./a"}) {
		t.Fatalf("skip: %+v", record)
	}
	if !strings.HasPrefix(output, fmt.Sprintf("skipped 1 packages passed in gate run %d: ./a\n", firstID)) {
		t.Fatal(output)
	}
}

// The emitted argv must include B, and never A, even when selection is empty.
func assertSkipCommands(t *testing.T, f *fixture, runID int64) {
	events, err := f.db.Events(f.ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind != "tool_result" {
			continue
		}
		var command gate.CommandResult
		if err := json.Unmarshal([]byte(event.Payload), &command); err != nil {
			t.Fatal(err)
		}
		if len(command.Argv) >= 2 && command.Argv[0] == "go" && command.Argv[1] == "test" {
			if !reflect.DeepEqual(command.Argv, []string{"go", "test", "./b", "-count=1"}) {
				t.Fatalf("test argv=%v", command.Argv)
			}
		}
	}
}

func TestGateSkipKeepsUnrunChecks(t *testing.T) {
	t.Parallel()
	f, a, trace := newSkipFixture(t,
		[]string{"go", "test", "{affected}", "-run", "Value", "-count=1"},
		[]string{"go", "test", "{affected}", "-run", "Integration", "-count=1"})
	writeSkipTree(t, a, "a/integration_test.go", "package a\nimport \"testing\"\nfunc TestIntegration(t *testing.T) { if Value == 1 { t.Fatal(\"integration failed\") } }\n")
	captureSkip(t, f, a)
	first := runSkipGate(t, f, a, a.worktree, false)
	if first.Failure != graph.GateFailed {
		t.Fatalf("first gate: %+v", first)
	}
	unit, complete := lastCompleteGoTest(a.priorGate.report)
	if !complete || !passedGatePackages(unit, "example.test/skip")["./a"] || unit.ExitCode == 0 {
		t.Fatalf("expected A passing and B failing in the first test command: %+v", unit)
	}
	for _, command := range a.priorGate.report.Commands {
		if strings.Contains(strings.Join(command.Argv, " "), "-run Integration") {
			t.Fatalf("first gate ran Integration after Unit failure: %+v", command)
		}
	}
	a.round = 2
	writeSkipTree(t, a, "b/b.go", "package b\nconst Value = 2\n")
	captureSkip(t, f, a)
	second := runSkipGate(t, f, a, a.worktree, false)
	if second.Failure != graph.GateFailed || a.priorGate.report.Passed {
		t.Fatalf("unrun A Integration check was bypassed: %+v", second)
	}
	commands := a.priorGate.report.Commands
	integration := commands[len(commands)-1]
	if !reflect.DeepEqual(integration.Argv, []string{"go", "test", "./a", "./b", "-run", "Integration", "-count=1"}) ||
		integration.ExitCode == 0 || !strings.Contains(string(integration.Stdout), "integration failed") {
		t.Fatalf("expected A Integration to run and fail: %+v", integration)
	}
	assertGateFullSelection(t, f, a, second, trace)
}

func assertGateFullSelection(t *testing.T, f *fixture, a *attemptState, run store.Run, trace string) {
	var result struct {
		Skipped  *gateSkipRecord `json:"skipped"`
		Affected []string        `json:"affected"`
		Output   string          `json:"output"`
	}
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Affected, []string{"./a", "./b"}) {
		t.Fatalf("affected=%v", result.Affected)
	}
	assertSkipRecord(t, result.Skipped, result.Output, 0, "", false)
	files, err := f.git.ChangedFiles(f.ctx, a.base, a.candidate)
	if err != nil {
		t.Fatal(err)
	}
	input, err := os.ReadFile(trace)
	if err != nil || string(input) != strings.Join(files, "\n")+"\n" {
		t.Fatalf("consumed stdin=%q want paths=%v err=%v", input, files, err)
	}
	assertSkipOptions(t, f, files, false)
}

func TestGateSkippedRecord(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		selected []string
		want     []string
	}{
		{name: "reselected", selected: []string{"./a"}},
		{name: "all", selected: []string{"./..."}},
		{name: "empty", selected: []string{}, want: []string{"./a"}},
		{name: "selection_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := gateSkipped(&gateSkipRecord{Packages: []string{"./a"}}, gate.Report{Affected: tc.selected})
			if tc.want == nil {
				if record != nil {
					t.Fatalf("unexpected skip: %+v", record)
				}
			} else if record == nil || !reflect.DeepEqual(record.Packages, tc.want) {
				t.Fatalf("record=%+v", record)
			}
		})
	}
}

func TestGateSkipRetriesUnchangedFailure(t *testing.T) {
	t.Parallel()
	f, a, trace := newSkipFixture(t)
	first := runSkipGate(t, f, a, a.worktree, false)
	previous := a.candidate
	a.round = 2
	captureSkip(t, f, a)
	second := runSkipGate(t, f, a, a.worktree, false)
	if second.Failure != graph.GateFailed {
		t.Fatalf("unchanged failure bypassed: %+v", second)
	}
	input, err := os.ReadFile(trace)
	if err != nil || len(input) != 0 {
		t.Fatalf("incremental stdin=%q err=%v", input, err)
	}
	var result struct {
		Skipped *gateSkipRecord `json:"skipped"`
		Output  string          `json:"output"`
	}
	if err := json.Unmarshal([]byte(second.Result), &result); err != nil {
		t.Fatal(err)
	}
	assertSkipRecord(t, result.Skipped, result.Output, first.ID, previous+".."+a.candidate, true)
	assertSkipCommands(t, f, second.ID)
	options := f.e.deps.Gate.(*skipGateInputs).options
	if !reflect.DeepEqual(options[len(options)-1].Packages, []string{"./b"}) {
		t.Fatal("failed B was not added")
	}
}

func TestMergedGateIgnoresSkipPlan(t *testing.T) {
	t.Parallel()
	f, a, trace := newSkipFixture(t)
	first := runSkipGate(t, f, a, a.worktree, false)
	prior, previous := a.priorGate, a.candidate
	a.round = 2
	writeSkipTree(t, a, "b/b.go", "package b\nconst Value = 2\n")
	captureSkip(t, f, a)
	tree, err := f.git.PrepareIntegration(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.git.Local(f.ctx, tree, "checkout", "--detach", a.candidate); err != nil {
		t.Fatal(err)
	}
	merged := runSkipGate(t, f, a, tree, true, a.base, a.candidate)
	assertSkipRun(t, f, a, first, merged, trace, previous, false)
	if a.priorGate != prior {
		t.Fatal("merged gate replaced candidate history")
	}
	next := runSkipGate(t, f, a, a.worktree, false)
	assertSkipRun(t, f, a, first, next, trace, previous, true)
}
