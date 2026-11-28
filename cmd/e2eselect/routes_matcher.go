package main

import (
	"go/ast"
	"go/token"
	"maps"
	"strconv"
	"strings"
)

type matcherEnv struct {
	pathParam string
	partsVar  string
	bindings  map[string]string
	boolVars  map[string]pathCover
	pkgFuncs  map[string]*ast.FuncDecl
	depth     int
	nonZero   bool // true when analyzing integer helper checked with != 0
}

func (e *matcherEnv) clone() *matcherEnv {
	return &matcherEnv{
		pathParam: e.pathParam,
		partsVar:  e.partsVar,
		bindings:  maps.Clone(e.bindings),
		boolVars:  maps.Clone(e.boolVars),
		pkgFuncs:  e.pkgFuncs,
		depth:     e.depth,
		nonZero:   e.nonZero,
	}
}

func extractMatchPatterns(expr ast.Expr, pkgFuncs map[string]*ast.FuncDecl) ([]routePattern, bool) {
	var body *ast.BlockStmt
	var params *ast.FieldList
	switch e := ast.Unparen(expr).(type) {
	case *ast.Ident:
		fn := pkgFuncs[e.Name]
		if fn == nil {
			return nil, false
		}
		body, params = fn.Body, fn.Type.Params
	case *ast.FuncLit:
		body, params = e.Body, e.Type.Params
	default:
		return nil, false
	}
	param := firstParamName(params)
	if body == nil || param == "" {
		return nil, false
	}
	env := &matcherEnv{
		pathParam: param,
		boolVars:  make(map[string]pathCover),
		pkgFuncs:  pkgFuncs,
	}
	cover, ok := evalMatcherBody(body, env)
	if !ok || !cover.isAllCovered() {
		return nil, false
	}
	pats := coverToPatterns(cover)
	return pats, len(pats) > 0
}

func evalMatcherBody(body *ast.BlockStmt, env *matcherEnv) (pathCover, bool) {
	if env.depth > 4 || body == nil {
		return nil, false
	}
	var accepted pathCover
	ok := evalMatcherStmts(body.List, env, unconstrainedCover(), &accepted)
	if !ok {
		return nil, false
	}
	return accepted, accepted.isAllCovered()
}

func evalMatcherStmts(stmts []ast.Stmt, env *matcherEnv, guard pathCover, accepted *pathCover) bool {
	curGuard := guard
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.AssignStmt:
			recordMatcherAssign(s, env)
		case *ast.ReturnStmt:
			if !evalMatcherReturn(s, env, curGuard, accepted) {
				return false
			}
		case *ast.IfStmt:
			nextGuard, ok := evalMatcherIf(s, env, curGuard, accepted)
			if !ok {
				return false
			}
			curGuard = nextGuard
		case *ast.RangeStmt:
			if s.Body != nil {
				invalidateAssignedVars(s, env)
				if !evalMatcherStmts(s.Body.List, env.clone(), curGuard, accepted) {
					return false
				}
			}
		case *ast.BlockStmt:
			if !evalMatcherStmts(s.List, env.clone(), curGuard, accepted) {
				return false
			}
			invalidateAssignedVars(s, env)
		default:
			return false
		}
	}
	return true
}

func recordMatcherAssign(s *ast.AssignStmt, env *matcherEnv) {
	oldEnv := env.clone()
	for _, lhs := range s.Lhs {
		if name := assignedIdentName(lhs); name != "" {
			invalidateMatcherVar(env, name)
		}
	}
	if len(s.Rhs) != 1 || (s.Tok != token.DEFINE && s.Tok != token.ASSIGN) {
		return
	}
	if len(s.Lhs) == 1 {
		id, ok := s.Lhs[0].(*ast.Ident)
		if !ok || id.Name == "_" {
			return
		}
		recordSingleMatcherAssign(id.Name, s.Rhs[0], oldEnv, env)
		return
	}
	if len(s.Lhs) == 2 {
		okID, isOK := s.Lhs[1].(*ast.Ident)
		if !isOK || okID.Name == "_" {
			return
		}
		if cov, ok := evalBoolCall(s.Rhs[0], oldEnv); ok {
			env.boolVars[okID.Name] = cov
		}
	}
}

func recordSingleMatcherAssign(name string, rhs ast.Expr, oldEnv, env *matcherEnv) {
	if isSlashSplitOfPath(rhs, oldEnv.pathParam) {
		env.partsVar = name
		return
	}
	if val, ok := resolveStringExpr(rhs, oldEnv.bindings); ok {
		if env.bindings == nil {
			env.bindings = make(map[string]string)
		}
		env.bindings[name] = val
		return
	}
	if cov := evalCond(rhs, oldEnv); cov.isAllCovered() {
		env.boolVars[name] = cov
	}
}

