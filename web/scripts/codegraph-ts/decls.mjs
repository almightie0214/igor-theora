import ts from 'typescript';
import {
  collectDirectivePatterns, extractPureDeclOrderToken, extractRuntimeBindingTokens,
  isAssetSpecifier, isStringToken, sha256Hex,
} from './host.mjs';

const TEST_FNS = new Set(['it', 'test']);
const DESCRIBE_FNS = new Set(['describe', 'suite']);
const HOOK_FNS = new Set(['beforeEach', 'afterEach', 'beforeAll', 'afterAll', 'before', 'after']);
const PURE_UNARY = new Set([ts.SyntaxKind.MinusToken, ts.SyntaxKind.PlusToken, ts.SyntaxKind.ExclamationToken, ts.SyntaxKind.TildeToken]);
const PURE_TOP_STMT_KINDS = new Set([
  ts.SyntaxKind.ImportDeclaration, ts.SyntaxKind.ExportDeclaration, ts.SyntaxKind.FunctionDeclaration,
  ts.SyntaxKind.TypeAliasDeclaration, ts.SyntaxKind.InterfaceDeclaration, ts.SyntaxKind.EmptyStatement,
]);
const PURE_PRIM_KINDS = new Set([
  ts.SyntaxKind.TrueKeyword, ts.SyntaxKind.FalseKeyword, ts.SyntaxKind.NullKeyword, ts.SyntaxKind.UndefinedKeyword,
]);
const PARAM_PROP_MODS = new Set([ts.SyntaxKind.PublicKeyword, ts.SyntaxKind.PrivateKeyword, ts.SyntaxKind.ProtectedKeyword, ts.SyntaxKind.ReadonlyKeyword]);
const SKIP_MODS = new Set([...PARAM_PROP_MODS, ts.SyntaxKind.OverrideKeyword, ts.SyntaxKind.AbstractKeyword, ts.SyntaxKind.DeclareKeyword]);

export const hasModifier = (node, kind) => Boolean(node.modifiers?.some(m => m.kind === kind));
const hasDecorators = node => Boolean(node?.modifiers?.some(m => ts.isDecorator(m)));

function unwrapExpr(expr) {
  let cur = expr;
  while (cur && (ts.isParenthesizedExpression(cur) || isTypeWrapperExpr(cur))) cur = cur.expression;
  return cur;
}

function isPurePrimitiveLiteral(expr) {
  return isStringToken(expr) || ts.isNumericLiteral(expr) || ts.isBigIntLiteral(expr)
    || PURE_PRIM_KINDS.has(expr.kind) || (ts.isIdentifier(expr) && expr.text === 'undefined');
}

function isPureKeyExpr(rawExpr) {
  const expr = unwrapExpr(rawExpr);
  if (!expr) return false;
  if (isPurePrimitiveLiteral(expr)) return true;
  if (!ts.isPrefixUnaryExpression(expr) || !PURE_UNARY.has(expr.operator)) return false;
  const op = unwrapExpr(expr.operand);
  return Boolean(op) && !(expr.operator === ts.SyntaxKind.PlusToken && ts.isBigIntLiteral(op)) && isPureKeyExpr(op);
}

function isPureSpreadTarget(rawExpr, allowGetters) {
  const expr = unwrapExpr(rawExpr);
  return Boolean(expr) && (isStringToken(expr) || (ts.isArrayLiteralExpression(expr) && isPureExpr(expr, allowGetters)));
}

function isPureExpr(rawExpr, allowGetters = true) {
  const expr = unwrapExpr(rawExpr);
  if (!expr) return false;
  if (ts.isArrowFunction(expr) || ts.isFunctionExpression(expr) || isPurePrimitiveLiteral(expr) || ts.isRegularExpressionLiteral(expr)) return true;
  if (ts.isClassExpression(expr)) return isPureClassLike(expr);
  if (ts.isPrefixUnaryExpression(expr)) return isPureKeyExpr(expr);
  if (ts.isArrayLiteralExpression(expr)) {
    return expr.elements.every(el => ts.isOmittedExpression(el)
      || (ts.isSpreadElement(el) ? isPureSpreadTarget(el.expression, allowGetters) : isPureExpr(el, allowGetters)));
  }
  return ts.isObjectLiteralExpression(expr) && expr.properties.every(p => isPureObjProp(p, allowGetters));
}

function isPureObjProp(prop, allowGetters) {
  const keyOk = !ts.isComputedPropertyName(prop.name) || isPureKeyExpr(prop.name.expression);
  if (ts.isPropertyAssignment(prop)) return keyOk && isPureExpr(prop.initializer, allowGetters);
  return keyOk && (ts.isMethodDeclaration(prop) || ts.isSetAccessorDeclaration(prop) || (allowGetters && ts.isGetAccessorDeclaration(prop)));
}

