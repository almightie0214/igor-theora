import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { relative, resolve } from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { buildTSAnalyzer } from './build-codegraph-ts.mjs';

const webDir = resolve(fileURLToPath(new URL('..', import.meta.url)));
const repoRoot = resolve(webDir, '..');
const bundlePath = resolve(repoRoot, 'core/codegraph/dist/ts_analyzer.mjs');
const chromiumModule = 'web/e2e/chromium.ts';
const suites = [
  ['web/src/screens/accounts/accounts.browser.test.ts', 'web/src/screens/accounts/settings.tsx'],
  ['web/src/screens/chat-models/surface.browser.test.ts', 'web/src/screens/chat-models/index.ts'],
  ['web/src/screens/chat/reading.browser.test.ts', 'web/src/screens/chat/ChatReading.tsx'],
  ['web/src/screens/roles-models/reorder.browser.test.ts', 'web/src/screens/roles-models/settings.tsx'],
  ['web/src/screens/push/record.browser.test.ts', 'web/src/screens/push/browser.ts'],
];

function sourceFiles(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap(entry => {
    const abs = resolve(dir, entry.name);
    if (entry.isDirectory()) return sourceFiles(abs);
    return /\.tsx?$/.test(entry.name) ? [relative(repoRoot, abs).split('\\').join('/')] : [];
  });
}

function analyzeWeb() {
  const workDir = mkdtempSync(resolve(tmpdir(), 'theora-browser-graph-'));
  try {
    const reqPath = resolve(workDir, 'request.json'), resPath = resolve(workDir, 'response.json');
    const files = [...sourceFiles(resolve(webDir, 'src')), ...sourceFiles(resolve(webDir, 'e2e'))];
    writeFileSync(reqPath, JSON.stringify({ root: repoRoot, files }), 'utf8');
    const res = spawnSync(process.execPath, [bundlePath, reqPath, resPath], { cwd: workDir, encoding: 'utf8', maxBuffer: 64 << 20 });
    assert.equal(res.status, 0, `bundle exited ${res.status}\nstderr:\n${res.stderr}`);
    return JSON.parse(readFileSync(resPath, 'utf8'));
  } finally {
    rmSync(workDir, { recursive: true, force: true });
  }
}

// Everything that reaches a non-<init> declaration of the module (a re-export barrel has only
// <init>). A test file's own <init> imports its static dependencies, so their <init> nodes would
// be reached without the describe hook call.
function reverseReach(data, module) {
  const callers = new Map();
  for (const e of data.edges) {
    if (!callers.has(e.to)) callers.set(e.to, []);
    callers.get(e.to).push(e.from);
  }
  const own = data.decls.filter(d => d.file === module);
  assert.ok(own.length > 0, `expected declarations in ${module}`);
  const named = own.filter(d => d.kind !== 'init');
  const start = (named.length > 0 ? named : own).map(d => d.id);
  const seen = new Set(start), queue = [...start];
  while (queue.length > 0) {
    for (const from of callers.get(queue.pop()) ?? []) {
      if (!seen.has(from)) { seen.add(from); queue.push(from); }
    }
  }
  return seen;
}

test('every browser test case reverse-reaches its screen module and chromiumExecutable through describe hooks', async () => {
  if (!statSync(bundlePath, { throwIfNoEntry: false })?.isFile()) await buildTSAnalyzer();
  const data = analyzeWeb();
  const fromChromium = reverseReach(data, chromiumModule);
  for (const [testFile, screen] of suites) {
    const cases = data.decls.filter(d => d.file === testFile && d.kind === 'test');
    assert.ok(cases.length > 0, `expected test cases in ${testFile}`);
    const fromScreen = reverseReach(data, screen);
    for (const c of cases) {
      assert.ok(fromScreen.has(c.id), `${screen} does not reach ${c.id}`);
      assert.ok(fromChromium.has(c.id), `${chromiumModule} does not reach ${c.id}`);
    }
  }
});
