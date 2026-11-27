package codegraph

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"
)

type pyScope struct {
	file         string
	fromID       DeclID
	clsID        DeclID
	localImports []pyImport
	varTypes     map[string]string
	varVals      map[string][]pyVal
	directives   []string
}

var (
	pyClassHooks  = []string{"setUp", "tearDown", "setUpClass", "tearDownClass", "setup_method", "teardown_method", "setup_class", "teardown_class"}
	pyModuleHooks = []string{"setup_module", "teardown_module", "setup_function", "teardown_function"}
)

type pyLinker struct {
	*pyIndex
}

func linkPythonIndex(idx *pyIndex) langOutput {
	l := &pyLinker{pyIndex: idx}
	l.buildMROs()
	l.linkAll()
	slices.SortFunc(l.out.Decls, func(a, b Decl) int { return cmp.Compare(a.ID, b.ID) })
	return l.out
}

func (l *pyLinker) linkAll() {
	for _, rel := range l.fileOrder {
		rec := l.records[rel]
		if rec.SyntaxError {
			continue
		}
		initID := DeclID(rel + "#init:<init>")
		l.linkImports(rel, initID, rec.Imports)
		l.linkBody(pyScope{
			file: rel, fromID: initID, varTypes: rec.Init.VarTypes,
			varVals: make(map[string][]pyVal), directives: parseCallsDirectives(rec.Init.Comments),
		}, rec.Init.Calls, rec.Init.Refs, rec.Init.Dynamics)
		for _, drec := range rec.Decls {
			l.linkDecl(rel, initID, rec.Init.VarTypes, drec)
		}
	}
}

func (l *pyLinker) linkImports(rel string, fromID DeclID, imports []pyImport) {
	for _, imp := range imports {
		if imp.TypeOnly {
			continue
		}
		mod := l.importMod(rel, imp)
		l.linkModInits(fromID, mod)
		if imp.Kind == "from" && imp.Name != "" && imp.Name != "*" {
			if sub := strings.TrimPrefix(mod+"."+imp.Name, "."); l.modToFile[sub] != "" {
				l.linkModInits(fromID, sub)
			}
		}
	}
}

func (l *pyLinker) linkModInits(fromID DeclID, modName string) {
	if modName == "" {
		return
	}
	parts := strings.Split(modName, ".")
	for i := 1; i <= len(parts); i++ {
		if f := l.modToFile[strings.Join(parts[:i], ".")]; f != "" {
			l.addEdge(fromID, DeclID(f+"#init:<init>"), "")
		}
	}
}

func (l *pyLinker) linkDecl(rel string, initID DeclID, modVars map[string]string, drec pyDeclRecord) {
	id, clsID := drec.ID, DeclID("")
	l.addEdge(id, initID, "")
	if drec.Kind == DeclVar && drec.HasSideEffect {
		l.addEdge(initID, id, "")
	}
	if drec.Kind == DeclType {
		clsID = id
	} else if drec.Receiver != "" {
		clsID = l.classByKey[rel+":"+drec.Receiver]
	}
	scope := pyScope{
		file: rel, fromID: id, clsID: clsID, localImports: drec.LocalImports,
		varTypes: modVars, varVals: make(map[string][]pyVal), directives: parseCallsDirectives(drec.Comments),
	}
	if drec.Kind == DeclTest {
		l.expandTestFixtures(&scope, drec)
		l.linkTestHooks(rel, id, clsID)
	}
	l.linkImports(rel, id, drec.LocalImports)
	l.linkBody(scope, drec.Calls, drec.Refs, drec.Dynamics)
}

func (l *pyLinker) linkTestHooks(rel string, testID, clsID DeclID) {
	if clsID != "" {
		for _, hook := range pyClassHooks {
			if mID, ok := l.lookupMethodMRO(clsID, hook, ""); ok {
				l.addEdge(testID, mID, "")
			}
		}
	}
	for _, hook := range pyModuleHooks {
		if fnID, ok := l.mods[rel].decls[hook]; ok {
			l.addEdge(testID, fnID, "")
		}
	}
}

func (l *pyLinker) linkBody(scope pyScope, calls []pyCallRecord, refs []pyRefRecord, dynamics []pyDynamicRecord) {
	for _, c := range calls {
		l.resolveCall(scope, c)
	}
	for _, r := range refs {
		if len(r.Chain) > 0 {
			l.resolveRef(scope, r)
		}
	}
	for _, dyn := range dynamics {
		if len(scope.directives) > 0 {
			l.out.DynamicSites = append(l.out.DynamicSites, dynamicSite{From: scope.fromID, Site: dyn.Site, Declared: scope.directives})
		} else {
			l.out.DynamicSites = append(l.out.DynamicSites, dynamicSite{From: scope.fromID, Site: dyn.Site, Fallbacks: l.dynamicFallbacks(scope, dyn), FallbacksResolved: true})
		}
	}
}

