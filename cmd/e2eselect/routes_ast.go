package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type consoleAST struct {
	funcs       map[string]*ast.FuncDecl
	routeGroups map[string]bool
}

func parseConsoleAST(root string) (consoleAST, error) {
	dir := filepath.Join(root, "cmd", "theora")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return consoleAST{}, nil
	}
	if err != nil {
		return consoleAST{}, fmt.Errorf("read cmd/theora: %w", err)
	}
	fset := token.NewFileSet()
	parsed := consoleAST{
		funcs:       make(map[string]*ast.FuncDecl),
		routeGroups: make(map[string]bool),
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		if err != nil {
			continue
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if ok && fn.Recv == nil && fn.Name != nil {
				parsed.funcs[fn.Name.Name] = fn
			}
		}
	}
	if fn := parsed.funcs["consoleRoutes"]; fn != nil && fn.Body != nil {
		extractConsoleRouteGroups(fn.Body, parsed.routeGroups)
	}
	return parsed, nil
}

func extractConsoleRouteGroups(body *ast.BlockStmt, groups map[string]bool) {
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || !isIdent(call.Fun, "consoleJoinRoutes") {
			return true
		}
		for _, arg := range call.Args {
			sub, ok := arg.(*ast.CallExpr)
			if !ok {
				continue
			}
			if fnIdent, ok := sub.Fun.(*ast.Ident); ok {
				groups[fnIdent.Name] = true
			}
		}
		return true
	})
}

func extractGroupRoutes(groupName string, pkgFuncs map[string]*ast.FuncDecl) []extractedRoute {
	fn := pkgFuncs[groupName]
	if fn == nil || fn.Body == nil {
		return nil
	}
	var routes []extractedRoute
	walkRouteStmts(fn.Body.List, map[string][]string{}, pkgFuncs, &routes)
	return routes
}

func walkRouteStmts(stmts []ast.Stmt, sliceVars map[string][]string, pkgFuncs map[string]*ast.FuncDecl, out *[]extractedRoute) {
	for _, stmt := range stmts {
		walkRouteStmt(stmt, sliceVars, pkgFuncs, out)
	}
}

func walkRouteStmt(stmt ast.Stmt, sliceVars map[string][]string, pkgFuncs map[string]*ast.FuncDecl, out *[]extractedRoute) {
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		recordSliceAssign(s, sliceVars)
		for _, rhs := range s.Rhs {
			collectRoutesFromExpr(rhs, sliceVars, pkgFuncs, out)
		}
	case *ast.ReturnStmt:
		for _, res := range s.Results {
			collectRoutesFromExpr(res, sliceVars, pkgFuncs, out)
		}
	case *ast.ExprStmt:
		collectRoutesFromExpr(s.X, sliceVars, pkgFuncs, out)
	case *ast.RangeStmt:
		walkRouteRange(s, sliceVars, pkgFuncs, out)
	case *ast.BlockStmt:
		walkRouteStmts(s.List, cloneSliceMap(sliceVars), pkgFuncs, out)
	case *ast.IfStmt:
		walkRouteIf(s, sliceVars, pkgFuncs, out)
	}
}

func recordSliceAssign(s *ast.AssignStmt, sliceVars map[string][]string) {
	if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
		return
	}
	id, ok := s.Lhs[0].(*ast.Ident)
	if !ok {
		return
	}
	if vals, ok := extractStringSliceLit(s.Rhs[0]); ok {
		sliceVars[id.Name] = vals
	}
}

func walkRouteRange(s *ast.RangeStmt, sliceVars map[string][]string, pkgFuncs map[string]*ast.FuncDecl, out *[]extractedRoute) {
	if s.Body == nil {
		return
	}
	inner := cloneSliceMap(sliceVars)
	if vals := resolveStringSliceExpr(s.X, sliceVars); len(vals) > 0 {
		if valID, ok := s.Value.(*ast.Ident); ok && valID.Name != "_" {
			inner[valID.Name] = vals
		}
	}
	walkRouteStmts(s.Body.List, inner, pkgFuncs, out)
}

func walkRouteIf(s *ast.IfStmt, sliceVars map[string][]string, pkgFuncs map[string]*ast.FuncDecl, out *[]extractedRoute) {
	if s.Body != nil {
		walkRouteStmts(s.Body.List, cloneSliceMap(sliceVars), pkgFuncs, out)
	}
	if s.Else != nil {
		walkRouteStmt(s.Else, cloneSliceMap(sliceVars), pkgFuncs, out)
	}
}