function bindingElemExprs(el) {
  return [
    ...(el.propertyName && ts.isComputedPropertyName(el.propertyName) ? [el.propertyName.expression] : []),
    ...(el.initializer ? [el.initializer] : []),
  ];
}

function isPureBindingElement(el) {
  if (ts.isOmittedExpression(el)) return true;
  if (el.propertyName && ts.isComputedPropertyName(el.propertyName) && !isPureKeyExpr(el.propertyName.expression)) return false;
  if (ts.isIdentifier(el.name)) return !el.initializer || isPureExpr(el.initializer);
  return (!el.initializer || isPureDestructuredInit(el.name, el.initializer)) && el.name.elements.every(isPureBindingElement);
}

function isPureDestructuredInit(pattern, rawInit) {
  const init = unwrapExpr(rawInit);
  const shapeOk = Boolean(init) && (ts.isObjectBindingPattern(pattern)
    ? ts.isObjectLiteralExpression(init)
    : (ts.isArrayBindingPattern(pattern) && ts.isArrayLiteralExpression(init)));
  return shapeOk && isPureExpr(init, false) && pattern.elements.every(isPureBindingElement);
}

function isPureVarDecl(d) {
  return ts.isIdentifier(d.name)
    ? (!d.initializer || isPureExpr(d.initializer))
    : (Boolean(d.initializer) && isPureDestructuredInit(d.name, d.initializer));
}

function hasImpureExtends(cls) {
  return Boolean(cls.heritageClauses?.some(h => h.token === ts.SyntaxKind.ExtendsKeyword
    && h.types.some(t => unwrapExpr(t.expression)?.kind !== ts.SyntaxKind.NullKeyword)));
}

function isPureClassLike(cls) {
  if (hasDecorators(cls) || hasImpureExtends(cls)) return false;
  return cls.members.every(m => {
    if (ts.isClassStaticBlockDeclaration(m) || hasDecorators(m)) return false;
    if (m.name && ts.isComputedPropertyName(m.name) && !isPureKeyExpr(m.name.expression)) return false;
    if (ts.isFunctionLike(m) && m.parameters.some(hasDecorators)) return false;
    return !hasModifier(m, ts.SyntaxKind.StaticKeyword) || !ts.isPropertyDeclaration(m)
      || !m.initializer || isPureExpr(m.initializer);
  });
}

function isPureTopLevelStmt(stmt) {
  if (PURE_TOP_STMT_KINDS.has(stmt.kind) || (ts.isImportEqualsDeclaration(stmt) && stmt.isTypeOnly)) return true;
  if (ts.isEnumDeclaration(stmt)) return stmt.members.every(m => !m.initializer || isPureExpr(m.initializer));
  if (ts.isClassDeclaration(stmt)) return isPureClassLike(stmt);
  if (ts.isExportAssignment(stmt)) return ts.isIdentifier(stmt.expression) || isPureExpr(stmt.expression);
  if (!ts.isVariableStatement(stmt)) return false;
  const declFlags = stmt.declarationList.flags & VAR_DECL_FLAG_MASK;
  return (declFlags === ts.NodeFlags.Const || declFlags === ts.NodeFlags.Let)
    && stmt.declarationList.declarations.every(isPureVarDecl);
}

function shouldSkipRuntimeNode(node) {
  if (ts.isTypeNode(node) || ts.isTypeParameterDeclaration(node) || ts.isInterfaceDeclaration(node)
    || ts.isTypeAliasDeclaration(node)) return true;
  if (ts.isHeritageClause(node) && node.token === ts.SyntaxKind.ImplementsKeyword) return true;
  if (hasModifier(node, ts.SyntaxKind.DeclareKeyword)) return true;
  return SKIP_MODS.has(node.kind);
}

function pushParamRuntimeTokens(param, sf, out, isCtor) {
  if (ts.isIdentifier(param.name) && param.name.text === 'this') return;
  pushDecorators(param, sf, out);
  if (isCtor && param.modifiers?.some(m => PARAM_PROP_MODS.has(m.kind))) out.push('paramProp');
  if (param.dotDotDotToken) out.push('...');
  pushRuntimeTokens(param.name, sf, out);
  if (param.initializer) { out.push('='); pushRuntimeTokens(param.initializer, sf, out); }
}

function pushDecorators(node, sf, out) {
  for (const m of node.modifiers ?? []) { if (ts.isDecorator(m)) pushRuntimeTokens(m, sf, out); }
}

