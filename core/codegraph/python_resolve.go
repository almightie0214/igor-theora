package codegraph

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

type pyValKind uint8

const (
	pyValUnknown pyValKind = iota
	pyValExternal
	pyValBuiltin
	pyValLocalFn
	pyValModule
	pyValClass
	pyValCallable
)

type pyVal struct {
	kind  pyValKind
	mod   string
	clsID DeclID
	decl  DeclID
	exact bool
}

var pyBuiltinTypeNames = map[string]bool{
	"str": true, "bytes": true, "bytearray": true, "int": true, "float": true,
	"complex": true, "bool": true, "list": true, "dict": true, "set": true,
	"frozenset": true, "tuple": true, "object": true, "type": true,
	"slice": true, "range": true, "memoryview": true,
}

func (l *pyLinker) buildMROs() {
	ids := slices.Sorted(maps.Keys(l.classes))
	for _, clsID := range ids {
		l.ensureMRO(clsID, make(map[DeclID]bool))
	}
	for _, clsID := range ids {
		for _, anc := range l.classes[clsID].mro {
			if ac := l.classes[anc]; ac != nil {
				ac.subs = append(ac.subs, clsID)
			}
		}
	}
}

func (l *pyLinker) ensureMRO(clsID DeclID, visiting map[DeclID]bool) []DeclID {
	ci := l.classes[clsID]
	if ci == nil {
		return nil
	}
	if ci.mroBuilt {
		return ci.mro
	}
	if visiting[clsID] {
		return []DeclID{clsID}
	}
	visiting[clsID] = true
	defer delete(visiting, clsID)
	l.resolveClassBases(clsID, ci, visiting)
	if len(ci.bases) == 0 {
		ci.mro = []DeclID{clsID}
		ci.mroBuilt = true
		return ci.mro
	}
	seqs := make([][]DeclID, 0, len(ci.bases)+1)
	for _, b := range ci.bases {
		seqs = append(seqs, append([]DeclID(nil), l.ensureMRO(b, visiting)...))
	}
	seqs = append(seqs, append([]DeclID(nil), ci.bases...))
	merged := c3Merge(seqs)
	if merged == nil {
		for _, b := range ci.bases {
			merged = appendUniqueIDs(merged, l.classes[b].mro)
		}
	}
	ci.mro = append([]DeclID{clsID}, merged...)
	ci.mroBuilt = true
	return ci.mro
}

func (l *pyLinker) resolveClassBases(clsID DeclID, ci *pyClassInfo, visiting map[DeclID]bool) {
	for _, baseExpr := range l.declRecs[clsID].Bases {
		vals := l.evalTypeExprWithMRO(ci.file, l.declRecs[clsID].LocalImports, baseExpr, make(map[string]bool), visiting)
		for _, v := range vals {
			switch v.kind {
			case pyValClass:
				if v.clsID != "" && v.clsID != clsID {
					ci.bases = appendUniqueIDs(ci.bases, []DeclID{v.clsID})
					l.addEdge(clsID, v.clsID, "")
				}
			case pyValExternal, pyValBuiltin:
				ci.extBase = true
			}
		}
	}
}

func c3Merge(seqs [][]DeclID) []DeclID {
	var out []DeclID
	for {
		seqs = slices.DeleteFunc(seqs, func(s []DeclID) bool { return len(s) == 0 })
		if len(seqs) == 0 {
			return out
		}
		var cand DeclID
		for _, s := range seqs {
			if !slices.ContainsFunc(seqs, func(o []DeclID) bool { return len(o) > 1 && slices.Contains(o[1:], s[0]) }) {
				cand = s[0]
				break
			}
		}
		if cand == "" {
			return nil
		}
		out = append(out, cand)
		for i := range seqs {
			if seqs[i][0] == cand {
				seqs[i] = seqs[i][1:]
			}
		}
	}
}

