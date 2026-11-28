package main

import (
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"
)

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
	return analyzeMatcherBody(body, param, nil, pkgFuncs, 0)
}

func analyzeMatcherBody(body *ast.BlockStmt, pathParam string, bindings map[string]string, pkgFuncs map[string]*ast.FuncDecl, depth int) ([]routePattern, bool) {
	if depth > 4 || body == nil {
		return nil, false
	}
	var pats []routePattern
	seen := make(map[routePattern]bool)
	addPat := func(p routePattern) {
		if p.path != "" && !seen[p] {
			seen[p] = true
			pats = append(pats, p)
		}
	}
	for _, p := range analyzeSegmentSplit(body, pathParam) {
		addPat(p)
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CallExpr:
			analyzeMatcherCall(node, pathParam, bindings, pkgFuncs, depth, addPat)
		case *ast.BinaryExpr:
			if node.Op == token.EQL {
				if p, ok := matchPathEquality(node, pathParam, bindings); ok {
					addPat(p)
				}
			}
		}
		return true
	})
	return pats, len(pats) > 0
}

func analyzeMatcherCall(call *ast.CallExpr, pathParam string, bindings map[string]string, pkgFuncs map[string]*ast.FuncDecl, depth int, addPat func(routePattern)) {
	if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		analyzeMatcherSelectorCall(sel, call.Args, pathParam, bindings, addPat)
		return
	}
	analyzeMatcherHelperCall(call, pathParam, bindings, pkgFuncs, depth, addPat)
}

func analyzeMatcherSelectorCall(sel *ast.SelectorExpr, args []ast.Expr, pathParam string, bindings map[string]string, addPat func(routePattern)) {
	pkgID, ok := ast.Unparen(sel.X).(*ast.Ident)
	if !ok {
		return
	}
	if pkgID.Name == "console" && sel.Sel.Name == "AssetKnown" {
		addPat(routePattern{path: "/assets/", prefix: true, global: true})
		return
	}
	if pkgID.Name != "strings" || (sel.Sel.Name != "HasPrefix" && sel.Sel.Name != "CutPrefix") || len(args) != 2 {
		return
	}
	if isIdent(args[0], pathParam) {
		if val, ok := resolveStringExpr(args[1], bindings); ok && strings.HasPrefix(val, "/") {
			addPat(routePattern{path: val, prefix: true})
		}
	}
}

func analyzeMatcherHelperCall(call *ast.CallExpr, pathParam string, bindings map[string]string, pkgFuncs map[string]*ast.FuncDecl, depth int, addPat func(routePattern)) {
	fnID, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return
	}
	helper := pkgFuncs[fnID.Name]
	if helper == nil || helper.Body == nil || helper.Type == nil {
		return
	}
	params := flattenParamNames(helper.Type.Params)
	if len(params) != len(call.Args) {
		return
	}
	nextPathParam, nextBindings := bindHelperArgs(params, call.Args, pathParam, bindings)
	if nextPathParam == "" {
		return
	}
	if sub, ok := analyzeMatcherBody(helper.Body, nextPathParam, nextBindings, pkgFuncs, depth+1); ok {
		for _, p := range sub {
			addPat(p)
		}
	}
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

func analyzeSegmentSplit(body *ast.BlockStmt, pathParam string) []routePattern {
	partsVar := findSplitPartsVar(body, pathParam)
	if partsVar == "" {
		return nil
	}
	segVals, lenVals := collectSegmentConstraints(body, partsVar)
	if len(segVals[0]) == 0 {
		return nil
	}
	maxIdx := 0
	for len(segVals[maxIdx+1]) > 0 {
		maxIdx++
	}
	combos := buildSegmentCombos(segVals, maxIdx)
	return emitSegmentPatterns(combos, maxIdx, lenVals)
}

func collectSegmentConstraints(body *ast.BlockStmt, partsVar string) (map[int][]string, map[int]bool) {
	segVals := make(map[int][]string)
	lenVals := make(map[int]bool)
	ast.Inspect(body, func(n ast.Node) bool {
		bin, ok := n.(*ast.BinaryExpr)
		if !ok || (bin.Op != token.EQL && bin.Op != token.NEQ) {
			return true
		}
		if idx, val, ok := matchPartsIndexLiteral(bin, partsVar); ok && val != "" && !slices.Contains(segVals[idx], val) {
			segVals[idx] = append(segVals[idx], val)
		}
		if l, ok := matchLenComparison(bin, partsVar); ok && l > 0 {
			lenVals[l] = true
		}
		return true
	})
	return segVals, lenVals
}

func buildSegmentCombos(segVals map[int][]string, maxIdx int) []string {
	combos := []string{""}
	for i := 0; i <= maxIdx; i++ {
		var next []string
		for _, base := range combos {
			for _, seg := range segVals[i] {
				next = append(next, base+"/"+seg)
			}
		}
		combos = next
	}
	return combos
}

func emitSegmentPatterns(combos []string, maxIdx int, lenVals map[int]bool) []routePattern {
	wantExact := lenVals[maxIdx+1]
	wantPrefix := false
	for l := range lenVals {
		if l > maxIdx+1 {
			wantPrefix = true
		}
	}
	if !wantExact && !wantPrefix {
		wantPrefix = true
	}
	var out []routePattern
	for _, c := range combos {
		if wantExact {
			out = append(out, routePattern{path: c})
		}
		if wantPrefix {
			out = append(out, routePattern{path: c + "/", prefix: true})
		}
	}
	return out
}

func findSplitPartsVar(body *ast.BlockStmt, pathParam string) string {
	found := ""
	ast.Inspect(body, func(n ast.Node) bool {
		if found != "" {
			return false
		}
		assign, ok := n.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			return true
		}
		if lhs, ok := assign.Lhs[0].(*ast.Ident); ok && isSlashSplitOfPath(assign.Rhs[0], pathParam) {
			found = lhs.Name
			return false
		}
		return true
	})
	return found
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
