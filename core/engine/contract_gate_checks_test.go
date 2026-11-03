package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing/synctest"
)

type combinedChecksGate struct {
	mode     string
	module   string
	commands [][][]string
	options  []gate.Options
	selected []string
	failArgv []string
}

func (g *combinedChecksGate) Run(_ context.Context, _ string, commands [][]string, opts gate.Options) (gate.Report, error) {
	commands, opts, r := g.plan(commands, opts)
	for i, argv := range commands {
		var option gate.CommandOptions
		if i < len(opts.CommandOptions) {
			option = opts.CommandOptions[i]
		}
		command := gate.CommandResult{Label: option.Label, ExpectFailure: option.ExpectFailure}
		packages := []string{}
		for _, arg := range argv {
			if arg == "{affected}" && !option.LiteralArgs {
				command.Argv = append(command.Argv, r.Affected...)
				packages = append(packages, r.Affected...)
			} else {
				command.Argv = append(command.Argv, arg)
			}
		}
		command.Stdout = combinedChecksOutput(packages, g.mode)
		if g.module != "" {
			command.Stdout = []byte(strings.ReplaceAll(string(command.Stdout), "example.org/project", g.module))
		}
		if option.ExpectFailure || g.mode == "failure" || reflect.DeepEqual(command.Argv, g.failArgv) {
			command.ExitCode = 1
		}
		command.StdoutTruncated = g.mode == "truncated"
		r.Commands = append(r.Commands, command)
		if g.mode == "start" {
			r.Commands[len(r.Commands)-1].ExitCode = -1
			return r, fmt.Errorf("start Go command")
		}
		if command.ExitCode != 0 && !option.ExpectFailure {
			r.Passed = false
			return r, nil
		}
	}
	return r, nil
}

func (g *combinedChecksGate) plan(commands [][]string, opts gate.Options) ([][]string, gate.Options, gate.Report) {
	selection := g.selected
	if selection == nil {
		selection = []string{"./gate"}
	}
	selected := map[string]bool{}
	for _, pkg := range append(append([]string(nil), selection...), opts.Packages...) {
		selected[pkg] = true
	}
	r := gate.Report{Passed: true, Commands: []gate.CommandResult{{Argv: opts.Affected, Stdout: []byte(strings.Join(selection, "\n") + "\n")}}}
	for pkg := range selected {
		r.Affected = append(r.Affected, pkg)
	}
	sort.Strings(r.Affected)
	if opts.Plan != nil {
		var extra []string
		commands, extra = opts.Plan(r.Affected)
		opts.Packages = append(opts.Packages, extra...)
		for _, pkg := range extra {
			selected[pkg] = true
		}
		r.Affected = nil
		for pkg := range selected {
			r.Affected = append(r.Affected, pkg)
		}
		sort.Strings(r.Affected)
	}
	g.commands = append(g.commands, commands)
	g.options = append(g.options, opts)
	return commands, opts, r
}

func combinedChecksOutput(packages []string, mode string) []byte {
	if mode == "incomplete" {
		return []byte("no package summaries\n")
	}
	seen := make(map[string]bool)
	var text strings.Builder
	for _, pkg := range packages {
		if pkg == "./..." {
			pkg = "./gate"
		}
		pkg = strings.TrimSuffix(pkg, "/...")
		if seen[pkg] || mode == "missing" && pkg == "./extra" || mode == "partial_all" && pkg == "./gate" {
			continue
		}
		seen[pkg] = true
		name := "example.org/project"
		if strings.HasPrefix(pkg, "./") {
			name += "/" + strings.TrimPrefix(pkg, "./")
		} else if pkg != "." {
			name = pkg
		}
		if mode == "no_tests" {
			fmt.Fprintf(&text, "? %s [no test files]\n", name)
		} else {
			fmt.Fprintf(&text, "ok %s 0.01s\n", name)
		}
	}
	return []byte(text.String())
}

func combinedChecksFixture(t *testing.T, mode string) (*fixture, *attemptState, *combinedChecksGate) {
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"go.mod": "module example.org/project\n", "theora.gate.json": `{"affected":["select"],"commands":[["go","test","{affected}","-count=1","-timeout=45m"]]}`, "pkg/cause.go": "bad\n"})
	f.moveMain(f.base)
	a := f.e.newAttempt(f.task("t1"), nil)
	a.task.Attempt = 1
	a.worktree, a.base, a.round = f.dir, f.base, 1
	a.candidate = f.commit(map[string]string{"pkg/cause.go": "fixed\n"})
	a.submit = &agent.Submit{}
	a.task.Checks = [][]string{{"go", "test", "./gate", "-count=1", "-timeout=45m"}, {"go", "test", "./extra", "-run", "TestOne/sub", "-count=1", "-timeout=45m"}}
	g := &combinedChecksGate{mode: mode}
	f.e.deps.Gate = g
	return f, a, g
}

