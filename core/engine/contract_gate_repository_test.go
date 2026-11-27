//theora:reads theora.gate.json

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
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

func repositoryGate(t *testing.T) string {
	data, err := os.ReadFile(filepath.Join(repoRoot(), "theora.gate.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func caseRepositoryGateDefinition(t *testing.T) {
	definition, err := config.ParseGate([]byte(repositoryGate(t)))
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"npm", "--prefix", "web", "ci", "--prefer-offline", "--no-audit", "--no-fund"},
		{"npm", "--prefix", "web", "run", "build"},
		{"go", "build", "./..."},
		{"go", "vet", "./..."},
		{"go", "run", "./cmd/structurecheck", "-root", "."},
		{"npm", "--prefix", "web", "run", "typecheck"},
		{"go", "test", "{affected}", "-timeout=0"},
		{"node", "--test", "web/scripts/*.test.mjs"},
		{"npm", "--prefix", "web", "run", "gate", "--", "lint", "{changed-file}"},
		{"npm", "--prefix", "web", "run", "gate", "--", "test", "{changed-file}"},
		{"npm", "--prefix", "web", "run", "gate", "--", "browser", "{changed-file}"},
		{"npm", "--prefix", "web", "run", "gate", "--", "e2e", "{changed-file}"},
		{"npm", "--prefix", "web", "run", "gate", "--", "uicheck", "{changed-file}"},
	}
	if !reflect.DeepEqual(definition.CommandArgvs(), want) {
		t.Fatalf("gate definition: %+v; want commands %v", definition, want)
	}
	if !definition.UsesAffected() || !definition.UsesChangedFile() || !definition.UsesChanges() {
		t.Fatal("repository gate must declare affected and changed-file selection", definition.Commands)
	}
	wantJUnit := map[int]config.GateJUnit{
		9:  {Path: "web/test-results/junit/vitest.xml", Root: "web"},
		10: {Path: "web/test-results/junit/browser.xml", Root: "web"},
		11: {Path: "web/test-results/junit/e2e.xml", Root: "web/e2e"},
	}
	for idx, expected := range wantJUnit {
		if definition.Commands[idx].JUnit == nil || *definition.Commands[idx].JUnit != expected {
			t.Fatalf("command[%d] junit=%+v want=%+v", idx, definition.Commands[idx].JUnit, expected)
		}
	}
}

// Selection is scripted at the Gate interface; cmd/affected owns import graph expansion.
type repositoryPackagesGate struct {
	calls     int
	truncated bool
	module    string
	selected  [][]string
}

func (*repositoryPackagesGate) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
}

func (g *repositoryPackagesGate) Run(_ context.Context, _ string, commands [][]string, opts gate.Options) (gate.Report, error) {
	g.calls++
	affected := g.selectAffected(commands, opts)
	g.selected = append(g.selected, affected)
	report := gate.Report{
		Passed:   true,
		Affected: affected,
		Commands: []gate.CommandResult{{Argv: opts.Affected, Selector: true}},
	}
	for i, argv := range commands {
		command := g.runCommand(argv, affected)
		command.DefinitionIndex = i
		report.Commands = append(report.Commands, command)
		if command.ExitCode != 0 {
			report.Passed = false
			break
		}
	}
	return report, nil
}

func (g *repositoryPackagesGate) selectAffected(commands [][]string, opts gate.Options) []string {
	testIdx := 0
	for i, argv := range commands {
		if len(argv) >= 2 && argv[0] == "go" && argv[1] == "test" {
			testIdx = i
			break
		}
	}
	input := opts.CommandInput(testIdx)
	packages := map[string]bool{"./changed": true, "./reverse": true}
	if !narrowGoInput(input.Changes) {
		for _, pkg := range []string{"./failed", "./missing", "./quiet"} {
			packages[pkg] = true
		}
	}
	for _, pkg := range input.Packages {
		packages[pkg] = true
	}
	affected := make([]string, 0, len(packages))
	for pkg := range packages {
		affected = append(affected, pkg)
	}
	sort.Strings(affected)
	return affected
}

