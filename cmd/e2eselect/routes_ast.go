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

type routeWalkCtx struct {
	sliceVars     map[string][]string
	mutatedSlices map[string]bool
	routeVars     map[string]bool
	pkgFuncs      map[string]*ast.FuncDecl
	out           *[]extractedRoute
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
	ctx := routeWalkCtx{
		sliceVars:     map[string][]string{},
		mutatedSlices: map[string]bool{},
		routeVars:     map[string]bool{},
		pkgFuncs:      pkgFuncs,
		out:           &routes,
	}
	walkRouteStmts(fn.Body.List, ctx)
	return routes
}

func walkRouteStmts(stmts []ast.Stmt, ctx routeWalkCtx) {
	for _, stmt := range stmts {
		walkRouteStmt(stmt, ctx)
	}
}

func walkRouteStmt(stmt ast.Stmt, ctx routeWalkCtx) {
	switch s := stmt.(type) {
	case *ast.DeclStmt:
		walkRouteDecl(s, ctx)
	case *ast.AssignStmt:
		walkRouteAssign(s, ctx)
	case *ast.ReturnStmt:
		walkRouteReturn(s, ctx)
	case *ast.RangeStmt:
		walkRouteRange(s, ctx)
	case *ast.BlockStmt:
		inner := ctx.clone()
		walkRouteStmts(s.List, inner)
		mergeMutatedSlices(ctx, inner, true)
	case *ast.IfStmt:
		walkRouteIf(s, ctx)
	case *ast.ForStmt:
		walkRouteFor(s, ctx)
	default:
		*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
	}
}

func walkRouteDecl(s *ast.DeclStmt, ctx routeWalkCtx) {
	gen, ok := s.Decl.(*ast.GenDecl)
	if !ok || gen.Tok != token.VAR {
		*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
		return
	}
	for _, spec := range gen.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
			return
		}
		walkRouteValueSpec(vs, ctx)
	}
}

func walkRouteValueSpec(vs *ast.ValueSpec, ctx routeWalkCtx) {
	if isConsoleRouteSliceType(vs.Type) {
		for _, n := range vs.Names {
			ctx.routeVars[n.Name] = true
		}
		for _, val := range vs.Values {
			collectRouteSliceExpr(val, ctx)
		}
		return
	}
	if isStringSliceType(vs.Type) {
		for _, n := range vs.Names {
			ctx.sliceVars[n.Name] = nil
		}
	}
	if len(vs.Values) == 0 {
		return
	}
	if len(vs.Names) != len(vs.Values) {
		*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
		return
	}
	for i, n := range vs.Names {
		walkSingleAssign(n, vs.Values[i], token.DEFINE, ctx)
	}
}

func walkRouteAssign(s *ast.AssignStmt, ctx routeWalkCtx) {
	if len(s.Lhs) == 1 && len(s.Rhs) == 1 && (s.Tok == token.DEFINE || s.Tok == token.ASSIGN) {
		walkSingleAssign(s.Lhs[0], s.Rhs[0], s.Tok, ctx)
		return
	}
	if len(s.Lhs) > 1 && len(s.Lhs) == len(s.Rhs) && s.Tok == token.ASSIGN {
		for i := range s.Lhs {
			if !isSafeFieldAssign(s.Lhs[i], s.Rhs[i], ctx) {
				*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
				return
			}
		}
		return
	}
	*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
}

func walkSingleAssign(lhs, rhs ast.Expr, tok token.Token, ctx routeWalkCtx) {
	if id, ok := lhs.(*ast.Ident); ok {
		_, trackedSlice := ctx.sliceVars[id.Name]
		if vals, ok := resolveKnownStringSlice(rhs, ctx.sliceVars); ok {
			ctx.sliceVars[id.Name] = vals
			if tok == token.ASSIGN && trackedSlice {
				ctx.mutatedSlices[id.Name] = true
			}
			return
		}
		if trackedSlice {
			delete(ctx.sliceVars, id.Name)
			if tok == token.ASSIGN {
				ctx.mutatedSlices[id.Name] = true
			}
			*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
			return
		}
		if ctx.routeVars[id.Name] || isRouteSliceResultExpr(rhs, ctx) {
			ctx.routeVars[id.Name] = true
			collectRouteSliceExpr(rhs, ctx)
			return
		}
		if !containsRouteConstruct(rhs) && isNonRouteHelperExpr(rhs) {
			return
		}
	}
	if isSafeFieldAssign(lhs, rhs, ctx) {
		return
	}
	*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
}

