import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, resolve } from 'node:path';
import test from 'node:test';
import { pathToFileURL } from 'node:url';
import { createVitest } from 'vitest/node';
import {
  buildWebGraph,
  ensureWebBuild,
  findUncoveredTestOnlyFiles,
  hasTopLevelSideEffects,
  listE2ESpecs,
  loadE2EOwners,
  loadGoDeps,
  normalizeFailureText,
  parseChangedFile,
  planBrowser,
  planE2E,
  planLint,
  planTest,
  planUICheck,
  repoFileExists,
  repoRoot,
  VITEST_JUNIT_REL,
  WEB_BUILD_OUTPUTS,
  webDir,
} from './gate.mjs';

const graph = buildWebGraph(repoRoot);
const goDeps = loadGoDeps(repoRoot);
const owners = loadE2EOwners(repoRoot);
const realExists = repoFileExists;

function withTempDir(fn) {
  const dir = mkdtempSync(resolve(tmpdir(), 'theora-web-gate-'));
  try {
    return fn(dir);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

async function relevantVitestModules(relatedPaths) {
  const vitest = await createVitest('test', {
    root: webDir,
    related: relatedPaths.map(p => resolve(repoRoot, p)),
    run: true,
    passWithNoTests: true,
    exclude: ['**/node_modules/**', 'src/**/*.browser.test.{ts,tsx}'],
  }, { configLoader: 'native' });
  try {
    const specs = await vitest.getRelevantTestSpecifications();
    return specs.map(s => s.moduleId.replace(/\\/g, '/'));
  } finally {
    await vitest.close();
  }
}

test('parseChangedFile parses M, D, and U lines and normalizes separators', () => {
  const parsed = parseChangedFile([
    'M\tweb\\src\\screens\\chat\\Progress.tsx',
    'D\t./web/src/screens/x/route.tsx',
    'U\tweb/src/screens/board/Navigation.test.tsx',
    '',
  ].join('\r\n'));
  assert.deepEqual(parsed, {
    modified: ['web/src/screens/chat/Progress.tsx'],
    deleted: ['web/src/screens/x/route.tsx'],
    units: ['web/src/screens/board/Navigation.test.tsx'],
  });
});

test('normalizeFailureText strips volatile paths, timestamps, ports, durations, and ANSI', () => {
  const cases = [
    [
      '\x1b[31mError at http://127.0.0.1:49152/api (28.5s) at 01:49:16\x1b[0m',
      'Error at http://127.0.0.1:<port>/api (<dur>) at <time>',
    ],
    [
      'Failed reading I:\\project\\igor-theora\\.theora\\tmp\\run-5289-gate\\changed-1.txt at 2026-11-25T16:49:17.683Z',
      'Failed reading <tmp> at <time>',
    ],
    [
      'Evidence .theora/evidence/uicheck/abc123-4/shot.png took 1m2.5s on localhost:7470',
      'Evidence <uicheck> took <dur> on localhost:<port>',
    ],
  ];
  for (const [input, want] of cases) {
    assert.equal(normalizeFailureText(input), want);
  }
});

test('full-run triggers force all subcommands to full mode', () => {
  const triggers = [
    'theora.gate.json',
    'theora.check.json',
    'web/scripts/gate.mjs',
    'web/scripts/gate-graph.mjs',
    'web/scripts/limits.test.mjs',
    'web/e2e/owners.json',
    'web/package.json',
    'web/package-lock.json',
    'web/vitest.config.ts',
    'web/eslint.config.js',
    'web/playwright.config.ts',
    'web/tsconfig.json',
    'web/vite.config.ts',
  ];
  for (const filePath of triggers) {
    const input = parseChangedFile(`M\t${filePath}\n`);
    assert.equal(planLint(input, { fileExists: realExists }).mode, 'all', `lint ${filePath}`);
    assert.equal(planTest(input, { graph, fileExists: realExists }).mode, 'all', `test ${filePath}`);
    assert.equal(planBrowser(input, { graph, fileExists: realExists }).mode, 'all', `browser ${filePath}`);
    assert.equal(planE2E(input, { graph, goDeps, fileExists: realExists }).mode, 'all', `e2e ${filePath}`);
    assert.equal(planUICheck(input, { graph, goDeps, fileExists: realExists }).mode, 'all', `uicheck ${filePath}`);
  }
});

async function ensureWebBuildCalls(present, codes = []) {
  const calls = [];
  const code = await ensureWebBuild({
    fileExists: p => present.includes(p),
    run: async (cmd, args, cwd) => {
      calls.push({ cmd, script: args[0], args: args.slice(1), cwd });
      return codes[calls.length - 1] ?? 0;
    },
  });
  return { code, calls };
}

test('ensureWebBuild skips only when both embedded bundles exist and builds both in order otherwise', async () => {
  assert.deepEqual(WEB_BUILD_OUTPUTS, ['cmd/theora/console/dist/index.html', 'core/codegraph/dist/ts_analyzer.mjs']);
  assert.deepEqual(await ensureWebBuildCalls(WEB_BUILD_OUTPUTS), { code: 0, calls: [] });

  const vite = resolve(webDir, 'node_modules/vite/bin/vite.js');
  const analyzer = resolve(webDir, 'scripts/build-codegraph-ts.mjs');
  assert.ok(realExists('web/node_modules/vite/bin/vite.js') && realExists('web/scripts/build-codegraph-ts.mjs'));
  const both = [
    { cmd: process.execPath, script: vite, args: ['build', '--configLoader', 'native'], cwd: webDir },
    { cmd: process.execPath, script: analyzer, args: [], cwd: webDir },
  ];
  for (const present of [[], [WEB_BUILD_OUTPUTS[0]], [WEB_BUILD_OUTPUTS[1]]]) {
    assert.deepEqual(await ensureWebBuildCalls(present), { code: 0, calls: both }, `present: ${present}`);
  }
  assert.deepEqual(await ensureWebBuildCalls([WEB_BUILD_OUTPUTS[1]], [3]), { code: 3, calls: both.slice(0, 1) });
  assert.deepEqual(await ensureWebBuildCalls([], [0, 4]), { code: 4, calls: both });

  // A directory at an output path is not a built bundle.
  assert.equal(repoFileExists('cmd/theora/console/dist'), false);
  assert.equal(repoFileExists('core/codegraph/dist'), false);
});

const SELECTION_CASES = [
  {
    name: 'U unit test only',
    raw: 'U\tweb/src/screens/board/Navigation.test.tsx\n',
    lint: 'skip',
    test: 'related',
    testIncludes: ['web/src/screens/board/Navigation.test.tsx'],
    browser: 'all',
    e2e: 'all',
    uicheck: 'skip',
  },
  {
    name: 'U browser test only',
    raw: 'U\tweb/src/screens/accounts/accounts.browser.test.ts\n',
    lint: 'skip',
    test: 'related',
    browser: 'all',
    e2e: 'all',
    uicheck: 'skip',
  },
  {
    name: 'deleted U unit is dropped',
    raw: 'U\tweb/src/screens/board/does-not-exist.test.tsx\n',
    lint: 'skip',
    test: 'skip',
    browser: 'skip',
    e2e: 'all',
    uicheck: 'skip',
  },
  {
    name: 'deleted e2e spec U is dropped',
    raw: 'U\tweb/e2e/deleted.spec.ts\n',
    lint: 'skip',
    test: 'skip',
    browser: 'skip',
    e2e: 'skip',
    uicheck: 'skip',
  },
  {
    name: 'web/src/screens/chat/Progress.tsx only',
    raw: 'M\tweb/src/screens/chat/Progress.tsx\n',
    lint: 'files',
    test: 'related',
    testIncludes: ['web/src/screens/chat/Progress.tsx'],
    browser: 'all',
    e2e: 'all',
    uicheck: 'all',
  },
  {
    name: 'core/lang/en/api.json only',
    raw: 'M\tcore/lang/en/api.json\n',
    lint: 'skip',
    test: 'related',
    testIncludes: ['core/lang/en/api.json'],
    browser: 'skip',
    e2e: 'all',
    uicheck: 'all',
  },
  {
    name: 'deleted glob target screens/x/route.tsx adds App.tsx owner',
    raw: 'D\tweb/src/screens/x/route.tsx\n',
    lint: 'skip',
    test: 'related',
    testIncludes: ['web/src/app/App.tsx'],
    browser: 'all',
    e2e: 'all',
    uicheck: 'all',
  },
  {
    name: 'deleted Go file and markdown skip lint and browser',
    raw: 'D\tcmd/theora/removed_test.go\nD\tdocs/core/DESIGN.md\n',
    lint: 'skip',
    test: 'related',
    browser: 'skip',
    e2e: 'skip',
    uicheck: 'skip',
  },
  {
    name: 'cmd/theora/ui.go only skips lint and browser, runs e2e and uicheck',
    raw: 'M\tcmd/theora/ui.go\n',
    lint: 'skip',
    test: 'related',
    browser: 'skip',
    e2e: 'all',
    uicheck: 'all',
  },
  {
    name: 'web/src/data/x.ts triggers browser all',
    raw: 'M\tweb/src/data/x.ts\n',
    lint: 'skip',
    test: 'related',
    browser: 'all',
    e2e: 'all',
    uicheck: 'all',
  },
  {
    name: 'barrel index web/src/data/index.ts triggers lint, browser, e2e, and uicheck',
    raw: 'M\tweb/src/data/index.ts\n',
    lint: 'files',
    test: 'related',
    browser: 'all',
    e2e: 'all',
    uicheck: 'all',
  },
  {
    name: 'barrel index web/src/parts/table/index.ts triggers lint, browser, e2e, and uicheck',
    raw: 'M\tweb/src/parts/table/index.ts\n',
    lint: 'files',
    test: 'related',
    browser: 'all',
    e2e: 'all',
    uicheck: 'all',
  },
  {
    name: 'barrel child web/src/parts/controls/Button.tsx triggers lint, browser, e2e, and uicheck',
    raw: 'M\tweb/src/parts/controls/Button.tsx\n',
    lint: 'files',
    test: 'related',
    browser: 'all',
    e2e: 'all',
    uicheck: 'all',
  },
  {
    name: 'barrel child web/src/parts/table/DataTable.tsx triggers lint, browser, e2e, and uicheck',
    raw: 'M\tweb/src/parts/table/DataTable.tsx\n',
    lint: 'files',
    test: 'related',
    browser: 'all',
    e2e: 'all',
    uicheck: 'all',
  },
  {
    name: 'deleted file under all:dist embed pattern triggers e2e and uicheck',
    raw: 'D\tcmd/theora/console/dist/deleted.js\n',
    lint: 'skip',
    test: 'related',
    browser: 'skip',
    e2e: 'all',
    uicheck: 'all',
  },
  {
    name: 'unit test file only skips browser, e2e, and uicheck',
    raw: 'M\tweb/src/screens/board/Navigation.test.tsx\n',
    lint: 'files',
    test: 'related',
    browser: 'skip',
    e2e: 'skip',
    uicheck: 'skip',
  },
  {
    name: 'web/e2e/chromium.ts triggers browser via static import closure',
    raw: 'M\tweb/e2e/chromium.ts\n',
    lint: 'files',
    test: 'related',
    browser: 'all',
    e2e: 'all',
    uicheck: 'all',
  },
  {
    name: 'markdown files are ignored by all web subcommands',
    raw: 'M\tweb/README.md\nM\tweb/e2e/README.md\nD\tdocs/core/DESIGN.md\n',
    lint: 'skip',
    test: 'skip',
    browser: 'skip',
    e2e: 'skip',
    uicheck: 'skip',
  },
];

test('selection table covers U units, related changes, deleted globs, Go deps, browser, and markdown', () => {
  for (const tc of SELECTION_CASES) {
    const input = parseChangedFile(tc.raw);
    const lintPlan = planLint(input, { fileExists: realExists });
    const testPlan = planTest(input, { graph, fileExists: realExists });
    const browserPlan = planBrowser(input, { graph, fileExists: realExists });
    const e2ePlan = planE2E(input, { graph, goDeps, fileExists: realExists });
    const uiPlan = planUICheck(input, { graph, goDeps, fileExists: realExists });

    assert.equal(lintPlan.mode, tc.lint, `${tc.name}: lint`);
    assert.equal(testPlan.mode, tc.test, `${tc.name}: test`);
    if (tc.testIncludes) {
      for (const expected of tc.testIncludes) {
        assert.ok(testPlan.related.includes(expected), `${tc.name}: expected ${expected} in ${testPlan.related}`);
      }
    }
    assert.equal(browserPlan.mode, tc.browser, `${tc.name}: browser`);
    assert.equal(e2ePlan.mode, tc.e2e, `${tc.name}: e2e`);
    assert.equal(uiPlan.mode, tc.uicheck, `${tc.name}: uicheck`);
  }
});

test('module graph follows barrel directory imports and rejects directories as regular files', () => {
  assert.equal(repoFileExists('web/src/data'), false);
  assert.equal(repoFileExists('web/src/data/index.ts'), true);
  assert.equal(planLint(parseChangedFile('M\tweb/src/data\n'), { fileExists: realExists }).mode, 'skip');

  for (const prodFile of [
    'web/src/data/index.ts',
    'web/src/parts/table/index.ts',
    'web/src/parts/controls/index.ts',
    'web/src/parts/surfaces/index.ts',
    'web/src/parts/controls/Button.tsx',
    'web/src/parts/table/DataTable.tsx',
  ]) {
    assert.ok(graph.appReachable.has(prodFile), `expected appReachable to include ${prodFile}`);
    assert.ok(graph.nonTestSrcFiles.has(prodFile), `expected nonTestSrcFiles to include ${prodFile}`);
    assert.ok(!graph.testOnlySrcFiles.has(prodFile), `expected testOnlySrcFiles to exclude ${prodFile}`);
  }
});

test('all: embed pattern deletion triggers e2e and uicheck for tracked console dist file', () => {
  const input = parseChangedFile('D\tcmd/theora/console/dist/.keep\n');
  const deletedExists = p => p !== 'cmd/theora/console/dist/.keep' && realExists(p);
  assert.ok(goDeps.embedPatterns.includes('cmd/theora/console/dist/**'), `embedPatterns: ${goDeps.embedPatterns}`);
  assert.equal(planE2E(input, { graph, goDeps, fileExists: deletedExists }).mode, 'all');
  assert.equal(planUICheck(input, { graph, goDeps, fileExists: deletedExists }).mode, 'all');
});

test('vitest related selection matches Navigation, Progress, api.json, deleted route, and skips Go files', async () => {
  const navPlan = planTest(parseChangedFile('U\tweb/src/screens/board/Navigation.test.tsx\n'), { graph, fileExists: realExists });
  const navSpecs = await relevantVitestModules(navPlan.related);
  assert.ok(navSpecs.some(p => p.endsWith('/web/src/screens/board/Navigation.test.tsx')));

  const progressPlan = planTest(parseChangedFile('M\tweb/src/screens/chat/Progress.tsx\n'), { graph, fileExists: realExists });
  const progressSpecs = await relevantVitestModules(progressPlan.related);
  assert.ok(progressSpecs.some(p => p.endsWith('/web/src/screens/chat/Progress.test.tsx')));
  assert.ok(progressSpecs.length < 150, `expected narrowed related set, got ${progressSpecs.length}`);

  const langPlan = planTest(parseChangedFile('M\tcore/lang/en/api.json\n'), { graph, fileExists: realExists });
  const langSpecs = await relevantVitestModules(langPlan.related);
  assert.ok(langSpecs.some(p => p.endsWith('/web/src/screens/accounts/CliAccounts.test.tsx')));

  const deletedRoutePlan = planTest(parseChangedFile('D\tweb/src/screens/x/route.tsx\n'), { graph, fileExists: realExists });
  assert.ok(deletedRoutePlan.related.includes('web/src/app/App.tsx'));
  const deletedRouteSpecs = await relevantVitestModules(deletedRoutePlan.related);
  const appSpecs = await relevantVitestModules(['web/src/app/App.tsx']);
  assert.deepEqual(deletedRouteSpecs, appSpecs);

  const deletedLangPlan = planTest(parseChangedFile('D\tcore/lang/en/x.json\n'), { graph, fileExists: realExists });
  const deletedLangSpecs = await relevantVitestModules(deletedLangPlan.related);
  assert.ok(deletedLangSpecs.some(p => p.endsWith('/web/src/screens/accounts/CliAccounts.test.tsx')));

  const goSpecs = await relevantVitestModules(['cmd/theora/ui.go']);
  assert.equal(goSpecs.length, 0);

  const deletedGoPlan = planTest(parseChangedFile('D\tcmd/theora/gone.go\nD\tdocs/core/DESIGN.md\n'), { graph, fileExists: realExists });
  const deletedGoSpecs = await relevantVitestModules(deletedGoPlan.related);
  assert.equal(deletedGoSpecs.length, 0);
});

test('gate.mjs test writes START/END to THEORA_UNIT_FILE, omits changed-file path, and skips vitest (outside tests)', () => {
  withTempDir(dir => {
    const listFile = resolve(dir, 'changed-secret-name.txt');
    const unitFile = resolve(dir, 'units.txt');
    writeFileSync(listFile, 'M\tweb/src/test-limits.test.ts\n', 'utf8');

    const res = spawnSync(process.execPath, [resolve(webDir, 'scripts/gate.mjs'), 'test', listFile], {
      cwd: webDir,
      encoding: 'utf8',
      env: { ...process.env, THEORA_UNIT_FILE: unitFile },
    });
    assert.equal(res.status, 0, `stdout:\n${res.stdout}\nstderr:\n${res.stderr}`);
    const combined = `${res.stdout}\n${res.stderr}`;
    assert.ok(!combined.includes('changed-secret-name.txt'), 'must not print changed-file path');
    assert.ok(!combined.includes('START web/'), 'must not print START unit lines to stdout/stderr');
    assert.ok(!combined.includes('END web/'), 'must not print END unit lines to stdout/stderr');

    const unitLines = readFileSync(unitFile, 'utf8').trim().split(/\r?\n/);
    assert.ok(unitLines.some(l => l.startsWith('START web/src/test-limits.test.ts > ')), `unit lines: ${unitLines}`);
    assert.ok(unitLines.some(l => l.startsWith('END web/src/test-limits.test.ts > ')), `unit lines: ${unitLines}`);

    const junitXml = readFileSync(resolve(webDir, VITEST_JUNIT_REL), 'utf8');
    assert.ok(junitXml.includes('file="src/test-limits.test.ts"'), 'vitest junit must include file attribute');
    assert.ok(!junitXml.includes('(outside tests)'), 'vitest junit must not add (outside tests)');
  });
});

test('gate.mjs test prints skipped for Go-only input', () => {
  withTempDir(dir => {
    const listFile = resolve(dir, 'go-only.txt');
    writeFileSync(listFile, 'M\tcmd/theora/ui.go\n', 'utf8');
    const out = execFileSync(process.execPath, [resolve(webDir, 'scripts/gate.mjs'), 'test', listFile], {
      cwd: webDir,
      encoding: 'utf8',
    });
    assert.match(out, /\bskipped\b/);
    assert.ok(!out.includes('go-only.txt'));
  });
});

test('Playwright reporter records START/END to THEORA_UNIT_FILE and appends (outside tests) on worker teardown error', () => {
  withTempDir(dir => {
    const junitFile = resolve(dir, 'e2e.xml');
    const unitFile = resolve(dir, 'pw-units.txt');
    const gatePath = resolve(webDir, 'scripts/gate.mjs');
    const pwTestUrl = pathToFileURL(resolve(webDir, 'node_modules/@playwright/test/index.mjs')).href;
    const configFile = resolve(dir, 'playwright.config.mjs');
    const specFile = resolve(dir, 'teardown.spec.mjs');

    writeFileSync(configFile, `export default {
  testDir: ${JSON.stringify(dir)},
  testMatch: 'teardown.spec.mjs',
  workers: 1,
  reporter: [
    ['junit', { outputFile: ${JSON.stringify(junitFile)} }],
    [${JSON.stringify(gatePath)}, { junitFile: ${JSON.stringify(junitFile)}, rootDir: ${JSON.stringify(dir)} }],
  ],
};\n`, 'utf8');

    writeFileSync(specFile, `import { test as base, expect } from ${JSON.stringify(pwTestUrl)};
const test = base.extend({
  brokenWorker: [async ({}, use) => {
    await use('ready');
    throw new Error('worker fixture teardown boom at 127.0.0.1:43210 after 1.25s');
  }, { scope: 'worker' }],
});
test('passes before teardown fails', async ({ brokenWorker }) => {
  expect(brokenWorker).toBe('ready');
});
`, 'utf8');

    const pwCli = resolve(webDir, 'node_modules/@playwright/test/cli.js');
    const res = spawnSync(process.execPath, [pwCli, 'test', '--config', configFile], {
      cwd: webDir,
      encoding: 'utf8',
      env: { ...process.env, THEORA_UNIT_FILE: unitFile },
    });
    assert.notEqual(res.status, 0, 'worker teardown error must fail playwright run');
    const combined = `${res.stdout}\n${res.stderr}`;
    assert.ok(!combined.includes('START teardown.spec.mjs > '), 'must not print unit lines to output');
    assert.ok(!combined.includes('END teardown.spec.mjs > '), 'must not print unit lines to output');

    const unitLines = readFileSync(unitFile, 'utf8').trim().split(/\r?\n/);
    assert.ok(unitLines.includes('START teardown.spec.mjs > passes before teardown fails'), `units: ${unitLines}`);
    assert.ok(unitLines.includes('END teardown.spec.mjs > passes before teardown fails'), `units: ${unitLines}`);

    const xml = readFileSync(junitFile, 'utf8');
    assert.ok(xml.includes('classname="(outside tests)"'), `xml:\n${xml}`);
    assert.ok(xml.includes('worker fixture teardown boom at 127.0.0.1:&lt;port&gt; after &lt;dur&gt;'), `xml:\n${xml}`);
    assert.ok(!/<testcase[^>]*classname="\(outside tests\)"[^>]*\bfile=/.test(xml), 'outside tests testcase must omit file attribute');
    assert.ok(xml.includes('<error '), `xml:\n${xml}`);
  });
});

test('owners.json maps single-route screens to existing e2e specs and leaves multi-route specs unmapped', () => {
  const allSpecs = new Set(listE2ESpecs(graph));
  for (const [screen, specs] of Object.entries(owners)) {
    assert.ok(realExists(`web/src/screens/${screen}/route.tsx`), `owner key ${screen} must be a route screen`);
    assert.ok(specs.length > 0, `empty spec list for ${screen}`);
    for (const spec of specs) assert.ok(allSpecs.has(spec), `unknown spec ${spec} for ${screen}`);
  }
  const owned = new Set(Object.values(owners).flat());
  const multiRoute = [
    'board', 'board-goal', 'boot', 'decisions', 'detail', 'detail-return',
    'gestures', 'graph', 'header', 'inbox', 'parity', 'push', 'shell', 'theme',
  ];
  for (const name of multiRoute) {
    const specPath = `web/e2e/${name}.spec.ts`;
    assert.ok(allSpecs.has(specPath) && !owned.has(specPath), `expected ${specPath} to be unmapped`);
  }
});

test('planE2E narrows eligible screen changes and falls back to full with reason otherwise', () => {
  const opts = { graph, goDeps, owners, fileExists: realExists };
  const usagePlan = planE2E(parseChangedFile('M\tweb/src/screens/usage/UsageControls.tsx\n'), opts);
  assert.equal(usagePlan.mode, 'specs');
  for (const want of ['usage', 'graph', 'boot', 'detail-return']) {
    assert.ok(usagePlan.specs.includes(`web/e2e/${want}.spec.ts`), `usage missing ${want}`);
  }
  for (const skip of ['accounts', 'compare', 'workspace']) {
    assert.ok(!usagePlan.specs.includes(`web/e2e/${skip}.spec.ts`), `usage should skip ${skip}`);
  }

  const settingsPlan = planE2E(parseChangedFile('M\tweb/src/screens/settings/RankingSections.tsx\n'), opts);
  assert.equal(settingsPlan.mode, 'specs');
  for (const want of ['settings', 'accounts', 'assistant', 'roles-models', 'push', 'inbox']) {
    assert.ok(settingsPlan.specs.includes(`web/e2e/${want}.spec.ts`), `settings missing ${want}`);
  }
  assert.ok(!settingsPlan.specs.includes('web/e2e/usage.spec.ts'));

  const workspacePlan = planE2E(parseChangedFile('M\tweb/src/screens/workspace/WorkspaceLayout.tsx\n'), opts);
  assert.equal(workspacePlan.mode, 'specs');
  for (const want of ['workspace', 'chat', 'log', 'board', 'detail', 'decisions', 'graph', 'push']) {
    assert.ok(workspacePlan.specs.includes(`web/e2e/${want}.spec.ts`), `workspace missing ${want}`);
  }
  assert.ok(!workspacePlan.specs.includes('web/e2e/usage.spec.ts'));

  const unitSpec = planE2E(parseChangedFile('U\tweb/e2e/detail-return.spec.ts\n'), opts);
  assert.deepEqual(unitSpec, { mode: 'specs', specs: ['web/e2e/detail-return.spec.ts'] });
  assert.equal(planE2E(parseChangedFile('U\t(outside tests)\n'), opts).mode, 'all');
  assert.deepEqual(planE2E(parseChangedFile('M\tweb/e2e/usage.spec.ts\n'), opts), { mode: 'specs', specs: ['web/e2e/usage.spec.ts'] });

  const fullCases = [
    'web/src/screens/usage/route.tsx',
    'web/src/screens/usage/UsageScreen.tsx',
    'web/src/screens/usage/usage.css',
    'web/src/screens/usage/charts/UsageReads.tsx',
    'web/src/screens/board/BoardFocus.tsx',
    'web/src/app/App.tsx',
    'cmd/theora/usage_api.go',
    'core/store/schema.sql',
    'web/src/screens/accounts/settings.tsx',
    'web/src/screens/log/detailTab.tsx',
  ];
  for (const filePath of fullCases) {
    assert.deepEqual(planE2E(parseChangedFile(`M\t${filePath}\n`), opts), { mode: 'all', reason: filePath }, filePath);
  }

  for (const skipFile of [
    'web/src/screens/usage/usage.test.tsx',
    'web/src/screens/usage/test-helpers.tsx',
    'web/src/screens/usage/README.md',
    'docs/core/DESIGN.md',
  ]) {
    const input = parseChangedFile(`M\t${skipFile}\n`);
    assert.equal(planE2E(input, opts).mode, 'skip', `e2e skip ${skipFile}`);
    assert.equal(planUICheck(input, opts).mode, 'skip', `uicheck skip ${skipFile}`);
  }
});

test('hasTopLevelSideEffects and synthetic graph enforce side-effect, dynamic import, and lazy glob rules', () => {
  assert.equal(hasTopLevelSideEffects('export const cfg = { a: 1, b: ["x"] } as const;\nexport function f() { return register(); }\n'), false);
  assert.equal(hasTopLevelSideEffects('export const x = [register()];\n'), true);
  assert.equal(hasTopLevelSideEffects('export const x = { k: f() };\n'), true);
  assert.equal(hasTopLevelSideEffects('register();\n'), true);

  withTempDir(dir => {
    const write = (rel, body) => {
      const abs = resolve(dir, rel);
      mkdirSync(dirname(abs), { recursive: true });
      writeFileSync(abs, body, 'utf8');
    };
    write('web/src/main.tsx', "import './app/App';\n");
    write('web/src/app/App.tsx', "export const routes = import.meta.glob('../screens/*/route.tsx', { eager: true });\n");
    write('web/src/screens/alpha/route.tsx', "import { Screen } from './Screen';\nexport default Screen;\n");
    write('web/src/screens/alpha/Screen.tsx', "import { Pure } from './Pure';\nimport { SideArr } from './SideArr';\nimport { Dyn } from './Dyn';\nimport { Lazy } from './Lazy';\nexport function Screen() { return [Pure, SideArr, Dyn, Lazy]; }\n");
    write('web/src/screens/alpha/Pure.tsx', "export const data = { list: [1, 'a'] } as const;\nexport function Pure() { return data; }\n");
    write('web/src/screens/alpha/SideArr.tsx', "export const SideArr = [register()];\n");
    write('web/src/screens/alpha/Dyn.tsx', "export function Dyn(p: string) { return import(p); }\n");
    write('web/src/screens/alpha/Lazy.tsx', "export const Lazy = () => import.meta.glob('./lazy-*.tsx');\n");
    write('web/src/screens/alpha/lazy-item.tsx', "import { Child } from './lazy-child';\nimport { Shared } from '../beta/Shared';\nexport function Item() { return [Child, Shared]; }\n");
    write('web/src/screens/alpha/lazy-child.tsx', 'export function Child() { return 1; }\n');
    write('web/src/screens/beta/route.tsx', "import { Beta } from './Beta';\nexport default Beta;\n");
    write('web/src/screens/beta/Beta.tsx', "import { Shared } from './Shared';\nexport function Beta() { return Shared(); }\n");
    write('web/src/screens/beta/Shared.tsx', 'export function Shared() { return 2; }\n');
    write('web/src/screens/unowned/route.tsx', "import { Screen } from './Screen';\nexport default Screen;\n");
    write('web/src/screens/unowned/Screen.tsx', "import { Leaf } from './Leaf';\nexport function Screen() { return Leaf(); }\n");
    write('web/src/screens/unowned/Leaf.tsx', 'export function Leaf() { return 1; }\n');
    write('web/e2e/alpha.spec.ts', 'export {};\n');
    write('web/e2e/beta.spec.ts', 'export {};\n');
    write('web/e2e/global.spec.ts', 'export {};\n');
    write('web/e2e/owners.json', JSON.stringify({ alpha: ['alpha.spec.ts'], beta: ['beta.spec.ts'] }));

    const synGraph = buildWebGraph(dir);
    const synOwners = loadE2EOwners(dir);
    const safeExists = rel => { try { return readFileSync(resolve(dir, rel), 'utf8').length >= 0; } catch { return false; } };
    const opts = { graph: synGraph, goDeps: { files: new Set(), pkgDirs: new Set(), embedPatterns: [] }, owners: synOwners, fileExists: safeExists };

    assert.deepEqual(findUncoveredTestOnlyFiles(synGraph), []);
    for (const reachable of [
      'web/src/screens/alpha/lazy-item.tsx',
      'web/src/screens/alpha/lazy-child.tsx',
      'web/src/screens/beta/Shared.tsx',
    ]) {
      assert.ok(synGraph.appReachable.has(reachable), `appReachable ${reachable}`);
      assert.ok(!synGraph.testOnlySrcFiles.has(reachable), `not testOnly ${reachable}`);
      const inp = parseChangedFile(`M\t${reachable}\n`);
      assert.equal(planBrowser(inp, opts).mode, 'all', `browser ${reachable}`);
      assert.equal(planUICheck(inp, opts).mode, 'all', `uicheck ${reachable}`);
    }

    assert.deepEqual(planE2E(parseChangedFile('M\tweb/src/screens/alpha/Pure.tsx\n'), opts), {
      mode: 'specs',
      specs: ['web/e2e/alpha.spec.ts', 'web/e2e/global.spec.ts'],
    });
    for (const full of [
      'web/src/screens/alpha/SideArr.tsx',
      'web/src/screens/alpha/Dyn.tsx',
      'web/src/screens/alpha/Lazy.tsx',
      'web/src/screens/alpha/lazy-item.tsx',
      'web/src/screens/alpha/lazy-child.tsx',
      'web/src/screens/beta/Shared.tsx',
      'web/src/screens/unowned/Leaf.tsx',
    ]) {
      assert.deepEqual(planE2E(parseChangedFile(`M\t${full}\n`), opts), { mode: 'all', reason: full }, full);
    }
  });
});
