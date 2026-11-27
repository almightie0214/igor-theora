package codegraph

import (
	"bytes"
	"cmp"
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

const maxBraceExpansions = 1024

var alwaysExcludedDirs = map[string]bool{
	".git":    true,
	".theora": true,
}

var defaultExcludedDirs = map[string]bool{
	"node_modules":      true,
	"vendor":            true,
	".venv":             true,
	"venv":              true,
	"__pycache__":       true,
	"dist":              true,
	"build":             true,
	"target":            true,
	"test-results":      true,
	"playwright-report": true,
	".pytest_cache":     true,
	".mypy_cache":       true,
	".ruff_cache":       true,
	".next":             true,
	"coverage":          true,
}

func cleanSlashPath(raw string) string {
	s := strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/")
	if s == "" {
		return ""
	}
	cleaned := strings.TrimPrefix(path.Clean(s), "./")
	if cleaned == "." {
		return "."
	}
	return strings.TrimPrefix(cleaned, "/")
}

// matchSlashGlob matches a single positive slash-separated glob supporting {a,b} braces,
// **, *, ?, and dir/ directory prefixes against a repository-relative file path.
func matchSlashGlob(pattern, file string) bool {
	pat := normalizePattern(pattern)
	name := cleanSlashPath(file)
	if pat == "" || name == "" || name == "." {
		return false
	}
	segs := strings.Split(name, "/")
	for _, expanded := range expandBraces(pat, maxBraceExpansions) {
		if matchExpandedPattern(expanded, segs) {
			return true
		}
	}
	return false
}

// matchSlashGlobList evaluates ordered positive and !negated slash glob patterns.
func matchSlashGlobList(patterns []string, file string) bool {
	name := cleanSlashPath(file)
	if name == "" || name == "." {
		return false
	}
	return evalOrderedPatterns(patterns, func(body string) bool {
		return matchSlashGlob(body, name)
	})
}

// evalOrderedPatterns applies shared ordered list semantics (including negation-only lists
// starting from matched=true, ! negation, and later re-inclusion) using the supplied matcher.
func evalOrderedPatterns(patterns []string, match func(body string) bool) bool {
	hasActive, hasPositive := inspectPatternList(patterns)
	if !hasActive {
		return false
	}
	matched := !hasPositive
	for _, raw := range patterns {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		negate := strings.HasPrefix(raw, "!")
		body := strings.TrimPrefix(raw, "!")
		if body != "" && match(body) {
			matched = !negate
		}
	}
	return matched
}

// isExcludedPath evaluates ordered Exclude patterns against rel and all of its ancestor directories
// so ancestor directory exclusions and subsequent ! re-inclusions keep exact list order.
func isExcludedPath(patterns []string, rel string) bool {
	name := cleanSlashPath(rel)
	if name == "" || name == "." {
		return false
	}
	ancestors := ancestorPaths(name)
	return evalOrderedPatterns(patterns, func(body string) bool {
		for _, cand := range ancestors {
			if matchSlashGlob(body, cand) {
				return true
			}
		}
		return false
	})
}

func ancestorPaths(rel string) []string {
	segs := strings.Split(rel, "/")
	out := make([]string, len(segs))
	for i := range segs {
		out[i] = strings.Join(segs[:i+1], "/")
	}
	return out
}

func inspectPatternList(patterns []string) (hasActive, hasPositive bool) {
	for _, raw := range patterns {
		if raw = strings.TrimSpace(raw); raw != "" {
			hasActive = true
			if !strings.HasPrefix(raw, "!") {
				hasPositive = true
			}
		}
	}
	return hasActive, hasPositive
}

func normalizePattern(raw string) string {
	s := strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/")
	for strings.HasPrefix(s, "./") {
		s = strings.TrimPrefix(s, "./")
	}
	return strings.TrimPrefix(s, "/")
}

func matchExpandedPattern(expanded string, segs []string) bool {
	trailingSlash := strings.HasSuffix(expanded, "/")
	trimmed := strings.TrimSuffix(expanded, "/")
	if trimmed == "" {
		return false
	}
	pat := strings.Split(trimmed, "/")
	if trailingSlash {
		pat = append(pat, "**")
	}
	return matchSegments(pat, segs)
}

func expandBraces(pattern string, limit int) []string {
	openIdx, closeIdx, commas := findExpandableBraces(pattern)
	if openIdx < 0 {
		return []string{pattern}
	}
	prefix, suffix := pattern[:openIdx], pattern[closeIdx+1:]
	parts := splitByIndices(pattern[openIdx+1:closeIdx], commas, openIdx+1)
	var out []string
	for _, part := range parts {
		if len(out) >= limit {
			break
		}
		out = append(out, expandBraces(prefix+part+suffix, limit-len(out))...)
	}
	return out
}

func findExpandableBraces(s string) (openIdx, closeIdx int, commas []int) {
	for i := 0; i < len(s); i++ {
		if s[i] != '{' {
			continue
		}
		if end, cs := scanBraceGroup(s, i); end > i && len(cs) > 0 {
			return i, end, cs
		}
	}
	return -1, -1, nil
}

func scanBraceGroup(s string, start int) (int, []int) {
	depth := 0
	var commas []int
	for j := start; j < len(s); j++ {
		switch s[j] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return j, commas
			}
		case ',':
			if depth == 1 {
				commas = append(commas, j)
			}
		}
	}
	return -1, nil
}

