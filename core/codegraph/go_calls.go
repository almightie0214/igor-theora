package codegraph

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

func matchGoInterfaces(concreteTypes []goTypeSummary, ifaceCalls []goIfaceCallSummary) []Edge {
	methodMaps, byMethod := make([]map[string]goMethodSummary, len(concreteTypes)), make(map[string][]int)
	for i, ct := range concreteTypes {
		mm := make(map[string]goMethodSummary, len(ct.Methods))
		for _, m := range ct.Methods {
			mm[m.Key], byMethod[m.Key] = m, append(byMethod[m.Key], i)
		}
		methodMaps[i] = mm
	}
	var edges []Edge
	for _, call := range ifaceCalls {
		for _, idx := range byMethod[call.MethodKey] {
			ok := len(call.Required) > 0
			for k, sig := range call.Required {
				if ok = ok && methodMaps[idx][k].NormSig == sig; !ok {
					break
				}
			}
			if ok {
				edges = append(edges, Edge{From: call.From, To: methodMaps[idx][call.MethodKey].DeclID, Kind: EdgeResolved, Site: call.Site})
			}
		}
	}
	return edges
}

func (a *goAnalyzer) extractDeclCalls(pkg *goPkgGroup, pf parsedGoFile, item goDeclItem, info *types.Info, tpkg *types.Package, entry *goPkgCache) {
	if len(item.nodes) == 0 || info == nil {
		return
	}
	owner := item.decl.ID
	for _, root := range item.nodes {
		ast.Inspect(root, func(n ast.Node) bool {
			switch cur := n.(type) {
			case *ast.Ident:
				a.addLocalObjEdge(owner, info.Uses[cur], a.formatSite(cur.Pos()), entry)
			case *ast.SelectorExpr:
				a.recordSelectorUse(owner, cur, info, entry)
			case *ast.CallExpr:
				a.recordCallExpr(pkg, pf, item, cur, info, tpkg, entry)
			}
			return true
		})
	}
}

func (a *goAnalyzer) addLocalObjEdge(owner DeclID, obj types.Object, site string, entry *goPkgCache) {
	if obj != nil && obj.Pkg() != nil && a.isLocalPkg(obj.Pkg().Path()) {
		if target := a.declIDForObject(obj); target != "" && target != owner {
			entry.Output.Edges = append(entry.Output.Edges, Edge{From: owner, To: target, Kind: EdgeResolved, Site: site})
		}
	}
}

func (a *goAnalyzer) recordSelectorUse(owner DeclID, selExpr *ast.SelectorExpr, info *types.Info, entry *goPkgCache) {
	sel := info.Selections[selExpr]
	if sel == nil {
		return
	}
	site := a.formatSite(selExpr.Sel.Pos())
	if sel.Kind() == types.FieldVal {
		if named := unwrapNamedType(sel.Recv()); named != nil {
			a.addLocalObjEdge(owner, named.Obj(), site, entry)
		}
		return
	}
	if fnObj, ok := sel.Obj().(*types.Func); ok && (sel.Kind() == types.MethodVal || sel.Kind() == types.MethodExpr) {
		if iface := extractInterfaceType(sel.Recv()); iface != nil && iface.NumMethods() > 0 {
			entry.IfaceCalls = append(entry.IfaceCalls, goIfaceCallSummary{From: owner, Site: site, MethodKey: goMethodKey(fnObj), Required: interfaceRequiredSigs(iface)})
			return
		}
		a.addLocalObjEdge(owner, fnObj.Origin(), site, entry)
	}
}

func (a *goAnalyzer) recordCallExpr(pkg *goPkgGroup, pf parsedGoFile, item goDeclItem, call *ast.CallExpr, info *types.Info, tpkg *types.Package, entry *goPkgCache) {
	if tv, ok := info.Types[call.Fun]; ok && tv.IsType() {
		return
	}
	switch fun := ast.Unparen(call.Fun).(type) {
	case *ast.SelectorExpr:
		if !a.handleReflectMethodByName(pkg, pf, item, call, fun, info, tpkg, entry) && info.Selections[fun] == nil && info.Uses[fun.Sel] == nil && !isExternalPkgExpr(fun.X, info, a) {
			entry.Output.Unresolved = append(entry.Output.Unresolved, UnresolvedSite{Site: a.formatSite(fun.Sel.Pos()), From: item.decl.ID, Language: "go", Name: fun.Sel.Name})
		}
	case *ast.Ident:
		if fun.Name != "_" && info.Uses[fun] == nil {
			entry.Output.Unresolved = append(entry.Output.Unresolved, UnresolvedSite{Site: a.formatSite(fun.Pos()), From: item.decl.ID, Language: "go", Name: fun.Name})
		}
	}
}

