import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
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

function runBundle(files, reqFiles) {
  const workDir = mkdtempSync(resolve(tmpdir(), 'theora-cg-ts-cases-'));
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
    return JSON.parse(readFileSync(resPath, 'utf8'));
  } finally {
    rmSync(workDir, { recursive: true, force: true });
  }
}

function declByID(data, id) {
  return data.decls.find(d => d.id === id);
}

function edgeTargets(data, fromID) {
  return data.edges.filter(e => e.from === fromID && e.kind === 'resolved').map(e => e.to);
}

test('extracts Vitest, node:test, and Playwright test cases with .each patterns and describe hook propagation', async () => {
  await ensureBundle();
  const baseFiles = {
    'src/helpers.ts': [
      'export function setupDb() { return 1; }',
      'export function closeDb() { return 2; }',
      'export function fetchUser() { return 3; }',
      'export function handleMode(m: string) { return m.length; }',
      'export function makeTitle() { return "dyn"; }',
      'export function runTool() { return 4; }',
      'export function resetBoard() { return 5; }',
      'export function openBoard() { return 6; }',
    ].join('\n'),
    'src/app.test.ts': [
      "import { describe, it, beforeEach, afterEach } from 'vitest';",
      "import { setupDb, closeDb, fetchUser, handleMode, makeTitle } from './helpers';",
      "describe('API client', () => {",
      '  beforeEach(() => { setupDb(); });',
      '  afterEach(() => { closeDb(); });',
      "  it('loads user', () => { fetchUser(); });",
      "  it.each(['fast', 'slow'])('handles %s mode', mode => { handleMode(mode); });",
      '  it(makeTitle(), () => { fetchUser(); });',
      '});',
      "describe('Other', () => {",
      "  it('stays isolated', () => { fetchUser(); });",
      '});',
    ].join('\n'),
    'scripts/cli.test.mjs': [
      "import test from 'node:test';",
      "import { runTool } from '../src/helpers';",
      "test('runs cli', () => { runTool(); });",
    ].join('\n'),
    'e2e/board.spec.ts': [
      "import { test } from '@playwright/test';",
      "import { resetBoard, openBoard } from '../src/helpers';",
      "test.describe('Board', () => {",
      '  test.beforeEach(() => { resetBoard(); });',
      "  test('renders cards', () => { openBoard(); });",
      '});',
    ].join('\n'),
  };
  const data = runBundle(baseFiles, Object.keys(baseFiles));

  const vitestStatic = declByID(data, 'src/app.test.ts#test:API client > loads user');
  assert.equal(vitestStatic?.runner, 'vitest');
  assert.equal(vitestStatic?.test_case, 'API client > loads user');
  const staticEdges = edgeTargets(data, vitestStatic.id);
  assert.ok(staticEdges.includes('src/helpers.ts#func:fetchUser'));
  assert.ok(staticEdges.includes('src/helpers.ts#func:setupDb'));
  assert.ok(staticEdges.includes('src/helpers.ts#func:closeDb'));

  const vitestEach = declByID(data, 'src/app.test.ts#test:re:^API client > handles .* mode$');
  assert.equal(vitestEach?.runner, 'vitest');
  assert.equal(vitestEach?.test_case, 're:^API client > handles .* mode$');
  assert.ok(edgeTargets(data, vitestEach.id).includes('src/helpers.ts#func:setupDb'));
  assert.ok(edgeTargets(data, vitestEach.id).includes('src/helpers.ts#func:handleMode'));

  const vitestDyn = declByID(data, 'src/app.test.ts#test:*');
  assert.equal(vitestDyn?.runner, 'vitest');
  assert.equal(vitestDyn?.test_case, '*');

  const isolated = declByID(data, 'src/app.test.ts#test:Other > stays isolated');
  assert.ok(!edgeTargets(data, isolated.id).includes('src/helpers.ts#func:setupDb'));

  const nodeTest = declByID(data, 'scripts/cli.test.mjs#test:runs cli');
  assert.equal(nodeTest?.runner, 'node-test');
  assert.ok(edgeTargets(data, nodeTest.id).includes('src/helpers.ts#func:runTool'));

  const pwTest = declByID(data, 'e2e/board.spec.ts#test:Board > renders cards');
  assert.equal(pwTest?.runner, 'playwright');
  assert.ok(edgeTargets(data, pwTest.id).includes('src/helpers.ts#func:resetBoard'));
  assert.ok(edgeTargets(data, pwTest.id).includes('src/helpers.ts#func:openBoard'));

  const mutated = runBundle({
    ...baseFiles,
    'src/app.test.ts': baseFiles['src/app.test.ts'].replace('setupDb();', 'setupDb(); closeDb();'),
  }, Object.keys(baseFiles));
  assert.notEqual(declByID(mutated, vitestStatic.id).body_hash, vitestStatic.body_hash);
  assert.equal(declByID(mutated, isolated.id).body_hash, isolated.body_hash);
});

