import { createHash } from 'node:crypto';
import { readFileSync, statSync } from 'node:fs';
import { isBuiltin } from 'node:module';
import { dirname, posix, resolve } from 'node:path';
import ts from 'typescript';

export const VIRTUAL_LIB_PATH = '/__theora_lib.d.ts';
const SOURCE_EXTS = ['.ts', '.tsx', '.mts', '.cts', '.js', '.jsx', '.mjs', '.cjs'];
const CODE_EXTS = new Set(SOURCE_EXTS);
const RE_CSS_COMMENT = /\/\*[\s\S]*?\*\//g;
const RE_CSS_IMPORT = /@import\s+(?:url\(\s*)?(?:['"]([^'"]+)['"]|([^)\s;]+))/gi;

export function isAssetSpecifier(rawSpec) {
  if (!rawSpec || (!rawSpec.startsWith('.') && !rawSpec.startsWith('/'))) return false;
  if (rawSpec.includes('?')) return true;
  const clean = rawSpec.split(/[?#]/, 1)[0];
  const dot = clean.lastIndexOf('.');
  return dot >= 0 && dot >= clean.lastIndexOf('/') && !CODE_EXTS.has(clean.slice(dot).toLowerCase());
}

function collectCssClosure(rootDir, startRel) {
  const out = [];
  const visited = new Set();
  const queue = [startRel];
  while (queue.length > 0) {
    const cur = queue.shift();
    if (!cur || visited.has(cur)) continue;
    visited.add(cur);
    out.push(cur);
    const abs = resolve(rootDir, cur);
    if (!isRegularFile(abs)) continue;
    const text = readFileSync(abs, 'utf8').replace(RE_CSS_COMMENT, '');
    for (const m of text.matchAll(RE_CSS_IMPORT)) {
      const raw = (m[1] || m[2] || '').trim();
      if (!raw || /^(?:https?:|data:|\/\/)/i.test(raw)) continue;
      const next = resolveRelativeToFile(rootDir, cur, raw.split(/[?#]/, 1)[0]);
      if (!visited.has(next)) queue.push(next);
    }
  }
  return out;
}

export function resolveAssetTargets(rootDir, ownerFile, rawSpec) {
  const rel = resolveRelativeToFile(rootDir, ownerFile, rawSpec.split(/[?#]/, 1)[0]);
  return rel.toLowerCase().endsWith('.css') ? collectCssClosure(rootDir, rel) : [rel];
}

export function formatSite(sf, pos) {
  const { line, character } = sf.getLineAndCharacterOfPosition(pos);
  return `${line + 1}:${character + 1}`;
}

export const isStringToken = node => Boolean(node) && (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node));

function formatRuntimeNamedSpec(el) {
  return el.propertyName ? `n:${el.propertyName.text}:${el.name.text}` : `n:${el.name.text}`;
}

function formatImportAttrTokens(attrs) {
  if (!attrs?.elements?.length) return [];
  return attrs.elements.map(el => `attr:${el.name.text}:${isStringToken(el.value) ? el.value.text : ''}`);
}

function runtimeImportBindingTokens(stmt) {
  if (!isStringToken(stmt.moduleSpecifier)) return null;
  const spec = stmt.moduleSpecifier.text;
  const attrToks = formatImportAttrTokens(stmt.attributes);
  if (!stmt.importClause) return [`imp:${spec}`, ...attrToks];
  if (stmt.importClause.isTypeOnly) return null;
  const defName = stmt.importClause.name?.text || '';
  const nb = stmt.importClause.namedBindings;
  const out = [`imp:${spec}`, ...attrToks];
  if (defName) out.push(`def:${defName}`);
  if (!nb) return out;
  if (ts.isNamespaceImport(nb)) { out.push(`ns:${nb.name.text}`); return out; }
  const runtimeElems = nb.elements.filter(el => !el.isTypeOnly);
  if (!defName && nb.elements.length > 0 && runtimeElems.length === 0) return null;
  for (const el of runtimeElems) out.push(formatRuntimeNamedSpec(el));
  return out;
}

function runtimeExportBindingTokens(stmt) {
  if (stmt.isTypeOnly) return null;
  const spec = stmt.moduleSpecifier && isStringToken(stmt.moduleSpecifier) ? stmt.moduleSpecifier.text : '';
  const attrToks = formatImportAttrTokens(stmt.attributes);
  if (!stmt.exportClause) return spec ? [`exp*:${spec}`, ...attrToks] : null;
  if (ts.isNamespaceExport(stmt.exportClause)) return [`exp*as:${spec}:${stmt.exportClause.name.text}`, ...attrToks];
  const runtimeElems = stmt.exportClause.elements.filter(el => !el.isTypeOnly);
  if (stmt.exportClause.elements.length > 0 && runtimeElems.length === 0) return null;
  return [`exp:${spec}`, ...attrToks, ...runtimeElems.map(formatRuntimeNamedSpec)];
}

export function extractRuntimeBindingTokens(stmt) {
  if (ts.isImportDeclaration(stmt)) return runtimeImportBindingTokens(stmt);
  if (ts.isExportDeclaration(stmt)) return runtimeExportBindingTokens(stmt);
  if (ts.isExportAssignment(stmt) && ts.isIdentifier(stmt.expression)) {
    return [`expDef:${stmt.isExportEquals ? '=' : 'default'}:${stmt.expression.text}`];
  }
  return null;
}

function collectBoundIdentNames(nameNode, out) {
  if (ts.isIdentifier(nameNode)) { out.push(nameNode.text); return; }
  if (!ts.isObjectBindingPattern(nameNode) && !ts.isArrayBindingPattern(nameNode)) return;
  for (const el of nameNode.elements) {
    if (!ts.isOmittedExpression(el)) collectBoundIdentNames(el.name, out);
  }
}

export function extractPureDeclOrderToken(stmt) {
  if (stmt.modifiers?.some(m => m.kind === ts.SyntaxKind.DeclareKeyword)) return null;
  if (ts.isVariableStatement(stmt)) {
    const names = [];
    for (const vd of stmt.declarationList.declarations) collectBoundIdentNames(vd.name, names);
    return names.length > 0 ? `bindVar:${names.join(',')}` : null;
  }
  if (ts.isClassDeclaration(stmt)) return `bindClass:${stmt.name?.text || 'default'}`;
  if (ts.isEnumDeclaration(stmt)) return `bindEnum:${stmt.name.text}`;
  if (ts.isExportAssignment(stmt)) return `bindExpDef:${stmt.isExportEquals ? '=' : 'default'}`;
  return null;
}

export function isRuntimeImportOrExportStmt(stmt) {
  return (ts.isImportDeclaration(stmt) || ts.isExportDeclaration(stmt)) && extractRuntimeBindingTokens(stmt) !== null;
}

const COMMENTS_BY_SF = new WeakMap();

function scanSourceComments(sf) {
  let comments = COMMENTS_BY_SF.get(sf);
  if (comments) return comments;
  comments = [];
  const visit = node => {
    if (node.getChildCount(sf) === 0) {
      const start = node.getStart(sf);
      if (start > node.pos) {
        const sc = ts.createScanner(sf.languageVersion, false, sf.languageVariant, sf.text.slice(node.pos, start));
        for (let tok = sc.scan(); tok !== ts.SyntaxKind.EndOfFileToken; tok = sc.scan()) {
          if (tok === ts.SyntaxKind.SingleLineCommentTrivia || tok === ts.SyntaxKind.MultiLineCommentTrivia) {
            comments.push([node.pos + sc.getTokenPos(), node.pos + sc.getTextPos()]);
          }
        }
      }
      return;
    }
    for (const child of node.getChildren(sf)) visit(child);
  };
  visit(sf);
  COMMENTS_BY_SF.set(sf, comments);
  return comments;
}

function parseCallsFromComment(text) {
  const patterns = [];
  for (const rawLine of text.split(/\r?\n/)) {
    let s = rawLine.trim();
    if (s.startsWith('//')) s = s.slice(2);
    else if (s.startsWith('/*')) s = s.slice(2).replace(/^\*+/, '');
    else if (s.startsWith('*')) s = s.slice(1);
    const m = /^theora:calls[ \t]+(.+)$/.exec(s.replace(/\*\/$/, '').trim());
    if (m) patterns.push(...m[1].trim().split(/\s+/).filter(Boolean));
  }
  return patterns;
}

function nodeDirectiveSpans(sf, node) {
  const spans = [[node.getStart(sf), node.getEnd()]];
  for (const r of ts.getLeadingCommentRanges(sf.text, node.getFullStart()) ?? []) spans.push([r.pos, r.end]);
  for (const r of ts.getTrailingCommentRanges(sf.text, node.getEnd()) ?? []) spans.push([r.pos, r.end]);
  return spans;
}

function mergeSpans(spans) {
  const valid = spans.filter(([s, e]) => e > s).sort((a, b) => a[0] - b[0] || a[1] - b[1]);
  const merged = [];
  for (const [s, e] of valid) {
    const prev = merged[merged.length - 1];
    if (prev && s <= prev[1]) prev[1] = Math.max(prev[1], e);
    else merged.push([s, e]);
  }
  return merged;
}

function subtractSpans(spans, excludes) {
  if (excludes.length === 0) return spans;
  const ex = mergeSpans(excludes);
  const out = [];
  for (const [s, e] of spans) {
    let cur = s;
    for (const [rs, re] of ex) {
      if (re <= cur) continue;
      if (rs >= e) break;
      if (rs > cur) out.push([cur, rs]);
      cur = Math.max(cur, re);
    }
    if (e > cur) out.push([cur, e]);
  }
  return out;
}

export function collectDirectivePatterns(sf, nodes, excludeNodes = []) {
  const spans = subtractSpans(
    mergeSpans(nodes.flatMap(n => nodeDirectiveSpans(sf, n))),
    excludeNodes.flatMap(n => nodeDirectiveSpans(sf, n)),
  );
  const out = [];
  for (const [cs, ce] of scanSourceComments(sf)) {
    if (spans.some(([s, e]) => cs >= s && ce <= e)) {
      out.push(...parseCallsFromComment(sf.text.slice(cs, ce)));
    }
  }
  return out;
}

const VIRTUAL_LIB_DTS = `
interface PropertyKey {}
interface Object { toString(): string; valueOf(): Object; hasOwnProperty(v: string | number | symbol): boolean; }
interface Function { apply(this: Function, thisArg: any, argArray?: any): any; call(this: Function, thisArg: any, ...argArray: any[]): any; bind(this: Function, thisArg: any, ...argArray: any[]): any; readonly length: number; readonly name: string; }
interface String { readonly length: number; trim(): string; split(sep: string | RegExp): string[]; slice(start?: number, end?: number): string; startsWith(s: string): boolean; endsWith(s: string): boolean; includes(s: string): boolean; replace(a: string | RegExp, b: string): string; toLowerCase(): string; toUpperCase(): string; }
interface Number { toFixed(fractionDigits?: number): string; toString(radix?: number): string; }
interface Boolean { valueOf(): boolean; }
interface RegExp { test(s: string): boolean; exec(s: string): RegExpExecArray | null; }
interface RegExpExecArray extends Array<string> { index: number; input: string; }
interface Error { name: string; message: string; stack?: string; }
interface ErrorConstructor { new (message?: string): Error; (message?: string): Error; }
declare var Error: ErrorConstructor;
interface Symbol { readonly description: string | undefined; }
interface SymbolConstructor { readonly iterator: unique symbol; readonly asyncIterator: unique symbol; (description?: string | number): symbol; }
declare var Symbol: SymbolConstructor;
interface IteratorYieldResult<TYield> { done?: false; value: TYield; }
interface IteratorReturnResult<TReturn> { done: true; value: TReturn; }
type IteratorResult<T, TReturn = any> = IteratorYieldResult<T> | IteratorReturnResult<TReturn>;
interface Iterator<T, TReturn = any, TNext = undefined> { next(...args: [] | [TNext]): IteratorResult<T, TReturn>; }
interface Iterable<T> { [Symbol.iterator](): Iterator<T>; }
interface IterableIterator<T> extends Iterator<T> { [Symbol.iterator](): IterableIterator<T>; }
interface AsyncIterator<T, TReturn = any, TNext = undefined> { next(...args: [] | [TNext]): Promise<IteratorResult<T, TReturn>>; }
interface AsyncIterable<T> { [Symbol.asyncIterator](): AsyncIterator<T>; }
interface PromiseLike<T> { then<TResult1 = T, TResult2 = never>(onfulfilled?: ((value: T) => TResult1 | PromiseLike<TResult1>) | null, onrejected?: ((reason: any) => TResult2 | PromiseLike<TResult2>) | null): PromiseLike<TResult1 | TResult2>; }
interface Promise<T> {
  then<TResult1 = T, TResult2 = never>(onfulfilled?: ((value: T) => TResult1 | PromiseLike<TResult1>) | null, onrejected?: ((reason: any) => TResult2 | PromiseLike<TResult2>) | null): Promise<TResult1 | TResult2>;
  catch<TResult = never>(onrejected?: ((reason: any) => TResult | PromiseLike<TResult>) | null): Promise<T | TResult>;
  finally(onfinally?: (() => void) | null): Promise<T>;
}
interface PromiseConstructor {
  new <T>(executor: (resolve: (value: T | PromiseLike<T>) => void, reject: (reason?: any) => void) => void): Promise<T>;
  resolve(): Promise<void>;
  resolve<T>(value: T | PromiseLike<T>): Promise<T>;
  reject<T = never>(reason?: any): Promise<T>;
  all<T extends readonly unknown[] | []>(values: T): Promise<{ -readonly [P in keyof T]: Awaited<T[P]> }>;
  all<T>(values: Iterable<T | PromiseLike<T>>): Promise<Awaited<T>[]>;
}
declare var Promise: PromiseConstructor;
type Awaited<T> = T extends null | undefined ? T : T extends object & { then(onfulfilled: infer F, ...args: infer _): any } ? F extends ((value: infer V, ...args: infer _) => any) ? Awaited<V> : never : T;
interface ReadonlyArray<T> {
  readonly length: number;
  readonly [n: number]: T;
  [Symbol.iterator](): IterableIterator<T>;
  forEach(cb: (value: T, index: number, array: readonly T[]) => void): void;
  map<U>(cb: (value: T, index: number, array: readonly T[]) => U): U[];
  flatMap<U>(cb: (value: T, index: number, array: readonly T[]) => U | readonly U[]): U[];
  filter<S extends T>(pred: (value: T, index: number, array: readonly T[]) => value is S): S[];
  filter(pred: (value: T, index: number, array: readonly T[]) => unknown): T[];
  find<S extends T>(pred: (value: T, index: number, obj: readonly T[]) => value is S): S | undefined;
  find(pred: (value: T, index: number, obj: readonly T[]) => unknown): T | undefined;
  some(pred: (value: T, index: number, array: readonly T[]) => unknown): boolean;
  every(pred: (value: T, index: number, array: readonly T[]) => unknown): boolean;
  reduce<U>(cb: (acc: U, value: T, index: number, array: readonly T[]) => U, initial: U): U;
  reduce(cb: (acc: T, value: T, index: number, array: readonly T[]) => T): T;
  slice(start?: number, end?: number): T[];
  includes(searchElement: T): boolean;
  at(index: number): T | undefined;
}
interface Array<T> extends ReadonlyArray<T> {
  length: number;
  [n: number]: T;
  push(...items: T[]): number;
  pop(): T | undefined;
  shift(): T | undefined;
  unshift(...items: T[]): number;
  sort(compareFn?: (a: T, b: T) => number): this;
}
interface ArrayConstructor { new <T>(...items: T[]): T[]; isArray(arg: any): arg is any[]; from<T>(iterable: Iterable<T> | ArrayLike<T>): T[]; }
declare var Array: ArrayConstructor;
interface ArrayLike<T> { readonly length: number; readonly [n: number]: T; }
interface Map<K, V> {
  readonly size: number;
  get(key: K): V | undefined;
  set(key: K, value: V): this;
  has(key: K): boolean;
  delete(key: K): boolean;
  clear(): void;
  keys(): IterableIterator<K>;
  values(): IterableIterator<V>;
  entries(): IterableIterator<[K, V]>;
  [Symbol.iterator](): IterableIterator<[K, V]>;
}
interface MapConstructor { new <K = any, V = any>(entries?: readonly (readonly [K, V])[] | null): Map<K, V>; }
declare var Map: MapConstructor;
interface Set<T> {
  readonly size: number;
  add(value: T): this;
  has(value: T): boolean;
  delete(value: T): boolean;
  clear(): void;
  values(): IterableIterator<T>;
  [Symbol.iterator](): IterableIterator<T>;
}
interface SetConstructor { new <T = any>(values?: readonly T[] | null): Set<T>; }
declare var Set: SetConstructor;
type Record<K extends keyof any, T> = { [P in K]: T };
type Partial<T> = { [P in keyof T]?: T[P] };
type Required<T> = { [P in keyof T]-?: T[P] };
type Readonly<T> = { readonly [P in keyof T]: T[P] };
type Pick<T, K extends keyof T> = { [P in K]: T[P] };
type Omit<T, K extends keyof any> = Pick<T, Exclude<keyof T, K>>;
type Exclude<T, U> = T extends U ? never : T;
type Extract<T, U> = T extends U ? T : never;
type NonNullable<T> = T & {};
type ReturnType<T extends (...args: any) => any> = T extends (...args: any) => infer R ? R : any;
type Parameters<T extends (...args: any) => any> = T extends (...args: infer P) => any ? P : never;
interface TemplateStringsArray extends ReadonlyArray<string> { readonly raw: readonly string[]; }
interface IArguments { length: number; [index: number]: any; }
interface ImportMeta { glob<T = unknown>(pattern: string | string[], options?: Record<string, unknown>): Record<string, T>; url: string; }
declare var console: { log(...a: any[]): void; error(...a: any[]): void; warn(...a: any[]): void; };
declare var JSON: { parse(text: string): any; stringify(value: any, replacer?: any, space?: any): string; };
declare var Object: { keys(o: object): string[]; values<T>(o: Record<string, T>): T[]; entries<T>(o: Record<string, T>): [string, T][]; assign<T, U>(t: T, s: U): T & U; };
declare var Math: { max(...v: number[]): number; min(...v: number[]): number; floor(x: number): number; ceil(x: number): number; round(x: number): number; };
declare namespace JSX {
  interface Element {}
  interface IntrinsicElements { [elemName: string]: any; }
}
`;

export const toPosix = filePath => filePath.replace(/\\/g, '/');

export function normalizeRelPath(raw) {
  return posix.normalize(toPosix(raw.trim())).replace(/^\.\//, '');
}

export function canonFsPath(absPath) {
  const clean = toPosix(resolve(absPath));
  return process.platform === 'win32' ? clean.toLowerCase() : clean;
}

export function isRegularFile(absPath) {
  return statSync(absPath, { throwIfNoEntry: false })?.isFile() === true;
}

export function isDirectory(absPath) {
  return statSync(absPath, { throwIfNoEntry: false })?.isDirectory() === true;
}

export function sha256Hex(text) {
  return createHash('sha256').update(text).digest('hex');
}

function isVirtualLibPath(fileName) {
  const clean = toPosix(fileName);
  return clean === VIRTUAL_LIB_PATH || clean.endsWith(VIRTUAL_LIB_PATH) || clean === '__theora_lib.d.ts';
}

function findTsConfigPath(rootDir, relFiles) {
  const direct = resolve(rootDir, 'tsconfig.json');
  if (isRegularFile(direct)) return direct;
  const subdirs = new Set();
  for (const rel of relFiles) {
    const first = rel.split('/')[0];
    if (first && first !== rel) subdirs.add(first);
  }
  if (subdirs.size === 1) {
    const subCfg = resolve(rootDir, [...subdirs][0], 'tsconfig.json');
    if (isRegularFile(subCfg)) return subCfg;
  }
  return null;
}

function loadCompilerOptions(rootDir, relFiles) {
  const defaults = {
    target: ts.ScriptTarget.ESNext,
    module: ts.ModuleKind.ESNext,
    moduleResolution: ts.ModuleResolutionKind.Bundler,
    jsx: ts.JsxEmit.ReactJSX,
    allowJs: true,
    allowImportingTsExtensions: true,
    resolveJsonModule: true,
    noEmit: true,
    skipLibCheck: true,
  };
  const cfgPath = findTsConfigPath(rootDir, relFiles);
  if (!cfgPath) return { rawOptions: defaults, configDir: rootDir };
  const read = ts.readConfigFile(cfgPath, p => (isRegularFile(p) ? readFileSync(p, 'utf8') : undefined));
  if (read.error || !read.config) return { rawOptions: defaults, configDir: rootDir };
  const configDir = dirname(cfgPath);
  const parsed = ts.parseJsonConfigFileContent(read.config, ts.sys, configDir);
  return { rawOptions: { ...defaults, ...parsed.options, allowJs: true, noEmit: true, skipLibCheck: true }, configDir };
}

function resolveLibDir(rootDir, configDir, options) {
  const candidates = [
    resolve(configDir, 'node_modules/typescript/lib'),
    resolve(rootDir, 'node_modules/typescript/lib'),
    resolve(rootDir, 'web/node_modules/typescript/lib'),
    dirname(ts.getDefaultLibFilePath(options)),
  ];
  const defaultName = ts.getDefaultLibFileName(options);
  for (const dir of candidates) {
    if (dir && isRegularFile(resolve(dir, defaultName))) return dir;
  }
  return null;
}

function prepareOptionsForHost(rootDir, configDir, rawOptions) {
  const libDir = resolveLibDir(rootDir, configDir, rawOptions);
  const options = { ...rawOptions };
  if (!libDir) {
    delete options.lib;
    delete options.types;
  }
  return { options, libDir };
}

export function findWebRootForFile(rootDir, relFile) {
  let dir = posix.dirname(relFile);
  while (dir && dir !== '.') {
    const absDir = resolve(rootDir, dir);
    if (isRegularFile(resolve(absDir, 'vite.config.ts'))
      || isRegularFile(resolve(absDir, 'vite.config.js'))
      || isRegularFile(resolve(absDir, 'package.json'))) {
      return dir;
    }
    const parent = posix.dirname(dir);
    if (parent === dir) break;
    dir = parent;
  }
  return '';
}

export function resolveRelativeToFile(rootDir, ownerFile, rawTarget) {
  const negate = rawTarget.startsWith('!');
  const body = negate ? rawTarget.slice(1) : rawTarget;
  let resolved;
  if (body.startsWith('/')) {
    const webRoot = findWebRootForFile(rootDir, ownerFile);
    resolved = webRoot ? posix.normalize(posix.join(webRoot, body)) : posix.normalize(body.slice(1));
  } else {
    resolved = posix.normalize(posix.join(posix.dirname(ownerFile), body));
  }
  const clean = resolved.replace(/^\.\//, '');
  return negate ? `!${clean}` : clean;
}

function resolveRelativeCodeFallback(rootDir, ownerRel, cleanSpec, relToAbs) {
  if (!cleanSpec.startsWith('.') && !cleanSpec.startsWith('/')) return null;
  const base = resolveRelativeToFile(rootDir, ownerRel, cleanSpec);
  const candidates = [base];
  const stripped = base.replace(/\.(?:m|c)?jsx?$/, '');
  for (const ext of SOURCE_EXTS) {
    candidates.push(`${base}${ext}`, `${base}/index${ext}`);
    if (stripped !== base) candidates.push(`${stripped}${ext}`);
  }
  for (const c of candidates) {
    const norm = normalizeRelPath(c);
    if (relToAbs.has(norm)) return norm;
  }
  return null;
}

function matchesTsConfigPaths(cleanSpec, paths) {
  if (!paths || typeof paths !== 'object') return false;
  for (const pattern of Object.keys(paths)) {
    const star = pattern.indexOf('*');
    if (star < 0) {
      if (cleanSpec === pattern) return true;
      continue;
    }
    const pre = pattern.slice(0, star);
    const suf = pattern.slice(star + 1);
    if (cleanSpec.startsWith(pre) && cleanSpec.endsWith(suf) && cleanSpec.length >= pre.length + suf.length) return true;
  }
  return false;
}

function packageNameFromSpec(cleanSpec) {
  if (!cleanSpec || cleanSpec.startsWith('.') || cleanSpec.startsWith('/')) return null;
  const parts = cleanSpec.split('/');
  if (cleanSpec.startsWith('@')) return parts.length >= 2 ? `${parts[0]}/${parts[1]}` : null;
  return parts[0] || null;
}

function existsInNodeModules(rootDir, configDir, cleanSpec) {
  const pkg = packageNameFromSpec(cleanSpec);
  if (!pkg) return false;
  const bases = configDir === rootDir ? [rootDir] : [configDir, rootDir];
  return bases.some(base => isDirectory(resolve(base, 'node_modules', pkg)));
}

function createModuleResolver(rootDir, configDir, options, host, absToRel, relToAbs) {
  const cache = new Map();
  return (ownerRel, rawSpec) => {
    const cleanSpec = rawSpec.split(/[?#]/, 1)[0];
    if (!cleanSpec) return null;
    const key = `${ownerRel}\0${cleanSpec}`;
    if (cache.has(key)) return cache.get(key);
    let result = null;
    const ownerAbs = relToAbs.get(ownerRel) ?? resolve(rootDir, ownerRel);
    const resolved = ts.resolveModuleName(cleanSpec, ownerAbs, options, host).resolvedModule;
    if (resolved?.resolvedFileName) {
      const rel = absToRel.get(canonFsPath(resolved.resolvedFileName));
      result = rel ? { kind: 'local', rel } : { kind: 'external' };
    } else {
      const localRel = resolveRelativeCodeFallback(rootDir, ownerRel, cleanSpec, relToAbs);
      if (localRel) result = { kind: 'local', rel: localRel };
      else if (isBuiltin(cleanSpec)) result = { kind: 'external' };
      else if (!matchesTsConfigPaths(cleanSpec, options.paths) && existsInNodeModules(rootDir, configDir, cleanSpec)) {
        result = { kind: 'external' };
      }
    }
    cache.set(key, result);
    return result;
  };
}

export function createAnalysisProgram(rootDir, relFiles) {
  const { rawOptions, configDir } = loadCompilerOptions(rootDir, relFiles);
  const { options, libDir } = prepareOptionsForHost(rootDir, configDir, rawOptions);
  if (options.paths && !options.pathsBasePath) options.pathsBasePath = configDir;
  const host = ts.createCompilerHost(options, true);
  const origFileExists = host.fileExists.bind(host);
  const origReadFile = host.readFile.bind(host);
  const origGetSourceFile = host.getSourceFile.bind(host);
  let virtualLibSf = null;

  host.getCurrentDirectory = () => configDir;
  host.getDefaultLibLocation = () => (libDir || '/');
  host.getDefaultLibFileName = opts => (libDir ? resolve(libDir, ts.getDefaultLibFileName(opts)) : VIRTUAL_LIB_PATH);
  host.fileExists = fileName => (isVirtualLibPath(fileName) ? true : origFileExists(fileName));
  host.readFile = fileName => (isVirtualLibPath(fileName) ? VIRTUAL_LIB_DTS : origReadFile(fileName));
  host.getSourceFile = (fileName, languageVersion, onError, shouldCreate) => {
    if (isVirtualLibPath(fileName)) {
      virtualLibSf ??= ts.createSourceFile(VIRTUAL_LIB_PATH, VIRTUAL_LIB_DTS, ts.ScriptTarget.Latest, true);
      return virtualLibSf;
    }
    return origGetSourceFile(fileName, languageVersion, onError, shouldCreate);
  };

  const absToRel = new Map();
  const relToAbs = new Map();
  const rootNames = [];
  for (const raw of relFiles) {
    const rel = normalizeRelPath(raw);
    const abs = resolve(rootDir, rel);
    rootNames.push(abs);
    relToAbs.set(rel, abs);
    absToRel.set(canonFsPath(abs), rel);
  }
  const program = ts.createProgram(rootNames, options, host);
  const resolveModule = createModuleResolver(rootDir, configDir, options, host, absToRel, relToAbs);
  return { program, checker: program.getTypeChecker(), absToRel, relToAbs, rootNames, resolveModule };
}
