import { readFileSync } from 'node:fs';
import { posix, resolve } from 'node:path';
import ts from 'typescript';
import { canonFsPath, findWebRootForFile, isRegularFile, normalizeRelPath } from './host.mjs';
import { formatSite, isAssetSpecifier } from './decls.mjs';

const RE_CSS_COMMENT = /\/\*[\s\S]*?\*\//g;
const RE_CSS_IMPORT = /@import\s+(?:url\(\s*)?(?:['"]([^'"]+)['"]|([^)\s;]+))/gi;
const SOURCE_EXTS = ['.ts', '.tsx', '.mts', '.cts', '.js', '.jsx', '.mjs', '.cjs'];
const BUILTIN_GLOBALS = new Set([
  'console', 'Math', 'JSON', 'Object', 'Array', 'String', 'Number', 'Boolean', 'Symbol', 'BigInt',
  'Promise', 'Map', 'Set', 'WeakMap', 'WeakSet', 'RegExp', 'Date', 'Error', 'TypeError', 'RangeError',
  'SyntaxError', 'URL', 'URLSearchParams', 'Buffer', 'Uint8Array', 'Int32Array', 'Proxy', 'Reflect',
  'Intl', 'Atomics', 'parseInt', 'parseFloat', 'isNaN', 'isFinite', 'encodeURI', 'decodeURI',
  'encodeURIComponent', 'decodeURIComponent', 'setTimeout', 'clearTimeout', 'setInterval', 'clearInterval',
  'setImmediate', 'clearImmediate', 'queueMicrotask', 'structuredClone', 'fetch', 'globalThis', 'window',
  'document', 'process', 'require', 'describe', 'it', 'test', 'expect', 'beforeEach', 'afterEach',
  'beforeAll', 'afterAll', 'vi', 'jest',
]);

function isStringToken(node) {
  return ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node);
}

function addOrderedUnique(map, key, values) {
  let list = map.get(key);
  if (!list) { list = []; map.set(key, list); }
  for (const val of values) {
    if (val && !list.includes(val)) list.push(val);
  }
}

function resolveRelativeToFile(rootDir, ownerFile, rawTarget) {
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
      const clean = raw.split(/[?#]/, 1)[0];
      const next = resolveRelativeToFile(rootDir, cur, clean);
      if (!visited.has(next)) queue.push(next);
    }
  }
  return out;
}