func invalidateMatcherVar(env *matcherEnv, name string) {
	if name == "" || name == "_" {
		return
	}
	if env.pathParam == name {
		env.pathParam = ""
	}
	if env.partsVar == name {
		env.partsVar = ""
	}
	delete(env.bindings, name)
	delete(env.boolVars, name)
}

func assignedIdentName(expr ast.Expr) string {
	cur := ast.Unparen(expr)
	for {
		switch e := cur.(type) {
		case *ast.Ident:
			return e.Name
		case *ast.IndexExpr:
			cur = ast.Unparen(e.X)
		case *ast.SelectorExpr:
			cur = ast.Unparen(e.X)
		default:
			return ""
		}
	}
}

func invalidateAssignedVars(node ast.Node, env *matcherEnv) {
	if node == nil {
		return
	}
	ast.Inspect(node, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.AssignStmt:
			if x.Tok != token.DEFINE {
				for _, lhs := range x.Lhs {
					invalidateMatcherVar(env, assignedIdentName(lhs))
				}
			}
		case *ast.RangeStmt:
			if x.Tok == token.ASSIGN {
				if x.Key != nil {
					invalidateMatcherVar(env, assignedIdentName(x.Key))
				}
				if x.Value != nil {
					invalidateMatcherVar(env, assignedIdentName(x.Value))
				}
			}
		case *ast.IncDecStmt:
			invalidateMatcherVar(env, assignedIdentName(x.X))
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				invalidateMatcherVar(env, assignedIdentName(x.X))
			}
		}
		return true
	})
}

func evalMatcherReturn(s *ast.ReturnStmt, env *matcherEnv, guard pathCover, accepted *pathCover) bool {
	if len(s.Results) == 0 {
		return false
	}
	last := ast.Unparen(s.Results[len(s.Results)-1])
	if isFalseReturnExpr(last, env.nonZero) {
		return true
	}
	if isIdent(last, "true") || env.nonZero {
		if !guard.isAllCovered() {
			return false
		}
		*accepted = coverOr(*accepted, guard)
		return true
	}
	branch := coverAnd(guard, evalCond(last, env))
	if !branch.isAllCovered() {
		return false
	}
	*accepted = coverOr(*accepted, branch)
	return true
}

func isFalseReturnExpr(expr ast.Expr, nonZero bool) bool {
	if !nonZero {
		return isIdent(expr, "false")
	}
	n, ok := intLitValue(expr)
	return ok && n == 0
}

func evalMatcherIf(s *ast.IfStmt, env *matcherEnv, guard pathCover, accepted *pathCover) (pathCover, bool) {
	ifEnv := env.clone()
	if s.Init != nil {
		if assign, ok := s.Init.(*ast.AssignStmt); ok {
			recordMatcherAssign(assign, ifEnv)
			invalidateAssignedVars(assign, env)
		} else {
			return nil, false
		}
	}
	thenGuard := coverAnd(guard, evalCond(s.Cond, ifEnv))
	if s.Body != nil && !evalMatcherStmts(s.Body.List, ifEnv.clone(), thenGuard, accepted) {
		return nil, false
	}
	if s.Else != nil {
		elseGuard := coverAnd(guard, negateCond(s.Cond, ifEnv))
		if !evalMatcherStmts([]ast.Stmt{s.Else}, ifEnv.clone(), elseGuard, accepted) {
			return nil, false
		}
		invalidateAssignedVars(s.Body, env)
		invalidateAssignedVars(s.Else, env)
		return guard, true
	}
	invalidateAssignedVars(s.Body, env)
	if blockAlwaysReturns(s.Body) {
		return coverAnd(guard, negateCond(s.Cond, ifEnv)), true
	}
	return guard, true
}

func blockAlwaysReturns(body *ast.BlockStmt) bool {
	if body == nil || len(body.List) == 0 {
		return false
	}
	_, ok := body.List[len(body.List)-1].(*ast.ReturnStmt)
	return ok
}

func evalCond(expr ast.Expr, env *matcherEnv) pathCover {
	switch e := ast.Unparen(expr).(type) {
	case *ast.Ident:
		if cov, ok := env.boolVars[e.Name]; ok {
			return cov
		}
		return unconstrainedCover()
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			return negateCond(e.X, env)
		}
	case *ast.BinaryExpr:
		return evalBinaryCond(e, env)
	case *ast.CallExpr:
		if cov, ok := evalBoolCall(e, env); ok {
			return cov
		}
	}
	return unconstrainedCover()
}