func (l *pyLinker) lookupMethodMRO(clsID DeclID, method string, afterCls DeclID) (DeclID, bool) {
	ci := l.classes[clsID]
	if ci == nil {
		return "", false
	}
	start := 0
	if afterCls != "" {
		idx := slices.Index(ci.mro, afterCls)
		if idx < 0 {
			return "", false
		}
		start = idx + 1
	}
	for i := start; i < len(ci.mro); i++ {
		if id, ok := l.classes[ci.mro[i]].methods[method]; ok {
			return id, true
		}
	}
	return "", false
}

func (l *pyLinker) dispatchMethods(clsID DeclID, method string, exact bool) []DeclID {
	ci := l.classes[clsID]
	if ci == nil {
		return nil
	}
	if exact {
		if id, ok := l.lookupMethodMRO(clsID, method, ""); ok {
			return []DeclID{id}
		}
		return nil
	}
	var out []DeclID
	for _, sub := range ci.subs {
		if id, ok := l.lookupMethodMRO(sub, method, ""); ok {
			out = appendUniqueIDs(out, []DeclID{id})
		}
	}
	slices.Sort(out)
	return out
}

func (l *pyLinker) dispatchSuperMethods(declCls DeclID, method string) []DeclID {
	ci := l.classes[declCls]
	if ci == nil {
		return nil
	}
	var out []DeclID
	for _, sub := range ci.subs {
		if id, ok := l.lookupMethodMRO(sub, method, declCls); ok {
			out = appendUniqueIDs(out, []DeclID{id})
		}
	}
	slices.Sort(out)
	return out
}

func (l *pyLinker) hasExtBase(clsID DeclID) bool {
	ci := l.classes[clsID]
	return ci != nil && slices.ContainsFunc(ci.mro, func(c DeclID) bool { return l.classes[c].extBase })
}

func appendUniqueVals(dst []pyVal, vals ...pyVal) []pyVal {
	for _, v := range vals {
		if !slices.Contains(dst, v) {
			dst = append(dst, v)
		}
	}
	return dst
}

func (l *pyLinker) evalReceiverSteps(scope pyScope, steps []pyPathStep, bindings []string, receiverLocal bool, receiverType string) []pyVal {
	if len(steps) == 0 {
		return []pyVal{{}}
	}
	vals := l.evalInitialStep(scope, steps[0], bindings, receiverLocal, receiverType)
	if steps[0].Call {
		vals = l.applyCallSet(vals, make(map[string]bool), nil)
	}
	for _, st := range steps[1:] {
		vals = l.applyAttrSet(vals, st.Name, make(map[string]bool), nil)
		if st.Call {
			vals = l.applyCallSet(vals, make(map[string]bool), nil)
		}
	}
	return vals
}

func (l *pyLinker) evalInitialStep(scope pyScope, st pyPathStep, bindings []string, receiverLocal bool, receiverType string) []pyVal {
	if st.Name == "$self" {
		if scope.clsID == "" {
			return []pyVal{{}}
		}
		return []pyVal{{kind: pyValClass, clsID: scope.clsID}}
	}
	if len(bindings) > 0 {
		var out []pyVal
		for _, tok := range bindings {
			out = appendUniqueVals(out, l.evalStepBinding(scope, st, tok, len(bindings), receiverType)...)
		}
		return out
	}
	if receiverType != "" {
		return l.evalTypeExpr(scope.file, scope.localImports, receiverType, make(map[string]bool))
	}
	if receiverLocal {
		return []pyVal{{}}
	}
	return l.evalExport(l.mods[scope.file].mod, st.Name, make(map[string]bool), make(map[string]bool))
}

func (l *pyLinker) evalStepBinding(scope pyScope, st pyPathStep, tok string, total int, receiverType string) []pyVal {
	if tok == "lvar" || tok == "lfn" {
		if receiverType != "" {
			return l.evalTypeExpr(scope.file, scope.localImports, receiverType, make(map[string]bool))
		}
		if !st.Call && len(scope.varVals[st.Name]) > 0 {
			return scope.varVals[st.Name]
		}
		return []pyVal{{}}
	}
	if receiverType != "" && total == 1 && (tok == "mod:"+st.Name || tok == "mvar:"+st.Name) {
		return l.evalTypeExpr(scope.file, scope.localImports, receiverType, make(map[string]bool))
	}
	return l.evalSingleBinding(scope.file, scope.localImports, tok, make(map[string]bool), make(map[string]bool))
}