test('computes <init> side-effect hashes, empty pure type BodyHash, and type-erased function BodyHash', async () => {
  await ensureBundle();
  const v1 = runBundle({
    'src/pure.ts': [
      'export interface User { id: string; }',
      'export type UserID = string;',
      'export function add(a: number, b: number): number {',
      '  return a + b;',
      '}',
    ].join('\n'),
    'src/effect.ts': [
      "import { add } from './pure';",
      'console.log(add(1, 2));',
    ].join('\n'),
  }, ['src/pure.ts', 'src/effect.ts']);

  assert.equal(declByID(v1, 'src/pure.ts#type:User')?.body_hash, '');
  assert.ok(declByID(v1, 'src/pure.ts#type:User')?.sig_hash.length > 0);
  assert.equal(declByID(v1, 'src/pure.ts#type:UserID')?.body_hash, '');
  assert.equal(declByID(v1, 'src/pure.ts#init:<init>')?.body_hash, '');
  assert.ok(declByID(v1, 'src/effect.ts#init:<init>')?.body_hash.length > 0);
  assert.ok(edgeTargets(v1, 'src/effect.ts#init:<init>').includes('src/pure.ts#func:add'));

  const v2 = runBundle({
    'src/pure.ts': [
      'export interface User { id: string; name?: string; }',
      'export type UserID = string | number;',
      'export function add(a: UserID, b: UserID): unknown {',
      '  // only comment and type annotations changed',
      '  return (a as number) + (b as number);',
      '}',
    ].join('\n'),
  }, ['src/pure.ts']);

  assert.equal(declByID(v2, 'src/pure.ts#func:add').body_hash, declByID(v1, 'src/pure.ts#func:add').body_hash);
  assert.notEqual(declByID(v2, 'src/pure.ts#func:add').sig_hash, declByID(v1, 'src/pure.ts#func:add').sig_hash);

  const v3 = runBundle({
    'src/pure.ts': 'export function add(a: number, b: number): number { return a - b; }\n',
  }, ['src/pure.ts']);
  assert.notEqual(declByID(v3, 'src/pure.ts#func:add').body_hash, declByID(v1, 'src/pure.ts#func:add').body_hash);

  const opsA = runBundle({
    'src/ops.ts': [
      'function dec(_n: number) { return (_t: unknown, _k?: unknown) => {}; }',
      'function inject(_k: string) { return (_t: unknown, _p?: unknown, _i?: unknown) => {}; }',
      'export function unary(x: number): number { return +x; }',
      'export function step(x: number): number { return x++; }',
      'export class Box {',
      '  x: number = 1;',
      '  constructor(@inject("a") _v: number) {}',
      '  m(): number { return 1; }',
      '  @dec(1) run = () => 0;',
      '}',
    ].join('\n'),
  }, ['src/ops.ts']);
  const opsB = runBundle({
    'src/ops.ts': [
      'function dec(_n: number) { return (_t: unknown, _k?: unknown) => {}; }',
      'function inject(_k: string) { return (_t: unknown, _p?: unknown, _i?: unknown) => {}; }',
      'export function unary(x: number): number { return -x; }',
      'export function step(x: number): number { return x--; }',
      'export class Box {',
      '  static x: number = 1;',
      '  constructor(@inject("b") _v: number) {}',
      '  static m(): number { return 1; }',
      '  @dec(2) run = () => 0;',
      '}',
    ].join('\n'),
  }, ['src/ops.ts']);
  assert.notEqual(declByID(opsA, 'src/ops.ts#func:unary').body_hash, declByID(opsB, 'src/ops.ts#func:unary').body_hash);
  assert.notEqual(declByID(opsA, 'src/ops.ts#func:step').body_hash, declByID(opsB, 'src/ops.ts#func:step').body_hash);
  assert.notEqual(declByID(opsA, 'src/ops.ts#type:Box').body_hash, declByID(opsB, 'src/ops.ts#type:Box').body_hash);
  assert.notEqual(declByID(opsA, 'src/ops.ts#method:Box.m').body_hash, declByID(opsB, 'src/ops.ts#method:Box.m').body_hash);
  assert.notEqual(declByID(opsA, 'src/ops.ts#method:Box.run').body_hash, declByID(opsB, 'src/ops.ts#method:Box.run').body_hash);
  assert.notEqual(declByID(opsA, 'src/ops.ts#method:Box.constructor').body_hash, declByID(opsB, 'src/ops.ts#method:Box.constructor').body_hash);
  assert.ok(declByID(opsA, 'src/ops.ts#init:<init>').body_hash.length > 0);
  assert.ok(edgeTargets(opsA, 'src/ops.ts#method:Box.run').includes('src/ops.ts#func:dec'));

  const bindLet = runBundle({
    'src/binding.js': 'export let value = 1;\nexport let fn = () => 1;\nexport let { a } = { a: 1 };\nexport function update() { value = 2; }\n',
    'src/typed.ts': 'export const num: number = 1;\nexport const arrow: (x: number) => number = (x: number): number => x + 1;\n',
  }, ['src/binding.js', 'src/typed.ts']);
  const bindConst = runBundle({
    'src/binding.js': 'export const value = 1;\nexport const fn = () => 1;\nexport const { a } = { a: 1 };\nexport function update() { value = 2; }\n',
    'src/typed.ts': 'type N = number;\n// comment only\nexport const num: N = 1 as N;\nexport const arrow: (x: N) => N = (x: N): N => (x as number) + 1;\n',
  }, ['src/binding.js', 'src/typed.ts']);
  assert.notEqual(declByID(bindLet, 'src/binding.js#var:value').body_hash, declByID(bindConst, 'src/binding.js#var:value').body_hash);
  assert.notEqual(declByID(bindLet, 'src/binding.js#func:fn').body_hash, declByID(bindConst, 'src/binding.js#func:fn').body_hash);
  assert.notEqual(declByID(bindLet, 'src/binding.js#var:a').body_hash, declByID(bindConst, 'src/binding.js#var:a').body_hash);
  assert.equal(declByID(bindLet, 'src/typed.ts#var:num').body_hash, declByID(bindConst, 'src/typed.ts#var:num').body_hash);
  assert.equal(declByID(bindLet, 'src/typed.ts#func:arrow').body_hash, declByID(bindConst, 'src/typed.ts#func:arrow').body_hash);
});

