package codegraph

import (
	"cmp"
	"context"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

const (
	goDirImportsVersion = "go-dir-imports-v1"
	goPkgCacheVersion   = "go-pkg-v1"
)

type goModInfo struct{ dir, path, hash string }

type goDirImports struct {
	NonTestPkgName string   `json:"non_test_pkg_name,omitempty"`
	NonTestImports []string `json:"non_test_imports,omitempty"`
	TestImports    []string `json:"test_imports,omitempty"`
}

type goMethodSummary struct {
	DeclID  DeclID `json:"decl_id"`
	Key     string `json:"key"`
	NormSig string `json:"norm_sig"`
}

type goTypeSummary struct {
	PkgPath string            `json:"pkg_path"`
	Name    string            `json:"name"`
	Methods []goMethodSummary `json:"methods"`
}

type goIfaceCallSummary struct {
	From      DeclID            `json:"from"`
	Site      string            `json:"site,omitempty"`
	MethodKey string            `json:"method_key"`
	Required  map[string]string `json:"required"`
}

type goPkgCache struct {
	Output        langOutput           `json:"output"`
	ConcreteTypes []goTypeSummary      `json:"concrete_types,omitempty"`
	IfaceCalls    []goIfaceCallSummary `json:"iface_calls,omitempty"`
}

type goPkgGroup struct {
	dir, importPath, modHash          string
	nonTestFiles, testFiles, allFiles []sourceFile
	imports                           goDirImports
}

type goSubPkgWork struct {
	pkg                   *goPkgGroup
	entry                 *goPkgCache
	hubID                 DeclID
	isExtTest             bool
	testMainID            *DeclID
	allTestIDs, testInits *[]DeclID
}

type goAnalyzer struct {
	root, goRoot              string
	cache                     *diskCache
	fset                      *token.FileSet
	pkgsByDir, pkgsByImport   map[string]*goPkgGroup
	checkedPkgs, importedPkgs map[string]*types.Package
	inProgress                map[string]bool
	stdImporter               types.Importer
}

func analyzeGo(ctx context.Context, root string, files []sourceFile, cache *diskCache) (langOutput, error) {
	if ctx != nil && ctx.Err() != nil {
		return langOutput{}, ctx.Err()
	}
	if len(files) == 0 {
		return langOutput{}, nil
	}
	a := newGoAnalyzer(root, cache, files)
	if err := a.loadDirImports(ctx); err != nil {
		return langOutput{}, err
	}
	var merged langOutput
	var allTypes []goTypeSummary
	var allIfaceCalls []goIfaceCallSummary
	for _, pkg := range a.topoSortPackages() {
		if ctx != nil && ctx.Err() != nil {
			return langOutput{}, ctx.Err()
		}
		entry, hit, err := a.analyzePackage(pkg)
		if err != nil {
			return langOutput{}, err
		}
		if hit {
			merged.CacheHits += len(pkg.allFiles)
		}
		mergeLangOutput(&merged, entry.Output)
		allTypes = append(allTypes, entry.ConcreteTypes...)
		allIfaceCalls = append(allIfaceCalls, entry.IfaceCalls...)
	}
	merged.Edges = append(merged.Edges, matchGoInterfaces(allTypes, allIfaceCalls)...)
	return merged, nil
}

func newGoAnalyzer(root string, cache *diskCache, files []sourceFile) *goAnalyzer {
	a := &goAnalyzer{
		root: root, goRoot: discoverGoRoot(), cache: cache, fset: token.NewFileSet(),
		pkgsByDir: make(map[string]*goPkgGroup), pkgsByImport: make(map[string]*goPkgGroup),
		checkedPkgs: make(map[string]*types.Package), importedPkgs: make(map[string]*types.Package),
		inProgress: make(map[string]bool), stdImporter: importer.Default(),
	}
	modMemo := make(map[string]*goModInfo)
	for _, sf := range files {
		sf.RelPath = cleanSlashPath(sf.RelPath)
		dir := path.Dir(sf.RelPath)
		pkg := a.pkgsByDir[dir]
		if pkg == nil {
			mod := findEnclosingGoMod(root, dir, modMemo)
			pkg = &goPkgGroup{dir: dir, importPath: computeGoImportPath(dir, mod), modHash: mod.hash}
			a.pkgsByDir[dir], a.pkgsByImport[pkg.importPath] = pkg, pkg
		}
		pkg.allFiles = append(pkg.allFiles, sf)
		if strings.HasSuffix(sf.RelPath, "_test.go") {
			pkg.testFiles = append(pkg.testFiles, sf)
		} else {
			pkg.nonTestFiles = append(pkg.nonTestFiles, sf)
		}
	}
	cmpSF := func(x, y sourceFile) int { return cmp.Compare(x.RelPath, y.RelPath) }
	for _, pkg := range a.pkgsByDir {
		slices.SortFunc(pkg.allFiles, cmpSF)
		slices.SortFunc(pkg.nonTestFiles, cmpSF)
		slices.SortFunc(pkg.testFiles, cmpSF)
	}
	return a
}

func findEnclosingGoMod(root, dir string, memo map[string]*goModInfo) *goModInfo {
	for cur := dir; ; cur = path.Dir(cur) {
		if cached, ok := memo[cur]; ok {
			memo[dir] = cached
			return cached
		}
		modPath := filepath.Join(root, filepath.FromSlash(cur), "go.mod")
		if data, err := fileio.ReadFile(modPath); err == nil {
			info := &goModInfo{dir: cur, path: parseGoModPath(data), hash: sha256Hex(data)}
			memo[cur], memo[dir] = info, info
			return info
		}
		if cur == "." || cur == "/" || cur == "" {
			empty := &goModInfo{dir: "."}
			memo[dir] = empty
			return empty
		}
	}
}

func parseGoModPath(data []byte) string {
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\xef\xbb\xbf"), "\n") {
		line, _, _ = strings.Cut(line, "//")
		if fields := strings.Fields(line); len(fields) >= 2 && fields[0] == "module" {
			if unq, err := strconv.Unquote(fields[1]); err == nil {
				return unq
			}
			return fields[1]
		}
	}
	return ""
}

