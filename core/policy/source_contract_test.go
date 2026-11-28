package policy

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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

func checkPolicyNoDirectClock(t *testing.T) {
	imports := importer.Default()
	for _, name := range []string{"time", "context"} {
		if _, err := imports.Import(name); err != nil {
			t.Fatalf("policy toolchain: import %s: %v", name, err)
		}
	}
	runCases(t, func(root string) error { return checkClock(root, imports) }, clockPolicyCases())
}

func clockPolicyCases() []policyCase {
	cases := []policyCase{
		{"other_package", map[string]string{"core/codex/a.go": "package codex\nimport \"time\"\nvar At = time.Now()"}, ""},
		{"injected", map[string]string{"core/engine/a.go": "package engine\nfunc f(clock interface { Now() int }) int { return clock.Now() }"}, ""},
		{"text", map[string]string{"core/agent/a.go": "package agent\nconst Text = \"time.Now()\""}, ""},
		{"now", map[string]string{"core/engine/a.go": "package engine\nimport \"time\"\nvar At = time.Now()"}, "direct time call"},
		{"sleep", map[string]string{"core/agent/a.go": "package agent\nimport \"time\"\nfunc f() { time.Sleep(1) }"}, "direct time call"},
		{"alias", map[string]string{"core/engine/a.go": "package engine\nimport clock \"time\"\nvar At = (clock.Now)()"}, "direct time call"},
		{"dot", map[string]string{"core/agent/a.go": "package agent\nimport . \"time\"\nfunc f() { Sleep(1) }"}, "direct time call"},
		{"timeout", map[string]string{"core/codex/a_test.go": "package codex\nimport (\"context\"; \"time\")\nfunc f() { context.WithTimeout(context.Background(), 2*time.Second) }"}, "test wallclock call"},
		{"timeout_cause", map[string]string{"core/codex/a_test.go": "package codex\nimport (\"context\"; \"time\")\nfunc f() { context.WithTimeoutCause(context.Background(), time.Second, nil) }"}, "test wallclock call"},
		{"deadline_nonzero", map[string]string{"core/codex/a_test.go": "package codex\nimport (\"context\"; \"time\")\nfunc f() { context.WithDeadline(context.Background(), time.Unix(1, 0)) }"}, "test wallclock call"},
		{"deadline_cause_nonzero", map[string]string{"core/codex/a_test.go": "package codex\nimport (\"context\"; \"time\")\nfunc f() { context.WithDeadlineCause(context.Background(), time.Now(), nil) }"}, "test wallclock call"},
		{"after_fatal", map[string]string{"core/codex/a_test.go": "package codex\nimport (\"testing\"; \"time\")\nfunc f(t *testing.T, d time.Duration) { select { case <-time.After(time.Second + d): t.Fatal(\"timeout\") } }"}, "test wallclock call"},
		{"variable", map[string]string{"core/codex/a_test.go": "package codex\nimport \"time\"\nfunc f() { duration := 2*time.Second; time.Sleep(duration) }"}, "test wallclock call"},
		{"forwarder", map[string]string{"core/gate/a_test.go": "package gate\nimport \"time\"\nfunc f(duration time.Duration) { time.NewTimer(duration + time.Second) }"}, "test wallclock call"},
		{"nonconstant_call", map[string]string{"core/codex/a_test.go": "package codex\nimport \"time\"\nfunc choose(d time.Duration) time.Duration { return d }\nfunc f() { time.Sleep(choose(time.Second)) }"}, "test wallclock call"},
		{"unlisted_deadline", map[string]string{"core/codex/a_test.go": "package codex\nimport (\"context\"; \"testing\"; \"time\")\nfunc f(t *testing.T) { at, _ := t.Deadline(); context.WithTimeout(context.Background(), time.Until(at)) }"}, "test wallclock call"},
		{"unlisted_fixture_method", map[string]string{"cmd/theora/a_test.go": "package main\nimport (\"testing\"; \"time\")\ntype fixture struct{}\nfunc (*fixture) wait(t *testing.T, d time.Duration) { select { case <-time.After(d): t.Fatal(\"timeout\") } }"}, "test wallclock call"},
		{"wrong_package_helper", map[string]string{"core/graph/a_test.go": "package graph\nimport \"time\"\nfunc awaitSignal(d time.Duration) { time.NewTimer(d) }"}, "test wallclock call"},
		{"wrong_receiver_helper", map[string]string{"cmd/theora/a_test.go": "package main\nimport (\"context\"; \"time\")\ntype other struct{}\nfunc (*other) WithTimeout(ctx context.Context, d time.Duration) { context.WithTimeout(ctx, d) }"}, "test wallclock call"},
		{"package_var_wait", map[string]string{"core/codex/a_test.go": "package codex\nimport \"time\"\nvar ch = time.After(time.Second)"}, "test wallclock call"},
		{"sleep_zero", map[string]string{"core/codex/a_test.go": "package codex\nimport \"time\"\nfunc f() { time.Sleep(0) }"}, "test wallclock call"},
		{"nonnumeric_timeout", map[string]string{"core/codex/a_test.go": "package codex\nimport \"context\"\nfunc f() { context.WithTimeout(context.Background(), \"0\") }"}, "test wallclock call"},
		{"internal_test_wait", map[string]string{"internal/structurecheck/a_test.go": "package structurecheck\nimport \"time\"\nfunc f(d time.Duration) { time.After(d) }"}, "test wallclock call"},
		{"context_alias", map[string]string{"core/codex/a_test.go": "package codex\nimport (ctx \"context\"; clock \"time\")\nfunc f() { (ctx.WithTimeout)(ctx.Background(), clock.Minute / 2) }"}, "test wallclock call"},
		{"context_dot", map[string]string{"core/codex/a_test.go": "package codex\nimport (. \"context\"; . \"time\")\nfunc f() { WithTimeout(Background(), Second) }"}, "test wallclock call"},
		{"expired_timeout_zero", map[string]string{"core/codex/a_test.go": "package codex\nimport \"context\"\nfunc f() { context.WithTimeout(context.Background(), 0) }"}, ""},
		{"expired_timeout_const_zero", map[string]string{"core/codex/a_test.go": "package codex\nimport \"context\"\nconst zero = 0\nfunc f() { context.WithTimeout(context.Background(), zero) }"}, ""},
		{"expired_timeout_cause_zero", map[string]string{"core/codex/a_test.go": "package codex\nimport \"context\"\nfunc f() { context.WithTimeoutCause(context.Background(), 0, nil) }"}, ""},
		{"expired_deadline_unix_zero", map[string]string{"core/codex/a_test.go": "package codex\nimport (\"context\"; \"time\")\nfunc f() { context.WithDeadline(context.Background(), time.Unix(0, 0)) }"}, ""},
		{"expired_deadline_alias_zero", map[string]string{"core/codex/a_test.go": "package codex\nimport (ctx \"context\"; clock \"time\")\nfunc f() { ctx.WithDeadline(ctx.Background(), clock.Unix(0, 0)) }"}, ""},
		{"expired_deadline_cause_zero", map[string]string{"core/codex/a_test.go": "package codex\nimport (\"context\"; \"time\")\nfunc f() { context.WithDeadlineCause(context.Background(), time.Unix(0, 0), nil) }"}, ""},
		{"virtual_clock_func", map[string]string{"cmd/theora/a_test.go": "package main\nimport \"time\"\nfunc streamAdvanceBy(d time.Duration) { time.NewTimer(d) }"}, ""},
		{"virtual_clock_method", map[string]string{"cmd/theora/a_test.go": "package main\nimport \"time\"\ntype streamTestWriter struct{}\nfunc (*streamTestWriter) wait(d time.Duration) { time.NewTimer(d) }"}, ""},
		{"fake_clock_value", map[string]string{"cmd/theora/a_test.go": "package main\nimport (\"context\"; \"time\")\ntype chatWriteClock struct{}\nfunc (chatWriteClock) WithTimeout(ctx context.Context, d time.Duration) { context.WithTimeout(ctx, d) }"}, ""},
		{"fake_clock_ptr", map[string]string{"core/agent/a_test.go": "package agent\nimport (\"context\"; \"time\")\ntype browserBoundaryClock struct{}\nfunc (*browserBoundaryClock) WithTimeout(ctx context.Context, d time.Duration) { context.WithTimeout(ctx, d) }"}, ""},
		{"child_process_helper", map[string]string{"core/gate/a_test.go": "package gate\nimport \"time\"\nfunc delayChild(d time.Duration) { time.NewTimer(d) }"}, ""},
		{"deadline_helper_generic", map[string]string{"cmd/theora/a_test.go": "package main\nimport \"time\"\nfunc awaitSignal[T any](d time.Duration) { time.NewTimer(d) }"}, ""},
		{"deadline_helper_ctx", map[string]string{"core/store/a_test.go": "package store\nimport (\"context\"; \"time\")\nfunc contractContext(ctx context.Context, at time.Time) { context.WithDeadline(ctx, at) }"}, ""},
		{"deadline_helper_fileio", map[string]string{"core/fileio/a_test.go": "package fileio\nimport (\"context\"; \"time\")\nfunc lockTestContext(ctx context.Context, at time.Time) { context.WithDeadline(ctx, at) }"}, ""},
		{"context_after_func", map[string]string{"core/codex/a_test.go": "package codex\nimport \"context\"\nfunc f() { context.AfterFunc(context.Background(), func() {}) }"}, ""},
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
		cases = append(cases, policyCase{call.name, map[string]string{"cmd/other/a_test.go": "package other\nimport \"time\"\nfunc f() { time." + call.name + "(" + arguments + ") }"}, "test wallclock call"})
	}
	return append(cases,
		policyCase{"time_alias", map[string]string{"core/codex/a_test.go": "package codex\nimport clock \"time\"\nfunc f() { (clock.After)(+clock.Hour) }"}, "test wallclock call"},
		policyCase{"time_dot", map[string]string{"core/codex/a_test.go": "package codex\nimport . \"time\"\nfunc f() { Sleep(Nanosecond + Microsecond) }"}, "test wallclock call"},
	)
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
	files, err := sourceFiles(root, "core", "cmd/theora", "cmd/e2eselect")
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
		if from == "core/fileio" {
			return target != "modernc.org/sqlite"
		}
		return from != "core/lang" && from != "cmd/e2eselect"
	}
	if target == module+"/cmd/theora/console" {
		return from == "cmd/theora"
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
		"cmd/theora":     {"engine", "config", "store", "graph", "gitops", "gate", "codegraph", "codex", "claude", "policy"},
		"cmd/e2eselect":  {"codegraph", "config", "fileio", "gitops"},
		"core/claude":    {"codex"},
		"core/codegraph": {"gate"},
		"core/engine":    {"graph", "store", "gitops", "gate", "codegraph", "codex", "agent", "config"},
		"core/agent":     {"codex", "gate", "gitops"},
		"core/store":     {"graph"},
	}
	if from == to {
		return true
	}
	if from == "core/fileio" {
		return false
	}
	if (to == "core/lang" || to == "core/fileio") && (from == "cmd/theora" || from == "cmd/theora/console" || strings.HasPrefix(from, "core/")) {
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
		case "Prepare", "Run", "RunCommand", "Start", "StartPipe", "StartDesktop":
			err = fmt.Errorf("real execution in engine test")
		}
		switch packageMember(expression, git) {
		case "Repo", "Open", "OpenWorktree", "InspectProject", "CloneBoundary":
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

type testWaitScope struct {
	pkg, recv, name string
}

type testWaitKind int

const (
	testWaitNone testWaitKind = iota
	testWaitTimer
	testWaitContextTimeout
	testWaitContextDeadline
)

var (
	// Virtual-time helpers called only inside testing/synctest bubbles.
	testVirtualClockHelpers = []testWaitScope{
		{pkg: "cmd/theora", name: "streamAdvanceBy"},
		{pkg: "cmd/theora", recv: "streamTestWriter", name: "wait"},
	}
	// Test-double Clock methods implementing timeout/deadline delegation.
	testFakeClockMethods = []testWaitScope{
		{pkg: "cmd/theora", recv: "chatWriteClock", name: "WithTimeout"},
		{pkg: "cmd/theora", recv: "usageWireClock", name: "WithTimeout"},
		{pkg: "core/agent", recv: "browserBoundaryClock", name: "WithTimeout"},
	}
	// Child-process helpers re-executed as test subjects.
	testChildProcessHelpers = []testWaitScope{
		{pkg: "core/gate", name: "delayChild"},
	}
	// Helpers deriving wait bounds strictly from t.Deadline().
	testDeadlineHelpers = []testWaitScope{
		{pkg: "cmd/theora", name: "contractContext"},
		{pkg: "cmd/theora", name: "awaitSignal"},
		{pkg: "core/agent", name: "awaitSignal"},
		{pkg: "core/agent", name: "loopContext"},
		{pkg: "core/claude", name: "checkClaudeStreamObserver"},
		{pkg: "core/codex", name: "authTestContext"},
		{pkg: "core/codex", name: "awaitSignal"},
		{pkg: "core/config", name: "checkBundledConcurrent"},
		{pkg: "core/fileio", name: "lockTestContext"},
		{pkg: "core/gate", name: "processContext"},
		{pkg: "core/gitops", name: "TestGitConcurrency"},
		{pkg: "core/store", name: "contractContext"},
	}
)

func checkClock(root string, imports types.Importer) error {
	fset := token.NewFileSet()
	files, err := parseSourceFiles(root, fset, "core", "cmd", "internal")
	if err != nil {
		return err
	}
	values := clockValues(fset, files, imports)
	for path, file := range files {
		if err := checkFileClock(path, file, values); err != nil {
			return err
		}
	}
	return nil
}

func checkFileClock(path string, file *ast.File, values *types.Info) error {
	dir := filepath.ToSlash(filepath.Dir(path))
	direct := dir == "core/engine" || dir == "core/agent"
	isTest := strings.HasSuffix(path, "_test.go")
	clock, ctx := importName(file, "time"), importName(file, "context")
	for _, decl := range file.Decls {
		exempt := false
		if fn, ok := decl.(*ast.FuncDecl); ok {
			exempt = isTestWaitExempt(testWaitScope{pkg: dir, recv: receiverTypeName(fn.Recv), name: fn.Name.Name})
		}
		var err error
		ast.Inspect(decl, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			member := packageMember(call.Fun, clock)
			if direct && (member == "Now" || member == "Sleep") {
				err = fmt.Errorf("%s: direct time call", path)
				return false
			}
			if isTest && !exempt {
				if kind, arg := testWaitCall(call, clock, ctx); kind != testWaitNone && !isExpiredContextCall(kind, arg, clock, values) {
					err = fmt.Errorf("%s: test wallclock call", path)
					return false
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

func isTestWaitExempt(scope testWaitScope) bool {
	for _, table := range [][]testWaitScope{
		testVirtualClockHelpers,
		testFakeClockMethods,
		testChildProcessHelpers,
		testDeadlineHelpers,
	} {
		if slices.Contains(table, scope) {
			return true
		}
	}
	return false
}

func receiverTypeName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	expr := ast.Unparen(recv.List[0].Type)
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = ast.Unparen(star.X)
	}
	switch t := expr.(type) {
	case *ast.IndexExpr:
		expr = t.X
	case *ast.IndexListExpr:
		expr = t.X
	}
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name
	}
	return ""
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

func testWaitCall(call *ast.CallExpr, clock, ctx string) (testWaitKind, ast.Expr) {
	switch packageMember(call.Fun, clock) {
	case "Sleep", "After", "AfterFunc", "NewTimer", "NewTicker", "Tick":
		if len(call.Args) > 0 {
			return testWaitTimer, call.Args[0]
		}
		return testWaitNone, nil
	}
	if len(call.Args) <= 1 {
		return testWaitNone, nil
	}
	switch packageMember(call.Fun, ctx) {
	case "WithTimeout", "WithTimeoutCause":
		return testWaitContextTimeout, call.Args[1]
	case "WithDeadline", "WithDeadlineCause":
		return testWaitContextDeadline, call.Args[1]
	}
	return testWaitNone, nil
}

func isExpiredContextCall(kind testWaitKind, arg ast.Expr, clock string, values *types.Info) bool {
	switch kind {
	case testWaitContextTimeout:
		return isZeroConstant(arg, values)
	case testWaitContextDeadline:
		call, ok := ast.Unparen(arg).(*ast.CallExpr)
		if !ok || packageMember(call.Fun, clock) != "Unix" || len(call.Args) != 2 {
			return false
		}
		return isZeroConstant(call.Args[0], values) && isZeroConstant(call.Args[1], values)
	default:
		return false
	}
}

func isZeroConstant(expr ast.Expr, values *types.Info) bool {
	tv, ok := values.Types[ast.Unparen(expr)]
	if !ok || tv.Value == nil {
		return false
	}
	v := constant.ToInt(tv.Value)
	return v.Kind() == constant.Int && constant.Sign(v) == 0
}

func clockValues(fset *token.FileSet, files map[string]*ast.File, imports types.Importer) *types.Info {
	groups := make(map[string][]*ast.File)
	for path, file := range files {
		key := filepath.Dir(path) + "/" + file.Name.Name
		groups[key] = append(groups[key], file)
	}
	values := &types.Info{Types: make(map[ast.Expr]types.TypeAndValue)}
	// Build errors belong to gate; source fixtures and excluded files can be incomplete.
	config := types.Config{Importer: imports, Error: func(error) {}}
	for name, group := range groups {
		_, _ = config.Check(name, fset, group, values)
	}
	return values
}
