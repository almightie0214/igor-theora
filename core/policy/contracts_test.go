package policy

import (
	"encoding/json"
	"fmt"
	"go/build"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestContractList(t *testing.T) {
	const source = "package p\nimport \"testing\"\nfunc TestAlpha(t *testing.T) {}\n"
	const list = "## core/p\n- Alpha — promise — DESIGN §3.3\n"
	cases := []struct {
		name, source, list, want string
	}{
		{"matching", source, list, ""},
		{"unlisted test", source, "## core/p\n", "core/p/Alpha: test without contract"},
		{"missing test", "package p\n", list, "core/p/Alpha: contract without test"},
		{"other directory", source, "## cmd/p\n- Alpha — promise\n", "core/p/Alpha: test without contract"},
		{"ignored declarations", source +
			"func TestMain(t *testing.T) {}\n" +
			"type suite struct{}\nfunc (suite) TestMethod(t *testing.T) {}\n" +
			"func TestBench(b *testing.B) {}\n" +
			"func TestPair(a, b *testing.T) {}\nfunc TestValue(t testing.T) {}\n" +
			"func TestEmpty() {}\nvar TestVariable = func(t *testing.T) {}\n", list, ""},
		{"after noncontracts", source, list + "## 계약이 아닌 것\n## core/p\n- Extra — ignored\n", ""},
		{"invalid source", "package", list, "expected"},
	}
	var inputs []policyCase
	for _, tc := range cases {
		inputs = append(inputs, policyCase{tc.name, map[string]string{
			"core/p/a_test.go":   tc.source,
			"core/p/a.go":        "package p\nimport \"testing\"\nfunc TestProduction(t *testing.T) {}\n",
			"outside/a_test.go":  source,
			"docs/core/TESTS.md": tc.list,
		}, tc.want})
	}
	inputs = append(inputs,
		policyCase{"cmd directory", map[string]string{"cmd/p/a_test.go": source, "docs/core/TESTS.md": "## cmd/p\n- Alpha — promise\n"}, ""},
		policyCase{"missing list", map[string]string{"core/p/a_test.go": source}, "TESTS.md"},
	)
	runCases(t, checkContractList, inputs)
}

func TestExecAllowedFiles(t *testing.T) {
	checkEngineGitCases(t)
	t.Run("repository", func(t *testing.T) {
		root := filepath.Join("..", "..")
		if err := checkExecFiles(root, execAllowedFiles()); err != nil {
			t.Fatal(err)
		}
		if err := checkGitExecutions(root); err != nil {
			t.Fatal(err)
		}
	})
	for _, tc := range []struct {
		name, path, source string
		allowed            bool
		want               bool
	}{
		{"outside_core", "core/p/a_test.go", "package p\nimport _ \"os/exec\"", false, true},
		{"outside_cmd", "cmd/other/a_test.go", "package p\nimport command `os/exec`", false, true},
		{"allowed", "core/p/a_test.go", "package p\nimport . \"os/exec\"", true, false},
		{"production", "cmd/other/a.go", "package p\nimport _ \"os/exec\"", false, false},
		{"comment", "core/p/a_test.go", "package p\n// import _ \"os/exec\"", false, false},
		{"excluded", "core/p/a_windows_test.go", "//go:build windows\n\npackage p\nimport _ \"os/exec\"", false, true},
		{"invalid", "cmd/other/a_test.go", "package", false, true},
		{"git_command", "core/agent/a.go", "package agent\nimport \"os/exec\"\nvar cmd = exec.Command(\"git\", \"version\")", false, true},
		{"git_context", "cmd/theora/a.go", "package main\nimport \"os/exec\"\nvar cmd = exec.CommandContext(ctx, \"git\", \"version\")", false, true},
		{"git_other_cmd", "cmd/other/a.go", "package main\nimport \"os/exec\"\nvar cmd = exec.Command(\"git\")", false, true},
		{"git_alias", "core/agent/a.go", "package agent\nimport command \"os/exec\"\nvar cmd = command.CommandContext(ctx, `git`)", false, true},
		{"git_dot", "core/agent/a.go", "package agent\nimport . \"os/exec\"\nvar cmd = Command(\"git\")", false, true},
		{"git_parentheses", "core/agent/a.go", "package agent\nimport \"os/exec\"\nvar cmd = (exec.Command)((\"git\"))", false, true},
		{"git_platform", "core/agent/a_windows.go", "//go:build windows\n\npackage agent\nimport \"os/exec\"\nvar cmd = exec.Command(\"git\")", false, true},
		{"git_owner", "core/gitops/a.go", "package gitops\nimport \"os/exec\"\nvar cmd = exec.Command(\"git\")", false, false},
		{"git_test", "core/p/a_test.go", "package p\nimport \"os/exec\"\nvar cmd = exec.Command(\"git\")", true, false},
		{"other_command", "core/agent/a.go", "package agent\nimport \"os/exec\"\nvar cmd = exec.Command(\"gh\")", false, false},
		{"resolved_command", "core/agent/a.go", "package agent\nimport \"os/exec\"\nfunc f(path string) { exec.Command(path) }", false, false},
		{"shadow_command", "core/agent/a.go", "package agent\nimport \"os/exec\"\nfunc f(exec interface { Command(string) }) { exec.Command(\"git\") }", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixtureRoot(t, map[string]string{tc.path: tc.source})
			err := checkExecFiles(root, map[string]bool{tc.path: tc.allowed})
			if err == nil {
				err = checkGitExecutions(root)
			}
			if (err != nil) != tc.want {
				t.Fatalf("got %v; want error=%v", err, tc.want)
			}
		})
	}
}