// The scripted selector narrows only for the fixture's Go edit, with or without an unrelated non-Go file.
func narrowGoInput(changes []gate.FileChange) bool {
	paths := make([]string, len(changes))
	for i, change := range changes {
		paths[i] = change.Path
	}
	return reflect.DeepEqual(paths, []string{"changed/a.go"}) || reflect.DeepEqual(paths, []string{"changed/a.go", "input.json"})
}

func (g *repositoryPackagesGate) runCommand(argv, affected []string) gate.CommandResult {
	command := gate.CommandResult{}
	for _, arg := range argv {
		if arg == "{affected}" {
			command.Argv = append(command.Argv, affected...)
		} else {
			command.Argv = append(command.Argv, arg)
		}
	}
	if len(argv) >= 2 && argv[0] == "go" && argv[1] == "test" {
		g.testPackages(&command, affected)
	}
	return command
}

func (g *repositoryPackagesGate) testPackages(command *gate.CommandResult, packages []string) {
	for _, pkg := range packages {
		if g.calls == 1 && pkg == "./missing" {
			continue
		}
		status := "ok"
		if g.calls == 1 && pkg == "./failed" {
			status, command.ExitCode = "FAIL", 1
		}
		module := g.module
		if module == "" {
			module = "example.org/project"
		}
		command.Stdout = append(command.Stdout, []byte(fmt.Sprintf("%s\t%s/%s\t0.01s\n", status, module, strings.TrimPrefix(pkg, "./")))...)
	}
	command.StdoutTruncated = g.calls == 1 && g.truncated
}

func repositoryGateFixture(t *testing.T, g *repositoryPackagesGate, definition string) *fixture {
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{
		"go.mod":           "module example.org/project\n",
		"theora.gate.json": definition,
		"failed/a.go":      "package failed\n",
	})
	f.moveMain(f.base)
	f.deps.Gate, f.e.deps.Gate = g, g
	return f
}

func caseRepositoryGateRounds(t *testing.T) {
	for _, mode := range []string{"same", "root", "flags", "saved"} {
		bubble := func(t *testing.T) { checkPreparedGateReuse(t, mode) }
		t.Run("prepared_"+mode, func(t *testing.T) { synctest.Test(t, bubble) })
	}
	t.Run("rounds", caseRepositoryGateRoundsLeaf)
}

func caseRepositoryGateRoundsLeaf(t *testing.T) { synctest.Test(t, bubbleCaseRepositoryGateRoundsLeaf) }

