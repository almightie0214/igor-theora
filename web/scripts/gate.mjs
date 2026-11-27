import { execFileSync, spawn } from 'node:child_process';
import { appendFileSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { basename, dirname, isAbsolute, posix, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  buildWebGraph,
  findUncoveredTestOnlyFiles,
  hasTopLevelSideEffects,
  isBrowserTest,
  isMarkdown,
  isRegularFile,
  isSpecFile,
  isTestOnlyPathName,
  matchGlobList,
  matchGlobPattern,
  matchesTestOnlyGlobs,
  normalizeRepoPath,
  repoFileExists,
  repoRoot,
  screenOf,
  toPosix,
  webDir,
} from './gate-graph.mjs';

export {
  buildWebGraph,
  findUncoveredTestOnlyFiles,
  hasTopLevelSideEffects,
  isBrowserTest,
  isMarkdown,
  isRegularFile,
  isSpecFile,
  isTestOnlyPathName,
  matchGlobList,
  matchGlobPattern,
  matchesTestOnlyGlobs,
  normalizeRepoPath,
  repoFileExists,
  repoRoot,
  screenOf,
  toPosix,
  webDir,
};

export const BROWSER_TEST_GLOB = 'src/**/*.browser.test.{ts,tsx}';
export const VITEST_JUNIT_REL = 'test-results/junit/vitest.xml';
export const BROWSER_JUNIT_REL = 'test-results/junit/browser.xml';
export const E2E_JUNIT_REL = 'test-results/junit/e2e.xml';

// Both embedded bundles npm run build writes: the console shell and the TS declaration analyzer.
export const WEB_BUILD_OUTPUTS = ['cmd/theora/console/dist/index.html', 'core/codegraph/dist/ts_analyzer.mjs'];

const FULL_TRIGGER_FILES = new Set([
  'theora.gate.json', 'theora.check.json',
  'web/e2e/owners.json', 'web/package.json', 'web/package-lock.json',
  'web/vitest.config.ts', 'web/eslint.config.js', 'web/playwright.config.ts',
  'web/tsconfig.json', 'web/vite.config.ts',
]);

// Same volatile-token rules as core/gate/go_output.go normalizeFailureText.
const RE_ANSI = /\x1b\[[0-9;]*[A-Za-z]/g;
const RE_ENGINE_TEMP = /(?:(?:[A-Za-z]:)?[/\\](?:[^\s"'`<>|()[\]{},;:]*[/\\])?)?\.theora[/\\]tmp[/\\]run-\d+-[^\s"'`<>|()[\]{},;:]*/g;
const RE_UICHECK_PATH = /(?:(?:[A-Za-z]:)?[/\\](?:[^\s"'`<>|()[\]{},;:]*[/\\])?)?\.theora[/\\]evidence[/\\]uicheck[/\\][A-Za-z0-9_]+-\d+(?:[/\\][^\s"'`<>|()[\]{},;:]*)?/g;
const RE_RFC3339 = /\b\d{4}-\d{2}-\d{2}[Tt]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:[Zz]|[+-]\d{2}:\d{2})\b/g;
const RE_CLOCK_TIME = /\b\d{2}:\d{2}:\d{2}(?:\.\d+)?\b/g;
const RE_LOOPBACK_PORT = /((?:\b(?:127\.0\.0\.1|localhost)|\[::1\])):\d+\b/g;
const RE_ELAPSED = /\b(?:\d+m\d+(?:\.\d+)?(?:ns|µs|μs|ms|s)|\d+(?:\.\d+)?(?:ns|µs|μs|ms|s|m))\b/g;
const RE_XML_INVALID_CTRL = /[\x00-\x08\x0B\x0C\x0E-\x1F]/g;

export const isFullTrigger = filePath => filePath.startsWith('web/scripts/') || FULL_TRIGGER_FILES.has(filePath);

export function parseChangedFile(text) {
  const modified = [], deleted = [], units = [];
  for (const line of text.split(/\r?\n/)) {
    if (!line || (line[1] !== '\t' && line[1] !== ' ')) continue;
    const filePath = normalizeRepoPath(line.slice(2));
    if (!filePath) continue;
    if (line[0] === 'M') modified.push(filePath);
    else if (line[0] === 'D') deleted.push(filePath);
    else if (line[0] === 'U') units.push(filePath);
  }
  return { modified, deleted, units };
}

export function normalizeFailureText(text) {
  return text
    .replace(RE_ANSI, '')
    .replace(RE_ENGINE_TEMP, '<tmp>')
    .replace(RE_UICHECK_PATH, '<uicheck>')
    .replace(RE_RFC3339, '<time>')
    .replace(RE_CLOCK_TIME, '<time>')
    .replace(RE_LOOPBACK_PORT, '$1:<port>')
    .replace(RE_ELAPSED, '<dur>');
}

export function parseConcatenatedJSON(text) {
  const objects = [];
  let depth = 0, start = -1, inString = false, escaped = false;
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (inString) {
      escaped = !escaped && ch === '\\';
      if (!escaped && ch === '"') inString = false;
      continue;
    }
    if (ch === '"') inString = true;
    else if (ch === '{') {
      if (depth === 0) start = i;
      depth++;
    } else if (ch === '}' && --depth === 0 && start >= 0) {
      objects.push(JSON.parse(text.slice(start, i + 1)));
      start = -1;
    }
  }
  return objects;
}

function addGoPackageFiles(pkg, rootDir, out) {
  if (!pkg.Module?.Main || !pkg.Dir) return;
  const relDir = toPosix(relative(rootDir, pkg.Dir)) || '.';
  const joinRel = file => (relDir === '.' ? toPosix(file) : posix.join(relDir, toPosix(file)));
  out.pkgDirs.add(relDir);
  for (const file of [...(pkg.GoFiles ?? []), ...(pkg.EmbedFiles ?? [])]) out.files.add(joinRel(file));
  for (const pattern of pkg.EmbedPatterns ?? []) {
    const clean = toPosix(pattern).replace(/^all:/, '').replace(/^\.\//, '').replace(/\/+$/, '');
    if (!clean || clean === '.') {
      out.embedPatterns.push(relDir === '.' ? '**' : `${relDir}/**`);
      continue;
    }
    const full = joinRel(clean);
    out.embedPatterns.push(full, `${full}/**`);
  }
}

export function loadGoDeps(rootDir = repoRoot) {
  const stdout = execFileSync('go', ['list', '-deps', '-json', './cmd/theora'], {
    cwd: rootDir, encoding: 'utf8', maxBuffer: 64 * 1024 * 1024,
  });
  const out = { files: new Set(), pkgDirs: new Set(), embedPatterns: [] };
  for (const pkg of parseConcatenatedJSON(stdout)) addGoPackageFiles(pkg, rootDir, out);
  return out;
}

function normalizeOwnerSpec(spec) {
  const clean = normalizeRepoPath(spec);
  return clean.startsWith('web/e2e/') ? clean : posix.join('web/e2e', clean);
}

export function loadE2EOwners(rootDir = repoRoot) {
  const ownersPath = resolve(rootDir, 'web/e2e/owners.json');
  if (!isRegularFile(ownersPath)) return {};
  const raw = JSON.parse(readFileSync(ownersPath, 'utf8'));
  const normalized = {};
  for (const [screen, specs] of Object.entries(raw)) {
    if (Array.isArray(specs)) normalized[screen] = specs.map(normalizeOwnerSpec);
  }
  return normalized;
}

export function listE2ESpecs(graph) {
  return [...graph.allFiles].filter(isSpecFile).sort();
}

const defaultFileExists = repoFileExists;

function nonMarkdownChanges(input) {
  const modified = input.modified.filter(p => !isMarkdown(p));
  const deleted = input.deleted.filter(p => !isMarkdown(p));
  return { modified, deleted, all: [...modified, ...deleted] };
}

export function planLint(input, options = {}) {
  const fileExists = options.fileExists ?? defaultFileExists;
  const { modified, all } = nonMarkdownChanges(input);
  if (all.some(isFullTrigger)) return { mode: 'all', files: ['.'] };
  const files = [...new Set(modified.filter(p => p.startsWith('web/') && fileExists(p)).map(p => p.slice(4)))];
  return files.length === 0 ? { mode: 'skip', files: [] } : { mode: 'files', files };
}

export function planTest(input, options = {}) {
  const fileExists = options.fileExists ?? defaultFileExists;
  const { modified, deleted, all } = nonMarkdownChanges(input);
  if (all.some(isFullTrigger)) return { mode: 'all', related: [] };
  const related = new Set();
  for (const unit of input.units) {
    if (!isMarkdown(unit) && fileExists(unit)) related.add(unit);
  }
  for (const filePath of modified) related.add(filePath);
  for (const filePath of deleted) {
    related.add(filePath);
    for (const glob of options.graph?.globs ?? []) {
      if (matchGlobList(glob.patterns, filePath)) related.add(glob.owner);
    }
  }
  return related.size === 0 ? { mode: 'skip', related: [] } : { mode: 'related', related: [...related] };
}

function isProductionWebSrc(filePath, graph) {
  if (!filePath.startsWith('web/src/')) return false;
  if (graph.nonTestSrcFiles.has(filePath)) return true;
  if (graph.testOnlySrcFiles.has(filePath)) return false;
  return !isTestOnlyPathName(filePath);
}

export function planBrowser(input, options = {}) {
  const fileExists = options.fileExists ?? defaultFileExists;
  const { graph } = options;
  for (const unit of input.units) {
    if (!isMarkdown(unit) && fileExists(unit)) return { mode: 'all', reason: unit };
  }
  for (const filePath of nonMarkdownChanges(input).all) {
    if (isFullTrigger(filePath) || isBrowserTest(filePath)
      || graph.browserStaticReachable.has(filePath) || isProductionWebSrc(filePath, graph)) {
      return { mode: 'all', reason: filePath };
    }
  }
  return { mode: 'skip' };
}

function isWebE2ECandidate(filePath, graph) {
  if (isFullTrigger(filePath)) return true;
  if (filePath === 'web/index.html' || filePath === 'web/fixture-proxy.ts' || filePath.startsWith('web/public/')) return true;
  if (filePath.startsWith('web/e2e/') && !isBrowserTest(filePath)) return true;
  if (graph.lazyGlobs?.some(g => matchGlobList(g.patterns, filePath))) return true;
  if (!filePath.startsWith('web/src/')) return false;
  if (graph.appReachable.has(filePath)) return true;
  return !graph.testOnlySrcFiles.has(filePath) && !isTestOnlyPathName(filePath);
}

function isGoE2ECandidate(filePath, goDeps, fileExists) {
  if (filePath === 'go.mod' || filePath === 'go.sum' || goDeps.files.has(filePath)) return true;
  if (fileExists(filePath)) return false;
  if (filePath.endsWith('.go') && !filePath.endsWith('_test.go') && goDeps.pkgDirs.has(posix.dirname(filePath))) return true;
  return goDeps.embedPatterns.some(p => matchGlobPattern(p, filePath));
}

function isScreenContained(filePath, screen, reverseImports) {
  const routeFile = `web/src/screens/${screen}/route.tsx`;
  const visited = new Set([filePath]);
  const queue = [filePath];
  while (queue.length > 0) {
    const cur = queue.shift();
    for (const imp of reverseImports.get(cur) ?? []) {
      if (screenOf(imp) === screen) {
        if (!visited.has(imp)) { visited.add(imp); queue.push(imp); }
      } else if (!(imp === 'web/src/app/App.tsx' && cur === routeFile)) {
        return false;
      }
    }
  }
  return true;
}

function isGraphNarrowable(filePath, graph) {
  if (!graph.appReachable.has(filePath)) return false;
  if (graph.sideEffectFiles.has(filePath) || graph.opaqueImportFiles.has(filePath)) return false;
  if (graph.routeDirectImports.has(filePath) || graph.globalRegistryTargets.has(filePath)) return false;
  if (graph.lazyGlobReachable?.has(filePath)) return false;
  return !graph.lazyGlobs?.some(g => matchGlobList(g.patterns, filePath));
}

function narrowScreenForFile(filePath, graph, owners, fileExists) {
  const isTsSource = (filePath.endsWith('.ts') || filePath.endsWith('.tsx')) && !filePath.endsWith('.d.ts');
  if (!fileExists(filePath) || !isTsSource) return null;
  const screen = screenOf(filePath);
  if (!screen || !owners[screen]?.length || !isGraphNarrowable(filePath, graph)) return null;
  return isScreenContained(filePath, screen, graph.appReverseImports) ? screen : null;
}

function collectE2EUnitSpecs(units, fileExists) {
  const specs = new Set();
  for (const unit of units) {
    if (isMarkdown(unit)) continue;
    if (!isSpecFile(unit)) return { fullReason: unit, specs };
    if (fileExists(unit)) specs.add(unit);
  }
  return { fullReason: null, specs };
}

function unmappedE2ESpecs(allSpecs, owners) {
  const owned = new Set(Object.values(owners).flat());
  return allSpecs.filter(spec => !owned.has(spec));
}

function addScreenSpecs(selected, specs, fileExists) {
  for (const spec of specs) {
    if (fileExists(spec)) selected.add(spec);
  }
}

function applyWebE2EChanges(paths, ctx, selected) {
  const nonWeb = [];
  for (const filePath of paths) {
    if (isFullTrigger(filePath)) return { fullReason: filePath, nonWeb };
    if (isSpecFile(filePath)) {
      if (ctx.fileExists(filePath)) selected.add(filePath);
      continue;
    }
    if (isWebE2ECandidate(filePath, ctx.graph)) {
      const screen = narrowScreenForFile(filePath, ctx.graph, ctx.owners, ctx.fileExists);
      if (!screen) return { fullReason: filePath, nonWeb };
      addScreenSpecs(selected, [...ctx.owners[screen], ...ctx.unmapped], ctx.fileExists);
      continue;
    }
    if (!filePath.startsWith('web/')) nonWeb.push(filePath);
  }
  return { fullReason: null, nonWeb };
}

export function planE2E(input, options = {}) {
  const fileExists = options.fileExists ?? defaultFileExists;
  const graph = options.graph;
  const getGoDeps = options.getGoDeps ?? (() => options.goDeps ?? loadGoDeps(repoRoot));
  const owners = options.owners ?? loadE2EOwners(repoRoot);
  const allSpecs = options.allSpecs ?? listE2ESpecs(graph);

  const unitRes = collectE2EUnitSpecs(input.units, fileExists);
  if (unitRes.fullReason) return { mode: 'all', reason: unitRes.fullReason };

  const selected = new Set(unitRes.specs);
  const ctx = { graph, owners, fileExists, unmapped: unmappedE2ESpecs(allSpecs, owners) };
  const webRes = applyWebE2EChanges(nonMarkdownChanges(input).all, ctx, selected);
  if (webRes.fullReason) return { mode: 'all', reason: webRes.fullReason };

  if (webRes.nonWeb.length > 0) {
    const goDeps = getGoDeps();
    const goReason = webRes.nonWeb.find(filePath => isGoE2ECandidate(filePath, goDeps, fileExists));
    if (goReason) return { mode: 'all', reason: goReason };
  }
  return selected.size === 0 ? { mode: 'skip' } : { mode: 'specs', specs: [...selected].sort() };
}

function findUICheckReason(paths, { graph, getGoDeps, fileExists }) {
  const nonWeb = [];
  for (const filePath of paths) {
    if (isWebE2ECandidate(filePath, graph)) return filePath;
    if (!filePath.startsWith('web/')) nonWeb.push(filePath);
  }
  if (nonWeb.length === 0) return null;
  const goDeps = getGoDeps();
  return nonWeb.find(filePath => isGoE2ECandidate(filePath, goDeps, fileExists)) ?? null;
}

export function planUICheck(input, options = {}) {
  const fileExists = options.fileExists ?? defaultFileExists;
  const getGoDeps = options.getGoDeps ?? (() => options.goDeps ?? loadGoDeps(repoRoot));
  const reason = findUICheckReason(nonMarkdownChanges(input).all, { graph: options.graph, getGoDeps, fileExists });
  return reason ? { mode: 'all', reason } : { mode: 'skip' };
}

const sanitizeUnitToken = value => String(value ?? '').replace(/[\r\n]+/g, ' ').trim();

function appendUnitLine(unitFile, op, id) {
  if (!unitFile || !id) return;
  mkdirSync(dirname(unitFile), { recursive: true });
  appendFileSync(unitFile, `${op} ${id}\n`, 'utf8');
}

function vitestUnitId(testCase, rootDir = repoRoot) {
  const rawFile = testCase.module?.moduleId || testCase.module?.relativeModuleId || '';
  const file = rawFile ? toPosix(isAbsolute(rawFile) ? relative(rootDir, rawFile) : posix.join('web', rawFile)) : 'unknown';
  return `${sanitizeUnitToken(file)} > ${sanitizeUnitToken(testCase.fullName || testCase.name || 'unknown')}`;
}

export function createVitestUnitReporter(unitFile, rootDir = repoRoot) {
  if (!unitFile) return null;
  return {
    onTestCaseReady: tc => appendUnitLine(unitFile, 'START', vitestUnitId(tc, rootDir)),
    onTestCaseResult: tc => appendUnitLine(unitFile, 'END', vitestUnitId(tc, rootDir)),
  };
}

function playwrightUnitId(test, rootDir = repoRoot) {
  const rawFile = test.location?.file || '';
  const file = rawFile ? toPosix(relative(rootDir, rawFile)) : 'unknown';
  const parts = typeof test.titlePath === 'function' ? test.titlePath().filter(Boolean) : [];
  const base = basename(file);
  const dropFile = parts.length > 1 && (parts[0] === base || parts[0].endsWith(`/${base}`) || parts[0].endsWith(`\\${base}`));
  const name = (dropFile ? parts.slice(1) : parts).join(' > ') || test.title || 'unknown';
  return `${sanitizeUnitToken(file)} > ${sanitizeUnitToken(name)}`;
}

const escapeXml = value => String(value ?? '')
  .replace(RE_XML_INVALID_CTRL, '')
  .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

export function formatOutsideErrorName(error) {
  const raw = (error?.message || error?.value || error?.stack || String(error ?? '')).replace(RE_ANSI, '');
  const firstLine = raw.split(/\r?\n/).map(l => l.trim()).find(Boolean) || 'outside test error';
  return normalizeFailureText(firstLine);
}

export function appendOutsideErrorsToJUnit(junitFile, errors) {
  if (!junitFile || errors.length === 0) return;
  const cases = errors.map(error => {
    const name = formatOutsideErrorName(error);
    const body = (error?.stack || error?.message || error?.value || name).replace(RE_ANSI, '');
    return `<testcase classname="(outside tests)" name="${escapeXml(name)}" time="0">\n<error message="${escapeXml(name)}">${escapeXml(body)}</error>\n</testcase>`;
  }).join('\n');
  const suite = `<testsuite name="(outside tests)" tests="${errors.length}" failures="0" errors="${errors.length}" skipped="0" time="0">\n${cases}\n</testsuite>`;
  mkdirSync(dirname(junitFile), { recursive: true });
  let xml = isRegularFile(junitFile) ? readFileSync(junitFile, 'utf8') : '';
  const closeIdx = xml.lastIndexOf('</testsuites>');
  if (closeIdx >= 0) xml = `${xml.slice(0, closeIdx)}${suite}\n${xml.slice(closeIdx)}`;
  else if (/<testsuites([^>]*)\/>/.test(xml)) xml = xml.replace(/<testsuites([^>]*)\/>/, `<testsuites$1>\n${suite}\n</testsuites>`);
  else xml = `<?xml version="1.0" encoding="UTF-8"?>\n<testsuites>\n${suite}\n</testsuites>\n`;
  writeFileSync(junitFile, xml, 'utf8');
}

function findPlaywrightJUnitFile(config) {
  const baseDir = config?.configFile ? dirname(config.configFile) : webDir;
  for (const entry of config?.reporter ?? []) {
    if (Array.isArray(entry) && entry[0] === 'junit' && entry[1]?.outputFile) return resolve(baseDir, entry[1].outputFile);
  }
  return resolve(webDir, E2E_JUNIT_REL);
}

export default class GatePlaywrightReporter {
  constructor(options = {}) {
    const baseDir = options.configDir || webDir;
    this.unitFile = options.unitFile ?? process.env.THEORA_UNIT_FILE ?? '';
    this.junitFile = options.junitFile ? resolve(baseDir, options.junitFile) : '';
    this.rootDir = options.rootDir ?? repoRoot;
    this.outsideErrors = [];
  }

  printsToStdio() { return false; }
  onBegin(config) { if (!this.junitFile) this.junitFile = findPlaywrightJUnitFile(config); }
  onTestBegin(test) { appendUnitLine(this.unitFile, 'START', playwrightUnitId(test, this.rootDir)); }
  onTestEnd(test) { appendUnitLine(this.unitFile, 'END', playwrightUnitId(test, this.rootDir)); }
  onError(error) { this.outsideErrors.push(error); }
  onExit() { if (this.outsideErrors.length > 0 && this.junitFile) appendOutsideErrorsToJUnit(this.junitFile, this.outsideErrors); }
}

async function runLint(input) {
  const plan = planLint(input);
  const { deleted } = nonMarkdownChanges(input);
  const checkTestOnly = plan.mode !== 'skip' || deleted.some(p => p.startsWith('web/src/'));
  if (!checkTestOnly) { console.log('skipped'); return 0; }
  let failed = false;
  if (plan.mode !== 'skip') {
    const { ESLint } = await import('eslint');
    const eslint = new ESLint({ cwd: webDir, cache: false, warnIgnored: false });
    const results = await eslint.lintFiles(plan.files);
    const output = await (await eslint.loadFormatter('stylish')).format(results);
    if (output.trim()) console.log(output);
    failed = results.some(r => r.errorCount > 0 || r.fatalErrorCount > 0 || r.warningCount > 0);
  }
  const uncovered = findUncoveredTestOnlyFiles(buildWebGraph(repoRoot));
  if (uncovered.length > 0) {
    console.error(`test-only web/src files not matched by eslint testOnlyFiles globs:\n${uncovered.join('\n')}`);
    failed = true;
  }
  return failed ? 1 : 0;
}

async function runVitestSuite(options) {
  const { startVitest } = await import('vitest/node');
  const { configDefaults } = await import('vitest/config');
  const reporters = ['default', ['junit', { outputFile: options.junitFile, addFileAttribute: true }]];
  const unitReporter = createVitestUnitReporter(process.env.THEORA_UNIT_FILE);
  if (unitReporter) reporters.push(unitReporter);
  const cliOptions = {
    root: webDir, run: true, passWithNoTests: options.passWithNoTests,
    exclude: [...configDefaults.exclude, ...(options.extraExclude ?? [])], reporters,
    ...(options.include ? { include: options.include } : {}),
    ...(options.related ? { related: options.related } : {}),
  };
  const prevExitCode = process.exitCode;
  process.exitCode = undefined;
  const vitest = await startVitest('test', [], cliOptions, { configLoader: 'native' });
  if (!vitest) { process.exitCode = prevExitCode; return 1; }
  const modules = vitest.state.getTestModules();
  const failed = Boolean(process.exitCode && process.exitCode !== 0)
    || modules.some(m => !m.ok()) || (vitest.state.getUnhandledErrors?.().length ?? 0) > 0;
  if (modules.length === 0 && !failed) console.log('skipped');
  await vitest.close();
  process.exitCode = prevExitCode;
  return failed ? 1 : 0;
}

async function runTest(input) {
  const graph = input.deleted.some(p => !isMarkdown(p)) ? buildWebGraph(repoRoot) : null;
  const plan = planTest(input, { graph });
  if (plan.mode === 'skip') { console.log('skipped'); return 0; }
  return runVitestSuite({
    junitFile: resolve(webDir, VITEST_JUNIT_REL),
    passWithNoTests: true,
    extraExclude: [BROWSER_TEST_GLOB],
    related: plan.mode === 'related' ? plan.related.map(p => resolve(repoRoot, p)) : undefined,
  });
}

async function runBrowser(input) {
  const plan = planBrowser(input, { graph: buildWebGraph(repoRoot) });
  if (plan.mode === 'skip') { console.log('skipped'); return 0; }
  return runVitestSuite({
    junitFile: resolve(webDir, BROWSER_JUNIT_REL),
    passWithNoTests: false,
    include: [BROWSER_TEST_GLOB],
  });
}

function spawnInherited(cmd, args, cwd) {
  return new Promise((resolveExit, rejectExit) => {
    const child = spawn(cmd, args, { cwd, stdio: 'inherit', env: process.env });
    child.once('error', rejectExit);
    child.once('exit', (code, signal) => resolveExit(code ?? (signal ? 1 : 0)));
  });
}

function cachedGoDeps() {
  let cache;
  return () => (cache ??= loadGoDeps(repoRoot));
}

// Builds both bundles in npm run build order unless both are already regular files; the first failing step's
// exit code ends the build.
export async function ensureWebBuild(options = {}) {
  const fileExists = options.fileExists ?? repoFileExists;
  if (WEB_BUILD_OUTPUTS.every(file => fileExists(file))) return 0;
  const run = options.run ?? spawnInherited;
  const steps = [
    [resolve(webDir, 'node_modules/vite/bin/vite.js'), 'build', '--configLoader', 'native'],
    [resolve(webDir, 'scripts/build-codegraph-ts.mjs')],
  ];
  for (const args of steps) {
    const code = await run(process.execPath, args, webDir);
    if (code !== 0) return code;
  }
  return 0;
}

async function runE2E(input) {
  const plan = planE2E(input, { graph: buildWebGraph(repoRoot), getGoDeps: cachedGoDeps() });
  if (plan.mode === 'skip') { console.log('skipped'); return 0; }
  const built = await ensureWebBuild();
  if (built !== 0) return built;
  const args = [resolve(webDir, 'node_modules/@playwright/test/cli.js'), 'test'];
  if (plan.mode === 'specs') {
    console.log(`e2e: specs (${plan.specs.length})`);
    args.push(...plan.specs.map(spec => spec.slice(4)));
  } else {
    console.log(`e2e: full (${plan.reason})`);
  }
  return spawnInherited(process.execPath, args, webDir);
}

async function runUICheck(input) {
  const plan = planUICheck(input, { graph: buildWebGraph(repoRoot), getGoDeps: cachedGoDeps() });
  if (plan.mode === 'skip') { console.log('skipped'); return 0; }
  const built = await ensureWebBuild();
  if (built !== 0) return built;
  console.log(`uicheck: run (${plan.reason})`);
  return spawnInherited('go', ['run', './cmd/theora', 'uicheck'], repoRoot);
}

export async function runCli(argv) {
  const [command, listFile] = argv;
  if (!command || !listFile) {
    console.error('usage: gate.mjs <lint|test|browser|e2e|uicheck> <changed-file>');
    return 2;
  }
  const input = parseChangedFile(readFileSync(listFile, 'utf8'));
  const runners = { lint: runLint, test: runTest, browser: runBrowser, e2e: runE2E, uicheck: runUICheck };
  if (!runners[command]) {
    console.error(`unknown gate subcommand: ${command}`);
    return 2;
  }
  return runners[command](input);
}

const isMain = process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url);
if (isMain) {
  runCli(process.argv.slice(2)).then(
    code => process.exit(code),
    err => { console.error(err instanceof Error ? err.message : String(err)); process.exit(1); },
  );
}
