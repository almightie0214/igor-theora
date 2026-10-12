package engine

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestEngineUsesGitInterfaceOnly(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for _, pos := range gitBypassSites(file) {
			t.Errorf("%s: engine must use Deps.Git, not gitops.Open or a *gitops.Repo assertion", fset.Position(pos))
		}
	}
	if checked == 0 {
		t.Fatal("no engine production sources checked")
	}
}

func gitBypassSites(file *ast.File) []token.Pos {
	name := ""
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil || path != "github.com/almightie0214/igor-theora/core/gitops" {
			continue
		}
		name = "gitops"
		if imp.Name != nil {
			name = imp.Name.Name
		}
	}
	var sites []token.Pos
	ast.Inspect(file, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.CallExpr:
			if gitSymbol(node.Fun, name, "Open") {
				sites = append(sites, node.Pos())
			}
		case *ast.TypeAssertExpr:
			ptr, ok := ast.Unparen(node.Type).(*ast.StarExpr)
			if ok && gitSymbol(ptr.X, name, "Repo") {
				sites = append(sites, node.Pos())
			}
		}
		return true
	})
	return sites
}

func gitSymbol(expr ast.Expr, pkg, symbol string) bool {
	expr = ast.Unparen(expr)
	if pkg == "." {
		id, ok := expr.(*ast.Ident)
		return ok && id.Name == symbol
	}
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := selector.X.(*ast.Ident)
	return ok && id.Name == pkg && selector.Sel.Name == symbol
}

func TestGitBypassSites(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, source string
		want         int
	}{
		{"open", `package engine; import "github.com/almightie0214/igor-theora/core/gitops"; func f() { gitops.Open(ctx, path, branch) }`, 1},
		{"assertion", `package engine; import "github.com/almightie0214/igor-theora/core/gitops"; func f() { _ = g.(*gitops.Repo) }`, 1},
		{"alias", `package engine; import ops "github.com/almightie0214/igor-theora/core/gitops"; func f() { ops.Open(ctx, path, branch); _ = g.(*ops.Repo) }`, 2},
		{"dot", `package engine; import . "github.com/almightie0214/igor-theora/core/gitops"; func f() { Open(ctx, path, branch); _ = g.(*Repo) }`, 2},
		{"parentheses", `package engine; import "github.com/almightie0214/igor-theora/core/gitops"; func f() { (gitops.Open)(ctx, path, branch); _ = g.(*(gitops.Repo)) }`, 2},
		{"adapter", `package engine; import "github.com/almightie0214/igor-theora/core/gitops"; type RepoGit struct { *gitops.Repo }; func f() { g.Bind(ctx, branch) }`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseFile(token.NewFileSet(), "sample.go", tc.source, 0)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(gitBypassSites(file)); got != tc.want {
				t.Fatalf("bypass sites = %d, want %d", got, tc.want)
			}
		})
	}
}

type boundGit struct {
	Git
	ctx    context.Context
	branch string
	next   Git
	err    error
}

func (g *boundGit) Bind(ctx context.Context, branch string) (Git, error) {
	g.ctx, g.branch = ctx, branch
	return g.next, g.err
}

func TestEngineBindsInjectedGit(t *testing.T) {
	t.Parallel()
	next := &boundGit{}
	given := &boundGit{next: next}
	e := New(Deps{Git: given, ProjectPath: t.TempDir(), Branch: "main"})
	ctx := t.Context()
	got, err := e.repo(ctx, "task")
	if err != nil || got != next || given.ctx != ctx || given.branch != "task" {
		t.Fatalf("bound handle = %v, %v; context = %v, branch = %q", got, err, given.ctx, given.branch)
	}
	wantErr := errors.New("branch unavailable")
	given.next, given.err = nil, wantErr
	got, err = e.repo(ctx, "missing")
	if got != nil || err != wantErr || given.branch != "missing" {
		t.Fatalf("failed bind = %v, %v; branch = %q", got, err, given.branch)
	}
}
