package policy

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func policyToolchainRoot(current, path string) (string, error) {
	root := current
	if root == "" {
		// go test prepends the selected toolchain's GOROOT/bin, not an arbitrary Go on PATH.
		first := strings.Split(path, string(os.PathListSeparator))[0]
		if !filepath.IsAbs(first) || !strings.EqualFold(filepath.Base(first), "bin") {
			return "", fmt.Errorf("policy toolchain: first PATH entry is not an absolute GOROOT/bin: %q", first)
		}
		root = filepath.Dir(first)
	}
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("policy toolchain: GOROOT is not absolute: %q", root)
	}
	root = filepath.Clean(root)
	goFile, err := os.Stat(filepath.Join(root, "bin", "go"))
	if os.IsNotExist(err) {
		goFile, err = os.Stat(filepath.Join(root, "bin", "go.exe"))
	}
	if err != nil || !goFile.Mode().IsRegular() {
		return "", fmt.Errorf("policy toolchain: no go executable in %q (stat: %v)", filepath.Join(root, "bin"), err)
	}
	source, err := os.Stat(filepath.Join(root, "src"))
	if err != nil || !source.IsDir() {
		return "", fmt.Errorf("policy toolchain: invalid src directory in %q (stat: %v)", root, err)
	}
	return root, nil
}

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
	imports := importer.Default()
	for _, name := range []string{"time", "context"} {
		if _, err := imports.Import(name); err != nil {
			t.Fatalf("policy toolchain: import %s: %v", name, err)
		}
	}
	cases := []policyCase{
		{"other_package", map[string]string{"core/codex/a.go": "package codex\nimport \"time\"\nvar At = time.Now()"}, ""},
		{"injected", map[string]string{"core/engine/a.go": "package engine\nfunc f(clock interface { Now() int }) int { return clock.Now() }"}, ""},
		{"text", map[string]string{"core/agent/a.go": "package agent\nconst Text = \"time.Now()\""}, ""},
		{"now", map[string]string{"core/engine/a.go": "package engine\nimport \"time\"\nvar At = time.Now()"}, "direct time call"},
		{"sleep", map[string]string{"core/agent/a.go": "package agent\nimport \"time\"\nfunc f() { time.Sleep(1) }"}, "direct time call"},
		{"alias", map[string]string{"core/engine/a.go": "package engine\nimport clock \"time\"\nvar At = (clock.Now)()"}, "direct time call"},
		{"dot", map[string]string{"core/agent/a.go": "package agent\nimport . \"time\"\nfunc f() { Sleep(1) }"}, "direct time call"},
		{"timeout", map[string]string{"core/codex/a_test.go": "package codex\nimport (\"context\"; \"time\")\nfunc f() { context.WithTimeout(context.Background(), 2*time.Second) }"}, "constant test wallclock call"},
		{"named_constant", map[string]string{"core/codex/a_test.go": "package codex\nimport \"time\"\nfunc f() { const count = 2; const delay = count*time.Second; time.Sleep(delay) }"}, "constant test wallclock call"},
		{"duration_conversion", map[string]string{"core/codex/a_test.go": "package codex\nimport \"time\"\nfunc f() { time.After(time.Duration(2)*time.Second) }"}, "constant test wallclock call"},
		{"constant_builtin", map[string]string{"core/codex/a_test.go": "package codex\nimport \"time\"\nfunc f() { time.Sleep(max(time.Second, 2*time.Second)) }"}, "constant test wallclock call"},
		{"constant_conversions", map[string]string{"core/codex/a_test.go": "package codex\nimport \"time\"\nfunc f() { time.Sleep(time.Duration(real(complex(float64(time.Second), 0)))) }"}, "constant test wallclock call"},
		{"implicit_constant", map[string]string{"core/codex/a_test.go": "package codex\nimport \"time\"\nfunc f() { const (first = time.Second; second); time.Sleep(second) }"}, "constant test wallclock call"},
		{"constant_other_file", map[string]string{
			"core/codex/a_test.go": "package codex\nimport \"time\"\nfunc f() { time.Sleep(delay) }",
			"core/codex/b_test.go": "package codex\nimport clock \"time\"\nconst (first, second = iota, clock.Second; count, delay)",
		}, "constant test wallclock call"},
		{"nonconstant_call", map[string]string{"core/codex/a_test.go": "package codex\nimport \"time\"\nfunc choose(d time.Duration) time.Duration { return d }\nfunc f() { time.Sleep(choose(time.Second)) }"}, ""},
		{"builtin_shadow", map[string]string{"core/codex/a_test.go": "package codex\nimport \"time\"\nfunc f(max func(...time.Duration) time.Duration) { time.Sleep(max(time.Second, 2*time.Second)) }"}, ""},
		{"builtin_variable", map[string]string{"core/codex/a_test.go": "package codex\nimport \"time\"\nfunc f(d time.Duration) { time.Sleep(max(d, time.Second)) }"}, ""},
		{"context_alias", map[string]string{"core/codex/a_test.go": "package codex\nimport (ctx \"context\"; clock \"time\")\nfunc f() { (ctx.WithTimeout)(ctx.Background(), clock.Minute / 2) }"}, "constant test wallclock call"},
		{"context_dot", map[string]string{"core/codex/a_test.go": "package codex\nimport (. \"context\"; . \"time\")\nfunc f() { WithTimeout(Background(), Second) }"}, "constant test wallclock call"},
		{"variable", map[string]string{"core/codex/a_test.go": "package codex\nimport \"time\"\nfunc f() { duration := 2*time.Second; time.Sleep(duration) }"}, ""},
		{"forwarder", map[string]string{"core/gate/a_test.go": "package gate\nimport \"time\"\nfunc f(duration time.Duration) { time.NewTimer(duration + time.Second) }"}, ""},
		{"deadline", map[string]string{"core/codex/a_test.go": "package codex\nimport (\"context\"; \"testing\"; \"time\")\nfunc f(t *testing.T) { at, _ := t.Deadline(); context.WithTimeout(context.Background(), time.Until(at)) }"}, ""},
		{"unitless", map[string]string{"core/codex/a_test.go": "package codex\nimport \"time\"\nfunc f() { time.Sleep(0) }"}, ""},
		{"test_text", map[string]string{"cmd/other/a_test.go": "package other\nconst Text = `time.After(time.Second); context.WithTimeout(ctx, time.Hour)`"}, ""},
		{"production_wait", map[string]string{"core/codex/a.go": "package codex\nimport \"time\"\nfunc f() { time.Sleep(time.Second) }"}, ""},
		{"shadow", map[string]string{"core/codex/a_test.go": "package codex\nimport (\"context\"; \"time\")\nfunc f(context interface { WithTimeout(int, time.Duration) }) { context.WithTimeout(0, time.Second) }"}, ""},
		{"dot_shadow", map[string]string{"core/codex/a_test.go": "package codex\nimport . \"time\"\nfunc f(Sleep func(Duration)) { Sleep(Second) }"}, ""},
	}
	for _, call := range []struct{ name, unit string }{
		{"Sleep", "Nanosecond"}, {"After", "Microsecond"}, {"AfterFunc", "Millisecond"},
		{"NewTimer", "Second"}, {"NewTicker", "Minute"}, {"Tick", "Hour"},
	} {
		arguments := "(2 + 3) * time." + call.unit
		if call.name == "AfterFunc" {
			arguments += ", func() {}"
		}
		cases = append(cases, policyCase{call.name, map[string]string{"cmd/other/a_test.go": "package other\nimport \"time\"\nfunc f() { time." + call.name + "(" + arguments + ") }"}, "constant test wallclock call"})
	}
	cases = append(cases,
		policyCase{"time_alias", map[string]string{"core/codex/a_test.go": "package codex\nimport clock \"time\"\nfunc f() { (clock.After)(+clock.Hour) }"}, "constant test wallclock call"},
		policyCase{"time_dot", map[string]string{"core/codex/a_test.go": "package codex\nimport . \"time\"\nfunc f() { Sleep(Nanosecond + Microsecond) }"}, "constant test wallclock call"},
	)
	runCases(t, func(root string) error { return checkClock(root, imports) }, cases)
}