func caseCombinedTaskChecks(t *testing.T) {
	for _, mode := range []string{"candidate", "merged", "pair", "separate", "other_root"} {
		t.Run("prepared_"+mode, parallelFixtureBubble(func(t *testing.T) { checkPreparedTaskChecks(t, mode) }))
	}
	for _, selection := range []string{"example.org/project/gate", "./gate/...", "example.net/dep", "./gate/main_test.go", "-run=TestFast"} {
		t.Run("selector_"+selection, parallelFixtureBubble(func(t *testing.T) { checkCombinedSelector(t, selection) }))
	}
	t.Run("review", checkCombinedReview)
	t.Run("checks_key", checkCombinedCheckKey)
	t.Run("default_goflags", checkCombinedDefaultGoFlags)
	for _, mode := range []string{"cached", "focused"} {
		t.Run(mode+"_gate", parallelFixtureBubble(func(t *testing.T) { checkSeparateGateOptions(t, mode) }))
	}
	for _, tc := range []combinedCheckCase{
		{"pass", "./gate", false}, {"all", "./...", false}, {"current", ".", false}, {"no_tests", "./gate", false},
		{"failure", "./gate", true}, {"truncated", "./gate", true}, {"incomplete", "./gate", true},
		{"missing", "./gate", true}, {"partial_all", "./...", true}, {"start", "./gate", true},
		{"merged", "./gate", false}, {"pair", "./gate", false},
	} {
		t.Run(tc.mode, parallelFixtureBubble(func(t *testing.T) { checkCombinedTaskChecks(t, tc) }))
	}
	for _, args := range [][]string{
		{"-race"}, {"-count=2"}, {"-timeout=1m"}, {"-run", "["}, {"-run", "Test", "-run", "Other"},
	} {
		t.Run(strings.Join(args, "_"), parallelFixtureBubble(func(t *testing.T) { checkSeparateTaskChecks(t, args) }))
	}
	t.Run("default_timeout", parallelFixtureBubble(func(t *testing.T) { checkSeparateTaskChecks(t, nil) }))
}

type combinedCheckCase struct {
	mode, first string
	failed      bool
}

func checkCombinedTaskChecks(t *testing.T, tc combinedCheckCase) {

	f, a, g := combinedChecksFixture(t, tc.mode)
	a.task.Checks[0][2] = tc.first
	if tc.first == "." {
		a.task.Checks[0] = []string{"go", "test", "-count=1", "-timeout=45m"}
	}
	prefix := 0
	if tc.mode == "pair" {
		a.submit.Adjacent = []agent.Adjacent{{File: "pkg/cause.go", Rule: "2a", Check: a.task.Checks[0]}}
		prefix = 2
	}
	err := recordedRepositoryGate(f, a, tc.mode == "merged")
	if (failure(err) == graph.GateFailed) != tc.failed {
		t.Fatalf("gate failure=%v want=%t", err, tc.failed)
	}
	wantPackages := []string{tc.first, "./extra"}
	if tc.mode == "merged" {
		wantPackages = nil
	}
	if len(g.commands) != 1 || len(g.commands[0]) != 1+prefix || !reflect.DeepEqual(g.options[0].Packages, wantPackages) {
		t.Fatalf("checks were not combined once: %v %+v", g.commands, g.options)
	}
	checkCombinedRecord(t, f, a, prefix+2, tc.failed, tc.mode == "merged")
}