function pushExportModifiers(node, out) {
  if (hasModifier(node, ts.SyntaxKind.ExportKeyword)) out.push('export');
  if (hasModifier(node, ts.SyntaxKind.DefaultKeyword)) out.push('default');
}

const VAR_DECL_FLAG_MASK = ts.NodeFlags.Const | ts.NodeFlags.Let | ts.NodeFlags.Using | ts.NodeFlags.AwaitUsing;

function varListFlags(node) {
  return ts.isVariableDeclarationList(node) ? (node.flags & VAR_DECL_FLAG_MASK) : 0;
}

function pushScalarRuntimeProps(node, out) {
  if (ts.isPrefixUnaryExpression(node) || ts.isPostfixUnaryExpression(node)) out.push(`op:${node.operator}`);
  else if (ts.isMetaProperty(node)) out.push(`meta:${node.keywordToken}`);
  else if (ts.isVariableDeclarationList(node)) out.push(`vf:${varListFlags(node)}`);
  if (hasModifier(node, ts.SyntaxKind.StaticKeyword)) out.push('static');
}

function pushFuncRuntimeTokens(node, sf, out) {
  out.push(`fn:${node.kind}`);
  pushExportModifiers(node, out);
  pushDecorators(node, sf, out);
  if (hasModifier(node, ts.SyntaxKind.StaticKeyword)) out.push('static');
  if (hasModifier(node, ts.SyntaxKind.AsyncKeyword)) out.push('async');
  if (node.asteriskToken) out.push('*');
  if (node.name) pushRuntimeTokens(node.name, sf, out);
  const isCtor = ts.isConstructorDeclaration(node);
  out.push('(');
  for (const p of node.parameters) pushParamRuntimeTokens(p, sf, out, isCtor);
  out.push(')');
  if (node.body) pushRuntimeTokens(node.body, sf, out);
}

function pushCallRuntimeTokens(node, sf, out) {
  out.push(`call:${node.kind}`);
  pushRuntimeTokens(node.expression, sf, out);
  if (node.questionDotToken) out.push('?.');
  out.push('(');
  for (const arg of node.arguments ?? []) pushRuntimeTokens(arg, sf, out);
  out.push(')');
}

const isTypeWrapperExpr = node => ts.isAsExpression(node) || ts.isSatisfiesExpression(node)
  || ts.isTypeAssertionExpression(node) || ts.isNonNullExpression(node);

function pushVarDeclRuntimeTokens(node, sf, out) {
  if (node.parent?.parent && ts.isVariableStatement(node.parent.parent)) pushExportModifiers(node.parent.parent, out);
  out.push(`var:${varListFlags(node.parent)}`);
  pushRuntimeTokens(node.name, sf, out);
  if (node.initializer) { out.push('='); pushRuntimeTokens(node.initializer, sf, out); }
}

function pushRuntimeTokens(node, sf, out) {
  if (!node || shouldSkipRuntimeNode(node)) return;
  if (isTypeWrapperExpr(node)) { pushRuntimeTokens(node.expression, sf, out); return; }
  if (ts.isParenthesizedExpression(node) && isTypeWrapperExpr(node.expression)) { pushRuntimeTokens(node.expression.expression, sf, out); return; }
  if (ts.isFunctionLike(node)) { pushFuncRuntimeTokens(node, sf, out); return; }
  if (ts.isCallExpression(node) || ts.isNewExpression(node)) { pushCallRuntimeTokens(node, sf, out); return; }
  if (ts.isVariableDeclaration(node)) { pushVarDeclRuntimeTokens(node, sf, out); return; }
  if (ts.isTaggedTemplateExpression(node)) { pushRuntimeTokens(node.tag, sf, out); pushRuntimeTokens(node.template, sf, out); return; }
  if (node.getChildCount(sf) === 0) { out.push(`${node.kind}:${node.getText(sf)}`); return; }
  out.push(`<${node.kind}`);
  pushScalarRuntimeProps(node, out);
  ts.forEachChild(node, child => pushRuntimeTokens(child, sf, out));
  out.push(`/${node.kind}>`);
}

function pushSigTokens(node, sf, out) {
  if (!node) return;
  if (node.getChildCount(sf) === 0) { out.push(`${node.kind}:${node.getText(sf)}`); return; }
  out.push(`<${node.kind}`);
  pushScalarRuntimeProps(node, out);
  ts.forEachChild(node, child => { if (!(ts.isBlock(child) && ts.isFunctionLike(node))) pushSigTokens(child, sf, out); });
  out.push(`/${node.kind}>`);
}

