package codegraph

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
)

//go:embed py_analyzer.py
var pyAnalyzerScript []byte

//go:embed py_scan.py
var pyScanScript []byte

type pyBatchFile struct {
	RelPath   string `json:"rel_path"`
	InputPath string `json:"input_path,omitempty"`
}

type pyBatchRequest struct {
	Root     string        `json:"root"`
	ScanPath string        `json:"scan_path,omitempty"`
	Files    []pyBatchFile `json:"files"`
}

type pyBatchResponse struct {
	Files []pyFileRecord `json:"files"`
}

type pyFileRecord struct {
	RelPath     string              `json:"rel_path"`
	ContentHash string              `json:"content_hash,omitempty"`
	SyntaxError bool                `json:"syntax_error,omitempty"`
	Decls       []pyDeclRecord      `json:"decls,omitempty"`
	Imports     []pyImport          `json:"imports,omitempty"`
	Exports     map[string][]string `json:"exports,omitempty"`
	Init        pyInitRecord        `json:"init,omitempty"`
}

type pyDeclRecord struct {
	Decl
	Line          int               `json:"line,omitempty"`
	Bases         []string          `json:"bases,omitempty"`
	Params        []pyParam         `json:"params,omitempty"`
	ReturnType    string            `json:"return_type,omitempty"`
	ReturnVal     string            `json:"return_val,omitempty"`
	IsFixture     bool              `json:"is_fixture,omitempty"`
	FixtureName   string            `json:"fixture_name,omitempty"`
	Autouse       bool              `json:"autouse,omitempty"`
	IsStatic      bool              `json:"is_static,omitempty"`
	IsClassMethod bool              `json:"is_classmethod,omitempty"`
	HasSideEffect bool              `json:"has_side_effect,omitempty"`
	LocalImports  []pyImport        `json:"local_imports,omitempty"`
	VarTypes      map[string]string `json:"var_types,omitempty"`
	SelfAttrTypes map[string]string `json:"self_attr_types,omitempty"`
	SelfAttrVals  map[string]string `json:"self_attr_vals,omitempty"`
	Calls         []pyCallRecord    `json:"calls,omitempty"`
	Refs          []pyRefRecord     `json:"refs,omitempty"`
	Dynamics      []pyDynamicRecord `json:"dynamics,omitempty"`
	Comments      []string          `json:"comments,omitempty"`
	Strings       []string          `json:"strings,omitempty"`
}

type pyParam struct {
	Name     string `json:"name"`
	TypeExpr string `json:"type_expr,omitempty"`
	IsVararg bool   `json:"is_vararg,omitempty"`
}

type pyImport struct {
	Kind     string `json:"kind"`
	Module   string `json:"module,omitempty"`
	Name     string `json:"name,omitempty"`
	Alias    string `json:"alias,omitempty"`
	Level    int    `json:"level,omitempty"`
	TypeOnly bool   `json:"type_only,omitempty"`
}

type pyInitRecord struct {
	BodyHash string            `json:"body_hash"`
	VarTypes map[string]string `json:"var_types,omitempty"`
	VarVals  map[string]string `json:"var_vals,omitempty"`
	Calls    []pyCallRecord    `json:"calls,omitempty"`
	Refs     []pyRefRecord     `json:"refs,omitempty"`
	Dynamics []pyDynamicRecord `json:"dynamics,omitempty"`
	Comments []string          `json:"comments,omitempty"`
	Strings  []string          `json:"strings,omitempty"`
}

type pyPathStep struct {
	Name string `json:"n"`
	Call bool   `json:"c,omitempty"`
}

type pyCallRecord struct {
	Kind            string       `json:"kind"`
	Name            string       `json:"name,omitempty"`
	Steps           []pyPathStep `json:"steps,omitempty"`
	Bindings        []string     `json:"bindings,omitempty"`
	ReceiverLocal   bool         `json:"receiver_local,omitempty"`
	ReceiverBuiltin bool         `json:"receiver_builtin,omitempty"`
	ReceiverType    string       `json:"receiver_type,omitempty"`
	Site            string       `json:"site,omitempty"`
}

type pyRefRecord struct {
	Kind     string   `json:"kind"`
	Chain    []string `json:"chain,omitempty"`
	Bindings []string `json:"bindings,omitempty"`
	Site     string   `json:"site,omitempty"`
}

