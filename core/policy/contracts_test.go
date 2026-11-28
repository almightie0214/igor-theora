//theora:reads **/*.go AGENTS.md roles/AGENTS.md

package policy

import (
	"fmt"
	"go/build"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestExecAllowedFiles(t *testing.T) {
	checkEngineGitCases(t)
	t.Run("repository", func(t *testing.T) {
		root := repoRoot()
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
		{"repo_open_worktree", "a_test.go", "package engine\nimport `" + git + "`\nvar open = gitops.OpenWorktree", "real Git repository"},
		{"repo_alias", "a_test.go", "package engine\nimport actual `" + git + "`\nvar repo, branch, notes = (actual.InspectProject)(ctx, dir)", "real Git repository"},
		{"repo_dot", "a_test.go", "package engine\nimport . `" + git + "`\nvar repo = CloneBoundary(dir)", "real Git repository"},
		{"repo_type", "a_test.go", "package engine\nimport `" + git + "`\nvar head = (*gitops.Repo).Head", "real Git repository"},
		{"platform_adapter", "a_windows_test.go", "//go:build windows\n\npackage engine\nvar g RepoGit", "real Git adapter"},
		{"gate_prepare", "a_test.go", "package engine\nimport `" + gate + "`\nvar results, cleanup, err = gate.Prepare(ctx, dir, nil, gate.Options{})", "real execution in engine test"},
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
		{"PolicyNoDirectClock", checkPolicyNoDirectClock},
		{"PolicyModuleDependencies", checkPolicyModuleDependencies},
		{"PolicyTestOutsideReads", checkPolicyTestOutsideReads},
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

func TestContractSeparation(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join(repoRoot(), "roles", "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, word := range []string{"DESIGN.md", "legacy-core", "core/p1", ".theora/drafts", "OPERATOR-BRIEF"} {
		if strings.Contains(text, word) {
			t.Errorf("harness contains Theora-only detail %q", word)
		}
	}
	root, err := os.ReadFile(filepath.Join(repoRoot(), "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(root), "OPERATOR-BRIEF.md") != 1 || !strings.Contains(string(root), "roles/AGENTS.md") {
		t.Error("development instructions must point once to the operator brief and to roles/AGENTS.md")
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
		if err := check(repoRoot()); err != nil {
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
		{"database", map[string]string{"core/store/a.go": "package store\nimport _ \"modernc.org/sqlite\""}, ""},
		{"system", map[string]string{"core/gate/a.go": "package gate\nimport _ \"golang.org/x/sys/windows\""}, ""},
		{"direction", map[string]string{"core/store/a.go": "package store\nimport _ \"example.org/project/core/graph\""}, ""},
		{"command", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"example.org/project/core/engine\""}, ""},
		{"claude_codex", map[string]string{"core/claude/a.go": "package claude\nimport _ \"example.org/project/core/codex\""}, ""},
		{"command_claude", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"example.org/project/core/claude\""}, ""},
		{"engine_briefer", map[string]string{"core/engine/a.go": "package engine\nimport _ \"example.org/project/core/briefer\""}, "forbidden import"},
		{"command_briefer", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"example.org/project/core/briefer\""}, "forbidden import"},
		{"command_webview_loader", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"github.com/wailsapp/go-webview2/webviewloader\""}, ""},
		{"command_webview_edge", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"github.com/wailsapp/go-webview2/pkg/edge\""}, "forbidden import"},
		{"command_webview_api", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"github.com/wailsapp/go-webview2/pkg/webview2\""}, "forbidden import"},
		{"core_webview_loader", map[string]string{"core/agent/a.go": "package agent\nimport _ \"github.com/wailsapp/go-webview2/webviewloader\""}, "forbidden import"},
		{"engine_release", map[string]string{"core/engine/a.go": "package engine\nimport _ \"example.org/project/core/release\""}, "forbidden import"},
		{"codex_claude", map[string]string{"core/codex/a.go": "package codex\nimport _ \"example.org/project/core/claude\""}, "forbidden import"},
		{"claude_agent", map[string]string{"core/claude/a.go": "package claude\nimport _ \"example.org/project/core/agent\""}, "forbidden import"},
		{"agent_claude", map[string]string{"core/agent/a.go": "package agent\nimport _ \"example.org/project/core/claude\""}, "forbidden import"},
		{"agent_gitops", map[string]string{"core/agent/a.go": "package agent\nimport _ \"example.org/project/core/gitops\""}, ""},
		{"agent_config", map[string]string{"core/agent/a.go": "package agent\nimport _ \"example.org/project/core/config\""}, "forbidden import"},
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
		{"codegraph_gate", map[string]string{"core/codegraph/a.go": "package codegraph\nimport _ \"example.org/project/core/gate\""}, ""},
		{"codegraph_fileio", map[string]string{"core/codegraph/a.go": "package codegraph\nimport _ \"example.org/project/core/fileio\""}, ""},
		{"codegraph_lang", map[string]string{"core/codegraph/a.go": "package codegraph\nimport _ \"example.org/project/core/lang\""}, ""},
		{"engine_codegraph", map[string]string{"core/engine/a.go": "package engine\nimport _ \"example.org/project/core/codegraph\""}, ""},
		{"command_codegraph", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"example.org/project/core/codegraph\""}, ""},
		{"gate_codegraph", map[string]string{"core/gate/a.go": "package gate\nimport _ \"example.org/project/core/codegraph\""}, "forbidden import"},
		{"store_codegraph", map[string]string{"core/store/a.go": "package store\nimport _ \"example.org/project/core/codegraph\""}, "forbidden import"},
		{"codegraph_gitops", map[string]string{"core/codegraph/a.go": "package codegraph\nimport _ \"example.org/project/core/gitops\""}, "forbidden import"},
		{"codegraph_store", map[string]string{"core/codegraph/a.go": "package codegraph\nimport _ \"example.org/project/core/store\""}, "forbidden import"},
		{"e2eselect_codegraph", map[string]string{"cmd/e2eselect/a.go": "package main\nimport _ \"example.org/project/core/codegraph\""}, ""},
		{"e2eselect_config", map[string]string{"cmd/e2eselect/a.go": "package main\nimport _ \"example.org/project/core/config\""}, ""},
		{"e2eselect_fileio", map[string]string{"cmd/e2eselect/a.go": "package main\nimport _ \"example.org/project/core/fileio\""}, ""},
		{"e2eselect_gitops", map[string]string{"cmd/e2eselect/a.go": "package main\nimport _ \"example.org/project/core/gitops\""}, ""},
		{"e2eselect_engine", map[string]string{"cmd/e2eselect/a.go": "package main\nimport _ \"example.org/project/core/engine\""}, "forbidden import"},
		{"e2eselect_gate", map[string]string{"cmd/e2eselect/a.go": "package main\nimport _ \"example.org/project/core/gate\""}, "forbidden import"},
		{"e2eselect_lang", map[string]string{"cmd/e2eselect/a.go": "package main\nimport _ \"example.org/project/core/lang\""}, "forbidden import"},
		{"e2eselect_sqlite", map[string]string{"cmd/e2eselect/a.go": "package main\nimport _ \"modernc.org/sqlite\""}, "forbidden import"},
		{"e2eselect_sys", map[string]string{"cmd/e2eselect/a.go": "package main\nimport _ \"golang.org/x/sys/windows\""}, "forbidden import"},
		{"e2eselect_root", map[string]string{"cmd/e2eselect/a.go": "package main\nimport _ \"example.org/project\""}, "forbidden import"},
		{"console_package", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"example.org/project/cmd/theora/console\""}, ""},
		{"console_lang", map[string]string{"cmd/theora/console/a.go": "package console\nimport _ \"example.org/project/core/lang\""}, ""},
		{"console_core_store", map[string]string{"cmd/theora/console/a.go": "package console\nimport _ \"example.org/project/core/store\""}, "forbidden import"},
		{"core_console_package", map[string]string{"core/engine/a.go": "package engine\nimport _ \"example.org/project/cmd/theora/console\""}, "forbidden import"},
		{"platform_excluded", map[string]string{"core/graph/a_windows.go": "//go:build windows\n\npackage graph\nimport _ \"example.com/extra\""}, "forbidden import"},
		{"malformed", map[string]string{"core/graph/a.go": "package"}, "expected"},
	}
	for _, from := range []string{"cmd/theora", "cmd/theora/console", "core/agent", "core/config", "core/codex", "core/engine", "core/graph", "core/lang"} {
		cases = append(cases, policyCase{from + "_fileio", map[string]string{from + "/a.go": "package p\nimport _ \"example.org/project/core/fileio\""}, ""})
	}
	for _, target := range []string{"core/lang", "core/config", "modernc.org/sqlite"} {
		path := target
		if strings.HasPrefix(target, "core/") {
			path = "example.org/project/" + target
		}
		cases = append(cases, policyCase{"fileio_" + target, map[string]string{"core/fileio/a.go": "package fileio\nimport _ \"" + path + "\""}, "forbidden import"})
	}
	cases = append(cases, policyCase{"fileio_system", map[string]string{"core/fileio/a.go": "package fileio\nimport _ \"golang.org/x/sys/windows\""}, ""})
	runCases(t, checkImports, cases)
}

func TestDuplicateScan(t *testing.T) {
	t.Run("only listed files", func(t *testing.T) {
		root := fixtureRoot(t, map[string]string{
			"listed.go":   duplicateBody("one", "Append", "first", 0),
			"unlisted.go": duplicateBody("two", "Append", "second", 0),
		})
		if got, err := Duplicates(root, []string{"listed.go"}); err != nil || len(got) != 0 {
			t.Fatalf("unlisted duplicate: %+v, %v", got, err)
		}
	})
	for _, test := range duplicateCases() {
		t.Run(test.name, func(t *testing.T) {
			got, err := Duplicates(fixtureRoot(t, test.files), slices.Collect(maps.Keys(test.files)))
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
		{"Go exclusions", map[string]string{
			"keep.go":   named,
			"a_test.go": named, "vendor/c.go": named, "nested/testdata/d.go": named, "notes.txt": named,
		}, nil, ""},
		{"listed files in dot and dependency directories", map[string]string{".hidden/a.go": named, "node_modules/b.go": other},
			[]Duplicate{{Lines: 6, Functions: []string{".hidden/a.go:3 one", "node_modules/b.go:3 two"}}}, ""},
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