func isExternalPkgExpr(expr ast.Expr, info *types.Info, a *goAnalyzer) bool {
	switch e := ast.Unparen(expr).(type) {
	case *ast.Ident:
		pkgName, ok := info.Uses[e].(*types.PkgName)
		return ok && pkgName.Imported() != nil && !a.isLocalPkg(pkgName.Imported().Path())
	case *ast.SelectorExpr:
		return isExternalPkgExpr(e.X, info, a)
	case *ast.CallExpr:
		return isExternalPkgExpr(e.Fun, info, a)
	}
	return false
}

func (a *goAnalyzer) handleReflectMethodByName(pkg *goPkgGroup, pf parsedGoFile, item goDeclItem, call *ast.CallExpr, sel *ast.SelectorExpr, info *types.Info, tpkg *types.Package, entry *goPkgCache) bool {
	s := info.Selections[sel]
	if sel.Sel.Name != "MethodByName" || len(call.Args) != 1 || s == nil || s.Obj() == nil || s.Obj().Pkg() == nil || s.Obj().Pkg().Path() != "reflect" {
		return false
	}
	site := a.formatSite(sel.Sel.Pos())
	targetTypes, complete := inferReflectTargetTypes(sel.X, item.nodes, info, make(map[types.Object]bool))
	if tv, ok := info.Types[call.Args[0]]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
		a.resolveConstReflectCall(item, site, constant.StringVal(tv.Value), targetTypes, complete, entry)
		return true
	}
	entry.Output.DynamicSites = append(entry.Output.DynamicSites, dynamicSite{
		From: item.decl.ID, Site: site, Declared: item.decl.DynamicTargets,
		Fallbacks: a.reflectMinimalFallbacks(targetTypes, complete, pkg, pf, tpkg), FallbacksResolved: true,
	})
	return true
}

func (a *goAnalyzer) resolveConstReflectCall(item goDeclItem, site, name string, targetTypes []types.Type, complete bool, entry *goPkgCache) {
	matched := 0
	for _, t := range targetTypes {
		if target := a.lookupNamedMethodDecl(t, name); target != "" {
			entry.Output.Edges = append(entry.Output.Edges, Edge{From: item.decl.ID, To: target, Kind: EdgeResolved, Site: site})
			matched++
		}
	}
	if (!complete || matched == 0) && len(item.decl.DynamicTargets) == 0 {
		entry.Output.Unresolved = append(entry.Output.Unresolved, UnresolvedSite{Site: site, From: item.decl.ID, Language: "go", Name: name})
	}
}

func inferReflectTargetTypes(expr ast.Expr, scopes []ast.Node, info *types.Info, seen map[types.Object]bool) ([]types.Type, bool) {
	switch e := ast.Unparen(expr).(type) {
	case *ast.CallExpr:
		return inferReflectCallTypes(e, scopes, info, seen)
	case *ast.Ident:
		varObj := info.Uses[e]
		if varObj == nil || len(scopes) == 0 || seen[varObj] {
			return nil, false
		}
		seen[varObj] = true
		defer delete(seen, varObj)
		return collectReflectVarTypes(varObj, scopes, info, seen)
	}
	return nil, false
}

func inferReflectCallTypes(call *ast.CallExpr, scopes []ast.Node, info *types.Info, seen map[types.Object]bool) ([]types.Type, bool) {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil, false
	}
	if sel.Sel.Name == "Elem" && len(call.Args) == 0 {
		ts, complete := inferReflectTargetTypes(sel.X, scopes, info, seen)
		for i, t := range ts {
			if ptr, ok := types.Unalias(t).(*types.Pointer); ok {
				ts[i], complete = ptr.Elem(), complete && isConcreteReflectType(ptr.Elem())
			} else {
				complete = false
			}
		}
		return ts, complete
	}
	id, ok := ast.Unparen(sel.X).(*ast.Ident)
	if !ok || len(call.Args) != 1 || (sel.Sel.Name != "ValueOf" && sel.Sel.Name != "TypeOf") {
		return nil, false
	}
	if pkgName, ok := info.Uses[id].(*types.PkgName); ok && pkgName.Imported() != nil && pkgName.Imported().Path() == "reflect" {
		if t := info.TypeOf(call.Args[0]); isConcreteReflectType(t) {
			return []types.Type{t}, true
		}
	}
	return nil, false
}

