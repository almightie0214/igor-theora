import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, resolve } from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { buildTSAnalyzer } from './build-codegraph-ts.mjs';

const webDir = resolve(fileURLToPath(new URL('..', import.meta.url)));
const repoRoot = resolve(webDir, '..');
const bundlePath = resolve(repoRoot, 'core/codegraph/dist/ts_analyzer.mjs');

async function ensureBundle() {
  if (!statSync(bundlePath, { throwIfNoEntry: false })?.isFile()) {
    await buildTSAnalyzer();
  }
}

function writeFiles(dir, files) {
  for (const [rel, body] of Object.entries(files)) {
    const abs = resolve(dir, rel);
    mkdirSync(dirname(abs), { recursive: true });
    writeFileSync(abs, body, 'utf8');
  }
}

function runIsolatedBundle(files, reqFiles) {
  const workDir = mkdtempSync(resolve(tmpdir(), 'theora-cg-ts-resolve-'));
  try {
    const projDir = resolve(workDir, 'proj');
    mkdirSync(projDir, { recursive: true });
    writeFiles(projDir, files);
    const copiedBundle = resolve(workDir, 'ts_analyzer.mjs');
    copyFileSync(bundlePath, copiedBundle);
    const reqPath = resolve(workDir, 'request.json');
    const resPath = resolve(workDir, 'response.json');
    writeFileSync(reqPath, JSON.stringify({ root: projDir, files: reqFiles }), 'utf8');
    const res = spawnSync(process.execPath, [copiedBundle, reqPath, resPath], {
      cwd: workDir,
      encoding: 'utf8',
    });
    assert.equal(res.status, 0, `bundle exited ${res.status}\nstdout:\n${res.stdout}\nstderr:\n${res.stderr}`);
    return { stdout: res.stdout, data: JSON.parse(readFileSync(resPath, 'utf8')) };
  } finally {
    rmSync(workDir, { recursive: true, force: true });
  }
}

function edgeTargets(data, fromID, kind = 'resolved') {
  return data.edges.filter(e => e.from === fromID && e.kind === kind).map(e => e.to);
}

test('built bundle resolves barrel re-exports, async/Promise/Array interface bindings, and JSX without node_modules', async () => {
  await ensureBundle();
  const files = {
    'src/impl.ts': [
      'export function computeTax(n: number): number { return n * 2; }',
      'export default function formatPrice(n: number): string { return String(n); }',
      'export function unusedHelper(): number { return 0; }',
    ].join('\n'),
    'src/barrel.ts': [
      "export * from './impl';",
      "export { computeTax as calcFee, default as renderPrice } from './impl';",
    ].join('\n'),
    'src/consumer.ts': [
      "import { calcFee as runFee, renderPrice } from './barrel';",
      'export function checkout(v: number): string { return renderPrice(runFee(v)); }',
    ].join('\n'),
    'src/store.ts': [
      'export interface Repo { save(id: string): Promise<number>; }',
    ].join('\n'),
    'src/sql-store.ts': [
      "import type { Repo } from './store';",
      'export class SqlRepo implements Repo {',
      '  async save(id: string): Promise<number> { return id.length; }',
      '}',
    ].join('\n'),
    'src/mem-store.ts': [
      "import type { Repo } from './store';",
      'export const memRepo: Repo = {',
      '  async save(id: string): Promise<number> { return id.length + 1; },',
      '};',
    ].join('\n'),
    'src/unrelated.ts': [
      'export class Unrelated {',
      '  save(count: number): boolean { return count > 0; }',
      '}',
    ].join('\n'),
    'src/service.ts': [
      "import type { Repo } from './store';",
      "import { memRepo } from './mem-store';",
      'async function loadRepos(): Promise<Repo[]> { return [memRepo]; }',
      'export async function persistAll(id: string): Promise<number[]> {',
      '  const repos = await loadRepos();',
      '  return Promise.all(repos.map(r => r.save(id)));',
      '}',
      'async function loadOne(): Promise<Repo> { return memRepo; }',
      'export async function persistOne(id: string): Promise<number> {',
      '  const repo = await loadOne();',
      '  return repo.save(id);',
      '}',
    ].join('\n'),
    'src/ui/Button.tsx': [
      'export function ActionButton() { return <button>ok</button>; }',
    ].join('\n'),
    'src/ui/index.ts': [
      "export { ActionButton as PrimaryBtn } from './Button';",
    ].join('\n'),
    'src/ui/Page.tsx': [
      "import { PrimaryBtn } from './index';",
      'export function Page() { return <div><PrimaryBtn /></div>; }',
    ].join('\n'),
  };
  const { stdout, data } = runIsolatedBundle(files, Object.keys(files));
  assert.ok(stdout.includes('ts: src/consumer.ts'), 'expected per-file progress on stdout');

  const checkoutTargets = edgeTargets(data, 'src/consumer.ts#func:checkout');
  assert.ok(checkoutTargets.includes('src/impl.ts#func:computeTax'));
  assert.ok(checkoutTargets.includes('src/impl.ts#func:formatPrice'));
  assert.ok(!checkoutTargets.includes('src/impl.ts#func:unusedHelper'));

  for (const fnID of ['src/service.ts#func:persistAll', 'src/service.ts#func:persistOne']) {
    const targets = edgeTargets(data, fnID);
    assert.ok(targets.includes('src/sql-store.ts#method:SqlRepo.save'), `${fnID} should bind SqlRepo.save`);
    assert.ok(targets.includes('src/mem-store.ts#method:memRepo.save'), `${fnID} should bind memRepo.save`);
    assert.ok(!targets.includes('src/unrelated.ts#method:Unrelated.save'), `${fnID} must not bind incompatible save`);
  }

  const pageTargets = edgeTargets(data, 'src/ui/Page.tsx#func:Page');
  assert.ok(pageTargets.includes('src/ui/Button.tsx#func:ActionButton'));
  assert.equal(data.unresolved.filter(u => u.from === 'src/ui/Page.tsx#func:Page').length, 0);
});

