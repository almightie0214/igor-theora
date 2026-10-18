package policy

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

func TestMCPImportOnlyInAgent(t *testing.T) {
	for _, from := range []string{"core/agent", "core/engine", "cmd/theora", "core/config"} {
		root := fixtureRoot(t, map[string]string{from + "/a.go": "package p\nimport _ \"github.com/modelcontextprotocol/go-sdk/mcp\""})
		err := checkImports(root)
		if (err == nil) != (from == "core/agent") {
			t.Fatalf("%s: %v", from, err)
		}
	}
	for _, dependency := range []string{"github.com/modelcontextprotocol/go-sdk", "example.com/new-module"} {
		root := fixtureRoot(t, map[string]string{"go.mod": "module example.org/project\nrequire " + dependency + " v1.8.0\n"})
		err := checkModule(root)
		if (err == nil) != (dependency == "github.com/modelcontextprotocol/go-sdk") {
			t.Fatalf("%s: %v", dependency, err)
		}
	}
}

func TestPolicyImports(t *testing.T) {
	cases := []policyCase{
		{"standard", map[string]string{"core/graph/a.go": "package graph\nimport _ \"fmt\""}, ""},
		{"database", map[string]string{"core/store/a.go": "package store\nimport _ \"modernc.org/sqlite\""}, ""},
		{"system", map[string]string{"core/gate/a.go": "package gate\nimport _ \"golang.org/x/sys/windows\""}, ""},
		{"direction", map[string]string{"core/store/a.go": "package store\nimport _ \"example.org/project/core/graph\""}, ""},
		{"command", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"example.org/project/core/engine\""}, ""},
		{"affected_standard", map[string]string{"cmd/affected/a.go": "package main\nimport _ \"go/parser\""}, ""},
		{"affected_core", map[string]string{"cmd/affected/a.go": "package main\nimport _ \"example.org/project/core/engine\""}, "forbidden import"},
		{"affected_internal", map[string]string{"cmd/affected/a.go": "package main\nimport _ \"example.org/project/internal/structurecheck\""}, "forbidden import"},
		{"claude_codex", map[string]string{"core/claude/a.go": "package claude\nimport _ \"example.org/project/core/codex\""}, ""},
		{"command_claude", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"example.org/project/core/claude\""}, ""},
		{"engine_briefer", map[string]string{"core/engine/a.go": "package engine\nimport _ \"example.org/project/core/briefer\""}, ""},
		{"command_briefer", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"example.org/project/core/briefer\""}, ""},
		{"briefer_codex", map[string]string{"core/briefer/a.go": "package briefer\nimport _ \"example.org/project/core/codex\""}, ""},
		{"briefer_engine", map[string]string{"core/briefer/a.go": "package briefer\nimport _ \"example.org/project/core/engine\""}, "forbidden import"},
		{"engine_release", map[string]string{"core/engine/a.go": "package engine\nimport _ \"example.org/project/core/release\""}, ""},
		{"release_gitops", map[string]string{"core/release/a.go": "package release\nimport _ \"example.org/project/core/gitops\""}, ""},
		{"release_engine", map[string]string{"core/release/a.go": "package release\nimport _ \"example.org/project/core/engine\""}, "forbidden import"},
		{"command_release", map[string]string{"cmd/theora/a.go": "package main\nimport _ \"example.org/project/core/release\""}, "forbidden import"},
		{"codex_claude", map[string]string{"core/codex/a.go": "package codex\nimport _ \"example.org/project/core/claude\""}, "forbidden import"},
		{"claude_agent", map[string]string{"core/claude/a.go": "package claude\nimport _ \"example.org/project/core/agent\""}, "forbidden import"},
		{"agent_claude", map[string]string{"core/agent/a.go": "package agent\nimport _ \"example.org/project/core/claude\""}, "forbidden import"},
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

func TestPolicyLineBudget(t *testing.T) {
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
		t.Logf("core/engine: %d; core/release: %d", totals["core/engine"], totals["core/release"])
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
			// Keep the Goal's boundary cases while using the file-based limit.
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

func sourceLines(count int) string {
	return "package p\n" + strings.Repeat("var _ = 0\n", count-1)
}

func TestPolicyTableCount(t *testing.T) {
	t.Run("repository", func(t *testing.T) {
		if err := checkRepositoryTables(filepath.Join("..", "..")); err != nil {
			t.Fatal(err)
		}
	})
	for _, test := range []policyCase{
		{"absent", nil, ""},
		{"boundary", map[string]string{"core/store/schema.sql": strings.Repeat("CREATE TABLE t (id TEXT);\n", 9)}, ""},
		{"over", map[string]string{"core/store/schema.sql": strings.Repeat("CREATE TABLE t (id TEXT);\n", 10)}, "tables > 9"},
		{"case_and_comments", map[string]string{"core/store/schema.sql": strings.Repeat("create /* table */\n table t (id TEXT);", 10)}, "tables > 9"},
		{"quoted", map[string]string{"core/store/schema.sql": "-- CREATE TABLE x\n/* CREATE TABLE y */\nCREATE TABLE t (value TEXT DEFAULT 'CREATE TABLE z');"}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := checkTables(fixtureRoot(t, test.files))
			if test.want == "" && err != nil {
				t.Fatal(err)
			}
			if test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Fatalf("got %v; want %s", err, test.want)
			}
		})
	}
}

