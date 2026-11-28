import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { EventEmitter } from 'node:events';
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, resolve } from 'node:path';
import { PassThrough } from 'node:stream';
import test from 'node:test';
import { pathToFileURL } from 'node:url';
import { buildTSAnalyzer } from './build-codegraph-ts.mjs';
import {
  buildWebGraph,
  ensureWebBuild,
  normalizeFailureText,
  parseChangedFile,
  planLint,
  repoFileExists,
  repoRoot,
  runE2E,
  runUICheck,
  selectorArgs,
  spawnCapture,
  WEB_BUILD_OUTPUTS,
  webDir,
} from './gate.mjs';

const graph = buildWebGraph(repoRoot);
const realExists = repoFileExists;

function withTempDir(fn) {
  const dir = mkdtempSync(resolve(tmpdir(), 'theora-web-gate-'));
  try {
    return fn(dir);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

async function withTempDirAsync(fn) {
  const dir = mkdtempSync(resolve(tmpdir(), 'theora-web-gate-'));
  try {
    return await fn(dir);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

function recordHarness({ present = WEB_BUILD_OUTPUTS, selectorResult, runCodes = [], junitFile } = {}) {
  const events = [], logs = [], errors = [];
  let runIdx = 0;
  const opts = {
    fileExists: p => present.includes(p),
    runSelector: async (cmd, args, cwd) => {
      events.push({ kind: 'selector', cmd, args, cwd });
      return selectorResult;
    },
    run: async (cmd, args, cwd) => {
      events.push({ kind: 'run', cmd, args, cwd });
      return runCodes[runIdx++] ?? 0;
    },
    log: line => logs.push(line),
    writeErr: chunk => errors.push(chunk),
    junitFile,
  };
  return { opts, events, logs, errors };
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

test('planLint selects full mode for config/script triggers, files for web edits, and skips markdown/non-web', () => {
  const triggers = [
    'theora.gate.json', 'theora.check.json', 'web/scripts/gate.mjs', 'web/scripts/gate-graph.mjs',
    'web/scripts/limits.test.mjs', 'web/e2e/owners.json', 'web/package.json', 'web/package-lock.json',
    'web/eslint.config.js', 'web/playwright.config.ts', 'web/tsconfig.json', 'web/vite.config.ts',
  ];
  for (const filePath of triggers) {
    assert.equal(planLint(parseChangedFile(`M\t${filePath}\n`), { fileExists: realExists }).mode, 'all', filePath);
  }
  assert.deepEqual(
    planLint(parseChangedFile('M\tweb/src/screens/chat/Progress.tsx\n'), { fileExists: realExists }),
    { mode: 'files', files: ['src/screens/chat/Progress.tsx'] },
  );
  for (const skipRaw of [
    'M\tweb/README.md\nD\tdocs/core/DESIGN.md\n',
    'M\tcmd/theora/ui.go\n',
    'M\tweb/src/data/missing.ts\n',
    'D\tweb/src/screens/x/route.tsx\n',
    'U\tweb/src/screens/board/Navigation.test.tsx\n',
  ]) {
    assert.equal(planLint(parseChangedFile(skipRaw), { fileExists: realExists }).mode, 'skip', skipRaw);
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

  assert.equal(repoFileExists('cmd/theora/console/dist'), false);
  assert.equal(repoFileExists('core/codegraph/dist'), false);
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

test('owners.json maps all 28 web/e2e specs 1:1 to valid targets and passes cmd/e2eselect on the repository', () => {
  const e2eDir = resolve(webDir, 'e2e');
  const diskSpecs = readdirSync(e2eDir).filter(name => name.endsWith('.spec.ts')).sort();
  assert.equal(diskSpecs.length, 28, `expected 28 .spec.ts files, got ${diskSpecs.length}`);

  const owners = JSON.parse(readFileSync(resolve(e2eDir, 'owners.json'), 'utf8'));
  assert.deepEqual(Object.keys(owners).sort(), diskSpecs);
  for (const [spec, targets] of Object.entries(owners)) {
    assert.ok(Array.isArray(targets) && targets.length > 0, `${spec} must have non-empty targets`);
    assert.equal(new Set(targets).size, targets.length, `${spec} has duplicate targets`);
  }

  for (const [args, wantMode] of [
    [['-C', repoRoot, 'run', './cmd/e2eselect', '--all'], 'all'],
    [['-C', repoRoot, 'run', './cmd/e2eselect', '-uicheck', '--all'], 'run'],
  ]) {
    const res = spawnSync('go', args, { cwd: repoRoot, encoding: 'utf8' });
    assert.equal(res.status, 0, `go ${args.join(' ')}\nstdout:\n${res.stdout}\nstderr:\n${res.stderr}`);
    assert.equal(JSON.parse(res.stdout).mode, wantMode);
  }

  withTempDir(dir => {
    const skipList = resolve(dir, 'skip.txt');
    writeFileSync(skipList, 'M\tdocs/core/DESIGN.md\n', 'utf8');
    const e2eRes = spawnSync('go', selectorArgs({ listFile: skipList }), { cwd: repoRoot, encoding: 'utf8' });
    assert.equal(e2eRes.status, 0, e2eRes.stderr);
    assert.deepEqual(JSON.parse(e2eRes.stdout), { mode: 'skip' });

    const uiRes = spawnSync('go', selectorArgs({ uicheck: true, listFile: skipList }), { cwd: repoRoot, encoding: 'utf8' });
    assert.equal(uiRes.status, 0, uiRes.stderr);
    assert.deepEqual(JSON.parse(uiRes.stdout), { mode: 'skip' });

    const specList = resolve(dir, 'spec.txt');
    writeFileSync(specList, 'M\tweb/e2e/compare.spec.ts\n', 'utf8');
    const specRes = spawnSync('go', selectorArgs({ listFile: specList }), { cwd: repoRoot, encoding: 'utf8' });
    assert.equal(specRes.status, 0, specRes.stderr);
    assert.deepEqual(JSON.parse(specRes.stdout), { mode: 'specs', specs: ['web/e2e/compare.spec.ts'] });
  });
});

test('cmd/e2eselect selects exact boot-owned specs on boot reach, includes header specs on Header edit, and narrows single-screen edits', async () => {
  if (!repoFileExists(WEB_BUILD_OUTPUTS[1])) await buildTSAnalyzer();
  await withTempDirAsync(async dir => {
    const mainList = resolve(dir, 'main.txt');
    writeFileSync(mainList, 'M\tweb/src/main.tsx\n', 'utf8');
    const mainRes = await spawnCapture('go', selectorArgs({ listFile: mainList }), repoRoot);
    assert.equal(mainRes.code, 0, mainRes.stderr);
    assert.deepEqual(JSON.parse(mainRes.stdout), {
      mode: 'specs',
      specs: [
        'web/e2e/board.spec.ts', 'web/e2e/boot.spec.ts', 'web/e2e/chat-compose.spec.ts',
        'web/e2e/chunks.spec.ts', 'web/e2e/decisions.spec.ts', 'web/e2e/gestures.spec.ts',
        'web/e2e/graph.spec.ts', 'web/e2e/header.spec.ts', 'web/e2e/history.spec.ts',
        'web/e2e/inbox.spec.ts', 'web/e2e/parity.spec.ts', 'web/e2e/push.spec.ts',
        'web/e2e/shell.spec.ts', 'web/e2e/theme.spec.ts', 'web/e2e/usage.spec.ts',
        'web/e2e/workspace.spec.ts',
      ],
    });

    const headerList = resolve(dir, 'header.txt');
    writeFileSync(headerList, 'M\tweb/src/header/Header.tsx\n', 'utf8');
    const headerRes = await spawnCapture('go', selectorArgs({ listFile: headerList }), repoRoot);
    assert.equal(headerRes.code, 0, headerRes.stderr);
    const headerPlan = JSON.parse(headerRes.stdout);
    assert.equal(headerPlan.mode, 'specs');
    for (const want of ['web/e2e/decisions.spec.ts', 'web/e2e/graph.spec.ts', 'web/e2e/history.spec.ts', 'web/e2e/usage.spec.ts']) {
      assert.ok(headerPlan.specs.includes(want), `Header selection missing ${want}`);
    }
    for (const skip of ['web/e2e/compare.spec.ts', 'web/e2e/projects.spec.ts', 'web/e2e/log.spec.ts']) {
      assert.ok(!headerPlan.specs.includes(skip), `Header selection must not include unrelated ${skip}`);
    }

    const compareList = resolve(dir, 'compare.txt');
    writeFileSync(compareList, 'M\tweb/src/screens/compare/CompareScreen.tsx\n', 'utf8');
    const compareRes = await spawnCapture('go', selectorArgs({ listFile: compareList }), repoRoot);
    assert.equal(compareRes.code, 0, compareRes.stderr);
    assert.deepEqual(JSON.parse(compareRes.stdout), { mode: 'specs', specs: ['web/e2e/compare.spec.ts'] });
  });
});

function spawnDelayedStreamChild({ code, stdoutEarly = '', stdoutLate = '', stderrEarly = '', stderrLate = '' }) {
  return () => {
    const child = new EventEmitter();
    child.stdout = new PassThrough();
    child.stderr = new PassThrough();
    queueMicrotask(() => {
      if (stdoutEarly) child.stdout.write(stdoutEarly);
      if (stderrEarly) child.stderr.write(stderrEarly);
      // Emit exit before final pipe chunks arrive, then flush streams and emit close.
      child.emit('exit', code, null);
      queueMicrotask(() => {
        if (stdoutLate) child.stdout.write(stdoutLate);
        if (stderrLate) child.stderr.write(stderrLate);
        child.stdout.end();
        child.stderr.end();
        child.emit('close', code, null);
      });
    });
    return child;
  };
}

test('spawnCapture waits for close so JSON stdout and error stderr arriving after exit are preserved', async () => {
  await withTempDirAsync(async dir => {
    const changedFile = resolve(dir, 'changed.txt');
    const junitFile = resolve(dir, 'junit.xml');
    const pwCli = resolve(webDir, 'node_modules/@playwright/test/cli.js');

    const okRuns = [], okLogs = [], okErrs = [];
    const okSpawn = spawnDelayedStreamChild({
      code: 0,
      stdoutEarly: '{"mode":',
      stdoutLate: '"specs","specs":["web/e2e/compare.spec.ts"]}\n',
    });
    const okCode = await runE2E({ listFile: changedFile }, {
      fileExists: () => true,
      runSelector: (cmd, args, cwd) => spawnCapture(cmd, args, cwd, { spawn: okSpawn }),
      run: async (cmd, args, cwd) => { okRuns.push({ cmd, args, cwd }); return 0; },
      log: line => okLogs.push(line),
      writeErr: chunk => okErrs.push(chunk),
      junitFile,
    });
    assert.equal(okCode, 0, okErrs.join(''));
    assert.deepEqual(okLogs, ['e2e: specs (web/e2e/compare.spec.ts)']);
    assert.deepEqual(okRuns, [{ cmd: process.execPath, args: [pwCli, 'test', 'e2e/compare.spec.ts'], cwd: webDir }]);

    const failErrs = [], failRuns = [];
    const failSpawn = spawnDelayedStreamChild({
      code: 1,
      stderrEarly: 'e2eselect: ',
      stderrLate: 'web/e2e/owners.json missing spec entries: late.spec.ts\n',
    });
    const failCode = await runE2E({ listFile: changedFile }, {
      fileExists: () => true,
      runSelector: (cmd, args, cwd) => spawnCapture(cmd, args, cwd, { spawn: failSpawn }),
      run: async (cmd, args, cwd) => { failRuns.push({ cmd, args, cwd }); return 0; },
      log: () => {},
      writeErr: chunk => failErrs.push(chunk),
      junitFile,
    });
    assert.equal(failCode, 1);
    assert.equal(failErrs.join(''), 'e2eselect: web/e2e/owners.json missing spec entries: late.spec.ts\n');
    assert.deepEqual(failRuns, []);

    const realRes = await spawnCapture(process.execPath, [
      '-e', 'process.stdout.write(JSON.stringify({mode:"skip"})); process.stderr.write("tail-warn\\n");',
    ], repoRoot);
    assert.equal(realRes.code, 0);
    assert.deepEqual(JSON.parse(realRes.stdout), { mode: 'skip' });
    assert.equal(realRes.stderr, 'tail-warn\n');

    await assert.rejects(
      spawnCapture('nonexistent-cmd', [], repoRoot, {
        spawn: () => {
          const child = new EventEmitter();
          child.stdout = new PassThrough();
          child.stderr = new PassThrough();
          queueMicrotask(() => child.emit('error', new Error('spawn ENOENT')));
          return child;
        },
      }),
      /spawn ENOENT/,
    );
  });
});

test('runE2E cleans JUnit on skip, builds when needed, runs selected/full Playwright, and propagates selector errors', async () => {
  await withTempDirAsync(async dir => {
    const junitFile = resolve(dir, 'junit', 'e2e.xml');
    const changedFile = resolve(dir, 'changed.txt');
    mkdirSync(dirname(junitFile), { recursive: true });
    writeFileSync(junitFile, '<testsuites/>', 'utf8');

    // skip removes stale JUnit and does not build console dist when analyzer exists.
    const skip = recordHarness({
      present: [WEB_BUILD_OUTPUTS[1]],
      selectorResult: { code: 0, stdout: '{"mode":"skip"}\n', stderr: '' },
      junitFile,
    });
    assert.equal(await runE2E({ listFile: changedFile }, skip.opts), 0);
    assert.equal(existsSync(junitFile), false, 'skip must remove stale JUnit file');
    assert.deepEqual(skip.logs, ['skipped']);
    assert.equal(skip.events.length, 1);
    assert.equal(skip.events[0].kind, 'selector');
    assert.deepEqual(skip.events[0].args, ['-C', repoRoot, 'run', './cmd/e2eselect', changedFile]);

    // specs mode with missing console dist builds after selector, then runs Playwright with relative spec args.
    const pwCli = resolve(webDir, 'node_modules/@playwright/test/cli.js');
    const specs = recordHarness({
      present: [WEB_BUILD_OUTPUTS[1]],
      selectorResult: { code: 0, stdout: '{"mode":"specs","specs":["web/e2e/compare.spec.ts","web/e2e/usage.spec.ts"]}\n', stderr: '' },
      junitFile,
    });
    assert.equal(await runE2E({ listFile: changedFile }, specs.opts), 0);
    assert.deepEqual(specs.logs, ['e2e: specs (web/e2e/compare.spec.ts, web/e2e/usage.spec.ts)']);
    assert.deepEqual(specs.events.map(e => e.kind), ['selector', 'run', 'run', 'run']);
    assert.deepEqual(specs.events[3], {
      kind: 'run', cmd: process.execPath, args: [pwCli, 'test', 'e2e/compare.spec.ts', 'e2e/usage.spec.ts'], cwd: webDir,
    });

    // all mode with missing analyzer builds BEFORE selector, does not rebuild after, and runs full Playwright.
    const full = recordHarness({
      present: [],
      selectorResult: { code: 0, stdout: '{"mode":"all","reason":"web/src/styles/tokens.css"}\n', stderr: '' },
      runCodes: [0, 0, 5],
      junitFile,
    });
    assert.equal(await runE2E({ all: true }, full.opts), 5);
    assert.deepEqual(full.logs, ['e2e: full (web/src/styles/tokens.css)']);
    assert.deepEqual(full.events.map(e => e.kind), ['run', 'run', 'selector', 'run']);
    assert.deepEqual(full.events[2].args, ['-C', repoRoot, 'run', './cmd/e2eselect', '--all']);
    assert.deepEqual(full.events[3], { kind: 'run', cmd: process.execPath, args: [pwCli, 'test'], cwd: webDir });

    // Non-zero selector exit preserves stderr and stops without building or running Playwright.
    const failed = recordHarness({
      present: [WEB_BUILD_OUTPUTS[1]],
      selectorResult: { code: 1, stdout: '', stderr: 'e2eselect: web/e2e/owners.json missing spec entries: foo.spec.ts\n' },
      junitFile,
    });
    assert.equal(await runE2E({ listFile: changedFile }, failed.opts), 1);
    assert.deepEqual(failed.errors, ['e2eselect: web/e2e/owners.json missing spec entries: foo.spec.ts\n']);
    assert.deepEqual(failed.events.map(e => e.kind), ['selector']);
    assert.deepEqual(failed.logs, []);

    // Pre-build failure when analyzer is missing stops before invoking selector; invalid JSON fails cleanly.
    const preFail = recordHarness({ present: [], runCodes: [7], junitFile });
    assert.equal(await runE2E({ listFile: changedFile }, preFail.opts), 7);
    assert.deepEqual(preFail.events.map(e => e.kind), ['run']);

    const badJson = recordHarness({
      present: WEB_BUILD_OUTPUTS,
      selectorResult: { code: 0, stdout: 'not-json\n', stderr: '' },
      junitFile,
    });
    assert.equal(await runE2E({ listFile: changedFile }, badJson.opts), 1);
    assert.match(badJson.errors.join(''), /invalid JSON output/);
    assert.deepEqual(badJson.events.map(e => e.kind), ['selector']);
  });
});

test('runUICheck invokes cmd/e2eselect -uicheck, skips or builds and runs uicheck, and propagates errors', async () => {
  await withTempDirAsync(async dir => {
    const changedFile = resolve(dir, 'changed.txt');

    const skip = recordHarness({
      present: WEB_BUILD_OUTPUTS,
      selectorResult: { code: 0, stdout: '{"mode":"skip"}\n', stderr: '' },
    });
    assert.equal(await runUICheck({ listFile: changedFile }, skip.opts), 0);
    assert.deepEqual(skip.logs, ['skipped']);
    assert.deepEqual(skip.events, [{
      kind: 'selector', cmd: 'go', args: ['-C', repoRoot, 'run', './cmd/e2eselect', '-uicheck', changedFile], cwd: repoRoot,
    }]);

    const runCase = recordHarness({
      present: [WEB_BUILD_OUTPUTS[1]],
      selectorResult: { code: 0, stdout: '{"mode":"run","reason":"reached console targets"}\n', stderr: '' },
      runCodes: [0, 0, 2],
    });
    assert.equal(await runUICheck({ listFile: changedFile }, runCase.opts), 2);
    assert.deepEqual(runCase.logs, ['uicheck: run (reached console targets)']);
    assert.deepEqual(runCase.events.map(e => e.kind), ['selector', 'run', 'run', 'run']);
    assert.deepEqual(runCase.events[3], {
      kind: 'run', cmd: 'go', args: ['run', './cmd/theora', 'uicheck'], cwd: repoRoot,
    });

    const failed = recordHarness({
      present: WEB_BUILD_OUTPUTS,
      selectorResult: { code: 1, stdout: '', stderr: 'e2eselect: invalid owners\n' },
    });
    assert.equal(await runUICheck({ all: true }, failed.opts), 1);
    assert.deepEqual(failed.errors, ['e2eselect: invalid owners\n']);
    assert.deepEqual(failed.events.map(e => e.kind), ['selector']);
  });
});

test('runCli rejects removed test and browser, unknown, and missing subcommands with exit code 2', () => {
  withTempDir(dir => {
    const listFile = resolve(dir, 'changed.txt');
    writeFileSync(listFile, 'M\tweb/src/screens/chat/Progress.tsx\n', 'utf8');
    const gate = resolve(webDir, 'scripts/gate.mjs');
    for (const command of ['test', 'browser', 'nope']) {
      const res = spawnSync(process.execPath, [gate, command, listFile], { cwd: webDir, encoding: 'utf8' });
      assert.equal(res.status, 2, `${command}: stdout:\n${res.stdout}\nstderr:\n${res.stderr}`);
      assert.match(res.stderr, new RegExp(`unknown gate subcommand: ${command}\\b`), command);
      assert.equal(res.stdout, '', `${command} must not run a selector`);
    }
    const usage = spawnSync(process.execPath, [gate, 'lint'], { cwd: webDir, encoding: 'utf8' });
    assert.equal(usage.status, 2);
    assert.match(usage.stderr, /usage: gate\.mjs <lint\|e2e\|uicheck> <changed-file>/);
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