test('extracts destructured variable bindings with full binding context, computed keys, and ancestor defaults', async () => {
  await ensureBundle();
  const destr1 = runBundle({
    'src/destr.ts': [
      'export function makeFallback() { return { deep: 1 }; }',
      'export const { value } = { value: 1 };',
      'export const [slot] = [1, 2];',
      'export const { nested: { deep } = makeFallback() } = {};',
      'export function readObj(): number { return value; }',
      'export function readArr(): number { return slot + deep; }',
    ].join('\n'),
    'src/computed.ts': [
      "export const key = 'left';",
      "export const outerKey = 'box';",
      'export function pickKey() { return "k"; }',
      'export const { [key]: picked } = { left: 1, right: 2 };',
      'export const { [outerKey]: { [pickKey()]: nestedVal } } = { box: { k: 9 } };',
      'export function readPicked(): number { return picked + nestedVal; }',
    ].join('\n'),
  }, ['src/destr.ts', 'src/computed.ts']);
  const destr2 = runBundle({
    'src/destr.ts': [
      'export function makeFallback() { return { deep: 1 }; }',
      'export const { value } = { value: 2 };',
      'export const [, slot] = [1, 2];',
      'export const { nested: { deep } = { deep: 2 } } = {};',
      'export function readObj(): number { return value; }',
      'export function readArr(): number { return slot + deep; }',
    ].join('\n'),
    'src/computed.ts': [
      "export const key = 'right';",
      "export const outerKey = 'box';",
      'export function pickKey() { return "k"; }',
      'export const { [key]: picked } = { left: 1, right: 2 };',
      'export const { [outerKey]: { [pickKey()]: nestedVal } } = { box: { k: 9 } };',
      'export function readPicked(): number { return picked + nestedVal; }',
    ].join('\n'),
  }, ['src/destr.ts', 'src/computed.ts']);
  assert.ok(declByID(destr1, 'src/destr.ts#var:value').body_hash.length > 0);
  assert.notEqual(declByID(destr1, 'src/destr.ts#var:value').body_hash, declByID(destr2, 'src/destr.ts#var:value').body_hash);
  assert.notEqual(declByID(destr1, 'src/destr.ts#var:slot').body_hash, declByID(destr2, 'src/destr.ts#var:slot').body_hash);
  assert.notEqual(declByID(destr1, 'src/destr.ts#var:deep').body_hash, declByID(destr2, 'src/destr.ts#var:deep').body_hash);
  assert.ok(edgeTargets(destr1, 'src/destr.ts#var:deep').includes('src/destr.ts#func:makeFallback'));
  assert.ok(edgeTargets(destr1, 'src/destr.ts#func:readObj').includes('src/destr.ts#var:value'));
  assert.ok(edgeTargets(destr1, 'src/destr.ts#func:readArr').includes('src/destr.ts#var:slot'));
  assert.ok(edgeTargets(destr1, 'src/destr.ts#func:readArr').includes('src/destr.ts#var:deep'));

  assert.notEqual(declByID(destr1, 'src/computed.ts#var:key').body_hash, declByID(destr2, 'src/computed.ts#var:key').body_hash);
  assert.ok(edgeTargets(destr1, 'src/computed.ts#var:picked').includes('src/computed.ts#var:key'));
  assert.ok(edgeTargets(destr1, 'src/computed.ts#func:readPicked').includes('src/computed.ts#var:picked'));
  assert.ok(edgeTargets(destr1, 'src/computed.ts#var:nestedVal').includes('src/computed.ts#var:outerKey'));
  assert.ok(edgeTargets(destr1, 'src/computed.ts#var:nestedVal').includes('src/computed.ts#func:pickKey'));
  assert.ok(declByID(destr1, 'src/computed.ts#init:<init>').body_hash.length > 0);
  assert.ok(edgeTargets(destr1, 'src/computed.ts#init:<init>').includes('src/computed.ts#var:nestedVal'));
});