func TestPolicyNoPlatformTests(t *testing.T) {
	cases := []policyCase{
		{"portable", map[string]string{"core/graph/a_test.go": "package graph\nconst Text = `//go:build windows`"}, ""},
		{"tag", map[string]string{"core/graph/a_test.go": "//go:build windows\n\npackage graph"}, "test build constraint"},
		{"process", map[string]string{"core/gate/process_windows.go": "//go:build windows\n\npackage gate"}, ""},
	}
	for _, system := range []string{"windows", "linux", "darwin"} {
		cases = append(cases, policyCase{system, map[string]string{"core/graph/a_" + system + "_test.go": "package graph"}, "platform test filename"})
	}
	runCases(t, checkPlatformTests, cases)
}

func TestPolicyForbiddenIdentifiers(t *testing.T) {
	cases := []policyCase{
		{"literals", map[string]string{"core/graph/a.go": "package graph\n// manager\nconst Text = \"legacy receipt\""}, ""},
		{"builtin", map[string]string{"core/graph/a.go": "package graph\nfunc f() { _ = recover() }"}, ""},
		{"sql", map[string]string{"core/store/schema.sql": "CREATE TABLE tasks (id TEXT);"}, ""},
		{"sse", map[string]string{"core/codex/testdata/events.sse": "event: response.completed\ndata: {}\n"}, ""},
		{"package_name", map[string]string{"core/graph/a.go": "package recover"}, "forbidden identifier"},
		{"import_alias", map[string]string{"core/graph/a.go": "package graph\nimport recover \"fmt\"\nfunc f() { recover.Println() }"}, "forbidden identifier"},
		{"shadow", map[string]string{"core/graph/a.go": "package graph\nfunc f() { recover := 1; _ = recover }"}, "forbidden identifier"},
		{"selector", map[string]string{"core/graph/a.go": "package graph\nfunc f() { x.recover() }"}, "forbidden identifier"},
		{"filename", map[string]string{"cmd/theora/COMPAT.go": "package main"}, "forbidden filename"},
		{"sql_filename", map[string]string{"core/store/recovery.sql": "CREATE TABLE tasks (id TEXT);"}, "forbidden filename"},
		{"sse_filename", map[string]string{"cmd/theora/testdata/replay.sse": "event: response.completed\ndata: {}\n"}, "forbidden filename"},
	}
	// Fixed vocabulary is repeated here so deleting a rule cannot weaken its test.
	for _, name := range strings.Fields("Recover Recovery Resume Settle Settlement Receipt Fence Proof Replay Quarantine Preserved Legacy Compat V1 V2 Manager Helper Util Common") {
		cases = append(cases, policyCase{name, map[string]string{"core/graph/a.go": "package graph\nvar Prefix" + name + "Suffix int"}, "forbidden identifier"})
	}
	runCases(t, checkIdentifiers, cases)
}

func TestPolicyNoDirectClock(t *testing.T) {
	runCases(t, checkClock, []policyCase{
		{"other_package", map[string]string{"core/codex/a.go": "package codex\nimport \"time\"\nvar At = time.Now()"}, ""},
		{"injected", map[string]string{"core/engine/a.go": "package engine\nfunc f(clock interface { Now() int }) int { return clock.Now() }"}, ""},
		{"text", map[string]string{"core/agent/a.go": "package agent\nconst Text = \"time.Now()\""}, ""},
		{"now", map[string]string{"core/engine/a.go": "package engine\nimport \"time\"\nvar At = time.Now()"}, "direct time call"},
		{"briefer_now", map[string]string{"core/briefer/a.go": "package briefer\nimport \"time\"\nvar At = time.Now()"}, "direct time call"},
		{"briefer_sleep", map[string]string{"core/briefer/a.go": "package briefer\nimport \"time\"\nfunc f() { time.Sleep(1) }"}, "direct time call"},
		{"release_now", map[string]string{"core/release/a.go": "package release\nimport \"time\"\nvar At = time.Now()"}, "direct time call"},
		{"release_sleep", map[string]string{"core/release/a.go": "package release\nimport \"time\"\nfunc f() { time.Sleep(1) }"}, "direct time call"},
		{"sleep", map[string]string{"core/agent/a.go": "package agent\nimport \"time\"\nfunc f() { time.Sleep(1) }"}, "direct time call"},
		{"alias", map[string]string{"core/engine/a.go": "package engine\nimport clock \"time\"\nvar At = (clock.Now)()"}, "direct time call"},
		{"dot", map[string]string{"core/agent/a.go": "package agent\nimport . \"time\"\nfunc f() { Sleep(1) }"}, "direct time call"},
	})
}

func TestPolicyModuleDependencies(t *testing.T) {
	runCases(t, checkModule, []policyCase{
		{"empty", nil, ""},
		{"allowed", map[string]string{"go.mod": "module example.org/project\nrequire (\nmodernc.org/sqlite v1.0.0\ngolang.org/x/sys v0.1.0\nexample.org/transitive v1.0.0 // indirect\n)\n"}, ""},
		{"single", map[string]string{"go.mod": "module example.org/project\nrequire golang.org/x/sys v0.1.0\n"}, ""},
		{"single_bad", map[string]string{"go.mod": "module example.org/project\nrequire example.org/extra v1.0.0\n"}, "forbidden direct module"},
		{"block_bad", map[string]string{"go.mod": "module example.org/project\nrequire (\ngithub.com/mattn/go-isatty v0.0.24\n)\n"}, "forbidden direct module"},
		{"no_module", map[string]string{"go.mod": "go 1.26\n"}, "missing module"},
	})
}
