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

func checkPolicyTableCount(t *testing.T) {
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

func checkPolicyNoPlatformTests(t *testing.T) {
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

func checkPolicyForbiddenIdentifiers(t *testing.T) {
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

	for _, name := range strings.Fields("Recover Recovery Resume Settle Settlement Receipt Fence Proof Replay Quarantine Preserved Legacy Compat V1 V2 Manager Helper Util Common") {
		cases = append(cases, policyCase{name, map[string]string{"core/graph/a.go": "package graph\nvar Prefix" + name + "Suffix int"}, "forbidden identifier"})
	}
	runCases(t, checkIdentifiers, cases)
}

func checkPolicyNoDirectClock(t *testing.T) {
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

func checkPolicyModuleDependencies(t *testing.T) {
	runCases(t, checkModule, []policyCase{
		{"empty", nil, ""},
		{"allowed", map[string]string{"go.mod": "module example.org/project\nrequire (\nmodernc.org/sqlite v1.0.0\ngolang.org/x/sys v0.1.0\nexample.org/transitive v1.0.0 // indirect\n)\n"}, ""},
		{"single", map[string]string{"go.mod": "module example.org/project\nrequire golang.org/x/sys v0.1.0\n"}, ""},
		{"single_bad", map[string]string{"go.mod": "module example.org/project\nrequire example.org/extra v1.0.0\n"}, "forbidden direct module"},
		{"block_bad", map[string]string{"go.mod": "module example.org/project\nrequire (\ngithub.com/mattn/go-isatty v0.0.24\n)\n"}, "forbidden direct module"},
		{"no_module", map[string]string{"go.mod": "go 1.26\n"}, "missing module"},
	})
}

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
			"cmd/affected": {},
			"core/claude":  {"codex"},
			"core/engine":  {"graph", "store", "gitops", "gate", "codex", "agent", "config", "briefer", "release"},
			"core/briefer": {"codex", "gate", "graph", "store"},
			"core/release": {"agent", "gate", "gitops", "graph", "store"},
			"core/agent":   {"codex", "gate"},
			"core/store":   {"graph"},
		}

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
