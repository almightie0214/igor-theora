import { spawn } from 'node:child_process';
import { appendFileSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { basename, dirname, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  buildWebGraph,
  findUncoveredTestOnlyFiles,
  isMarkdown,
  isRegularFile,
  matchesTestOnlyGlobs,
  normalizeRepoPath,
  repoFileExists,
  repoRoot,
  toPosix,
  webDir,
} from './gate-graph.mjs';

export {
  buildWebGraph,
  findUncoveredTestOnlyFiles,
  isMarkdown,
  isRegularFile,
  matchesTestOnlyGlobs,
  normalizeRepoPath,
  repoFileExists,
  repoRoot,
  toPosix,
  webDir,
};

export const E2E_JUNIT_REL = 'test-results/junit/e2e.xml';

// Both embedded bundles npm run build writes: the console shell and the TS declaration analyzer.
export const WEB_BUILD_OUTPUTS = ['cmd/theora/console/dist/index.html', 'core/codegraph/dist/ts_analyzer.mjs'];
const TS_ANALYZER_OUTPUT = WEB_BUILD_OUTPUTS[1];

const FULL_TRIGGER_FILES = new Set([
  'theora.gate.json', 'theora.check.json',
  'web/e2e/owners.json', 'web/package.json', 'web/package-lock.json',
  'web/eslint.config.js', 'web/playwright.config.ts',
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

function nonMarkdownChanges(input) {
  const modified = input.modified.filter(p => !isMarkdown(p));
  const deleted = input.deleted.filter(p => !isMarkdown(p));
  return { modified, deleted, all: [...modified, ...deleted] };
}

export function planLint(input, options = {}) {
  const fileExists = options.fileExists ?? repoFileExists;
  const { modified, all } = nonMarkdownChanges(input);
  if (all.some(isFullTrigger)) return { mode: 'all', files: ['.'] };
  const files = [...new Set(modified.filter(p => p.startsWith('web/') && fileExists(p)).map(p => p.slice(4)))];
  return files.length === 0 ? { mode: 'skip', files: [] } : { mode: 'files', files };
}

const sanitizeUnitToken = value => String(value ?? '').replace(/[\r\n]+/g, ' ').trim();

function appendUnitLine(unitFile, op, id) {
  if (!unitFile || !id) return;
  mkdirSync(dirname(unitFile), { recursive: true });
  appendFileSync(unitFile, `${op} ${id}\n`, 'utf8');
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

function spawnInherited(cmd, args, cwd) {
  return new Promise((resolveExit, rejectExit) => {
    const child = spawn(cmd, args, { cwd, stdio: 'inherit', env: process.env });
    child.once('error', rejectExit);
    child.once('exit', (code, signal) => resolveExit(code ?? (signal ? 1 : 0)));
  });
}

export function spawnCapture(cmd, args, cwd, options = {}) {
  const spawnFn = options.spawn ?? spawn;
  return new Promise((resolveExit, rejectExit) => {
    const child = spawnFn(cmd, args, { cwd, stdio: ['ignore', 'pipe', 'pipe'], env: process.env });
    let stdout = '', stderr = '';
    child.stdout.setEncoding('utf8');
    child.stderr.setEncoding('utf8');
    child.stdout.on('data', chunk => { stdout += chunk; });
    child.stderr.on('data', chunk => { stderr += chunk; });
    child.once('error', rejectExit);
    child.once('close', (code, signal) => resolveExit({ code: code ?? (signal ? 1 : 0), stdout, stderr }));
  });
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

export function selectorArgs({ uicheck = false, all = false, listFile = '' } = {}) {
  const args = ['-C', repoRoot, 'run', './cmd/e2eselect'];
  if (uicheck) args.push('-uicheck');
  args.push(all ? '--all' : resolve(listFile));
  return args;
}

function isValidDecision(plan, uicheck) {
  if (!plan || typeof plan !== 'object') return false;
  if (uicheck) return plan.mode === 'skip' || plan.mode === 'run';
  if (plan.mode === 'skip' || plan.mode === 'all') return true;
  return plan.mode === 'specs' && Array.isArray(plan.specs) && plan.specs.length > 0
    && plan.specs.every(spec => typeof spec === 'string' && spec.length > 0);
}

async function selectWithE2ESelect(target, { uicheck, fileExists, run, runSelector, writeErr }) {
  let builtAll = false;
  if (!fileExists(TS_ANALYZER_OUTPUT)) {
    const built = await ensureWebBuild({ fileExists, run });
    if (built !== 0) return { code: built, builtAll: false };
    builtAll = true;
  }
  const args = selectorArgs({ uicheck, all: Boolean(target?.all), listFile: target?.listFile ?? '' });
  const res = await runSelector('go', args, repoRoot);
  if (res.stderr) writeErr(res.stderr);
  if (res.code !== 0) {
    if (!res.stderr && res.stdout) writeErr(res.stdout);
    return { code: res.code || 1, builtAll };
  }
  let plan;
  try {
    plan = JSON.parse(res.stdout);
  } catch (err) {
    writeErr(`e2eselect: invalid JSON output: ${err instanceof Error ? err.message : String(err)}\n`);
    return { code: 1, builtAll };
  }
  if (!isValidDecision(plan, uicheck)) {
    writeErr(`e2eselect: invalid decision: ${res.stdout.trim()}\n`);
    return { code: 1, builtAll };
  }
  return { code: 0, plan, builtAll };
}

export async function runE2E(target, options = {}) {
  const fileExists = options.fileExists ?? repoFileExists;
  const run = options.run ?? spawnInherited;
  const runSelector = options.runSelector ?? spawnCapture;
  const log = options.log ?? (line => console.log(line));
  const writeErr = options.writeErr ?? (chunk => process.stderr.write(chunk));
  const junitFile = options.junitFile ?? resolve(webDir, E2E_JUNIT_REL);

  const selected = await selectWithE2ESelect(target, { uicheck: false, fileExists, run, runSelector, writeErr });
  if (selected.code !== 0) return selected.code;
  const { plan, builtAll } = selected;
  if (plan.mode === 'skip') {
    rmSync(junitFile, { force: true });
    log('skipped');
    return 0;
  }
  if (!builtAll) {
    const built = await ensureWebBuild({ fileExists, run });
    if (built !== 0) return built;
  }
  const args = [resolve(webDir, 'node_modules/@playwright/test/cli.js'), 'test'];
  if (plan.mode === 'specs') {
    log(`e2e: specs (${plan.specs.join(', ')})`);
    args.push(...plan.specs.map(spec => (spec.startsWith('web/') ? spec.slice(4) : spec)));
  } else {
    log(`e2e: full (${plan.reason || 'all'})`);
  }
  return run(process.execPath, args, webDir);
}

export async function runUICheck(target, options = {}) {
  const fileExists = options.fileExists ?? repoFileExists;
  const run = options.run ?? spawnInherited;
  const runSelector = options.runSelector ?? spawnCapture;
  const log = options.log ?? (line => console.log(line));
  const writeErr = options.writeErr ?? (chunk => process.stderr.write(chunk));

  const selected = await selectWithE2ESelect(target, { uicheck: true, fileExists, run, runSelector, writeErr });
  if (selected.code !== 0) return selected.code;
  const { plan, builtAll } = selected;
  if (plan.mode === 'skip') {
    log('skipped');
    return 0;
  }
  if (!builtAll) {
    const built = await ensureWebBuild({ fileExists, run });
    if (built !== 0) return built;
  }
  log(`uicheck: run (${plan.reason || 'changed'})`);
  return run('go', ['run', './cmd/theora', 'uicheck'], repoRoot);
}

export async function runCli(argv) {
  const [command, target] = argv;
  if (!command || !target) {
    console.error('usage: gate.mjs <lint|e2e|uicheck> <changed-file>');
    return 2;
  }
  if (command === 'lint') return runLint(parseChangedFile(readFileSync(target, 'utf8')));
  const selectorTarget = target === '--all' ? { all: true } : { listFile: target };
  if (command === 'e2e') return runE2E(selectorTarget);
  if (command === 'uicheck') return runUICheck(selectorTarget);
  console.error(`unknown gate subcommand: ${command}`);
  return 2;
}

const isMain = process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url);
if (isMain) {
  runCli(process.argv.slice(2)).then(
    code => process.exit(code),
    err => { console.error(err instanceof Error ? err.message : String(err)); process.exit(1); },
  );
}
