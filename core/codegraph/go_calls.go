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
	if len(concreteTypes) == 0 || len(ifaceCalls) == 0 {
		return nil
	}
	methodMaps := make([]map[string]goMethodSummary, len(concreteTypes))
	byMethod := make(map[string][]int)
	for i, ct := range concreteTypes {
		mm := make(map[string]goMethodSummary, len(ct.Methods))
		for _, m := range ct.Methods {
			mm[m.Key] = m
			byMethod[m.Key] = append(byMethod[m.Key], i)
		}
		methodMaps[i] = mm
	}
	var edges []Edge
	for _, call := range ifaceCalls {
		if len(call.Required) == 0 {
			continue
		}
		for _, idx := range byMethod[call.MethodKey] {
			if satisfiesInterface(methodMaps[idx], call.Required) {
				edges = append(edges, Edge{From: call.From, To: methodMaps[idx][call.MethodKey].DeclID, Kind: EdgeResolved, Site: call.Site})
			}
		}
	}
	return edges
}

func satisfiesInterface(methods map[string]goMethodSummary, required map[string]string) bool {
	for reqKey, reqSig := range required {
		if got, ok := methods[reqKey]; !ok || got.NormSig != reqSig {
			return false
		}
	}
	return true
}

func (a *goAnalyzer) extractDeclCalls(pkg *goPkgGroup, pf parsedGoFile, item goDeclItem, info *types.Info, tpkg *types.Package, entry *goPkgCache) {
	if item.node == nil || info == nil {
		return
	}
	owner := item.decl.ID
	ast.Inspect(item.node, func(n ast.Node) bool {
		switch cur := n.(type) {
		case *ast.Ident:
			a.recordIdentUse(owner, cur, info, entry)
		case *ast.SelectorExpr:
			a.recordSelectorUse(owner, cur, info, entry)
		case *ast.CallExpr:
			a.recordCallExpr(pkg, pf, item, cur, info, tpkg, entry)
		}
		return true
	})
}

func (a *goAnalyzer) recordIdentUse(owner DeclID, id *ast.Ident, info *types.Info, entry *goPkgCache) {
	obj := info.Uses[id]
	if obj == nil || obj.Pkg() == nil || !a.isLocalPkg(obj.Pkg().Path()) {
		return
	}
	if target := a.declIDForObject(obj); target != "" && target != owner {
		entry.Output.Edges = append(entry.Output.Edges, Edge{From: owner, To: target, Kind: EdgeResolved, Site: a.formatSite(id.Pos())})
	}
}

func (a *goAnalyzer) recordSelectorUse(owner DeclID, selExpr *ast.SelectorExpr, info *types.Info, entry *goPkgCache) {
	sel := info.Selections[selExpr]
	if sel == nil {
		return
	}
	site := a.formatSite(selExpr.Pos())
	if sel.Kind() == types.MethodVal || sel.Kind() == types.MethodExpr {
		a.recordMethodSelection(owner, sel, site, entry)
	} else if sel.Kind() == types.FieldVal {
		a.recordFieldSelection(owner, sel, site, entry)
	}
}

func (a *goAnalyzer) recordMethodSelection(owner DeclID, sel *types.Selection, site string, entry *goPkgCache) {
	fnObj, ok := sel.Obj().(*types.Func)
	if !ok {
		return
	}
	if iface := extractInterfaceType(sel.Recv()); iface != nil && iface.NumMethods() > 0 {
		entry.IfaceCalls = append(entry.IfaceCalls, goIfaceCallSummary{
			From: owner, Site: site, MethodKey: goMethodKey(fnObj), Required: interfaceRequiredSigs(iface),
		})
		return
	}
	if fnObj.Pkg() == nil || !a.isLocalPkg(fnObj.Pkg().Path()) {
		return
	}
	if target := a.declIDForObject(fnObj); target != "" && target != owner {
		entry.Output.Edges = append(entry.Output.Edges, Edge{From: owner, To: target, Kind: EdgeResolved, Site: site})
	}
}