func checkCombinedRecord(t *testing.T, f *fixture, a *attemptState, event int, failed, merged bool) {
	rows := runsAt(f.runs("t1"), "gate")
	var result struct {
		Combined []struct {
			Argv      []string `json:"argv"`
			Event     int      `json:"output_event"`
			Fulfilled bool     `json:"fulfilled"`
		} `json:"combined_checks"`
	}
	if err := json.Unmarshal([]byte(rows[0].Result), &result); err != nil {
		t.Fatal(err)
	}
	if merged {
		if len(result.Combined) != 0 {
			t.Fatal("checks leaked into merge", result)
		}
		return
	}
	if len(result.Combined) != 2 {
		t.Fatal("missing check linkage", rows[0].Result)
	}
	for i, entry := range result.Combined {
		if !reflect.DeepEqual(entry.Argv, a.task.Checks[i]) || entry.Event != event || (!failed && !entry.Fulfilled) {
			t.Fatal("incorrect check linkage", entry)
		}
	}
	if failed && result.Combined[1].Fulfilled {
		t.Fatal("incomplete or failed output promoted", result)
	}
	raw, err := f.db.ToolOutput(f.ctx, ref(a.task), fmt.Sprintf("gate-%d-%d", rows[0].ID, event))
	if err != nil {
		t.Fatal(err)
	}
	if !failed {
		requireText(t, raw, "example.org/project/extra")
		requireText(t, a.gateOutput, "Task check", "actual [\"go\",\"test\"", fmt.Sprintf(`read_output "gate-%d-%d"`, rows[0].ID, event))
	}
}

func checkSeparateTaskChecks(t *testing.T, args []string) {

	f, a, g := combinedChecksFixture(t, "pass")
	check := []string{"go", "test", "./extra", "-count=1"}
	if len(args) > 0 {
		check = []string{"go", "test", "./extra", "-timeout=45m"}
		check = append(check, args...)
	}
	a.task.Checks = [][]string{check}
	if err := recordedRepositoryGate(f, a, false); err != nil {
		t.Fatal(err)
	}
	if len(g.commands[0]) != 2 || !reflect.DeepEqual(g.commands[0][1], check) || len(g.options[0].Packages) != 0 {
		t.Fatal("different or invalid check was combined", g.commands, g.options)
	}
}

// 기본 GOFLAGS=-trimpath를 넣어도 gate 재사용·checks 편입 판정은 변하지 않는다.
func checkCombinedDefaultGoFlags(t *testing.T) { synctest.Test(t, bubblecheckCombinedDefaultGoFlags) }

func bubblecheckCombinedDefaultGoFlags(t *testing.T) {
	t.Setenv("GOFLAGS", "")
	if err := os.Unsetenv("GOFLAGS"); err != nil {
		t.Fatal(err)
	}
	f, a, g := combinedChecksFixture(t, "pass")
	if err := recordedRepositoryGate(f, a, false); err != nil {
		t.Fatal(err)
	}
	if len(g.commands[0]) != 1 || !reflect.DeepEqual(g.options[0].Packages, []string{"./gate", "./extra"}) {
		t.Fatal("default GOFLAGS disabled check inclusion", g.commands, g.options)
	}
}

func checkCombinedCheckKey(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecheckCombinedCheckKey) }

func bubblecheckCombinedCheckKey(t *testing.T) {

	f, a, g := combinedChecksFixture(t, "pass")
	if err := recordedRepositoryGate(f, a, false); err != nil {
		t.Fatal(err)
	}
	original := a.gateOutput
	f.e = New(f.e.deps)
	a.priorGate = nil
	if passed, err := f.e.candidatePassed(f.ctx, a); err != nil || !passed || a.gateOutput != original {
		t.Fatalf("restart did not retain exact candidate evidence: passed=%t err=%v", passed, err)
	}
	a.task.Checks[1] = []string{"go", "test", "./extra", "-run=TestChanged", "-count=1", "-timeout=45m"}
	if passed, err := f.e.candidatePassed(f.ctx, a); err != nil || passed {
		t.Fatalf("changed checks reused old evidence: passed=%t err=%v", passed, err)
	}
	if err := f.e.roundGate(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if len(g.commands) != 2 || len(runsAt(f.runs("t1"), "gate")) != 2 {
		t.Fatal("new check did not run against the same candidate", g.commands)
	}
	requireText(t, a.gateOutput, "TestChanged", "fulfilled=true")
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
}

func checkCombinedReview(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecheckCombinedReview) }