type pyDynamicRecord struct {
	Kind          string       `json:"kind"`
	Site          string       `json:"site,omitempty"`
	Receiver      string       `json:"receiver,omitempty"`
	ReceiverKind  string       `json:"receiver_kind,omitempty"`
	Bindings      []string     `json:"bindings,omitempty"`
	Steps         []pyPathStep `json:"steps,omitempty"`
	ReceiverLocal bool         `json:"receiver_local,omitempty"`
	ReceiverType  string       `json:"receiver_type,omitempty"`
	Prefix        string       `json:"prefix,omitempty"`
}

type pyFixture struct {
	id      DeclID
	file    string
	autouse bool
}

type pyModInfo struct {
	mod      string
	isPkg    bool
	decls    map[string]DeclID
	fixtures map[string]pyFixture
}

type pyClassInfo struct {
	file     string
	bases    []DeclID
	methods  map[string]DeclID
	attrs    map[string]string
	attrVals map[string]string
	fixtures map[string]pyFixture
	extBase  bool
	mroBuilt bool
	mro      []DeclID
	subs     []DeclID
}

type pyIndex struct {
	fileOrder  []string
	records    map[string]pyFileRecord
	mods       map[string]*pyModInfo
	modToFile  map[string]string
	decls      map[DeclID]Decl
	declRecs   map[DeclID]pyDeclRecord
	classes    map[DeclID]*pyClassInfo
	classByKey map[string]DeclID
	out        langOutput
}

func analyzePython(ctx context.Context, root string, files []sourceFile, cache *diskCache, opts BuildOptions) (langOutput, error) {
	if ctx != nil && ctx.Err() != nil {
		return langOutput{}, ctx.Err()
	}
	if len(files) == 0 {
		return langOutput{}, nil
	}
	scriptHash := sha256Hex(pyAnalyzerScript, pyScanScript)
	records := make(map[string]pyFileRecord, len(files))
	var missed []sourceFile
	cacheHits := 0
	for _, f := range files {
		key := pyFileCacheKey(scriptHash, f.RelPath, f.Hash)
		var rec pyFileRecord
		if cache != nil && cache.readJSON("py", key, &rec) && rec.RelPath == f.RelPath {
			records[f.RelPath] = rec
			cacheHits++
			continue
		}
		missed = append(missed, f)
	}
	if len(missed) > 0 {
		fresh, err := runPythonBatch(ctx, root, missed, cache, opts)
		if err != nil {
			return langOutput{}, err
		}
		if err := storePythonRecords(scriptHash, missed, fresh, cache, records); err != nil {
			return langOutput{}, err
		}
	}
	return linkPythonIndex(buildPyIndex(files, records, cacheHits)), nil
}

func pyFileCacheKey(scriptHash, relPath, contentHash string) string {
	return sha256Hex([]byte("py-v1"), []byte(scriptHash), []byte(relPath), []byte(contentHash))
}

func storePythonRecords(scriptHash string, missed []sourceFile, fresh map[string]pyFileRecord, cache *diskCache, records map[string]pyFileRecord) error {
	for _, f := range missed {
		rec, ok := fresh[f.RelPath]
		if !ok {
			return fmt.Errorf("codegraph: python analyzer omitted result for %s", f.RelPath)
		}
		if cache != nil && rec.ContentHash != "" && rec.ContentHash == f.Hash {
			if err := cache.writeJSON("py", pyFileCacheKey(scriptHash, f.RelPath, f.Hash), rec); err != nil {
				return err
			}
		}
		records[f.RelPath] = rec
	}
	return nil
}