func (l *pyLinker) resolveRef(scope pyScope, r pyRefRecord) {
	vals := l.evalRefRoot(scope, r)
	for i := 1; i < len(r.Chain); i++ {
		vals = l.applyAttrSet(vals, r.Chain[i], make(map[string]bool), nil)
	}
	for _, v := range vals {
		if v.decl != "" {
			l.addEdge(scope.fromID, v.decl, r.Site)
		} else if v.clsID != "" {
			l.addEdge(scope.fromID, v.clsID, r.Site)
		}
	}
}

func (l *pyLinker) evalRefRoot(scope pyScope, r pyRefRecord) []pyVal {
	if len(r.Bindings) > 0 {
		return l.evalBindings(scope.file, scope.localImports, r.Bindings, make(map[string]bool), make(map[string]bool))
	}
	return l.evalExport(l.mods[scope.file].mod, r.Chain[0], make(map[string]bool), make(map[string]bool))
}

func (l *pyLinker) resolveCall(scope pyScope, c pyCallRecord) {
	switch c.Kind {
	case "name":
		l.resolveNameCall(scope, c)
	case "local_call", "unknown_attr":
		l.addUnresolved(scope.fromID, c.Name, c.Site)
	case "self":
		l.linkClassMethodDispatch(scope.fromID, scope.clsID, c.Name, c.Site, false)
	case "super":
		l.linkSuperDispatch(scope.fromID, scope.clsID, c.Name, c.Site)
	case "attr":
		l.resolveAttrCall(scope, c)
	case "import_module_const":
		l.linkModInits(scope.fromID, c.Name)
	}
}

func (l *pyLinker) resolveNameCall(scope pyScope, c pyCallRecord) {
	var vals []pyVal
	if len(c.Bindings) > 0 {
		vals = l.evalBindings(scope.file, scope.localImports, c.Bindings, make(map[string]bool), make(map[string]bool))
	} else {
		vals = l.evalExport(l.mods[scope.file].mod, c.Name, make(map[string]bool), make(map[string]bool))
	}
	unresolved := false
	for _, v := range vals {
		switch v.kind {
		case pyValClass:
			l.linkCallable(scope.fromID, v.clsID, c.Site)
		case pyValCallable:
			l.linkCallable(scope.fromID, v.decl, c.Site)
		case pyValExternal, pyValBuiltin, pyValLocalFn:
		default:
			if !c.ReceiverBuiltin {
				unresolved = true
			}
		}
	}
	if unresolved {
		l.addUnresolved(scope.fromID, c.Name, c.Site)
	}
}

func (l *pyLinker) resolveAttrCall(scope pyScope, c pyCallRecord) {
	if c.ReceiverBuiltin || len(c.Steps) == 0 {
		return
	}
	recs := l.evalReceiverSteps(scope, c.Steps, c.Bindings, c.ReceiverLocal, c.ReceiverType)
	unresolved := false
	for _, rec := range recs {
		if !l.linkAttrReceiver(scope.fromID, rec, c.Name, c.Site) {
			unresolved = true
		}
	}
	if unresolved {
		l.addUnresolved(scope.fromID, c.Name, c.Site)
	}
}

func (l *pyLinker) linkAttrReceiver(fromID DeclID, rec pyVal, method, site string) bool {
	switch rec.kind {
	case pyValClass:
		return l.linkClassMethodSet(fromID, rec.clsID, method, site, rec.exact)
	case pyValModule:
		ok := true
		for _, tgt := range l.evalExport(rec.mod, method, make(map[string]bool), make(map[string]bool)) {
			switch tgt.kind {
			case pyValClass:
				l.linkCallable(fromID, tgt.clsID, site)
			case pyValCallable:
				l.linkCallable(fromID, tgt.decl, site)
			case pyValExternal, pyValBuiltin:
			default:
				ok = false
			}
		}
		return ok
	case pyValExternal, pyValBuiltin:
		return true
	default:
		return false
	}
}

func (l *pyLinker) linkClassMethodSet(fromID, clsID DeclID, method, site string, exact bool) bool {
	if clsID == "" {
		return false
	}
	if targets := l.dispatchMethods(clsID, method, exact); len(targets) > 0 {
		for _, to := range targets {
			l.addEdge(fromID, to, site)
		}
		return true
	}
	return l.hasExtBase(clsID)
}

func (l *pyLinker) linkClassMethodDispatch(fromID, clsID DeclID, method, site string, exact bool) {
	if !l.linkClassMethodSet(fromID, clsID, method, site, exact) {
		l.addUnresolved(fromID, method, site)
	}
}

