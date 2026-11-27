package codegraph

import (
	"bytes"
	"cmp"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
)

//go:embed all:dist
var embeddedTSDist embed.FS

const (
	tsAnalyzerAsset    = "dist/ts_analyzer.mjs"
	tsCacheVersion     = "ts-v1"
	tsSnapshotRunnerJS = `import { existsSync, mkdirSync, readFileSync, symlinkSync, unlinkSync } from 'node:fs';
import { dirname } from 'node:path';
import { pathToFileURL } from 'node:url';
const cfg = JSON.parse(readFileSync(process.argv[2], 'utf8'));
const created = [];
const cleanup = () => { for (const d of created) { try { unlinkSync(d); } catch {} } };
process.on('exit', cleanup);
for (const l of cfg.links || []) {
  if (!existsSync(l.dst)) { mkdirSync(dirname(l.dst), { recursive: true }); symlinkSync(l.src, l.dst, process.platform === 'win32' ? 'junction' : 'dir'); created.push(l.dst); }
}
process.argv = [process.execPath, cfg.script, cfg.request, cfg.response];
try { await import(pathToFileURL(cfg.script).href); } finally { cleanup(); }
`
)

type tsBatchRequest struct {
	Root  string   `json:"root"`
	Files []string `json:"files"`
}

type tsLinkSpec struct {
	Src string `json:"src"`
	Dst string `json:"dst"`
}

type tsPlannedLink struct {
	DstRel       string
	ExternalSrc  string
	WorkspaceRel string
}

type tsRunnerConfig struct {
	Script   string       `json:"script"`
	Request  string       `json:"request"`
	Response string       `json:"response"`
	Links    []tsLinkSpec `json:"links,omitempty"`
}

type tsCacheEntry struct {
	BundleHash string     `json:"bundle_hash"`
	FileCount  int        `json:"file_count"`
	Output     langOutput `json:"output"`
}

type tsSnapshot struct {
	absRoot, realRoot, bundleHash, cacheKey string
	tsFiles, ctxFiles                       []sourceFile
	rels                                    []string
	links                                   []tsPlannedLink
}

func analyzeTS(ctx context.Context, root string, files []sourceFile, cache *diskCache, opts BuildOptions) (langOutput, error) {
	return analyzeTSWithDist(ctx, root, SourceSpec{}, files, cache, opts, embeddedTSDist)
}

func analyzeTSWithDist(ctx context.Context, root string, spec SourceSpec, files []sourceFile, cache *diskCache, opts BuildOptions, distFS fs.FS) (langOutput, error) {
	if err := checkContext(ctx); err != nil || len(files) == 0 {
		return langOutput{}, err
	}
	bundleBytes, err := readTSAnalyzerBundle(distFS)
	if err != nil {
		return langOutput{}, err
	}
	snap, err := buildTSSnapshot(ctx, root, spec, files, bundleBytes)
	if err != nil {
		return langOutput{}, err
	}
	if hit, ok := readTSCache(cache, snap.cacheKey, snap.bundleHash, len(snap.tsFiles)); ok {
		return hit, nil
	}
	if err := checkContext(ctx); err != nil {
		return langOutput{}, err
	}
	if err := gate.LookPath("node"); err != nil {
		return langOutput{}, fmt.Errorf("%w: node: %v", ErrInterpreterNotFound, err)
	}
	out, err := runTSAnalyzer(ctx, snap, bundleBytes, cache, opts)
	if err != nil {
		return langOutput{}, err
	}
	if cache != nil {
		if err := cache.writeJSON("ts", snap.cacheKey, tsCacheEntry{BundleHash: snap.bundleHash, FileCount: len(snap.tsFiles), Output: out}); err != nil {
			return langOutput{}, err
		}
	}
	return out, nil
}

func checkContext(ctx context.Context) error {
	if ctx != nil {
		return ctx.Err()
	}
	return nil
}

func buildTSSnapshot(ctx context.Context, root string, spec SourceSpec, files []sourceFile, bundleBytes []byte) (tsSnapshot, error) {
	absRoot, realRoot, err := validateRootDir(root)
	if err != nil {
		return tsSnapshot{}, err
	}
	tsFiles, rels, err := materializeTSFiles(absRoot, files)
	if err != nil {
		return tsSnapshot{}, err
	}
	ctxFiles, links, err := collectTSDependencyClosure(ctx, absRoot, realRoot, spec, tsFiles)
	if err != nil {
		return tsSnapshot{}, err
	}
	bundleHash := sha256Hex(bundleBytes)
	return tsSnapshot{
		absRoot: absRoot, realRoot: realRoot, bundleHash: bundleHash,
		cacheKey: computeTSCacheKey(bundleHash, tsFiles, ctxFiles, links),
		tsFiles:  tsFiles, ctxFiles: ctxFiles, rels: rels, links: links,
	}, nil
}