func buildPyIndex(files []sourceFile, records map[string]pyFileRecord, cacheHits int) *pyIndex {
	idx := &pyIndex{
		fileOrder:  make([]string, 0, len(files)),
		records:    records,
		mods:       make(map[string]*pyModInfo, len(files)),
		modToFile:  make(map[string]string, len(files)),
		decls:      make(map[DeclID]Decl),
		declRecs:   make(map[DeclID]pyDeclRecord),
		classes:    make(map[DeclID]*pyClassInfo),
		classByKey: make(map[string]DeclID),
		out:        langOutput{CacheHits: cacheHits, StringRefs: make(map[string][]DeclID)},
	}
	hashes := make(map[string]string, len(files))
	for _, f := range files {
		idx.fileOrder = append(idx.fileOrder, f.RelPath)
		hashes[f.RelPath] = f.Hash
	}
	slices.Sort(idx.fileOrder)
	hasSrcInit := slices.Contains(idx.fileOrder, "src/__init__.py")
	toMod := func(s string) string {
		if s == "__init__" {
			return ""
		}
		return strings.ReplaceAll(strings.TrimSuffix(s, "/__init__"), "/", ".")
	}
	for _, rel := range idx.fileOrder {
		trim := strings.TrimSuffix(rel, ".py")
		primary, alias := toMod(trim), ""
		if !hasSrcInit && strings.HasPrefix(trim, "src/") {
			primary, alias = toMod(strings.TrimPrefix(trim, "src/")), primary
		}
		idx.mods[rel] = &pyModInfo{mod: primary, isPkg: path.Base(rel) == "__init__.py", decls: make(map[string]DeclID)}
		if primary != "" {
			idx.modToFile[primary] = rel
		}
		if alias != "" && idx.modToFile[alias] == "" {
			idx.modToFile[alias] = rel
		}
	}
	for _, rel := range idx.fileOrder {
		idx.indexFileDecls(rel, hashes[rel], records[rel])
	}
	return idx
}

func (idx *pyIndex) indexFileDecls(rel, fileHash string, rec pyFileRecord) {
	initID := DeclID(rel + "#init:<init>")
	if rec.SyntaxError {
		idx.addDecl(Decl{ID: initID, File: rel, Language: "python", Kind: DeclInit, Name: "<init>", BodyHash: fileHash}, nil)
		return
	}
	idx.addDecl(Decl{
		ID: initID, File: rel, Language: "python", Kind: DeclInit, Name: "<init>",
		BodyHash: rec.Init.BodyHash, DynamicTargets: parseCallsDirectives(rec.Init.Comments),
	}, rec.Init.Strings)
	for _, drec := range rec.Decls {
		d := drec.Decl
		d.File, d.Language, d.DynamicTargets = rel, "python", parseCallsDirectives(drec.Comments)
		idx.addDecl(d, drec.Strings)
		idx.declRecs[d.ID] = drec
		if d.Receiver == "" {
			idx.mods[rel].decls[d.Name] = d.ID
		}
		idx.indexDeclMeta(rel, d, drec)
	}
}

func (idx *pyIndex) indexDeclMeta(rel string, d Decl, drec pyDeclRecord) {
	if d.Kind == DeclType {
		qual := strings.TrimPrefix(d.Receiver+"."+d.Name, ".")
		idx.classByKey[rel+":"+qual] = d.ID
		idx.classes[d.ID] = &pyClassInfo{file: rel, methods: make(map[string]DeclID), attrs: drec.SelfAttrTypes, attrVals: drec.SelfAttrVals}
		return
	}
	fixMap := &idx.mods[rel].fixtures
	if d.Receiver != "" {
		if clsID := idx.classByKey[rel+":"+d.Receiver]; clsID != "" {
			idx.classes[clsID].methods[d.Name] = d.ID
			fixMap = &idx.classes[clsID].fixtures
		}
	}
	if drec.IsFixture {
		if *fixMap == nil {
			*fixMap = make(map[string]pyFixture)
		}
		(*fixMap)[cmp.Or(drec.FixtureName, d.Name)] = pyFixture{id: d.ID, file: rel, autouse: drec.Autouse}
	}
}

func (idx *pyIndex) addDecl(d Decl, strs []string) {
	idx.decls[d.ID] = d
	idx.out.Decls = append(idx.out.Decls, d)
	for _, s := range strs {
		if s != "" {
			idx.out.StringRefs[s] = appendUniqueIDs(idx.out.StringRefs[s], []DeclID{d.ID})
		}
	}
}

func (idx *pyIndex) importMod(rel string, imp pyImport) string {
	if imp.Kind == "from" {
		return idx.resolveModPath(rel, imp.Level, imp.Module)
	}
	return imp.Module
}

func (idx *pyIndex) resolveModPath(fromFile string, level int, module string) string {
	if level <= 0 {
		return module
	}
	var parts []string
	if mi := idx.mods[fromFile]; mi != nil && mi.mod != "" {
		parts = strings.Split(mi.mod, ".")
		if !mi.isPkg && len(parts) > 0 {
			parts = parts[:len(parts)-1]
		}
	}
	if level-1 > len(parts) {
		return ""
	}
	parts = parts[:len(parts)-(level-1)]
	if module != "" {
		parts = append(parts, strings.Split(module, ".")...)
	}
	return strings.Join(parts, ".")
}