func computeGoImportPath(dir string, mod *goModInfo) string {
	if mod == nil || mod.path == "" {
		return dir
	}
	if dir == mod.dir {
		return mod.path
	}
	return path.Join(mod.path, strings.TrimPrefix(strings.TrimPrefix(dir, mod.dir), "/"))
}

func (a *goAnalyzer) loadDirImports(ctx context.Context) error {
	for _, dir := range slices.Sorted(maps.Keys(a.pkgsByDir)) {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		pkg := a.pkgsByDir[dir]
		parts := [][]byte{[]byte(goDirImportsVersion), []byte(pkg.importPath), []byte(pkg.modHash)}
		for _, sf := range pkg.allFiles {
			parts = append(parts, []byte(sf.RelPath), []byte(sf.Hash))
		}
		digest := sha256Hex(parts...)
		var imp goDirImports
		if a.cache != nil && a.cache.readJSON("go", digest, &imp) {
			pkg.imports = imp
			continue
		}
		pkg.imports = scanDirImports(pkg)
		if a.cache != nil {
			if err := a.cache.writeJSON("go", digest, pkg.imports); err != nil {
				return err
			}
		}
	}
	return nil
}

func scanDirImports(pkg *goPkgGroup) goDirImports {
	fset := token.NewFileSet()
	nonTestSet, testSet := make(map[string]bool), make(map[string]bool)
	var pkgName string
	for _, sf := range pkg.nonTestFiles {
		if f, _ := parser.ParseFile(fset, sf.RelPath, sf.Bytes, parser.ImportsOnly); f != nil {
			if pkgName == "" && f.Name != nil {
				pkgName = f.Name.Name
			}
			collectImportPaths(f, nonTestSet)
		}
	}
	for _, sf := range pkg.testFiles {
		if f, _ := parser.ParseFile(fset, sf.RelPath, sf.Bytes, parser.ImportsOnly); f != nil {
			collectImportPaths(f, testSet)
		}
	}
	return goDirImports{NonTestPkgName: pkgName, NonTestImports: slices.Sorted(maps.Keys(nonTestSet)), TestImports: slices.Sorted(maps.Keys(testSet))}
}

func collectImportPaths(f *ast.File, dst map[string]bool) {
	for _, spec := range f.Imports {
		if imp, err := strconv.Unquote(spec.Path.Value); err == nil && imp != "" {
			dst[imp] = true
		}
	}
}