test('handles //theora:calls, minimal expansion for computed/dynamic calls, unresolved sites, and StringRefs', async () => {
  await ensureBundle();
  const files = {
    'src/plugins/alpha.ts': 'export function runAlpha() { return 1; }\nfunction secretPlugin() { return 0; }\nexport const pluginVersion = 1;\n',
    'src/plugins/beta.ts': 'export function runBeta() { return 2; }\n',
    'src/peer.ts': [
      'function hiddenPeer() { return 1; }',
      'const privateCount = 1;',
      'export const exportedCount = 2;',
      'export function visiblePeer() { return 3; }',
      'export const visibleArrow = () => 4;',
    ].join('\n'),
    'src/imported/mod.ts': [
      'function hiddenImported() { return 1; }',
      'export const importedData = 5;',
      'export function visibleImported() { return 6; }',
    ].join('\n'),
    'src/other/unrelated.ts': 'export function stayOut() { return 3; }\n',
    'src/dispatch.ts': [
      "import { visibleImported } from './imported/mod';",
      'export interface Handler { run(): void; }',
      'export class Router {',
      "  readonly label = 'router';",
      '  goA() { return 1; }',
      '  goB() { return 2; }',
      '}',
      '//theora:calls src/plugins/*',
      'export function declaredDispatch(r: Router, key: string) {',
      '  return (r as Record<string, () => number>)[key]();',
      '}',
      'export function undeclaredRouter(r: Router, key: string) {',
      '  return r[key]();',
      '}',
      'export function undeclaredPlugin(name: string) {',
      '  return import(`./plugins/${name}.ts`);',
      '}',
      'export function undeclaredOpaqueImport(mod: string) {',
      '  visibleImported();',
      '  return import(mod);',
      '}',
      'export function callAny(target: any) {',
      "  const label = 'goal.status.running';",
      '  target.mysteryMethod(label);',
      '}',
      'export function invokeHandler(h: Handler) { h.run(); }',
      'export function invokeCallback(run: () => void) {',
      '  const inlineHelper = () => 1;',
      '  inlineHelper();',
      '  run();',
      '}',
    ].join('\n'),
  };
  const data = runBundle(files, Object.keys(files));

  const declDisp = declByID(data, 'src/dispatch.ts#func:declaredDispatch');
  assert.deepEqual(declDisp.dynamic_targets, ['src/plugins/*']);
  assert.ok(!declDisp.undeclared_dynamic);
  const declaredSite = data.dynamic_sites.find(s => s.from === declDisp.id);
  assert.deepEqual(declaredSite.declared, ['src/plugins/*']);

  const undRouter = declByID(data, 'src/dispatch.ts#func:undeclaredRouter');
  assert.equal(undRouter.undeclared_dynamic, true);
  const routerFallbacks = data.dynamic_sites.find(s => s.from === undRouter.id).fallbacks;
  assert.ok(routerFallbacks.includes('src/dispatch.ts#method:Router.goA'));
  assert.ok(routerFallbacks.includes('src/dispatch.ts#method:Router.goB'));
  assert.ok(!routerFallbacks.includes('src/other/unrelated.ts#func:stayOut'));
  assert.ok(!routerFallbacks.includes('src/peer.ts#func:hiddenPeer'));

  const undPlugin = declByID(data, 'src/dispatch.ts#func:undeclaredPlugin');
  assert.equal(undPlugin.undeclared_dynamic, true);
  const pluginFallbacks = data.dynamic_sites.find(s => s.from === undPlugin.id).fallbacks;
  assert.ok(pluginFallbacks.includes('src/plugins/alpha.ts#func:runAlpha'));
  assert.ok(pluginFallbacks.includes('src/plugins/beta.ts#func:runBeta'));
  assert.ok(!pluginFallbacks.includes('src/plugins/alpha.ts#func:secretPlugin'));
  assert.ok(!pluginFallbacks.includes('src/plugins/alpha.ts#var:pluginVersion'));
  assert.ok(!pluginFallbacks.includes('src/other/unrelated.ts#func:stayOut'));

  const undOpaque = declByID(data, 'src/dispatch.ts#func:undeclaredOpaqueImport');
  assert.equal(undOpaque.undeclared_dynamic, true);
  const opaqueFallbacks = data.dynamic_sites.find(s => s.from === undOpaque.id).fallbacks;
  assert.ok(opaqueFallbacks.includes('src/peer.ts#func:visiblePeer'));
  assert.ok(opaqueFallbacks.includes('src/peer.ts#func:visibleArrow'));
  assert.ok(opaqueFallbacks.includes('src/imported/mod.ts#func:visibleImported'));
  assert.ok(!opaqueFallbacks.includes('src/peer.ts#func:hiddenPeer'));
  assert.ok(!opaqueFallbacks.includes('src/peer.ts#var:privateCount'));
  assert.ok(!opaqueFallbacks.includes('src/peer.ts#var:exportedCount'));
  assert.ok(!opaqueFallbacks.includes('src/imported/mod.ts#func:hiddenImported'));
  assert.ok(!opaqueFallbacks.includes('src/imported/mod.ts#var:importedData'));
  assert.ok(!opaqueFallbacks.includes('src/other/unrelated.ts#func:stayOut'));

  const anySite = data.unresolved.find(u => u.from === 'src/dispatch.ts#func:callAny' && u.name === 'mysteryMethod');
  assert.equal(anySite.language, 'ts');
  assert.ok(data.unresolved.some(u => u.from === 'src/dispatch.ts#func:invokeHandler' && u.name === 'run'));
  assert.ok(data.unresolved.some(u => u.from === 'src/dispatch.ts#func:invokeCallback' && u.name === 'run'));
  assert.ok(!data.unresolved.some(u => u.from === 'src/dispatch.ts#func:invokeCallback' && u.name === 'inlineHelper'));
  assert.deepEqual(data.string_refs['goal.status.running'], ['src/dispatch.ts#func:callAny']);
});