func (l *pyLinker) evalBindings(file string, localImports []pyImport, bindings []string, impVisited, evalVisited map[string]bool) []pyVal {
	var out []pyVal
	for _, tok := range bindings {
		out = appendUniqueVals(out, l.evalSingleBinding(file, localImports, tok, impVisited, evalVisited)...)
	}
	if len(out) == 0 {
		return []pyVal{{}}
	}
	return out
}

func (l *pyLinker) evalSingleBinding(file string, localImports []pyImport, tok string, impVisited, evalVisited map[string]bool) []pyVal {
	switch tok {
	case "lfn":
		return []pyVal{{kind: pyValLocalFn}}
	case "lvar":
		return []pyVal{{}}
	}
	kind, val, ok := strings.Cut(tok, ":")
	if !ok {
		return []pyVal{{}}
	}
	switch kind {
	case "mimp":
		return l.evalImportIndex(file, l.records[file].Imports, val, impVisited, evalVisited)
	case "limp":
		return l.evalImportIndex(file, localImports, val, impVisited, evalVisited)
	case "mod":
		if mi := l.mods[file]; mi != nil && mi.decls[val] != "" {
			return l.declToVals(mi.decls[val], evalVisited)
		}
		return l.evalModVarType(file, val, evalVisited)
	case "mvar":
		return l.evalModVarType(file, val, evalVisited)
	case "cls":
		if clsID := l.classByKey[file+":"+val]; clsID != "" {
			return []pyVal{{kind: pyValClass, clsID: clsID, exact: true}}
		}
		return []pyVal{{}}
	default:
		return []pyVal{{}}
	}
}

func (l *pyLinker) evalModVarType(file, name string, evalVisited map[string]bool) []pyVal {
	init := l.records[file].Init
	return l.evalValOrType(file, nil, init.VarVals[name], init.VarTypes[name], evalVisited, nil)
}

func (l *pyLinker) evalValOrType(file string, localImports []pyImport, vexpr, texpr string, visited map[string]bool, mroVisit map[DeclID]bool) []pyVal {
	if vexpr != "" {
		if vals := l.evalTypeExprWithMRO(file, localImports, vexpr, visited, mroVisit); slices.ContainsFunc(vals, func(v pyVal) bool { return v.kind != pyValUnknown }) {
			return vals
		}
	}
	if texpr != "" {
		return l.evalTypeExprWithMRO(file, localImports, texpr, visited, mroVisit)
	}
	return []pyVal{{}}
}

func (l *pyLinker) evalImportIndex(file string, imports []pyImport, idxStr string, impVisited, evalVisited map[string]bool) []pyVal {
	i, err := strconv.Atoi(idxStr)
	if err != nil || i < 0 || i >= len(imports) {
		return []pyVal{{}}
	}
	return l.evalSingleImport(file, imports[i], impVisited, evalVisited)
}

func (l *pyLinker) evalSingleImport(file string, imp pyImport, impVisited, evalVisited map[string]bool) []pyVal {
	if imp.Kind == "import" {
		return l.evalImportModule(imp)
	}
	if imp.Kind == "from" && imp.Name != "*" {
		return l.evalExport(l.resolveModPath(file, imp.Level, imp.Module), imp.Name, impVisited, evalVisited)
	}
	return []pyVal{{}}
}

func (l *pyLinker) evalTypeExpr(file string, localImports []pyImport, expr string, visited map[string]bool) []pyVal {
	return l.evalTypeExprWithMRO(file, localImports, expr, visited, nil)
}

