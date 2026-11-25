import { execFileSync, spawn } from 'node:child_process';
import {
  appendFileSync, mkdirSync, readdirSync, readFileSync, statSync, writeFileSync,
} from 'node:fs';
import { basename, dirname, isAbsolute, posix, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import ts from 'typescript';

export const webDir = resolve(fileURLToPath(new URL('..', import.meta.url)));
export const repoRoot = resolve(webDir, '..');
export const BROWSER_TEST_GLOB = 'src/**/*.browser.test.{ts,tsx}';
export const VITEST_JUNIT_REL = 'test-results/junit/vitest.xml';
export const BROWSER_JUNIT_REL = 'test-results/junit/browser.xml';
export const E2E_JUNIT_REL = 'test-results/junit/e2e.xml';

const FULL_TRIGGER_FILES = new Set([
  'web/e2e/owners.json', 'web/package.json', 'web/package-lock.json',
  'web/vitest.config.ts', 'web/eslint.config.js', 'web/playwright.config.ts',
  'web/tsconfig.json', 'web/vite.config.ts',
]);
const SKIP_DIRS = new Set(['node_modules', 'dist', 'test-results', 'playwright-report']);
const SOURCE_EXTS = ['.ts', '.tsx', '.js', '.jsx', '.mjs'];
const TEST_ONLY_NAME_PATTERNS = [
  /\.test\.[^/]+$/, /-fixture\.[^/]+$/, /test-helpers/,
  /(?:^|\/)test-harness/, /(?:^|\/)testData/, /^web\/src\/test-setup\.ts$/,
];

// Same volatile-token rules as core/gate/go_output.go normalizeFailureText.
const RE_ANSI = /\x1b\[[0-9;]*[A-Za-z]/g;
const RE_ENGINE_TEMP = /(?:(?:[A-Za-z]:)?[/\\](?:[^\s"'`<>|()[\]{},;:]*[/\\])?)?\.theora[/\\]tmp[/\\]run-\d+-[^\s"'`<>|()[\]{},;:]*/g;
const RE_UICHECK_PATH = /(?:(?:[A-Za-z]:)?[/\\](?:[^\s"'`<>|()[\]{},;:]*[/\\])?)?\.theora[/\\]evidence[/\\]uicheck[/\\][A-Za-z0-9_]+-\d+(?:[/\\][^\s"'`<>|()[\]{},;:]*)?/g;
const RE_RFC3339 = /\b\d{4}-\d{2}-\d{2}[Tt]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:[Zz]|[+-]\d{2}:\d{2})\b/g;
const RE_CLOCK_TIME = /\b\d{2}:\d{2}:\d{2}(?:\.\d+)?\b/g;
const RE_LOOPBACK_PORT = /((?:\b(?:127\.0\.0\.1|localhost)|\[::1\])):\d+\b/g;
const RE_ELAPSED = /\b(?:\d+m\d+(?:\.\d+)?(?:ns|µs|μs|ms|s)|\d+(?:\.\d+)?(?:ns|µs|μs|ms|s|m))\b/g;
const RE_XML_INVALID_CTRL = /[\x00-\x08\x0B\x0C\x0E-\x1F]/g;

export const toPosix = filePath => filePath.replace(/\\/g, '/');
export const normalizeRepoPath = raw => toPosix(raw.trim()).replace(/^\.\//, '');
export const isMarkdown = filePath => filePath.toLowerCase().endsWith('.md');
export const isBrowserTest = filePath => /^web\/src\/.*\.browser\.test\.tsx?$/.test(filePath);
export const isFullTrigger = filePath => filePath.startsWith('web/scripts/') || FULL_TRIGGER_FILES.has(filePath);
export const isTestOnlyPathName = filePath => TEST_ONLY_NAME_PATTERNS.some(p => p.test(filePath));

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

function expandBraces(pattern) {
  const match = /\{([^{}]+)\}/.exec(pattern);
  if (!match) return [pattern];
  const pre = pattern.slice(0, match.index);
  const suf = pattern.slice(match.index + match[0].length);
  return match[1].split(',').flatMap(opt => expandBraces(`${pre}${opt}${suf}`));
}

function singleGlobToRegExp(pattern) {
  let regex = '^';
  for (let i = 0; i < pattern.length; i++) {
    const ch = pattern[i];
    if (ch === '*' && pattern[i + 1] === '*') {
      const hasSlash = pattern[i + 2] === '/';
      regex += hasSlash ? '(?:.*/)?' : '.*';
      i += hasSlash ? 2 : 1;
    } else if (ch === '*') regex += '[^/]*';
    else if (ch === '?') regex += '[^/]';
    else if ('.+^$()|[]\\{}'.includes(ch)) regex += `\\${ch}`;
    else regex += ch;
  }
  return new RegExp(`${regex}$`);
}

export function matchGlobPattern(pattern, target) {
  const normalized = normalizeRepoPath(target);
  return expandBraces(pattern).some(exp => singleGlobToRegExp(exp).test(normalized));
}

export function matchGlobList(patterns, target) {
  let matched = false;
  for (const pattern of patterns) {
    const negate = pattern.startsWith('!');
    if (matchGlobPattern(negate ? pattern.slice(1) : pattern, target)) matched = !negate;
  }
  return matched;
}

function resolveGlobPattern(ownerFile, rawPattern) {
  const negate = rawPattern.startsWith('!');
  const body = negate ? rawPattern.slice(1) : rawPattern;
  const resolved = body.startsWith('/')
    ? posix.normalize(`web${body}`)
    : posix.normalize(posix.join(posix.dirname(ownerFile), body));
  const clean = resolved.replace(/^\.\//, '');
  return negate ? `!${clean}` : clean;
}

export const isRegularFile = absPath => statSync(absPath, { throwIfNoEntry: false })?.isFile() === true;
const isDirectory = absPath => statSync(absPath, { throwIfNoEntry: false })?.isDirectory() === true;
export const repoFileExists = filePath => isRegularFile(resolve(repoRoot, filePath));

function walkRepoDir(rootDir, relDir, outFiles) {
  const absDir = resolve(rootDir, relDir);
  if (!isDirectory(absDir)) return;
  for (const entry of readdirSync(absDir, { withFileTypes: true })) {
    if (SKIP_DIRS.has(entry.name)) continue;
    const relPath = posix.join(relDir, entry.name);
    if (entry.isDirectory()) walkRepoDir(rootDir, relPath, outFiles);
    else if (entry.isFile()) outFiles.add(relPath);
  }
}

function resolveModuleSpecifier(fromFile, rawSpec, rootDir, allFiles) {
  const cleanSpec = rawSpec.split(/[?#]/, 1)[0];
  if (!cleanSpec || (!cleanSpec.startsWith('.') && !cleanSpec.startsWith('/'))) return null;
  const base = cleanSpec.startsWith('/')
    ? posix.normalize(`web${cleanSpec}`)
    : posix.normalize(posix.join(posix.dirname(fromFile), cleanSpec));
  const candidates = [base, ...SOURCE_EXTS.map(e => `${base}${e}`), ...SOURCE_EXTS.map(e => `${base}/index${e}`)];
  return candidates.find(c => allFiles.has(c) || isRegularFile(resolve(rootDir, c))) ?? null;
}

function isStringToken(node) {
  return ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node);
}

function isTemplateTextNode(node) {
  return isStringToken(node) || ts.isTemplateHead(node) || ts.isTemplateMiddle(node) || ts.isTemplateTail(node);
}

function extractStringLiterals(node) {
  if (isStringToken(node)) return [node.text];
  if (ts.isArrayLiteralExpression(node)) return node.elements.filter(isStringToken).map(e => e.text);
  return [];
}

function extractDirectImportSpec(node) {
  if ((ts.isImportDeclaration(node) || ts.isExportDeclaration(node))
    && node.moduleSpecifier && ts.isStringLiteral(node.moduleSpecifier)) {
    return node.moduleSpecifier.text;
  }
  if (ts.isCallExpression(node) && node.expression.kind === ts.SyntaxKind.ImportKeyword
    && node.arguments.length > 0 && ts.isStringLiteral(node.arguments[0])) {
    return node.arguments[0].text;
  }
  return null;
}

function isImportMetaGlobCall(node) {
  if (!ts.isCallExpression(node) || !ts.isPropertyAccessExpression(node.expression)) return false;
  if (node.expression.name.text !== 'glob') return false;
  const target = node.expression.expression;
  return ts.isMetaProperty(target) && target.keywordToken === ts.SyntaxKind.ImportKeyword;
}

function collectBrowserStringTargets(text, fromFile, rootDir, allFiles, out) {
  for (const match of text.matchAll(/['"`](\/src\/[^'"`\s]+)['"`]/g)) {
    const resolved = resolveModuleSpecifier(fromFile, match[1], rootDir, allFiles);
    if (resolved) out.add(resolved);
  }
}

function scanSourceFile(filePath, rootDir, allFiles) {
  const content = readFileSync(resolve(rootDir, filePath), 'utf8');
  const kind = filePath.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS;
  const sf = ts.createSourceFile(filePath, content, ts.ScriptTarget.Latest, false, kind);
  const directImports = new Set(), globs = [], browserEntries = new Set();
  const browserTest = isBrowserTest(filePath);

  const visit = node => {
    const spec = extractDirectImportSpec(node);
    if (spec) {
      const resolved = resolveModuleSpecifier(filePath, spec, rootDir, allFiles);
      if (resolved) directImports.add(resolved);
    } else if (isImportMetaGlobCall(node) && node.arguments.length > 0) {
      const patterns = extractStringLiterals(node.arguments[0]).map(p => resolveGlobPattern(filePath, p));
      if (patterns.length > 0) globs.push({ owner: filePath, patterns });
    } else if (browserTest && isTemplateTextNode(node)) {
      collectBrowserStringTargets(node.text, filePath, rootDir, allFiles, browserEntries);
    }
    ts.forEachChild(node, visit);
  };
  visit(sf);
  return { directImports, globs, browserEntries };
}

function walkClosure(starts, importsMap) {
  const visited = new Set(starts);
  const queue = [...visited];
  while (queue.length > 0) {
    for (const dep of importsMap.get(queue.shift()) ?? []) {
      if (!visited.has(dep)) {
        visited.add(dep);
        queue.push(dep);
      }
    }
  }
  return visited;
}

function collectWebFiles(rootDir) {
  const allFiles = new Set();
  walkRepoDir(rootDir, 'web/src', allFiles);
  walkRepoDir(rootDir, 'web/e2e', allFiles);
  if (isRegularFile(resolve(rootDir, 'web/fixture-proxy.ts'))) allFiles.add('web/fixture-proxy.ts');
  return allFiles;
}

function classifyWebSrcFiles(allFiles, appReachable, browserEntryReachable) {
  const nonTestSrcFiles = new Set();
  for (const filePath of [...appReachable, ...browserEntryReachable]) {
    if (filePath.startsWith('web/src/')) nonTestSrcFiles.add(filePath);
  }
  const testOnlySrcFiles = new Set();
  for (const filePath of allFiles) {
    if (filePath.startsWith('web/src/') && !isMarkdown(filePath) && !nonTestSrcFiles.has(filePath)) {
      testOnlySrcFiles.add(filePath);
    }
  }
  return { nonTestSrcFiles, testOnlySrcFiles };
}

export function buildWebGraph(rootDir = repoRoot) {
  const allFiles = collectWebFiles(rootDir);
  const imports = new Map(), globs = [], browserEntryTargets = new Set(), browserTestFiles = [];
  for (const filePath of allFiles) {
    if (!filePath.endsWith('.ts') && !filePath.endsWith('.tsx')) continue;
    const scanned = scanSourceFile(filePath, rootDir, allFiles);
    imports.set(filePath, scanned.directImports);
    globs.push(...scanned.globs);
    for (const target of scanned.browserEntries) browserEntryTargets.add(target);
    if (isBrowserTest(filePath)) browserTestFiles.push(filePath);
  }
  for (const glob of globs) {
    const deps = imports.get(glob.owner) ?? new Set();
    for (const candidate of allFiles) {
      if (matchGlobList(glob.patterns, candidate)) deps.add(candidate);
    }
    imports.set(glob.owner, deps);
  }
  const appReachable = walkClosure(['web/src/main.tsx'], imports);
  const browserEntryReachable = walkClosure(browserEntryTargets, imports);
  const browserStaticReachable = walkClosure(browserTestFiles, imports);
  const { nonTestSrcFiles, testOnlySrcFiles } = classifyWebSrcFiles(allFiles, appReachable, browserEntryReachable);
  return {
    allFiles, imports, globs, appReachable, browserEntryReachable,
    browserStaticReachable, nonTestSrcFiles, testOnlySrcFiles,
  };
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

function findE2ECandidateReason(paths, { graph, getGoDeps, fileExists }) {
  const nonWeb = [];
  for (const filePath of paths) {
    if (isWebE2ECandidate(filePath, graph)) return filePath;
    if (!filePath.startsWith('web/')) nonWeb.push(filePath);
  }
  if (nonWeb.length === 0) return null;
  const goDeps = getGoDeps();
  return nonWeb.find(filePath => isGoE2ECandidate(filePath, goDeps, fileExists)) ?? null;
}

export function planE2E(input, options = {}) {
  const fileExists = options.fileExists ?? defaultFileExists;
  const getGoDeps = options.getGoDeps ?? (() => options.goDeps ?? loadGoDeps(repoRoot));
  for (const unit of input.units) {
    if (isMarkdown(unit)) continue;
    const isSpec = unit.startsWith('web/e2e/') && /\.spec\.tsx?$/.test(unit);
    if (isSpec && !fileExists(unit)) continue;
    return { mode: 'all', reason: unit };
  }
  const reason = findE2ECandidateReason(nonMarkdownChanges(input).all, { graph: options.graph, getGoDeps, fileExists });
  return reason ? { mode: 'all', reason } : { mode: 'skip' };
}

export function planUICheck(input, options = {}) {
  const fileExists = options.fileExists ?? defaultFileExists;
  const getGoDeps = options.getGoDeps ?? (() => options.goDeps ?? loadGoDeps(repoRoot));
  const reason = findE2ECandidateReason(nonMarkdownChanges(input).all, { graph: options.graph, getGoDeps, fileExists });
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
  if (plan.mode === 'skip') { console.log('skipped'); return 0; }
  const { ESLint } = await import('eslint');
  const eslint = new ESLint({ cwd: webDir, cache: false, warnIgnored: false });
  const results = await eslint.lintFiles(plan.files);
  const output = await (await eslint.loadFormatter('stylish')).format(results);
  if (output.trim()) console.log(output);
  return results.some(r => r.errorCount > 0 || r.fatalErrorCount > 0 || r.warningCount > 0) ? 1 : 0;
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

async function runE2E(input) {
  const plan = planE2E(input, { graph: buildWebGraph(repoRoot), getGoDeps: cachedGoDeps() });
  if (plan.mode === 'skip') { console.log('skipped'); return 0; }
  console.log(`e2e: full (${plan.reason})`);
  return spawnInherited(process.execPath, [resolve(webDir, 'node_modules/@playwright/test/cli.js'), 'test'], webDir);
}

async function runUICheck(input) {
  const plan = planUICheck(input, { graph: buildWebGraph(repoRoot), getGoDeps: cachedGoDeps() });
  if (plan.mode === 'skip') { console.log('skipped'); return 0; }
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
