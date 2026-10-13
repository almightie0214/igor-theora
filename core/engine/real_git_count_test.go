package engine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Shared fixture dispatch is evaluated at its call sites: false is the fake
// fixture, true is the real fixture. Following both arms would count every test.
func fixtureGraph(files []*ast.File) map[string][]string {
	graph := map[string][]string{}
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Name.Name == "newConfiguredFixture" {
				continue
			}
			name := fn.Name.Name
			if fn.Recv != nil {
				name = "." + name
			}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				switch n := node.(type) {
				case *ast.Ident:
					// Include function values passed to t.Run, not just direct calls.
					graph[name] = append(graph[name], n.Name)
				case *ast.SelectorExpr:
					graph[name] = append(graph[name], "."+n.Sel.Name)
				case *ast.CallExpr:
					if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "newConfiguredFixture" {
						if len(n.Args) == 5 {
							if value, ok := n.Args[4].(*ast.Ident); !ok || value.Name != "false" {
								graph[name] = append(graph[name], "newGitFixture")
							}
						}
					}
				}
				return true
			})
		}
	}
	return graph
}

func reachesGit(graph map[string][]string, name string, seen map[string]bool) bool {
	if name == "newGitFixture" || name == ".openGit" {
		return true
	}
	if seen[name] {
		return false
	}
	seen[name] = true
	for _, next := range graph[name] {
		if reachesGit(graph, next, seen) {
			return true
		}
	}
	return false
}

func realGitTests(files []*ast.File) []string {
	graph := fixtureGraph(files)
	var names []string
	for name := range graph {
		if strings.HasPrefix(name, "Test") && reachesGit(graph, name, map[string]bool{}) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func TestRealGitFixtureCount(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, path := range paths {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	names := realGitTests(files)
	t.Logf("%d tests reach real Git (measured limit 88)", len(names))
	// Preserve the slow-tests reductions and two budget continuation cases (86).
	// Two line-budget regressions require Git's CRLF clean filters and a textual
	// merge whose independently valid Go inputs produce a syntax error (88).
	// All remaining Git-content/disk-state cases are catalogued with reasons.
	if len(names) > 88 {
		t.Fatalf("%d real Git tests exceed measured limit 88", len(names))
	}
	for _, name := range names {
		reason := realGitReason(name)
		if reason == "" {
			t.Errorf("uncatalogued real Git test: %s", name)
		}
		t.Logf("%s: %s", name, reason)
	}
}

func TestRealGitFixtureGraph(t *testing.T) {
	t.Parallel()
	source := `package engine
 func TestDirect() { newGitFixture() }
 func TestIndirect() { first() }
 func first() { second() }
 func second() { first(); newGitFixture() }
 func TestCallback() { t.Run("case", second) }
 func TestMethod() { f.actual() }
 func (f *fixture) actual() { second() }
 func TestConfiguredReal() { newConfiguredFixture(t, nil, nil, 9, true) }
 func TestConfiguredFake() { newConfiguredFixture(t, nil, nil, 9, false) }
  func TestConfiguredChoice() { newConfiguredFixture(t, nil, nil, 9, chooseReal) }
  func TestFunctionValue() { callback := first; t.Run("case", callback) }
  func TestFakeCycle() { fakeFirst() }
  func fakeFirst() { fakeSecond() }
  func fakeSecond() { fakeFirst(); newFixture() }
 func TestFake() { newFixture() }
 func newFixture() { newConfiguredFixture(t, nil, nil, 9, false) }
 func newConfiguredFixture(t, tasks, edges, issue, real int) { f.openGit() }
 func (f *fixture) openGit() {}
 `
	file, err := parser.ParseFile(token.NewFileSet(), "cases_test.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(realGitTests([]*ast.File{file}), ",")
	want := "TestCallback,TestConfiguredChoice,TestConfiguredReal,TestDirect,TestFunctionValue,TestIndirect,TestMethod"
	if got != want {
		t.Fatalf("real Git roots = %s, want %s", got, want)
	}
}