func isConcreteReflectType(t types.Type) bool {
	if t == nil {
		return false
	}
	u := types.Unalias(t)
	if ptr, ok := u.(*types.Pointer); ok {
		u = types.Unalias(ptr.Elem())
	}
	b, isBasic := u.(*types.Basic)
	_, isTP := u.(*types.TypeParam)
	return (!isBasic || b.Kind() != types.Invalid) && !isTP && !types.IsInterface(u)
}

func reflectMethodSet(t types.Type) *types.MethodSet {
	u := types.Unalias(t)
	if _, ok := u.(*types.Pointer); ok {
		return types.NewMethodSet(u)
	}
	return types.NewMethodSet(types.NewPointer(u))
}

type reflectVarScan struct {
	target   types.Object
	scopes   []ast.Node
	info     *types.Info
	seen     map[types.Object]bool
	out      []types.Type
	complete bool
	assigned int
}

func collectReflectVarTypes(target types.Object, scopes []ast.Node, info *types.Info, seen map[types.Object]bool) ([]types.Type, bool) {
	if !slices.ContainsFunc(scopes, func(sc ast.Node) bool {
		fn, ok := sc.(*ast.FuncDecl)
		return ok && fn.Body != nil && target.Pos() >= fn.Body.Pos() && target.Pos() <= fn.Body.End()
	}) {
		return nil, false
	}
	scan := reflectVarScan{target: target, scopes: scopes, info: info, seen: seen, complete: true}
	for _, scope := range scopes {
		ast.Inspect(scope, func(n ast.Node) bool { scan.inspectWrite(n); return true })
	}
	return scan.out, scan.complete && scan.assigned > 0
}

func (s *reflectVarScan) matchesExpr(expr ast.Expr) bool {
	id, ok := ast.Unparen(expr).(*ast.Ident)
	return ok && (s.info.Defs[id] == s.target || s.info.Uses[id] == s.target)
}

func (s *reflectVarScan) inspectWrite(n ast.Node) {
	switch node := n.(type) {
	case *ast.UnaryExpr:
		s.complete = s.complete && !(node.Op == token.AND && s.matchesExpr(node.X))
	case *ast.AssignStmt:
		for i, lhs := range node.Lhs {
			if s.matchesExpr(lhs) {
				s.recordRHS(i, len(node.Lhs), node.Rhs)
			}
		}
	case *ast.ValueSpec:
		for i, name := range node.Names {
			if s.info.Defs[name] == s.target {
				s.recordRHS(i, len(node.Names), node.Values)
			}
		}
	case *ast.RangeStmt:
		s.inspectRange(node)
	}
}

func (s *reflectVarScan) inspectRange(rs *ast.RangeStmt) {
	if rs.Key != nil && s.matchesExpr(rs.Key) {
		s.assigned, s.complete = s.assigned+1, false
	}
	if rs.Value == nil || !s.matchesExpr(rs.Value) {
		return
	}
	s.assigned++
	lit, ok := ast.Unparen(rs.X).(*ast.CompositeLit)
	if !ok || len(lit.Elts) == 0 {
		s.complete = false
		return
	}
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			elt = kv.Value
		}
		ts, ok := inferReflectTargetTypes(elt, s.scopes, s.info, s.seen)
		s.out, s.complete = append(s.out, ts...), s.complete && ok
	}
}

func (s *reflectVarScan) recordRHS(idx, lhsCount int, rhs []ast.Expr) {
	s.assigned++
	if lhsCount != len(rhs) || idx >= len(rhs) {
		s.complete = false
		return
	}
	ts, ok := inferReflectTargetTypes(rhs[idx], s.scopes, s.info, s.seen)
	s.out, s.complete = append(s.out, ts...), s.complete && ok
}

func (a *goAnalyzer) lookupNamedMethodDecl(t types.Type, name string) DeclID {
	var pkg *types.Package
	if named := unwrapNamedType(t); named != nil && named.Obj() != nil {
		pkg = named.Obj().Pkg()
	}
	if sel := reflectMethodSet(t).Lookup(pkg, name); sel != nil {
		if fn, ok := sel.Obj().(*types.Func); ok && fn.Origin().Pkg() != nil && a.isLocalPkg(fn.Origin().Pkg().Path()) {
			return a.declIDForObject(fn)
		}
	}
	return ""
}