test('built bundle separates query-less asset_imports from ?raw and import.meta.glob in file_patterns', async () => {
  await ensureBundle();
  const files = {
    'public/push-worker.js': "self.addEventListener('push', () => {});\n",
    'src/logo.png': 'PNG\n',
    'src/styles/base.css': 'body { margin: 0; }\n',
    'src/styles/tokens.css': "@import './base.css';\n:root { --c: red; }\n",
    'src/styles/theme.css': "/* @import './ignored.css'; */\n@import url('./tokens.css');\n.x { color: var(--c); }\n",
    'src/styles/lazy.css': "@import './tokens.css';\n.lazy { color: var(--c); }\n",
    'src/assets.ts': [
      "import './styles/theme.css';",
      "import logo from './logo.png';",
      "import workerText from '../public/push-worker.js?raw';",
      "import rawTheme from './styles/theme.css?raw';",
      "export const screens = import.meta.glob(['./screens/*.{ts,tsx}', '!./screens/*.test.tsx'], { eager: true });",
      'export function inspectAssets(): string { return workerText + rawTheme + logo; }',
      "export function loadLazyCss() { return import('./styles/lazy.css'); }",
      "export function loadLazyRaw() { return import('./styles/lazy.css?raw'); }",
    ].join('\n'),
  };
  const { data } = runIsolatedBundle(files, ['src/assets.ts']);

  assert.deepEqual(data.file_patterns['src/assets.ts#var:screens'], [
    'src/screens/*.{ts,tsx}',
    '!src/screens/*.test.tsx',
  ]);
  assert.deepEqual(data.file_patterns['src/assets.ts#var:workerText'], [
    'public/push-worker.js',
  ]);
  assert.deepEqual(data.file_patterns['src/assets.ts#var:rawTheme'], [
    'src/styles/theme.css',
    'src/styles/tokens.css',
    'src/styles/base.css',
  ]);
  assert.deepEqual(data.file_patterns['src/assets.ts#func:loadLazyRaw'], [
    'src/styles/lazy.css',
    'src/styles/tokens.css',
    'src/styles/base.css',
  ]);
  assert.equal(data.file_patterns['src/assets.ts#init:<init>'], undefined);
  assert.equal(data.file_patterns['src/assets.ts#var:logo'], undefined);
  assert.equal(data.file_patterns['src/assets.ts#func:loadLazyCss'], undefined);

  assert.deepEqual(data.asset_imports['src/assets.ts#init:<init>'], [
    'src/styles/theme.css',
    'src/styles/tokens.css',
    'src/styles/base.css',
  ]);
  assert.deepEqual(data.asset_imports['src/assets.ts#var:logo'], [
    'src/logo.png',
  ]);
  assert.deepEqual(data.asset_imports['src/assets.ts#func:loadLazyCss'], [
    'src/styles/lazy.css',
    'src/styles/tokens.css',
    'src/styles/base.css',
  ]);
  assert.equal(data.asset_imports['src/assets.ts#var:workerText'], undefined);
  assert.equal(data.asset_imports['src/assets.ts#var:rawTheme'], undefined);
  assert.equal(data.asset_imports['src/assets.ts#var:screens'], undefined);
  assert.equal(data.asset_imports['src/assets.ts#func:loadLazyRaw'], undefined);

  const inspectTargets = edgeTargets(data, 'src/assets.ts#func:inspectAssets');
  assert.ok(inspectTargets.includes('src/assets.ts#var:workerText'));
  assert.ok(inspectTargets.includes('src/assets.ts#var:rawTheme'));
  assert.ok(inspectTargets.includes('src/assets.ts#var:logo'));

  const empty = runIsolatedBundle({}, []);
  assert.deepEqual(empty.data.asset_imports, {});
});