function hashRuntime(nodes, sf) {
  const out = [];
  for (const n of nodes) pushRuntimeTokens(n, sf, out);
  return out.length > 0 ? sha256Hex(out.join('\0')) : '';
}

function hashSig(node, sf) {
  const out = [];
  pushSigTokens(node, sf, out);
  return sha256Hex(out.join('\0'));
}

function isNonMethodClassField(member) {
  if (!ts.isPropertyDeclaration(member) || hasModifier(member, ts.SyntaxKind.DeclareKeyword)
    || hasModifier(member, ts.SyntaxKind.AbstractKeyword)) return false;
  if (!member.initializer) return true;
  const init = unwrapExpr(member.initializer);
  return !ts.isArrowFunction(init) && !ts.isFunctionExpression(init);
}

function hashClassHeader(cls, sf) {
  const out = ['class'];
  pushExportModifiers(cls, out);
  pushDecorators(cls, sf, out);
  for (const hc of cls.heritageClauses ?? []) {
    if (hc.token === ts.SyntaxKind.ExtendsKeyword) pushRuntimeTokens(hc, sf, out);
  }
  for (const member of cls.members) {
    if (ts.isClassStaticBlockDeclaration(member)) pushRuntimeTokens(member, sf, out);
    else if (isNonMethodClassField(member)) {
      out.push('field');
      pushDecorators(member, sf, out);
      if (hasModifier(member, ts.SyntaxKind.StaticKeyword)) out.push('static');
      if (hasModifier(member, ts.SyntaxKind.AccessorKeyword)) out.push('accessor');
      pushRuntimeTokens(member.name, sf, out);
      if (member.initializer) { out.push('='); pushRuntimeTokens(member.initializer, sf, out); }
    }
  }
  return sha256Hex(out.join('\0'));
}

function detectRunner(sf, relPath) {
  for (const stmt of sf.statements) {
    if (!ts.isImportDeclaration(stmt) || !isStringToken(stmt.moduleSpecifier)) continue;
    const spec = stmt.moduleSpecifier.text;
    if (spec === 'node:test') return 'node-test';
    if (spec === '@playwright/test') return 'playwright';
  }
  return /(?:^|\/)e2e\/.*\.spec\.[^/]+$/.test(relPath) ? 'playwright' : 'vitest';
}

function classifyCalleeChain(expr) {
  let isEach = false;
  let cur = expr;
  if (ts.isCallExpression(cur) && ts.isPropertyAccessExpression(cur.expression)
    && (cur.expression.name.text === 'each' || cur.expression.name.text === 'for')) {
    isEach = true; cur = cur.expression.expression;
  } else if (ts.isTaggedTemplateExpression(cur) && ts.isPropertyAccessExpression(cur.tag) && cur.tag.name.text === 'each') {
    isEach = true; cur = cur.tag.expression;
  }
  const parts = [];
  while (ts.isPropertyAccessExpression(cur)) { parts.unshift(cur.name.text); cur = cur.expression; }
  if (!ts.isIdentifier(cur)) return null;
  parts.unshift(cur.text);
  return { root: parts[0], parts, isEach, eachNode: isEach ? expr : null };
}

function classifyTestCall(callNode) {
  const info = classifyCalleeChain(callNode.expression);
  if (!info) return null;
  const { root, parts, isEach, eachNode } = info;
  if (HOOK_FNS.has(root) && parts.length === 1) return { role: 'hook', name: root };
  if (root === 'test' && parts.length === 2 && HOOK_FNS.has(parts[1])) return { role: 'hook', name: parts[1] };
  if (DESCRIBE_FNS.has(root) || (root === 'test' && parts[1] === 'describe')) return { role: 'describe', isEach, eachNode };
  return TEST_FNS.has(root) ? { role: 'test', isEach, eachNode } : null;
}

const escapeRegExp = str => str.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