test('isolates syntax-error files to <init> and fails cleanly on invalid CLI inputs', async () => {
  await ensureBundle();
  const brokenSource = 'export function oops( { return ;;;\n';
  const data = runBundle({
    'src/broken.ts': brokenSource,
    'src/good.ts': 'export function ok(): number { return 42; }\n',
  }, ['src/broken.ts', 'src/good.ts']);

  const brokenDecls = data.decls.filter(d => d.file === 'src/broken.ts');
  assert.equal(brokenDecls.length, 1);
  assert.equal(brokenDecls[0].id, 'src/broken.ts#init:<init>');
  assert.equal(brokenDecls[0].body_hash, createHash('sha256').update(brokenSource).digest('hex'));
  assert.ok(declByID(data, 'src/good.ts#func:ok'));

  const workDir = mkdtempSync(resolve(tmpdir(), 'theora-cg-ts-err-'));
  try {
    const missingArgs = spawnSync(process.execPath, [bundlePath], { cwd: workDir, encoding: 'utf8' });
    assert.notEqual(missingArgs.status, 0);
    assert.ok(missingArgs.stderr.includes('usage:'));

    const badReq = resolve(workDir, 'bad.json');
    const outRes = resolve(workDir, 'out.json');
    writeFileSync(badReq, JSON.stringify({ root: resolve(workDir, 'no-such-dir'), files: [] }), 'utf8');
    const badRoot = spawnSync(process.execPath, [bundlePath, badReq, outRes], { cwd: workDir, encoding: 'utf8' });
    assert.notEqual(badRoot.status, 0);
    assert.ok(badRoot.stderr.trim().length > 0);

    writeFileSync(badReq, '{not-json', 'utf8');
    const badJson = spawnSync(process.execPath, [bundlePath, badReq, outRes], { cwd: workDir, encoding: 'utf8' });
    assert.notEqual(badJson.status, 0);
  } finally {
    rmSync(workDir, { recursive: true, force: true });
  }
});