func (l *pyLinker) evalTypeExprWithMRO(file string, localImports []pyImport, expr string, visited map[string]bool, mroVisit map[DeclID]bool) []pyVal {
	if expr == "" || expr == "?" {
		return []pyVal{{}}
	}
	if strings.Contains(expr, "|") {
		var out []pyVal
		for _, part := range strings.Split(expr, "|") {
			out = appendUniqueVals(out, l.evalSingleTypeExpr(file, localImports, part, visited, mroVisit)...)
		}
		if len(out) == 0 {
			return []pyVal{{}}
		}
		return out
	}
	return l.evalSingleTypeExpr(file, localImports, expr, visited, mroVisit)
}

func (l *pyLinker) evalSingleTypeExpr(file string, localImports []pyImport, expr string, visited map[string]bool, mroVisit map[DeclID]bool) []pyVal {
	if expr == "" || expr == "?" {
		return []pyVal{{}}
	}
	if pyBuiltinTypeNames[expr] {
		return []pyVal{{kind: pyValBuiltin}}
	}
	if modName, ok := strings.CutPrefix(expr, "__module__:"); ok {
		if l.hasLocalMod(modName) {
			return []pyVal{{kind: pyValModule, mod: modName}}
		}
		return []pyVal{{kind: pyValExternal}}
	}
	key := file + "\x00" + expr
	if visited[key] {
		return []pyVal{{}}
	}
	visited[key] = true
	vals, rest, lastWasCall := l.evalTypeHead(file, localImports, expr, visited, mroVisit)
	for _, seg := range rest {
		segCall := strings.HasSuffix(seg, "()")
		vals = l.applyAttrSet(vals, strings.TrimSuffix(seg, "()"), visited, mroVisit)
		if segCall {
			vals = l.applyCallSet(vals, visited, mroVisit)
		}
		lastWasCall = segCall
	}
	if !lastWasCall {
		for i := range vals {
			if vals[i].kind == pyValClass {
				vals[i].exact = false
			}
		}
	}
	return vals
}

func (l *pyLinker) evalTypeHead(file string, localImports []pyImport, expr string, visited map[string]bool, mroVisit map[DeclID]bool) ([]pyVal, []string, bool) {
	if rest, ok := strings.CutPrefix(expr, "$c:"); ok {
		qual, tail, hasTail := strings.Cut(rest, ":")
		headCall := !hasTail && strings.HasSuffix(qual, "()")
		clsID := l.classByKey[file+":"+strings.TrimSuffix(qual, "()")]
		if clsID == "" {
			return []pyVal{{}}, nil, false
		}
		vals := []pyVal{{kind: pyValClass, clsID: clsID, exact: headCall}}
		if !hasTail || tail == "" {
			return vals, nil, headCall
		}
		return vals, strings.Split(tail, "."), false
	}
	parts := strings.Split(expr, ".")
	headRaw := parts[0]
	headCall := strings.HasSuffix(headRaw, "()")
	head := strings.TrimSuffix(headRaw, "()")
	vals := l.evalTypeHeadToken(file, localImports, head, visited)
	if headCall {
		vals = l.applyCallSet(vals, visited, mroVisit)
	}
	return vals, parts[1:], headCall
}

func (l *pyLinker) evalTypeHeadToken(file string, localImports []pyImport, head string, visited map[string]bool) []pyVal {
	if idxStr, ok := strings.CutPrefix(head, "$mi:"); ok {
		return l.evalImportIndex(file, l.records[file].Imports, idxStr, make(map[string]bool), visited)
	}
	if idxStr, ok := strings.CutPrefix(head, "$li:"); ok {
		return l.evalImportIndex(file, localImports, idxStr, make(map[string]bool), visited)
	}
	if name, ok := strings.CutPrefix(head, "$m:"); ok {
		return l.evalSingleBinding(file, localImports, "mod:"+name, make(map[string]bool), visited)
	}
	if name, ok := strings.CutPrefix(head, "$mv:"); ok {
		return l.evalModVarType(file, name, visited)
	}
	return l.evalAnnotationName(file, localImports, head, visited)
}