func collectRoutesFromExpr(expr ast.Expr, sliceVars map[string][]string, pkgFuncs map[string]*ast.FuncDecl, out *[]extractedRoute) {
	if expr == nil {
		return
	}
	switch e := ast.Unparen(expr).(type) {
	case *ast.CompositeLit:
		if isConsoleRouteSliceType(e.Type) {
			for _, elt := range e.Elts {
				if sub, ok := ast.Unparen(elt).(*ast.CompositeLit); ok {
					appendRouteFromLiteral(sub, sliceVars, pkgFuncs, out)
				} else {
					collectRoutesFromExpr(elt, sliceVars, pkgFuncs, out)
				}
			}
			return
		}
		if isConsoleRouteType(e.Type) {
			appendRouteFromLiteral(e, sliceVars, pkgFuncs, out)
		}
	case *ast.CallExpr:
		if isIdent(e.Fun, "consolePostRoute") {
			appendPostRoutes(e, sliceVars, out)
			return
		}
		for _, arg := range e.Args {
			collectRoutesFromExpr(arg, sliceVars, pkgFuncs, out)
		}
	}
}

func appendPostRoutes(call *ast.CallExpr, sliceVars map[string][]string, out *[]extractedRoute) {
	if len(call.Args) == 0 {
		*out = append(*out, extractedRoute{unknown: true})
		return
	}
	paths := resolveStringValues(call.Args[0], sliceVars)
	if len(paths) == 0 {
		*out = append(*out, extractedRoute{unknown: true})
		return
	}
	for _, p := range paths {
		*out = append(*out, extractedRoute{patterns: []routePattern{{path: p}}, hasServeOrAPI: true})
	}
}

type routeLitFields struct {
	pathExpr  ast.Expr
	matchExpr ast.Expr
	shell     bool
	hasExec   bool
}

func parseRouteLitFields(lit *ast.CompositeLit) routeLitFields {
	var f routeLitFields
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "path":
			f.pathExpr = kv.Value
		case "match":
			f.matchExpr = kv.Value
		case "shell":
			f.shell = isIdent(kv.Value, "true")
		case "api", "serve":
			f.hasExec = true
		}
	}
	return f
}

func appendRouteFromLiteral(lit *ast.CompositeLit, sliceVars map[string][]string, pkgFuncs map[string]*ast.FuncDecl, out *[]extractedRoute) {
	f := parseRouteLitFields(lit)
	if f.pathExpr != nil {
		paths := resolveStringValues(f.pathExpr, sliceVars)
		if len(paths) == 0 {
			*out = append(*out, extractedRoute{unknown: true})
			return
		}
		for _, p := range paths {
			*out = append(*out, extractedRoute{patterns: []routePattern{{path: p}}, shell: f.shell, hasServeOrAPI: f.hasExec})
		}
		return
	}
	if f.matchExpr != nil {
		pats, ok := extractMatchPatterns(f.matchExpr, pkgFuncs)
		if !ok || len(pats) == 0 {
			*out = append(*out, extractedRoute{unknown: true})
			return
		}
		*out = append(*out, extractedRoute{patterns: pats, shell: f.shell, hasServeOrAPI: f.hasExec})
		return
	}
	*out = append(*out, extractedRoute{unknown: true})
}

func isConsoleRouteType(expr ast.Expr) bool {
	return isIdent(expr, "consoleRoute")
}

func isConsoleRouteSliceType(expr ast.Expr) bool {
	arr, ok := expr.(*ast.ArrayType)
	return ok && arr.Len == nil && isIdent(arr.Elt, "consoleRoute")
}

func isPkgCall(call *ast.CallExpr, pkg, fn string) bool {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	return ok && isIdent(sel.X, pkg) && sel.Sel.Name == fn
}

func isIdent(expr ast.Expr, name string) bool {
	if expr == nil {
		return false
	}
	id, ok := ast.Unparen(expr).(*ast.Ident)
	return ok && id.Name == name
}

func unquoteStringLit(expr ast.Expr) (string, bool) {
	lit, ok := ast.Unparen(expr).(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	val, err := strconv.Unquote(lit.Value)
	return val, err == nil
}

func resolveStringValues(expr ast.Expr, sliceVars map[string][]string) []string {
	if val, ok := unquoteStringLit(expr); ok {
		return []string{val}
	}
	if id, ok := ast.Unparen(expr).(*ast.Ident); ok {
		return sliceVars[id.Name]
	}
	return nil
}

func resolveStringSliceExpr(expr ast.Expr, sliceVars map[string][]string) []string {
	if vals, ok := extractStringSliceLit(expr); ok {
		return vals
	}
	if id, ok := ast.Unparen(expr).(*ast.Ident); ok {
		return sliceVars[id.Name]
	}
	return nil
}

func extractStringSliceLit(expr ast.Expr) ([]string, bool) {
	lit, ok := ast.Unparen(expr).(*ast.CompositeLit)
	if !ok {
		return nil, false
	}
	arr, ok := lit.Type.(*ast.ArrayType)
	if !ok || arr.Len != nil || !isIdent(arr.Elt, "string") {
		return nil, false
	}
	out := make([]string, 0, len(lit.Elts))
	for _, elt := range lit.Elts {
		val, ok := unquoteStringLit(elt)
		if !ok {
			return nil, false
		}
		out = append(out, val)
	}
	return out, true
}

func cloneSliceMap(src map[string][]string) map[string][]string {
	dst := make(map[string][]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
