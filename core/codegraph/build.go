package codegraph

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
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

type tsProjectInputCollector struct {
	ds           *discoveryState
	bound        depBoundary
	seen         map[string]int
	dirValid     map[string]bool
	scannedNM    map[string]bool
	walkedWSDirs map[string]bool
	inTS         map[string]bool
	files        []sourceFile
	links        []tsPlannedLink
	nmDirs       []string
}

// collectTSProjectInputs collects all boundary-allowed project files that TypeScript/CSS analysis
// may read for type/config/asset resolution (project TS/JS, non-lockfile JSON, and CSS files
// outside tsFiles) plus node_modules link plans, while tsFiles remains the declaration scope.
func collectTSProjectInputs(ctx context.Context, absRoot string, bound depBoundary, spec SourceSpec, tsFiles []sourceFile) ([]sourceFile, []tsPlannedLink, []string, error) {
	_, explicit, err := normalizeRoots(spec.Roots)
	if err != nil {
		return nil, nil, nil, err
	}
	inTS := make(map[string]bool, len(tsFiles))
	for _, f := range tsFiles {
		inTS[cleanSlashPath(f.RelPath)] = true
	}
	col := &tsProjectInputCollector{
		ds: &discoveryState{
			absRoot: absRoot, realRoot: bound.realRoot, spec: spec, explicitRoots: explicit,
			excludeHasNegate: slices.ContainsFunc(spec.Exclude, func(p string) bool { return strings.HasPrefix(strings.TrimSpace(p), "!") }),
		},
		bound:        bound,
		seen:         make(map[string]int),
		dirValid:     map[string]bool{".": true},
		scannedNM:    make(map[string]bool),
		walkedWSDirs: make(map[string]bool),
		inTS:         inTS,
	}
	if err := col.walkProjectDir(ctx, "."); err != nil {
		return nil, nil, nil, err
	}
	slices.SortFunc(col.files, func(a, b sourceFile) int { return cmp.Compare(a.RelPath, b.RelPath) })
	slices.SortFunc(col.links, func(a, b tsPlannedLink) int { return cmp.Compare(a.DstRel, b.DstRel) })
	slices.Sort(col.nmDirs)
	return col.files, col.links, col.nmDirs, nil
}

func (c *tsProjectInputCollector) walkProjectDir(ctx context.Context, startRel string) error {
	absStart, ok, err := c.validateProjectDir(startRel)
	if err != nil || !ok {
		return err
	}
	return filepath.WalkDir(absStart, func(full string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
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
			if rel != startRel && c.isPrunedProjectDir(rel, d.Name(), d.Type()) {
				return filepath.SkipDir
			}
			return c.scanNodeModulesInDir(ctx, rel)
		}
		return c.considerProjectFile(rel)
	})
}

func (c *tsProjectInputCollector) considerProjectFile(rel string) error {
	rel = cleanSlashPath(rel)
	if c.inTS[rel] || !isTSAnalysisInputFile(rel) {
		return nil
	}
	if len(c.ds.spec.Exclude) > 0 && isExcludedPath(c.ds.spec.Exclude, rel) {
		return nil
	}
	_, _, err := c.admitProjectFile(rel)
	return err
}

func (c *tsProjectInputCollector) isPrunedProjectDir(rel, name string, mode fs.FileMode) bool {
	if rel == "." {
		return false
	}
	if isLinkMode(mode) || alwaysExcludedDirs[strings.ToLower(name)] || hasAlwaysExcludedSegment(rel) {
		return true
	}
	if defaultExcludedDirs[name] && !c.ds.explicitRoots[rel] {
		return true
	}
	return !c.ds.excludeHasNegate && len(c.ds.spec.Exclude) > 0 && isExcludedPath(c.ds.spec.Exclude, rel)
}

