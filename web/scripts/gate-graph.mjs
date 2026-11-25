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
const PURE_UNARY_OPS = new Set([
  ts.SyntaxKind.MinusToken,
  ts.SyntaxKind.PlusToken,
  ts.SyntaxKind.ExclamationToken,
  ts.SyntaxKind.TildeToken,
]);

export const toPosix = filePath => filePath.replace(/\\/g, '/');
export const normalizeRepoPath = raw => toPosix(raw.trim()).replace(/^\.\//, '');
export const isMarkdown = filePath => filePath.toLowerCase().endsWith('.md');
export const isBrowserTest = filePath => /^web\/src\/.*\.browser\.test\.tsx?$/.test(filePath);
export const isSpecFile = filePath => /^web\/e2e\/[^/]+\.spec\.tsx?$/.test(filePath);
export const screenOf = filePath => /^web\/src\/screens\/([^/]+)\//.exec(filePath)?.[1] ?? null;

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

export function matchesTestOnlyGlobs(filePath, globs = testOnlyFiles) {
  const normalized = normalizeRepoPath(filePath);
  return normalized.startsWith('web/') && matchGlobList(globs, normalized.slice(4));
}

export const isTestOnlyPathName = filePath => matchesTestOnlyGlobs(filePath, testOnlyFiles);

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

function isEagerGlobOption(node) {
  if (!node || !ts.isObjectLiteralExpression(node)) return false;
  return node.properties.some(prop => {
    if (!ts.isPropertyAssignment(prop)) return false;
    const name = ts.isIdentifier(prop.name) || isStringToken(prop.name) ? prop.name.text : '';
    return name === 'eager' && prop.initializer.kind === ts.SyntaxKind.TrueKeyword;
  });
}

function unwrapPureWrappers(expr) {
  let cur = expr;
  while (cur) {
    if (ts.isParenthesizedExpression(cur) || ts.isAsExpression(cur)
      || ts.isSatisfiesExpression(cur) || ts.isTypeAssertionExpression(cur)) {
      cur = cur.expression;
    } else break;
  }
  return cur;
}

function isPureLiteral(expr) {
  if (ts.isStringLiteral(expr) || ts.isNoSubstitutionTemplateLiteral(expr)
    || ts.isNumericLiteral(expr) || ts.isBigIntLiteral(expr)
    || ts.isRegularExpressionLiteral(expr)) return true;
  if (ts.isIdentifier(expr)) return expr.text === 'undefined';
  return expr.kind === ts.SyntaxKind.TrueKeyword || expr.kind === ts.SyntaxKind.FalseKeyword
    || expr.kind === ts.SyntaxKind.NullKeyword || expr.kind === ts.SyntaxKind.UndefinedKeyword;
}

function isPureObjectProperty(prop) {
  if (ts.isPropertyAssignment(prop)) {
    if (ts.isComputedPropertyName(prop.name) && !isPureExpr(prop.name.expression)) return false;
    return isPureExpr(prop.initializer);
  }
  if (ts.isMethodDeclaration(prop) || ts.isGetAccessorDeclaration(prop) || ts.isSetAccessorDeclaration(prop)) {
    return !ts.isComputedPropertyName(prop.name) || isPureExpr(prop.name.expression);
  }
  return false;
}

function isPureExpr(rawExpr) {
  const expr = unwrapPureWrappers(rawExpr);
  if (!expr) return false;
  if (ts.isArrowFunction(expr) || ts.isFunctionExpression(expr) || ts.isClassExpression(expr)) return true;
  if (isPureLiteral(expr)) return true;
  if (ts.isPrefixUnaryExpression(expr)) return PURE_UNARY_OPS.has(expr.operator) && isPureExpr(expr.operand);
  if (ts.isArrayLiteralExpression(expr)) {
    return expr.elements.every(el => ts.isOmittedExpression(el)
      || (ts.isSpreadElement(el) ? isPureExpr(el.expression) : isPureExpr(el)));
  }
  if (ts.isObjectLiteralExpression(expr)) return expr.properties.every(isPureObjectProperty);
  return false;
}

function isPureClassDeclaration(stmt) {
  return stmt.members.every(member => {
    if (ts.isClassStaticBlockDeclaration(member)) return false;
    const isStatic = member.modifiers?.some(m => m.kind === ts.SyntaxKind.StaticKeyword);
    return !isStatic || !ts.isPropertyDeclaration(member) || !member.initializer || isPureExpr(member.initializer);
  });
}

function isPureTopLevelStatement(stmt) {
  if (ts.isImportDeclaration(stmt) || ts.isExportDeclaration(stmt) || ts.isFunctionDeclaration(stmt)
    || ts.isTypeAliasDeclaration(stmt) || ts.isInterfaceDeclaration(stmt) || ts.isEmptyStatement(stmt)) return true;
  if (ts.isEnumDeclaration(stmt)) return stmt.members.every(m => !m.initializer || isPureExpr(m.initializer));
  if (ts.isClassDeclaration(stmt)) return isPureClassDeclaration(stmt);
  if (ts.isExportAssignment(stmt)) return ts.isIdentifier(stmt.expression) || isPureExpr(stmt.expression);
  if (!ts.isVariableStatement(stmt)) return false;
  const flags = stmt.declarationList.flags;
  if (!(flags & (ts.NodeFlags.Const | ts.NodeFlags.Let))) return false;
  return stmt.declarationList.declarations.every(decl => !decl.initializer || isPureExpr(decl.initializer));
}

export function hasTopLevelSideEffects(content, filePath = 'file.tsx') {
  const kind = filePath.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS;
  const sf = ts.createSourceFile(filePath, content, ts.ScriptTarget.Latest, false, kind);
  return !sf.statements.every(isPureTopLevelStatement);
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
  const directImports = new Set();
  for (const match of content.matchAll(RE_CSS_IMPORT)) {
    const resolved = resolveModuleSpecifier(filePath, match[1], rootDir, allFiles);
    if (resolved) directImports.add(resolved);
  }
  return directImports;
}

function addResolvedImport(specText, ctx) {
  const resolved = resolveModuleSpecifier(ctx.filePath, specText, ctx.rootDir, ctx.allFiles);
  if (resolved) ctx.directImports.add(resolved);
}

function recordGlobCall(node, ctx) {
  const rawPatterns = node.arguments.length > 0 ? extractAllStringLiterals(node.arguments[0]) : null;
  const eager = isEagerGlobOption(node.arguments[1]);
  if (!eager || !rawPatterns) ctx.opaqueImport = true;
  if (rawPatterns) {
    ctx.globs.push({
      owner: ctx.filePath,
      patterns: rawPatterns.map(p => resolveGlobPattern(ctx.filePath, p)),
      eager,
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
    else ctx.opaqueImport = true;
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
    directImports: new Set(), globs: [], browserEntries: new Set(), opaqueImport: false,
  };
  const visit = node => { recordAstNode(node, ctx); ts.forEachChild(node, visit); };
  visit(sf);
  return {
    directImports: ctx.directImports, globs: ctx.globs, browserEntries: ctx.browserEntries,
    sideEffect: !sf.statements.every(isPureTopLevelStatement), opaqueImport: ctx.opaqueImport,
  };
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
    if (filePath.startsWith('web/src/') && !isMarkdown(filePath) && !filePath.endsWith('.d.ts') && !nonTestSrcFiles.has(filePath)) {
      testOnlySrcFiles.add(filePath);
    }
  }
  return { nonTestSrcFiles, testOnlySrcFiles };
}

function buildAppReverseImports(appReachable, imports) {
  const reverse = new Map();
  for (const src of appReachable) {
    for (const dep of imports.get(src) ?? []) {
      let set = reverse.get(dep);
      if (!set) { set = new Set(); reverse.set(dep, set); }
      set.add(src);
    }
  }
  return reverse;
}

function collectRouteDirectImports(allFiles, directImportsMap) {
  const targets = new Set();
  for (const filePath of allFiles) {
    if (!/^web\/src\/screens\/[^/]+\/route\.tsx$/.test(filePath)) continue;
    targets.add(filePath);
    for (const dep of directImportsMap.get(filePath) ?? []) targets.add(dep);
  }
  return targets;
}

function collectGlobalRegistryTargets(globs, appReachable, allFiles) {
  const targets = new Set();
  for (const glob of globs) {
    if (!glob.eager || !appReachable.has(glob.owner)) continue;
    const ownerScreen = screenOf(glob.owner);
    for (const candidate of allFiles) {
      if (matchGlobList(glob.patterns, candidate) && screenOf(candidate) && screenOf(candidate) !== ownerScreen) {
        targets.add(candidate);
      }
    }
  }
  return targets;
}

function scanAllWebFiles(rootDir, allFiles) {
  const directImports = new Map(), imports = new Map(), globs = [];
  const browserEntryTargets = new Set(), browserTestFiles = [];
  const sideEffectFiles = new Set(), opaqueImportFiles = new Set();
  for (const filePath of allFiles) {
    if (filePath.endsWith('.css')) {
      const deps = scanCssImports(filePath, rootDir, allFiles);
      directImports.set(filePath, deps);
      imports.set(filePath, new Set(deps));
      continue;
    }
    if (!filePath.endsWith('.ts') && !filePath.endsWith('.tsx')) continue;
    const scanned = scanSourceFile(filePath, rootDir, allFiles);
    directImports.set(filePath, scanned.directImports);
    imports.set(filePath, new Set(scanned.directImports));
    globs.push(...scanned.globs);
    for (const target of scanned.browserEntries) browserEntryTargets.add(target);
    if (isBrowserTest(filePath)) browserTestFiles.push(filePath);
    if (scanned.sideEffect) sideEffectFiles.add(filePath);
    if (scanned.opaqueImport) opaqueImportFiles.add(filePath);
  }
  return { directImports, imports, globs, browserEntryTargets, browserTestFiles, sideEffectFiles, opaqueImportFiles };
}

function collectLazyGlobReachable(lazyGlobs, allFiles, imports) {
  const starts = new Set();
  for (const glob of lazyGlobs) {
    for (const candidate of allFiles) {
      if (matchGlobList(glob.patterns, candidate)) starts.add(candidate);
    }
  }
  return walkClosure(starts, imports);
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
  const browserStaticReachable = walkClosure(scanned.browserTestFiles, scanned.imports);
  const { nonTestSrcFiles, testOnlySrcFiles } = classifyWebSrcFiles(allFiles, appReachable, browserEntryReachable);
  const appReverseImports = buildAppReverseImports(appReachable, scanned.imports);
  const routeDirectImports = collectRouteDirectImports(allFiles, scanned.directImports);
  const globalRegistryTargets = collectGlobalRegistryTargets(scanned.globs, appReachable, allFiles);
  const lazyGlobs = scanned.globs.filter(g => !g.eager && appReachable.has(g.owner));
  const lazyGlobReachable = collectLazyGlobReachable(lazyGlobs, allFiles, scanned.imports);
  return {
    allFiles, imports: scanned.imports, globs: scanned.globs, lazyGlobs, lazyGlobReachable,
    appReachable, appReverseImports, browserEntryReachable, browserStaticReachable,
    nonTestSrcFiles, testOnlySrcFiles,
    sideEffectFiles: scanned.sideEffectFiles, opaqueImportFiles: scanned.opaqueImportFiles,
    routeDirectImports, globalRegistryTargets,
  };
}

export function findUncoveredTestOnlyFiles(graph, globs = testOnlyFiles) {
  return [...graph.testOnlySrcFiles]
    .filter(filePath => !matchesTestOnlyGlobs(filePath, globs))
    .sort();
}