func checkEngineGitCases(t *testing.T) {
	const git = "example.org/project/core/gitops"
	const engine = "example.org/project/core/engine"
	const gate = "example.org/project/core/gate"
	for _, tc := range []struct {
		name, file, source, want string
	}{
		{"engine_exec", "fake_git_contract_test.go", "package engine\nimport command `os/exec`", "os/exec outside"},
		{"adapter_literal", "a_test.go", "package engine\nvar g = RepoGit{}", "real Git adapter"},
		{"adapter_type", "a_test.go", "package engine\ntype wrapper struct { RepoGit }", "real Git adapter"},
		{"adapter_method", "a_test.go", "package engine\nvar f = RepoGit.Head", "real Git adapter"},
		{"adapter_alias", "a_test.go", "package engine_test\nimport adapter `" + engine + "`\ntype local = adapter.RepoGit", "real Git adapter"},
		{"adapter_dot", "a_test.go", "package engine_test\nimport . `" + engine + "`\nvar g = new(RepoGit)", "real Git adapter"},
		{"repo_open", "a_test.go", "package engine\nimport `" + git + "`\nvar open = gitops.Open", "real Git repository"},
		{"repo_alias", "a_test.go", "package engine\nimport actual `" + git + "`\nvar repo, branch, notes = (actual.InspectProject)(ctx, dir)", "real Git repository"},
		{"repo_dot", "a_test.go", "package engine\nimport . `" + git + "`\nvar repo = CloneBoundary(dir)", "real Git repository"},
		{"repo_type", "a_test.go", "package engine\nimport `" + git + "`\nvar head = (*gitops.Repo).Head", "real Git repository"},
		{"platform_adapter", "a_windows_test.go", "//go:build windows\n\npackage engine\nvar g RepoGit", "real Git adapter"},
		{"gate_run", "a_test.go", "package engine\nimport `" + gate + "`\nvar report, err = gate.Run(ctx, dir, [][]string{{`git`, `init`}}, gate.Options{})", "real execution in engine test"},
		{"gate_command", "a_test.go", "package engine\nimport (`testing`; `" + gate + "`)\nfunc f(t *testing.T) { gate.RunCommand(t.Context(), t.TempDir(), []string{`git`, `init`}, gate.Options{}) }", "real execution in engine test"},
		{"gate_start", "a_test.go", "package engine\nimport `" + gate + "`\nvar start = gate.Start", "real execution in engine test"},
		{"gate_pipe_alias", "a_test.go", "package engine\nimport command `" + gate + "`\nvar start = (command.StartPipe)", "real execution in engine test"},
		{"gate_desktop_dot", "a_test.go", "package engine\nimport . `" + gate + "`\nvar start = StartDesktop", "real execution in engine test"},
		{"command_adapter", "a_test.go", "package engine\nimport `" + gate + "`\nvar report, err = (CommandGate{}).Run(ctx, dir, [][]string{{`git`, `init`}}, gate.Options{})", "real execution adapter"},
		{"command_type", "a_test.go", "package engine\ntype wrapper struct { CommandGate }", "real execution adapter"},
		{"command_method", "a_test.go", "package engine\nvar run = CommandGate.Run", "real execution adapter"},
		{"command_alias", "a_test.go", "package engine_test\nimport adapter `" + engine + "`\ntype local = adapter.CommandGate", "real execution adapter"},
		{"command_dot", "a_test.go", "package engine_test\nimport . `" + engine + "`\nvar g = new(CommandGate)", "real execution adapter"},
		{"production_adapter", "a.go", "package engine\nvar g = RepoGit{}; var run = CommandGate.Run", ""},
		{"injected_gate_and_values", "a_test.go", "package engine\nimport `" + gate + "`\nfunc f(g interface { Run(gate.Options) gate.Report }) gate.Report { return g.Run(gate.Options{}) }\nvar result gate.CommandResult", ""},
		{"shadow_gate", "a_test.go", "package engine\nimport `" + gate + "`\nfunc f(gate interface { Run() }) { gate.Run() }", ""},
		{"shadow_command_adapter", "a_test.go", "package engine\ntype CommandGate struct{}\nvar g = CommandGate{}", ""},
		{"fake_and_values", "a_test.go", "package engine\nimport `" + git + "`\nvar g = newFakeGit()\nvar msg gitops.Message\nvar text = `RepoGit{}; gitops.Open(ctx)`", ""},
		{"shadow_adapter", "a_test.go", "package engine\ntype RepoGit struct{}\nvar g = RepoGit{}", ""},
		{"shadow_import", "a_test.go", "package engine\nimport `" + git + "`\nfunc f(gitops interface { Open() }) { gitops.Open() }", ""},
		{"selected_field", "a_test.go", "package engine\nimport . `" + git + "`\nvar x struct { Open int; RepoGit int }\nvar y = x.Open + x.RepoGit", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixtureRoot(t, map[string]string{"core/engine/" + tc.file: tc.source})
			err := checkExecFiles(root, execAllowedFiles())
			if tc.want == "" && err != nil {
				t.Fatal(err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v; want %q", err, tc.want)
			}
		})
	}
}