function resolveAssetTargets(rootDir, ownerFile, rawSpec) {
  const clean = rawSpec.split(/[?#]/, 1)[0];
  const rel = resolveRelativeToFile(rootDir, ownerFile, clean);
  if (rel.toLowerCase().endsWith('.css')) return collectCssClosure(rootDir, rel);
  return [rel];
}

function resolveLocalCodeFile(rootDir, ownerFile, rawSpec, relToAbs) {
  const clean = rawSpec.split(/[?#]/, 1)[0];
  if (!clean || (!clean.startsWith('.') && !clean.startsWith('/'))) return null;
  const base = resolveRelativeToFile(rootDir, ownerFile, clean);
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

function followAliases(checker, sym) {
  let cur = sym;
  const seen = new Set();
  while (cur && (cur.flags & ts.SymbolFlags.Alias) !== 0 && !seen.has(cur)) {
    seen.add(cur);
    const next = checker.getAliasedSymbol(cur);
    if (!next || next === cur || !next.declarations?.length) break;
    cur = next;
  }
  return cur;
}

function findImportDecl(node) {
  let cur = node;
  while (cur && !ts.isSourceFile(cur)) {
    if (ts.isImportDeclaration(cur)) return cur;
    cur = cur.parent;
  }
  return null;
}

function isBareExternalImport(sym) {
  const decls = sym?.declarations;
  if (!decls || decls.length === 0) return false;
  return decls.every(d => {
    const imp = findImportDecl(d);
    if (!imp || !isStringToken(imp.moduleSpecifier)) return false;
    const spec = imp.moduleSpecifier.text;
    return !spec.startsWith('.') && !spec.startsWith('/');
  });
}

function isExternalSymbol(sym, absToRel) {
  const decls = sym?.declarations;
  if (!decls || decls.length === 0) return false;
  if (decls.every(d => !absToRel.has(canonFsPath(d.getSourceFile().fileName)))) return true;
  return isBareExternalImport(sym);
}

function isAnyOrUnknown(type) {
  return Boolean(type && (type.flags & (ts.TypeFlags.Any | ts.TypeFlags.Unknown)) !== 0);
}

function isEmptyObjectType(type) {
  if (!type) return true;
  if ((type.flags & ts.TypeFlags.Object) === 0) return false;
  return type.getProperties().length === 0 && type.getCallSignatures().length === 0;
}

function isInterfaceOrAbstractDecl(decl) {
  if (ts.isInterfaceDeclaration(decl) || ts.isTypeLiteralNode(decl)) return true;
  const parent = decl.parent;
  if (parent && (ts.isInterfaceDeclaration(parent) || ts.isTypeLiteralNode(parent))) return true;
  if (parent && ts.isClassLike(parent) && parent.modifiers?.some(m => m.kind === ts.SyntaxKind.AbstractKeyword)) return true;
  return Boolean(decl.modifiers?.some(m => m.kind === ts.SyntaxKind.AbstractKeyword));
}

function collectDirectMappedDecls(sym, state, absToRel) {
  const out = new Set();
  for (const d of sym.declarations ?? []) {
    const id = state.nodeToDeclID.get(d);
    if (id && absToRel.has(canonFsPath(d.getSourceFile().fileName))) out.add(id);
  }
  return [...out];
}

function symbolToProjectDecls(checker, sym, state, absToRel, visited = new Set()) {
  if (!sym) return [];
  const directSelf = collectDirectMappedDecls(sym, state, absToRel);
  if (directSelf.length > 0) return directSelf;
  const target = followAliases(checker, sym);
  if (!target || visited.has(target)) return [];
  visited.add(target);
  const out = new Set(collectDirectMappedDecls(target, state, absToRel));
  for (const d of target.declarations ?? []) {
    if (!absToRel.has(canonFsPath(d.getSourceFile().fileName))) continue;
    if (ts.isExportAssignment(d) && ts.isIdentifier(d.expression)) {
      const inner = checker.getSymbolAtLocation(d.expression);
      for (const id of symbolToProjectDecls(checker, inner, state, absToRel, visited)) out.add(id);
    }
  }
  return [...out];
}

function buildImplementorIndex(checker, state, absToRel) {
  const byMethod = new Map();
  const addImpl = (type, methods) => {
    if (!type || methods.size === 0) return;
    const entry = { type, methods };
    for (const name of methods.keys()) {
      let list = byMethod.get(name);
      if (!list) { list = []; byMethod.set(name, list); }
      list.push(entry);
    }
  };
  for (const { node: cls } of state.classImplementors) {
    let instType = null;
    if (cls.name) {
      const sym = checker.getSymbolAtLocation(cls.name);
      if (sym) instType = checker.getDeclaredTypeOfSymbol(sym);
    } else {
      instType = checker.getConstructSignaturesOfType(checker.getTypeAtLocation(cls))[0]?.getReturnType() ?? null;
    }
    if (!instType) continue;
    const methods = new Map();
    for (const prop of instType.getProperties()) {
      const ids = symbolToProjectDecls(checker, prop, state, absToRel);
      if (ids.length > 0) methods.set(prop.name, ids);
    }
    addImpl(instType, methods);
  }
  for (const { node: objLit, methods } of state.objectImplementors) {
    addImpl(checker.getTypeAtLocation(objLit), methods);
  }
  return byMethod;
}

function matchImplementorsForType(checker, receiverType, methodName, byMethod) {
  const candidates = byMethod.get(methodName);
  if (!candidates || candidates.length === 0) return [];
  const nonNull = checker.getNonNullableType(receiverType);
  const members = nonNull.isUnion() ? nonNull.types : [nonNull];
  const matched = new Set();
  for (const memberType of members) {
    if (isAnyOrUnknown(memberType) || isEmptyObjectType(memberType)) continue;
    for (const impl of candidates) {
      if (checker.isTypeAssignableTo(impl.type, memberType)) {
        for (const id of impl.methods.get(methodName) ?? []) matched.add(id);
      }
    }
  }
  return [...matched];
}

function collectReceiverMethodDecls(checker, receiverType, state, absToRel, byMethod) {
  const nonNull = checker.getNonNullableType(receiverType);
  if (!nonNull || isAnyOrUnknown(nonNull) || isEmptyObjectType(nonNull)) return [];
  const members = nonNull.isUnion() ? nonNull.types : [nonNull];
  const out = new Set();
  for (const mt of members) {
    if (isAnyOrUnknown(mt) || isEmptyObjectType(mt)) continue;
    for (const prop of mt.getProperties()) {
      const direct = symbolToProjectDecls(checker, prop, state, absToRel);
      for (const id of direct) out.add(id);
      if (direct.length === 0) {
        for (const id of matchImplementorsForType(checker, mt, prop.name, byMethod)) out.add(id);
      }
    }
  }
  return [...out];
}

function extractStaticImportPrefix(expr) {
  if (ts.isTemplateExpression(expr)) return expr.head.text;
  if (ts.isBinaryExpression(expr) && expr.operatorToken.kind === ts.SyntaxKind.PlusToken) {
    return isStringToken(expr.left) ? expr.left.text : extractStaticImportPrefix(expr.left);
  }
  return '';
}

function buildFileDeclIndex(state) {
  const byFile = new Map();
  for (const d of state.decls) {
    if (d.kind === 'type' && d.body_hash === '') continue;
    if (d.kind === 'init' && d.body_hash === '') continue;
    if (d.kind === 'test') continue;
    let list = byFile.get(d.file);
    if (!list) { list = []; byFile.set(d.file, list); }
    list.push(d.id);
  }
  return byFile;
}

function collectMinimalFallbackDecls(ownerFile, ownerDeclID, ctx, prefix = '') {
  const out = new Set();
  const addFileDecls = rel => {
    for (const id of ctx.fileDecls.get(rel) ?? []) {
      if (id !== ownerDeclID) out.add(id);
    }
  };
  if (prefix && (prefix.startsWith('.') || prefix.startsWith('/'))) {
    const resolved = resolveRelativeToFile(ctx.rootDir, ownerFile, prefix);
    const dirPrefix = resolved.endsWith('/') ? resolved : `${resolved}/`;
    for (const rel of ctx.relToAbs.keys()) {
      if (rel.startsWith(resolved) || rel.startsWith(dirPrefix)) addFileDecls(rel);
    }
    if (out.size > 0) return [...out].sort();
  }
  const dir = posix.dirname(ownerFile);
  for (const rel of ctx.relToAbs.keys()) {
    if (posix.dirname(rel) === dir) addFileDecls(rel);
  }
  for (const imp of ctx.fileDirectImports.get(ownerFile) ?? []) addFileDecls(imp);
  return [...out].sort();
}

function isImportMetaGlob(node) {
  if (!ts.isCallExpression(node) || !ts.isPropertyAccessExpression(node.expression)) return false;
  if (node.expression.name.text !== 'glob') return false;
  const target = node.expression.expression;
  return ts.isMetaProperty(target) && target.keywordToken === ts.SyntaxKind.ImportKeyword;
}

function extractGlobPatterns(arg) {
  if (!arg) return [];
  if (isStringToken(arg)) return [arg.text];
  if (ts.isArrayLiteralExpression(arg)) {
    return arg.elements.filter(isStringToken).map(el => el.text);
  }
  return [];
}

function recordDynamicOrDeclared(ownerDeclID, site, fallbacks, ctx) {
  const decl = ctx.state.declsByID.get(ownerDeclID);
  if (decl?.dynamic_targets?.length > 0) return;
  if (decl) decl.undeclared_dynamic = true;
  ctx.dynamicSites.push({ from: ownerDeclID, site, fallbacks });
}

function resolvePropertyTargets(callNode, receiverType, propName, ctx) {
  const propSym = ts.isPropertyAccessExpression(callNode.expression)
    ? ctx.checker.getSymbolAtLocation(callNode.expression.name)
    : receiverType.getProperty(propName);
  const direct = symbolToProjectDecls(ctx.checker, propSym, ctx.state, ctx.absToRel);
  const isIface = Boolean(propSym?.declarations?.some(isInterfaceOrAbstractDecl));
  const targets = new Set(direct);
  if (targets.size === 0 || isIface) {
    for (const id of matchImplementorsForType(ctx.checker, receiverType, propName, ctx.byMethod)) targets.add(id);
  }
  return { propSym, isIface, targets };
}

function handlePropertyCall(callNode, receiver, propName, ownerDeclID, sf, ctx) {
  const site = `${ctx.relPath}:${formatSite(sf, callNode.getStart(sf))}`;
  const recvSym = ts.isIdentifier(receiver) ? ctx.checker.getSymbolAtLocation(receiver) : null;
  if (recvSym && isBareExternalImport(recvSym)) return;
  const receiverType = ctx.checker.getNonNullableType(ctx.checker.getTypeAtLocation(receiver));
  if (isAnyOrUnknown(receiverType)) {
    ctx.unresolved.push({ site, from: ownerDeclID, language: 'ts', name: propName });
    return;
  }
  const { propSym, isIface, targets } = resolvePropertyTargets(callNode, receiverType, propName, ctx);
  if (targets.size > 0) {
    for (const to of targets) ctx.addEdge(ownerDeclID, to, site);
    return;
  }
  if ((propSym && isExternalSymbol(propSym, ctx.absToRel)) || (ts.isIdentifier(receiver) && BUILTIN_GLOBALS.has(receiver.text))) return;
  if (propSym?.declarations?.length > 0 && isIface) return;
  ctx.unresolved.push({ site, from: ownerDeclID, language: 'ts', name: propName });
}

function handleComputedCall(callNode, elemAccess, ownerDeclID, sf, ctx) {
  const arg = elemAccess.argumentExpression;
  if (isStringToken(arg)) {
    handlePropertyCall(callNode, elemAccess.expression, arg.text, ownerDeclID, sf, ctx);
    return;
  }
  const site = `${ctx.relPath}:${formatSite(sf, callNode.getStart(sf))}`;
  const sigDecl = ctx.checker.getResolvedSignature(callNode)?.declaration;
  if (sigDecl && !isInterfaceOrAbstractDecl(sigDecl)) {
    const single = ctx.state.nodeToDeclID.get(sigDecl);
    if (single) { ctx.addEdge(ownerDeclID, single, site); return; }
  }
  const receiverType = ctx.checker.getTypeAtLocation(elemAccess.expression);
  const recvMethods = collectReceiverMethodDecls(ctx.checker, receiverType, ctx.state, ctx.absToRel, ctx.byMethod);
  const fallbacks = recvMethods.length > 0
    ? recvMethods.sort()
    : collectMinimalFallbackDecls(ctx.relPath, ownerDeclID, ctx);
  recordDynamicOrDeclared(ownerDeclID, site, fallbacks, ctx);
}

function handleDynamicImport(callNode, ownerDeclID, sf, ctx) {
  const arg0 = callNode.arguments[0];
  const site = `${ctx.relPath}:${formatSite(sf, callNode.getStart(sf))}`;
  if (arg0 && isStringToken(arg0)) {
    const rawSpec = arg0.text;
    if (isAssetSpecifier(rawSpec)) {
      addOrderedUnique(ctx.filePatterns, ownerDeclID, resolveAssetTargets(ctx.rootDir, ctx.relPath, rawSpec));
      return;
    }
    const target = resolveLocalCodeFile(ctx.rootDir, ctx.relPath, rawSpec, ctx.relToAbs);
    if (target) ctx.addEdge(ownerDeclID, `${target}#init:<init>`, site);
    return;
  }
  const prefix = arg0 ? extractStaticImportPrefix(arg0) : '';
  const fallbacks = collectMinimalFallbackDecls(ctx.relPath, ownerDeclID, ctx, prefix);
  recordDynamicOrDeclared(ownerDeclID, site, fallbacks, ctx);
}

function isLocalValueSymbol(sym, checker) {
  const decls = sym?.declarations;
  if (!decls || decls.length === 0) return false;
  const isLocal = decls.every(d => ts.isParameter(d) || ts.isVariableDeclaration(d)
    || ts.isBindingElement(d) || ts.isFunctionDeclaration(d) || ts.isFunctionExpression(d));
  if (!isLocal) return false;
  const t = checker.getTypeOfSymbolAtLocation(sym, decls[0]);
  return !isAnyOrUnknown(t);
}

function handleDirectCallOrNew(node, ownerDeclID, sf, ctx) {
  const callee = node.expression;
  const site = `${ctx.relPath}:${formatSite(sf, node.getStart(sf))}`;
  const sym = ctx.checker.getSymbolAtLocation(callee);
  const targets = symbolToProjectDecls(ctx.checker, sym, ctx.state, ctx.absToRel);
  if (ts.isNewExpression(node)) {
    const sigDecl = ctx.checker.getResolvedSignature(node)?.declaration;
    const ctorID = sigDecl ? ctx.state.nodeToDeclID.get(sigDecl) : null;
    if (ctorID && !targets.includes(ctorID)) targets.push(ctorID);
  }
  if (targets.length > 0) {
    for (const to of targets) ctx.addEdge(ownerDeclID, to, site);
    return;
  }
  if (sym && (isExternalSymbol(sym, ctx.absToRel) || isLocalValueSymbol(sym, ctx.checker))) return;
  if (ts.isIdentifier(callee) && !BUILTIN_GLOBALS.has(callee.text)) {
    ctx.unresolved.push({ site, from: ownerDeclID, language: 'ts', name: callee.text });
  }
}

function handleJsxTag(tagName, ownerDeclID, sf, ctx) {
  if (ts.isIdentifier(tagName) && /^[a-z]/.test(tagName.text)) return;
  const sym = ctx.checker.getSymbolAtLocation(tagName);
  const targets = symbolToProjectDecls(ctx.checker, sym, ctx.state, ctx.absToRel);
  const site = `${ctx.relPath}:${formatSite(sf, tagName.getStart(sf))}`;
  for (const to of targets) ctx.addEdge(ownerDeclID, to, site);
}

function isDeclarationNameNode(node) {
  const p = node.parent;
  if (!p) return false;
  if ((ts.isFunctionLike(p) || ts.isClassLike(p) || ts.isVariableDeclaration(p)
    || ts.isParameter(p) || ts.isPropertyDeclaration(p) || ts.isPropertyAssignment(p)
    || ts.isBindingElement(p) || ts.isEnumMember(p)) && p.name === node) return true;
  return ts.isImportSpecifier(p) || ts.isImportClause(p) || ts.isNamespaceImport(p);
}

function isTypeOnlySubtree(node) {
  if (ts.isTypeNode(node) || ts.isInterfaceDeclaration(node) || ts.isTypeAliasDeclaration(node)
    || ts.isTypeParameterDeclaration(node)) return true;
  return ts.isHeritageClause(node) && node.token === ts.SyntaxKind.ImplementsKeyword;
}

function isNestedOwnedDecl(node, rootNode, ownerDeclID, state) {
  if (node === rootNode) return false;
  const owned = state.nodeToDeclID.get(node);
  if (!owned || owned === ownerDeclID) return false;
  return ts.isFunctionLike(node) || ts.isClassLike(node) || ts.isMethodDeclaration(node);
}

function handleCallLikeNode(node, ownerDeclID, sf, ctx) {
  if (isImportMetaGlob(node)) {
    const patterns = extractGlobPatterns(node.arguments[0]).map(p => resolveRelativeToFile(ctx.rootDir, ctx.relPath, p));
    addOrderedUnique(ctx.filePatterns, ownerDeclID, patterns);
    return true;
  }
  if (ts.isCallExpression(node) && node.expression.kind === ts.SyntaxKind.ImportKeyword) {
    handleDynamicImport(node, ownerDeclID, sf, ctx);
    return true;
  }
  if (ts.isCallExpression(node) && ts.isElementAccessExpression(node.expression)) {
    handleComputedCall(node, node.expression, ownerDeclID, sf, ctx);
    return true;
  }
  if (ts.isCallExpression(node) && ts.isPropertyAccessExpression(node.expression)) {
    handlePropertyCall(node, node.expression.expression, node.expression.name.text, ownerDeclID, sf, ctx);
    return true;
  }
  if (ts.isCallExpression(node) || ts.isNewExpression(node)) {
    handleDirectCallOrNew(node, ownerDeclID, sf, ctx);
    return true;
  }
  return false;
}

function linkSymbolRef(node, ownerDeclID, sf, ctx) {
  const targets = symbolToProjectDecls(ctx.checker, ctx.checker.getSymbolAtLocation(node), ctx.state, ctx.absToRel);
  if (targets.length === 0) return;
  const site = `${ctx.relPath}:${formatSite(sf, node.getStart(sf))}`;
  for (const to of targets) ctx.addEdge(ownerDeclID, to, site);
}

function isValueStringLiteral(node) {
  return isStringToken(node) && node.text.length > 0
    && !ts.isImportDeclaration(node.parent) && !ts.isExportDeclaration(node.parent);
}

function handleRefOrLiteralNode(node, ownerDeclID, sf, ctx) {
  if (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) {
    handleJsxTag(node.tagName, ownerDeclID, sf, ctx);
    return;
  }
  if (isValueStringLiteral(node)) {
    addOrderedUnique(ctx.stringRefs, node.text, [ownerDeclID]);
    return;
  }
  if (ts.isPropertyAccessExpression(node)) {
    const p = node.parent;
    if (!(ts.isCallExpression(p) || ts.isNewExpression(p)) || p.expression !== node) {
      linkSymbolRef(node.name, ownerDeclID, sf, ctx);
    }
    return;
  }
  if (ts.isIdentifier(node) && !isDeclarationNameNode(node)
    && !(ts.isPropertyAccessExpression(node.parent) && node.parent.name === node)) {
    linkSymbolRef(node, ownerDeclID, sf, ctx);
  }
}

function walkNodeForEdges(node, ownerDeclID, sf, ctx, rootNode) {
  if (!node || isTypeOnlySubtree(node) || isNestedOwnedDecl(node, rootNode, ownerDeclID, ctx.state)) return;
  if (!handleCallLikeNode(node, ownerDeclID, sf, ctx)) handleRefOrLiteralNode(node, ownerDeclID, sf, ctx);
  ts.forEachChild(node, child => walkNodeForEdges(child, ownerDeclID, sf, ctx, rootNode));
}

function getRuntimeModuleSpec(stmt) {
  if (ts.isImportDeclaration(stmt)) {
    if (stmt.importClause?.isTypeOnly || !isStringToken(stmt.moduleSpecifier)) return null;
    return stmt.moduleSpecifier.text;
  }
  if (ts.isExportDeclaration(stmt)) {
    if (stmt.isTypeOnly || !stmt.moduleSpecifier || !isStringToken(stmt.moduleSpecifier)) return null;
    return stmt.moduleSpecifier.text;
  }
  return null;
}

function scanSingleImportStmt(stmt, sf, relPath, initID, directImports, ctx) {
  const rawSpec = getRuntimeModuleSpec(stmt);
  if (!rawSpec) return;
  if (isAssetSpecifier(rawSpec)) {
    const targets = resolveAssetTargets(ctx.rootDir, relPath, rawSpec);
    const bindingIDs = ctx.state.assetImportBindings.get(stmt);
    for (const owner of bindingIDs?.length ? bindingIDs : [initID]) addOrderedUnique(ctx.filePatterns, owner, targets);
    return;
  }
  const targetFile = resolveLocalCodeFile(ctx.rootDir, relPath, rawSpec, ctx.relToAbs);
  if (targetFile && targetFile !== relPath) {
    directImports.add(targetFile);
    ctx.addEdge(initID, `${targetFile}#init:<init>`, `${relPath}:${formatSite(sf, stmt.getStart(sf))}`);
  }
}

function scanModuleImports(sf, relPath, ctx) {
  const initID = `${relPath}#init:<init>`;
  const directImports = new Set();
  for (const stmt of sf.statements) scanSingleImportStmt(stmt, sf, relPath, initID, directImports, ctx);
  ctx.fileDirectImports.set(relPath, directImports);
}

function linkInitStatement(stmt, initID, sf, ctx) {
  const site = `${ctx.relPath}:${formatSite(sf, stmt.getStart(sf))}`;
  if (ts.isVariableStatement(stmt)) {
    for (const vd of stmt.declarationList.declarations) {
      const id = ctx.state.nodeToDeclID.get(vd);
      if (id) ctx.addEdge(initID, id, site);
    }
    return;
  }
  const owned = ctx.state.nodeToDeclID.get(stmt);
  if (owned) { ctx.addEdge(initID, owned, site); return; }
  walkNodeForEdges(stmt, initID, sf, ctx, stmt);
}

function finalizeEdges(edges) {
  const seen = new Set();
  const out = [];
  for (const e of edges) {
    const key = `${e.from}\0${e.to}\0${e.kind}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(e);
  }
  return out.sort((a, b) => a.from.localeCompare(b.from) || a.to.localeCompare(b.to) || a.kind.localeCompare(b.kind));
}

function mapToSortedObject(map, sortValues) {
  const out = {};
  for (const key of [...map.keys()].sort()) {
    const vals = map.get(key);
    if (vals.length > 0) out[key] = sortValues ? [...vals].sort() : vals;
  }
  return out;
}

function walkDeclAndTestEntries(program, state, relToAbs, ctx) {
  for (const entry of state.declEntries) {
    const sf = program.getSourceFile(relToAbs.get(entry.file));
    if (!sf) continue;
    ctx.relPath = entry.file;
    walkNodeForEdges(entry.node, entry.declID, sf, ctx, entry.node);
  }
  for (const entry of state.testEntries) {
    const sf = program.getSourceFile(relToAbs.get(entry.file));
    if (!sf) continue;
    ctx.relPath = entry.file;
    if (entry.eachNode && ts.isCallExpression(entry.eachNode)) {
      for (const arg of entry.eachNode.arguments) walkNodeForEdges(arg, entry.declID, sf, ctx, arg);
    }
    if (entry.callbackNode) walkNodeForEdges(entry.callbackNode, entry.declID, sf, ctx, entry.callbackNode);
    for (const hook of entry.hooks) walkNodeForEdges(hook, entry.declID, sf, ctx, hook);
  }
}

function walkInitAndDeclaredSites(program, state, relToAbs, ctx) {
  for (const [relPath, stmts] of state.initStmtsByFile.entries()) {
    const sf = program.getSourceFile(relToAbs.get(relPath));
    if (!sf || stmts.length === 0) continue;
    ctx.relPath = relPath;
    for (const stmt of stmts) linkInitStatement(stmt, `${relPath}#init:<init>`, sf, ctx);
  }
  for (const d of state.decls) {
    if (d.dynamic_targets?.length > 0) {
      ctx.dynamicSites.push({ from: d.id, site: d.file, declared: d.dynamic_targets });
    }
  }
}

export function analyzeAllEdges(program, checker, state, rootDir, absToRel, relToAbs) {
  const edges = [];
  const ctx = {
    rootDir, checker, state, absToRel, relToAbs,
    byMethod: buildImplementorIndex(checker, state, absToRel),
    fileDecls: buildFileDeclIndex(state),
    fileDirectImports: new Map(),
    unresolved: [], dynamicSites: [],
    stringRefs: new Map(), filePatterns: new Map(),
    relPath: '',
    addEdge(from, to, site) {
      if (from && to && from !== to) edges.push({ from, to, kind: 'resolved', site });
    },
  };
  for (const [relPath, absPath] of relToAbs.entries()) {
    if (state.brokenFiles.has(relPath)) continue;
    const sf = program.getSourceFile(absPath);
    if (sf) scanModuleImports(sf, relPath, ctx);
  }
  for (const d of state.decls) {
    if (d.kind !== 'init' && !(d.kind === 'type' && d.body_hash === '')) {
      ctx.addEdge(d.id, `${d.file}#init:<init>`, '');
    }
  }
  walkDeclAndTestEntries(program, state, relToAbs, ctx);
  walkInitAndDeclaredSites(program, state, relToAbs, ctx);
  return {
    decls: [...state.decls].sort((a, b) => a.id.localeCompare(b.id)),
    edges: finalizeEdges(edges),
    unresolved: ctx.unresolved.sort((a, b) => a.from.localeCompare(b.from) || a.site.localeCompare(b.site) || a.name.localeCompare(b.name)),
    dynamic_sites: ctx.dynamicSites.sort((a, b) => a.from.localeCompare(b.from) || (a.site || '').localeCompare(b.site || '')),
    string_refs: mapToSortedObject(ctx.stringRefs, true),
    file_patterns: mapToSortedObject(ctx.filePatterns, false),
  };
}
