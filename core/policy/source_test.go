package policy

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// sourceFiles reads Go files in the policy roots, including excluded build tags.
func sourceFiles(root string, directories ...string) (map[string]*ast.File, error) {
	paths, err := sourcePaths(root, directories...)
	if err != nil {
		return nil, err
	}
	files := make(map[string]*ast.File)
	for _, path := range paths {
		if !strings.HasSuffix(path, ".go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, path), nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		files[path] = file
	}
	return files, nil
}

func sourcePaths(root string, directories ...string) ([]string, error) {
	if len(directories) == 0 {
		directories = []string{"core", "cmd/theora"}
	}
	var paths []string
	for _, dir := range directories {
		base := filepath.Join(root, dir)
		if _, err := os.Stat(base); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			paths = append(paths, filepath.ToSlash(relative))
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return paths, nil
}

func checkImports(root string) error {
	module, _, err := moduleEntries(root)
	if err != nil {
		return err
	}
	files, err := sourceFiles(root, "core", "cmd/theora", "cmd/affected")
	if err != nil {
		return err
	}
	for path, file := range files {
		for _, spec := range file.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			if !allowedImport(module, filepath.ToSlash(filepath.Dir(path)), importPath) {
				return fmt.Errorf("%s: forbidden import %s", path, importPath)
			}
		}
	}
	return nil
}

func allowedImport(module, from, target string) bool {
	if strings.HasPrefix(target, "github.com/modelcontextprotocol/go-sdk/") {
		return from == "core/agent"
	}
	if target == "modernc.org/sqlite" || target == "golang.org/x/sys" || strings.HasPrefix(target, "golang.org/x/sys/") {
		return true
	}
	if strings.HasPrefix(target, module+"/core/") {
		to := strings.TrimPrefix(target, module+"/")
		directions := map[string][]string{
			"cmd/theora":   {"engine", "config", "store", "graph", "gitops", "gate", "codex", "claude", "briefer", "policy"},
			"cmd/affected": {}, // This command uses only the standard library.
			"core/claude":  {"codex"},
			"core/engine":  {"graph", "store", "gitops", "gate", "codex", "agent", "config", "briefer", "release"},
			"core/briefer": {"codex", "gate", "graph", "store"},
			"core/release": {"agent", "gate", "gitops", "graph", "store"},
			"core/agent":   {"codex", "gate"},
			"core/store":   {"graph"},
		}
		// External tests may import the package they test.
		if from == to {
			return true
		}
		for _, name := range directions[from] {
			if to == "core/"+name {
				return true
			}
		}
		return false
	}
	if strings.Contains(strings.Split(target, "/")[0], ".") || target == "C" {
		return false
	}
	pkg, err := build.Default.Import(target, "", build.FindOnly)
	return err == nil && pkg.Goroot && !strings.HasPrefix(target, "internal/")
}

func TestPolicyImportsAllowBudgetFromCommand(t *testing.T) {
	root := fixtureRoot(t, map[string]string{
		"cmd/theora/a.go": "package main\nimport _ \"example.org/project/core/policy\"",
	})
	if err := checkImports(root); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"agent", "briefer", "claude", "codex", "config", "engine", "gate", "gitops", "graph", "release", "store"} {
		writeFixture(t, root, "core/policy/a.go", "package policy\nimport _ \"example.org/project/core/"+target+"\"")
		if err := checkImports(root); err == nil || !strings.Contains(err.Error(), "forbidden import") {
			t.Fatalf("policy to %s: got %v; want forbidden import", target, err)
		}
	}
}

func checkPlatformTests(root string) error {
	files, err := sourceFiles(root)
	if err != nil {
		return err
	}
	for path, file := range files {
		if !strings.HasPrefix(path, "core/") || !strings.HasSuffix(path, "_test.go") {
			continue
		}
		for _, suffix := range []string{"_windows_test.go", "_linux_test.go", "_darwin_test.go"} {
			if strings.HasSuffix(path, suffix) {
				return fmt.Errorf("platform test filename: %s", path)
			}
		}
		for _, group := range file.Comments {
			for _, comment := range group.List {
				if strings.HasPrefix(comment.Text, "//go:build") {
					return fmt.Errorf("test build constraint: %s", path)
				}
			}
		}
	}
	return nil
}

func forbiddenName(name string) bool {
	words := strings.Fields("recover recovery resume settle settlement receipt fence proof replay quarantine preserved legacy compat v1 v2 manager helper util common")
	for _, word := range words {
		if strings.Contains(strings.ToLower(name), word) {
			return true
		}
	}
	return false
}

func checkIdentifiers(root string) error {
	paths, err := sourcePaths(root)
	if err != nil {
		return err
	}
	for _, path := range paths {
		if forbiddenName(filepath.Base(path)) {
			return fmt.Errorf("forbidden filename: %s", path)
		}
	}
	files, err := sourceFiles(root)
	if err != nil {
		return err
	}
	for path, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			id, ok := node.(*ast.Ident)
			if !ok || !forbiddenName(id.Name) {
				return true
			}
			if builtinReference(file, id) && !packageDeclares(files, path, id.Name) {
				return true
			}
			err = fmt.Errorf("%s: forbidden identifier %s", path, id.Name)
			return false
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func builtinReference(file *ast.File, id *ast.Ident) bool {
	if id.Name != "recover" || id.Obj != nil {
		return false
	}
	for _, spec := range file.Imports {
		if spec.Name != nil && spec.Name.Name == id.Name {
			return false
		}
	}
	for _, unresolved := range file.Unresolved {
		if unresolved == id {
			return true
		}
	}
	return false
}

func packageDeclares(files map[string]*ast.File, path, name string) bool {
	for otherPath, file := range files {
		if filepath.Dir(otherPath) == filepath.Dir(path) && file.Scope.Lookup(name) != nil {
			return true
		}
	}
	return false
}

func checkClock(root string) error {
	files, err := sourceFiles(root)
	if err != nil {
		return err
	}
	for path, file := range files {
		dir := filepath.ToSlash(filepath.Dir(path))
		if dir != "core/engine" && dir != "core/agent" && dir != "core/briefer" && dir != "core/release" {
			continue
		}
		for _, spec := range file.Imports {
			if spec.Path.Value != `"time"` {
				continue
			}
			name := "time"
			if spec.Name != nil {
				name = spec.Name.Name
			}
			ast.Inspect(file, func(node ast.Node) bool {
				if call, ok := node.(*ast.CallExpr); ok && clockCall(call.Fun, name) {
					err = fmt.Errorf("%s: direct time call", path)
				}
				return true
			})
		}
	}
	return err
}

func clockCall(expression ast.Expr, name string) bool {
	expression = ast.Unparen(expression)
	if id, ok := expression.(*ast.Ident); ok {
		return name == "." && id.Obj == nil && (id.Name == "Now" || id.Name == "Sleep")
	}
	selector, ok := expression.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := selector.X.(*ast.Ident)
	return ok && id.Obj == nil && id.Name == name && (selector.Sel.Name == "Now" || selector.Sel.Name == "Sleep")
}