func TestRepositoryPolicy(t *testing.T) {
	t.Run("ToolchainRoot", checkPolicyToolchainRoot)
	root, err := policyToolchainRoot(build.Default.GOROOT, os.Getenv("PATH"))
	if err != nil {
		t.Fatal(err)
	}
	// importer.Default also reads build.Default; keep both consumers on this toolchain.
	previous := build.Default
	t.Setenv("GOROOT", root)
	build.Default.GOROOT = root
	t.Cleanup(func() { build.Default = previous })
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"PolicyImports", checkPolicyImports},
		{"PolicyNoPlatformTests", checkPolicyNoPlatformTests},
		{"PolicyForbiddenIdentifiers", checkPolicyForbiddenIdentifiers},
		{"PolicyNoDirectClock", checkPolicyNoDirectClock},
		{"PolicyModuleDependencies", checkPolicyModuleDependencies},
		{"PolicyTableCount", checkPolicyTableCount},
		{"PolicyLineBudget", checkPolicyLineBudget},
	} {
		t.Run(tc.name, tc.run)
	}
}

func checkPolicyToolchainRoot(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "bin/go", "selected toolchain")
	writeFixture(t, root, "src/time/time.go", "package time")
	bad := t.TempDir()
	writeFixture(t, bad, "bin/go", "incomplete toolchain")
	bin := filepath.Join(root, "bin")
	for _, tc := range []struct {
		name, current, path, want string
	}{
		{"current", root, filepath.Join(bad, "bin"), ""},
		{"selected", "", bin, ""},
		{"no path", "", "", "first PATH entry"},
		{"relative path", "", "bin", "first PATH entry"},
		{"relative root", "toolchain", bin, "GOROOT is not absolute"},
		{"wrong first", "", root + string(os.PathListSeparator) + bin, "first PATH entry"},
		{"missing source", bad, bin, "src"},
		{"missing executable", "", filepath.Join(root, "src", "bin") + string(os.PathListSeparator) + bin, "go executable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := policyToolchainRoot(tc.current, tc.path)
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("got %q, %v; want %q", got, err, tc.want)
				}
			} else if err != nil || got != root {
				t.Fatalf("got %q, %v; want %q", got, err, root)
			}
		})
	}
}

func TestBudgetMeasurement(t *testing.T) {
	t.Run("known counts", func(t *testing.T) {
		root := fixtureRoot(t, map[string]string{
			"core/a/a.go":      "package a\n// comment\nconst Text = `first\n\nlast`\n",
			"core/b/a_test.go": sourceLines(100), "cmd/theora/a.go": sourceLines(2), "cmd/affected/a.go": sourceLines(100),
			"core/store/schema.sql": "-- CREATE TABLE ignored\nCREATE TABLE a(s TEXT DEFAULT 'CREATE TABLE ignored'); create TEMP table b(id INT);",
		})
		got, err := MeasureBudget(root)
		want := Measured{Budget: Budget{CoreLines: 4, CorePackageLines: 4, CmdTheoraLines: 2, CorePackages: 2, SQLiteTables: 2}, PackageLines: map[string]int{"core/a": 4, "core/b": 0}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got=%+v err=%v want=%+v", got, err, want)
		}
	})
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"ReadBudgetStrict", checkReadBudgetStrict},
		{"PolicyUsesBudgetFile", checkPolicyUsesBudgetFile},
		{"MeasureBudgetErrors", checkMeasureBudgetErrors},
	} {
		t.Run(tc.name, tc.run)
	}
}

func TestContractSeparation(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "..", "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, word := range []string{"DESIGN.md", "legacy-core", "core/p1", ".theora/drafts"} {
		if strings.Contains(text, word) {
			t.Errorf("harness contains Theora-only detail %q", word)
		}
	}
	if strings.Count(text, "OPERATOR-BRIEF.md") != 1 {
		t.Error("harness must point once to the Theora operator brief")
	}
}

func TestLessonsFormat(t *testing.T) {
	var many []string
	for i := 0; i < 17; i++ {
		many = append(many, lessonType(fmt.Sprintf("type_%d", i), 1, ""))
	}

	boundary := lessonsText(lessonType("a", 1, ""), lessonType("b", 1, ""), lessonType("c", 1, ""))
	boundary = strings.ReplaceAll(boundary, "\n", "\r\n")
	boundary = strings.Replace(boundary, "Guidance paragraph.", "Guidance paragraph."+strings.Repeat("가", 30000-utf8.RuneCountInString(boundary)), 1)
	file := func(text string) map[string]string { return map[string]string{".theora/lessons/digest.md": text} }
	cases := []policyCase{
		{"large CRLF", file(boundary), ""},
		{"larger CRLF", file(strings.Replace(boundary, "Guidance", "가Guidance", 1)), ""},
		{"valid", file(lessonsText(lessonType("first_type", 3, "old_name, older_name"), lessonType("second", 1, ""))), ""},
		{"missing", map[string]string{}, "digest.md"},
		{"first line", file(strings.Replace(lessonsText(lessonType("a", 1, "")), "through=1534", "through=1534.1", 1)), "first line"},
		{"title", file(strings.Replace(lessonsText(lessonType("a", 1, "")), "# Lessons", "# Lesson", 1)), "# Lessons"},
		{"heading id", file(lessonsText(lessonType("Bad-Id", 1, ""))), "heading"},
		{"heading count", file(lessonsText(strings.Replace(lessonType("a", 1, ""), "(1)", "(x)", 1))), "heading"},
		{"field order", file(lessonsText(strings.Replace(lessonType("a", 1, ""), "- When:", "- Fix:", 1))), "exactly"},
		{"empty field", file(lessonsText(strings.Replace(lessonType("a", 1, ""), "- Don't: mistake", "- Don't: ", 1))), "exactly"},
		{"extra line", file(lessonsText(lessonType("a", 1, "") + "- Note: more\n")), "blank line"},
		{"two blank lines", file(lessonsText(lessonType("a", 1, ""), "\n"+lessonType("b", 1, ""))), "heading"},
		{"merged id", file(lessonsText(lessonType("a", 1, "Old-Name"))), "snake_case"},
		{"heading repeated", file(lessonsText(lessonType("a", 1, ""), lessonType("a", 2, ""))), "more than once"},
		{"merged repeated", file(lessonsText(lessonType("a", 1, "b"), lessonType("b", 2, ""))), "more than once"},
		{"merged twice", file(lessonsText(lessonType("a", 1, "c"), lessonType("b", 2, "c"))), "more than once"},
		{"many types", file(lessonsText(many...)), ""},
		{"large type", file(lessonsText(strings.Replace(lessonType("a", 1, ""), "condition", strings.Repeat("가", 30000), 1))), ""},
		{"invalid UTF-8", file(lessonsText(lessonType("a", 1, "")) + "\xff"), "UTF-8"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := checkLessons(fixtureRoot(t, test.files))
			if test.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v; want error containing %q", err, test.want)
			}
		})
	}
}

