package gitops

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"
)

// Classification data is not executable argv. Exempt only the two named
// constant tables, not variables, arbitrary constants or command arguments.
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

func TestGitClassTableIsNotAnArgument(t *testing.T) {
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
