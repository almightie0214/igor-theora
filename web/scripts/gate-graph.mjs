import { readdirSync, readFileSync, statSync } from 'node:fs';
import { posix, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import ts from 'typescript';
import { testOnlyFiles } from '../eslint.config.js';

export const webDir = resolve(fileURLToPath(new URL('..', import.meta.url)));
export const repoRoot = resolve(webDir, '..');

const SKIP_DIRS = new Set(['node_modules', 'dist', 'test-results', 'playwright-report']);
const SOURCE_EXTS = ['.ts', '.tsx', '.js', '.jsx', '.mjs'];
const RE_CSS_IMPORT = /@import\s+(?:url\(\s*)?['"]([^'"]+)['"]/g;

export const toPosix = filePath => filePath.replace(/\\/g, '/');
export const normalizeRepoPath = raw => toPosix(raw.trim()).replace(/^\.\//, '');
export const isMarkdown = filePath => filePath.toLowerCase().endsWith('.md');
const isBrowserTest = filePath => /^web\/src\/.*\.browser\.test\.tsx?$/.test(filePath);

export const isRegularFile = absPath => statSync(absPath, { throwIfNoEntry: false })?.isFile() === true;
const isDirectory = absPath => statSync(absPath, { throwIfNoEntry: false })?.isDirectory() === true;
export const repoFileExists = filePath => isRegularFile(resolve(repoRoot, filePath));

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

function matchGlobPattern(pattern, target) {
  const normalized = normalizeRepoPath(target);
  return expandBraces(pattern).some(exp => singleGlobToRegExp(exp).test(normalized));
}

function matchGlobList(patterns, target) {
  let matched = false;
  for (const pattern of patterns) {
    const negate = pattern.startsWith('!');
    if (matchGlobPattern(negate ? pattern.slice(1) : pattern, target)) matched = !negate;
  }
  return matched;
}

export function matchesTestOnlyGlobs(filePath, globs = testOnlyFiles) {
  const normalized = normalizeRepoPath(filePath);
  return normalized.startsWith('web/') && matchGlobList(globs, normalized.slice(4));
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

function extractAllStringLiterals(node) {
  if (isStringToken(node)) return [node.text];
  if (ts.isArrayLiteralExpression(node) && node.elements.length > 0 && node.elements.every(isStringToken)) {
    return node.elements.map(e => e.text);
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
  if (/^\/src\/[^'"`\s]+$/.test(text)) {
    const resolved = resolveModuleSpecifier(fromFile, text, rootDir, allFiles);
    if (resolved) out.add(resolved);
  }
  for (const match of text.matchAll(/['"`](\/src\/[^'"`\s]+)['"`]/g)) {
    const resolved = resolveModuleSpecifier(fromFile, match[1], rootDir, allFiles);
    if (resolved) out.add(resolved);
  }
}

function scanCssImports(filePath, rootDir, allFiles) {
  const content = readFileSync(resolve(rootDir, filePath), 'utf8');
  const imports = new Set();
  for (const match of content.matchAll(RE_CSS_IMPORT)) {
    const resolved = resolveModuleSpecifier(filePath, match[1], rootDir, allFiles);
    if (resolved) imports.add(resolved);
  }
  return imports;
}

function addResolvedImport(specText, ctx) {
  const resolved = resolveModuleSpecifier(ctx.filePath, specText, ctx.rootDir, ctx.allFiles);
  if (resolved) ctx.imports.add(resolved);
}

function recordGlobCall(node, ctx) {
  const rawPatterns = node.arguments.length > 0 ? extractAllStringLiterals(node.arguments[0]) : null;
  if (rawPatterns) {
    ctx.globs.push({
      owner: ctx.filePath,
      patterns: rawPatterns.map(p => resolveGlobPattern(ctx.filePath, p)),
    });
  }
}

function recordAstNode(node, ctx) {
  if ((ts.isImportDeclaration(node) || ts.isExportDeclaration(node))
    && node.moduleSpecifier && isStringToken(node.moduleSpecifier)) {
    addResolvedImport(node.moduleSpecifier.text, ctx);
    return;
  }
  if (ts.isCallExpression(node) && node.expression.kind === ts.SyntaxKind.ImportKeyword) {
    if (node.arguments.length > 0 && isStringToken(node.arguments[0])) addResolvedImport(node.arguments[0].text, ctx);
    return;
  }
  if (isImportMetaGlobCall(node)) { recordGlobCall(node, ctx); return; }
  if (ctx.browserTest && isTemplateTextNode(node)) {
    collectBrowserStringTargets(node.text, ctx.filePath, ctx.rootDir, ctx.allFiles, ctx.browserEntries);
  }
}

function scanSourceFile(filePath, rootDir, allFiles) {
  const content = readFileSync(resolve(rootDir, filePath), 'utf8');
  const kind = filePath.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS;
  const sf = ts.createSourceFile(filePath, content, ts.ScriptTarget.Latest, false, kind);
  const ctx = {
    filePath, rootDir, allFiles, browserTest: isBrowserTest(filePath),
    imports: new Set(), globs: [], browserEntries: new Set(),
  };
  const visit = node => { recordAstNode(node, ctx); ts.forEachChild(node, visit); };
  visit(sf);
  return { imports: ctx.imports, globs: ctx.globs, browserEntries: ctx.browserEntries };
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
  return allFiles;
}

function classifyWebSrcFiles(allFiles, appReachable, browserEntryReachable) {
  const nonTestSrcFiles = new Set();
  for (const filePath of [...appReachable, ...browserEntryReachable]) {
    if (filePath.startsWith('web/src/')) nonTestSrcFiles.add(filePath);
  }
  const testOnlySrcFiles = new Set();
  for (const filePath of allFiles) {
    if (filePath.startsWith('web/src/') && !isMarkdown(filePath) && !filePath.endsWith('.d.ts') && !nonTestSrcFiles.has(filePath)) {
      testOnlySrcFiles.add(filePath);
    }
  }
  return { nonTestSrcFiles, testOnlySrcFiles };
}

function scanAllWebFiles(rootDir, allFiles) {
  const imports = new Map(), globs = [];
  const browserEntryTargets = new Set();
  for (const filePath of allFiles) {
    if (filePath.endsWith('.css')) {
      imports.set(filePath, scanCssImports(filePath, rootDir, allFiles));
      continue;
    }
    if (!filePath.endsWith('.ts') && !filePath.endsWith('.tsx')) continue;
    const scanned = scanSourceFile(filePath, rootDir, allFiles);
    imports.set(filePath, scanned.imports);
    globs.push(...scanned.globs);
    for (const target of scanned.browserEntries) browserEntryTargets.add(target);
  }
  return { imports, globs, browserEntryTargets };
}

export function buildWebGraph(rootDir = repoRoot) {
  const allFiles = collectWebFiles(rootDir);
  const scanned = scanAllWebFiles(rootDir, allFiles);
  for (const glob of scanned.globs) {
    const deps = scanned.imports.get(glob.owner) ?? new Set();
    for (const candidate of allFiles) {
      if (matchGlobList(glob.patterns, candidate)) deps.add(candidate);
    }
    scanned.imports.set(glob.owner, deps);
  }
  const appReachable = walkClosure(['web/src/main.tsx'], scanned.imports);
  const browserEntryReachable = walkClosure(scanned.browserEntryTargets, scanned.imports);
  const { nonTestSrcFiles, testOnlySrcFiles } = classifyWebSrcFiles(allFiles, appReachable, browserEntryReachable);
  return { allFiles, appReachable, browserEntryReachable, nonTestSrcFiles, testOnlySrcFiles };
}

export function findUncoveredTestOnlyFiles(graph, globs = testOnlyFiles) {
  return [...graph.testOnlySrcFiles]
    .filter(filePath => !matchesTestOnlyGlobs(filePath, globs))
    .sort();
}