func bubblecheckCombinedReview(t *testing.T) {

	tasks := oneTask()
	tasks[0].Checks = [][]string{{"go", "test", "./extra", "-run=TestRequired", "-count=1", "-timeout=45m"}}
	f := newFixture(t, tasks, nil)
	f.base = f.commit(map[string]string{"go.mod": "module example.org/project\n", "theora.gate.json": `{"affected":["select"],"commands":[["go","test","{affected}","-count=1","-timeout=45m"]]}`})
	f.moveMain(f.base)
	g := &combinedChecksGate{mode: "pass"}
	f.e.deps.Gate = g
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		rows := runsAt(f.runs("t1"), "gate")
		if n == 0 {
			requireText(t, requestText(req), "Task checks:", "TestRequired", "fulfilled=true", "actual [\"go\",\"test\",\"./extra\",\"./gate\"")
			return response(toolCall("read_output", map[string]any{"call_id": fmt.Sprintf("gate-%d-2", rows[0].ID)})), nil
		}
		requireText(t, req.Items[len(req.Items)-1].Output, "example.org/project/extra", "example.org/project/gate")
		return passReview(), nil
	})
	f.done()
	if len(g.commands) != 1 || len(g.commands[0]) != 1 || f.provider.count("t1/reviewer") != 2 {
		t.Fatal("combined evidence did not reach reviewer exactly once", g.commands)
	}
}

func checkSeparateGateOptions(t *testing.T, mode string) {

	f, a, g := combinedChecksFixture(t, "pass")
	argv := []string{"go", "test", "{affected}", "-timeout=45m"}
	if mode == "focused" {
		argv = append(argv, "-count=1", "-run=TestOther")
	}
	data, _ := json.Marshal(map[string]any{"affected": []string{"select"}, "commands": [][]string{argv}})
	a.base = f.commit(map[string]string{"theora.gate.json": string(data)})
	a.candidate = f.commit(map[string]string{"changed.go": "next\n"})
	if err := recordedRepositoryGate(f, a, false); err != nil {
		t.Fatal(err)
	}
	if len(g.commands[0]) != 3 || !reflect.DeepEqual(g.commands[0][1:], a.task.Checks) || len(g.options[0].Packages) != 0 {
		t.Fatal("weaker gate implied full uncached check", g.commands, g.options)
	}
}

func checkCombinedSelector(t *testing.T, selection string) {

	f, a, g := combinedChecksFixture(t, "pass")
	g.selected = []string{selection}
	combined := selection == "example.org/project/gate" || selection == "./gate/..."
	if err := recordedRepositoryGate(f, a, false); err != nil {
		t.Fatal("valid gate failed after selection", err)
	}
	want := 3
	if combined {
		want = 1
		checkCombinedRecord(t, f, a, 2, false, false)
	} else {
		if !reflect.DeepEqual(g.commands[0][1:], a.task.Checks) {
			t.Fatal("unknown selection lost literal checks", g.commands)
		}
		var result struct {
			Combined []any `json:"combined_checks"`
		}
		if err := json.Unmarshal([]byte(runsAt(f.runs("t1"), "gate")[0].Result), &result); err != nil || len(result.Combined) != 0 {
			t.Fatal("unknown selection promoted", result, err)
		}
	}
	if len(g.commands[0]) != want {
		t.Fatal("selection changed execution count", g.commands)
	}
}

func preparedTaskFixture(t *testing.T, mode string) (*fixture, *attemptState, *combinedChecksGate) {
	f, a, g := combinedChecksFixture(t, "pass")
	g.module = "github.com/almightie0214/igor-theora"
	definition := `{"affected":["go","run","./cmd/affected"],"commands":[["go","test","{affected}","-count=1","-timeout=45m"]]}`
	a.base = f.commit(map[string]string{"go.mod": "module " + g.module + "\n", "theora.gate.json": definition})
	a.candidate = f.commit(map[string]string{"pkg/cause.go": "fixed again\n"})
	if mode == "other_root" {
		other := filepath.Join(f.dir, ".theora", "worktrees", "other")
		if err := f.git.AddWorktree(f.ctx, other, "", a.candidate); err != nil {
			t.Fatal(err)
		}
		a.task.Checks[1] = append([]string{"go", "-C", other}, a.task.Checks[1][1:]...)
	}
	if mode == "separate" {
		a.task.Checks[1] = append(a.task.Checks[1], "-tags=custom")
	}
	if mode == "pair" {
		a.submit.Adjacent = []agent.Adjacent{{File: "pkg/cause.go", Rule: "2a", Check: a.task.Checks[0]}}
	}
	return f, a, g
}