func splitByIndices(inner string, absCommas []int, offset int) []string {
	parts := make([]string, 0, len(absCommas)+1)
	start := 0
	for _, pos := range absCommas {
		rel := pos - offset
		parts = append(parts, inner[start:rel])
		start = rel + 1
	}
	return append(parts, inner[start:])
}

func matchSegments(pat, segs []string) bool {
	dp := make([]bool, len(segs)+1)
	dp[0] = true
	for i, p := range pat {
		if p == "**" {
			dp = advanceDoubleStar(dp, i > 0 && i == len(pat)-1)
		} else {
			dp = advanceSegment(dp, p, segs)
		}
	}
	return dp[len(segs)]
}

func advanceDoubleStar(dp []bool, requireOne bool) []bool {
	next := make([]bool, len(dp))
	seen := false
	for j := range dp {
		if !requireOne {
			seen = seen || dp[j]
			next[j] = seen
			continue
		}
		if j > 0 {
			next[j] = seen
		}
		seen = seen || dp[j]
	}
	return next
}

func advanceSegment(dp []bool, pattern string, segs []string) []bool {
	next := make([]bool, len(dp))
	for j, seg := range segs {
		if dp[j] {
			if ok, err := path.Match(pattern, seg); err == nil && ok {
				next[j+1] = true
			}
		}
	}
	return next
}

type discoveryState struct {
	absRoot, realRoot             string
	spec                          SourceSpec
	excludeHasNegate              bool
	explicitRoots, seen           map[string]bool
	goFiles, tsFiles, pyFiles, js []sourceFile
}

func discoverFiles(root string, spec SourceSpec) (goFiles, tsFiles, pyFiles, jsonFiles []sourceFile, err error) {
	absRoot, realRoot, err := validateRootDir(root)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	roots, explicit, err := normalizeRoots(spec.Roots)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	st := &discoveryState{
		absRoot:          absRoot,
		realRoot:         realRoot,
		spec:             spec,
		excludeHasNegate: slices.ContainsFunc(spec.Exclude, func(p string) bool { return strings.HasPrefix(strings.TrimSpace(p), "!") }),
		explicitRoots:    explicit,
		seen:             make(map[string]bool),
	}
	for _, r := range roots {
		if err := st.walkRoot(r); err != nil {
			return nil, nil, nil, nil, err
		}
	}
	for _, list := range [][]sourceFile{st.goFiles, st.tsFiles, st.pyFiles, st.js} {
		slices.SortFunc(list, func(a, b sourceFile) int { return cmp.Compare(a.RelPath, b.RelPath) })
	}
	return st.goFiles, st.tsFiles, st.pyFiles, st.js, nil
}