func (a *goAnalyzer) topoSortPackages() []*goPkgGroup {
	keys := slices.Sorted(maps.Keys(a.pkgsByImport))
	state := make(map[string]int, len(keys))
	ordered := make([]*goPkgGroup, 0, len(keys))
	var visit func(string)
	visit = func(imp string) {
		if state[imp] != 0 {
			return
		}
		state[imp] = 1
		pkg := a.pkgsByImport[imp]
		for _, dep := range pkg.imports.NonTestImports {
			if dep != imp && a.pkgsByImport[dep] != nil {
				visit(dep)
			}
		}
		state[imp] = 2
		ordered = append(ordered, pkg)
	}
	for _, imp := range keys {
		visit(imp)
	}
	return ordered
}

func (a *goAnalyzer) pkgCacheDigest(pkg *goPkgGroup) string {
	parts := [][]byte{[]byte(goPkgCacheVersion), []byte(pkg.importPath), []byte(pkg.dir), []byte(pkg.modHash)}
	for _, sf := range pkg.allFiles {
		parts = append(parts, []byte(sf.RelPath), []byte(sf.Hash))
	}
	parts = append(parts, []byte("--deps--"))
	for _, dep := range a.transitiveLocalDeps(pkg) {
		parts = append(parts, []byte(dep.importPath), []byte(dep.modHash))
		for _, sf := range dep.nonTestFiles {
			parts = append(parts, []byte(sf.RelPath), []byte(sf.Hash))
		}
	}
	return sha256Hex(parts...)
}

func (a *goAnalyzer) transitiveLocalDeps(pkg *goPkgGroup) []*goPkgGroup {
	seen := make(map[string]bool)
	var queue []string
	enqueue := func(imps []string) {
		for _, imp := range imps {
			if imp != pkg.importPath && !seen[imp] && a.pkgsByImport[imp] != nil {
				seen[imp] = true
				queue = append(queue, imp)
			}
		}
	}
	enqueue(pkg.imports.NonTestImports)
	enqueue(pkg.imports.TestImports)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		enqueue(a.pkgsByImport[cur].imports.NonTestImports)
	}
	deps := make([]*goPkgGroup, 0, len(seen))
	for _, imp := range slices.Sorted(maps.Keys(seen)) {
		deps = append(deps, a.pkgsByImport[imp])
	}
	return deps
}

func (a *goAnalyzer) analyzePackage(pkg *goPkgGroup) (goPkgCache, bool, error) {
	digest := a.pkgCacheDigest(pkg)
	var cached goPkgCache
	if a.cache != nil && a.cache.readJSON("go", digest, &cached) {
		return cached, true, nil
	}
	entry := a.computePackage(pkg)
	if a.cache != nil {
		if err := a.cache.writeJSON("go", digest, entry); err != nil {
			return goPkgCache{}, false, err
		}
	}
	return entry, false, nil
}

func (a *goAnalyzer) parseGroupFiles(files []sourceFile, isTest bool) []parsedGoFile {
	out := make([]parsedGoFile, 0, len(files))
	for _, sf := range files {
		if astFile, err := parser.ParseFile(a.fset, sf.RelPath, sf.Bytes, parser.ParseComments); err == nil && astFile != nil {
			out = append(out, parsedGoFile{sf: sf, astFile: astFile, pkgName: astFile.Name.Name, isTest: isTest, matchHost: matchesBuildContext(sf)})
		} else {
			out = append(out, parsedGoFile{sf: sf, isTest: isTest, parseErr: true})
		}
	}
	return out
}

func (a *goAnalyzer) computePackage(pkg *goPkgGroup) goPkgCache {
	nonTestParsed, testParsed := a.parseGroupFiles(pkg.nonTestFiles, false), a.parseGroupFiles(pkg.testFiles, true)
	mainPkgName := pkg.imports.NonTestPkgName
	if mainPkgName == "" {
		mainPkgName = firstValidPkgName(nonTestParsed, testParsed)
	}
	internalTests, externalTests := splitTestFiles(testParsed, mainPkgName)
	var entry goPkgCache
	var testMainID DeclID
	var allTestIDs, internalTestInits []DeclID
	mainWork := goSubPkgWork{pkg: pkg, entry: &entry, testMainID: &testMainID, allTestIDs: &allTestIDs, testInits: &internalTestInits}
	mainHubID := a.processSubPackage(&mainWork, mainPkgName, nonTestParsed, internalTests)
	appendManyToManyEdges(&entry.Output.Edges, allTestIDs, internalTestInits)
	if len(externalTests) > 0 {
		extName := externalTests[0].pkgName
		if extName == "" {
			extName = mainPkgName + "_test"
		}
		extWork := goSubPkgWork{pkg: pkg, entry: &entry, isExtTest: true, testMainID: &testMainID, allTestIDs: &allTestIDs}
		a.processSubPackage(&extWork, extName, externalTests, nil)
	}
	if testMainID != "" {
		appendManyToManyEdges(&entry.Output.Edges, allTestIDs, []DeclID{testMainID})
	}
	if mainHubID != "" {
		a.linkHubImportedDeps(mainHubID, pkg.imports.NonTestImports, &entry.Output)
	}
	return entry
}