func checkPreparedTaskChecks(t *testing.T, mode string) {

	f, a, g := preparedTaskFixture(t, mode)
	before, _ := json.Marshal(a.task.Checks)
	err := recordedRepositoryGate(f, a, mode == "merged")
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(a.task.Checks)
	if string(before) != string(after) {
		t.Fatal("declared checks were rewritten", string(after))
	}
	want := map[string]int{"candidate": 1, "merged": 1, "pair": 3, "separate": 2, "other_root": 2}[mode]
	if len(g.commands[0]) != want {
		t.Fatalf("raw plan lost check inclusion: %v", g.commands)
	}
	if mode == "candidate" || mode == "pair" {
		requireText(t, a.gateOutput, "fulfilled=true", "Task check")
	}
}

func checkPreparedArgv(t *testing.T, argv []string, root string) {
	physical, err := filepath.EvalSymlinks(root)
	if err != nil && !os.IsNotExist(err) {
		t.Error(err)
		return
	}
	if physical == "" {
		physical = root
	}
	text := strings.Join(argv, "\n")
	requireText(t, text, "-trimpath", "github.com/almightie0214/igor-theora/core/config.BuildSourceRoot="+physical)
	if strings.Count(text, "BuildSourceRoot=") != 1 {
		t.Error("source root injection repeated", argv)
	}
}

func isolateGoDefaults(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(name, home)
	}
	t.Setenv("GOFLAGS", "")
}

func checkInheritedGoFlags(t *testing.T) { checkGoFlagChecks(t, false) }
func checkSavedGoFlags(t *testing.T)     { checkGoFlagChecks(t, true) }

func checkGoFlagChecks(t *testing.T, saved bool) {
	for _, tc := range []struct {
		name, flags, timeout string
		check                []string
	}{
		{"run", "-run=TestFast", "45m", []string{"go", "test", "./extra", "-run=TestRequired", "-count=1", "-timeout=45m"}},
		{"count", "-count=2", "45m", []string{"go", "test", "./extra", "-timeout=45m"}},
		{"timeout_check", "-timeout=1m", "10m", []string{"go", "test", "./extra", "-count=1"}},
		{"timeout_gate", "-timeout=1m", "", []string{"go", "test", "./extra", "-count=1", "-timeout=10m"}},
	} {
		t.Run(tc.name, fixtureBubble(func(t *testing.T) {
			settings := writeGoDefaults(t, tc.flags, saved)
			f, a, g := combinedChecksFixture(t, "pass")
			if tc.timeout != "45m" {
				argv := []string{"go", "test", "{affected}", "-count=1"}
				if tc.timeout != "" {
					argv = append(argv, "-timeout="+tc.timeout)
				}
				definition, _ := json.Marshal(map[string]any{"affected": []string{"select"}, "commands": [][]string{argv}})
				a.base = f.commit(map[string]string{"theora.gate.json": string(definition)})
			}
			a.candidate = f.commit(map[string]string{"changed.go": "next\n"})
			a.task.Checks = [][]string{tc.check}
			g.failArgv = tc.check
			if err := recordedRepositoryGate(f, a, false); failure(err) != graph.GateFailed {
				t.Fatalf("inherited defaults hid failing literal check: %v", err)
			}
			if len(g.commands[0]) != 2 || !reflect.DeepEqual(g.commands[0][1], tc.check) {
				t.Fatal("inherited defaults were inferred from argv", g.commands)
			}
			checkGoDefaults(t, settings, tc.flags, g.options[0].Env)
			var result struct {
				Combined []any `json:"combined_checks"`
			}
			if err := json.Unmarshal([]byte(runsAt(f.runs("t1"), "gate")[0].Result), &result); err != nil || len(result.Combined) != 0 {
				t.Fatal("inherited defaults promoted", result, err)
			}
		}))
	}
}

func writeGoDefaults(t *testing.T, flags string, saved bool) string {
	if !saved {
		t.Setenv("GOFLAGS", flags)
		return ""
	}
	isolateGoDefaults(t)
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(dir, "go", "env")
	if err := os.MkdirAll(filepath.Dir(settings), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte("GOFLAGS="+flags+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return settings
}

func checkGoDefaults(t *testing.T, settings, flags string, env map[string]string) {
	if settings == "" {
		requireText(t, strings.Join(gate.Environment(env), "\n"), "GOFLAGS="+flags)
		return
	}
	data, err := os.ReadFile(settings)
	if err != nil || string(data) != "GOFLAGS="+flags+"\n" || os.Getenv("GOFLAGS") != "" {
		t.Fatal("saved defaults or environment changed", string(data), err)
	}
}