func (idx *pyIndex) hasLocalMod(mod string) bool {
	if mod == "" {
		return false
	}
	if idx.modToFile[mod] != "" {
		return true
	}
	for m := range idx.modToFile {
		if strings.HasPrefix(m, mod+".") {
			return true
		}
	}
	return false
}

func runPythonBatch(ctx context.Context, root string, missed []sourceFile, cache *diskCache, opts BuildOptions) (map[string]pyFileRecord, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRoot, err)
	}
	candidates := collectPythonCandidates(absRoot, os.Getenv("PATH"), os.Getenv("LOCALAPPDATA"), runtime.GOOS)
	if len(candidates) == 0 {
		return nil, fmt.Errorf("%w: no python3 interpreter in project venv, PATH, or LOCALAPPDATA", ErrInterpreterNotFound)
	}
	scriptPath, runDir, cleanup, err := preparePythonRunFiles(absRoot, missed, cache)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	return execPythonCandidates(ctx, absRoot, candidates, scriptPath, filepath.Join(runDir, "request.json"), filepath.Join(runDir, "response.json"), opts)
}

func preparePythonRunFiles(absRoot string, missed []sourceFile, cache *diskCache) (scriptPath, runDir string, cleanup func(), err error) {
	baseTmp, scanPath := "", ""
	if cache != nil && cache.dir != "" {
		if err = os.MkdirAll(cache.dir, 0700); err != nil {
			return "", "", nil, err
		}
		baseTmp = cache.dir
		if scriptPath, err = cache.publishTool("py-analyzer", ".py", pyAnalyzerScript); err != nil {
			return "", "", nil, err
		}
		if scanPath, err = cache.publishTool("py-scan", ".py", pyScanScript); err != nil {
			return "", "", nil, err
		}
	}
	runDir, err = os.MkdirTemp(baseTmp, "py-run-*")
	if err != nil {
		return "", "", nil, err
	}
	cleanup = func() { _ = os.RemoveAll(runDir) }
	if scriptPath == "" {
		scriptPath = filepath.Join(runDir, "py_analyzer.py")
		scanPath = filepath.Join(runDir, "py_scan.py")
		if err = fileio.WriteFile(scriptPath, pyAnalyzerScript, 0600); err != nil {
			cleanup()
			return "", "", nil, err
		}
		if err = fileio.WriteFile(scanPath, pyScanScript, 0600); err != nil {
			cleanup()
			return "", "", nil, err
		}
	}
	batchFiles, err := writePythonSnapshots(runDir, missed)
	if err != nil {
		cleanup()
		return "", "", nil, err
	}
	reqBytes, err := json.Marshal(pyBatchRequest{Root: absRoot, ScanPath: scanPath, Files: batchFiles})
	if err != nil {
		cleanup()
		return "", "", nil, err
	}
	if err = fileio.WriteFile(filepath.Join(runDir, "request.json"), reqBytes, 0600); err != nil {
		cleanup()
		return "", "", nil, err
	}
	return scriptPath, runDir, cleanup, nil
}

func writePythonSnapshots(runDir string, missed []sourceFile) ([]pyBatchFile, error) {
	out := make([]pyBatchFile, len(missed))
	snapDir := filepath.Join(runDir, "snap")
	madeDir := false
	for i, f := range missed {
		entry := pyBatchFile{RelPath: f.RelPath}
		if f.Bytes != nil {
			if !madeDir {
				if err := os.MkdirAll(snapDir, 0700); err != nil {
					return nil, err
				}
				madeDir = true
			}
			snapPath := filepath.Join(snapDir, fmt.Sprintf("%d.py", i))
			if err := fileio.WriteFile(snapPath, f.Bytes, 0600); err != nil {
				return nil, err
			}
			entry.InputPath = snapPath
		}
		out[i] = entry
	}
	return out, nil
}