func evalBinaryCond(e *ast.BinaryExpr, env *matcherEnv) pathCover {
	switch e.Op {
	case token.LAND:
		return coverAnd(evalCond(e.X, env), evalCond(e.Y, env))
	case token.LOR:
		return coverOr(evalCond(e.X, env), evalCond(e.Y, env))
	case token.EQL:
		if p, ok := matchPathEquality(e, env.pathParam, env.bindings); ok {
			return patternCover(p)
		}
		return evalPartsEquality(e, env)
	case token.NEQ:
		if cov, ok := evalNonZeroHelperCmp(e, env); ok {
			return cov
		}
	}
	return unconstrainedCover()
}

func evalPartsEquality(e *ast.BinaryExpr, env *matcherEnv) pathCover {
	if env.partsVar == "" {
		return unconstrainedCover()
	}
	if idx, val, ok := matchPartsIndexLiteral(e, env.partsVar); ok && val != "" {
		return pathCover{{segs: map[int]string{idx: val}}}
	}
	if l, ok := matchLenComparison(e, env.partsVar); ok && l > 0 {
		return pathCover{{lens: map[int]bool{l: true}}}
	}
	return unconstrainedCover()
}

func negateCond(expr ast.Expr, env *matcherEnv) pathCover {
	switch e := ast.Unparen(expr).(type) {
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			return evalCond(e.X, env)
		}
	case *ast.BinaryExpr:
		switch e.Op {
		case token.LOR:
			return coverAnd(negateCond(e.X, env), negateCond(e.Y, env))
		case token.LAND:
			return coverOr(negateCond(e.X, env), negateCond(e.Y, env))
		case token.NEQ:
			eq := &ast.BinaryExpr{X: e.X, Op: token.EQL, Y: e.Y}
			return evalBinaryCond(eq, env)
		}
	}
	return unconstrainedCover()
}

func evalNonZeroHelperCmp(e *ast.BinaryExpr, env *matcherEnv) (pathCover, bool) {
	var call *ast.CallExpr
	if n, ok := intLitValue(e.Y); ok && n == 0 {
		call, _ = ast.Unparen(e.X).(*ast.CallExpr)
	} else if n, ok := intLitValue(e.X); ok && n == 0 {
		call, _ = ast.Unparen(e.Y).(*ast.CallExpr)
	}
	if call == nil {
		return nil, false
	}
	return evalHelperCall(call, env, true)
}

func evalBoolCall(expr ast.Expr, env *matcherEnv) (pathCover, bool) {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		return evalSelectorBoolCall(sel, call.Args, env)
	}
	return evalHelperCall(call, env, false)
}

func evalSelectorBoolCall(sel *ast.SelectorExpr, args []ast.Expr, env *matcherEnv) (pathCover, bool) {
	pkgID, ok := ast.Unparen(sel.X).(*ast.Ident)
	if !ok {
		return nil, false
	}
	if pkgID.Name == "console" && sel.Sel.Name == "AssetKnown" {
		return patternCover(routePattern{path: "/assets/", prefix: true, global: true}), true
	}
	if pkgID.Name != "strings" || (sel.Sel.Name != "HasPrefix" && sel.Sel.Name != "CutPrefix") || len(args) != 2 {
		return nil, false
	}
	if isIdent(args[0], env.pathParam) {
		if val, ok := resolveStringExpr(args[1], env.bindings); ok && strings.HasPrefix(val, "/") {
			return patternCover(routePattern{path: val, prefix: true}), true
		}
	}
	return nil, false
}

func evalHelperCall(call *ast.CallExpr, env *matcherEnv, nonZero bool) (pathCover, bool) {
	fnID, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return nil, false
	}
	helper := env.pkgFuncs[fnID.Name]
	if helper == nil || helper.Body == nil || helper.Type == nil {
		return nil, false
	}
	params := flattenParamNames(helper.Type.Params)
	if len(params) != len(call.Args) {
		return nil, false
	}
	nextPathParam, nextBindings := bindHelperArgs(params, call.Args, env.pathParam, env.bindings)
	if nextPathParam == "" {
		return nil, false
	}
	child := &matcherEnv{
		pathParam: nextPathParam,
		bindings:  nextBindings,
		boolVars:  make(map[string]pathCover),
		pkgFuncs:  env.pkgFuncs,
		depth:     env.depth + 1,
		nonZero:   nonZero,
	}
	return evalMatcherBody(helper.Body, child)
}