func readTSCache(cache *diskCache, key, bundleHash string, fileCount int) (langOutput, bool) {
	var cached tsCacheEntry
	if cache == nil || !cache.readJSON("ts", key, &cached) || cached.BundleHash != bundleHash || cached.FileCount != fileCount {
		return langOutput{}, false
	}
	cached.Output.CacheHits = fileCount
	return cached.Output, true
}

func readTSAnalyzerBundle(distFS fs.FS) ([]byte, error) {
	if distFS == nil {
		return nil, ErrNoTSAnalyzerBuild
	}
	data, err := fs.ReadFile(distFS, tsAnalyzerAsset)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(bytes.TrimSpace(data)) == 0) {
		return nil, ErrNoTSAnalyzerBuild
	}
	if err != nil {
		return nil, fmt.Errorf("codegraph: read embedded TS analyzer: %w", err)
	}
	return data, nil
}

func runTSAnalyzer(ctx context.Context, snap tsSnapshot, bundleBytes []byte, cache *diskCache, opts BuildOptions) (langOutput, error) {
	runnerPath, cfgPath, snapRoot, respPath, cleanup, err := prepareTSRunFiles(snap, bundleBytes, cache)
	if err != nil {
		return langOutput{}, err
	}
	defer cleanup()
	res, err := gate.RunCommand(ctx, snapRoot, []string{"node", runnerPath, cfgPath}, gate.Options{IdleTimeout: opts.IdleTimeout, Clock: opts.Clock})
	if err != nil {
		if checkContext(ctx) != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return langOutput{}, err
		}
		return langOutput{}, fmt.Errorf("codegraph: ts analyzer failed: %w: %s", err, strings.TrimSpace(string(res.Stderr)))
	}
	return readTSBatchResponse(respPath)
}

func prepareTSRunFiles(snap tsSnapshot, bundleBytes []byte, cache *diskCache) (runnerPath, cfgPath, snapRoot, respPath string, cleanup func(), err error) {
	scriptPath, runDir, cleanup, err := initTSRunDir(bundleBytes, cache)
	if err != nil {
		return "", "", "", "", nil, err
	}
	ok := false
	defer func() {
		if !ok {
			cleanup()
		}
	}()
	snapRoot = filepath.Join(runDir, "snap")
	if err = os.MkdirAll(snapRoot, 0700); err != nil {
		return "", "", "", "", nil, err
	}
	if realSnap, serr := filepath.EvalSymlinks(snapRoot); serr == nil {
		snapRoot = realSnap
	}
	if err = writeTSSnapshotFiles(snapRoot, snap.links, snap.ctxFiles, snap.tsFiles); err != nil {
		return "", "", "", "", nil, err
	}
	reqPath, respPath := filepath.Join(runDir, "request.json"), filepath.Join(runDir, "response.json")
	runnerPath, cfgPath = filepath.Join(runDir, "runner.mjs"), filepath.Join(runDir, "runner.json")
	if err = writeTSRunnerFiles(reqPath, runnerPath, cfgPath, scriptPath, respPath, snapRoot, snap); err != nil {
		return "", "", "", "", nil, err
	}
	ok = true
	return runnerPath, cfgPath, snapRoot, respPath, cleanup, nil
}

func initTSRunDir(bundleBytes []byte, cache *diskCache) (scriptPath, runDir string, cleanup func(), err error) {
	baseTmp := ""
	if cache != nil && cache.dir != "" {
		if baseTmp, err = filepath.Abs(cache.dir); err != nil {
			return "", "", nil, err
		}
		if err = os.MkdirAll(baseTmp, 0700); err != nil {
			return "", "", nil, err
		}
		if scriptPath, err = newDiskCache(baseTmp).publishTool("ts-analyzer", ".mjs", bundleBytes); err != nil {
			return "", "", nil, err
		}
	}
	if runDir, err = os.MkdirTemp(baseTmp, "ts-run-*"); err != nil {
		return "", "", nil, err
	}
	cleanup = func() { _ = os.RemoveAll(runDir) }
	if runDir, err = filepath.Abs(runDir); err != nil {
		cleanup()
		return "", "", nil, err
	}
	if scriptPath == "" {
		scriptPath = filepath.Join(runDir, "ts_analyzer.mjs")
		if err = fileio.WriteFile(scriptPath, bundleBytes, 0600); err != nil {
			cleanup()
			return "", "", nil, err
		}
	}
	return scriptPath, runDir, cleanup, nil
}