func (l *pyLinker) linkSuperDispatch(fromID, declCls DeclID, method, site string) {
	if declCls == "" {
		l.addUnresolved(fromID, method, site)
		return
	}
	if targets := l.dispatchSuperMethods(declCls, method); len(targets) > 0 {
		for _, to := range targets {
			l.addEdge(fromID, to, site)
		}
		return
	}
	if !l.hasExtBase(declCls) {
		l.addUnresolved(fromID, method, site)
	}
}

func (l *pyLinker) linkCallable(fromID, targetID DeclID, site string) {
	l.addEdge(fromID, targetID, site)
	if l.decls[targetID].Kind != DeclType {
		return
	}
	for _, ctor := range []string{"__init__", "__new__"} {
		if mID, ok := l.lookupMethodMRO(targetID, ctor, ""); ok {
			l.addEdge(fromID, mID, site)
		}
	}
}

func (l *pyLinker) dynamicFallbacks(scope pyScope, dyn pyDynamicRecord) []DeclID {
	if dyn.Kind == "import_module" && dyn.Prefix != "" && l.hasLocalMod(dyn.Prefix) {
		return l.modCallables(dyn.Prefix)
	}
	if dyn.Kind == "globals" || dyn.Kind == "locals" {
		return l.collectCallables(func(rel string) bool { return rel == scope.file })
	}
	if ids, known := l.receiverFallbacks(scope, dyn); known {
		return ids
	}
	dir, imported := path.Dir(scope.file), make(map[string]bool)
	for _, imp := range append(slices.Clone(l.records[scope.file].Imports), scope.localImports...) {
		if !imp.TypeOnly {
			if f := l.modToFile[l.importMod(scope.file, imp)]; f != "" {
				imported[f] = true
			}
		}
	}
	return l.collectCallables(func(f string) bool { return path.Dir(f) == dir || imported[f] })
}

func (l *pyLinker) receiverFallbacks(scope pyScope, dyn pyDynamicRecord) ([]DeclID, bool) {
	var vals []pyVal
	switch dyn.ReceiverKind {
	case "self":
		if scope.clsID == "" {
			return nil, false
		}
		return l.classAllMethods(scope.clsID, false), true
	case "type":
		vals = l.evalTypeExpr(scope.file, scope.localImports, dyn.Receiver, make(map[string]bool))
	case "local":
		vals = scope.varVals[dyn.Receiver]
	case "steps":
		vals = l.evalReceiverSteps(scope, dyn.Steps, dyn.Bindings, dyn.ReceiverLocal, dyn.ReceiverType)
	case "bindings":
		vals = l.evalBindings(scope.file, scope.localImports, dyn.Bindings, make(map[string]bool), make(map[string]bool))
		for i := range vals {
			vals[i].exact = false
		}
	}
	if len(vals) == 0 {
		return nil, false
	}
	var out []DeclID
	for _, v := range vals {
		if v.kind == pyValUnknown {
			return nil, false
		}
		out = l.appendValFallbacks(out, v, v.exact)
	}
	slices.Sort(out)
	return out, true
}

func (l *pyLinker) appendValFallbacks(out []DeclID, v pyVal, exact bool) []DeclID {
	if v.kind == pyValModule {
		return appendUniqueIDs(out, l.modCallables(v.mod))
	}
	if v.kind == pyValClass {
		return appendUniqueIDs(out, l.classAllMethods(v.clsID, exact))
	}
	return out
}

func (l *pyLinker) classAllMethods(clsID DeclID, exact bool) []DeclID {
	ci := l.classes[clsID]
	if ci == nil {
		return nil
	}
	owners := ci.subs
	if exact {
		owners = []DeclID{clsID}
	}
	var out []DeclID
	for _, sub := range owners {
		for _, anc := range l.classes[sub].mro {
			for _, id := range l.classes[anc].methods {
				out = appendUniqueIDs(out, []DeclID{id})
			}
		}
	}
	slices.Sort(out)
	return out
}

func (l *pyLinker) modCallables(prefix string) []DeclID {
	if file := l.modToFile[prefix]; file != "" && !l.mods[file].isPkg {
		return l.collectCallables(func(rel string) bool { return rel == file })
	}
	return l.collectCallables(func(rel string) bool {
		mod := l.mods[rel].mod
		return mod == prefix || strings.HasPrefix(mod, prefix+".")
	})
}

func (l *pyLinker) collectCallables(match func(string) bool) []DeclID {
	var out []DeclID
	for _, rel := range l.fileOrder {
		if !match(rel) {
			continue
		}
		for _, drec := range l.records[rel].Decls {
			if d := l.decls[drec.ID]; isCallableDecl(d) && !strings.HasPrefix(d.Name, "_") && !strings.HasPrefix(d.Receiver, "_") {
				out = append(out, d.ID)
			}
		}
	}
	slices.Sort(out)
	return out
}