func appendManyToManyEdges(dst *[]Edge, froms, tos []DeclID) {
	for _, from := range froms {
		for _, to := range tos {
			*dst = append(*dst, Edge{From: from, To: to, Kind: EdgeResolved})
		}
	}
}

func (a *goAnalyzer) processSubPackage(w *goSubPkgWork, pkgName string, primary, extraTests []parsedGoFile) DeclID {
	allSub := append(append([]parsedGoFile(nil), primary...), extraTests...)
	if len(allSub) == 0 {
		return ""
	}
	if w.hubID = goHubDeclID(w.pkg.dir, pkgName); w.hubID != "" {
		w.entry.Output.Decls = append(w.entry.Output.Decls, newGoDecl(w.hubID, w.pkg.dir, DeclInit, pkgName, "", ""))
	}
	checkPath := w.pkg.importPath
	if w.isExtTest {
		checkPath += "_test"
	}
	primaryFiles, fallbackFiles, syntaxErrFiles := partitionSubPkgFiles(allSub)
	for _, pf := range syntaxErrFiles {
		emitSyntaxErrorDecl(pf, w.hubID, w.entry)
	}
	info := newTypesInfo()
	tpkg := a.runTypeCheck(checkPath, extractASTs(primaryFiles), info)
	if !w.isExtTest && len(extraTests) == 0 && len(primaryFiles) > 0 && tpkg != nil {
		a.checkedPkgs[w.pkg.importPath] = tpkg
	}
	if tpkg != nil {
		w.entry.ConcreteTypes = append(w.entry.ConcreteTypes, extractGoTypeSummaries(a, tpkg)...)
	}
	for _, pf := range primaryFiles {
		a.extractFileIntoWork(w, pf, info, tpkg)
	}
	for _, pf := range fallbackFiles {
		fbInfo := newTypesInfo()
		if fbPkg := a.runTypeCheck(checkPath, []*ast.File{pf.astFile}, fbInfo); fbPkg != nil {
			w.entry.ConcreteTypes = append(w.entry.ConcreteTypes, extractGoTypeSummaries(a, fbPkg)...)
			a.extractFileIntoWork(w, pf, fbInfo, fbPkg)
		} else {
			a.extractFileIntoWork(w, pf, fbInfo, nil)
		}
	}
	return w.hubID
}

func (a *goAnalyzer) extractFileIntoWork(w *goSubPkgWork, pf parsedGoFile, info *types.Info, tpkg *types.Package) {
	extracted := extractGoFileDecls(w.pkg.dir, pf, info)
	for _, item := range extracted.items {
		w.entry.Output.Decls = append(w.entry.Output.Decls, item.decl)
		if item.decl.Kind == DeclTest {
			*w.allTestIDs = append(*w.allTestIDs, item.decl.ID)
		}
		if pf.isTest && item.decl.Kind == DeclFunc && item.decl.Name == "TestMain" && *w.testMainID == "" {
			*w.testMainID = item.decl.ID
		}
		wireHubForDecl(w, item, pf.isTest)
		a.extractDeclCalls(w.pkg, pf, item, info, tpkg, w.entry)
	}
	mergeLangMaps(&w.entry.Output, extracted.stringRefs, extracted.filePatterns)
	if pf.isTest && !w.isExtTest {
		a.linkInternalTestImports(pf, extracted.items, w.entry)
	} else if w.isExtTest && w.hubID != "" {
		a.linkHubImportedDeps(w.hubID, fileImportPaths(pf.astFile), &w.entry.Output)
	}
}