func (c *tsProjectInputCollector) scanNodeModulesInDir(ctx context.Context, relDir string) error {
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
	if !isRealDir(nmSrc) && !c.bound.isPreparedLink(nmRel) {
		return nil
	}
	dirLinks, foundWS, hasForb := inspectNodeModulesDir(c.bound, nmSrc, nmRel, true)
	c.links = append(c.links, dirLinks...)
	if hasForb && len(dirLinks) == 0 {
		c.nmDirs = append(c.nmDirs, nmRel)
	}
	for _, wd := range foundWS {
		if err := c.walkWorkspaceIfNeeded(ctx, wd); err != nil {
			return err
		}
	}
	return nil
}

func (c *tsProjectInputCollector) walkWorkspaceIfNeeded(ctx context.Context, wd string) error {
	wd = cleanSlashPath(wd)
	if wd == "" || wd == "." || c.walkedWSDirs[wd] {
		return nil
	}
	c.walkedWSDirs[wd] = true
	return c.walkProjectDir(ctx, wd)
}

// validateProjectDir enforces the directory boundary (no .git/.theora segments, no directory
// symlinks/junctions, and every segment must be an actual directory inside absRoot).
func (c *tsProjectInputCollector) validateProjectDir(relDir string) (string, bool, error) {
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

func (c *tsProjectInputCollector) checkProjectDirSegment(prefix, seg, curPath string) (bool, error) {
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

// admitProjectFile is the single boundary-checked file reader for auxiliary TS dependency files.
func (c *tsProjectInputCollector) admitProjectFile(rel string) (sourceFile, bool, error) {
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

func (c *tsProjectInputCollector) isAllowedProjectFile(full string) (bool, error) {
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

func isTSAnalysisInputFile(rel string) bool {
	return strings.EqualFold(path.Ext(rel), ".css") || classifySourceFile(rel) == "ts" || classifySourceFile(rel) == "json"
}

func inspectNodeModulesDir(bound depBoundary, dirPath, dirRel string, topLevel bool) ([]tsPlannedLink, []string, bool) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, nil, false
	}
	var perPkg []tsPlannedLink
	var wsDirs []string
	hasForbidden := false
	for _, e := range entries {
		pkgPath, pkgRel := filepath.Join(dirPath, e.Name()), dirRel+"/"+e.Name()
		if topLevel && strings.HasPrefix(e.Name(), "@") && !isLinkMode(e.Type()) && e.IsDir() {
			subLinks, subWS, subForb := inspectNodeModulesDir(bound, pkgPath, pkgRel, false)
			perPkg, wsDirs, hasForbidden = append(perPkg, subLinks...), append(wsDirs, subWS...), hasForbidden || subForb
			continue
		}
		link, ws, ok, forb := classifyNodeModulesEntry(bound, pkgPath, pkgRel)
		hasForbidden = hasForbidden || forb
		if ok {
			perPkg = append(perPkg, link)
			if ws != "" {
				wsDirs = append(wsDirs, ws)
			}
		}
	}
	if topLevel && len(wsDirs) == 0 && !hasForbidden {
		resolved := dirPath
		if r, err := resolveLinkTarget(dirPath); err == nil {
			resolved = r
		}
		return []tsPlannedLink{{DstRel: dirRel, ExternalSrc: resolved}}, nil, false
	}
	return perPkg, wsDirs, hasForbidden
}

func classifyNodeModulesEntry(bound depBoundary, absEntry, dstRel string) (tsPlannedLink, string, bool, bool) {
	resolved, err := resolveLinkTarget(absEntry)
	if err != nil {
		return tsPlannedLink{}, "", false, false
	}
	if bound.forbidden(resolved) {
		return tsPlannedLink{}, "", false, true
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return tsPlannedLink{}, "", false, false
	}
	if relTarget, ok := localWorkspaceRel(bound.realRoot, resolved); ok {
		return tsPlannedLink{DstRel: dstRel, WorkspaceRel: relTarget}, relTarget, true, false
	}
	return tsPlannedLink{DstRel: dstRel, ExternalSrc: resolved}, "", true, false
}

func isForbiddenProjectPath(realRoot, resolved string) bool {
	rel, err := filepath.Rel(realRoot, resolved)
	if err != nil || !filepath.IsLocal(rel) {
		return false
	}
	return hasForbiddenRelSegment(filepath.ToSlash(rel))
}

func hasForbiddenRelSegment(rel string) bool {
	return slices.ContainsFunc(strings.Split(rel, "/"), func(seg string) bool {
		return alwaysExcludedDirs[strings.ToLower(seg)]
	})
}

func resolvesIntoForbiddenProjectPath(bound depBoundary, p string) bool {
	for cur, prev := filepath.Clean(p), ""; p != "" && cur != prev; prev, cur = cur, filepath.Dir(cur) {
		if bound.forbidden(cur) {
			return true
		}
		if resolved, err := resolveLinkTarget(cur); err == nil {
			return bound.forbidden(resolved)
		}
	}
	return false
}

func localWorkspaceRel(realRoot, resolved string) (string, bool) {
	if !isAllowedResolvedPath(realRoot, resolved) || isForbiddenProjectPath(realRoot, resolved) {
		return "", false
	}
	relOS, err := filepath.Rel(realRoot, resolved)
	if err != nil {
		return "", false
	}
	rel := filepath.ToSlash(relOS)
	return rel, rel != "." && !slices.Contains(strings.Split(rel, "/"), "node_modules")
}

func resolveLinkTarget(p string) (string, error) {
	resolved, err := resolveLinkTargetDepth(filepath.Clean(p), 0)
	if err != nil {
		return "", err
	}
	if eval, eerr := filepath.EvalSymlinks(resolved); eerr == nil {
		return eval, nil
	}
	return resolved, nil
}

func resolveLinkTargetDepth(cur string, depth int) (string, error) {
	if depth > 16 {
		return filepath.EvalSymlinks(cur)
	}
	if parent := filepath.Dir(cur); parent != cur {
		rp, err := resolveLinkTargetDepth(parent, depth)
		if err != nil {
			return "", err
		}
		cur = filepath.Join(rp, filepath.Base(cur))
	}
	info, err := os.Lstat(cur)
	if err != nil || !isLinkMode(info.Mode()) {
		return cur, err
	}
	target, err := os.Readlink(cur)
	if err != nil {
		return filepath.EvalSymlinks(cur)
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(cur), target)
	}
	return resolveLinkTargetDepth(filepath.Clean(target), depth+1)
}

func digestObservedExtDeps(observed []tsObservedDep) ([]tsDepProbe, string) {
	if len(observed) == 0 {
		return nil, ""
	}
	hasFileOp := make(map[string]bool)
	for _, d := range observed {
		if d.Op == "file" {
			hasFileOp[d.RelPath+"\x00"+d.AbsPath] = true
		}
	}
	filtered := make([]tsObservedDep, 0, len(observed))
	for _, d := range observed {
		if d.Op == "stat_file" && hasFileOp[d.RelPath+"\x00"+d.AbsPath] {
			continue
		}
		filtered = append(filtered, d)
	}
	slices.SortFunc(filtered, func(a, b tsObservedDep) int {
		return cmp.Or(cmp.Compare(a.RelPath, b.RelPath), cmp.Compare(a.AbsPath, b.AbsPath), cmp.Compare(a.Op, b.Op))
	})
	probes := make([]tsDepProbe, 0, len(filtered))
	parts := make([][]byte, 0, len(filtered)*4)
	for _, d := range filtered {
		probes = append(probes, tsDepProbe{RelPath: d.RelPath, AbsPath: d.AbsPath, Op: d.Op})
		parts = append(parts, []byte(d.RelPath), []byte(d.AbsPath), []byte(d.Op), []byte(d.Value))
	}
	return probes, sha256Hex(parts...)
}

func evalTSExtProbes(absRoot string, bound depBoundary, probes []tsDepProbe) string {
	if len(probes) == 0 {
		return ""
	}
	parts := make([][]byte, 0, len(probes)*4)
	for _, pr := range probes {
		val := evalSingleExtProbe(absRoot, bound, pr)
		parts = append(parts, []byte(pr.RelPath), []byte(pr.AbsPath), []byte(pr.Op), []byte(val))
	}
	return sha256Hex(parts...)
}

func evalSingleExtProbe(absRoot string, bound depBoundary, pr tsDepProbe) string {
	target, ok := resolveProbeDiskPath(absRoot, bound, pr)
	if !ok {
		if pr.Op == "missing" {
			return "missing"
		}
		return ""
	}
	switch pr.Op {
	case "missing", "dir", "stat_file":
		return evalStatExtProbe(target, pr.Op)
	case "file":
		if data, err := fileio.ReadFile(target); err == nil {
			return sha256Hex(data)
		}
	case "readdir":
		return hashReaddirNames(bound, target)
	case "realpath":
		if resolved, err := resolveLinkTarget(target); err == nil && !bound.forbidden(resolved) {
			return normalizeRealpathTarget(bound.realRoot, resolved)
		}
	}
	return ""
}

func evalStatExtProbe(target, op string) string {
	info, err := os.Stat(target)
	if op == "missing" {
		if os.IsNotExist(err) {
			return "missing"
		}
		return "present"
	}
	if err != nil {
		return ""
	}
	if op == "dir" && info.IsDir() {
		return "dir"
	}
	if op == "stat_file" && info.Mode().IsRegular() {
		return "file"
	}
	return ""
}

func resolveProbeDiskPath(absRoot string, bound depBoundary, pr tsDepProbe) (string, bool) {
	if pr.RelPath == "" {
		return pr.AbsPath, pr.AbsPath != "" && !resolvesIntoForbiddenProjectPath(bound, pr.AbsPath)
	}
	rel := cleanSlashPath(pr.RelPath)
	if isInvalidRelFile(rel) || hasForbiddenRelSegment(rel) {
		return "", false
	}
	segs := strings.Split(rel, "/")
	nmIdx := slices.IndexFunc(segs, func(s string) bool { return strings.EqualFold(s, "node_modules") })
	if nmIdx < 0 || !validateRelRealDirs(absRoot, bound, segs[:nmIdx+1]) {
		return "", false
	}
	full := filepath.Join(absRoot, filepath.FromSlash(rel))
	if resolvesIntoForbiddenProjectPath(bound, full) {
		return "", false
	}
	return full, true
}

// validateRelRealDirs requires real directories, except a verified prepared link.
func validateRelRealDirs(absRoot string, bound depBoundary, segs []string) bool {
	cur := absRoot
	for i, seg := range segs {
		if seg == "" || seg == "." || seg == ".." || alwaysExcludedDirs[strings.ToLower(seg)] {
			return false
		}
		cur = filepath.Join(cur, seg)
		if !isRealDir(cur) && !bound.isPreparedLink(strings.Join(segs[:i+1], "/")) {
			return false
		}
	}
	return true
}

func hashReaddirNames(bound depBoundary, dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if resolvesIntoForbiddenProjectPath(bound, filepath.Join(dir, e.Name())) {
			continue
		}
		names = append(names, e.Name())
	}
	slices.Sort(names)
	return sha256Hex([]byte(strings.Join(names, "\x00")))
}

func normalizeRealpathTarget(realRoot, resolved string) string {
	norm := func(p string) string {
		s := cmp.Or(strings.TrimRight(filepath.ToSlash(filepath.Clean(p)), "/"), "/")
		if runtime.GOOS == "windows" {
			return strings.ToLower(s)
		}
		return s
	}
	rC, tC := norm(realRoot), norm(resolved)
	if tC == rC || strings.HasPrefix(tC, rC+"/") {
		return "rel:" + strings.TrimPrefix(tC[len(rC):], "/")
	}
	return "abs:" + tC
}

func isRealDir(p string) bool {
	info, err := os.Lstat(p)
	return err == nil && !isLinkMode(info.Mode()) && info.IsDir()
}

func isInvalidRelFile(rel string) bool {
	return rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.Contains(path.Clean(rel), "/../")
}