func moduleEntries(root string) (string, []string, error) {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", nil, err
	}
	var module string
	var dependencies []string
	inRequire := false
	for _, line := range strings.Split(string(data), "\n") {
		code, comment, _ := strings.Cut(line, "//")
		fields := strings.Fields(code)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "module":
			if len(fields) == 2 {
				module = strings.Trim(fields[1], `"`)
			}
			continue
		case "require":
			fields = fields[1:]
			if len(fields) == 1 && fields[0] == "(" {
				inRequire = true
				continue
			}
		case ")":
			inRequire = false
			continue
		default:
			if !inRequire {
				continue
			}
		}
		if len(fields) == 2 && strings.TrimSpace(comment) != "indirect" {
			dependencies = append(dependencies, strings.Trim(fields[0], `"`))
		}
	}
	if module == "" {
		return "", nil, fmt.Errorf("go.mod: missing module declaration")
	}
	return module, dependencies, nil
}

func checkModule(root string) error {
	_, dependencies, err := moduleEntries(root)
	if err != nil {
		return err
	}
	for _, dependency := range dependencies {
		if dependency != "modernc.org/sqlite" && dependency != "golang.org/x/sys" && dependency != "github.com/modelcontextprotocol/go-sdk" && dependency != "github.com/wailsapp/go-webview2" {
			return fmt.Errorf("forbidden direct module: %s", dependency)
		}
	}
	return nil
}

func checkLines(root string) (int, error) {
	budget, err := ReadBudget(root)
	return checkLinesBudget(root, budget, err)
}

func checkRepositoryLines(root string) (int, error) {
	budget, err := repositoryBudget(root)
	return checkLinesBudget(root, budget, err)
}

func checkLinesBudget(root string, budget Budget, err error) (int, error) {
	if err != nil {
		return 0, err
	}
	measured, err := MeasureBudget(root)
	if err != nil {
		return 0, err
	}
	for dir, count := range measured.PackageLines {
		if count > budget.CorePackageLines {
			return measured.CoreLines, fmt.Errorf("%s: %d logical lines > %d", dir, count, budget.CorePackageLines)
		}
	}
	if measured.CmdTheoraLines > budget.CmdTheoraLines {
		return measured.CoreLines, fmt.Errorf("cmd/theora: %d logical lines > %d", measured.CmdTheoraLines, budget.CmdTheoraLines)
	}
	if measured.CorePackages > budget.CorePackages {
		return measured.CoreLines, fmt.Errorf("core: %d packages > %d", measured.CorePackages, budget.CorePackages)
	}
	if measured.CoreLines > budget.CoreLines {
		return measured.CoreLines, fmt.Errorf("core: %d logical lines > %d", measured.CoreLines, budget.CoreLines)
	}
	return measured.CoreLines, nil
}

func checkTables(root string) error {
	budget, err := ReadBudget(root)
	return checkTablesBudget(root, budget, err)
}

func checkRepositoryTables(root string) error {
	budget, err := repositoryBudget(root)
	return checkTablesBudget(root, budget, err)
}

func checkTablesBudget(root string, budget Budget, err error) error {
	if err != nil {
		return err
	}
	measured, err := MeasureBudget(root)
	if err != nil {
		return err
	}
	if measured.SQLiteTables > budget.SQLiteTables {
		return fmt.Errorf("schema.sql: %d tables > %d", measured.SQLiteTables, budget.SQLiteTables)
	}
	return nil
}