func (l *pyLinker) applyCallSet(vals []pyVal, visited map[string]bool, mroVisit map[DeclID]bool) []pyVal {
	var out []pyVal
	for _, v := range vals {
		switch v.kind {
		case pyValClass:
			out = appendUniqueVals(out, pyVal{kind: pyValClass, clsID: v.clsID, exact: true})
		case pyValCallable:
			drec, ok := l.declRecs[v.decl]
			if !ok || (drec.ReturnType == "" && drec.ReturnVal == "") {
				out = appendUniqueVals(out, pyVal{})
				continue
			}
			for _, rv := range l.evalValOrType(l.decls[v.decl].File, drec.LocalImports, drec.ReturnVal, drec.ReturnType, visited, mroVisit) {
				if rv.kind == pyValClass {
					rv.exact = false
				}
				out = appendUniqueVals(out, rv)
			}
		case pyValExternal, pyValBuiltin:
			out = appendUniqueVals(out, v)
		default:
			out = appendUniqueVals(out, pyVal{})
		}
	}
	return out
}

func (l *pyLinker) applyAttrSet(vals []pyVal, attr string, visited map[string]bool, mroVisit map[DeclID]bool) []pyVal {
	var out []pyVal
	for _, v := range vals {
		switch v.kind {
		case pyValModule:
			out = appendUniqueVals(out, l.evalExport(v.mod, attr, make(map[string]bool), visited)...)
		case pyValClass:
			out = appendUniqueVals(out, l.applyClassAttr(v.clsID, attr, v.exact, visited, mroVisit)...)
		case pyValExternal, pyValBuiltin:
			out = appendUniqueVals(out, v)
		default:
			out = appendUniqueVals(out, pyVal{})
		}
	}
	return out
}

func (l *pyLinker) applyClassAttr(clsID DeclID, attr string, exact bool, visited map[string]bool, mroVisit map[DeclID]bool) []pyVal {
	ci := l.classes[clsID]
	if ci == nil {
		return []pyVal{{}}
	}
	owners := ci.subs
	if exact || len(owners) == 0 {
		owners = []DeclID{clsID}
	}
	var out []pyVal
	for _, sub := range owners {
		out = l.collectSubClassAttr(sub, attr, visited, mroVisit, out)
	}
	if len(out) > 0 {
		return out
	}
	if l.hasExtBase(clsID) {
		return []pyVal{{kind: pyValExternal}}
	}
	return []pyVal{{}}
}

func (l *pyLinker) collectSubClassAttr(sub DeclID, attr string, visited map[string]bool, mroVisit map[DeclID]bool, out []pyVal) []pyVal {
	mro := l.classes[sub].mro
	if len(mro) == 0 {
		if mroVisit != nil {
			mro = l.ensureMRO(sub, mroVisit)
		} else {
			mro = []DeclID{sub}
		}
	}
	for _, anc := range mro {
		if vexpr, texpr := l.classes[anc].attrVals[attr], l.classes[anc].attrs[attr]; vexpr != "" || texpr != "" {
			out = appendUniqueVals(out, l.evalValOrType(l.classes[anc].file, l.declRecs[anc].LocalImports, vexpr, texpr, visited, mroVisit)...)
			break
		}
		d := l.decls[anc]
		qual := strings.TrimPrefix(d.Receiver+"."+d.Name, ".")
		if nested, ok := l.classByKey[d.File+":"+qual+"."+attr]; ok {
			out = appendUniqueVals(out, pyVal{kind: pyValClass, clsID: nested, exact: true})
			break
		}
	}
	if mID, ok := l.lookupMethodMRO(sub, attr, ""); ok {
		out = appendUniqueVals(out, pyVal{kind: pyValCallable, decl: mID})
	}
	return out
}

func (l *pyLinker) evalAnnotationName(file string, localImports []pyImport, name string, evalVisited map[string]bool) []pyVal {
	if vals := l.evalImportsList(file, localImports, name, make(map[string]bool), evalVisited); len(vals) > 0 {
		return vals
	}
	if bindings := l.records[file].Exports[name]; len(bindings) > 0 {
		return l.evalBindings(file, nil, bindings, make(map[string]bool), evalVisited)
	}
	if mi := l.mods[file]; mi != nil && mi.decls[name] != "" {
		return l.declToVals(mi.decls[name], evalVisited)
	}
	if vals := l.evalImportsList(file, l.records[file].Imports, name, make(map[string]bool), evalVisited); len(vals) > 0 {
		return vals
	}
	return []pyVal{{}}
}

