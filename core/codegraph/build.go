package codegraph

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

const jsonCacheVersion = "json-v1"

type jsonCacheEntry struct {
	RelPath string            `json:"rel_path"`
	Keys    map[string]string `json:"keys,omitempty"`
}

// Build analyzes Go, TypeScript/JavaScript, Python, and key-value JSON files under root,
// using SHA-256 content-addressed caches under cacheDir, and returns the assembled Graph.
func Build(ctx context.Context, root, cacheDir string, spec SourceSpec, opts BuildOptions) (*Graph, error) {
	return buildWithDist(ctx, root, cacheDir, spec, opts, embeddedTSDist)
}

func buildWithDist(ctx context.Context, root, cacheDir string, spec SourceSpec, opts BuildOptions, tsDist fs.FS) (*Graph, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	goFiles, tsFiles, pyFiles, jsonFiles, err := discoverFiles(root, spec)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	absCacheDir, err := resolveCacheDir(cacheDir)
	if err != nil {
		return nil, err
	}
	cache := newDiskCache(absCacheDir)
	jsonKeys, jsonHits, err := loadJSONKeys(ctx, jsonFiles, cache)
	if err != nil {
		return nil, err
	}
	goOut, err := analyzeGo(ctx, root, goFiles, cache)
	if err != nil {
		return nil, err
	}
	tsOut, err := analyzeTSWithDist(ctx, root, spec, tsFiles, cache, opts, tsDist)
	if err != nil {
		return nil, err
	}
	pyOut, err := analyzePython(ctx, root, pyFiles, cache, opts)
	if err != nil {
		return nil, err
	}
	totalFiles := len(goFiles) + len(tsFiles) + len(pyFiles) + len(jsonFiles)
	return assembleGraph(ctx, totalFiles, jsonKeys, jsonHits, opts.Resolver, goOut, tsOut, pyOut)
}

func resolveCacheDir(cacheDir string) (string, error) {
	trimmed := strings.TrimSpace(cacheDir)
	if trimmed == "" {
		return "", nil
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("codegraph: resolve cache directory %q: %w", cacheDir, err)
	}
	return abs, nil
}

func loadJSONKeys(ctx context.Context, files []sourceFile, cache *diskCache) (map[string]map[string]string, int, error) {
	if len(files) == 0 {
		return nil, 0, nil
	}
	result, hits := make(map[string]map[string]string), 0
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		key := sha256Hex([]byte(jsonCacheVersion), []byte(f.RelPath), []byte(f.Hash))
		var entry jsonCacheEntry
		if cache != nil && cache.readJSON("json", key, &entry) && entry.RelPath == f.RelPath {
			hits++
			if len(entry.Keys) > 0 {
				result[f.RelPath] = entry.Keys
			}
			continue
		}
		keys := parseJSONKeys(f.Bytes)
		if cache != nil {
			if err := cache.writeJSON("json", key, jsonCacheEntry{RelPath: f.RelPath, Keys: keys}); err != nil {
				return nil, 0, err
			}
		}
		if len(keys) > 0 {
			result[f.RelPath] = keys
		}
	}
	return result, hits, nil
}

type tsContextCollector struct {
	ds             *discoveryState
	seen           map[string]int
	dirValid       map[string]bool
	scannedDirs    map[string]bool
	scannedNM      map[string]bool
	walkedWSDirs   map[string]bool
	visitedExtends map[string]bool
	queuedDirs     map[string]bool
	inTS           map[string]bool
	pendingDirs    []string
	extendsQueue   []sourceFile
	files          []sourceFile
	links          []tsPlannedLink
}

