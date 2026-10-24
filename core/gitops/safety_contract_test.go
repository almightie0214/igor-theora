package gitops

import (
	ast "go/ast"
	parser "go/parser"
	token "go/token"
	filepath "path/filepath"
	strconv "strconv"
	strings "strings"
	testing "testing"
)

func TestGitSafety(t *testing.T) {
	t.Run("safe command construction", checkGitArguments)
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"NoForbiddenGitArguments", checkNoForbiddenGitArguments},
		{"ForbiddenGitArgumentVariants", checkForbiddenGitArgumentVariants},
		{"GitClassTableIsNotAnArgument", checkGitClassTableIsNotAnArgument},
	} {
		t.Run(tc.name, tc.run)
	}
}
func classCommandTable(file *ast.File, target *ast.BasicLit, value string) bool {
	if len(value) < 3 || value[0] != '|' || value[len(value)-1] != '|' {
		return false
	}
	for _, decl := range file.Decls {
		group, ok := decl.(*ast.GenDecl)
		if !ok || group.Tok != token.CONST {
			continue
		}
		for _, item := range group.Specs {
			spec, ok := item.(*ast.ValueSpec)
			if !ok || len(spec.Names) != 1 || len(spec.Values) != 1 || spec.Values[0] != target {
				continue
			}
			name := spec.Names[0].Name
			if name == "writeCommands" || name == "networkCommands" {
				return true
			}
		}
	}
	return false
}

func checkGitClassTableIsNotAnArgument(t *testing.T) {
	for _, tc := range []struct {
		source    string
		forbidden bool
	}{
		{`const writeCommands = "|reset|clean|"`, false},
		{`const networkCommands = "|fetch|push|ls-remote|"`, false},
		{`const otherCommands = "|reset|clean|push|"`, true},
		{`const writeCommands = "reset"`, true},
		{`const networkCommands = "push"`, true},
		{`var writeCommands = "|reset|clean|"`, true},
		{`func probe() { r.run(ctx, path, nil, nil, "reset") }`, true},
		{`func probe() { r.run(ctx, path, nil, nil, "clean") }`, true},
		{`func (r *Repo) CheckoutDetached() { r.run(ctx, path, nil, nil, "checkout", "--force", "--detach", head) }`, false},
		{`func (r *Repo) CheckoutDetached() { r.run(ctx, path, nil, nil, "clean", "-ffdx") }`, false},
		{`func (r *Repo) CheckoutDetached() { r.run(ctx, path, nil, nil, "clean", "-fd") }`, true},
		{`func (r *Repo) CheckoutDetached() { r.run(ctx, path, nil, nil, "checkout", "--force", head) }`, true},
		{`func probe() { r.run(ctx, path, nil, nil, "|fetch|push|ls-remote|") }`, true},
		{`func probe() { r.run(ctx, path, nil, nil, "push", "-u", remote, branch) }`, true},
		{`func probe() { r.run(ctx, path, nil, nil, "push", "--", remote, branch) }`, false},
		{`func probe() { r.run(ctx, path, nil, nil, "push", "--force", remote, branch) }`, true},
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "arguments.go", "package gitops; "+tc.source, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			found = found || forbiddenGitArgument(file, lit, value)
			return true
		})
		if found != tc.forbidden {
			t.Fatalf("%s: forbidden=%v, want=%v", tc.source, found, tc.forbidden)
		}
	}
}

func checkNoForbiddenGitArguments(t *testing.T) {
	t.Parallel()

	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	forceCount := 0
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(value, "--force") {
				forceCount++
			}
			if forbiddenGitArgument(file, lit, value) {
				t.Errorf("%s: forbidden %q", path, value)
			}
			return true
		})
	}
	if forceCount != 2 {
		t.Fatalf("force calls: %d", forceCount)
	}
}

func forbiddenGitArgument(file *ast.File, lit *ast.BasicLit, value string) bool {
	if classCommandTable(file, lit, value) || detachedArgument(file, lit) {
		return false
	}
	for _, arg := range []string{"reset", "clean"} {
		if strings.Contains(value, arg) {
			return true
		}
	}
	if strings.Contains(value, "push") && (value != "push" || !pushArgument(file, lit)) {
		return true
	}
	return strings.Contains(value, "--force") && (value != "--force" || !removalArgument(file, lit))
}

func detachedArgument(file *ast.File, target *ast.BasicLit) bool {
	allowed := false
	for _, decl := range file.Decls {
		method, ok := decl.(*ast.FuncDecl)
		if !ok || method.Name.Name != "CheckoutDetached" {
			continue
		}
		ast.Inspect(method.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) < 6 {
				return true
			}
			fn, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || fn.Sel.Name != "run" {
				return true
			}
			var args []string
			found := false
			for _, arg := range call.Args[4:] {
				found = found || arg == target
				switch value := arg.(type) {
				case *ast.BasicLit:
					args = append(args, value.Value)
				case *ast.Ident:
					args = append(args, value.Name)
				default:
					return true
				}
			}
			command := strings.Join(args, " ")
			allowed = allowed || found && (command == `"checkout" "--force" "--detach" head` || command == `"clean" "-ffdx"`)
			return true
		})
	}
	return allowed
}

func pushArgument(file *ast.File, target *ast.BasicLit) bool {
	allowed := false
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 8 {
			return true
		}
		method, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || method.Sel.Name != "run" || call.Args[4] != target {
			return true
		}
		for i, want := range []string{`"push"`, `"--"`, "remote", "branch"} {
			var value string
			switch arg := call.Args[i+4].(type) {
			case *ast.BasicLit:
				value = arg.Value
			case *ast.Ident:
				value = arg.Name
			}
			if i == 3 && value == "refspec" {
				continue
			}
			if value != want {
				return true
			}
		}
		allowed = true
		return true
	})
	return allowed
}

func checkForbiddenGitArgumentVariants(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args      string
		forbidden bool
		stash     bool
	}{
		{`"stash", "push", "--include-untracked", "--message", message`, true, true},
		{`"push", "--include-untracked", "--message", message`, true, true},
		{`"push", "--", "--include-untracked", "--message", message`, true, true},
		{`"reset --hard"`, true, false},
		{`"git clean -fd"`, true, false},
		{`"push origin main"`, true, false},
		{`"--force-with-lease"`, true, false},
		{`"worktree", "remove", "--force-with-lease"`, true, false},
		{`"branch", "--force"`, true, false},
		{`"worktree remove --force"`, true, false},
		{`"worktree", "remove", "--force"`, false, false},
		{`"merge", "--ff-only"`, false, false},
	} {
		call := "command("
		if tc.stash {
			call = "r.run(ctx, path, nil, nil, "
		}
		file, err := parser.ParseFile(token.NewFileSet(), "arguments.go", "package gitops; func probe() { "+call+tc.args+") }", 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				value, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				found = found || forbiddenGitArgument(file, lit, value)
			}
			return true
		})
		if found != tc.forbidden {
			t.Errorf("%s: forbidden=%v, want %v", tc.args, found, tc.forbidden)
		}
	}
}

func removalArgument(file *ast.File, target *ast.BasicLit) bool {
	allowed := false
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		for i, arg := range call.Args {
			if arg != target || i < 2 {
				continue
			}
			first, ok1 := call.Args[i-2].(*ast.BasicLit)
			second, ok2 := call.Args[i-1].(*ast.BasicLit)
			if ok1 && ok2 && first.Value == `"worktree"` && second.Value == `"remove"` {
				allowed = true
			}
		}
		return true
	})
	return allowed
}