func (a *goAnalyzer) reflectMinimalFallbacks(targetTypes []types.Type, complete bool, pkg *goPkgGroup, pf parsedGoFile, tpkg *types.Package) []DeclID {
	var methods []DeclID
	for _, t := range targetTypes {
		if isConcreteReflectType(t) {
			methods = a.appendTypeMethods(methods, t, false)
		}
	}
	if complete {
		slices.Sort(methods)
		return methods
	}
	out := appendUniqueIDs(a.appendExportedPkgCallables(nil, tpkg), methods)
	for _, imp := range fileImportPaths(pf.astFile) {
		if dep := a.pkgsByImport[imp]; dep != nil && dep.importPath != pkg.importPath {
			out = a.appendExportedPkgCallables(out, a.lazyLoadLocalPackage(dep))
		}
	}
	slices.Sort(out)
	return out
}

func (a *goAnalyzer) localMethodSummaries(t types.Type, exportedOnly bool) []goMethodSummary {
	mset := reflectMethodSet(t)
	methods := make([]goMethodSummary, 0, mset.Len())
	for i := 0; i < mset.Len(); i++ {
		if fn, ok := mset.At(i).Obj().(*types.Func); ok && fn.Origin().Pkg() != nil && a.isLocalPkg(fn.Origin().Pkg().Path()) && (!exportedOnly || ast.IsExported(fn.Name())) {
			if id := a.declIDForObject(fn); id != "" {
				methods = append(methods, goMethodSummary{DeclID: id, Key: goMethodKey(fn), NormSig: normalizeGoType(fn.Type())})
			}
		}
	}
	slices.SortFunc(methods, func(x, y goMethodSummary) int { return cmp.Compare(x.Key, y.Key) })
	return methods
}

func (a *goAnalyzer) appendTypeMethods(out []DeclID, t types.Type, exportedOnly bool) []DeclID {
	for _, m := range a.localMethodSummaries(t, exportedOnly) {
		out = appendUniqueIDs(out, []DeclID{m.DeclID})
	}
	return out
}

func (a *goAnalyzer) appendExportedPkgCallables(out []DeclID, p *types.Package) []DeclID {
	if p == nil || p.Scope() == nil {
		return out
	}
	for _, name := range p.Scope().Names() {
		if !ast.IsExported(name) {
			continue
		}
		switch o := p.Scope().Lookup(name).(type) {
		case *types.Func:
			out = appendUniqueIDs(out, []DeclID{a.declIDForObject(o)})
		case *types.TypeName:
			if named := unwrapNamedType(o.Type()); named != nil && !types.IsInterface(named) {
				out = a.appendTypeMethods(out, named, true)
			}
		}
	}
	return out
}

func (a *goAnalyzer) declIDForObject(obj types.Object) DeclID {
	if obj == nil || !obj.Pos().IsValid() {
		return ""
	}
	file := cleanSlashPath(a.fset.Position(obj.Pos()).Filename)
	if file == "" || file == "." {
		return ""
	}
	if fn, ok := obj.(*types.Func); ok {
		return funcDeclID(file, fn.Origin())
	}
	if obj.Pkg() == nil || obj.Parent() != obj.Pkg().Scope() {
		return ""
	}
	switch o := obj.(type) {
	case *types.TypeName:
		return DeclID(file + "#type:" + o.Name())
	case *types.Var:
		if !o.IsField() {
			return DeclID(file + "#var:" + o.Name())
		}
	case *types.Const:
		return DeclID(file + "#var:" + o.Name())
	}
	return ""
}

func funcDeclID(file string, fn *types.Func) DeclID {
	sig, _ := fn.Type().(*types.Signature)
	if sig != nil && sig.Recv() != nil {
		if named := unwrapNamedType(sig.Recv().Type()); named != nil && named.Obj() != nil {
			return DeclID(fmt.Sprintf("%s#method:%s.%s", file, named.Obj().Name(), fn.Name()))
		}
	}
	if strings.HasSuffix(file, "_test.go") && isGoTestSig(fn.Name(), sig) {
		return DeclID(file + "#test:" + fn.Name())
	}
	return DeclID(file + "#func:" + fn.Name())
}