func (a *goAnalyzer) linkInternalTestImports(pf parsedGoFile, items []goDeclItem, entry *goPkgCache) {
	var hubs, callers []DeclID
	for _, imp := range fileImportPaths(pf.astFile) {
		if dep := a.pkgsByImport[imp]; dep != nil {
			if depHub := goHubDeclID(dep.dir, dep.imports.NonTestPkgName); depHub != "" {
				hubs = append(hubs, depHub)
			}
		}
	}
	for _, item := range items {
		if item.decl.Kind == DeclTest || item.decl.Kind == DeclFunc {
			callers = append(callers, item.decl.ID)
		}
	}
	appendManyToManyEdges(&entry.Output.Edges, callers, hubs)
}

func (a *goAnalyzer) linkHubImportedDeps(hubID DeclID, imports []string, out *langOutput) {
	for _, imp := range imports {
		if dep := a.pkgsByImport[imp]; dep != nil {
			if depHub := goHubDeclID(dep.dir, dep.imports.NonTestPkgName); depHub != "" && depHub != hubID {
				out.Edges = append(out.Edges, Edge{From: hubID, To: depHub, Kind: EdgeResolved})
			}
		}
	}
}

func goHubDeclID(dir, pkgName string) DeclID {
	if pkgName == "" {
		return ""
	}
	return DeclID(dir + "#init:" + pkgName)
}

func emitSyntaxErrorDecl(pf parsedGoFile, hubID DeclID, entry *goPkgCache) {
	id := DeclID(pf.sf.RelPath + "#init:<init>")
	entry.Output.Decls = append(entry.Output.Decls, newGoDecl(id, pf.sf.RelPath, DeclInit, "<init>", pf.sf.Hash, pf.sf.Hash))
	if hubID != "" && !pf.isTest {
		entry.Output.Edges = append(entry.Output.Edges, Edge{From: hubID, To: id, Kind: EdgeResolved})
	} else if hubID != "" {
		entry.Output.Edges = append(entry.Output.Edges, Edge{From: id, To: hubID, Kind: EdgeResolved})
	}
}

func wireHubForDecl(w *goSubPkgWork, item goDeclItem, isTestFile bool) {
	if w.hubID == "" {
		return
	}
	if !item.isInitEffect {
		w.entry.Output.Edges = append(w.entry.Output.Edges, Edge{From: item.decl.ID, To: w.hubID, Kind: EdgeResolved})
	} else if !isTestFile || w.isExtTest {
		w.entry.Output.Edges = append(w.entry.Output.Edges, Edge{From: w.hubID, To: item.decl.ID, Kind: EdgeResolved})
	} else if w.testInits != nil {
		*w.testInits = append(*w.testInits, item.decl.ID)
	}
}

func fileImportPaths(f *ast.File) []string {
	set := make(map[string]bool)
	collectImportPaths(f, set)
	return slices.Sorted(maps.Keys(set))
}

func newTypesInfo() *types.Info {
	return &types.Info{
		Types: make(map[ast.Expr]types.TypeAndValue), Defs: make(map[*ast.Ident]types.Object),
		Uses: make(map[*ast.Ident]types.Object), Selections: make(map[*ast.SelectorExpr]*types.Selection),
	}
}

func (a *goAnalyzer) runTypeCheck(pkgPath string, astFiles []*ast.File, info *types.Info) *types.Package {
	if len(astFiles) == 0 {
		return nil
	}
	tpkg, _ := (&types.Config{Importer: a, Error: func(error) {}}).Check(pkgPath, a.fset, astFiles, info)
	return tpkg
}

// Import implements types.Importer with lazy non-test loading for local packages,
// shared importer.Default() (with -trimpath GOROOT source fallback) for stdlib,
// and empty stub fallback for unbuilt third-party modules.
func (a *goAnalyzer) Import(importPath string) (*types.Package, error) {
	if pkg, ok := a.pkgsByImport[importPath]; ok {
		return a.lazyLoadLocalPackage(pkg), nil
	}
	if cached, ok := a.importedPkgs[importPath]; ok {
		return cached, nil
	}
	tpkg, err := a.stdImporter.Import(importPath)
	if (err != nil || tpkg == nil) && isStdlibImport(importPath) {
		tpkg = a.loadStdlibFromSource(importPath)
	}
	if tpkg == nil {
		tpkg = completeStubPackage(importPath, path.Base(importPath))
	}
	a.importedPkgs[importPath] = tpkg
	return tpkg, nil
}