func isSafeFieldAssign(lhs, rhs ast.Expr, ctx routeWalkCtx) bool {
	sel, ok := lhs.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || containsRouteConstruct(rhs) {
		return false
	}
	switch sel.Sel.Name {
	case "path", "match", "shell":
		return false
	case "api", "serve":
		for i := range *ctx.out {
			(*ctx.out)[i].hasServeOrAPI = true
		}
	}
	return true
}

func walkRouteFor(s *ast.ForStmt, ctx routeWalkCtx) {
	if s.Body == nil || len(s.Body.List) == 0 {
		*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
		return
	}
	for _, stmt := range s.Body.List {
		as, ok := stmt.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != len(as.Rhs) {
			*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
			return
		}
		for i := range as.Lhs {
			if !isSafeFieldAssign(as.Lhs[i], as.Rhs[i], ctx) {
				*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
				return
			}
		}
	}
}

func isNonRouteHelperExpr(expr ast.Expr) bool {
	switch e := ast.Unparen(expr).(type) {
	case *ast.FuncLit, *ast.BasicLit, *ast.SelectorExpr, *ast.Ident:
		return true
	case *ast.CompositeLit:
		return !isConsoleRouteType(e.Type) && !isConsoleRouteSliceType(e.Type)
	default:
		return false
	}
}

func containsRouteConstruct(expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if found {
			return false
		}
		switch node := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CompositeLit:
			if isConsoleRouteType(node.Type) || isConsoleRouteSliceType(node.Type) {
				found = true
			}
		case *ast.CallExpr:
			if isIdent(node.Fun, "consolePostRoute") || isIdent(node.Fun, "consoleJoinRoutes") {
				found = true
			}
		}
		return !found
	})
	return found
}

func isRouteSliceResultExpr(expr ast.Expr, ctx routeWalkCtx) bool {
	switch e := ast.Unparen(expr).(type) {
	case *ast.CompositeLit:
		return isConsoleRouteSliceType(e.Type)
	case *ast.CallExpr:
		if isIdent(e.Fun, "consoleJoinRoutes") {
			return true
		}
		if isIdent(e.Fun, "append") && len(e.Args) > 0 {
			if id, ok := ast.Unparen(e.Args[0]).(*ast.Ident); ok && ctx.routeVars[id.Name] {
				return true
			}
		}
	}
	return false
}

func walkRouteReturn(s *ast.ReturnStmt, ctx routeWalkCtx) {
	if len(s.Results) != 1 {
		*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
		return
	}
	collectRouteSliceExpr(s.Results[0], ctx)
}

func walkRouteRange(s *ast.RangeStmt, ctx routeWalkCtx) {
	if s.Body == nil {
		return
	}
	inner := ctx.clone()
	vals := resolveStringSliceExpr(s.X, ctx.sliceVars)
	if len(vals) == 0 {
		*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
		return
	}
	if valID, ok := s.Value.(*ast.Ident); ok && valID.Name != "_" {
		inner.sliceVars[valID.Name] = vals
	}
	walkRouteStmts(s.Body.List, inner)
	mergeMutatedSlices(ctx, inner, false)
}

func walkRouteIf(s *ast.IfStmt, ctx routeWalkCtx) {
	base := ctx.clone()
	if s.Init != nil {
		walkRouteStmt(s.Init, base)
		mergeMutatedSlices(ctx, base, true)
	}
	if s.Body != nil {
		thenCtx := base.clone()
		walkRouteStmts(s.Body.List, thenCtx)
		mergeMutatedSlices(ctx, thenCtx, false)
	}
	if s.Else != nil {
		elseCtx := base.clone()
		walkRouteStmt(s.Else, elseCtx)
		mergeMutatedSlices(ctx, elseCtx, false)
	}
}

