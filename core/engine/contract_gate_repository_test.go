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
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

func repositoryGate(t *testing.T) string {
	data, err := os.ReadFile("../../theora.gate.json")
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
		{"go", "test", "{affected}", "-timeout=45m"},
		{"go", "run", "./cmd/theora", "uicheck"},
	}
	if !reflect.DeepEqual(definition.Commands, want) || definition.Timeout != config.Duration(time.Hour) {
		t.Fatalf("gate definition: %+v; want commands %v, timeout 60m", definition, want)
	}
	if !gateSkipDefinition(definition.Commands) {
		t.Fatal("repository gate cannot reuse passed Go packages", definition.Commands)
	}
	t.Run("wrapped_test", func(t *testing.T) {
		commands := append([][]string(nil), definition.Commands...)
		commands[5] = []string{"go", "run", "./cmd/gatetest", "-timeout=45m", "{affected}"}
		if gateSkipDefinition(commands) {
			t.Fatal("wrapped test accepted for passed-package reuse", commands)
		}
	})
}

// Selection is scripted at the Gate interface; cmd/affected owns import graph expansion.
type repositoryPackagesGate struct {
	calls     int
	truncated bool
	module    string
	selected  [][]string
}

func (g *repositoryPackagesGate) Run(_ context.Context, _ string, commands [][]string, opts gate.Options) (gate.Report, error) {
	g.calls++
	packages := map[string]bool{"./changed": true, "./reverse": true}
	if !reflect.DeepEqual(opts.ChangedFiles, []string{"changed/a.go"}) {
		for _, pkg := range []string{"./failed", "./missing", "./quiet"} {
			packages[pkg] = true
		}
	}
	for _, pkg := range opts.Packages {
		packages[pkg] = true
	}
	report := gate.Report{Passed: true, Affected: []string{}}
	for pkg := range packages {
		report.Affected = append(report.Affected, pkg)
	}
	sort.Strings(report.Affected)
	g.selected = append(g.selected, report.Affected)
	report.Commands = append(report.Commands, gate.CommandResult{Argv: opts.Affected})
	for _, argv := range commands {
		command := gate.CommandResult{}
		for _, arg := range argv {
			if arg == "{affected}" {
				command.Argv = append(command.Argv, report.Affected...)
			} else {
				command.Argv = append(command.Argv, arg)
			}
		}
		if len(argv) >= 2 && argv[0] == "go" && argv[1] == "test" {
			g.testPackages(&command, report.Affected)
			report.Passed = command.ExitCode == 0
		}
		report.Commands = append(report.Commands, command)
		if !report.Passed {
			break
		}
	}
	return report, nil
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
	f.base = f.commit(map[string]string{"go.mod": "module example.org/project\n", "theora.gate.json": definition})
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
		if strings.Contains(requestText(req), "skipped 1 packages") {
			t.Error("a gate skip audit reached the reviewer packet")
		}
		return passReview(), nil
	})
	f.done()
	want := [][]string{{"./changed", "./failed", "./missing", "./quiet", "./reverse"}, {"./changed", "./failed", "./missing", "./reverse"}}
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
	wantSkip := &gateSkipRecord{GateRun: rows[0].ID, Packages: []string{"./quiet"}, Diff: rows[0].CandidateCommit + ".." + rows[1].CandidateCommit}
	if !reflect.DeepEqual(result.Skipped, wantSkip) {
		t.Fatalf("skip audit=%+v want=%+v", result.Skipped, wantSkip)
	}
	requireText(t, rows[1].Result, fmt.Sprintf("skipped 1 packages passed in gate run %d: ./quiet", rows[0].ID))
	raw, err := f.db.ToolOutput(f.ctx, ref(f.task("t1")), fmt.Sprintf("gate-%d-7", rows[1].ID))
	if err != nil {
		t.Fatal(err)
	}
	wantArgv := append([]string{"go", "test"}, want[1]...)
	wantArgv = append(wantArgv, "-timeout=45m")
	if !reflect.DeepEqual(result.Commands[6].Argv, wantArgv) {
		t.Fatal("executed Go command", result.Commands[6].Argv)
	}
	requireText(t, raw, "example.org/project/changed", "example.org/project/reverse", "example.org/project/failed", "example.org/project/missing")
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
	want := []string{"./changed", "./failed", "./missing", "./reverse"}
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
				a.task.Checks = [][]string{{"go", "test", "./quiet", "-run=TestRequired", "-timeout=45m"}}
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
			// The gate reuses only packages its own candidate run passed; a changed Task check never widens it.
			if mode == "new_check" {
				want = []string{"./changed", "./failed", "./missing", "./reverse"}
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