// collectTSDependencyClosure computes the closed set of non-root dependency files (project CSS,
// ancestor web-root/tsconfig markers, transitive relative and workspace-package tsconfig extends,
// and local workspace package files) and node_modules link specs needed for snapshot TS analysis.
func collectTSDependencyClosure(ctx context.Context, absRoot, realRoot string, spec SourceSpec, tsFiles []sourceFile) ([]sourceFile, []tsPlannedLink, error) {
	_, explicit, err := normalizeRoots(spec.Roots)
	if err != nil {
		return nil, nil, err
	}
	inTS := make(map[string]bool, len(tsFiles))
	for _, f := range tsFiles {
		inTS[cleanSlashPath(f.RelPath)] = true
	}
	col := &tsContextCollector{
		ds: &discoveryState{
			absRoot: absRoot, realRoot: realRoot, spec: spec, explicitRoots: explicit,
			excludeHasNegate: slices.ContainsFunc(spec.Exclude, func(p string) bool { return strings.HasPrefix(strings.TrimSpace(p), "!") }),
		},
		seen: make(map[string]int), dirValid: map[string]bool{".": true},
		scannedDirs: make(map[string]bool), scannedNM: make(map[string]bool),
		walkedWSDirs: make(map[string]bool), visitedExtends: make(map[string]bool),
		queuedDirs: make(map[string]bool), inTS: inTS,
	}
	col.enqueueDir(".")
	for _, f := range tsFiles {
		col.enqueueDir(path.Dir(cleanSlashPath(f.RelPath)))
	}
	if err := col.walkProjectCSS(ctx); err != nil {
		return nil, nil, err
	}
	// host.mjs checks web/node_modules/typescript/lib; probe only web/node_modules when web is a real directory.
	if err := col.scanNodeModulesInDir(ctx, "web"); err != nil {
		return nil, nil, err
	}
	if err := col.runClosure(ctx); err != nil {
		return nil, nil, err
	}
	slices.SortFunc(col.files, func(a, b sourceFile) int { return cmp.Compare(a.RelPath, b.RelPath) })
	slices.SortFunc(col.links, func(a, b tsPlannedLink) int { return cmp.Compare(a.DstRel, b.DstRel) })
	return col.files, col.links, nil
}

func (c *tsContextCollector) enqueueDir(dir string) {
	dir = cmp.Or(cleanSlashPath(dir), ".")
	if !c.queuedDirs[dir] {
		c.queuedDirs[dir] = true
		c.pendingDirs = append(c.pendingDirs, dir)
	}
}

func (c *tsContextCollector) runClosure(ctx context.Context) error {
	for len(c.pendingDirs) > 0 || len(c.extendsQueue) > 0 {
		if err := checkContext(ctx); err != nil {
			return err
		}
		if len(c.pendingDirs) > 0 {
			dir := c.pendingDirs[0]
			c.pendingDirs = c.pendingDirs[1:]
			if err := c.processDirAndAncestors(ctx, dir); err != nil {
				return err
			}
			continue
		}
		cur := c.extendsQueue[0]
		c.extendsQueue = c.extendsQueue[1:]
		if err := c.processTSConfigExtends(ctx, cur); err != nil {
			return err
		}
	}
	return nil
}

// validateProjectDir enforces the directory boundary (no .git/.theora segments, no directory
// symlinks/junctions, and every segment must be an actual directory inside absRoot).
func (c *tsContextCollector) validateProjectDir(relDir string) (string, bool, error) {
	relDir = cleanSlashPath(relDir)
	if relDir == "" || relDir == "." {
		return c.ds.absRoot, true, nil
	}
	if relDir == ".." || strings.HasPrefix(relDir, "../") {
		return "", false, nil
	}
	if valid, cached := c.dirValid[relDir]; cached {
		if !valid {
			return "", false, nil
		}
		return filepath.Join(c.ds.absRoot, filepath.FromSlash(relDir)), true, nil
	}
	segs := strings.Split(relDir, "/")
	curPath := c.ds.absRoot
	for i, seg := range segs {
		prefix := strings.Join(segs[:i+1], "/")
		curPath = filepath.Join(curPath, seg)
		ok, err := c.checkProjectDirSegment(prefix, seg, curPath)
		if err != nil || !ok {
			if err == nil {
				c.dirValid[relDir] = false
			}
			return "", false, err
		}
	}
	return curPath, true, nil
}

func (c *tsContextCollector) checkProjectDirSegment(prefix, seg, curPath string) (bool, error) {
	if valid, cached := c.dirValid[prefix]; cached {
		return valid, nil
	}
	if seg == "" || seg == "." || seg == ".." || alwaysExcludedDirs[strings.ToLower(seg)] {
		c.dirValid[prefix] = false
		return false, nil
	}
	info, err := os.Lstat(curPath)
	if err != nil {
		if os.IsNotExist(err) {
			c.dirValid[prefix] = false
			return false, nil
		}
		return false, err
	}
	ok := !isLinkMode(info.Mode()) && info.IsDir()
	c.dirValid[prefix] = ok
	return ok, nil
}