func bubbleCaseRepositoryGateRoundsLeaf(t *testing.T) {
	g := &repositoryPackagesGate{}
	f := repositoryGateFixture(t, g, repositoryGate(t))
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("write_file", map[string]any{"path": "quiet/a.go", "content": "first\n"}),
				toolCall("write_file", map[string]any{"path": "changed/a.go", "content": "first\n"}),
				toolCall("submit", map[string]any{"summary": "first", "tests_run": []string{}})), nil
		}
		requireText(t, requestText(req), "FAIL", "example.org/project/failed")
		return writeSubmit("changed/a.go", "fixed\n"), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(requestText(req), "reused gate run") {
			t.Error("a gate skip audit reached the reviewer packet")
		}
		return passReview(), nil
	})
	f.done()
	want := [][]string{{"./changed", "./failed", "./missing", "./quiet", "./reverse"}, {"./changed", "./failed", "./reverse"}}
	if !reflect.DeepEqual(g.selected, want) {
		t.Fatalf("executed packages=%v want=%v", g.selected, want)
	}
	rows := runsAt(f.runs("t1"), "gate")
	if len(rows) != 2 || rows[0].Failure != graph.GateFailed || rows[1].Status != "succeeded" {
		t.Fatal("gate rounds", rows)
	}
	var result struct {
		Skipped  *gateSkipRecord
		Commands []struct{ Argv []string }
	}
	if err := json.Unmarshal([]byte(rows[1].Result), &result); err != nil {
		t.Fatal(err)
	}
	wantSkip := &gateSkipRecord{
		GateRun: rows[0].ID,
		Diff:    rows[0].CandidateCommit + ".." + rows[1].CandidateCommit,
		Commands: []gateSkipCommand{
			{Argv: []string{"go", "test", "{affected}", "-timeout=0"}, Range: "prior..candidate", Units: 1},
			{Argv: []string{"node", "--test", "web/scripts/*.test.mjs"}, Range: "base..candidate"},
			{Argv: []string{"npm", "--prefix", "web", "run", "gate", "--", "lint", "{changed-file}"}, Range: "base..candidate"},
			{Argv: []string{"npm", "--prefix", "web", "run", "gate", "--", "test", "{changed-file}"}, Range: "base..candidate"},
			{Argv: []string{"npm", "--prefix", "web", "run", "gate", "--", "browser", "{changed-file}"}, Range: "base..candidate"},
			{Argv: []string{"npm", "--prefix", "web", "run", "gate", "--", "e2e", "{changed-file}"}, Range: "base..candidate"},
			{Argv: []string{"npm", "--prefix", "web", "run", "gate", "--", "uicheck", "{changed-file}"}, Range: "base..candidate"},
		},
	}
	if !reflect.DeepEqual(result.Skipped, wantSkip) {
		t.Fatalf("skip audit=%+v want=%+v", result.Skipped, wantSkip)
	}
	requireText(t, rows[1].Result, fmt.Sprintf("reused gate run %d (%s..%s)", rows[0].ID, rows[0].CandidateCommit, rows[1].CandidateCommit))
	raw, err := f.db.ToolOutput(f.ctx, ref(f.task("t1")), fmt.Sprintf("gate-%d-8", rows[1].ID))
	if err != nil {
		t.Fatal(err)
	}
	wantArgv := append([]string{"go", "test"}, want[1]...)
	wantArgv = append(wantArgv, "-timeout=0")
	if !reflect.DeepEqual(result.Commands[7].Argv, wantArgv) {
		t.Fatal("executed Go command", result.Commands[7].Argv)
	}
	requireText(t, raw, "example.org/project/changed", "example.org/project/reverse", "example.org/project/failed")
	if strings.Contains(raw, "example.org/project/quiet") {
		t.Fatal("omitted package reached Go command", raw)
	}
}

func checkPreparedGateReuse(t *testing.T, mode string) {
	g := &repositoryPackagesGate{module: "github.com/almightie0214/igor-theora"}
	f := repositoryGateFixture(t, g, repositoryGate(t))
	f.base = f.commit(map[string]string{"go.mod": "module " + g.module + "\n"})
	a := f.e.newAttempt(f.task("t1"), nil)
	a.worktree, a.base = f.dir, f.base
	a.candidate = f.commit(map[string]string{"quiet/a.go": "first\n", "changed/a.go": "first\n"})
	if _, _, err := f.e.runGate(f.ctx, a, f.dir, a.base, nil, true, nil); err != nil {
		t.Fatal(err)
	}
	a.candidate = f.commit(map[string]string{"changed/a.go": "fixed\n"})
	if mode == "flags" || mode == "saved" {
		checkGoDefaults(t, writeGoDefaults(t, "-tags=changed", mode == "saved"), "-tags=changed")
	}
	root := f.dir
	if mode == "root" {
		root = t.TempDir() + "/other"
		if err := f.git.AddWorktree(f.ctx, root, "", a.candidate); err != nil {
			t.Fatal(err)
		}
	}
	_, skipped, err := f.e.runGate(f.ctx, a, root, a.base, nil, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"./changed", "./failed", "./reverse"}
	if mode != "same" {
		want = []string{"./changed", "./failed", "./missing", "./quiet", "./reverse"}
	}
	if !reflect.DeepEqual(g.selected[1], want) || (skipped != nil) != (mode == "same") {
		t.Fatalf("prepared package reuse: selected=%v skipped=%+v", g.selected, skipped)
	}
}

