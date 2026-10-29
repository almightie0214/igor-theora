package policy

import (
	"fmt"
	"go/ast"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func checkContractList(root string) error {
	files, err := sourceFiles(root, "core", "cmd")
	if err != nil {
		return err
	}
	tests := make(map[string]bool)
	for path, file := range files {
		if !strings.HasSuffix(path, "_test.go") {
			continue
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if ok && contractTest(fn) {
				tests[filepath.ToSlash(filepath.Dir(path))+"/"+strings.TrimPrefix(fn.Name.Name, "Test")] = true
			}
		}
	}
	data, err := os.ReadFile(filepath.Join(root, "docs", "core", "TESTS.md"))
	if err != nil {
		return err
	}
	contracts := contractNames(string(data))
	for name := range tests {
		if !contracts[name] {
			return fmt.Errorf("%s: test without contract", name)
		}
	}
	for name := range contracts {
		if !tests[name] {
			return fmt.Errorf("%s: contract without test", name)
		}
	}
	return nil
}

func contractNames(text string) map[string]bool {
	contracts := make(map[string]bool)
	var dir string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "## 계약이 아닌 것" {
			break
		}
		if strings.HasPrefix(line, "## ") {
			dir = strings.TrimPrefix(line, "## ")
		}
		if !strings.HasPrefix(dir, "core/") && !strings.HasPrefix(dir, "cmd/") {
			continue
		}
		name, _, ok := strings.Cut(strings.TrimPrefix(line, "- "), " — ")
		if strings.HasPrefix(line, "- ") && ok {
			contracts[dir+"/"+name] = true
		}
	}
	return contracts
}

func contractTest(fn *ast.FuncDecl) bool {
	if fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") || fn.Name.Name == "TestMain" || len(fn.Name.Name) == 4 {
		return false
	}
	params := fn.Type.Params.List
	if len(params) != 1 || len(params[0].Names) > 1 {
		return false
	}
	ptr, ok := params[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	typ, ok := ptr.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := typ.X.(*ast.Ident)
	return ok && pkg.Name == "testing" && typ.Sel.Name == "T"
}

func execAllowedFiles() map[string]bool {
	return map[string]bool{
		"core/agent/boundary_test.go":        true,
		"core/gate/process_test.go":          true,
		"core/gitops/smoke_test.go":          true,
		"cmd/theora/console_browser_test.go": true,
	}
}

func checkExecFiles(root string, allowed map[string]bool) error {
	files, err := sourceFiles(root, "core", "cmd")
	if err != nil {
		return err
	}
	module, _, err := moduleEntries(root)
	if err != nil {
		return err
	}
	for path, file := range files {
		if strings.HasPrefix(path, "core/engine/") && strings.HasSuffix(path, "_test.go") {
			if err := checkEngineGit(file, module); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
		if !strings.HasSuffix(path, "_test.go") || allowed[path] {
			continue
		}
		for _, spec := range file.Imports {
			name, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			if name == "os/exec" {
				return fmt.Errorf("%s: os/exec outside allowed test files", path)
			}
		}
	}
	return nil
}