func writeTSRunnerFiles(reqPath, runnerPath, cfgPath, scriptPath, respPath, snapRoot string, snap tsSnapshot) error {
	reqBytes, err := json.Marshal(tsBatchRequest{Root: snapRoot, Files: snap.rels})
	if err != nil {
		return err
	}
	if err := fileio.WriteFile(reqPath, reqBytes, 0600); err != nil {
		return err
	}
	if err := fileio.WriteFile(runnerPath, []byte(tsSnapshotRunnerJS), 0600); err != nil {
		return err
	}
	cfgBytes, err := json.Marshal(tsRunnerConfig{
		Script: scriptPath, Request: reqPath, Response: respPath,
		Links: materializeNodeModulesLinks(snapRoot, snap.links),
	})
	if err != nil {
		return err
	}
	return fileio.WriteFile(cfgPath, cfgBytes, 0600)
}

func writeTSSnapshotFiles(snapRoot string, links []tsPlannedLink, groups ...[]sourceFile) error {
	for _, l := range links {
		if l.WorkspaceRel != "" {
			if err := os.MkdirAll(filepath.Join(snapRoot, filepath.FromSlash(l.WorkspaceRel)), 0700); err != nil {
				return err
			}
		}
	}
	for _, group := range groups {
		for _, f := range group {
			dst := filepath.Join(snapRoot, filepath.FromSlash(f.RelPath))
			if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
				return err
			}
			if err := os.WriteFile(dst, f.Bytes, 0600); err != nil {
				return err
			}
		}
	}
	return nil
}

func inspectNodeModulesDir(realRoot, dirPath, dirRel string, topLevel bool) ([]tsPlannedLink, []string, bool) {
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
			subLinks, subWS, subForb := inspectNodeModulesDir(realRoot, pkgPath, pkgRel, false)
			perPkg, wsDirs, hasForbidden = append(perPkg, subLinks...), append(wsDirs, subWS...), hasForbidden || subForb
			continue
		}
		link, ws, ok, forb := classifyNodeModulesEntry(realRoot, pkgPath, pkgRel)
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
		if r, err := filepath.EvalSymlinks(dirPath); err == nil {
			resolved = r
		}
		return []tsPlannedLink{{DstRel: dirRel, ExternalSrc: resolved}}, nil, false
	}
	return perPkg, wsDirs, hasForbidden
}

func classifyNodeModulesEntry(realRoot, absEntry, dstRel string) (tsPlannedLink, string, bool, bool) {
	resolved, err := resolveLinkTarget(absEntry)
	if err != nil {
		return tsPlannedLink{}, "", false, false
	}
	if isForbiddenProjectPath(realRoot, resolved) {
		return tsPlannedLink{}, "", false, true
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return tsPlannedLink{}, "", false, false
	}
	if relTarget, ok := localWorkspaceRel(realRoot, resolved); ok {
		return tsPlannedLink{DstRel: dstRel, WorkspaceRel: relTarget}, relTarget, true, false
	}
	return tsPlannedLink{DstRel: dstRel, ExternalSrc: resolved}, "", true, false
}