func extractGoTypeSummaries(a *goAnalyzer, tpkg *types.Package, info *types.Info) []goTypeSummary {
	seen, visited := make(map[string]bool), make(map[types.Type]bool)
	var summaries []goTypeSummary
	addNamed := func(named *types.Named) {
		if key := normalizeGoType(named); isConcreteLocalNamed(a, named) && key != "" && !seen[key] {
			seen[key] = true
			if methods := a.localMethodSummaries(named, false); len(methods) > 0 {
				summaries = append(summaries, goTypeSummary{PkgPath: named.Obj().Pkg().Path(), Name: key, Methods: methods})
			}
		}
	}
	visit := func(u types.Type) bool {
		if n, ok := u.(*types.Named); ok && n.TypeArgs().Len() > 0 {
			addNamed(n)
		}
		return true
	}
	if tpkg != nil && tpkg.Scope() != nil {
		for _, name := range tpkg.Scope().Names() {
			if tn, ok := tpkg.Scope().Lookup(name).(*types.TypeName); ok && !tn.IsAlias() {
				if named, ok := tn.Type().(*types.Named); ok {
					addNamed(named)
					walkGoType(named.Underlying(), visited, visit)
				}
			}
		}
	}
	if info != nil {
		for _, inst := range info.Instances {
			walkGoType(inst.Type, visited, visit)
		}
		for _, tv := range info.Types {
			walkGoType(tv.Type, visited, visit)
		}
		for _, obj := range info.Defs {
			if obj != nil {
				walkGoType(obj.Type(), visited, visit)
			}
		}
	}
	return summaries
}

func isConcreteLocalNamed(a *goAnalyzer, named *types.Named) bool {
	if named == nil || types.IsInterface(named) || named.Obj() == nil || named.Obj().Pkg() == nil || !a.isLocalPkg(named.Obj().Pkg().Path()) || (named.TypeParams().Len() > 0 && named.TypeArgs().Len() == 0) {
		return false
	}
	unbound, visited := false, make(map[types.Type]bool)
	for i := 0; i < named.TypeArgs().Len() && !unbound; i++ {
		walkGoType(named.TypeArgs().At(i), visited, func(t types.Type) bool { _, isTP := t.(*types.TypeParam); unbound = unbound || isTP; return !unbound })
	}
	return !unbound
}

func walkGoType(t types.Type, visited map[types.Type]bool, visit func(types.Type) bool) {
	if t == nil {
		return
	}
	u := types.Unalias(t)
	if visited[u] || !visit(u) {
		visited[u] = true
		return
	}
	visited[u] = true
	switch x := u.(type) {
	case *types.Named:
		for i := 0; i < x.TypeArgs().Len(); i++ {
			walkGoType(x.TypeArgs().At(i), visited, visit)
		}
		if x.TypeArgs().Len() > 0 {
			walkGoType(x.Underlying(), visited, visit)
		}
	case *types.Map:
		walkGoType(x.Key(), visited, visit)
		walkGoType(x.Elem(), visited, visit)
	case interface{ Elem() types.Type }:
		walkGoType(x.Elem(), visited, visit)
	case *types.Signature:
		walkGoType(x.Params(), visited, visit)
		walkGoType(x.Results(), visited, visit)
	default:
		walkIndexedGoTypeChildren(u, visited, visit)
	}
}

func walkIndexedGoTypeChildren(u types.Type, visited map[types.Type]bool, visit func(types.Type) bool) {
	switch x := u.(type) {
	case *types.Tuple:
		for i := 0; i < x.Len(); i++ {
			walkGoType(x.At(i).Type(), visited, visit)
		}
	case *types.Struct:
		for i := 0; i < x.NumFields(); i++ {
			walkGoType(x.Field(i).Type(), visited, visit)
		}
	case *types.Interface:
		for i := 0; i < x.NumMethods(); i++ {
			walkGoType(x.Method(i).Type(), visited, visit)
		}
		for i := 0; i < x.NumEmbeddeds(); i++ {
			walkGoType(x.EmbeddedType(i), visited, visit)
		}
	case *types.Union:
		for i := 0; i < x.Len(); i++ {
			walkGoType(x.Term(i).Type(), visited, visit)
		}
	}
}

func extractInterfaceType(t types.Type) *types.Interface {
	if t == nil {
		return nil
	}
	if tp, ok := types.Unalias(t).(*types.TypeParam); ok {
		t = tp.Constraint()
	}
	iface, _ := types.Unalias(t).Underlying().(*types.Interface)
	return iface
}

