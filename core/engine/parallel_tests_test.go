package engine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

func TestEngineTestsParallel(t *testing.T) {
	t.Parallel()
	serialTests := map[string]string{
		"TestGateSkipProcess":                        "child process entry point; returns immediately in the parent",
		"TestEngineAffectedProcess":                  "child process entry point; returns immediately in the parent",
		"TestBinaryRevisionPrefersRevisionFile":      "writes and removes os.Executable()+\".revision\"",
		"TestBinaryRevisionIgnoresStaleRevisionFile": "shares the executable revision file and changes executable timestamps",
		"TestWaitProgressStepsOnSignals":             "real-time quiet periods must finish before the 1s fallback tick",
		"TestWaitProgressFailsOnlyWithoutProgress":   "asserts real-time idle and total-wait bounds",
		"TestWaitProgressTracksLastChange":           "asserts real-time progress and idle bounds",
	}
	if len(serialTests) > 10 {
		t.Fatalf("%d serial tests exceed limit 10", len(serialTests))
	}
	paths, err := filepath.Glob("*_test.go")
	if err != nil || len(paths) == 0 {
		t.Fatalf("test source files: %v (%d paths)", err, len(paths))
	}
	tests := map[string]bool{}
	for _, path := range paths {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for name, parallel := range engineTestFunctions(file) {
			tests[name] = parallel
		}
	}
	for _, issue := range parallelTestIssues(tests, serialTests) {
		t.Error(issue)
	}
}

func engineTestFunctions(file *ast.File) map[string]bool {
	tests := map[string]bool{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil || fn.Name.Name == "TestMain" || !strings.HasPrefix(fn.Name.Name, "Test") {
			continue
		}
		params := fn.Type.Params.List
		if len(params) != 1 || len(params[0].Names) != 1 {
			continue
		}
		ptr, ok := params[0].Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		typ, ok := ptr.X.(*ast.SelectorExpr)
		if !ok || typ.Sel.Name != "T" {
			continue
		}
		pkg, ok := typ.X.(*ast.Ident)
		if !ok || pkg.Name != "testing" {
			continue
		}
		tests[fn.Name.Name] = topLevelParallel(fn.Body, params[0].Names[0].Name)
	}
	return tests
}

func topLevelParallel(body *ast.BlockStmt, receiver string) bool {
	for _, stmt := range body.List {
		expr, ok := stmt.(*ast.ExprStmt)
		if !ok {
			continue
		}
		call, ok := expr.X.(*ast.CallExpr)
		if !ok || len(call.Args) != 0 {
			continue
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Parallel" {
			continue
		}
		id, ok := sel.X.(*ast.Ident)
		if ok && id.Name == receiver {
			return true
		}
	}
	return false
}

func parallelTestIssues(tests map[string]bool, serialTests map[string]string) []string {
	var issues []string
	for name, parallel := range tests {
		reason, serial := serialTests[name]
		if !parallel && (!serial || strings.TrimSpace(reason) == "") {
			issues = append(issues, name+" needs a top-level Parallel call or a serial reason")
		}
		if parallel && serial {
			issues = append(issues, name+" is parallel but listed as serial")
		}
	}
	for name := range serialTests {
		if _, exists := tests[name]; !exists {
			issues = append(issues, name+" is listed as serial but does not exist")
		}
	}
	return issues
}

func TestParallelTestRules(t *testing.T) {
	t.Parallel()
	source := `package engine
import "testing"
func TestMain(m *testing.M) {}
func TestNamed(check *testing.T) { check.Parallel() }
func TestLater(t *testing.T) { x := 1; t.Parallel(); _ = x }
func TestNested(t *testing.T) { t.Run("child", func(t *testing.T) { t.Parallel() }) }
func TestConditional(t *testing.T) { if true { t.Parallel() } }
func TestWrongReceiver(t *testing.T) { other.Parallel() }
func TestSerial(t *testing.T) {}
func TestNotATest(x int) {}
`
	file, err := parser.ParseFile(token.NewFileSet(), "cases_test.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	tests := engineTestFunctions(file)
	if len(tests) != 6 || !tests["TestNamed"] || !tests["TestLater"] || tests["TestNested"] || tests["TestConditional"] || tests["TestWrongReceiver"] {
		t.Fatalf("test parallel calls: %v", tests)
	}
	for _, tc := range []struct {
		name   string
		serial map[string]string
		want   int
	}{
		{"missing", nil, 4},
		{"valid", map[string]string{"TestNested": "nested", "TestConditional": "conditional", "TestWrongReceiver": "other", "TestSerial": "shared"}, 0},
		{"empty reason", map[string]string{"TestSerial": " "}, 4},
		{"stale", map[string]string{"TestGone": "deleted"}, 5},
		{"already parallel", map[string]string{"TestNamed": "old"}, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if issues := parallelTestIssues(tests, tc.serial); len(issues) != tc.want {
				t.Fatalf("issues=%v, want %d", issues, tc.want)
			}
		})
	}
}
