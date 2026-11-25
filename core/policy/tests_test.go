package policy

import (
	"fmt"
	"go/ast"
	"go/token"
	"path"
	"strconv"
	"strings"
	"testing"
)

func execAllowedFiles() map[string]bool {
	return map[string]bool{
		"core/agent/boundary_test.go": true,
		"core/gate/process_test.go":   true,
		"core/gitops/smoke_test.go":   true,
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

func checkPolicyTestOutsideReads(t *testing.T) {
	cases := []policyCase{
		{"filepath_join_parent", map[string]string{
			"core/p/a_test.go": "package p\nimport \"path/filepath\"\nfunc f() { _ = filepath.Join(\"..\", \"x\") }",
		}, "outside read"},
		{"path_join_parent", map[string]string{
			"core/p/a_test.go": "package p\nimport \"path\"\nfunc f() { _ = path.Join(\"a\", \"..\") }",
		}, "outside read"},
		{"filepath_join_alias", map[string]string{
			"core/p/a_test.go": "package p\nimport fp \"path/filepath\"\nfunc f() { _ = (fp.Join)((\"..\")) }",
		}, "outside read"},
		{"os_readfile_parent", map[string]string{
			"core/p/a_test.go": "package p\nimport \"os\"\nfunc f() { _, _ = os.ReadFile(\"../../theora.gate.json\") }",
		}, "outside read"},
		{"os_symlink_parent", map[string]string{
			"core/p/a_test.go": "package p\nimport \"os\"\nfunc f() { _ = os.Symlink(\"../target\", \"link\") }",
		}, "outside read"},
		{"filepath_glob_parent", map[string]string{
			"core/p/a_test.go": "package p\nimport \"path/filepath\"\nfunc f() { _, _ = filepath.Glob(\"../roles/*.md\") }",
		}, "outside read"},
		{"runtime_caller", map[string]string{
			"core/p/a_test.go": "package p\nimport \"runtime\"\nfunc f() { _, _, _, _ = runtime.Caller(0) }",
		}, "outside read"},
		{"runtime_caller_alias", map[string]string{
			"core/p/a_test.go": "package p\nimport rt \"runtime\"\nfunc f() { _, _, _, _ = (rt.Caller)(0) }",
		}, "outside read"},
		{"method_named_repoRoot", map[string]string{
			"core/p/a_test.go": "package p\nimport \"path/filepath\"\ntype x struct{}\nfunc (x) repoRoot() string { return filepath.Join(\"..\", \"..\") }",
		}, "outside read"},
		{"repoRoot_without_directive", map[string]string{
			"core/p/fixture_test.go": "package p\nimport \"path/filepath\"\nfunc repoRoot() string { return filepath.Join(\"..\", \"..\") }",
			"core/p/a_test.go":       "package p\nfunc f() { _ = repoRoot() }",
		}, "//theora:reads"},
		{"invalid_directive_empty", map[string]string{
			"core/p/a_test.go": "//theora:reads\npackage p\n",
		}, "invalid //theora:reads"},
		{"invalid_directive_parent", map[string]string{
			"core/p/a_test.go": "//theora:reads ../secret\npackage p\n",
		}, "invalid //theora:reads"},
		{"invalid_directive_trailing_slash", map[string]string{
			"core/p/a_test.go": "//theora:reads roles/\npackage p\n",
		}, "invalid //theora:reads"},
		{"invalid_directive_trailing_glob_slash", map[string]string{
			"core/p/a_test.go": "//theora:reads roles/*/\npackage p\n",
		}, "invalid //theora:reads"},
		{"invalid_directive_trailing_doublestar_slash", map[string]string{
			"core/p/a_test.go": "//theora:reads roles/**/\npackage p\n",
		}, "invalid //theora:reads"},
		{"invalid_directive_partial_doublestar", map[string]string{
			"core/p/a_test.go": "//theora:reads web/src/**.css\npackage p\n",
		}, "invalid //theora:reads"},
		{"repoRoot_with_directive", map[string]string{
			"core/p/fixture_test.go": "package p\nimport (\"path/filepath\"; \"runtime\")\nfunc repoRoot() string { _, _, _, _ = runtime.Caller(0); return filepath.Join(\"..\", \"..\") }",
			"core/p/a_test.go":       "//theora:reads roles/**\npackage p\nfunc f() { _ = repoRoot() }",
		}, ""},
		{"value_literals_allowed", map[string]string{
			"core/p/a_test.go": "package p\nimport \"os\"\nfunc f(base, head string) {\n\t_ = base + \"..\" + head\n\t_ = []string{\"../x\", \"..\"}\n\ttarget := \"../target\"\n\t_ = os.Symlink(target, \"link\")\n}",
		}, ""},
		{"production_ignored", map[string]string{
			"core/p/a.go": "package p\nimport (\"path/filepath\"; \"runtime\")\nfunc f() { _, _, _, _ = runtime.Caller(0); _ = filepath.Join(\"..\", \"..\") }",
		}, ""},
	}
	runCases(t, checkTestOutsideReads, cases)
}

func checkTestOutsideReads(root string) error {
	files, err := sourceFiles(root, "core", "cmd", "internal")
	if err != nil {
		return err
	}
	for name, file := range files {
		if !strings.HasSuffix(name, "_test.go") {
			continue
		}
		if err := checkFileOutsideReads(name, file); err != nil {
			return err
		}
	}
	return nil
}

type outsideReadImports struct {
	fp, p, os, rt string
}

func checkFileOutsideReads(name string, file *ast.File) error {
	hasReads, err := checkReadsDirectives(name, file)
	if err != nil {
		return err
	}
	imp := outsideReadImports{
		fp: importName(file, "path/filepath"),
		p:  importName(file, "path"),
		os: importName(file, "os"),
		rt: importName(file, "runtime"),
	}
	callsRepoRoot := false
	for _, decl := range file.Decls {
		inRepoRoot := isRepoRootFunc(decl)
		var foundErr error
		ast.Inspect(decl, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if isRepoRootCall(call) {
				callsRepoRoot = true
			}
			if !inRepoRoot {
				if reason := forbiddenOutsideReadCall(call, imp); reason != "" {
					foundErr = fmt.Errorf("%s: outside read outside repoRoot (%s)", name, reason)
					return false
				}
			}
			return true
		})
		if foundErr != nil {
			return foundErr
		}
	}
	if callsRepoRoot && !hasReads {
		return fmt.Errorf("%s: calls repoRoot without //theora:reads directive", name)
	}
	return nil
}

func isRepoRootFunc(decl ast.Decl) bool {
	fn, ok := decl.(*ast.FuncDecl)
	return ok && fn.Recv == nil && fn.Name.Name == "repoRoot"
}

func isRepoRootCall(call *ast.CallExpr) bool {
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	return ok && id.Name == "repoRoot" && (id.Obj == nil || id.Obj.Kind == ast.Fun)
}

func forbiddenOutsideReadCall(call *ast.CallExpr, imp outsideReadImports) string {
	if imp.rt != "" && packageMember(call.Fun, imp.rt) == "Caller" {
		return "runtime.Caller"
	}
	if isJoinCall(call.Fun, imp) && hasArgMatching(call.Args, func(v string) bool {
		return v == ".." || strings.HasPrefix(v, "../") || strings.HasPrefix(v, `..\`)
	}) {
		return "Join with parent segment"
	}
	if isOSOrFilepathCall(call.Fun, imp) && hasArgMatching(call.Args, func(v string) bool {
		return strings.HasPrefix(v, "../") || strings.HasPrefix(v, `..\`)
	}) {
		return "os/filepath call with parent prefix"
	}
	return ""
}

func isJoinCall(fun ast.Expr, imp outsideReadImports) bool {
	return (imp.fp != "" && packageMember(fun, imp.fp) == "Join") ||
		(imp.p != "" && packageMember(fun, imp.p) == "Join")
}

func isOSOrFilepathCall(fun ast.Expr, imp outsideReadImports) bool {
	return (imp.os != "" && packageMember(fun, imp.os) != "") ||
		(imp.fp != "" && packageMember(fun, imp.fp) != "")
}

func hasArgMatching(args []ast.Expr, match func(string) bool) bool {
	for _, arg := range args {
		lit, ok := ast.Unparen(arg).(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			continue
		}
		if value, err := strconv.Unquote(lit.Value); err == nil && match(value) {
			return true
		}
	}
	return false
}

func checkReadsDirectives(name string, file *ast.File) (bool, error) {
	found := false
	for _, group := range file.Comments {
		for _, comment := range group.List {
			rest, ok := strings.CutPrefix(comment.Text, "//theora:reads")
			if !ok || (len(rest) > 0 && rest[0] != ' ' && rest[0] != '\t') {
				continue
			}
			fields := strings.Fields(rest)
			if len(fields) == 0 {
				return false, fmt.Errorf("%s: invalid //theora:reads directive: empty", name)
			}
			for _, pattern := range fields {
				if err := validateReadDirectivePattern(pattern); err != nil {
					return false, fmt.Errorf("%s: invalid //theora:reads pattern %q: %w", name, pattern, err)
				}
			}
			found = true
		}
	}
	return found, nil
}

func validateReadDirectivePattern(pattern string) error {
	if pattern == "" || strings.Contains(pattern, "\\") || strings.HasPrefix(pattern, "/") || strings.HasSuffix(pattern, "/") {
		return fmt.Errorf("must be repository-relative slash path without trailing slash")
	}
	for _, seg := range strings.Split(pattern, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("invalid segment %q", seg)
		}
		if seg == "**" {
			continue
		}
		if strings.Contains(seg, "**") {
			return fmt.Errorf("invalid segment %q: ** must occupy a whole path segment", seg)
		}
		if _, err := path.Match(seg, ""); err != nil {
			return err
		}
	}
	return nil
}