func (a *goAnalyzer) recordFieldSelection(owner DeclID, sel *types.Selection, site string, entry *goPkgCache) {
	named := unwrapNamedType(sel.Recv())
	if named == nil || named.Obj() == nil || named.Obj().Pkg() == nil || !a.isLocalPkg(named.Obj().Pkg().Path()) {
		return
	}
	if target := a.declIDForObject(named.Obj()); target != "" && target != owner {
		entry.Output.Edges = append(entry.Output.Edges, Edge{From: owner, To: target, Kind: EdgeResolved, Site: site})
	}
}

func (a *goAnalyzer) recordCallExpr(pkg *goPkgGroup, pf parsedGoFile, item goDeclItem, call *ast.CallExpr, info *types.Info, tpkg *types.Package, entry *goPkgCache) {
	if tv, ok := info.Types[call.Fun]; ok && tv.IsType() {
		return
	}
	switch fun := ast.Unparen(call.Fun).(type) {
	case *ast.SelectorExpr:
		if !a.handleReflectMethodByName(pkg, pf, item, call, fun, info, tpkg, entry) {
			a.checkUnresolvedSelectorCall(item.decl.ID, fun, info, entry)
		}
	case *ast.Ident:
		if fun.Name != "_" && info.Uses[fun] == nil {
			entry.Output.Unresolved = append(entry.Output.Unresolved, UnresolvedSite{
				Site: a.formatSite(fun.Pos()), From: item.decl.ID, Language: "go", Name: fun.Name,
			})
		}
	}
}

func (a *goAnalyzer) checkUnresolvedSelectorCall(owner DeclID, sel *ast.SelectorExpr, info *types.Info, entry *goPkgCache) {
	if info.Selections[sel] != nil || info.Uses[sel.Sel] != nil || isExternalPkgExpr(sel.X, info, a) {
		return
	}
	entry.Output.Unresolved = append(entry.Output.Unresolved, UnresolvedSite{
		Site: a.formatSite(sel.Pos()), From: owner, Language: "go", Name: sel.Sel.Name,
	})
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
	default:
		return false
	}
}

func (a *goAnalyzer) handleReflectMethodByName(pkg *goPkgGroup, pf parsedGoFile, item goDeclItem, call *ast.CallExpr, sel *ast.SelectorExpr, info *types.Info, tpkg *types.Package, entry *goPkgCache) bool {
	if sel.Sel.Name != "MethodByName" || len(call.Args) != 1 {
		return false
	}
	s := info.Selections[sel]
	if s == nil || s.Obj() == nil || s.Obj().Pkg() == nil || s.Obj().Pkg().Path() != "reflect" {
		return false
	}
	site, targetType := a.formatSite(call.Pos()), inferReflectTargetType(sel.X, item.node, info)
	if tv, ok := info.Types[call.Args[0]]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
		constName := constant.StringVal(tv.Value)
		if target := a.lookupNamedMethodDecl(targetType, constName); target != "" {
			entry.Output.Edges = append(entry.Output.Edges, Edge{From: item.decl.ID, To: target, Kind: EdgeResolved, Site: site})
		} else if len(item.decl.DynamicTargets) == 0 {
			entry.Output.Unresolved = append(entry.Output.Unresolved, UnresolvedSite{Site: site, From: item.decl.ID, Language: "go", Name: constName})
		}
		return true
	}
	entry.Output.DynamicSites = append(entry.Output.DynamicSites, dynamicSite{
		From: item.decl.ID, Site: site, Declared: item.decl.DynamicTargets,
		Fallbacks: a.reflectMinimalFallbacks(targetType, pkg, pf, tpkg),
	})
	return true
}

func inferReflectTargetType(expr ast.Expr, scope ast.Node, info *types.Info) types.Type {
	switch e := ast.Unparen(expr).(type) {
	case *ast.CallExpr:
		return inferReflectCallType(e, scope, info)
	case *ast.Ident:
		if varObj := info.Uses[e]; varObj != nil && scope != nil {
			return findReflectVarInitType(varObj, scope, info)
		}
	}
	return nil
}