func checkReadBudgetStrict(t *testing.T) {
	valid := `{"core_lines":22267,"core_package_lines":8150,"cmd_theora_lines":7773,"core_packages":12,"sqlite_tables":9}`
	root := fixtureRoot(t, map[string]string{"theora.budget.json": valid})
	got, err := ReadBudget(root)
	if err != nil || got != (Budget{22267, 8150, 7773, 12, 9}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, input := range []string{
		strings.TrimSuffix(valid, "}") + `,"unknown":22267}`,
		strings.Replace(valid, `"core_lines"`, `"CORE_LINES"`, 1),
		strings.Replace(valid, `"core_lines":22267`, `"core_lines":22267,"core_lines":22267`, 1),
		valid + `{}`, `null`, `[]`, `{`,
		strings.TrimSuffix(valid, "}"),
		strings.Replace(valid, "22267", "1.5", 1),
		strings.Replace(valid, "22267", `"22267"`, 1),
		strings.Replace(valid, "22267", "9999999999999999999999999999", 1),
	} {
		writeFixture(t, root, "theora.budget.json", input)
		if _, err := ReadBudget(root); err == nil {
			t.Fatalf("accepted %s", input)
		}
	}
	for _, key := range []string{"core_lines", "core_package_lines", "cmd_theora_lines", "core_packages", "sqlite_tables"} {
		for _, value := range []any{nil, 0, -1, "missing"} {
			var fields map[string]any
			if err := json.Unmarshal([]byte(valid), &fields); err != nil {
				t.Fatal(err)
			}
			fields[key] = value
			if value == "missing" {
				delete(fields, key)
			}
			data, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			writeFixture(t, root, "theora.budget.json", string(data))
			if _, err := ReadBudget(root); err == nil {
				t.Fatalf("accepted %s", data)
			}
		}
	}
	if err := os.Remove(filepath.Join(root, "theora.budget.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadBudget(root); err == nil {
		t.Fatal("accepted missing budget file")
	}
}

func checkPolicyUsesBudgetFile(t *testing.T) {
	for _, test := range []struct {
		key, want string
		check     func(string) error
	}{
		{"core_lines", "core: 4 logical lines > 1", func(root string) error { _, err := checkLines(root); return err }},
		{"core_package_lines", "logical lines > 1", func(root string) error { _, err := checkLines(root); return err }},
		{"cmd_theora_lines", "cmd/theora: 2 logical lines > 1", func(root string) error { _, err := checkLines(root); return err }},
		{"core_packages", "core: 2 packages > 1", func(root string) error { _, err := checkLines(root); return err }},
		{"sqlite_tables", "schema.sql: 2 tables > 1", checkTables},
	} {
		t.Run(test.key, func(t *testing.T) {
			root := fixtureRoot(t, map[string]string{
				"core/a/a.go": sourceLines(2), "core/b/b.go": sourceLines(2),
				"cmd/theora/a.go":       sourceLines(2),
				"core/store/schema.sql": strings.Repeat("CREATE TABLE t (id TEXT);", 2),
			})
			if err := test.check(root); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(root, "theora.budget.json"))
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]int
			if err := json.Unmarshal(data, &fields); err != nil {
				t.Fatal(err)
			}
			fields[test.key] = 1
			data, err = json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			writeFixture(t, root, "theora.budget.json", string(data))
			if err := test.check(root); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v; want %s", err, test.want)
			}
			writeFixture(t, root, "theora.budget.json", `{}`)
			if err := test.check(root); err == nil {
				t.Fatal("policy accepted invalid budget")
			}
		})
	}
}

func checkMeasureBudgetErrors(t *testing.T) {
	for _, files := range []map[string]string{
		{"core/a/a.go": "package"},
		{"core/a/a_test.go": "package"},
		{"cmd/theora/a.go": "package main\nvar A = \"unterminated"},
		{"cmd/theora/a_test.go": "package"},
		{"core/store/schema.sql/child": "not a schema file"},
	} {
		if _, err := MeasureBudget(fixtureRoot(t, files)); err == nil {
			t.Fatalf("accepted invalid measurement inputs: %v", files)
		}
	}
	got, err := MeasureBudget(t.TempDir())
	if err != nil || got.Budget != (Budget{}) || len(got.PackageLines) != 0 {
		t.Fatalf("empty root: %+v, %v", got, err)
	}
}

var (
	lessonsFirstLine = regexp.MustCompile(`^<!-- theora-lessons through=[0-9]+ -->$`)
	lessonsHeading   = regexp.MustCompile(`^## ([a-z][a-z0-9]*(?:_[a-z0-9]+)*) \(([1-9][0-9]*)\)$`)
	lessonsTypeID    = regexp.MustCompile(`^[a-z][a-z0-9]*(?:_[a-z0-9]+)*$`)
)

func checkLessons(root string) error {
	data, err := os.ReadFile(filepath.Join(root, ".theora", "lessons", "digest.md"))
	if err != nil {
		return err
	}
	text := string(data)
	if !utf8.ValidString(text) {
		return fmt.Errorf("lessons file is not valid UTF-8")
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if !lessonsFirstLine.MatchString(lines[0]) {
		return fmt.Errorf("first line %q is not <!-- theora-lessons through=<log line number> -->", lines[0])
	}
	if len(lines) < 4 || lines[1] != "# Lessons" || lines[2] != "" || !introLine(lines[3]) {
		return fmt.Errorf("lessons file must continue with # Lessons, a blank line and a guidance paragraph")
	}
	at := 4
	for at < len(lines) && introLine(lines[at]) {
		at++
	}
	return checkLessonTypes(lines[at:])
}

func introLine(line string) bool {
	return line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "- ")
}

func checkLessonTypes(lines []string) error {
	seen := map[string]bool{}
	for at := 0; at < len(lines); {
		ids, next, err := parseLessonType(lines, at)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if seen[id] {
				return fmt.Errorf("type id %s appears more than once", id)
			}
			seen[id] = true
		}
		at = next
	}
	return nil
}