function formatEachTitle(raw) {
  const re = /%%|%[sdifjoO#$]|\$(?:#|[A-Za-z0-9_.]+)/g;
  if (!re.test(raw)) return { kind: 'static', text: raw };
  re.lastIndex = 0;
  let out = '';
  let last = 0;
  for (const m of raw.matchAll(re)) {
    out += escapeRegExp(raw.slice(last, m.index)) + (m[0] === '%%' ? '%' : '.*');
    last = m.index + m[0].length;
  }
  return { kind: 'pattern', regexPart: out + escapeRegExp(raw.slice(last)) };
}

function parseTitleSegment(arg, isEach) {
  if (!arg) return { kind: 'dynamic' };
  if (isStringToken(arg)) return isEach ? formatEachTitle(arg.text) : { kind: 'static', text: arg.text };
  if (ts.isTemplateExpression(arg)) {
    let regexPart = escapeRegExp(arg.head.text);
    for (const span of arg.templateSpans) regexPart += `.*${escapeRegExp(span.literal.text)}`;
    return { kind: 'pattern', regexPart };
  }
  return { kind: 'dynamic' };
}

function combineTitleSegments(segments) {
  if (segments.some(s => s.kind === 'dynamic')) return '*';
  if (segments.every(s => s.kind === 'static')) return segments.map(s => s.text).join(' > ');
  return `re:^${segments.map(s => (s.kind === 'pattern' ? s.regexPart : escapeRegExp(s.text))).join(' > ')}$`;
}

function findCallbackArg(args) {
  for (let i = args.length - 1; i >= 0; i--) {
    const arg = unwrapExpr(args[i]);
    if (ts.isArrowFunction(arg) || ts.isFunctionExpression(arg)) return arg;
  }
  return null;
}

function uniqueDeclID(state, baseID) {
  let id = baseID;
  let idx = 2;
  while (state.declsByID.has(id)) id = `${baseID}#${idx++}`;
  return id;
}

function makeDecl(state, relPath, kind, qualName, name, opts) {
  const id = uniqueDeclID(state, `${relPath}#${kind}:${qualName}`);
  const decl = { id, file: relPath, language: 'ts', kind, name, body_hash: opts.bodyHash, sig_hash: opts.sigHash };
  if (opts.receiver) decl.receiver = opts.receiver;
  if (opts.runner) decl.runner = opts.runner;
  if (opts.testCase) decl.test_case = opts.testCase;
  if (opts.targets?.length > 0) decl.dynamic_targets = opts.targets;
  return decl;
}

function addDecl(state, decl, astNodes, bodyNode) {
  state.decls.push(decl);
  state.declsByID.set(decl.id, decl);
  for (const n of astNodes) { if (n) state.nodeToDeclID.set(n, decl.id); }
  if (bodyNode) state.declEntries.push({ declID: decl.id, node: bodyNode, file: decl.file });
}

function getPropertyNameText(nameNode) {
  if (!nameNode) return null;
  if (ts.isIdentifier(nameNode) || isStringToken(nameNode) || ts.isNumericLiteral(nameNode)) return nameNode.text;
  return null;
}

function extractObjLiteralMethods(objLit, ownerName, sf, relPath, state) {
  const methods = new Map();
  for (const prop of objLit.properties) {
    const fnNode = ts.isMethodDeclaration(prop) ? prop
      : (ts.isPropertyAssignment(prop) && (ts.isArrowFunction(unwrapExpr(prop.initializer))
        || ts.isFunctionExpression(unwrapExpr(prop.initializer))) ? unwrapExpr(prop.initializer) : null);
    const propName = fnNode ? getPropertyNameText(prop.name) : null;
    if (!propName || !fnNode) continue;
    const decl = makeDecl(state, relPath, 'method', `${ownerName}.${propName}`, propName, {
      receiver: ownerName, bodyHash: hashRuntime([fnNode], sf), sigHash: hashSig(fnNode, sf),
      targets: collectDirectivePatterns(sf, [prop]),
    });
    addDecl(state, decl, [prop, prop.name, fnNode], fnNode);
    methods.set(propName, [...(methods.get(propName) ?? []), decl.id]);
  }
  if (methods.size > 0) state.objectImplementors.push({ node: objLit, methods, file: relPath });
}

function scanReturnedObjLiterals(bodyNode, ownerName, sf, relPath, state) {
  const visit = node => {
    if (ts.isFunctionLike(node) && node !== bodyNode) return;
    if (ts.isReturnStatement(node) && node.expression) {
      const inner = unwrapExpr(node.expression);
      if (ts.isObjectLiteralExpression(inner)) extractObjLiteralMethods(inner, ownerName, sf, relPath, state);
    }
    ts.forEachChild(node, visit);
  };
  visit(bodyNode);
}

function resolveClassMemberFn(member) {
  if (ts.isConstructorDeclaration(member) && member.body) return { name: 'constructor', fn: member };
  if ((ts.isMethodDeclaration(member) || ts.isGetAccessorDeclaration(member)
    || ts.isSetAccessorDeclaration(member)) && member.body) {
    return { name: getPropertyNameText(member.name), fn: member };
  }
  if (ts.isPropertyDeclaration(member) && member.initializer) {
    const init = unwrapExpr(member.initializer);
    if (ts.isArrowFunction(init) || ts.isFunctionExpression(init)) {
      return { name: getPropertyNameText(member.name), fn: init };
    }
  }
  return null;
}

function extractClassMembers(cls, clsName, sf, relPath, state) {
  const excludeRanges = [];
  for (const member of cls.members) {
    const resolved = resolveClassMemberFn(member);
    if (!resolved?.name || !resolved.fn) continue;
    excludeRanges.push([member.getFullStart(), member.getEnd()]);
    const decl = makeDecl(state, relPath, 'method', `${clsName}.${resolved.name}`, resolved.name, {
      receiver: clsName, bodyHash: hashRuntime([member], sf), sigHash: hashSig(member, sf),
      targets: collectDirectivePatterns(sf, [member]),
    });
    addDecl(state, decl, [member, member.name, resolved.fn], member);
  }
  return excludeRanges;
}

function extractClassDecl(cls, sf, relPath, state, leadNode = null) {
  const clsName = cls.name?.text || 'default';
  const isAmbient = hasModifier(cls, ts.SyntaxKind.DeclareKeyword);
  const excludeRanges = isAmbient ? [] : extractClassMembers(cls, clsName, sf, relPath, state);
  const decl = makeDecl(state, relPath, 'type', clsName, clsName, {
    bodyHash: isAmbient ? '' : hashClassHeader(cls, sf), sigHash: hashSig(cls, sf),
    targets: collectDirectivePatterns(sf, leadNode ? [leadNode, cls] : [cls], excludeRanges),
  });
  addDecl(state, decl, [cls, cls.name], isAmbient ? null : cls);
  if (!isAmbient && !hasModifier(cls, ts.SyntaxKind.AbstractKeyword)) {
    state.classImplementors.push({ node: cls, file: relPath });
  }
}

function extractFunctionDecl(fn, sf, relPath, state) {
  const isAmbient = hasModifier(fn, ts.SyntaxKind.DeclareKeyword);
  if (!fn.body && !isAmbient) return;
  const name = fn.name?.text || 'default';
  const decl = makeDecl(state, relPath, 'func', name, name, {
    bodyHash: isAmbient ? '' : hashRuntime([fn], sf), sigHash: hashSig(fn, sf),
    targets: collectDirectivePatterns(sf, [fn]),
  });
  addDecl(state, decl, [fn, fn.name], isAmbient ? null : fn);
  if (fn.body) scanReturnedObjLiterals(fn.body, name, sf, relPath, state);
}

function extractVarInitImplementors(init, isFunc, name, sf, relPath, state) {
  if (!init) return;
  if (ts.isObjectLiteralExpression(init)) extractObjLiteralMethods(init, name, sf, relPath, state);
  else if (isFunc && init.body) scanReturnedObjLiterals(init.body, name, sf, relPath, state);
}

function collectBindingElements(nameNode, ancestorExprs, out) {
  if (!ts.isObjectBindingPattern(nameNode) && !ts.isArrayBindingPattern(nameNode)) return;
  for (const el of nameNode.elements) {
    if (ts.isOmittedExpression(el)) continue;
    const nextExprs = [...ancestorExprs, ...bindingElemExprs(el)];
    if (ts.isIdentifier(el.name)) out.push({ be: el, exprs: nextExprs });
    else collectBindingElements(el.name, nextExprs, out);
  }
}

function extractDestructuredVarDecl(vd, leadStmt, isAmbient, sf, relPath, state) {
  const elems = [];
  collectBindingElements(vd.name, [], elems);
  if (elems.length === 0) return;
  const targets = collectDirectivePatterns(sf, leadStmt ? [leadStmt, vd] : [vd]);
  const bodyHash = isAmbient ? '' : hashRuntime([vd], sf);
  const sigHash = hashSig(vd, sf);
  const boundIDs = [];
  for (const { be, exprs } of elems) {
    const name = be.name.text;
    const decl = makeDecl(state, relPath, 'var', name, name, { bodyHash, sigHash, targets });
    addDecl(state, decl, [be, be.name], null);
    if (!isAmbient) {
      for (const expr of exprs) state.declEntries.push({ declID: decl.id, node: expr, file: relPath });
      if (vd.initializer) state.declEntries.push({ declID: decl.id, node: vd.initializer, file: relPath });
    }
    boundIDs.push(decl.id);
  }
  state.varDeclBindings.set(vd, boundIDs);
}

function extractSingleVarDecl(vd, leadStmt, isAmbient, sf, relPath, state) {
  if (!ts.isIdentifier(vd.name)) {
    extractDestructuredVarDecl(vd, leadStmt, isAmbient, sf, relPath, state);
    return;
  }
  const name = vd.name.text;
  const init = vd.initializer ? unwrapExpr(vd.initializer) : null;
  const isFunc = Boolean(init && (ts.isArrowFunction(init) || ts.isFunctionExpression(init)));
  const decl = makeDecl(state, relPath, isFunc ? 'func' : 'var', name, name, {
    bodyHash: isAmbient ? '' : hashRuntime([vd], sf), sigHash: hashSig(vd, sf),
    targets: collectDirectivePatterns(sf, leadStmt ? [leadStmt, vd] : [vd]),
  });
  addDecl(state, decl, [vd, vd.name, isFunc ? init : null], isAmbient ? null : vd);
  state.varDeclBindings.set(vd, [decl.id]);
  if (!isAmbient) extractVarInitImplementors(init, isFunc, name, sf, relPath, state);
}

function extractVariableStmt(stmt, sf, relPath, state) {
  const isAmbient = hasModifier(stmt, ts.SyntaxKind.DeclareKeyword);
  const decls = stmt.declarationList.declarations;
  for (let i = 0; i < decls.length; i++) {
    extractSingleVarDecl(decls[i], i === 0 ? stmt : null, isAmbient, sf, relPath, state);
  }
}

function extractAssetImportBindings(stmt, sf, relPath, state) {
  if (!stmt.importClause || stmt.importClause.isTypeOnly) return;
  const hash = sha256Hex(`asset:${stmt.moduleSpecifier.text}`);
  const bindNodes = [];
  if (stmt.importClause.name) bindNodes.push({ name: stmt.importClause.name.text, nodes: [stmt.importClause, stmt.importClause.name] });
  const nb = stmt.importClause.namedBindings;
  if (nb && ts.isNamespaceImport(nb)) bindNodes.push({ name: nb.name.text, nodes: [nb, nb.name] });
  if (nb && ts.isNamedImports(nb)) {
    for (const el of nb.elements) {
      if (!el.isTypeOnly) bindNodes.push({ name: el.name.text, nodes: [el, el.name] });
    }
  }
  for (const b of bindNodes) {
    const decl = makeDecl(state, relPath, 'var', b.name, b.name, { bodyHash: hash, sigHash: hash });
    addDecl(state, decl, b.nodes, null);
    state.assetImportBindings.set(stmt, [...(state.assetImportBindings.get(stmt) ?? []), decl.id]);
  }
}

function extractTestSuiteStatements(stmts, sf, relPath, runner, suiteStack, state) {
  const localHooks = [];
  const pending = [];
  for (const stmt of stmts) {
    if (!ts.isExpressionStatement(stmt) || !ts.isCallExpression(stmt.expression)) continue;
    const call = stmt.expression;
    const cls = classifyTestCall(call);
    if (!cls) continue;
    if (cls.role === 'hook') {
      const cb = findCallbackArg(call.arguments);
      if (cb) localHooks.push(cb);
    } else pending.push({ stmt, call, cls });
  }
  const activeHooks = [...suiteStack.flatMap(s => s.hooks), ...localHooks];
  for (const { stmt, call, cls } of pending) {
    const seg = parseTitleSegment(call.arguments[0], cls.isEach);
    const cb = findCallbackArg(call.arguments);
    if (cls.role === 'describe') {
      if (cb && ts.isBlock(cb.body)) {
        suiteStack.push({ seg, hooks: localHooks });
        extractTestSuiteStatements(cb.body.statements, sf, relPath, runner, suiteStack, state);
        suiteStack.pop();
      }
      continue;
    }
    const testCase = combineTitleSegments([...suiteStack.map(s => s.seg).filter(Boolean), seg]);
    const decl = makeDecl(state, relPath, 'test', testCase, testCase, {
      bodyHash: hashRuntime([call, ...activeHooks], sf), sigHash: hashSig(call, sf),
      runner, testCase, targets: collectDirectivePatterns(sf, [stmt, call]),
    });
    addDecl(state, decl, [call], null);
    state.testEntries.push({ declID: decl.id, file: relPath, callNode: call, callbackNode: cb, eachNode: cls.eachNode, hooks: activeHooks });
  }
}

function isTestRegistrationStmt(stmt) {
  return ts.isExpressionStatement(stmt) && ts.isCallExpression(stmt.expression)
    && classifyTestCall(stmt.expression) !== null;
}

function extractTypeOrEnumStmt(stmt, sf, relPath, state) {
  if (ts.isInterfaceDeclaration(stmt) || ts.isTypeAliasDeclaration(stmt)) {
    const decl = makeDecl(state, relPath, 'type', stmt.name.text, stmt.name.text, { bodyHash: '', sigHash: hashSig(stmt, sf) });
    addDecl(state, decl, [stmt, stmt.name], null);
    return true;
  }
  if (ts.isEnumDeclaration(stmt)) {
    const isAmbient = hasModifier(stmt, ts.SyntaxKind.DeclareKeyword);
    const decl = makeDecl(state, relPath, 'type', stmt.name.text, stmt.name.text, {
      bodyHash: isAmbient ? '' : hashRuntime([stmt], sf), sigHash: hashSig(stmt, sf),
    });
    addDecl(state, decl, [stmt, stmt.name], isAmbient ? null : stmt);
    return true;
  }
  return false;
}

function extractExportAssignment(stmt, sf, relPath, state) {
  if (ts.isIdentifier(stmt.expression)) return;
  const expr = unwrapExpr(stmt.expression);
  if (ts.isClassExpression(expr)) { extractClassDecl(expr, sf, relPath, state, stmt); return; }
  const kind = (ts.isArrowFunction(expr) || ts.isFunctionExpression(expr)) ? 'func' : 'var';
  const decl = makeDecl(state, relPath, kind, 'default', 'default', {
    bodyHash: hashRuntime([expr], sf), sigHash: hashSig(expr, sf),
    targets: collectDirectivePatterns(sf, [stmt]),
  });
  addDecl(state, decl, [stmt, expr], expr);
  if (ts.isObjectLiteralExpression(expr)) extractObjLiteralMethods(expr, 'default', sf, relPath, state);
}

function extractTopLevelStmt(stmt, sf, relPath, state, sideEffectStmts) {
  if (isTestRegistrationStmt(stmt)) return;
  if (!isPureTopLevelStmt(stmt)) sideEffectStmts.push(stmt);
  if (ts.isImportDeclaration(stmt) && isStringToken(stmt.moduleSpecifier)
    && isAssetSpecifier(stmt.moduleSpecifier.text)) {
    extractAssetImportBindings(stmt, sf, relPath, state);
    return;
  }
  if (ts.isFunctionDeclaration(stmt)) { extractFunctionDecl(stmt, sf, relPath, state); return; }
  if (ts.isClassDeclaration(stmt)) { extractClassDecl(stmt, sf, relPath, state); return; }
  if (ts.isVariableStatement(stmt)) { extractVariableStmt(stmt, sf, relPath, state); return; }
  if (extractTypeOrEnumStmt(stmt, sf, relPath, state)) return;
  if (ts.isExportAssignment(stmt)) extractExportAssignment(stmt, sf, relPath, state);
}

export function createDeclState() {
  return {
    decls: [], declsByID: new Map(), nodeToDeclID: new Map(), varDeclBindings: new Map(),
    declEntries: [], testEntries: [], initStmtsByFile: new Map(),
    classImplementors: [], objectImplementors: [],
    assetImportBindings: new Map(), brokenFiles: new Set(),
  };
}

export function extractFileDecls(program, sf, relPath, rawText, state) {
  if (program.getSyntacticDiagnostics(sf).length > 0) {
    const hash = sha256Hex(rawText);
    const decl = makeDecl(state, relPath, 'init', '<init>', '<init>', { bodyHash: hash, sigHash: hash });
    addDecl(state, decl, [], null);
    state.brokenFiles.add(relPath);
    return;
  }
  const sideEffectStmts = [];
  const runtimeTokens = [];
  let hasRuntimeInit = false;
  for (const stmt of sf.statements) {
    const prevSideCount = sideEffectStmts.length;
    extractTopLevelStmt(stmt, sf, relPath, state, sideEffectStmts);
    if (sideEffectStmts.length > prevSideCount) {
      hasRuntimeInit = true;
      pushRuntimeTokens(stmt, sf, runtimeTokens);
      continue;
    }
    const bindingTokens = extractRuntimeBindingTokens(stmt);
    if (bindingTokens) { hasRuntimeInit = true; runtimeTokens.push(...bindingTokens); continue; }
    const orderToken = extractPureDeclOrderToken(stmt);
    if (orderToken) runtimeTokens.push(orderToken);
  }
  extractTestSuiteStatements(sf.statements, sf, relPath, detectRunner(sf, relPath), [{ seg: null, hooks: [] }], state);
  const initBodyHash = hasRuntimeInit ? sha256Hex(runtimeTokens.join('\0')) : '';
  const initDecl = makeDecl(state, relPath, 'init', '<init>', '<init>', {
    bodyHash: initBodyHash, sigHash: initBodyHash || sha256Hex(`init:${relPath}`),
    targets: collectDirectivePatterns(sf, sideEffectStmts),
  });
  addDecl(state, initDecl, [], null);
  state.initStmtsByFile.set(relPath, sideEffectStmts);
}