test('hashes runtime imports/re-exports and init order while excluding type-only edits', async () => {
  await ensureBundle();
  const base = runBundle({
    'src/a.ts': 'export function run() { return 1; }\nexport interface T1 { x: number; }\n',
    'src/b.ts': 'export function run() { return 2; }\nexport interface T2 { y: string; }\n',
    'src/consumer.ts': "import { type T1, run } from './a';\nexport function use(_t?: T1) { return run(); }\n",
    'src/barrel.ts': "export { run } from './a';\n",
    'src/def.ts': 'function a() { return 1; }\nfunction b() { return 2; }\nexport default a;\n',
    'src/defdecl.ts': 'export default function a() { return 1; }\nfunction b() { return 2; }\n',
    'src/defcls.ts': 'export default class A { run() { return 1; } }\nclass B { run() { return 2; } }\n',
    'src/varmod.ts': 'const v = 1;\nconst { p } = { p: 2 };\n',
    'src/order.ts': 'let x = 1;\nexport default x;\nx = 2;\n',
    'src/tdz.ts': 'let x = 1;\nexport default x;\n',
    'src/clsexpr.ts': 'export const B = class {};\nexport const A = class extends B {};\nexport const P = 1;\n',
    'src/getter.ts': 'let n = 0;\nexport const { value: A } = { get value() { return ++n; } };\nexport const { value: B } = { get value() { return ++n; } };\nexport const P = 1;\n',
    'src/lazyobj.ts': 'let n = 0;\nexport const Box = { get value() { return ++n; } };\nexport const P = 1;\n',
    'src/typeonly.ts': "import type { T1 } from './a';\nimport { type T2 } from './b';\nexport type { T1 };\nexport { type T2 };\nexport function f(x: T1, _y?: T2) { return x.x; }\n",
  }, ['src/a.ts', 'src/b.ts', 'src/consumer.ts', 'src/barrel.ts', 'src/def.ts', 'src/defdecl.ts', 'src/defcls.ts', 'src/varmod.ts', 'src/order.ts', 'src/tdz.ts', 'src/clsexpr.ts', 'src/getter.ts', 'src/lazyobj.ts', 'src/typeonly.ts']);

  const edited = runBundle({
    'src/a.ts': 'export function run() { return 1; }\nexport interface T1 { x: number; }\n',
    'src/b.ts': 'export function run() { return 2; }\nexport interface T2 { y: string; }\n',
    'src/consumer.ts': "import { type T2, run } from './b';\nexport function use(_t?: T2) { return run(); }\n",
    'src/barrel.ts': "export { run } from './b';\n",
    'src/def.ts': 'function a() { return 1; }\nfunction b() { return 2; }\nexport default b;\n',
    'src/defdecl.ts': 'function a() { return 1; }\nexport default function b() { return 2; }\n',
    'src/defcls.ts': 'class A { run() { return 1; } }\nexport default class B { run() { return 2; } }\n',
    'src/varmod.ts': 'export const v = 1;\nexport const { p } = { p: 2 };\n',
    'src/order.ts': 'let x = 1;\nx = 2;\nexport default x;\n',
    'src/tdz.ts': 'export default x;\nlet x = 1;\n',
    'src/clsexpr.ts': 'export const A = class extends B {};\nexport const B = class {};\nexport const P = 1;\n',
    'src/getter.ts': 'let n = 0;\nexport const { value: B } = { get value() { return ++n; } };\nexport const { value: A } = { get value() { return ++n; } };\nexport const P = 1;\n',
    'src/typeonly.ts': "import type { T2 } from './b';\nimport { type T1 } from './a';\nexport type { T2 };\nexport { type T1 };\nexport function f(x: T1, _y?: T2) { return x.x; }\n",
  }, ['src/a.ts', 'src/b.ts', 'src/consumer.ts', 'src/barrel.ts', 'src/def.ts', 'src/defdecl.ts', 'src/defcls.ts', 'src/varmod.ts', 'src/order.ts', 'src/tdz.ts', 'src/clsexpr.ts', 'src/getter.ts', 'src/typeonly.ts']);

  const typeOnlyMixed = runBundle({
    'src/a.ts': 'export function run() { return 1; }\nexport interface T3 { z: boolean; }\n',
    'src/consumer.ts': "import { type T3, run } from './a';\nexport function use(_t?: T3) { return run(); }\n",
    'src/clsexpr.ts': '/* note */\ntype Num = number;\nexport const B = class {};\nexport const A = class extends B {};\nexport const P: Num = 2;\n',
    'src/getter.ts': '/* note */\ntype Num = number;\nlet n: Num = 0;\nexport const { value: A } = { get value(): Num { return ++n; } };\nexport const { value: B } = { get value(): Num { return ++n; } };\nexport const P: Num = 2;\n',
  }, ['src/a.ts', 'src/consumer.ts', 'src/clsexpr.ts', 'src/getter.ts']);

  for (const f of ['src/consumer.ts', 'src/barrel.ts', 'src/def.ts', 'src/order.ts', 'src/tdz.ts', 'src/clsexpr.ts', 'src/getter.ts']) {
    assert.notEqual(declByID(base, `${f}#init:<init>`).body_hash, declByID(edited, `${f}#init:<init>`).body_hash, `${f} <init> must change`);
  }
  for (const f of ['src/consumer.ts', 'src/clsexpr.ts', 'src/getter.ts']) {
    assert.equal(declByID(base, `${f}#init:<init>`).body_hash, declByID(typeOnlyMixed, `${f}#init:<init>`).body_hash, `${f} <init> must ignore type/pure edits`);
  }
  assert.notEqual(declByID(base, 'src/getter.ts#var:P').body_hash, declByID(typeOnlyMixed, 'src/getter.ts#var:P').body_hash);
  assert.equal(declByID(base, 'src/lazyobj.ts#init:<init>').body_hash, '');
  assert.equal(declByID(base, 'src/typeonly.ts#init:<init>').body_hash, '');
  assert.equal(declByID(edited, 'src/typeonly.ts#init:<init>').body_hash, '');
  for (const id of ['src/defdecl.ts#func:a', 'src/defdecl.ts#func:b', 'src/defcls.ts#type:A', 'src/defcls.ts#type:B', 'src/varmod.ts#var:v', 'src/varmod.ts#var:p']) {
    assert.notEqual(declByID(base, id).body_hash, declByID(edited, id).body_hash, `${id} export modifier change must change body_hash`);
  }
});

