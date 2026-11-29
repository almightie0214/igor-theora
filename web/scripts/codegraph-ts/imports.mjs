import { posix } from 'node:path';
import ts from 'typescript';
import {
  formatSite, isAssetSpecifier, isRuntimeImportOrExportStmt, isStringToken,
  resolveAssetTargets, resolveRelativeToFile,
} from './host.mjs';

const RE_URL_SPECIFIER = /^(?:[a-zA-Z][a-zA-Z0-9+.-]*:|\/\/)/;

export function addOrderedPatterns(map, key, values) {
  let list = map.get(key);
  if (!list) { list = []; map.set(key, list); }
  for (const val of values) {
    if (val) list.push(val);
  }
}

function recordAssetImport(rawSpec, owners, relPath, ctx) {
  const dst = rawSpec.includes('?') ? ctx.filePatterns : ctx.assetImports;
  const targets = resolveAssetTargets(ctx.rootDir, relPath, rawSpec);
  for (const owner of owners) addOrderedPatterns(dst, owner, targets);
}

export function isImportMetaGlob(node) {
  if (!ts.isCallExpression(node) || !ts.isPropertyAccessExpression(node.expression)) return false;
  if (node.expression.name.text !== 'glob') return false;
  const target = node.expression.expression;
  return ts.isMetaProperty(target) && target.keywordToken === ts.SyntaxKind.ImportKeyword;
}

export function extractGlobPatterns(arg) {
  if (!arg) return [];
  if (isStringToken(arg)) return [arg.text];
  return ts.isArrayLiteralExpression(arg) ? arg.elements.filter(isStringToken).map(el => el.text) : [];
}

export function recordDynamicOrDeclared(ownerDeclID, site, fallbacks, ctx) {
  const decl = ctx.state.declsByID.get(ownerDeclID);
  if (decl?.dynamic_targets?.length > 0) return;
  if (decl) decl.undeclared_dynamic = true;
  ctx.dynamicSites.push({ from: ownerDeclID, site, fallbacks, fallbacks_resolved: true });
}

export function collectMinimalFallbackDecls(ownerFile, ownerDeclID, ctx, prefix = '') {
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
    return [...out].sort();
  }
  const dir = posix.dirname(ownerFile);
  for (const rel of ctx.relToAbs.keys()) {
    if (posix.dirname(rel) === dir) addFile(rel, false);
  }
  for (const imp of ctx.fileDirectImports.get(ownerFile) ?? []) addFile(imp, false);
  return [...out].sort();
}

function isUrlSpecifier(spec) {
  return Boolean(spec) && RE_URL_SPECIFIER.test(spec);
}

function unwrapParen(expr) {
  let cur = expr;
  while (cur && ts.isParenthesizedExpression(cur)) cur = cur.expression;
  return cur;
}

function getStaticTemplateLiteral(expr, checker) {
  let out = expr.head.text;
  for (const span of expr.templateSpans) {
    const part = getStaticStringLiteral(span.expression, checker);
    if (part === null) return null;
    out += part + span.literal.text;
  }
  return out;
}

function getStaticStringLiteral(rawExpr, checker) {
  const expr = unwrapParen(rawExpr);
  if (!expr) return null;
  if (isStringToken(expr)) return expr.text;
  if (ts.isTemplateExpression(expr)) return getStaticTemplateLiteral(expr, checker);
  if (ts.isBinaryExpression(expr) && expr.operatorToken.kind === ts.SyntaxKind.PlusToken) {
    const left = getStaticStringLiteral(expr.left, checker);
    const right = left !== null ? getStaticStringLiteral(expr.right, checker) : null;
    return right !== null ? left + right : null;
  }
  const type = checker.getTypeAtLocation(expr);
  return type?.isStringLiteral() ? type.value : null;
}