func parseLessonType(lines []string, at int) ([]string, int, error) {
	if lines[at] != "" || at+1 >= len(lines) {
		return nil, 0, fmt.Errorf("line %q: each type must follow one blank line", lines[at])
	}
	heading := lessonsHeading.FindStringSubmatch(lines[at+1])
	if heading == nil {
		return nil, 0, fmt.Errorf("line %q is not a ## <snake_case id> (<count>) heading", lines[at+1])
	}
	body := lines[at+2:]
	if len(body) < 3 || !lessonField(body[0], "- When: ") || !lessonField(body[1], "- Don't: ") || !lessonField(body[2], "- Fix: ") {
		return nil, 0, fmt.Errorf("type %s must have exactly - When:, - Don't: and - Fix: lines", heading[1])
	}
	ids := []string{heading[1]}
	if len(body) == 3 || !strings.HasPrefix(body[3], "- Merged: ") {
		return ids, at + 5, nil
	}
	merged, err := mergedIDs(body[3])
	if err != nil {
		return nil, 0, fmt.Errorf("type %s: %w", heading[1], err)
	}
	return append(ids, merged...), at + 6, nil
}

func lessonField(line, prefix string) bool {
	return strings.HasPrefix(line, prefix) && strings.TrimSpace(line[len(prefix):]) != ""
}

func mergedIDs(line string) ([]string, error) {
	ids := strings.Split(strings.TrimPrefix(line, "- Merged: "), ", ")
	for _, id := range ids {
		if !lessonsTypeID.MatchString(id) {
			return nil, fmt.Errorf("merged id %q is not snake_case", id)
		}
	}
	return ids, nil
}

func lessonsText(types ...string) string {
	return "<!-- theora-lessons through=1534 -->\n# Lessons\n\nGuidance paragraph.\n" + strings.Join(types, "")
}

func lessonType(id string, count int, merged string) string {
	text := fmt.Sprintf("\n## %s (%d)\n- When: condition\n- Don't: mistake\n- Fix: correction\n", id, count)
	if merged != "" {
		text += "- Merged: " + merged + "\n"
	}
	return text
}

type policyCase struct {
	name  string
	files map[string]string
	want  string
}

func fixtureRoot(t *testing.T, files map[string]string) string {
	root := t.TempDir()
	writeFixture(t, root, "go.mod", "module example.org/project\n\ngo 1.26\n")
	writeFixture(t, root, "theora.budget.json", `{"core_lines":22267,"core_package_lines":8150,"cmd_theora_lines":7773,"core_packages":12,"sqlite_tables":9}`)
	for path, content := range files {
		writeFixture(t, root, path, content)
	}
	return root
}

func writeFixture(t *testing.T, root, path, content string) {
	full := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func runCases(t *testing.T, check func(string) error, cases []policyCase) {
	t.Run("repository", func(t *testing.T) {
		if err := check(filepath.Join("..", "..")); err != nil {
			t.Fatal(err)
		}
	})
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := check(fixtureRoot(t, test.files))
			if test.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v; want error containing %q", err, test.want)
			}
		})
	}
}