func checkPolicyModuleDependencies(t *testing.T) {
	runCases(t, checkModule, []policyCase{
		{"empty", nil, ""},
		{"allowed", map[string]string{"go.mod": "module example.org/project\nrequire (\nmodernc.org/sqlite v1.0.0\ngolang.org/x/sys v0.1.0\nexample.org/transitive v1.0.0 // indirect\n)\n"}, ""},
		{"single", map[string]string{"go.mod": "module example.org/project\nrequire golang.org/x/sys v0.1.0\n"}, ""},
		{"webview", map[string]string{"go.mod": "module example.org/project\nrequire github.com/wailsapp/go-webview2 v1.0.23\n"}, ""},
		{"single_bad", map[string]string{"go.mod": "module example.org/project\nrequire example.org/extra v1.0.0\n"}, "forbidden direct module"},
		{"block_bad", map[string]string{"go.mod": "module example.org/project\nrequire (\ngithub.com/mattn/go-isatty v0.0.24\n)\n"}, "forbidden direct module"},
		{"no_module", map[string]string{"go.mod": "go 1.26\n"}, "missing module"},
	})
}

func sourceFiles(root string, directories ...string) (map[string]*ast.File, error) {
	return parseSourceFiles(root, token.NewFileSet(), directories...)
}

func parseSourceFiles(root string, fset *token.FileSet, directories ...string) (map[string]*ast.File, error) {
	paths, err := sourcePaths(root, directories...)
	if err != nil {
		return nil, err
	}
	files := make(map[string]*ast.File)
	for _, path := range paths {
		if !strings.HasSuffix(path, ".go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(root, path), nil, parser.ParseComments)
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
	if target == module {
		return from == "core/config"
	}
	if target == "github.com/wailsapp/go-webview2/webviewloader" {
		return from == "cmd/theora"
	}
	if strings.HasPrefix(target, "github.com/modelcontextprotocol/go-sdk/") {
		return from == "core/agent"
	}
	if target == "modernc.org/sqlite" || target == "golang.org/x/sys" || strings.HasPrefix(target, "golang.org/x/sys/") {
		return from != "cmd/affected" && from != "core/lang"
	}
	if strings.HasPrefix(target, module+"/core/") {
		return allowedCoreImport(from, strings.TrimPrefix(target, module+"/"))
	}
	if strings.Contains(strings.Split(target, "/")[0], ".") || target == "C" {
		return false
	}
	pkg, err := build.Default.Import(target, "", build.FindOnly)
	return err == nil && pkg.Goroot && !strings.HasPrefix(target, "internal/")
}

func allowedCoreImport(from, to string) bool {
	directions := map[string][]string{
		"cmd/theora":   {"engine", "config", "store", "graph", "gitops", "gate", "codex", "claude", "policy"},
		"cmd/affected": {},
		"core/claude":  {"codex"},
		"core/engine":  {"graph", "store", "gitops", "gate", "codex", "agent", "config"},
		"core/agent":   {"codex", "gate", "gitops", "config"},
		"core/store":   {"graph"},
	}
	if from == to || to == "core/lang" && (from == "cmd/theora" || strings.HasPrefix(from, "core/")) {
		return true
	}
	for _, name := range directions[from] {
		if to == "core/"+name {
			return true
		}
	}
	return false
}

func checkGitExecutions(root string) error {
	files, err := sourceFiles(root, "core", "cmd")
	if err != nil {
		return err
	}
	for path, file := range files {
		if strings.HasSuffix(path, "_test.go") || strings.HasPrefix(path, "core/gitops/") {
			continue
		}
		name := importName(file, "os/exec")
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			index := 0
			switch packageMember(call.Fun, name) {
			case "Command":
			case "CommandContext":
				index = 1
			default:
				return true
			}
			if len(call.Args) <= index {
				return true
			}
			literal, ok := ast.Unparen(call.Args[index]).(*ast.BasicLit)
			if ok {
				value, _ := strconv.Unquote(literal.Value)
				if value == "git" {
					err = fmt.Errorf("%s: direct git execution outside core/gitops", path)
				}
			}
			return true
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func checkEngineGit(file *ast.File, module string) error {
	git := importName(file, module+"/core/gitops")
	engine := importName(file, module+"/core/engine")
	gate := importName(file, module+"/core/gate")
	references := make(map[ast.Expr]bool)
	for _, id := range file.Unresolved {
		references[id] = true
	}
	var err error
	ast.Inspect(file, func(node ast.Node) bool {
		expression, ok := node.(ast.Expr)
		if !ok {
			return true
		}
		id, local := expression.(*ast.Ident)
		if local && !references[id] {
			return true
		}
		adapter := packageMember(expression, engine)
		if local && file.Name.Name == "engine" {
			adapter = id.Name
		}
		switch adapter {
		case "RepoGit":
			err = fmt.Errorf("real Git adapter in engine test: RepoGit")
		case "CommandGate":
			err = fmt.Errorf("real execution adapter in engine test: CommandGate")
		}
		switch packageMember(expression, gate) {
		case "Run", "RunCommand", "Start", "StartPipe", "StartDesktop":
			err = fmt.Errorf("real execution in engine test")
		}
		switch packageMember(expression, git) {
		case "Repo", "Open", "InspectProject", "CloneBoundary":
			err = fmt.Errorf("real Git repository in engine test")
		}
		return err == nil
	})
	return err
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

func checkClock(root string, imports types.Importer) error {
	fset := token.NewFileSet()
	files, err := parseSourceFiles(root, fset, "core", "cmd")
	if err != nil {
		return err
	}
	values, origins := clockValues(fset, files, imports)
	for path, file := range files {
		dir := filepath.ToSlash(filepath.Dir(path))
		direct := dir == "core/engine" || dir == "core/agent"
		clock, ctx := importName(file, "time"), importName(file, "context")
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			member := packageMember(call.Fun, clock)
			if direct && (member == "Now" || member == "Sleep") {
				err = fmt.Errorf("%s: direct time call", path)
			}
			if strings.HasSuffix(path, "_test.go") {
				arg := waitArgument(call, clock, ctx)
				if arg != nil && values.Types[arg].Value != nil && usesClockUnit(arg, values, origins, make(map[types.Object]bool)) {
					err = fmt.Errorf("%s: constant test wallclock call", path)
				}
			}
			return true
		})
	}
	return err
}

func importName(file *ast.File, path string) string {
	for _, spec := range file.Imports {
		value, _ := strconv.Unquote(spec.Path.Value)
		if value == path {
			if spec.Name != nil {
				return spec.Name.Name
			}
			return filepath.Base(path)
		}
	}
	return ""
}

func packageMember(expression ast.Expr, name string) string {
	expression = ast.Unparen(expression)
	if id, ok := expression.(*ast.Ident); ok {
		if name == "." && id.Obj == nil {
			return id.Name
		}
		return ""
	}
	selector, ok := expression.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	id, ok := ast.Unparen(selector.X).(*ast.Ident)
	if ok && id.Obj == nil && id.Name == name {
		return selector.Sel.Name
	}
	return ""
}

func waitArgument(call *ast.CallExpr, clock, ctx string) ast.Expr {
	index := 0
	switch packageMember(call.Fun, clock) {
	case "Sleep", "After", "AfterFunc", "NewTimer", "NewTicker", "Tick":
	default:
		if packageMember(call.Fun, ctx) != "WithTimeout" {
			return nil
		}
		index = 1
	}
	if len(call.Args) <= index {
		return nil
	}
	return call.Args[index]
}

func clockValues(fset *token.FileSet, files map[string]*ast.File, imports types.Importer) (*types.Info, map[types.Object]ast.Expr) {
	groups := make(map[string][]*ast.File)
	for path, file := range files {
		key := filepath.Dir(path) + "/" + file.Name.Name
		groups[key] = append(groups[key], file)
	}
	values := &types.Info{Types: make(map[ast.Expr]types.TypeAndValue), Defs: make(map[*ast.Ident]types.Object), Uses: make(map[*ast.Ident]types.Object)}
	// Build errors belong to gate; source fixtures and excluded files can be incomplete.
	config := types.Config{Importer: imports, Error: func(error) {}}
	for name, group := range groups {
		_, _ = config.Check(name, fset, group, values)
	}
	return values, clockOrigins(files, values)
}

func clockOrigins(files map[string]*ast.File, values *types.Info) map[types.Object]ast.Expr {
	origins := make(map[types.Object]ast.Expr)
	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			decl, ok := node.(*ast.GenDecl)
			if !ok || decl.Tok != token.CONST {
				return true
			}
			var expressions []ast.Expr
			for _, raw := range decl.Specs {
				spec := raw.(*ast.ValueSpec)
				if len(spec.Values) != 0 {
					expressions = spec.Values
				}
				for index, name := range spec.Names {
					if index < len(expressions) {
						origins[values.Defs[name]] = expressions[index]
					}
				}
			}
			return false
		})
	}
	return origins
}

func usesClockUnit(expression ast.Expr, values *types.Info, origins map[types.Object]ast.Expr, seen map[types.Object]bool) bool {
	found := false
	ast.Inspect(expression, func(node ast.Node) bool {
		if found {
			return false
		}
		id, ok := node.(*ast.Ident)
		if !ok {
			return true
		}
		object, ok := values.Uses[id].(*types.Const)
		if !ok || seen[object] {
			return true
		}
		seen[object] = true
		if pkg := object.Pkg(); pkg != nil && pkg.Path() == "time" {
			switch object.Name() {
			case "Nanosecond", "Microsecond", "Millisecond", "Second", "Minute", "Hour":
				found = true
			}
		}
		if origin := origins[object]; origin != nil {
			found = found || usesClockUnit(origin, values, origins, seen)
		}
		return !found
	})
	return found
}