test('preserves ordered pattern reinclusion, inline comments, spread literals, and empty dynamic scopes', async () => {
  await ensureBundle();
  const data = runBundle({
    'src/empty-dir/priv.ts': 'function hidden() { return 1; }\n',
    'src/spread.ts': [
      'const defaults = { x: 1 };',
      'export const options = { ...defaults, y: 2 };',
      'export const nested = { inner: { ...defaults } };',
    ].join('\n'),
    'src/dyn.ts': [
      'export class EmptyOps { readonly label = "x"; }',
      'export function unrelatedPub() { return 9; }',
      'export function runEmptyRecv(e: EmptyOps, k: string) { return e[k](); }',
      'export function loadEmptyPrefix(name: string) { return import(`./empty-dir/${name}.ts`); }',
      '//theora:calls handlers/** !handlers/private/** handlers/**',
      'export const runReincluded = (m: Record<string, () => number>, k: string) => m[k]();',
      'export function loadInline(name: string) {',
      '  const ignored = "//theora:calls ignored/**";',
      '  return import(name + ignored); //theora:calls handlers/** !handlers/private/** handlers/**',
      '}',
      'export const stmtTrail = (name: string) => import(name); //theora:calls handlers/**',
      'export function nextUndeclared(name: string) { return import(name); }',
      "export const globReincluded = import.meta.glob(['./assets/**', '!./assets/private/**', './assets/**']);",
    ].join('\n'),
  }, ['src/empty-dir/priv.ts', 'src/spread.ts', 'src/dyn.ts']);

  assert.ok(declByID(data, 'src/spread.ts#var:options'));
  assert.ok(edgeTargets(data, 'src/spread.ts#var:options').includes('src/spread.ts#var:defaults'));
  assert.ok(declByID(data, 'src/spread.ts#init:<init>').body_hash.length > 0);
  for (const id of ['src/dyn.ts#func:runEmptyRecv', 'src/dyn.ts#func:loadEmptyPrefix']) {
    const site = data.dynamic_sites.find(s => s.from === id);
    assert.equal(site?.fallbacks_resolved, true);
    assert.deepEqual(site?.fallbacks, []);
  }
  for (const id of ['src/dyn.ts#func:runReincluded', 'src/dyn.ts#func:loadInline']) {
    assert.deepEqual(declByID(data, id)?.dynamic_targets, ['handlers/**', '!handlers/private/**', 'handlers/**']);
    assert.ok(!declByID(data, id)?.undeclared_dynamic);
  }
  assert.deepEqual(declByID(data, 'src/dyn.ts#func:stmtTrail')?.dynamic_targets, ['handlers/**']);
  assert.ok(!declByID(data, 'src/dyn.ts#func:stmtTrail')?.undeclared_dynamic);
  assert.equal(declByID(data, 'src/dyn.ts#func:nextUndeclared')?.undeclared_dynamic, true);
  assert.equal(declByID(data, 'src/dyn.ts#func:nextUndeclared')?.dynamic_targets, undefined);
  assert.deepEqual(data.file_patterns['src/dyn.ts#var:globReincluded'], [
    'src/assets/**', '!src/assets/private/**', 'src/assets/**',
  ]);
});