// walkProjectCSS collects all repository CSS files (outside .git/.theora/default excluded dirs
// and directory symlinks) so snapshot CSS @import resolution never depends on JS/TS regex lexing.
func (c *tsContextCollector) walkProjectCSS(ctx context.Context) error {
	return filepath.WalkDir(c.ds.absRoot, func(full string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := checkContext(ctx); err != nil {
			return err
		}
		relOS, err := filepath.Rel(c.ds.absRoot, full)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(relOS)
		if d.IsDir() {
			if c.isPrunedProjectDir(rel, d.Name(), d.Type()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(path.Ext(rel), ".css") {
			return nil
		}
		if _, ok, err := c.admitProjectFile(rel); err != nil || !ok {
			return err
		}
		c.enqueueDir(path.Dir(rel))
		return nil
	})
}

func (c *tsContextCollector) isPrunedProjectDir(rel, name string, mode fs.FileMode) bool {
	if rel == "." {
		return false
	}
	if isLinkMode(mode) || alwaysExcludedDirs[strings.ToLower(name)] || hasAlwaysExcludedSegment(rel) {
		return true
	}
	return defaultExcludedDirs[name] && !c.ds.explicitRoots[rel]
}

func (c *tsContextCollector) processDirAndAncestors(ctx context.Context, startDir string) error {
	for dir := startDir; dir != ""; {
		if c.scannedDirs[dir] {
			break
		}
		c.scannedDirs[dir] = true
		if err := checkContext(ctx); err != nil {
			return err
		}
		if err := c.scanValidatedDir(ctx, dir); err != nil {
			return err
		}
		if dir == "." {
			break
		}
		dir = path.Dir(dir)
	}
	return nil
}

func (c *tsContextCollector) scanValidatedDir(ctx context.Context, dir string) error {
	absDir, ok, err := c.validateProjectDir(dir)
	if err != nil || !ok {
		return err
	}
	if err := c.scanDirConfigs(dir, absDir); err != nil {
		return err
	}
	return c.scanNodeModulesInDir(ctx, dir)
}

func (c *tsContextCollector) scanDirConfigs(relDir, absDir string) error {
	entries, err := os.ReadDir(absDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !isTSConfigOrMarker(e.Name()) {
			continue
		}
		rel := e.Name()
		if relDir != "." {
			rel = relDir + "/" + rel
		}
		if err := c.recordContextFile(rel); err != nil {
			return err
		}
	}
	return nil
}

func (c *tsContextCollector) recordContextFile(rel string) error {
	rel = cleanSlashPath(rel)
	if c.inTS[rel] {
		return nil
	}
	sf, ok, err := c.admitProjectFile(rel)
	if err != nil || !ok {
		return err
	}
	if isTSConfigName(path.Base(rel)) && !c.visitedExtends[rel] {
		c.extendsQueue = append(c.extendsQueue, sf)
	}
	return nil
}

func (c *tsContextCollector) scanNodeModulesInDir(ctx context.Context, relDir string) error {
	relDir = cmp.Or(cleanSlashPath(relDir), ".")
	if c.scannedNM[relDir] {
		return nil
	}
	c.scannedNM[relDir] = true
	absDir, ok, err := c.validateProjectDir(relDir)
	if err != nil || !ok {
		return err
	}
	nmRel, nmSrc := "node_modules", filepath.Join(absDir, "node_modules")
	if relDir != "." {
		nmRel = relDir + "/node_modules"
	}
	if linfo, lerr := os.Lstat(nmSrc); lerr != nil || isLinkMode(linfo.Mode()) || !linfo.IsDir() {
		return nil
	}
	dirLinks, foundWS, _ := inspectNodeModulesDir(c.ds.realRoot, nmSrc, nmRel, true)
	c.links = append(c.links, dirLinks...)
	for _, wd := range foundWS {
		if err := c.walkWorkspaceIfNeeded(ctx, wd); err != nil {
			return err
		}
	}
	return nil
}

func (c *tsContextCollector) walkWorkspaceIfNeeded(ctx context.Context, wd string) error {
	wd = cleanSlashPath(wd)
	if wd == "" || wd == "." || c.walkedWSDirs[wd] {
		return nil
	}
	c.walkedWSDirs[wd] = true
	absWD, ok, err := c.validateProjectDir(wd)
	if err != nil || !ok {
		return err
	}
	if err := filepath.WalkDir(absWD, func(full string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if err := checkContext(ctx); err != nil {
			return err
		}
		return c.visitWorkspaceEntry(wd, full, d)
	}); err != nil {
		return err
	}
	c.enqueueDir(wd)
	return nil
}

func (c *tsContextCollector) visitWorkspaceEntry(wd, full string, d fs.DirEntry) error {
	relOS, err := filepath.Rel(c.ds.absRoot, full)
	if err != nil {
		return err
	}
	rel := filepath.ToSlash(relOS)
	if d.IsDir() {
		if rel != wd && (isLinkMode(d.Type()) || alwaysExcludedDirs[strings.ToLower(d.Name())] || defaultExcludedDirs[d.Name()]) {
			return filepath.SkipDir
		}
		c.enqueueDir(rel)
		return nil
	}
	if kind := classifySourceFile(rel); !isTSContextFile(rel) && kind != "ts" && kind != "json" {
		return nil
	}
	return c.recordContextFile(rel)
}

func (c *tsContextCollector) processTSConfigExtends(ctx context.Context, cur sourceFile) error {
	if c.visitedExtends[cur.RelPath] {
		return nil
	}
	c.visitedExtends[cur.RelPath] = true
	for _, ext := range parseTSConfigExtends(cur.Bytes) {
		targets, err := c.resolveExtendedConfig(ctx, cur.RelPath, ext)
		if err != nil {
			return err
		}
		for _, next := range targets {
			c.enqueueDir(path.Dir(next.RelPath))
			if !c.visitedExtends[next.RelPath] {
				c.extendsQueue = append(c.extendsQueue, next)
			}
		}
	}
	return nil
}

func (c *tsContextCollector) resolveExtendedConfig(ctx context.Context, ownerRel, ext string) ([]sourceFile, error) {
	if ext == "" {
		return nil, nil
	}
	if !strings.HasPrefix(ext, ".") && !strings.HasPrefix(ext, "/") {
		return c.resolveBareExtendedConfig(ctx, ownerRel, ext)
	}
	cleanSpec := strings.ReplaceAll(strings.TrimSpace(ext), `\`, "/")
	joined := path.Clean(path.Join(path.Dir(ownerRel), cleanSpec))
	if strings.HasPrefix(cleanSpec, "/") {
		joined = path.Clean(strings.TrimPrefix(cleanSpec, "/"))
	}
	if joined = strings.TrimPrefix(joined, "./"); isInvalidRelFile(joined) {
		return nil, nil
	}
	return c.admitTSConfigSlice(joined)
}

func (c *tsContextCollector) resolveBareExtendedConfig(ctx context.Context, ownerRel, ext string) ([]sourceFile, error) {
	pkgName, subPath := splitBarePkgSpec(ext)
	if pkgName == "" {
		return nil, nil
	}
	for dir := path.Dir(ownerRel); dir != ""; {
		if relTarget, ok := c.lookupBareWorkspaceTarget(dir, pkgName); ok {
			if err := c.walkWorkspaceIfNeeded(ctx, relTarget); err != nil {
				return nil, err
			}
			if files, err := c.admitWorkspaceConfig(relTarget, subPath); err != nil || len(files) > 0 {
				return files, err
			}
		}
		if dir == "." {
			break
		}
		dir = path.Dir(dir)
	}
	return nil, nil
}

func (c *tsContextCollector) lookupBareWorkspaceTarget(relDir, pkgName string) (string, bool) {
	absDir, ok, err := c.validateProjectDir(relDir)
	if err != nil || !ok {
		return "", false
	}
	nmDir := filepath.Join(absDir, "node_modules")
	if !isRealDir(nmDir) {
		return "", false
	}
	if strings.HasPrefix(pkgName, "@") && !isRealDir(filepath.Join(nmDir, strings.SplitN(pkgName, "/", 2)[0])) {
		return "", false
	}
	resolved, err := resolveLinkTarget(filepath.Join(nmDir, filepath.FromSlash(pkgName)))
	if err != nil {
		return "", false
	}
	relTarget, ok := localWorkspaceRel(c.ds.realRoot, resolved)
	if !ok {
		return "", false
	}
	_, valid, verr := c.validateProjectDir(relTarget)
	return relTarget, verr == nil && valid
}

// admitWorkspaceConfig matches TypeScript's nodeNextJsonConfigResolver lookup order:
// package.json exports -> (subpath file) or (package.json tsconfig field -> tsconfig.json).
func (c *tsContextCollector) admitWorkspaceConfig(relTarget, subPath string) ([]sourceFile, error) {
	pkgFile, hasPkg, err := c.admitProjectFile(relTarget + "/package.json")
	if err != nil {
		return nil, err
	}
	var pkg struct {
		Exports  json.RawMessage `json:"exports"`
		TSConfig string          `json:"tsconfig"`
	}
	if hasPkg {
		_ = json.Unmarshal(pkgFile.Bytes, &pkg)
	}
	if len(pkg.Exports) > 0 {
		if matched, err := c.admitExportConfigTargets(relTarget, pkg.Exports, subPath); err != nil || len(matched) > 0 {
			return matched, err
		}
	}
	if subPath != "" {
		return c.admitTSConfigSlice(relTarget + "/" + subPath)
	}
	if tsCfg := strings.TrimSpace(pkg.TSConfig); tsCfg != "" {
		if matched, err := c.admitTSConfigSlice(path.Clean(path.Join(relTarget, tsCfg))); err != nil || len(matched) > 0 {
			return matched, err
		}
	}
	return c.admitTSConfigSlice(relTarget + "/tsconfig.json")
}

func (c *tsContextCollector) admitExportConfigTargets(relTarget string, rawExports json.RawMessage, subPath string) ([]sourceFile, error) {
	var out []sourceFile
	seen := make(map[string]bool)
	for _, target := range resolvePackageExports(rawExports, subPath) {
		joined := cleanSlashPath(path.Join(relTarget, target))
		if joined == "" || (joined != relTarget && !strings.HasPrefix(joined, relTarget+"/")) {
			continue
		}
		sf, ok, err := c.admitTSConfigCandidates(joined)
		if err != nil {
			return nil, err
		}
		if ok && !seen[sf.RelPath] {
			seen[sf.RelPath] = true
			out = append(out, sf)
		}
	}
	return out, nil
}

func (c *tsContextCollector) admitTSConfigSlice(base string) ([]sourceFile, error) {
	sf, ok, err := c.admitTSConfigCandidates(base)
	if err != nil || !ok {
		return nil, err
	}
	return []sourceFile{sf}, nil
}

func (c *tsContextCollector) admitTSConfigCandidates(base string) (sourceFile, bool, error) {
	for _, cand := range []string{base, base + ".json", base + "/tsconfig.json"} {
		sf, ok, err := c.admitProjectFile(cand)
		if err != nil || ok {
			return sf, ok, err
		}
	}
	return sourceFile{}, false, nil
}

// admitProjectFile is the single boundary-checked file reader for auxiliary TS dependency files.
func (c *tsContextCollector) admitProjectFile(rel string) (sourceFile, bool, error) {
	rel = cleanSlashPath(rel)
	if isInvalidRelFile(rel) || hasAlwaysExcludedSegment(rel) {
		return sourceFile{}, false, nil
	}
	if idx, exists := c.seen[rel]; exists {
		return c.files[idx], true, nil
	}
	if _, ok, err := c.validateProjectDir(path.Dir(rel)); err != nil || !ok {
		return sourceFile{}, false, err
	}
	full := filepath.Join(c.ds.absRoot, filepath.FromSlash(rel))
	if ok, err := c.isAllowedProjectFile(full); err != nil || !ok {
		return sourceFile{}, false, err
	}
	data, err := fileio.ReadFile(full)
	if err != nil {
		return sourceFile{}, false, err
	}
	sf := sourceFile{RelPath: rel, Hash: sha256Hex(data), Bytes: data}
	c.seen[rel] = len(c.files)
	c.files = append(c.files, sf)
	return sf, true, nil
}

func (c *tsContextCollector) isAllowedProjectFile(full string) (bool, error) {
	linfo, err := os.Lstat(full)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if !isLinkMode(linfo.Mode()) {
		return linfo.Mode().IsRegular(), nil
	}
	resolved, rerr := resolveLinkTarget(full)
	if rerr != nil {
		return false, nil
	}
	info, serr := os.Stat(resolved)
	return serr == nil && info.Mode().IsRegular() && isAllowedResolvedPath(c.ds.realRoot, resolved) && !isForbiddenProjectPath(c.ds.realRoot, resolved), nil
}