func unwrapNamedType(t types.Type) *types.Named {
	if t == nil {
		return nil
	}
	if ptr, ok := types.Unalias(t).(*types.Pointer); ok {
		t = ptr.Elem()
	}
	named, _ := types.Unalias(t).(*types.Named)
	return named
}

func interfaceRequiredSigs(iface *types.Interface) map[string]string {
	req := make(map[string]string, iface.NumMethods())
	for i := 0; i < iface.NumMethods(); i++ {
		m := iface.Method(i)
		req[goMethodKey(m)] = normalizeGoType(m.Type())
	}
	return req
}

func normalizeGoType(t types.Type) string { return normalizeGoTypeDepth(t, 0) }

func normalizeGoTypeDepth(t types.Type, depth int) string {
	if t == nil || depth > 24 {
		return ""
	}
	if s, ok := formatLeafGoType(types.Unalias(t), depth); ok {
		return s
	}
	return formatCompoundGoType(types.Unalias(t), depth)
}

func formatLeafGoType(t types.Type, depth int) (string, bool) {
	switch u := t.(type) {
	case *types.Basic:
		if alias := map[types.BasicKind]string{types.Byte: "uint8", types.Rune: "int32"}[u.Kind()]; alias != "" {
			return alias, true
		}
		return u.Name(), true
	case *types.Named:
		name := u.Obj().Name()
		if p := u.Obj().Pkg(); p != nil && p.Path() != "" {
			name = p.Path() + "." + name
		}
		if targs := u.TypeArgs(); targs != nil && targs.Len() > 0 {
			return name + "[" + joinIndexed(targs.Len(), ",", func(i int) string { return normalizeGoTypeDepth(targs.At(i), depth+1) }) + "]", true
		}
		return name, true
	case *types.TypeParam:
		return fmt.Sprintf("T#%d", u.Index()), true
	case *types.Pointer:
		return "*" + normalizeGoTypeDepth(u.Elem(), depth+1), true
	case *types.Slice:
		return "[]" + normalizeGoTypeDepth(u.Elem(), depth+1), true
	case *types.Array:
		return fmt.Sprintf("[%d]%s", u.Len(), normalizeGoTypeDepth(u.Elem(), depth+1)), true
	}
	return "", false
}

func formatCompoundGoType(t types.Type, depth int) string {
	switch u := t.(type) {
	case *types.Map:
		return fmt.Sprintf("map[%s]%s", normalizeGoTypeDepth(u.Key(), depth+1), normalizeGoTypeDepth(u.Elem(), depth+1))
	case *types.Chan:
		return [...]string{"chan ", "chan<- ", "<-chan "}[u.Dir()] + normalizeGoTypeDepth(u.Elem(), depth+1)
	case *types.Signature:
		return "func(" + formatTupleTypes(u.Params(), u.Variadic(), depth+1) + ")(" + formatTupleTypes(u.Results(), false, depth+1) + ")"
	case *types.Interface:
		parts := make([]string, u.NumMethods())
		for i := range parts {
			parts[i] = goMethodKey(u.Method(i)) + ":" + normalizeGoTypeDepth(u.Method(i).Type(), depth+1)
		}
		slices.Sort(parts)
		return "interface{" + strings.Join(parts, ";") + "}"
	case *types.Struct:
		return "struct{" + joinIndexed(u.NumFields(), ";", func(i int) string {
			return strings.TrimSpace(u.Field(i).Name() + " " + normalizeGoTypeDepth(u.Field(i).Type(), depth+1) + " " + u.Tag(i))
		}) + "}"
	case *types.Union:
		return joinIndexed(u.Len(), "|", func(i int) string {
			prefix := ""
			if u.Term(i).Tilde() {
				prefix = "~"
			}
			return prefix + normalizeGoTypeDepth(u.Term(i).Type(), depth+1)
		})
	default:
		return types.TypeString(t, nil)
	}
}

func formatTupleTypes(tuple *types.Tuple, variadic bool, depth int) string {
	if tuple == nil {
		return ""
	}
	return joinIndexed(tuple.Len(), ",", func(i int) string {
		t := tuple.At(i).Type()
		if variadic && i == tuple.Len()-1 {
			if sl, ok := types.Unalias(t).(*types.Slice); ok {
				return "..." + normalizeGoTypeDepth(sl.Elem(), depth)
			}
		}
		return normalizeGoTypeDepth(t, depth)
	})
}
