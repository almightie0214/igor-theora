package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

type moduleChecksGate struct {
	gate      *combinedChecksGate
	workspace bool
}

func (g moduleChecksGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	report, err := g.gate.Run(ctx, dir, commands, opts)
	for i := range report.Commands {
		command := &report.Commands[i]
		if len(command.Argv) < 2 || command.Argv[0] != "go" || command.Argv[1] != "test" {
			continue
		}
		var packages []string
		for _, arg := range command.Argv[2:] {
			if strings.HasPrefix(arg, "./") {
				packages = append(packages, arg)
			}
		}
		if !g.workspace && slices.Contains(packages, "./nested/pkg") {
			command.Stdout = nil
			command.Stderr = []byte("main module does not contain package ./nested/pkg\n")
			command.ExitCode = 1
			report.Commands, report.Passed = report.Commands[:i+1], false
			return report, nil
		}
		text := string(combinedChecksOutput(packages, "pass"))
		text = strings.ReplaceAll(text, "example.org/project/nested/pkg", "example.net/other/pkg")
		command.Stdout = []byte(strings.ReplaceAll(text, "example.org/project/vendor/example.net/dep", "example.net/dep"))
	}
	return report, err
}

func caseGoModuleChecks(t *testing.T) {
	for _, mode := range []string{"vendor_selector", "vendor_check", "vendor_gate"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkGoVendorChecks(t, mode) }))
	}
	for _, mode := range []string{"workspace_root", "workspace_parent", "workspace_check", "nested_selector", "nested_check"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkGoModuleChecks(t, mode) }))
	}
}

func goModuleChecksFixture(t *testing.T, mode string) (*fixture, *attemptState, *combinedChecksGate) {
	f, a, g := combinedChecksFixture(t, "pass")
	files := map[string]string{
		"gate/gate_test.go":   "package gate\nimport \"testing\"\nfunc TestGate(t *testing.T) {}\n",
		"extra/extra_test.go": "package extra\nimport \"testing\"\nfunc TestOne(t *testing.T) {}\n",
	}
	if strings.HasPrefix(mode, "vendor_") {
		files["go.mod"] = "module example.org/project\ngo 1.23.0\nrequire example.net/dep v0.0.0\n"
		files["vendor/modules.txt"] = "# example.net/dep v0.0.0\n## explicit; go 1.23.0\nexample.net/dep\n"
		files["vendor/example.net/dep/dep_test.go"] = "package dep\nimport \"testing\"\nfunc TestVendor(t *testing.T) {}\n"
	} else {
		files["nested/go.mod"] = "module example.net/other\n"
		files["nested/pkg/pkg.go"] = "package pkg\n"
	}
	workspace := "go 1.23\nuse (\n .\n ./nested\n)\n"
	if mode == "workspace_root" || mode == "workspace_check" {
		files["go.work"] = workspace
	}
	a.candidate = f.commit(files)
	if mode == "workspace_parent" {
		parentWorkspace := filepath.Join(filepath.Dir(f.dir), "go.work")
		workspace = fmt.Sprintf("go 1.23\nuse (\n ./%s\n ./%s/nested\n)\n", filepath.Base(f.dir), filepath.Base(f.dir))
		if err := os.WriteFile(parentWorkspace, []byte(workspace), 0600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Remove(parentWorkspace); err != nil {
				t.Error(err)
			}
		})
	}
	return f, a, g
}

func checkGoModuleChecks(t *testing.T, mode string) {
	f, a, g := goModuleChecksFixture(t, mode)
	g.selected = []string{"./nested/pkg"}
	wantCommands, wantCombined := 3, 0
	wantSeparate := a.task.Checks
	if strings.HasSuffix(mode, "_check") {
		g.selected = []string{"./gate"}
		a.task.Checks[1][2] = "./nested/pkg"
		if mode == "nested_check" {
			wantCommands, wantCombined = 2, 1
			wantSeparate = a.task.Checks[1:]
		}
	}
	workspace := strings.HasPrefix(mode, "workspace_")
	f.e.deps.Gate = moduleChecksGate{gate: g, workspace: workspace}
	err := recordedRepositoryGate(f, a, false)
	if (workspace && err != nil) || (!workspace && failure(err) != graph.GateFailed) {
		t.Fatal("planning changed the original module result", err)
	}
	if len(g.commands) != 1 || len(g.commands[0]) != wantCommands || !reflect.DeepEqual(g.commands[0][1:], wantSeparate) {
		t.Fatal("uncertain module mapping lost literal checks", g.commands)
	}
	wantOutput := "main module does not contain package"
	if workspace {
		wantOutput = "example.net/other/pkg"
	}
	checkGoModuleRecord(t, f, a, mode, wantCommands, wantCombined, wantOutput)
}

func checkGoModuleRecord(t *testing.T, f *fixture, a *attemptState, mode string, wantCommands, wantCombined int, wantOutput string) {
	rows := runsAt(f.runs("t1"), "gate")
	var result struct {
		Combined []gateCheckRecord `json:"combined_checks"`
	}
	if err := json.Unmarshal([]byte(rows[0].Result), &result); err != nil || len(result.Combined) != wantCombined {
		t.Fatalf("module mapping promoted uncertain check: %s (%v)", rows[0].Result, err)
	}
	event := 2
	if strings.HasSuffix(mode, "_check") {
		event = wantCommands + 1
	}
	raw, err := f.db.ToolOutput(f.ctx, ref(a.task), fmt.Sprintf("gate-%d-%d", rows[0].ID, event))
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, raw, wantOutput)
	for _, command := range result.Combined {
		if !command.Fulfilled || !reflect.DeepEqual(command.Argv, a.task.Checks[0]) {
			t.Fatal("known root check lost its result", command)
		}
	}
}

func checkGoVendorChecks(t *testing.T, mode string) {
	f, a, g := goModuleChecksFixture(t, mode)
	vendor := "./vendor/example.net/dep"
	g.selected = []string{"./gate"}
	wantCommands, wantCombined := 3, 0
	wantSeparate := a.task.Checks
	switch mode {
	case "vendor_selector":
		g.selected = []string{vendor}
	case "vendor_check":
		a.task.Checks[1] = []string{"go", "test", vendor, "-run=TestVendor", "-count=1", "-timeout=45m"}
		wantCommands, wantCombined = 2, 1
		wantSeparate = a.task.Checks[1:]
	case "vendor_gate":
		argv := []string{"go", "test", "{affected}", vendor, "-count=1", "-timeout=45m"}
		data, _ := json.Marshal(map[string]any{"affected": []string{"select"}, "commands": [][]string{argv}})
		a.base = f.commit(map[string]string{"theora.gate.json": string(data)})
		a.candidate = f.commit(map[string]string{"selection.txt": "next\n"})
	}
	f.e.deps.Gate = moduleChecksGate{gate: g}
	if err := recordedRepositoryGate(f, a, false); err != nil {
		t.Fatal("canonical vendor result changed a passing gate to failure", err)
	}
	if len(g.commands) != 1 || len(g.commands[0]) != wantCommands || !reflect.DeepEqual(g.commands[0][1:], wantSeparate) {
		t.Fatal("uncertain vendor identity lost literal checks", g.commands)
	}
	checkGoModuleRecord(t, f, a, mode, wantCommands, wantCombined, "ok example.net/dep ")
}