func (l *pyLinker) declToVals(id DeclID, evalVisited map[string]bool) []pyVal {
	d := l.decls[id]
	switch d.Kind {
	case DeclType:
		return []pyVal{{kind: pyValClass, clsID: id, exact: true}}
	case DeclFunc, DeclMethod, DeclTest:
		return []pyVal{{kind: pyValCallable, decl: id}}
	case DeclVar:
		init := l.records[d.File].Init
		if init.VarVals[d.Name] != "" || init.VarTypes[d.Name] != "" {
			vals := l.evalValOrType(d.File, nil, init.VarVals[d.Name], init.VarTypes[d.Name], evalVisited, nil)
			for i := range vals {
				if vals[i].decl == "" {
					vals[i].decl = id
				}
			}
			return vals
		}
		return []pyVal{{kind: pyValCallable, decl: id}}
	default:
		return []pyVal{{}}
	}
}

func (l *pyLinker) evalImportsList(file string, imports []pyImport, name string, impVisited, evalVisited map[string]bool) []pyVal {
	var out []pyVal
	for _, imp := range imports {
		if (imp.Kind == "import" || (imp.Kind == "from" && imp.Name != "*")) && imp.Alias == name {
			out = appendUniqueVals(out, l.evalSingleImport(file, imp, impVisited, evalVisited)...)
		}
	}
	if len(out) > 0 {
		return out
	}
	return l.evalStarImports(file, imports, name, impVisited, evalVisited)
}

func (l *pyLinker) evalImportModule(imp pyImport) []pyVal {
	bound := imp.Module
	if !strings.Contains(imp.Alias, ".") && strings.HasPrefix(imp.Module, imp.Alias+".") {
		bound = imp.Alias
	}
	if l.hasLocalMod(bound) {
		return []pyVal{{kind: pyValModule, mod: bound}}
	}
	return []pyVal{{kind: pyValExternal}}
}

func (l *pyLinker) evalStarImports(file string, imports []pyImport, name string, impVisited, evalVisited map[string]bool) []pyVal {
	var out []pyVal
	for _, imp := range imports {
		if imp.Kind != "from" || imp.Name != "*" {
			continue
		}
		srcMod := l.resolveModPath(file, imp.Level, imp.Module)
		if !l.hasLocalMod(srcMod) {
			continue
		}
		if vals := l.evalExport(srcMod, name, impVisited, evalVisited); len(vals) > 0 && vals[0].kind != pyValUnknown {
			out = appendUniqueVals(out, vals...)
		}
	}
	return out
}

func (l *pyLinker) evalExport(modName, sym string, impVisited, evalVisited map[string]bool) []pyVal {
	key := modName + "\x00" + sym
	if impVisited[key] {
		return []pyVal{{}}
	}
	impVisited[key] = true
	file, sub := l.modToFile[modName], strings.TrimPrefix(modName+"."+sym, ".")
	if file == "" {
		if l.hasLocalMod(sub) {
			return []pyVal{{kind: pyValModule, mod: sub}}
		}
		if !l.hasLocalMod(modName) {
			return []pyVal{{kind: pyValExternal}}
		}
		return []pyVal{{}}
	}
	if bindings := l.records[file].Exports[sym]; len(bindings) > 0 {
		return l.evalBindings(file, nil, bindings, impVisited, evalVisited)
	}
	if id := l.mods[file].decls[sym]; id != "" {
		return l.declToVals(id, evalVisited)
	}
	if vals := l.evalStarImports(file, l.records[file].Imports, sym, impVisited, evalVisited); len(vals) > 0 {
		return vals
	}
	if l.hasLocalMod(sub) {
		return []pyVal{{kind: pyValModule, mod: sub}}
	}
	return []pyVal{{}}
}