func caseRepositoryGateBoundaries(t *testing.T) {
	for _, mode := range []string{"base", "non_go", "truncated", "merged", "new_attempt", "restart", "new_check"} {
		bubble := func(t *testing.T) {
			g := &repositoryPackagesGate{truncated: mode == "truncated"}
			definition := repositoryGate(t)
			f := repositoryGateFixture(t, g, definition)
			a := f.e.newAttempt(f.task("t1"), nil)
			a.task.Attempt = 1
			a.worktree, a.base, a.round = f.dir, f.base, 1
			a.candidate = f.commit(map[string]string{"quiet/a.go": "first\n", "changed/a.go": "first\n"})
			if err := recordedRepositoryGate(f, a, false); failure(err) != graph.GateFailed {
				t.Fatal("first gate must fail", err)
			}
			first := a.priorGate
			if mode == "base" {
				f.resetHead(f.base)
				a.base = f.commit(map[string]string{"external.go": "new base\n"})
				f.resetHead(a.candidate)
			}
			files := map[string]string{"changed/a.go": "fixed\n"}
			if mode == "non_go" {
				files["input.json"] = "{}\n"
			}
			if mode == "new_check" {
				// A changed Task check changes only the candidate checks, never the gate's package reuse.
				a.task.Checks = [][]string{{"go", "test", "./quiet", "-run=TestRequired", "-timeout=0"}}
			}
			a.candidate, a.round = f.commit(files), 2
			if mode == "new_attempt" || mode == "restart" {
				if mode == "restart" {
					f.e = New(f.deps)
				}
				next := f.e.newAttempt(a.task, nil)
				if mode == "new_attempt" {
					next.task.Attempt++
				}
				next.worktree, next.base, next.candidate, next.round = a.worktree, a.base, a.candidate, 2
				a = next
			}
			if err := recordedRepositoryGate(f, a, mode == "merged"); err != nil {
				t.Fatal(err)
			}
			want := []string{"./changed", "./failed", "./missing", "./quiet", "./reverse"}
			// Non-Go edits and changed Task checks still reuse prior candidate gate results.
			if mode == "new_check" || mode == "non_go" {
				want = []string{"./changed", "./failed", "./reverse"}
			}
			if !reflect.DeepEqual(g.selected[1], want) {
				t.Fatalf("unsafe reuse at %s: %v %s", mode, g.selected, a.gateOutput)
			}
			if mode == "merged" && a.priorGate != first {
				t.Fatal("merged gate changed candidate memory")
			}
		}
		t.Run(mode, func(t *testing.T) { synctest.Test(t, bubble) })
	}
}

func isolateGoDefaults(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(name, home)
	}
	t.Setenv("GOFLAGS", "")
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

func checkGoDefaults(t *testing.T, settings, flags string) {
	if settings == "" {
		requireText(t, strings.Join(gate.Environment(nil), "\n"), "GOFLAGS="+flags)
		return
	}
	data, err := os.ReadFile(settings)
	if err != nil || string(data) != "GOFLAGS="+flags+"\n" || os.Getenv("GOFLAGS") != "" {
		t.Fatal("saved defaults or environment changed", string(data), err)
	}
}

func recordedRepositoryGate(f *fixture, a *attemptState, merged bool) error {
	if err := f.e.openStage(f.ctx, a, "gate"); err != nil {
		return err
	}
	err := f.e.gate(f.ctx, a, f.dir, a.base, merged)
	if closeErr := f.e.closeStage(f.ctx, a, err, ""); closeErr != nil {
		return closeErr
	}
	return err
}