func execPythonCandidates(ctx context.Context, root string, candidates []string, scriptPath, reqPath, respPath string, opts BuildOptions) (map[string]pyFileRecord, error) {
	gateOpts := gate.Options{IdleTimeout: opts.IdleTimeout, Clock: opts.Clock}
	for _, interp := range candidates {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		_ = os.Remove(respPath)
		res, err := gate.RunCommand(ctx, root, []string{interp, scriptPath, reqPath, respPath}, gateOpts)
		if err == nil {
			return readPythonBatchResponse(respPath)
		}
		if (ctx != nil && ctx.Err() != nil) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		if isUnusablePythonCandidate(res) {
			continue
		}
		return nil, fmt.Errorf("codegraph: python analyzer failed (%s): %w: %s", interp, err, strings.TrimSpace(string(res.Stderr)))
	}
	return nil, fmt.Errorf("%w: no usable python3 interpreter found", ErrInterpreterNotFound)
}

func readPythonBatchResponse(respPath string) (map[string]pyFileRecord, error) {
	data, err := fileio.ReadFile(respPath)
	if err != nil {
		return nil, fmt.Errorf("codegraph: read python analyzer response: %w", err)
	}
	var resp pyBatchResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("codegraph: decode python analyzer response: %w", err)
	}
	out := make(map[string]pyFileRecord, len(resp.Files))
	for _, rec := range resp.Files {
		out[rec.RelPath] = rec
	}
	return out, nil
}

func isUnusablePythonCandidate(res gate.CommandResult) bool {
	if res.ExitCode == -1 || res.ExitCode == 9009 {
		return true
	}
	stderr := string(res.Stderr)
	return strings.Contains(stderr, "Python was not found") || strings.Contains(stderr, "Microsoft Store")
}

// collectPythonCandidates orders Python 3 interpreter candidates as:
// 1) project .venv / venv, 2) non-WindowsApps-stub PATH entries,
// 3) %LOCALAPPDATA%\Python\bin\python.exe, 4) deferred PATH entries (e.g. WindowsApps aliases).
func collectPythonCandidates(root, pathEnv, localAppData, goos string) []string {
	var ordered, deferred []string
	seen := make(map[string]bool)
	add := func(dst *[]string, p string) {
		key := filepath.Clean(strings.TrimSpace(p))
		if key == "" || key == "." {
			return
		}
		if goos == "windows" {
			key = strings.ToLower(key)
		}
		if !seen[key] {
			seen[key] = true
			*dst = append(*dst, filepath.Clean(p))
		}
	}
	for _, cand := range venvPythonPaths(root, goos) {
		if candidateFileExists(cand) {
			add(&ordered, cand)
		}
	}
	names := []string{"python3", "python"}
	if goos == "windows" {
		names = []string{"python3.exe", "python.exe"}
	}
	for _, dir := range filepath.SplitList(pathEnv) {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		for _, name := range names {
			cand := filepath.Join(dir, name)
			if !candidateFileExists(cand) {
				continue
			}
			if isWindowsAppsZeroStub(cand) {
				add(&deferred, cand)
			} else {
				add(&ordered, cand)
			}
		}
	}
	if strings.TrimSpace(localAppData) != "" {
		for _, name := range []string{"python.exe", "python3.exe"} {
			if cand := filepath.Join(localAppData, "Python", "bin", name); candidateFileExists(cand) {
				add(&ordered, cand)
			}
		}
	}
	return append(ordered, deferred...)
}

func venvPythonPaths(root, goos string) []string {
	if root == "" {
		return nil
	}
	rels := []string{filepath.Join("bin", "python3"), filepath.Join("bin", "python"), filepath.Join("Scripts", "python.exe")}
	if goos == "windows" {
		rels = []string{filepath.Join("Scripts", "python.exe"), filepath.Join("Scripts", "python3.exe"), filepath.Join("bin", "python3"), filepath.Join("bin", "python")}
	}
	var out []string
	for _, venv := range []string{".venv", "venv"} {
		for _, rel := range rels {
			out = append(out, filepath.Join(root, venv, rel))
		}
	}
	return out
}

func candidateFileExists(p string) bool {
	info, err := os.Lstat(p)
	if err != nil || info.IsDir() {
		return false
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		target, serr := os.Stat(p)
		return serr == nil && !target.IsDir()
	}
	return true
}

func isWindowsAppsZeroStub(p string) bool {
	if !slices.ContainsFunc(strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }), func(seg string) bool {
		return strings.EqualFold(seg, "WindowsApps")
	}) {
		return false
	}
	if linfo, lerr := os.Lstat(p); lerr != nil || linfo.Size() == 0 || linfo.Mode()&fs.ModeIrregular != 0 {
		return true
	}
	sinfo, serr := os.Stat(p)
	return serr != nil || sinfo.Size() == 0
}