func bindHelperArgs(params []string, args []ast.Expr, pathParam string, bindings map[string]string) (string, map[string]string) {
	nextPathParam := ""
	nextBindings := make(map[string]string)
	for i, arg := range args {
		if isIdent(arg, pathParam) {
			nextPathParam = params[i]
		} else if val, ok := resolveStringExpr(arg, bindings); ok {
			nextBindings[params[i]] = val
		}
	}
	return nextPathParam, nextBindings
}

func matchPathEquality(bin *ast.BinaryExpr, pathParam string, bindings map[string]string) (routePattern, bool) {
	var other ast.Expr
	if isIdent(bin.X, pathParam) {
		other = bin.Y
	} else if isIdent(bin.Y, pathParam) {
		other = bin.X
	} else {
		return routePattern{}, false
	}
	if val, ok := resolveStringExpr(other, bindings); ok && strings.HasPrefix(val, "/") {
		return routePattern{path: val}, true
	}
	if left, ok := leftmostStringConcat(other, bindings); ok && strings.HasPrefix(left, "/") {
		return routePattern{path: left, prefix: true}, true
	}
	return routePattern{}, false
}

func leftmostStringConcat(expr ast.Expr, bindings map[string]string) (string, bool) {
	bin, ok := ast.Unparen(expr).(*ast.BinaryExpr)
	if !ok || bin.Op != token.ADD {
		return "", false
	}
	cur := bin.X
	for {
		if sub, ok := ast.Unparen(cur).(*ast.BinaryExpr); ok && sub.Op == token.ADD {
			cur = sub.X
			continue
		}
		return resolveStringExpr(cur, bindings)
	}
}

func isSlashSplitOfPath(expr ast.Expr, pathParam string) bool {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok || !isPkgCall(call, "strings", "Split") || len(call.Args) != 2 {
		return false
	}
	sep, ok := unquoteStringLit(call.Args[1])
	if !ok || sep != "/" {
		return false
	}
	trim, ok := ast.Unparen(call.Args[0]).(*ast.CallExpr)
	if !ok || !isPkgCall(trim, "strings", "TrimPrefix") || len(trim.Args) != 2 {
		return false
	}
	prefix, ok := unquoteStringLit(trim.Args[1])
	return ok && prefix == "/" && isIdent(trim.Args[0], pathParam)
}

func matchPartsIndexLiteral(bin *ast.BinaryExpr, partsVar string) (int, string, bool) {
	if idx, ok := partsIndex(bin.X, partsVar); ok {
		if val, ok := unquoteStringLit(bin.Y); ok {
			return idx, val, true
		}
	}
	if idx, ok := partsIndex(bin.Y, partsVar); ok {
		if val, ok := unquoteStringLit(bin.X); ok {
			return idx, val, true
		}
	}
	return 0, "", false
}

func partsIndex(expr ast.Expr, partsVar string) (int, bool) {
	idxExpr, ok := ast.Unparen(expr).(*ast.IndexExpr)
	if !ok || !isIdent(idxExpr.X, partsVar) {
		return 0, false
	}
	n, ok := intLitValue(idxExpr.Index)
	return n, ok && n >= 0
}

func matchLenComparison(bin *ast.BinaryExpr, partsVar string) (int, bool) {
	if isLenCall(bin.X, partsVar) {
		return intLitValue(bin.Y)
	}
	if isLenCall(bin.Y, partsVar) {
		return intLitValue(bin.X)
	}
	return 0, false
}

func isLenCall(expr ast.Expr, target string) bool {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	return ok && isIdent(call.Fun, "len") && len(call.Args) == 1 && isIdent(call.Args[0], target)
}

func intLitValue(expr ast.Expr) (int, bool) {
	lit, ok := ast.Unparen(expr).(*ast.BasicLit)
	if !ok || lit.Kind != token.INT {
		return 0, false
	}
	n, err := strconv.Atoi(lit.Value)
	return n, err == nil
}

func resolveStringExpr(expr ast.Expr, bindings map[string]string) (string, bool) {
	if val, ok := unquoteStringLit(expr); ok {
		return val, true
	}
	if id, ok := ast.Unparen(expr).(*ast.Ident); ok && bindings != nil {
		val, found := bindings[id.Name]
		return val, found
	}
	return "", false
}

func firstParamName(fields *ast.FieldList) string {
	names := flattenParamNames(fields)
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

func flattenParamNames(fields *ast.FieldList) []string {
	if fields == nil {
		return nil
	}
	var names []string
	for _, field := range fields.List {
		if len(field.Names) == 0 {
			names = append(names, "")
			continue
		}
		for _, n := range field.Names {
			names = append(names, n.Name)
		}
	}
	return names
}
