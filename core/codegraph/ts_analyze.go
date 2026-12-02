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
	tsCacheVersion     = "ts-v2"
	tsMaxDepProbeSets  = 8
	tsSnapshotRunnerJS = `import { createHash } from 'node:crypto';
import fs from 'node:fs';
import { syncBuiltinESMExports } from 'node:module';
import { dirname, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const origRead = fs.readFileSync.bind(fs);
const origWrite = fs.writeFileSync.bind(fs);
const origStat = fs.statSync.bind(fs);
const origExists = fs.existsSync.bind(fs);
const origReaddir = fs.readdirSync.bind(fs);
const origReal = fs.realpathSync.bind(fs);
const origRealNative = fs.realpathSync.native?.bind(fs.realpathSync);
const origMkdir = fs.mkdirSync.bind(fs);
const origSymlink = fs.symlinkSync.bind(fs);
const origUnlink = fs.unlinkSync.bind(fs);

const cfg = JSON.parse(origRead(process.argv[2], 'utf8'));
const created = [];
const cleanup = () => { for (const d of created) { try { origUnlink(d); } catch {} } };
process.on('exit', cleanup);
for (const l of cfg.links || []) {
  if (!origExists(l.dst)) {
    origMkdir(dirname(l.dst), { recursive: true });
    origSymlink(l.src, l.dst, process.platform === 'win32' ? 'junction' : 'dir');
    created.push(l.dst);
  }
}

const win = process.platform === 'win32';
const toSlash = p => resolve(p instanceof URL ? fileURLToPath(p) : String(p)).replace(/\\/g, '/').replace(/\/+$/, '') || '/';
const canon = s => (win ? s.toLowerCase() : s);
const under = (p, dir) => p === dir || p.startsWith(dir + '/');
const snapS = toSlash(cfg.snap_root), realS = toSlash(cfg.real_root);
const snapC = canon(snapS), realC = canon(realS), runC = canon(toSlash(cfg.run_dir)), scriptC = canon(toSlash(cfg.script));
const extRoots = (cfg.allowed_ext || []).map(p => canon(toSlash(p)));
const wsDsts = (cfg.ws_dsts || []).map(p => canon(p));
const prepRoots = (cfg.prepared || []).map(p => canon(toSlash(p)));
const inPrep = c => prepRoots.some(t => under(c, t));
const blockedNM = [];
for (let cur = dirname(cfg.snap_root), prev = ''; cur && cur !== prev; prev = cur, cur = dirname(cur)) {
  blockedNM.push(canon(toSlash(cur)) + '/node_modules');
}
const extDirs = new Set();
for (const e of extRoots) {
  for (let d = dirname(e), prev = ''; d && d !== prev; prev = d, d = dirname(d)) {
    const dc = canon(toSlash(d));
    if (blockedNM.some(b => under(dc, b))) extDirs.add(dc);
  }
}
const isBlocked = c => blockedNM.some(b => under(c, b)) && !extRoots.some(e => under(c, e)) && !extDirs.has(c);
const hasNM = s => { const l = s.toLowerCase(); return l === 'node_modules' || l.startsWith('node_modules/') || l.includes('/node_modules/') || l.endsWith('/node_modules'); };
const hasForbSeg = s => /(?:^|\/)\.(?:git|theora)(?:\/|$)/i.test(s);
const isWS = rel => { const c = canon(rel); return wsDsts.some(w => under(c, w)); };
const enoent = p => Object.assign(new Error('ENOENT: ' + p), { code: 'ENOENT' });

const toKey = raw => {
  const s = toSlash(raw), c = canon(s);
  if (c === scriptC || (under(c, runC) && !under(c, snapC)) || c.endsWith('/__theora_lib.d.ts')) return null;
  if (inPrep(c)) return { abs: c };
  if (under(c, snapC)) {
    const rel = s.slice(snapS.length + 1);
    return rel && hasNM(rel) && !hasForbSeg(rel) && !isWS(rel) ? { rel } : null;
  }
  if (under(c, realC)) {
    const rel = s.slice(realS.length + 1);
    return rel && hasNM(rel) && !hasForbSeg(rel) && !isWS(rel) ? { rel } : null;
  }
  return { abs: c };
};

const normTarget = t => {
  const c = canon(toSlash(t));
  if (under(c, snapC)) return 'rel:' + c.slice(snapC.length + 1);
  if (under(c, realC)) return 'rel:' + c.slice(realC.length + 1);
  return 'abs:' + c;
};

const deps = new Map();
let inconsistent = false;
const rec = (k, op, val) => {
  if (!k) return;
  const id = op + '\0' + (k.rel || '') + '\0' + (k.abs || '');
  const prev = deps.get(id);
  if (prev !== undefined) { if (prev.val !== val) inconsistent = true; return; }
  deps.set(id, { rel: k.rel, abs: k.abs, op, val });
};
const isRunnerFile = c => c === scriptC || (under(c, runC) && !under(c, snapC));
const isForbResolved = (c, allowRunner) => (allowRunner && isRunnerFile(c) ? false : inPrep(c) ? false : under(c, snapC) ? hasForbSeg(c.slice(snapC.length + 1)) : under(c, realC) && hasForbSeg(c.slice(realC.length + 1)));
const isForbPath = p => {
  const s = toSlash(p), c = canon(s), allowRunner = isRunnerFile(c);
  if (isForbResolved(c, allowRunner)) return true;
  for (let cur = s, prev = ''; cur && cur !== prev; prev = cur, cur = dirname(cur)) {
    try { return isForbResolved(canon(toSlash(origReal(cur))), allowRunner); }
    catch (e) { if (e?.code !== 'ENOENT' && e?.code !== 'ENOTDIR') return false; }
  }
  return false;
};
const blockCheck = p => {
  const c = canon(toSlash(p)), forb = isForbPath(p);
  if (!forb && !isBlocked(c)) return false;
  if (forb || under(c, realC)) rec(toKey(p), 'missing', 'missing');
  return true;
};

fs.readFileSync = (p, opts) => {
  if (typeof p === 'number') return origRead(p, opts);
  if (blockCheck(p)) throw enoent(p);
  const k = toKey(p);
  if (!k) return origRead(p, opts);
  let buf;
  try {
    const flag = opts && typeof opts === 'object' ? opts.flag : undefined;
    buf = flag ? origRead(p, { flag }) : origRead(p);
  } catch (e) { if (e?.code === 'ENOENT' || e?.code === 'ENOTDIR') rec(k, 'missing', 'missing'); throw e; }
  rec(k, 'file', createHash('sha256').update(buf).digest('hex'));
  const enc = typeof opts === 'string' ? opts : opts?.encoding;
  return enc ? buf.toString(enc) : buf;
};
fs.statSync = (p, opts) => {
  if (blockCheck(p)) { if (opts?.throwIfNoEntry === false) return undefined; throw enoent(p); }
  const k = toKey(p);
  if (!k) return origStat(p, opts);
  try {
    const st = origStat(p, opts);
    if (!st) { rec(k, 'missing', 'missing'); return st; }
    rec(k, st.isDirectory() ? 'dir' : 'stat_file', st.isDirectory() ? 'dir' : 'file');
    return st;
  } catch (e) { if (e?.code === 'ENOENT' || e?.code === 'ENOTDIR') rec(k, 'missing', 'missing'); throw e; }
};
fs.existsSync = p => {
  if (blockCheck(p)) return false;
  const k = toKey(p);
  if (!k) return origExists(p);
  const st = origStat(p, { throwIfNoEntry: false });
  if (!st) { rec(k, 'missing', 'missing'); return false; }
  rec(k, st.isDirectory() ? 'dir' : 'stat_file', st.isDirectory() ? 'dir' : 'file');
  return true;
};
fs.readdirSync = (p, opts) => {
  if (blockCheck(p)) throw enoent(p);
  const k = toKey(p);
  let res;
  try { res = origReaddir(p, opts); }
  catch (e) { if (k && (e?.code === 'ENOENT' || e?.code === 'ENOTDIR')) rec(k, 'missing', 'missing'); throw e; }
  const base = toSlash(p);
  res = res.filter(e => !isForbPath(base + '/' + (typeof e === 'string' ? e : e.name)));
  if (k) {
    const names = res.map(e => (typeof e === 'string' ? e : e.name)).sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
    rec(k, 'readdir', createHash('sha256').update(names.join('\0')).digest('hex'));
  }
  return res;
};
const wrapReal = orig => (p, opts) => {
  if (blockCheck(p)) throw enoent(p);
  const k = toKey(p);
  if (!k) return orig(p, opts);
  try {
    const out = orig(p, opts);
    if (typeof out === 'string') rec(k, 'realpath', normTarget(out));
    return out;
  } catch (e) { if (e?.code === 'ENOENT' || e?.code === 'ENOTDIR') rec(k, 'missing', 'missing'); throw e; }
};
fs.realpathSync = wrapReal(origReal);
if (origRealNative) fs.realpathSync.native = wrapReal(origRealNative);
syncBuiltinESMExports();

process.argv = [process.execPath, cfg.script, cfg.request, cfg.response];
try {
  await import(pathToFileURL(cfg.script).href);
  origWrite(cfg.deps, JSON.stringify({ inconsistent, deps: [...deps.values()] }), 'utf8');
} finally {
  cleanup();
}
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
type tsPlannedLink struct{ DstRel, ExternalSrc, WorkspaceRel string }
type tsRunnerConfig struct {
	Script     string       `json:"script"`
	Request    string       `json:"request"`
	Response   string       `json:"response"`
	Deps       string       `json:"deps"`
	SnapRoot   string       `json:"snap_root"`
	RealRoot   string       `json:"real_root"`
	RunDir     string       `json:"run_dir"`
	AllowedExt []string     `json:"allowed_ext,omitempty"`
	WSDsts     []string     `json:"ws_dsts,omitempty"`
	Links      []tsLinkSpec `json:"links,omitempty"`
	Prepared   []string     `json:"prepared,omitempty"`
}
type tsObservedDep struct {
	RelPath string `json:"rel,omitempty"`
	AbsPath string `json:"abs,omitempty"`
	Op      string `json:"op"`
	Value   string `json:"val,omitempty"`
}
type tsObservedDepsFile struct {
	Inconsistent bool            `json:"inconsistent,omitempty"`
	Deps         []tsObservedDep `json:"deps,omitempty"`
}
type tsDepProbe struct {
	RelPath string `json:"rel,omitempty"`
	AbsPath string `json:"abs,omitempty"`
	Op      string `json:"op"`
}
type tsDepIndex struct {
	ProbeSets [][]tsDepProbe `json:"probe_sets,omitempty"`
}
type tsCacheEntry struct {
	BundleHash string     `json:"bundle_hash"`
	FileCount  int        `json:"file_count"`
	Output     langOutput `json:"output"`
}

type tsSnapshot struct {
	absRoot, bundleHash, baseKey string
	bound                        depBoundary
	tsFiles, ctxFiles            []sourceFile
	rels, nmDirs                 []string
	links                        []tsPlannedLink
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
	snap, err := buildTSSnapshot(ctx, root, spec, files, bundleBytes, opts.Prepared)
	if err != nil {
		return langOutput{}, err
	}
	if hit, ok := lookupTSCache(cache, snap); ok {
		return hit, nil
	}
	if err := checkContext(ctx); err != nil {
		return langOutput{}, err
	}
	if err := gate.LookPath("node"); err != nil {
		return langOutput{}, fmt.Errorf("%w: node: %v", ErrInterpreterNotFound, err)
	}
	out, obs, err := runTSAnalyzer(ctx, snap, bundleBytes, cache, opts)
	if err != nil {
		return langOutput{}, err
	}
	if !obs.Inconsistent {
		if err := storeTSCache(cache, snap, obs.Deps, out); err != nil {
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

func buildTSSnapshot(ctx context.Context, root string, spec SourceSpec, files []sourceFile, bundleBytes []byte, prepared []PreparedDir) (tsSnapshot, error) {
	absRoot, realRoot, err := validateRootDir(root)
	if err != nil {
		return tsSnapshot{}, err
	}
	tsFiles, rels, err := materializeTSFiles(absRoot, files)
	if err != nil {
		return tsSnapshot{}, err
	}
	bound := newDepBoundary(absRoot, realRoot, prepared)
	ctxFiles, links, nmDirs, err := collectTSProjectInputs(ctx, absRoot, bound, spec, tsFiles)
	if err != nil {
		return tsSnapshot{}, err
	}
	bundleHash := sha256Hex(bundleBytes)
	return tsSnapshot{
		absRoot: absRoot, bound: bound, bundleHash: bundleHash,
		baseKey: computeTSBaseKey(bundleHash, realRoot, tsFiles, ctxFiles, links, nmDirs),
		tsFiles: tsFiles, ctxFiles: ctxFiles, rels: rels, nmDirs: nmDirs, links: links,
	}, nil
}

func lookupTSCache(cache *diskCache, snap tsSnapshot) (langOutput, bool) {
	if cache == nil {
		return langOutput{}, false
	}
	var idx tsDepIndex
	if cache.readJSON("ts-deps", snap.baseKey, &idx) {
		for _, probes := range idx.ProbeSets {
			fullKey := tsFullCacheKey(snap.baseKey, evalTSExtProbes(snap.absRoot, snap.bound, probes))
			if hit, ok := readTSCacheEntry(cache, fullKey, snap.bundleHash, len(snap.tsFiles)); ok {
				return hit, true
			}
		}
	}
	return readTSCacheEntry(cache, tsFullCacheKey(snap.baseKey, ""), snap.bundleHash, len(snap.tsFiles))
}

func readTSCacheEntry(cache *diskCache, fullKey, bundleHash string, fileCount int) (langOutput, bool) {
	var cached tsCacheEntry
	if !cache.readJSON("ts", fullKey, &cached) || cached.BundleHash != bundleHash || cached.FileCount != fileCount {
		return langOutput{}, false
	}
	cached.Output.CacheHits = fileCount
	return cached.Output, true
}

func storeTSCache(cache *diskCache, snap tsSnapshot, observed []tsObservedDep, out langOutput) error {
	if cache == nil {
		return nil
	}
	probes, extDigest := digestObservedExtDeps(observed)
	fullKey := tsFullCacheKey(snap.baseKey, extDigest)
	if err := cache.writeJSON("ts", fullKey, tsCacheEntry{BundleHash: snap.bundleHash, FileCount: len(snap.tsFiles), Output: out}); err != nil {
		return err
	}
	if len(probes) == 0 {
		return nil
	}
	return recordTSDepProbeSet(cache, snap.baseKey, probes)
}

func recordTSDepProbeSet(cache *diskCache, baseKey string, probes []tsDepProbe) error {
	target, ok := cache.entryPath("ts-deps", baseKey)
	if !ok {
		return nil
	}
	var idx tsDepIndex
	_ = cache.readJSON("ts-deps", baseKey, &idx)
	for _, existing := range idx.ProbeSets {
		if slices.Equal(existing, probes) {
			return nil
		}
	}
	idx.ProbeSets = append([][]tsDepProbe{probes}, idx.ProbeSets...)
	if len(idx.ProbeSets) > tsMaxDepProbeSets {
		idx.ProbeSets = idx.ProbeSets[:tsMaxDepProbeSets]
	}
	data, err := json.Marshal(idx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	return fileio.WriteFile(target, data, 0600)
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

func runTSAnalyzer(ctx context.Context, snap tsSnapshot, bundleBytes []byte, cache *diskCache, opts BuildOptions) (langOutput, tsObservedDepsFile, error) {
	runnerPath, cfgPath, snapRoot, respPath, depsPath, cleanup, err := prepareTSRunFiles(snap, bundleBytes, cache)
	if err != nil {
		return langOutput{}, tsObservedDepsFile{}, err
	}
	defer cleanup()
	res, err := gate.RunCommand(ctx, snapRoot, []string{"node", runnerPath, cfgPath}, gate.Options{IdleTimeout: opts.IdleTimeout, Clock: opts.Clock})
	if err != nil {
		if checkContext(ctx) != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return langOutput{}, tsObservedDepsFile{}, err
		}
		return langOutput{}, tsObservedDepsFile{}, fmt.Errorf("codegraph: ts analyzer failed: %w: %s", err, strings.TrimSpace(string(res.Stderr)))
	}
	out, err := readTSBatchResponse(respPath)
	if err != nil {
		return langOutput{}, tsObservedDepsFile{}, err
	}
	return out, readTSObservedDeps(depsPath), nil
}

func prepareTSRunFiles(snap tsSnapshot, bundleBytes []byte, cache *diskCache) (runnerPath, cfgPath, snapRoot, respPath, depsPath string, cleanup func(), err error) {
	scriptPath, runDir, cleanup, err := initTSRunDir(bundleBytes, cache)
	if err != nil {
		return "", "", "", "", "", nil, err
	}
	ok := false
	defer func() {
		if !ok {
			cleanup()
		}
	}()
	snapRoot = filepath.Join(runDir, "snap")
	if err = os.MkdirAll(snapRoot, 0700); err != nil {
		return "", "", "", "", "", nil, err
	}
	if realSnap, serr := filepath.EvalSymlinks(snapRoot); serr == nil {
		snapRoot = realSnap
	}
	if err = writeTSSnapshotFiles(snapRoot, snap.links, snap.nmDirs, snap.ctxFiles, snap.tsFiles); err != nil {
		return "", "", "", "", "", nil, err
	}
	reqPath, respPath := filepath.Join(runDir, "request.json"), filepath.Join(runDir, "response.json")
	runnerPath, cfgPath, depsPath = filepath.Join(runDir, "runner.mjs"), filepath.Join(runDir, "runner.json"), filepath.Join(runDir, "deps.json")
	if err = writeTSRunnerFiles(reqPath, runnerPath, cfgPath, scriptPath, respPath, depsPath, runDir, snapRoot, snap); err != nil {
		return "", "", "", "", "", nil, err
	}
	ok = true
	return runnerPath, cfgPath, snapRoot, respPath, depsPath, cleanup, nil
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

func writeTSRunnerFiles(reqPath, runnerPath, cfgPath, scriptPath, respPath, depsPath, runDir, snapRoot string, snap tsSnapshot) error {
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
	var allowedExt, wsDsts []string
	for _, l := range snap.links {
		if l.WorkspaceRel != "" {
			wsDsts = append(wsDsts, l.DstRel)
		} else if l.ExternalSrc != "" {
			allowedExt = append(allowedExt, l.ExternalSrc)
		}
	}
	cfgBytes, err := json.Marshal(tsRunnerConfig{
		Script: scriptPath, Request: reqPath, Response: respPath, Deps: depsPath,
		SnapRoot: snapRoot, RealRoot: snap.bound.realRoot, RunDir: runDir, Prepared: snap.bound.targets(),
		AllowedExt: allowedExt, WSDsts: wsDsts, Links: materializeNodeModulesLinks(snapRoot, snap.links),
	})
	if err != nil {
		return err
	}
	return fileio.WriteFile(cfgPath, cfgBytes, 0600)
}

func writeTSSnapshotFiles(snapRoot string, links []tsPlannedLink, nmDirs []string, groups ...[]sourceFile) error {
	for _, nm := range nmDirs {
		if err := os.MkdirAll(filepath.Join(snapRoot, filepath.FromSlash(nm)), 0700); err != nil {
			return err
		}
	}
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

func readTSObservedDeps(depsPath string) tsObservedDepsFile {
	data, err := fileio.ReadFile(depsPath)
	if err != nil {
		return tsObservedDepsFile{Inconsistent: true}
	}
	var out tsObservedDepsFile
	if json.Unmarshal(data, &out) != nil {
		return tsObservedDepsFile{Inconsistent: true}
	}
	return out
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

func computeTSBaseKey(bundleHash, realRoot string, tsFiles, ctxFiles []sourceFile, links []tsPlannedLink, nmDirs []string) string {
	parts := make([][]byte, 0, 6+len(tsFiles)*2+len(ctxFiles)*2+len(links)*3+len(nmDirs))
	parts = append(parts, []byte(tsCacheVersion), []byte(bundleHash))
	for _, f := range tsFiles {
		parts = append(parts, []byte(f.RelPath), []byte(f.Hash))
	}
	parts = append(parts, []byte("ts-ctx"))
	for _, cf := range ctxFiles {
		parts = append(parts, []byte(cf.RelPath), []byte(cf.Hash))
	}
	parts = append(parts, []byte("ts-links"))
	for _, l := range links {
		if l.WorkspaceRel != "" {
			parts = append(parts, []byte("ws"), []byte(l.DstRel), []byte(l.WorkspaceRel))
		} else if l.ExternalSrc != "" {
			parts = append(parts, []byte("ext"), []byte(l.DstRel), []byte(normalizeRealpathTarget(realRoot, l.ExternalSrc)))
		}
	}
	parts = append(parts, []byte("ts-nm"))
	for _, nm := range nmDirs {
		parts = append(parts, []byte(nm))
	}
	return sha256Hex(parts...)
}

func tsFullCacheKey(baseKey, extDigest string) string {
	return sha256Hex([]byte(tsCacheVersion), []byte(baseKey), []byte(extDigest))
}