func checkPolicyImports(t *testing.T) {
	cases := []policyCase{
		{"standard", map[string]string{"core/graph/a.go": "package graph\nimport _ \"fmt\""}, ""},
		{"config_root", map[string]string{"core/config/a.go": "package config\nimport _ \"example.org/project\""}, ""},
		{"graph_root", map[string]string{"core/graph/a.go": "package graph\nimport _ \"example.org/project\""}, "forbidden import"},
		{"command_root", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"example.org/project\""}, "forbidden import"},
		{"affected_root", map[string]string{"cmd/affected/a.go": "package main\nimport _ \"example.org/project\""}, "forbidden import"},
		{"database", map[string]string{"core/store/a.go": "package store\nimport _ \"modernc.org/sqlite\""}, ""},
		{"system", map[string]string{"core/gate/a.go": "package gate\nimport _ \"golang.org/x/sys/windows\""}, ""},
		{"direction", map[string]string{"core/store/a.go": "package store\nimport _ \"example.org/project/core/graph\""}, ""},
		{"command", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"example.org/project/core/engine\""}, ""},
		{"affected_standard", map[string]string{"cmd/affected/a.go": "package main\nimport _ \"go/parser\""}, ""},
		{"affected_sqlite", map[string]string{"cmd/affected/a.go": "package main\nimport _ \"modernc.org/sqlite\""}, "forbidden import"},
		{"affected_xsys", map[string]string{"cmd/affected/a.go": "package main\nimport _ \"golang.org/x/sys/windows\""}, "forbidden import"},
		{"affected_core", map[string]string{"cmd/affected/a.go": "package main\nimport _ \"example.org/project/core/engine\""}, "forbidden import"},
		{"affected_internal", map[string]string{"cmd/affected/a.go": "package main\nimport _ \"example.org/project/internal/structurecheck\""}, "forbidden import"},
		{"claude_codex", map[string]string{"core/claude/a.go": "package claude\nimport _ \"example.org/project/core/codex\""}, ""},
		{"command_claude", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"example.org/project/core/claude\""}, ""},
		{"engine_briefer", map[string]string{"core/engine/a.go": "package engine\nimport _ \"example.org/project/core/briefer\""}, "forbidden import"},
		{"command_briefer", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"example.org/project/core/briefer\""}, "forbidden import"},
		{"command_webview_loader", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"github.com/wailsapp/go-webview2/webviewloader\""}, ""},
		{"command_webview_edge", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"github.com/wailsapp/go-webview2/pkg/edge\""}, "forbidden import"},
		{"command_webview_api", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"github.com/wailsapp/go-webview2/pkg/webview2\""}, "forbidden import"},
		{"core_webview_loader", map[string]string{"core/agent/a.go": "package agent\nimport _ \"github.com/wailsapp/go-webview2/webviewloader\""}, "forbidden import"},
		{"affected_webview_loader", map[string]string{"cmd/affected/a.go": "package main\nimport _ \"github.com/wailsapp/go-webview2/webviewloader\""}, "forbidden import"},
		{"engine_release", map[string]string{"core/engine/a.go": "package engine\nimport _ \"example.org/project/core/release\""}, "forbidden import"},
		{"codex_claude", map[string]string{"core/codex/a.go": "package codex\nimport _ \"example.org/project/core/claude\""}, "forbidden import"},
		{"claude_agent", map[string]string{"core/claude/a.go": "package claude\nimport _ \"example.org/project/core/agent\""}, "forbidden import"},
		{"agent_claude", map[string]string{"core/agent/a.go": "package agent\nimport _ \"example.org/project/core/claude\""}, "forbidden import"},
		{"agent_gitops", map[string]string{"core/agent/a.go": "package agent\nimport _ \"example.org/project/core/gitops\""}, ""},
		{"agent_config", map[string]string{"core/agent/a.go": "package agent\nimport \"example.org/project/core/config\"\nvar prepare = config.GoBuildArgs"}, ""},
		{"config_agent", map[string]string{"core/config/a.go": "package config\nimport _ \"example.org/project/core/agent\""}, "forbidden import"},
		{"gate_config", map[string]string{"core/gate/a.go": "package gate\nimport _ \"example.org/project/core/config\""}, "forbidden import"},
		{"gitops_agent", map[string]string{"core/gitops/a.go": "package gitops\nimport _ \"example.org/project/core/agent\""}, "forbidden import"},
		{"external_test", map[string]string{"core/graph/a_test.go": "package graph_test\nimport _ \"example.org/project/core/graph\""}, ""},
		{"reverse", map[string]string{"core/graph/a.go": "package graph\nimport _ \"example.org/project/core/store\""}, "forbidden import"},
		{"old_package", map[string]string{"core/graph/a.go": "package graph\nimport _ \"example.org/project/internal/old\""}, "forbidden import"},
		{"checker", map[string]string{"core/gate/a.go": "package gate\nimport _ \"example.org/project/internal/structurecheck\""}, "forbidden import"},
		{"web", map[string]string{"core/graph/a.go": "package graph\nimport _ \"example.org/project/web\""}, "forbidden import"},
		{"third_party", map[string]string{"core/graph/a.go": "package graph\nimport _ \"example.com/extra\""}, "forbidden import"},
		{"fake_standard", map[string]string{"core/graph/a.go": "package graph\nimport _ \"notastandardpackage\""}, "forbidden import"},
		{"command_gate", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"example.org/project/core/gate\""}, ""},
		{"platform_excluded", map[string]string{"core/graph/a_windows.go": "//go:build windows\n\npackage graph\nimport _ \"example.com/extra\""}, "forbidden import"},
		{"malformed", map[string]string{"core/graph/a.go": "package"}, "expected"},
	}
	runCases(t, checkImports, cases)
}

func checkPolicyLineBudget(t *testing.T) {
	t.Run("repository", func(t *testing.T) {
		total, err := checkRepositoryLines(filepath.Join("..", ".."))
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("core/** logical lines: %d", total)
		totals, err := lineTotals(filepath.Join("..", ".."))
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("core/engine: %d", totals["core/engine"])
	})
	for _, test := range []struct {
		name                     string
		packages, lines, command int
		want                     string
	}{
		{"boundary", 2, 8150, 7773, ""},
		{"package_limit", 1, 8151, 0, "logical lines > 8150"},
		{"total_boundary", 3, 7530, 0, ""},
		{"total_limit", 3, 7532, 0, "logical lines > 22593"},
		{"package_count", 13, 1, 0, "packages > 12"},
		{"command_limit", 1, 1, 7774, "logical lines > 7773"},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := make(map[string]string)
			for index := 0; index < test.packages; index++ {
				files[fmt.Sprintf("core/p%d/a.go", index)] = sourceLines(test.lines)
			}
			if test.command != 0 {
				files["cmd/theora/main.go"] = sourceLines(test.command)
			}
			if test.name == "total_boundary" {
				files["core/p0/end.go"] = sourceLines(3)
			}
			files["core/p0/a_test.go"] = sourceLines(4500)

			files["theora.budget.json"] = `{"core_lines":22593,"core_package_lines":8150,"cmd_theora_lines":7773,"core_packages":12,"sqlite_tables":9}`
			_, err := checkLines(fixtureRoot(t, files))
			if test.want == "" && err != nil {
				t.Fatal(err)
			}
			if test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Fatalf("got %v; want %s", err, test.want)
			}
		})
	}
	t.Run("scanner", func(t *testing.T) {
		count, err := logicalLines([]byte("// comment\npackage p\n\n/* comment */\nconst Text = `first\n\nlast`\n"))
		if err != nil || count != 4 {
			t.Fatalf("got %d, %v; want 4 logical lines", count, err)
		}
	})
}