func (l *pyLinker) addEdge(from, to DeclID, site string) {
	if from != "" && to != "" && from != to {
		l.out.Edges = append(l.out.Edges, Edge{From: from, To: to, Kind: EdgeResolved, Site: site})
	}
}

func (l *pyLinker) addUnresolved(from DeclID, name, site string) {
	if from != "" && name != "" {
		l.out.Unresolved = append(l.out.Unresolved, UnresolvedSite{Site: site, From: from, Language: "python", Name: name})
	}
}

type pyFixtureRequest struct {
	name     string
	startIdx int
	direct   bool
}

func (l *pyLinker) fixtureLayers(rel string, clsID DeclID) []map[string]pyFixture {
	var layers []map[string]pyFixture
	if clsID != "" {
		for _, c := range l.classes[clsID].mro {
			if m := l.classes[c].fixtures; len(m) > 0 {
				layers = append(layers, m)
			}
		}
	}
	if m := l.mods[rel].fixtures; len(m) > 0 {
		layers = append(layers, m)
	}
	for dir := path.Dir(rel); ; dir = path.Dir(dir) {
		cf := "conftest.py"
		if dir != "." && dir != "" {
			cf = dir + "/conftest.py"
		}
		if cf != rel && l.mods[cf] != nil && len(l.mods[cf].fixtures) > 0 {
			layers = append(layers, l.mods[cf].fixtures)
		}
		if dir == "." || dir == "" || dir == "/" || path.Dir(dir) == dir {
			break
		}
	}
	return layers
}

func (l *pyLinker) expandTestFixtures(scope *pyScope, drec pyDeclRecord) {
	layers := l.fixtureLayers(scope.file, scope.clsID)
	if len(layers) == 0 {
		return
	}
	queue := collectInitialFixtureRequests(drec, layers)
	visited := make(map[DeclID]bool)
	for len(queue) > 0 {
		req := queue[0]
		queue = queue[1:]
		fix, layerIdx, ok := findFixtureInLayers(layers, req.name, req.startIdx)
		if !ok || fix.id == scope.fromID {
			continue
		}
		l.addEdge(scope.fromID, fix.id, "")
		hasAnn := drec.VarTypes[req.name] != "" && drec.VarTypes[req.name] != "?"
		if frec := l.declRecs[fix.id]; req.direct && !hasAnn && (frec.ReturnVal != "" || frec.ReturnType != "") {
			vals := l.evalValOrType(fix.file, frec.LocalImports, frec.ReturnVal, frec.ReturnType, make(map[string]bool), nil)
			for i := range vals {
				if vals[i].kind == pyValClass {
					vals[i].exact = false
				}
			}
			if len(vals) > 0 {
				scope.varVals[req.name] = vals
			}
		}
		if visited[fix.id] {
			continue
		}
		visited[fix.id] = true
		queue = append(queue, fixtureChildRequests(l.declRecs[fix.id], req.name, layerIdx)...)
	}
}

func collectInitialFixtureRequests(drec pyDeclRecord, layers []map[string]pyFixture) []pyFixtureRequest {
	var queue []pyFixtureRequest
	for i, p := range drec.Params {
		if p.IsVararg || (i == 0 && drec.Receiver != "" && !drec.IsStatic) {
			continue
		}
		queue = append(queue, pyFixtureRequest{name: p.Name, startIdx: 0, direct: true})
	}
	autouseNames := make(map[string]bool)
	for _, fm := range layers {
		for name, fix := range fm {
			if fix.autouse {
				autouseNames[name] = true
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(autouseNames)) {
		queue = append(queue, pyFixtureRequest{name: name, startIdx: 0})
	}
	return queue
}

func fixtureChildRequests(frec pyDeclRecord, fixName string, layerIdx int) []pyFixtureRequest {
	var out []pyFixtureRequest
	for i, p := range frec.Params {
		if p.IsVararg || (i == 0 && frec.Receiver != "" && !frec.IsStatic) {
			continue
		}
		start := 0
		if p.Name == fixName {
			start = layerIdx + 1
		}
		out = append(out, pyFixtureRequest{name: p.Name, startIdx: start})
	}
	return out
}

func findFixtureInLayers(layers []map[string]pyFixture, name string, startIdx int) (pyFixture, int, bool) {
	for i := startIdx; i < len(layers); i++ {
		if fix, ok := layers[i][name]; ok {
			return fix, i, true
		}
	}
	return pyFixture{}, -1, false
}