func isForbiddenProjectPath(realRoot, resolved string) bool {
	rel, err := filepath.Rel(realRoot, resolved)
	if err != nil || !filepath.IsLocal(rel) {
		return false
	}
	return slices.ContainsFunc(strings.Split(filepath.ToSlash(rel), "/"), func(seg string) bool {
		return alwaysExcludedDirs[strings.ToLower(seg)]
	})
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

func materializeNodeModulesLinks(snapRoot string, planned []tsPlannedLink) []tsLinkSpec {
	out := make([]tsLinkSpec, 0, len(planned))
	for _, p := range planned {
		src := p.ExternalSrc
		if p.WorkspaceRel != "" {
			src = filepath.Join(snapRoot, filepath.FromSlash(p.WorkspaceRel))
		}
		out = append(out, tsLinkSpec{Src: src, Dst: filepath.Join(snapRoot, filepath.FromSlash(p.DstRel))})
	}
	return out
}

// resolveLinkTarget resolves symlinks and Windows directory junctions to their canonical target.
func resolveLinkTarget(p string) (string, error) {
	cur := p
	for range 16 {
		info, err := os.Lstat(cur)
		if err != nil {
			return "", err
		}
		if !isLinkMode(info.Mode()) {
			return filepath.EvalSymlinks(cur)
		}
		target, err := os.Readlink(cur)
		if err != nil {
			return filepath.EvalSymlinks(cur)
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(cur), target)
		}
		cur = filepath.Clean(target)
	}
	return filepath.EvalSymlinks(cur)
}

func readTSBatchResponse(respPath string) (langOutput, error) {
	data, err := fileio.ReadFile(respPath)
	if err != nil {
		return langOutput{}, fmt.Errorf("codegraph: read ts analyzer response: %w", err)
	}
	var out langOutput
	if err := json.Unmarshal(data, &out); err != nil {
		return langOutput{}, fmt.Errorf("codegraph: decode ts analyzer response: %w", err)
	}
	out.CacheHits = 0
	return out, nil
}

func materializeTSFiles(absRoot string, files []sourceFile) ([]sourceFile, []string, error) {
	sortedFiles := append([]sourceFile(nil), files...)
	slices.SortFunc(sortedFiles, func(a, b sourceFile) int { return cmp.Compare(a.RelPath, b.RelPath) })
	out, rels := make([]sourceFile, 0, len(sortedFiles)), make([]string, 0, len(sortedFiles))
	for _, f := range sortedFiles {
		rel, data := cleanSlashPath(f.RelPath), f.Bytes
		if data == nil {
			var err error
			if data, err = fileio.ReadFile(filepath.Join(absRoot, filepath.FromSlash(rel))); err != nil {
				return nil, nil, err
			}
		}
		out = append(out, sourceFile{RelPath: rel, Hash: sha256Hex(data), Bytes: data})
		rels = append(rels, rel)
	}
	return out, rels, nil
}

func computeTSCacheKey(bundleHash string, tsFiles, ctxFiles []sourceFile, links []tsPlannedLink) string {
	parts := make([][]byte, 0, 4+len(tsFiles)*2+len(ctxFiles)*2+len(links)*2)
	parts = append(parts, []byte(tsCacheVersion), []byte(bundleHash))
	for _, f := range tsFiles {
		parts = append(parts, []byte(f.RelPath), []byte(f.Hash))
	}
	parts = append(parts, []byte("ts-ctx"))
	for _, cf := range ctxFiles {
		parts = append(parts, []byte(cf.RelPath), []byte(cf.Hash))
	}
	parts = append(parts, []byte("ts-ws"))
	for _, l := range links {
		if l.WorkspaceRel != "" {
			parts = append(parts, []byte(l.DstRel), []byte(l.WorkspaceRel))
		}
	}
	return sha256Hex(parts...)
}

func resolvePackageExports(raw json.RawMessage, subPath string) []string {
	var val any
	if json.Unmarshal(raw, &val) != nil {
		return nil
	}
	key := "."
	if subPath != "" {
		key = "./" + subPath
	}
	obj, isObj := val.(map[string]any)
	if !isObj || !slices.ContainsFunc(sortedAnyMapKeys(obj), func(k string) bool { return strings.HasPrefix(k, ".") }) {
		if key == "." {
			return collectExportTargets(val)
		}
		return nil
	}
	if exact, ok := obj[key]; ok {
		return collectExportTargets(exact)
	}
	return matchExportWildcards(obj, key)
}

func matchExportWildcards(obj map[string]any, key string) []string {
	var out []string
	for _, pat := range sortedAnyMapKeys(obj) {
		pre, suf, ok := strings.Cut(pat, "*")
		if !ok || !strings.HasPrefix(key, pre) || !strings.HasSuffix(key, suf) || len(key) < len(pre)+len(suf) {
			continue
		}
		mid := key[len(pre) : len(key)-len(suf)]
		for _, target := range collectExportTargets(obj[pat]) {
			out = append(out, strings.ReplaceAll(target, "*", mid))
		}
	}
	return out
}