test('dynamic import with a statically known address outside the repository links nothing', async () => {
  await ensureBundle();
  const files = {
    'src/app/other.ts': [
      'export function siblingHelper() { return 1; }',
      "console.log('other-init');",
    ].join('\n'),
    'src/app/style.css': 'body { color: red; }\n',
    'src/app/language.ts': [
      'export async function loadStaticOutside() {',
      "  const address = '/static/lang.js';",
      '  return import(/* @vite-ignore */ address);',
      '}',
      'export async function loadCdnTemplate(name: string) {',
      '  return import(`https://cdn.example/${name}.js`);',
      '}',
      'export async function loadProtocolRelative(name: string) {',
      '  return import(`//cdn.example/${name}.js`);',
      '}',
      'export async function loadCdnConcat(name: string) {',
      "  const base = 'https://cdn.example/';",
      '  return import(base + name);',
      '}',
      'export async function loadStaticLocal() {',
      "  const p = './other.ts';",
      '  return import(p);',
      '}',
      'export async function loadStaticAsset() {',
      "  const css = './style.css';",
      "  const raw = './style.css?raw';",
      '  await import(css);',
      '  return import(raw);',
      '}',
      'export async function loadStaticUnion(cond: boolean) {',
      "  const target = cond ? './other.ts' : '/static/lang.js';",
      '  return import(target);',
      '}',
      'export async function loadUnknown(name: string) {',
      '  return import(name);',
      '}',
    ].join('\n'),
  };
  const data = runBundle(files, ['src/app/other.ts', 'src/app/language.ts']);

  for (const fn of ['loadStaticOutside', 'loadCdnTemplate', 'loadProtocolRelative', 'loadCdnConcat']) {
    const id = `src/app/language.ts#func:${fn}`;
    const targets = edgeTargets(data, id).filter(to => to !== 'src/app/language.ts#init:<init>');
    assert.deepEqual(targets, [], `${fn} must not link repository declarations`);
    assert.ok(!declByID(data, id)?.undeclared_dynamic, `${fn} must not be undeclared_dynamic`);
    assert.equal(data.dynamic_sites.filter(s => s.from === id).length, 0, `${fn} must have no dynamic_sites`);
  }

  for (const fn of ['loadStaticLocal', 'loadStaticUnion']) {
    const id = `src/app/language.ts#func:${fn}`;
    assert.ok(edgeTargets(data, id).includes('src/app/other.ts#init:<init>'), `${fn} must link other.ts <init>`);
    assert.ok(!declByID(data, id)?.undeclared_dynamic, `${fn} must not be undeclared_dynamic`);
    assert.equal(data.dynamic_sites.filter(s => s.from === id).length, 0, `${fn} must have no dynamic_sites`);
  }

  const assetID = 'src/app/language.ts#func:loadStaticAsset';
  assert.deepEqual(data.asset_imports[assetID], ['src/app/style.css']);
  assert.deepEqual(data.file_patterns[assetID], ['src/app/style.css']);
  assert.ok(!declByID(data, assetID)?.undeclared_dynamic);
  assert.equal(data.dynamic_sites.filter(s => s.from === assetID).length, 0);

  const unknownID = 'src/app/language.ts#func:loadUnknown';
  assert.equal(declByID(data, unknownID)?.undeclared_dynamic, true);
  const unknownSite = data.dynamic_sites.find(s => s.from === unknownID);
  assert.ok(unknownSite?.fallbacks.includes('src/app/other.ts#func:siblingHelper'));
});
