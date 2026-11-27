import { readFileSync } from 'node:fs';
import { posix, resolve } from 'node:path';
import ts from 'typescript';
import { canonFsPath, formatSite, isAssetSpecifier, isRegularFile, resolveRelativeToFile } from './host.mjs';

const RE_CSS_COMMENT = /\/\*[\s\S]*?\*\//g;
const RE_CSS_IMPORT = /@import\s+(?:url\(\s*)?(?:['"]([^'"]+)['"]|([^)\s;]+))/gi;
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

function resolveAssetTargets(rootDir, ownerFile, rawSpec) {
  const rel = resolveRelativeToFile(rootDir, ownerFile, rawSpec.split(/[?#]/, 1)[0]);
  return rel.toLowerCase().endsWith('.css') ? collectCssClosure(rootDir, rel) : [rel];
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

function isConfirmedExternalImportDecl(decl, absToRel, resolveModule) {
  const imp = findImportDecl(decl);
  if (!imp || !isStringToken(imp.moduleSpecifier)) return false;
  const ownerRel = absToRel.get(canonFsPath(decl.getSourceFile().fileName));
  if (!ownerRel) return true;
  return resolveModule(ownerRel, imp.moduleSpecifier.text)?.kind === 'external';
}

function isExternalSymbol(checker, sym, absToRel, resolveModule) {
  if (!sym) return false;
  const target = followAliases(checker, sym);
  const decls = target?.declarations;
  if (!decls || decls.length === 0) return false;
  return decls.every(d => !absToRel.has(canonFsPath(d.getSourceFile().fileName))
    || isConfirmedExternalImportDecl(d, absToRel, resolveModule));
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
  const p = decl.parent;
  if (p && (ts.isInterfaceDeclaration(p) || ts.isTypeLiteralNode(p))) return true;
  if (p && ts.isClassLike(p) && p.modifiers?.some(m => m.kind === ts.SyntaxKind.AbstractKeyword)) return true;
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

function getClassInstanceType(checker, cls) {
  const sym = (cls.name && checker.getSymbolAtLocation(cls.name)) || cls.symbol;
  if (sym) {
    const declared = checker.getDeclaredTypeOfSymbol(sym);
    if (declared && !isAnyOrUnknown(declared)) return declared;
  }
  const clsType = checker.getTypeAtLocation(cls);
  return checker.getSignaturesOfType(clsType, ts.SignatureKind.Construct)[0]?.getReturnType() ?? clsType;
}

function isCallableMemberDecl(id, state, checker, sym) {
  const d = state.declsByID.get(id);
  if (!d) return false;
  if (d.kind === 'method') return d.name !== 'constructor';
  if (d.kind === 'func') return true;
  if (!sym?.declarations?.length) return false;
  const t = checker.getTypeOfSymbolAtLocation(sym, sym.declarations[0]);
  return checker.getSignaturesOfType(t, ts.SignatureKind.Call).length > 0;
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
    const instType = getClassInstanceType(checker, cls);
    if (!instType) continue;
    const methods = new Map();
    for (const prop of instType.getProperties()) {
      const ids = symbolToProjectDecls(checker, prop, state, absToRel)
        .filter(id => isCallableMemberDecl(id, state, checker, prop));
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
      const direct = symbolToProjectDecls(checker, prop, state, absToRel)
        .filter(id => isCallableMemberDecl(id, state, checker, prop));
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

function isExportedCallableDecl(id, expSym, state, checker) {
  const d = state.declsByID.get(id);
  if (!d) return false;
  if (d.kind === 'func' || d.kind === 'method') return true;
  if (d.kind === 'type' && d.body_hash === '') return false;
  const target = followAliases(checker, expSym);
  const loc = target?.declarations?.[0] ?? expSym.declarations?.[0];
  if (!loc) return false;
  const t = checker.getTypeOfSymbolAtLocation(target || expSym, loc);
  return checker.getSignaturesOfType(t, ts.SignatureKind.Call).length > 0
    || checker.getSignaturesOfType(t, ts.SignatureKind.Construct).length > 0;
}

function buildExportedCallableIndex(program, checker, state, absToRel, relToAbs) {
  const byFile = new Map();
  for (const [relPath, absPath] of relToAbs.entries()) {
    if (state.brokenFiles.has(relPath)) continue;
    const sf = program.getSourceFile(absPath);
    const modSym = sf ? checker.getSymbolAtLocation(sf) : null;
    if (!modSym) continue;
    const set = new Set();
    for (const expSym of checker.getExportsOfModule(modSym)) {
      for (const id of symbolToProjectDecls(checker, expSym, state, absToRel)) {
        if (isExportedCallableDecl(id, expSym, state, checker)) set.add(id);
      }
    }
    if (set.size > 0) byFile.set(relPath, [...set].sort());
  }
  return byFile;
}

function collectMinimalFallbackDecls(ownerFile, ownerDeclID, ctx, prefix = '') {
  const out = new Set();
  const addFile = (rel, includeInit) => {
    for (const id of ctx.filePublicCallables.get(rel) ?? []) {
      if (id !== ownerDeclID) out.add(id);
    }
    if (includeInit) {
      const initDecl = ctx.state.declsByID.get(`${rel}#init:<init>`);
      if (initDecl?.body_hash) out.add(initDecl.id);
    }
  };
  if (prefix && (prefix.startsWith('.') || prefix.startsWith('/'))) {
    const resolved = resolveRelativeToFile(ctx.rootDir, ownerFile, prefix);
    const dirPrefix = resolved.endsWith('/') ? resolved : `${resolved}/`;
    for (const rel of ctx.relToAbs.keys()) {
      if (rel.startsWith(resolved) || rel.startsWith(dirPrefix)) addFile(rel, true);
    }
    if (out.size > 0) return [...out].sort();
  }
  const dir = posix.dirname(ownerFile);
  for (const rel of ctx.relToAbs.keys()) {
    if (posix.dirname(rel) === dir) addFile(rel, false);
  }
  for (const imp of ctx.fileDirectImports.get(ownerFile) ?? []) addFile(imp, false);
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
  return ts.isArrayLiteralExpression(arg) ? arg.elements.filter(isStringToken).map(el => el.text) : [];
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
  return { propSym, targets };
}

function handlePropertyCall(callNode, receiver, propName, ownerDeclID, sf, ctx) {
  const site = `${ctx.relPath}:${formatSite(sf, callNode.getStart(sf))}`;
  const recvSym = ts.isIdentifier(receiver) ? ctx.checker.getSymbolAtLocation(receiver) : null;
  const receiverType = ctx.checker.getNonNullableType(ctx.checker.getTypeAtLocation(receiver));
  if (isAnyOrUnknown(receiverType)) {
    if (recvSym && isExternalSymbol(ctx.checker, recvSym, ctx.absToRel, ctx.resolveModule)) return;
    ctx.unresolved.push({ site, from: ownerDeclID, language: 'ts', name: propName });
    return;
  }
  const { propSym, targets } = resolvePropertyTargets(callNode, receiverType, propName, ctx);
  if (targets.size > 0) {
    for (const to of targets) ctx.addEdge(ownerDeclID, to, site);
    return;
  }
  if (isExternalSymbol(ctx.checker, propSym, ctx.absToRel, ctx.resolveModule)
    || isExternalSymbol(ctx.checker, recvSym, ctx.absToRel, ctx.resolveModule)
    || (ts.isIdentifier(receiver) && BUILTIN_GLOBALS.has(receiver.text))) return;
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
    const mod = ctx.resolveModule(ctx.relPath, rawSpec);
    if (mod?.kind === 'local') ctx.addEdge(ownerDeclID, `${mod.rel}#init:<init>`, site);
    return;
  }
  const prefix = arg0 ? extractStaticImportPrefix(arg0) : '';
  const fallbacks = collectMinimalFallbackDecls(ctx.relPath, ownerDeclID, ctx, prefix);
  recordDynamicOrDeclared(ownerDeclID, site, fallbacks, ctx);
}

function isInlineLocalFunc(sym) {
  const decls = sym?.declarations;
  if (!decls || decls.length === 0) return false;
  return decls.every(d => {
    if (ts.isFunctionDeclaration(d) && d.body) return true;
    if (!ts.isVariableDeclaration(d) || !d.initializer) return false;
    if (!ts.isVariableDeclarationList(d.parent) || !(d.parent.flags & ts.NodeFlags.Const)) return false;
    return ts.isArrowFunction(d.initializer) || ts.isFunctionExpression(d.initializer);
  });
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
  if (isExternalSymbol(ctx.checker, sym, ctx.absToRel, ctx.resolveModule) || isInlineLocalFunc(sym)) return;
  if (ts.isIdentifier(callee) && !BUILTIN_GLOBALS.has(callee.text)) {
    ctx.unresolved.push({ site, from: ownerDeclID, language: 'ts', name: callee.text });
  }
}

function handleJsxTag(tagName, ownerDeclID, sf, ctx) {
  if (ts.isIdentifier(tagName) && /^[a-z]/.test(tagName.text)) return;
  const sym = ctx.checker.getSymbolAtLocation(tagName);
  const targets = symbolToProjectDecls(ctx.checker, sym, ctx.state, ctx.absToRel);
  const site = `${ctx.relPath}:${formatSite(sf, tagName.getStart(sf))}`;
  if (targets.length > 0) {
    for (const to of targets) ctx.addEdge(ownerDeclID, to, site);
    return;
  }
  if (isExternalSymbol(ctx.checker, sym, ctx.absToRel, ctx.resolveModule) || isInlineLocalFunc(sym)) return;
  if (ts.isIdentifier(tagName) && !BUILTIN_GLOBALS.has(tagName.text)) {
    ctx.unresolved.push({ site, from: ownerDeclID, language: 'ts', name: tagName.text });
  }
}

function isDeclarationNameNode(node) {
  const p = node.parent;
  if (!p) return false;
  if (ts.isBindingElement(p) && (p.name === node || p.propertyName === node)) return true;
  if ((ts.isFunctionLike(p) || ts.isClassLike(p) || ts.isVariableDeclaration(p)
    || ts.isParameter(p) || ts.isPropertyDeclaration(p) || ts.isPropertyAssignment(p)
    || ts.isEnumMember(p)) && p.name === node) return true;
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
  return ts.isFunctionLike(node) || ts.isClassLike(node)
    || ts.isMethodDeclaration(node) || ts.isPropertyDeclaration(node);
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
    return (stmt.importClause?.isTypeOnly || !isStringToken(stmt.moduleSpecifier)) ? null : stmt.moduleSpecifier.text;
  }
  if (ts.isExportDeclaration(stmt)) {
    return (stmt.isTypeOnly || !stmt.moduleSpecifier || !isStringToken(stmt.moduleSpecifier)) ? null : stmt.moduleSpecifier.text;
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
  const mod = ctx.resolveModule(relPath, rawSpec);
  if (mod?.kind === 'local' && mod.rel !== relPath) {
    directImports.add(mod.rel);
    ctx.addEdge(initID, `${mod.rel}#init:<init>`, `${relPath}:${formatSite(sf, stmt.getStart(sf))}`);
  }
}

function linkInitStatement(stmt, initID, sf, ctx) {
  const site = `${ctx.relPath}:${formatSite(sf, stmt.getStart(sf))}`;
  if (ts.isVariableStatement(stmt)) {
    for (const vd of stmt.declarationList.declarations) {
      const ids = ctx.state.varDeclBindings.get(vd) ?? [];
      for (const id of ids) ctx.addEdge(initID, id, site);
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

export function analyzeAllEdges(program, checker, state, rootDir, absToRel, relToAbs, resolveModule) {
  const edges = [];
  const ctx = {
    rootDir, checker, state, absToRel, relToAbs, resolveModule,
    byMethod: buildImplementorIndex(checker, state, absToRel),
    filePublicCallables: buildExportedCallableIndex(program, checker, state, absToRel, relToAbs),
    fileDirectImports: new Map(), unresolved: [], dynamicSites: [],
    stringRefs: new Map(), filePatterns: new Map(), relPath: '',
    addEdge(from, to, site) {
      if (from && to && from !== to) edges.push({ from, to, kind: 'resolved', site });
    },
  };
  for (const [relPath, absPath] of relToAbs.entries()) {
    if (state.brokenFiles.has(relPath)) continue;
    const sf = program.getSourceFile(absPath);
    if (!sf) continue;
    const directImports = new Set();
    for (const stmt of sf.statements) scanSingleImportStmt(stmt, sf, relPath, `${relPath}#init:<init>`, directImports, ctx);
    ctx.fileDirectImports.set(relPath, directImports);
  }
  for (const d of state.decls) {
    if (d.kind !== 'init' && !(d.kind === 'type' && d.body_hash === '')) ctx.addEdge(d.id, `${d.file}#init:<init>`, '');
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