func (a *goAnalyzer) lazyLoadLocalPackage(pkg *goPkgGroup) *types.Package {
	if existing, ok := a.checkedPkgs[pkg.importPath]; ok {
		return existing
	}
	if a.inProgress[pkg.importPath] {
		return completeStubPackage(pkg.importPath, pkg.imports.NonTestPkgName)
	}
	a.inProgress[pkg.importPath] = true
	defer delete(a.inProgress, pkg.importPath)

	primaryFiles, _, _ := partitionSubPkgFiles(a.parseGroupFiles(pkg.nonTestFiles, false))
	tpkg := a.runTypeCheck(pkg.importPath, extractASTs(primaryFiles), nil)
	if tpkg == nil {
		tpkg = completeStubPackage(pkg.importPath, pkg.imports.NonTestPkgName)
	}
	a.checkedPkgs[pkg.importPath] = tpkg
	return tpkg
}

func (a *goAnalyzer) loadStdlibFromSource(importPath string) *types.Package {
	if importPath == "unsafe" {
		return types.Unsafe
	}
	if a.goRoot == "" || a.inProgress[importPath] {
		return nil
	}
	a.inProgress[importPath] = true
	defer delete(a.inProgress, importPath)

	ctxt := build.Default
	ctxt.GOROOT = a.goRoot
	bp, err := ctxt.Import(importPath, filepath.Join(a.goRoot, "src"), 0)
	if err != nil || len(bp.GoFiles) == 0 {
		return nil
	}
	fset, asts := token.NewFileSet(), make([]*ast.File, 0, len(bp.GoFiles))
	for _, name := range bp.GoFiles {
		if f, err := parser.ParseFile(fset, filepath.Join(bp.Dir, name), nil, 0); err == nil && f != nil {
			asts = append(asts, f)
		}
	}
	tpkg, _ := (&types.Config{Importer: a, Error: func(error) {}}).Check(importPath, fset, asts, nil)
	return tpkg
}

func discoverGoRoot() string {
	for _, cand := range []string{build.Default.GOROOT, os.Getenv("GOROOT")} {
		if validGoRoot(cand) {
			return filepath.Clean(cand)
		}
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		for _, bin := range []string{"go", "go.exe"} {
			full := filepath.Join(dir, bin)
			if resolved, err := filepath.EvalSymlinks(full); err == nil {
				full = resolved
			}
			if root := filepath.Dir(filepath.Dir(full)); dir != "" && validGoRoot(root) {
				return root
			}
		}
	}
	return ""
}

func validGoRoot(root string) bool {
	info, err := os.Stat(filepath.Join(root, "src"))
	return root != "" && filepath.IsAbs(root) && err == nil && info.IsDir()
}

func isStdlibImport(importPath string) bool {
	first, _, _ := strings.Cut(importPath, "/")
	return importPath != "" && importPath != "C" && !strings.Contains(first, ".")
}

func completeStubPackage(importPath, name string) *types.Package {
	if name == "" {
		name = path.Base(importPath)
	}
	p := types.NewPackage(importPath, name)
	p.MarkComplete()
	return p
}

func (a *goAnalyzer) isLocalPkg(pkgPath string) bool {
	base, ok := strings.CutSuffix(pkgPath, "_test")
	return a.pkgsByImport[pkgPath] != nil || (ok && a.pkgsByImport[base] != nil)
}

func mergeLangOutput(dst *langOutput, src langOutput) {
	dst.Decls = append(dst.Decls, src.Decls...)
	dst.Edges = append(dst.Edges, src.Edges...)
	dst.Unresolved = append(dst.Unresolved, src.Unresolved...)
	dst.DynamicSites = append(dst.DynamicSites, src.DynamicSites...)
	mergeLangMaps(dst, src.StringRefs, src.FilePatterns)
}

func mergeLangMaps(dst *langOutput, stringRefs map[string][]DeclID, filePatterns map[DeclID][]string) {
	for k, ids := range stringRefs {
		if dst.StringRefs == nil {
			dst.StringRefs = make(map[string][]DeclID)
		}
		dst.StringRefs[k] = appendUniqueIDs(dst.StringRefs[k], ids)
	}
	for owner, pats := range filePatterns {
		if dst.FilePatterns == nil {
			dst.FilePatterns = make(map[DeclID][]string)
		}
		dst.FilePatterns[owner] = appendOrderedPatterns(dst.FilePatterns[owner], pats)
	}
}