func validateRootDir(root string) (string, string, error) {
	if strings.TrimSpace(root) == "" {
		return "", "", fmt.Errorf("%w: empty path", ErrInvalidRoot)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrInvalidRoot, err)
	}
	if info, err := os.Stat(absRoot); err != nil || !info.IsDir() {
		return "", "", fmt.Errorf("%w: %s", ErrInvalidRoot, root)
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrInvalidRoot, err)
	}
	return absRoot, realRoot, nil
}

func normalizeRoots(raw []string) ([]string, map[string]bool, error) {
	roots := make([]string, 0, len(raw))
	explicit := make(map[string]bool)
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) {
			return nil, nil, fmt.Errorf("%w: root %q must be relative", ErrInvalidRoot, item)
		}
		cleaned := path.Clean(strings.ReplaceAll(trimmed, `\`, "/"))
		if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
			return nil, nil, fmt.Errorf("%w: root %q escapes repository", ErrInvalidRoot, item)
		}
		roots = append(roots, cleaned)
		for cur := cleaned; cur != "." && cur != ""; cur = path.Dir(cur) {
			explicit[cur] = true
		}
	}
	if len(roots) == 0 {
		return []string{"."}, nil, nil
	}
	return roots, explicit, nil
}

func (st *discoveryState) walkRoot(walkRoot string) error {
	startPath, isDir, ok, err := st.validateStartPath(walkRoot)
	if err != nil || !ok {
		return err
	}
	if !isDir {
		linfo, err := os.Lstat(startPath)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		return st.admitFile(startPath, walkRoot, linfo.Mode())
	}
	return filepath.WalkDir(startPath, func(full string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		return st.visitEntry(full, d)
	})
}

func (st *discoveryState) validateStartPath(walkRoot string) (startPath string, isDir, ok bool, err error) {
	if walkRoot == "." {
		return st.absRoot, true, true, nil
	}
	segs := strings.Split(walkRoot, "/")
	curPath := st.absRoot
	for i, seg := range segs {
		prefixRel := strings.Join(segs[:i+1], "/")
		if alwaysExcludedDirs[seg] {
			return "", false, false, nil
		}
		curPath = filepath.Join(curPath, seg)
		info, lerr := os.Lstat(curPath)
		if os.IsNotExist(lerr) {
			return "", false, false, nil
		}
		if lerr != nil {
			return "", false, false, lerr
		}
		if i < len(segs)-1 {
			if !info.IsDir() || st.isExcludedDir(prefixRel, seg, info.Mode()) {
				return "", false, false, nil
			}
			continue
		}
		if isLinkMode(info.Mode()) {
			return curPath, false, true, nil
		}
		if info.IsDir() && st.isExcludedDir(prefixRel, seg, info.Mode()) {
			return "", false, false, nil
		}
		return curPath, info.IsDir(), true, nil
	}
	return "", false, false, nil
}

func (st *discoveryState) visitEntry(full string, d fs.DirEntry) error {
	relOS, err := filepath.Rel(st.absRoot, full)
	if err != nil {
		return err
	}
	rel := filepath.ToSlash(relOS)
	if d.IsDir() {
		return st.checkDir(rel, d)
	}
	return st.admitFile(full, rel, d.Type())
}

func (st *discoveryState) admitFile(full, rel string, mode fs.FileMode) error {
	if st.seen[rel] || hasAlwaysExcludedSegment(rel) {
		return nil
	}
	if isLinkMode(mode) {
		info, ok := st.resolveAllowedLink(full)
		if !ok || !info.Mode().IsRegular() {
			return nil
		}
	} else if !mode.IsRegular() {
		return nil
	}
	if isExcludedPath(st.spec.Exclude, rel) {
		return nil
	}
	st.seen[rel] = true
	return st.collectFile(full, rel)
}

func (st *discoveryState) checkDir(rel string, d fs.DirEntry) error {
	if st.isExcludedDir(rel, d.Name(), d.Type()) {
		return filepath.SkipDir
	}
	return nil
}

// isExcludedDir decides whether traversal can prune a directory subtree early.
// When Exclude contains ! negations, ancestor Exclude is evaluated per file in admitFile
// via isExcludedPath so descendants can still be re-included while preserving ancestor exclusions.
func (st *discoveryState) isExcludedDir(rel, name string, mode fs.FileMode) bool {
	if rel == "." {
		return false
	}
	if isLinkMode(mode) || alwaysExcludedDirs[name] || hasAlwaysExcludedSegment(rel) {
		return true
	}
	if defaultExcludedDirs[name] && !st.explicitRoots[rel] {
		return true
	}
	return !st.excludeHasNegate && len(st.spec.Exclude) > 0 && isExcludedPath(st.spec.Exclude, rel)
}

func hasAlwaysExcludedSegment(rel string) bool {
	for _, seg := range strings.Split(rel, "/") {
		if alwaysExcludedDirs[seg] {
			return true
		}
	}
	return false
}

func (st *discoveryState) resolveAllowedLink(full string) (os.FileInfo, bool) {
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return nil, false
	}
	info, err := os.Stat(resolved)
	if err != nil || info.IsDir() {
		return nil, false
	}
	if !isAllowedResolvedPath(st.realRoot, resolved) {
		return nil, false
	}
	return info, true
}

func isAllowedResolvedPath(realRoot, resolved string) bool {
	rel, err := filepath.Rel(realRoot, resolved)
	if err != nil || !filepath.IsLocal(rel) {
		return false
	}
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if alwaysExcludedDirs[seg] {
			return false
		}
	}
	return true
}

func (st *discoveryState) collectFile(full, rel string) error {
	kind := classifySourceFile(rel)
	if kind == "" {
		return nil
	}
	data, err := fileio.ReadFile(full)
	if err != nil {
		return err
	}
	sf := sourceFile{RelPath: rel, Hash: sha256Hex(data), Bytes: data}
	switch kind {
	case "go":
		st.goFiles = append(st.goFiles, sf)
	case "ts":
		st.tsFiles = append(st.tsFiles, sf)
	case "python":
		st.pyFiles = append(st.pyFiles, sf)
	case "json":
		st.js = append(st.js, sf)
	}
	return nil
}

func classifySourceFile(rel string) string {
	base := path.Base(rel)
	switch strings.ToLower(path.Ext(base)) {
	case ".go":
		return "go"
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
		return "ts"
	case ".py":
		return "python"
	case ".json":
		if base == "package-lock.json" || base == "npm-shrinkwrap.json" {
			return ""
		}
		return "json"
	default:
		return ""
	}
}

func isLinkMode(mode fs.FileMode) bool {
	return mode&(fs.ModeSymlink|fs.ModeIrregular) != 0
}

type leafValue struct {
	dotPath string
	hash    string
}

// parseJSONKeys extracts deterministic per-key value hashes from a JSON object.
// Nested objects record both their dot-separated path (a.b) and their leaf key (b).
func parseJSONKeys(data []byte) map[string]string {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var top any
	if err := dec.Decode(&top); err != nil {
		return nil
	}
	obj, ok := top.(map[string]any)
	if !ok {
		return nil
	}
	exact := make(map[string]string)
	leaves := make(map[string][]leafValue)
	collectJSONObject("", obj, exact, leaves)
	for leaf, entries := range leaves {
		if len(entries) == 1 && entries[0].dotPath == leaf {
			continue
		}
		slices.SortFunc(entries, func(a, b leafValue) int { return cmp.Compare(a.dotPath, b.dotPath) })
		parts := make([][]byte, 0, len(entries)*2)
		for _, e := range entries {
			parts = append(parts, []byte(e.dotPath), []byte(e.hash))
		}
		exact[leaf] = sha256Hex(parts...)
	}
	return exact
}

func collectJSONObject(prefix string, obj map[string]any, exact map[string]string, leaves map[string][]leafValue) {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		full := k
		if prefix != "" {
			full = prefix + "." + k
		}
		if nested, ok := obj[k].(map[string]any); ok && len(nested) > 0 {
			collectJSONObject(full, nested, exact, leaves)
			continue
		}
		if canonical, err := json.Marshal(obj[k]); err == nil {
			h := sha256Hex(canonical)
			exact[full] = h
			leaves[k] = append(leaves[k], leafValue{dotPath: full, hash: h})
		}
	}
}