test('built bundle handles anonymous default classes and tsconfig paths aliases without external misclassification', async () => {
  await ensureBundle();
  const files = {
    'tsconfig.json': JSON.stringify({
      compilerOptions: {
        module: 'ESNext',
        moduleResolution: 'Bundler',
        paths: { '@lib/*': ['./src/lib/*'] },
      },
    }),
    'src/contracts.ts': 'export interface Runner { run(): number; }\n',
    'src/anon.ts': [
      "import type { Runner } from './contracts';",
      'export default class implements Runner {',
      '  run(): number { return 1; }',
      '}',
    ].join('\n'),
    'src/plain-anon.ts': 'export default class { ping(): number { return 7; } }\n',
    'src/use-anon.ts': [
      "import type { Runner } from './contracts';",
      "import Plain from './plain-anon';",
      'export function runViaIface(r: Runner): number { return r.run(); }',
      'export function runPlain(): number { return new Plain().ping(); }',
    ].join('\n'),
    'src/lib/helper.ts': [
      'export function work(): number { return 99; }',
      "console.log('helper-init');",
    ].join('\n'),
    'src/use-alias.ts': [
      "import * as lib from '@lib/helper';",
      'export function use(): number { return lib.work(); }',
      "export function lazyUse() { return import('@lib/helper'); }",
    ].join('\n'),
  };
  const reqFiles = Object.keys(files).filter(f => f.endsWith('.ts'));
  const { data } = runIsolatedBundle(files, reqFiles);

  assert.ok(edgeTargets(data, 'src/use-anon.ts#func:runViaIface').includes('src/anon.ts#method:default.run'));
  assert.ok(edgeTargets(data, 'src/use-anon.ts#func:runPlain').includes('src/plain-anon.ts#method:default.ping'));

  assert.ok(edgeTargets(data, 'src/use-alias.ts#func:use').includes('src/lib/helper.ts#func:work'));
  assert.ok(edgeTargets(data, 'src/use-alias.ts#init:<init>').includes('src/lib/helper.ts#init:<init>'));
  assert.ok(edgeTargets(data, 'src/use-alias.ts#func:lazyUse').includes('src/lib/helper.ts#init:<init>'));
  assert.ok(data.decls.find(d => d.id === 'src/lib/helper.ts#init:<init>')?.body_hash.length > 0);
  assert.equal(data.unresolved.filter(u => u.from === 'src/use-alias.ts#func:use').length, 0);

  const missingAlias = runIsolatedBundle({
    'tsconfig.json': files['tsconfig.json'],
    'src/use-missing.ts': [
      "import * as lib from '@lib/deleted';",
      "import { directFn } from '@lib/deleted';",
      'export function callMissing(): number { return lib.work() + directFn(); }',
    ].join('\n'),
  }, ['src/use-missing.ts']);
  assert.ok(missingAlias.data.unresolved.some(u => u.from === 'src/use-missing.ts#func:callMissing' && u.name === 'work'));
  assert.ok(missingAlias.data.unresolved.some(u => u.from === 'src/use-missing.ts#func:callMissing' && u.name === 'directFn'));
});