func collectExportTargets(v any) []string {
	switch cur := v.(type) {
	case string:
		if s := strings.TrimSpace(cur); s != "" {
			return []string{s}
		}
	case []any:
		var out []string
		for _, item := range cur {
			out = append(out, collectExportTargets(item)...)
		}
		return out
	case map[string]any:
		var out []string
		for _, k := range sortedAnyMapKeys(cur) {
			out = append(out, collectExportTargets(cur[k])...)
		}
		return out
	}
	return nil
}

func sortedAnyMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func parseTSConfigExtends(data []byte) []string {
	var cfg struct {
		Extends json.RawMessage `json:"extends"`
	}
	if err := json.Unmarshal(stripJSONC(data), &cfg); err != nil || len(cfg.Extends) == 0 {
		return nil
	}
	var single string
	if json.Unmarshal(cfg.Extends, &single) == nil {
		if single = strings.TrimSpace(single); single != "" {
			return []string{single}
		}
		return nil
	}
	var list []string
	if json.Unmarshal(cfg.Extends, &list) == nil {
		return list
	}
	return nil
}

func stripJSONC(src []byte) []byte {
	noComments := make([]byte, 0, len(src))
	for i := 0; i < len(src); {
		if src[i] == '"' {
			end := scanJSONStringEnd(src, i)
			noComments, i = append(noComments, src[i:end]...), end
			continue
		}
		if next, nl, ok := skipJSONComment(src, i); ok {
			if nl {
				noComments = append(noComments, '\n')
			}
			i = next
			continue
		}
		noComments, i = append(noComments, src[i]), i+1
	}
	out := make([]byte, 0, len(noComments))
	for i := 0; i < len(noComments); {
		if noComments[i] == '"' {
			end := scanJSONStringEnd(noComments, i)
			out, i = append(out, noComments[i:end]...), end
			continue
		}
		if next := nextNonSpaceByte(noComments, i+1); noComments[i] == ',' && (next == '}' || next == ']') {
			i++
			continue
		}
		out, i = append(out, noComments[i]), i+1
	}
	return out
}

func scanJSONStringEnd(src []byte, start int) int {
	for j := start + 1; j < len(src); j++ {
		if src[j] == '\\' {
			j++
		} else if src[j] == '"' {
			return j + 1
		}
	}
	return len(src)
}

func skipJSONComment(src []byte, i int) (int, bool, bool) {
	if i+1 >= len(src) || src[i] != '/' {
		return i, false, false
	}
	if src[i+1] == '/' {
		if nl := bytes.IndexByte(src[i+2:], '\n'); nl >= 0 {
			return i + 2 + nl + 1, true, true
		}
		return len(src), false, true
	}
	if src[i+1] == '*' {
		if end := bytes.Index(src[i+2:], []byte("*/")); end >= 0 {
			return i + 2 + end + 2, false, true
		}
		return len(src), false, true
	}
	return i, false, false
}

func nextNonSpaceByte(src []byte, start int) byte {
	for i := start; i < len(src); i++ {
		if src[i] != ' ' && src[i] != '\t' && src[i] != '\r' && src[i] != '\n' {
			return src[i]
		}
	}
	return 0
}

func isRealDir(p string) bool {
	info, err := os.Lstat(p)
	return err == nil && !isLinkMode(info.Mode()) && info.IsDir()
}

func isInvalidRelFile(rel string) bool {
	return rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../")
}

func splitBarePkgSpec(spec string) (string, string) {
	parts := strings.Split(strings.ReplaceAll(strings.TrimSpace(spec), `\`, "/"), "/")
	if strings.HasPrefix(spec, "@") && len(parts) >= 2 {
		return parts[0] + "/" + parts[1], strings.Join(parts[2:], "/")
	}
	if !strings.HasPrefix(spec, "@") && len(parts) > 0 && parts[0] != "" {
		return parts[0], strings.Join(parts[1:], "/")
	}
	return "", ""
}

func isTSContextFile(rel string) bool {
	base := strings.ToLower(path.Base(rel))
	return path.Ext(base) == ".css" || isTSConfigOrMarker(base)
}

func isTSConfigOrMarker(name string) bool {
	base := strings.ToLower(name)
	return base == "package.json" || base == "vite.config.ts" || base == "vite.config.js" || isTSConfigName(base)
}

func isTSConfigName(name string) bool {
	base := strings.ToLower(name)
	return strings.HasPrefix(base, "tsconfig") && strings.HasSuffix(base, ".json")
}