function getStaticStringLiterals(rawExpr, checker) {
  const expr = unwrapParen(rawExpr);
  if (!expr) return null;
  const single = getStaticStringLiteral(expr, checker);
  if (single !== null) return [single];
  const type = checker.getTypeAtLocation(expr);
  if (type?.isUnion() && type.types.length > 0 && type.types.every(t => t.isStringLiteral())) {
    return type.types.map(t => t.value);
  }
  return null;
}

function extractTemplatePrefix(expr, checker) {
  let prefix = expr.head.text;
  for (const span of expr.templateSpans) {
    const lit = getStaticStringLiteral(span.expression, checker);
    if (lit !== null) {
      prefix += lit + span.literal.text;
      continue;
    }
    prefix += extractStaticImportPrefix(span.expression, checker);
    break;
  }
  return prefix;
}

function extractStaticImportPrefix(rawExpr, checker) {
  const expr = unwrapParen(rawExpr);
  if (!expr) return '';
  const lit = getStaticStringLiteral(expr, checker);
  if (lit !== null) return lit;
  if (ts.isTemplateExpression(expr)) return extractTemplatePrefix(expr, checker);
  if (ts.isBinaryExpression(expr) && expr.operatorToken.kind === ts.SyntaxKind.PlusToken) {
    const leftLit = getStaticStringLiteral(expr.left, checker);
    if (leftLit !== null) return leftLit + extractStaticImportPrefix(expr.right, checker);
    return extractStaticImportPrefix(expr.left, checker);
  }
  const type = checker.getTypeAtLocation(expr);
  if (type && (type.flags & ts.TypeFlags.TemplateLiteral) !== 0 && typeof type.texts?.[0] === 'string') {
    return type.texts[0];
  }
  return '';
}

function handleStaticImportSpec(rawSpec, ownerDeclID, site, ctx) {
  if (!rawSpec || isUrlSpecifier(rawSpec)) return;
  if (isAssetSpecifier(rawSpec)) {
    recordAssetImport(rawSpec, [ownerDeclID], ctx.relPath, ctx);
    return;
  }
  const mod = ctx.resolveModule(ctx.relPath, rawSpec);
  if (mod?.kind === 'local') ctx.addEdge(ownerDeclID, `${mod.rel}#init:<init>`, site);
}

export function handleDynamicImport(callNode, ownerDeclID, sf, ctx) {
  const arg0 = callNode.arguments[0];
  const site = `${ctx.relPath}:${formatSite(sf, callNode.getStart(sf))}`;
  const literals = getStaticStringLiterals(arg0, ctx.checker);
  if (literals !== null) {
    for (const rawSpec of literals) handleStaticImportSpec(rawSpec, ownerDeclID, site, ctx);
    return;
  }
  const prefix = extractStaticImportPrefix(arg0, ctx.checker);
  if (isUrlSpecifier(prefix)) return;
  const fallbacks = collectMinimalFallbackDecls(ctx.relPath, ownerDeclID, ctx, prefix);
  recordDynamicOrDeclared(ownerDeclID, site, fallbacks, ctx);
}

function getRuntimeModuleSpec(stmt) {
  if (!isRuntimeImportOrExportStmt(stmt)) return null;
  return (stmt.moduleSpecifier && isStringToken(stmt.moduleSpecifier)) ? stmt.moduleSpecifier.text : null;
}

export function scanSingleImportStmt(stmt, sf, relPath, initID, directImports, ctx) {
  const rawSpec = getRuntimeModuleSpec(stmt);
  if (!rawSpec) return;
  if (isAssetSpecifier(rawSpec)) {
    const bindingIDs = ctx.state.assetImportBindings.get(stmt);
    recordAssetImport(rawSpec, bindingIDs?.length ? bindingIDs : [initID], relPath, ctx);
    return;
  }
  const mod = ctx.resolveModule(relPath, rawSpec);
  if (mod?.kind === 'local' && mod.rel !== relPath) {
    directImports.add(mod.rel);
    ctx.addEdge(initID, `${mod.rel}#init:<init>`, `${relPath}:${formatSite(sf, stmt.getStart(sf))}`);
  }
}