func inferReflectCallType(call *ast.CallExpr, scope ast.Node, info *types.Info) types.Type {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	if sel.Sel.Name == "Elem" && len(call.Args) == 0 {
		if t := inferReflectTargetType(sel.X, scope, info); t != nil {
			if ptr, ok := types.Unalias(t).(*types.Pointer); ok {
				return ptr.Elem()
			}
			return t
		}
		return nil
	}
	if (sel.Sel.Name == "ValueOf" || sel.Sel.Name == "TypeOf") && len(call.Args) == 1 && isReflectPkgExpr(sel.X, info) {
		return info.TypeOf(call.Args[0])
	}
	return nil
}

func findReflectVarInitType(target types.Object, scope ast.Node, info *types.Info) types.Type {
	var found types.Type
	ast.Inspect(scope, func(n ast.Node) bool {
		if found != nil || n == nil {
			return false
		}
		switch s := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range s.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && (info.Defs[id] == target || info.Uses[id] == target) && i < len(s.Rhs) {
					found = inferReflectTargetType(s.Rhs[i], nil, info)
					return false
				}
			}
		case *ast.ValueSpec:
			for i, name := range s.Names {
				if info.Defs[name] == target && i < len(s.Values) {
					found = inferReflectTargetType(s.Values[i], nil, info)
					return false
				}
			}
		}
		return true
	})
	return found
}

func isReflectPkgExpr(expr ast.Expr, info *types.Info) bool {
	if id, ok := ast.Unparen(expr).(*ast.Ident); ok {
		pkgName, ok := info.Uses[id].(*types.PkgName)
		return ok && pkgName.Imported() != nil && pkgName.Imported().Path() == "reflect"
	}
	return false
}

func (a *goAnalyzer) lookupNamedMethodDecl(t types.Type, name string) DeclID {
	named := unwrapNamedType(t)
	if named == nil {
		return ""
	}
	mset := types.NewMethodSet(types.NewPointer(named))
	for i := 0; i < mset.Len(); i++ {
		if fn, ok := mset.At(i).Obj().(*types.Func); ok && fn.Name() == name && fn.Pkg() != nil && a.isLocalPkg(fn.Pkg().Path()) {
			return a.declIDForObject(fn)
		}
	}
	return ""
}

func (a *goAnalyzer) reflectMinimalFallbacks(targetType types.Type, pkg *goPkgGroup, pf parsedGoFile, tpkg *types.Package) []DeclID {
	if named := unwrapNamedType(targetType); named != nil && !types.IsInterface(named) {
		if methods := a.collectNamedMethods(named, false); len(methods) > 0 {
			slices.Sort(methods)
			return methods
		}
	}
	return a.collectPackageAndImportExportedCallables(pkg, pf, tpkg)
}

func (a *goAnalyzer) collectNamedMethods(named *types.Named, exportedOnly bool) []DeclID {
	var out []DeclID
	mset := types.NewMethodSet(types.NewPointer(named))
	for i := 0; i < mset.Len(); i++ {
		fn, ok := mset.At(i).Obj().(*types.Func)
		if !ok || fn.Pkg() == nil || !a.isLocalPkg(fn.Pkg().Path()) {
			continue
		}
		if exportedOnly && !ast.IsExported(fn.Name()) {
			continue
		}
		if id := a.declIDForObject(fn); id != "" {
			out = appendUniqueIDs(out, []DeclID{id})
		}
	}
	return out
}