func mergeMutatedSlices(dst, src routeWalkCtx, overwrite bool) {
	for name := range src.mutatedSlices {
		if _, inDst := dst.sliceVars[name]; !inDst {
			continue
		}
		dst.mutatedSlices[name] = true
		vals, alive := src.sliceVars[name]
		if !alive {
			delete(dst.sliceVars, name)
			continue
		}
		if overwrite {
			dst.sliceVars[name] = append([]string(nil), vals...)
			continue
		}
		dst.sliceVars[name] = unionStrings(dst.sliceVars[name], vals)
	}
}

func unionStrings(a, b []string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, s := range a {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range b {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func isStringSliceType(expr ast.Expr) bool {
	arr, ok := expr.(*ast.ArrayType)
	return ok && arr.Len == nil && isIdent(arr.Elt, "string")
}

func resolveKnownStringSlice(expr ast.Expr, sliceVars map[string][]string) ([]string, bool) {
	if vals, ok := extractStringSliceLit(expr); ok {
		return vals, true
	}
	if id, ok := ast.Unparen(expr).(*ast.Ident); ok {
		if vals, exists := sliceVars[id.Name]; exists {
			return append([]string(nil), vals...), true
		}
	}
	return nil, false
}

func collectRouteSliceExpr(expr ast.Expr, ctx routeWalkCtx) {
	if expr == nil {
		*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
		return
	}
	switch e := ast.Unparen(expr).(type) {
	case *ast.Ident:
		if !ctx.routeVars[e.Name] {
			*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
		}
	case *ast.CompositeLit:
		if !isConsoleRouteSliceType(e.Type) {
			*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
			return
		}
		for _, elt := range e.Elts {
			collectSingleRouteExpr(elt, ctx)
		}
	case *ast.CallExpr:
		collectRouteSliceCall(e, ctx)
	default:
		*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
	}
}

func collectRouteSliceCall(call *ast.CallExpr, ctx routeWalkCtx) {
	if isIdent(call.Fun, "consoleJoinRoutes") {
		for _, arg := range call.Args {
			collectRouteSliceExpr(arg, ctx)
		}
		return
	}
	if isIdent(call.Fun, "append") && len(call.Args) >= 2 {
		if id, ok := ast.Unparen(call.Args[0]).(*ast.Ident); ok && ctx.routeVars[id.Name] {
			if call.Ellipsis.IsValid() {
				if len(call.Args) == 2 {
					collectRouteSliceExpr(call.Args[1], ctx)
					return
				}
				*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
				return
			}
			for _, arg := range call.Args[1:] {
				collectSingleRouteExpr(arg, ctx)
			}
			return
		}
	}
	*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
}

func collectSingleRouteExpr(expr ast.Expr, ctx routeWalkCtx) {
	switch e := ast.Unparen(expr).(type) {
	case *ast.CompositeLit:
		if e.Type == nil || isConsoleRouteType(e.Type) {
			appendRouteFromLiteral(e, ctx.sliceVars, ctx.pkgFuncs, ctx.out)
			return
		}
	case *ast.CallExpr:
		if isIdent(e.Fun, "consolePostRoute") {
			appendPostRoutes(e, ctx.sliceVars, ctx.out)
			return
		}
	}
	*ctx.out = append(*ctx.out, extractedRoute{unknown: true})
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

func (c routeWalkCtx) clone() routeWalkCtx {
	slicesCopy := make(map[string][]string, len(c.sliceVars))
	for k, v := range c.sliceVars {
		slicesCopy[k] = append([]string(nil), v...)
	}
	routesCopy := make(map[string]bool, len(c.routeVars))
	for k, v := range c.routeVars {
		routesCopy[k] = v
	}
	return routeWalkCtx{
		sliceVars:     slicesCopy,
		mutatedSlices: map[string]bool{},
		routeVars:     routesCopy,
		pkgFuncs:      c.pkgFuncs,
		out:           c.out,
	}
}