func TestDuplicateScan(t *testing.T) {
	for _, test := range duplicateCases() {
		t.Run(test.name, func(t *testing.T) {
			got, err := Duplicates(fixtureRoot(t, test.files))
			if test.err != "" {
				if err == nil || !strings.Contains(err.Error(), test.err) {
					t.Fatalf("got %v; want error containing %q", err, test.err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, test.want) {
				t.Fatalf("got %+v, %v; want %+v", got, err, test.want)
			}
		})
	}
}

func duplicateCases() []struct {
	name  string
	files map[string]string
	want  []Duplicate
	err   string
} {
	named := duplicateBody("one", "Append", "first", 0)
	other := duplicateBody("two", "Append", "second", 0)
	twin := duplicateBody("four", "Insert", "fourth", 0)
	longer := func(name, value string) string {
		return strings.Replace(duplicateBody(name, "Append", value, 0), "\ttotal += ", "\ttarget.Flush()\n\ttotal += ", 1)
	}
	return []struct {
		name  string
		files map[string]string
		want  []Duplicate
		err   string
	}{
		{"names and literals", map[string]string{"a.go": renamedBody("one", "first"), "b.go": renamedBody("two", "second")},
			[]Duplicate{{Lines: 6, Functions: []string{"a.go:3 one", "b.go:3 two"}}}, ""},
		{"method label", map[string]string{"a.go": named, "b.go": strings.Replace(other, "func two(target Target)", "func (target Target) two()", 1)},
			[]Duplicate{{Lines: 6, Functions: []string{"a.go:3 one", "b.go:3 Target.two"}}}, ""},
		{"shortest body", map[string]string{"a.go": named, "b.go": duplicateBody("two", "Append", "second", 2)},
			[]Duplicate{{Lines: 6, Functions: []string{"a.go:3 one", "b.go:3 two"}}}, ""},
		{"other statement", map[string]string{"a.go": named, "b.go": strings.Replace(other, "\ttotal := target.Len", "\tvar total = target.Len", 1)}, nil, ""},
		{"other selector", map[string]string{"a.go": named, "b.go": strings.Replace(other, "target.Append", "target.Prepend", 1)}, nil, ""},
		{"other operand count", map[string]string{"a.go": named, "b.go": strings.Replace(other, "target.Append(total)", "target.Append(total, total)", 1)}, nil, ""},
		{"short body", map[string]string{
			"a.go": "package p\n\nfunc one() int {\n\ttotal := 1\n\ttotal++\n\treturn total\n}\n",
			"b.go": "package p\n\nfunc two() int {\n\ttotal := 2\n\ttotal++\n\treturn total\n}\n",
		}, nil, ""},
		{"skipped files and directories", map[string]string{
			"keep.go":   named,
			"a_test.go": named, "vendor/c.go": named, "testdata/d.go": named, "node_modules/e.go": named, ".hidden/f.go": named,
		}, nil, ""},
		{"line directive", map[string]string{"a.go": named,
			// Replacing the blank line keeps the physical declaration at line 3.
			"b.go": strings.Replace(other, "package p\n\n", "package p\n//line generated.go:100\n", 1)},
			[]Duplicate{{Lines: 6, Functions: []string{"a.go:3 one", "b.go:3 two"}}}, ""},
		{"line directive length", map[string]string{"a.go": named,
			// Adjusted brace positions would hide this physically seven-line body.
			"b.go": strings.Replace(other, "\ttotal := target.Len\n", "//line generated.go:1\n\ttotal := target.Len\n", 1)},
			[]Duplicate{{Lines: 6, Functions: []string{"a.go:3 one", "b.go:3 two"}}}, ""},
		{"order", map[string]string{
			"long.go": longer("six", "sixth"), "longer.go": longer("seven", "seventh"),
			"a.go": named, "b.go": other, "c.go": twin, "d.go": duplicateBody("five", "Insert", "fifth", 0),
		}, []Duplicate{
			{Lines: 7, Functions: []string{"long.go:3 six", "longer.go:3 seven"}},
			{Lines: 6, Functions: []string{"a.go:3 one", "b.go:3 two"}},
			{Lines: 6, Functions: []string{"c.go:3 four", "d.go:3 five"}},
		}, ""},
		{"parse failure", map[string]string{"a.go": "package"}, nil, "expected"},
	}
}

func duplicateBody(name, selector, value string, notes int) string {
	return "package p\n\nfunc " + name + "(target Target) int {\n" +
		"\ttotal := target.Len\n" +
		"\ttarget." + selector + "(total)\n" +
		strings.Repeat("\t// note\n", notes) +
		"\ttotal += len(\"" + value + "\")\n" +
		"\treturn target.Done(total)\n" +
		"}\n"
}

func renamedBody(name, value string) string {
	local, call := name+"Target", name+"Total"
	return "package p\n\nfunc " + name + "(" + local + " Target) int {\n" +
		"\t" + call + " := " + local + ".Len\n" +
		"\t" + local + ".Append(" + call + ")\n" +
		"\t" + call + " += len(\"" + value + "\")\n" +
		"\treturn " + local + ".Done(" + call + ")\n" +
		"}\n"
}

func sourceLines(count int) string {
	return "package p\n" + strings.Repeat("var _ = 0\n", count-1)
}