func (a *goAnalyzer) collectPackageAndImportExportedCallables(pkg *goPkgGroup, pf parsedGoFile, tpkg *types.Package) []DeclID {
	var out []DeclID
	out = a.appendExportedPkgCallables(out, tpkg)
	for _, imp := range fileImportPaths(pf.astFile) {
		if dep := a.pkgsByImport[imp]; dep != nil && dep.importPath != pkg.importPath {
			out = a.appendExportedPkgCallables(out, a.lazyLoadLocalPackage(dep))
		}
	}
	slices.Sort(out)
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
			if id := a.declIDForObject(o); id != "" {
				out = appendUniqueIDs(out, []DeclID{id})
			}
		case *types.TypeName:
			if named := unwrapNamedType(o.Type()); named != nil && !types.IsInterface(named) {
				out = appendUniqueIDs(out, a.collectNamedMethods(named, true))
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

func isGoTestSig(name string, sig *types.Signature) bool {
	if sig == nil || name == "TestMain" || (sig.Results() != nil && sig.Results().Len() > 0) {
		return false
	}
	params := sig.Params()
	if isGoTestPrefix(name, "Example") {
		return params == nil || params.Len() == 0
	}
	if params == nil || params.Len() != 1 {
		return false
	}
	named := unwrapNamedType(params.At(0).Type())
	if named == nil || named.Obj() == nil {
		return false
	}
	return (isGoTestPrefix(name, "Test") && named.Obj().Name() == "T") || (isGoTestPrefix(name, "Fuzz") && named.Obj().Name() == "F")
}

func (a *goAnalyzer) formatSite(pos token.Pos) string {
	if !pos.IsValid() {
		return ""
	}
	if p := a.fset.Position(pos); p.Filename != "" {
		return fmt.Sprintf("%s:%d", cleanSlashPath(p.Filename), p.Line)
	}
	return ""
}

func extractGoTypeSummaries(a *goAnalyzer, tpkg *types.Package) []goTypeSummary {
	if tpkg == nil || tpkg.Scope() == nil {
		return nil
	}
	var summaries []goTypeSummary
	for _, name := range tpkg.Scope().Names() {
		tn, ok := tpkg.Scope().Lookup(name).(*types.TypeName)
		if !ok || tn.IsAlias() {
			continue
		}
		named, ok := tn.Type().(*types.Named)
		if !ok || types.IsInterface(named) {
			continue
		}
		if methods := buildMethodSummaries(a, named); len(methods) > 0 {
			summaries = append(summaries, goTypeSummary{PkgPath: tpkg.Path(), Name: name, Methods: methods})
		}
	}
	return summaries
}

func buildMethodSummaries(a *goAnalyzer, named *types.Named) []goMethodSummary {
	mset := types.NewMethodSet(types.NewPointer(named))
	methods := make([]goMethodSummary, 0, mset.Len())
	for i := 0; i < mset.Len(); i++ {
		fn, ok := mset.At(i).Obj().(*types.Func)
		if !ok {
			continue
		}
		sig, ok := fn.Type().(*types.Signature)
		if !ok {
			continue
		}
		if id := a.declIDForObject(fn); id != "" {
			methods = append(methods, goMethodSummary{DeclID: id, Key: goMethodKey(fn), NormSig: normalizeGoSignature(sig)})
		}
	}
	slices.SortFunc(methods, func(x, y goMethodSummary) int { return cmp.Compare(x.Key, y.Key) })
	return methods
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
	t = types.Unalias(t)
	if ptr, ok := t.(*types.Pointer); ok {
		t = types.Unalias(ptr.Elem())
	}
	named, _ := t.(*types.Named)
	return named
}

func goMethodKey(fn *types.Func) string {
	if ast.IsExported(fn.Name()) || fn.Pkg() == nil {
		return fn.Name()
	}
	return fn.Pkg().Path() + "." + fn.Name()
}

func interfaceRequiredSigs(iface *types.Interface) map[string]string {
	req := make(map[string]string, iface.NumMethods())
	for i := 0; i < iface.NumMethods(); i++ {
		m := iface.Method(i)
		if sig, ok := m.Type().(*types.Signature); ok {
			req[goMethodKey(m)] = normalizeGoSignature(sig)
		}
	}
	return req
}

func normalizeGoSignature(sig *types.Signature) string { return normalizeGoTypeDepth(sig, 0) }
func normalizeGoType(t types.Type) string              { return normalizeGoTypeDepth(t, 0) }

func normalizeGoTypeDepth(t types.Type, depth int) string {
	if t == nil || depth > 24 {
		return ""
	}
	u := types.Unalias(t)
	if s, ok := formatLeafGoType(u, depth); ok {
		return s
	}
	return formatCompoundGoType(u, depth)
}

func formatLeafGoType(t types.Type, depth int) (string, bool) {
	switch u := t.(type) {
	case *types.Basic:
		if u.Kind() == types.Byte {
			return "uint8", true
		}
		if u.Kind() == types.Rune {
			return "int32", true
		}
		return u.Name(), true
	case *types.Named:
		return formatNamedType(u, depth), true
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
		return formatChanType(u, depth)
	case *types.Signature:
		return formatSignatureType(u, depth)
	case *types.Interface:
		return formatInterfaceType(u, depth)
	case *types.Struct:
		return formatStructType(u, depth)
	case *types.Union:
		return formatUnionType(u, depth)
	default:
		return types.TypeString(t, nil)
	}
}

func formatSignatureType(sig *types.Signature, depth int) string {
	var b strings.Builder
	b.WriteString("func(")
	writeTupleTypes(&b, sig.Params(), sig.Variadic(), depth+1)
	b.WriteString(")(")
	writeTupleTypes(&b, sig.Results(), false, depth+1)
	b.WriteByte(')')
	return b.String()
}

func writeTupleTypes(b *strings.Builder, tuple *types.Tuple, variadic bool, depth int) {
	if tuple == nil {
		return
	}
	for i, n := 0, tuple.Len(); i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		t := tuple.At(i).Type()
		if variadic && i == n-1 {
			if sl, ok := types.Unalias(t).(*types.Slice); ok {
				b.WriteString("..." + normalizeGoTypeDepth(sl.Elem(), depth+1))
				continue
			}
		}
		b.WriteString(normalizeGoTypeDepth(t, depth+1))
	}
}

func formatNamedType(n *types.Named, depth int) string {
	obj := n.Obj()
	name := obj.Name()
	if obj.Pkg() != nil && obj.Pkg().Path() != "" {
		name = obj.Pkg().Path() + "." + name
	}
	targs := n.TypeArgs()
	if targs == nil || targs.Len() == 0 {
		return name
	}
	parts := make([]string, targs.Len())
	for i := 0; i < targs.Len(); i++ {
		parts[i] = normalizeGoTypeDepth(targs.At(i), depth+1)
	}
	return name + "[" + strings.Join(parts, ",") + "]"
}

func formatChanType(c *types.Chan, depth int) string {
	elem := normalizeGoTypeDepth(c.Elem(), depth+1)
	if c.Dir() == types.SendOnly {
		return "chan<- " + elem
	}
	if c.Dir() == types.RecvOnly {
		return "<-chan " + elem
	}
	return "chan " + elem
}

func formatInterfaceType(iface *types.Interface, depth int) string {
	n := iface.NumMethods()
	if n == 0 {
		return "interface{}"
	}
	parts := make([]string, 0, n)
	for i := 0; i < n; i++ {
		m := iface.Method(i)
		sig, _ := m.Type().(*types.Signature)
		parts = append(parts, goMethodKey(m)+":"+normalizeGoTypeDepth(sig, depth+1))
	}
	slices.Sort(parts)
	return "interface{" + strings.Join(parts, ";") + "}"
}

func formatStructType(st *types.Struct, depth int) string {
	parts := make([]string, st.NumFields())
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		entry := f.Name() + " " + normalizeGoTypeDepth(f.Type(), depth+1)
		if tag := st.Tag(i); tag != "" {
			entry += " " + tag
		}
		parts[i] = entry
	}
	return "struct{" + strings.Join(parts, ";") + "}"
}

func formatUnionType(u *types.Union, depth int) string {
	parts := make([]string, u.Len())
	for i := 0; i < u.Len(); i++ {
		term := u.Term(i)
		s := normalizeGoTypeDepth(term.Type(), depth+1)
		if term.Tilde() {
			s = "~" + s
		}
		parts[i] = s
	}
	return strings.Join(parts, "|")
}
