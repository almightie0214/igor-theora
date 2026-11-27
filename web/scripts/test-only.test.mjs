import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, resolve } from 'node:path';
import test from 'node:test';
import { testOnlyFiles } from '../eslint.config.js';
import { buildWebGraph, findUncoveredTestOnlyFiles, matchesTestOnlyGlobs, repoRoot, webDir } from './gate.mjs';

const graph = buildWebGraph(repoRoot);

function withTempDir(fn) {
  const dir = mkdtempSync(resolve(tmpdir(), 'theora-test-only-'));
  try {
    return fn(dir);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

test('all graph-derived test-only web/src files match eslint testOnlyFiles globs', () => {
  assert.ok(graph.testOnlySrcFiles.size > 0, 'expected test-only web/src files in repository');
  assert.deepEqual(findUncoveredTestOnlyFiles(graph, testOnlyFiles), []);
});

test('eager glob registry targets (settings.tsx, detailTab.tsx, route.tsx) are not test-only', () => {
  const registryTargets = [
    'web/src/screens/accounts/settings.tsx',
    'web/src/screens/assistant/settings.tsx',
    'web/src/screens/gestures/settings.tsx',
    'web/src/screens/push/settings.tsx',
    'web/src/screens/roles-models/settings.tsx',
    'web/src/screens/theme/settings.tsx',
    'web/src/screens/decisions/detailTab.tsx',
    'web/src/screens/log/detailTab.tsx',
    'web/src/screens/usage/route.tsx',
  ];
  for (const filePath of registryTargets) {
    assert.ok(graph.appReachable.has(filePath), `expected appReachable to include ${filePath}`);
    assert.ok(graph.nonTestSrcFiles.has(filePath), `expected nonTestSrcFiles to include ${filePath}`);
    assert.ok(!graph.testOnlySrcFiles.has(filePath), `expected testOnlySrcFiles to exclude ${filePath}`);
  }
});

test('browser test page entries (fixture modules, push browser.ts) are browser-entry reachable and not test-only', () => {
  const entries = [
    'web/src/screens/accounts/accounts-fixture.tsx',
    'web/src/screens/chat-models/surface-fixture.tsx',
    'web/src/screens/chat/reading-fixture.tsx',
    'web/src/screens/roles-models/reorder-fixture.tsx',
    'web/src/screens/push/browser.ts',
  ];
  for (const filePath of entries) {
    assert.ok(graph.browserEntryReachable.has(filePath), `expected browserEntryReachable to include ${filePath}`);
    assert.ok(graph.nonTestSrcFiles.has(filePath), `expected nonTestSrcFiles to include ${filePath}`);
    assert.ok(!graph.testOnlySrcFiles.has(filePath), `expected testOnlySrcFiles to exclude ${filePath}`);
  }
});

test('CSS @import targets are reachable from the app and not test-only', () => {
  const importedCss = 'web/src/screens/theme/sample-defaults.css';
  assert.ok(graph.appReachable.has(importedCss));
  assert.ok(graph.nonTestSrcFiles.has(importedCss));
  assert.ok(!graph.testOnlySrcFiles.has(importedCss));
});

test('buildWebGraph and findUncoveredTestOnlyFiles catch uncovered test-only files while keeping registry and browser targets', () => {
  withTempDir(dir => {
    const write = (rel, body) => {
      const abs = resolve(dir, rel);
      mkdirSync(dirname(abs), { recursive: true });
      writeFileSync(abs, body, 'utf8');
    };
    write('web/src/main.tsx', "import './app/App';\n");
    write('web/src/app/App.tsx', "export const r = import.meta.glob('../screens/*/route.tsx', { eager: true });\n");
    write('web/src/screens/settings/route.tsx', "import './contract';\nimport './lazyHost';\nexport default {};\n");
    write('web/src/screens/settings/contract.ts', "export const s = import.meta.glob('../*/settings.tsx', { eager: true });\n");
    write('web/src/screens/accounts/settings.tsx', 'export default {};\n');
    write('web/src/screens/detail/route.tsx', "import './tabs';\nexport default {};\n");
    write('web/src/screens/detail/tabs.ts', "export const t = import.meta.glob('../*/detailTab.tsx', { eager: true });\n");
    write('web/src/screens/log/detailTab.tsx', 'export default {};\n');
    write('web/src/screens/accounts/accounts.browser.test.ts', "export const html = `import '/src/screens/accounts/browserEntry.ts';`;\nexport const direct = '/src/screens/accounts/browserDirect.ts';\n");
    write('web/src/screens/accounts/browserEntry.ts', 'export const ok = true;\n');
    write('web/src/screens/accounts/browserDirect.ts', 'export const ok = true;\n');
    write('web/src/screens/settings/lazyHost.ts', "export const load = () => import.meta.glob('./lazy-*.ts');\n");
    write('web/src/screens/settings/lazy-target.ts', "import { child } from './lazy-child';\nexport const target = child;\n");
    write('web/src/screens/settings/lazy-child.ts', 'export const child = 1;\n');
    write('web/src/screens/usage/test-helpers.tsx', 'export const helper = true;\n');
    write('web/src/screens/usage/fake-helper.ts', 'export const uncovered = true;\n');
    write('web/src/screens/board/stubData.ts', 'export const stub = [];\n');

    const synGraph = buildWebGraph(dir);
    assert.ok(!synGraph.testOnlySrcFiles.has('web/src/screens/accounts/settings.tsx'));
    assert.ok(!synGraph.testOnlySrcFiles.has('web/src/screens/log/detailTab.tsx'));
    assert.ok(!synGraph.testOnlySrcFiles.has('web/src/screens/accounts/browserEntry.ts'));
    assert.ok(!synGraph.testOnlySrcFiles.has('web/src/screens/accounts/browserDirect.ts'));
    assert.ok(!synGraph.testOnlySrcFiles.has('web/src/screens/settings/lazy-target.ts'));
    assert.ok(!synGraph.testOnlySrcFiles.has('web/src/screens/settings/lazy-child.ts'));
    assert.ok(synGraph.testOnlySrcFiles.has('web/src/screens/usage/test-helpers.tsx'));
    assert.deepEqual(findUncoveredTestOnlyFiles(synGraph, testOnlyFiles), [
      'web/src/screens/board/stubData.ts',
      'web/src/screens/usage/fake-helper.ts',
    ]);
  });
  assert.equal(matchesTestOnlyGlobs('web/src/screens/usage/fake-helper.ts', testOnlyFiles), false);
  assert.equal(matchesTestOnlyGlobs('web/src/screens/usage/test-helpers.tsx', testOnlyFiles), true);
});

test('gate.mjs lint runs ESLint and test-only glob check cleanly on repository files', () => {
  withTempDir(dir => {
    const listFile = resolve(dir, 'changed.txt');
    writeFileSync(listFile, 'M\tweb/scripts/test-only.test.mjs\n', 'utf8');
    const res = spawnSync(process.execPath, [resolve(webDir, 'scripts/gate.mjs'), 'lint', listFile], {
      cwd: webDir,
      encoding: 'utf8',
    });
    assert.equal(res.status, 0, `stdout:\n${res.stdout}\nstderr:\n${res.stderr}`);
  });
});
