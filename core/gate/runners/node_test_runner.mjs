import { appendFileSync, mkdirSync, readdirSync, readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';
import { dirname, isAbsolute, join, relative, resolve } from 'node:path';
import { run } from 'node:test';
import { fileURLToPath } from 'node:url';

const inputPath = process.env.THEORA_TEST_INPUT || '';
const eventsPath = process.env.THEORA_TEST_EVENTS || '';
const unitFile = process.env.THEORA_UNIT_FILE || '';
const selfURL = import.meta.url;
const proxyPrefix = 'theora:node-test-proxy?';

function toSlash(p) {
  return String(p || '').replace(/\\/g, '/');
}

function normKey(p) {
  const s = toSlash(p).replace(/^\.\//, '');
  return process.platform === 'win32' ? s.toLowerCase() : s;
}

function emitEvent(obj) {
  if (!eventsPath) return;
  mkdirSync(dirname(eventsPath), { recursive: true });
  appendFileSync(eventsPath, `${JSON.stringify(obj)}\n`, 'utf8');
}

function appendUnit(op, id) {
  if (!unitFile || !id) return;
  const clean = String(id).replace(/[\r\n]+/g, ' ').trim();
  if (!clean) return;
  mkdirSync(dirname(unitFile), { recursive: true });
  appendFileSync(unitFile, `${op} ${clean}\n`, 'utf8');
}

function repoRelFile(rawFile, repoRoot, cwdDir) {
  if (!rawFile) return '';
  if (rawFile.startsWith(proxyPrefix)) {
    return decodeURIComponent(rawFile.slice(proxyPrefix.length));
  }
  const abs = isAbsolute(rawFile) ? rawFile : resolve(cwdDir, rawFile);
  return toSlash(relative(repoRoot, abs));
}

function compileCaseMatcher(c) {
  const name = c.name || '';
  if (name === '*') {
    return { ...c, kind: 'wildcard', raw: name, match: () => true };
  }
  if (name.startsWith('re:')) {
    const raw = name.slice(3);
    const re = new RegExp(raw);
    return { ...c, kind: 'regex', raw, match: title => re.test(title) };
  }
  return { ...c, kind: 'static', raw: name, match: title => title === name };
}

function buildCasesByFile(input) {
  const map = new Map();
  for (const c of input.cases || []) {
    const k = normKey(c.file);
    if (!map.has(k)) map.set(k, []);
    map.get(k).push(compileCaseMatcher(c));
  }
  return map;
}

function splitTopLevelAlternatives(body) {
  const branches = [];
  let start = 0;
  let depth = 0;
  let inClass = false;
  for (let i = 0; i < body.length; i++) {
    const ch = body[i];
    if (ch === '\\') { i++; continue; }
    if (inClass) { if (ch === ']') inClass = false; continue; }
    if (ch === '[') { inClass = true; continue; }
    if (ch === '(') { depth++; continue; }
    if (ch === ')' && depth > 0) { depth--; continue; }
    if (ch === '|' && depth === 0) {
      branches.push(body.slice(start, i));
      start = i + 1;
    }
  }
  branches.push(body.slice(start));
  return branches;
}

function regexLiteralPrefix(branch) {
  let out = '';
  for (let i = 0; i < branch.length; i++) {
    const ch = branch[i];
    if (ch === '\\') {
      if (i + 1 >= branch.length) break;
      const next = branch[i + 1];
      if ('dDsSwWbB0123456789pPuUxXk'.includes(next)) break;
      out += next;
      i++;
      continue;
    }
    if ('^$.*+?()[]{}|'.includes(ch)) break;
    out += ch;
  }
  return out;
}

function countTitleSeps(s) {
  let count = 0;
  for (let idx = s.indexOf(' > '); idx >= 0; idx = s.indexOf(' > ', idx + 3)) {
    count++;
  }
  return count;
}

function findTopLevelSep(body, nth) {
  let seen = 0;
  let depth = 0;
  let inClass = false;
  for (let i = 0; i < body.length; i++) {
    const ch = body[i];
    if (ch === '\\') { i++; continue; }
    if (inClass) { if (ch === ']') inClass = false; continue; }
    if (ch === '[') { inClass = true; continue; }
    if (ch === '(') { depth++; continue; }
    if (ch === ')' && depth > 0) { depth--; continue; }
    if (depth === 0 && body.startsWith(' > ', i)) {
      seen++;
      if (seen === nth) return i;
      i += 2;
    }
  }
  return -1;
}

function regexCouldMatchDescendant(raw, title) {
  const prefix = `${title} > `;
  const titleSeps = countTitleSeps(title);
  for (const branch of splitTopLevelAlternatives(raw)) {
    if (!branch.startsWith('^')) return true;
    const body = branch.slice(1);
    const lit = regexLiteralPrefix(body);
    if (!lit.startsWith(prefix) && !prefix.startsWith(lit)) continue;
    if (countTitleSeps(body) <= titleSeps) continue;
    const sepIdx = findTopLevelSep(body, titleSeps + 1);
    if (sepIdx >= 0) {
      try {
        if (!new RegExp(`^${body.slice(0, sepIdx)}$`).test(title)) continue;
      } catch {
        // Conservatively enter if the prefix slice is not an independent regex.
      }
    }
    return true;
  }
  return false;
}

function shouldEnterScope(matchers, title) {
  const prefix = `${title} > `;
  for (const m of matchers) {
    if (m.kind === 'wildcard') return true;
    if (m.kind === 'static') {
      if (m.name.startsWith(prefix)) return true;
    } else if (m.kind === 'regex') {
      if (regexCouldMatchDescendant(m.raw, title) || m.match(prefix)) return true;
    }
  }
  return false;
}

function matchesDirectly(matchers, title) {
  for (const m of matchers) {
    if (m.match(title)) return true;
  }
  return false;
}

function hasSelectedDescendant(matchers, title) {
  const prefix = `${title} > `;
  for (const m of matchers) {
    if (m.kind === 'static' && m.name.startsWith(prefix)) return true;
    if (m.kind === 'regex' && regexCouldMatchDescendant(m.raw, title)) return true;
  }
  return false;
}

function matchAncestorMatchers(matchers, fullTitle) {
  const found = [];
  const seen = new Set();
  for (let idx = fullTitle.lastIndexOf(' > '); idx > 0; idx = fullTitle.lastIndexOf(' > ', idx - 1)) {
    const ancestor = fullTitle.slice(0, idx);
    for (const m of matchers) {
      if (!seen.has(m.id) && m.match(ancestor)) {
        seen.add(m.id);
        found.push(m);
      }
    }
  }
  return found;
}

const registrationModifiers = ['only', 'skip', 'todo', 'expectFailure'];

function createNodeTestProxy(matchers, ns, invoke, respectOnly) {
  const stack = [];
  const fullTitle = name => (stack.length > 0 ? `${stack.join(' > ')} > ${name}` : name);

  function wrapCtx(t, baseTitle) {
    if (!t || typeof t.test !== 'function') return t;
    const orig = t.test.bind(t);
    t.test = (name, ...rest) => {
      if (typeof name !== 'string') return invoke(orig, [name, ...rest]);
      const title = `${baseTitle} > ${name}`;
      if (matchesDirectly(matchers, title)) {
        return invoke(orig, [name, ...rest]);
      }
      const cbIdx = typeof rest[0] === 'function' ? 0 : (typeof rest[1] === 'function' ? 1 : -1);
      const canHaveSubtests = cbIdx >= 0 && rest[cbIdx].length > 0;
      if (!canHaveSubtests || !hasSelectedDescendant(matchers, title)) return Promise.resolve();
      const cb = rest[cbIdx];
      rest[cbIdx] = (subT, ...a) => cb(wrapCtx(subT, title), ...a);
      return invoke(orig, [name, ...rest]);
    };
    return t;
  }

  function wrapSuite(orig, withModifiers = true) {
    const fn = (name, ...rest) => {
      if (typeof name !== 'string') return invoke(orig, [name, ...rest]);
      const title = fullTitle(name);
      if (!shouldEnterScope(matchers, title)) return;
      const cbIdx = typeof rest[0] === 'function' ? 0 : (typeof rest[1] === 'function' ? 1 : -1);
      if (cbIdx >= 0) {
        const cb = rest[cbIdx];
        rest[cbIdx] = (...a) => {
          stack.push(name);
          let res;
          try {
            res = cb(...a);
          } catch (err) {
            stack.pop();
            throw err;
          }
          if (res && typeof res.then === 'function') {
            return res.finally(() => { stack.pop(); });
          }
          stack.pop();
          return res;
        };
      }
      return invoke(orig, [name, ...rest]);
    };
    Object.assign(fn, orig);
    if (withModifiers) {
      for (const mod of registrationModifiers) {
        if (typeof orig[mod] === 'function') {
          const target = mod === 'only' && !respectOnly ? orig : orig[mod];
          fn[mod] = wrapSuite(target, false);
        }
      }
    }
    return fn;
  }

  function wrapCase(orig, withModifiers = true) {
    const fn = (name, ...rest) => {
      if (typeof name !== 'string') return invoke(orig, [name, ...rest]);
      const title = fullTitle(name);
      if (matchesDirectly(matchers, title)) {
        return invoke(orig, [name, ...rest]);
      }
      const cbIdx = typeof rest[0] === 'function' ? 0 : (typeof rest[1] === 'function' ? 1 : -1);
      const canHaveSubtests = cbIdx >= 0 && rest[cbIdx].length > 0;
      if (!canHaveSubtests || !hasSelectedDescendant(matchers, title)) return;
      const cb = rest[cbIdx];
      rest[cbIdx] = (t, ...a) => cb(wrapCtx(t, title), ...a);
      return invoke(orig, [name, ...rest]);
    };
    Object.assign(fn, orig);
    if (withModifiers) {
      for (const mod of registrationModifiers) {
        if (typeof orig[mod] === 'function') {
          const target = mod === 'only' && !respectOnly ? orig : orig[mod];
          fn[mod] = wrapCase(target, false);
        }
      }
    }
    return fn;
  }

  const describeFn = wrapSuite(ns.describe);
  const suiteFn = wrapSuite(ns.suite);
  const itFn = wrapCase(ns.it);
  const testFn = wrapCase(ns.test);
  for (const target of [itFn, testFn]) {
    target.describe = describeFn;
    target.suite = suiteFn;
    target.it = itFn;
    target.test = testFn;
  }
  const onlyBase = respectOnly ? ns.only : ns.test;
  return {
    describe: describeFn,
    suite: suiteFn,
    it: itFn,
    test: testFn,
    only: typeof onlyBase === 'function' ? wrapCase(onlyBase, false) : ns.only,
    skip: typeof ns.skip === 'function' ? wrapCase(ns.skip, false) : ns.skip,
    todo: typeof ns.todo === 'function' ? wrapCase(ns.todo, false) : ns.todo,
    expectFailure: typeof ns.expectFailure === 'function' ? wrapCase(ns.expectFailure, false) : ns.expectFailure,
  };
}

function buildProxySource(relFile) {
  return [
    "import * as ns from 'node:test';",
    'const invoke = (fn, args) => fn(...args);',
    `const p = globalThis.__theoraNodeTestProxy(${JSON.stringify(normKey(relFile))}, ns, invoke);`,
    'export const describe = p.describe;',
    'export const suite = p.suite;',
    'export const it = p.it;',
    'export const test = p.test;',
    'export const only = p.only;',
    'export const skip = p.skip;',
    'export const todo = p.todo;',
    'export const expectFailure = p.expectFailure;',
    'export const { before, after, beforeEach, afterEach, mock, snapshot, assert, run } = ns;',
    'export default p.test;',
  ].join('\n');
}

function installSelectionHooks(input, casesByFile, repoRoot, cwdDir, respectOnly = false) {
  if (input.all) return;
  globalThis.__theoraNodeTestProxy = (fileKey, ns, invoke) => createNodeTestProxy(casesByFile.get(fileKey) || [], ns, invoke, respectOnly);
  registerHooks({
    resolve(specifier, context, nextResolve) {
      if (
        specifier === 'node:test' &&
        context.parentURL &&
        context.parentURL.startsWith('file:') &&
        context.parentURL !== selfURL
      ) {
        const relFile = repoRelFile(fileURLToPath(context.parentURL), repoRoot, cwdDir);
        const matchers = casesByFile.get(normKey(relFile));
        if (matchers && !matchers.some(m => m.kind === 'wildcard')) {
          return { url: `${proxyPrefix}${encodeURIComponent(relFile)}`, shortCircuit: true };
        }
      }
      return nextResolve(specifier, context);
    },
    load(url, context, nextLoad) {
      if (url.startsWith(proxyPrefix)) {
        const relFile = decodeURIComponent(url.slice(proxyPrefix.length));
        return { format: 'module', shortCircuit: true, source: buildProxySource(relFile) };
      }
      return nextLoad(url, context);
    },
  });
}

function parseNodeTestArgs(args) {
  const list = Array.isArray(args) ? args : [];
  const opts = {};
  const execArgv = [];
  for (let i = 0; i < list.length; i++) {
    const arg = list[i];
    if (arg === '--test-only') { opts.only = true; continue; }
    if (arg === '--experimental-strip-types') { execArgv.push(arg); continue; }
    if (arg.startsWith('--test-concurrency=')) {
      const n = Number(arg.slice('--test-concurrency='.length));
      if (!Number.isInteger(n) || n < 1) throw new Error(`invalid flag: ${arg}`);
      opts.concurrency = n;
      continue;
    }
    if (arg === '--test-concurrency') {
      const n = Number(list[++i]);
      if (!Number.isInteger(n) || n < 1) throw new Error('invalid value for --test-concurrency');
      opts.concurrency = n;
      continue;
    }
    if (arg.startsWith('--test-isolation=')) {
      const v = arg.slice('--test-isolation='.length);
      if (v !== 'process' && v !== 'none') throw new Error(`invalid isolation: ${v}`);
      opts.isolation = v;
      continue;
    }
    if (arg === '--test-isolation') {
      const v = list[++i];
      if (v !== 'process' && v !== 'none') throw new Error(`invalid isolation: ${v}`);
      opts.isolation = v;
      continue;
    }
    if (arg.startsWith('--test-timeout=')) {
      const n = Number(arg.slice('--test-timeout='.length));
      if (!Number.isFinite(n) || n < 0) throw new Error(`invalid timeout: ${arg}`);
      opts.timeout = n;
      continue;
    }
    throw new Error(`unknown node-test argument: ${arg}`);
  }
  if (execArgv.length > 0) opts.execArgv = execArgv;
  return opts;
}

function formatNodeTestError(err) {
  if (!err) return 'test failed';
  const cause = err.cause || err;
  return cause.stack || cause.message || err.stack || err.message || String(err);
}

function isFileEntry(data, cwdDir) {
  if (!data || data.nesting !== 0 || !data.file || !data.name) return false;
  const fNorm = normKey(data.file);
  if (normKey(data.name) === fNorm) return true;
  return Boolean(cwdDir) && normKey(resolve(cwdDir, data.name)) === fNorm;
}

const nodeTestExts = ['.js', '.mjs', '.cjs', '.ts', '.mts', '.cts'];

function isDefaultNodeTestFile(rel) {
  const slash = toSlash(rel);
  const idx = slash.lastIndexOf('/');
  const base = idx >= 0 ? slash.slice(idx + 1) : slash;
  const inTestDir = slash.startsWith('test/') || slash.includes('/test/');
  for (const ext of nodeTestExts) {
    if (!base.endsWith(ext)) continue;
    const stem = base.slice(0, -ext.length);
    if (
      inTestDir ||
      stem === 'test' ||
      stem.startsWith('test-') ||
      stem.endsWith('.test') ||
      stem.endsWith('-test') ||
      stem.endsWith('_test')
    ) {
      return true;
    }
  }
  return false;
}

function discoverFilteredNodeFiles(cwdDir, includeRegexes, excludeRegexes) {
  const incRes = (includeRegexes || []).map(p => new RegExp(p));
  const excRes = (excludeRegexes || []).map(p => new RegExp(p));
  const found = [];
  const walk = dir => {
    for (const ent of readdirSync(dir, { withFileTypes: true })) {
      const full = join(dir, ent.name);
      if (ent.isDirectory()) {
        if (ent.name === 'node_modules' || ent.name.startsWith('.')) continue;
        walk(full);
        continue;
      }
      if (!ent.isFile()) continue;
      const rel = toSlash(relative(cwdDir, full)).replace(/^\.\//, '');
      if (!isDefaultNodeTestFile(rel)) continue;
      if (incRes.length > 0 && !incRes.some(r => r.test(rel))) continue;
      if (excRes.some(r => r.test(rel))) continue;
      found.push(full);
    }
  };
  walk(cwdDir);
  return found.sort();
}

function targetFiles(input, cwdDir) {
  if (input.all) {
    if (!input.filter_files) return null;
    return discoverFilteredNodeFiles(cwdDir, input.include_regexes, input.exclude_regexes);
  }
  const seen = new Set();
  for (const c of input.cases || []) {
    seen.add(resolve(input.repo_root, c.file));
  }
  return [...seen].sort();
}

async function main() {
  if (!inputPath) throw new Error('THEORA_TEST_INPUT is required');
  const input = JSON.parse(readFileSync(inputPath, 'utf8'));
  const cwdDir = process.cwd();
  const repoRoot = input.repo_root || cwdDir;

  let cliOpts;
  try {
    cliOpts = parseNodeTestArgs(input.args);
  } catch (err) {
    const msg = err?.message || String(err);
    emitEvent({ event: 'pre_error', message: msg });
    process.stderr.write(`${msg}\n`);
    process.exit(1);
  }

  const casesByFile = buildCasesByFile(input);
  const files = targetFiles(input, cwdDir);
  if (files !== null && files.length === 0) {
    emitEvent({ event: 'done', exit_code: 0 });
    process.exit(0);
  }

  const runOpts = { isolation: 'none', ...cliOpts };
  if (files !== null) runOpts.files = files;
  if (!input.all) {
    if (runOpts.isolation === 'process') {
      process.env.THEORA_NODE_PRELOAD = '1';
      runOpts.execArgv = [...(runOpts.execArgv || []), '--import', selfURL];
    } else {
      installSelectionHooks(input, casesByFile, repoRoot, cwdDir, Boolean(cliOpts.only));
    }
  }

  const failedIDs = new Set();
  const passedIDs = new Set();
  const matchedCounts = new Map();
  const dequeueStacks = new Map();
  const startStacks = new Map();
  const openUnits = new Map();
  const seenFiles = new Set();
  const summarizedFiles = new Set();
  const fileStderr = new Map();
  const fileHasError = new Set();
  let sawPreError = false;
  let sawFailure = false;
  let sawIncomplete = false;

  const stream = run(runOpts);
  const handleEvent = ev => {
    const data = ev.data || {};
    const relFile = repoRelFile(data.file || '', repoRoot, cwdDir);
    const fKey = normKey(relFile);

    if (ev.type === 'test:stdout' && data.message) {
      process.stdout.write(data.message);
      return;
    }
    if (ev.type === 'test:stderr' && data.message) {
      process.stderr.write(data.message);
      if (fKey) fileStderr.set(fKey, `${fileStderr.get(fKey) || ''}${data.message}`);
      return;
    }
    if (fKey) seenFiles.add(fKey);
    if (ev.type === 'test:dequeue') {
      if (isFileEntry(data, cwdDir)) return;
      const st = dequeueStacks.get(fKey) || [];
      st[data.nesting] = data.name;
      st.length = data.nesting + 1;
      dequeueStacks.set(fKey, st);
      const unitId = `${relFile} > ${st.join(' > ')}`;
      openUnits.set(`${fKey}\0${data.nesting}\0${data.name}`, unitId);
      appendUnit('START', unitId);
      return;
    }
    if (ev.type === 'test:start') {
      if (isFileEntry(data, cwdDir)) return;
      const st = startStacks.get(fKey) || [];
      st[data.nesting] = data.name;
      st.length = data.nesting + 1;
      startStacks.set(fKey, st);
      emitEvent({ event: 'start', file: relFile, test: st.join(' > ') });
      return;
    }
    if (ev.type === 'test:summary') {
      if (fKey) summarizedFiles.add(fKey);
      if ((data.counts?.cancelled || 0) > 0) sawIncomplete = true;
      return;
    }
    if (ev.type !== 'test:pass' && ev.type !== 'test:fail') return;

    const uKey = `${fKey}\0${data.nesting}\0${data.name}`;
    if (openUnits.has(uKey)) {
      appendUnit('END', openUnits.get(uKey));
      openUnits.delete(uKey);
    }

    if (isFileEntry(data, cwdDir)) {
      if (ev.type === 'test:fail' && data.details?.error?.failureType !== 'subtestsFailed') {
        sawPreError = true;
        fileHasError.add(fKey);
        const msg = fileStderr.get(fKey) || formatNodeTestError(data.details?.error);
        emitEvent({ event: 'pre_error', message: msg });
      }
      return;
    }

    const st = startStacks.get(fKey) || [];
    st[data.nesting] = data.name;
    st.length = data.nesting + 1;
    const fullTitle = st.join(' > ');
    if (data.details?.type === 'suite') {
      if (ev.type === 'test:fail' && data.details?.error?.failureType !== 'subtestsFailed') {
        sawPreError = true;
        fileHasError.add(fKey);
        emitEvent({ event: 'pre_error', message: formatNodeTestError(data.details?.error) });
      }
      return;
    }

    if (input.all) {
      const id = `${relFile}::${fullTitle}`;
      if (ev.type === 'test:fail') {
        sawFailure = true;
        failedIDs.add(id);
        const excerpt = formatNodeTestError(data.details?.error);
        process.stderr.write(`FAIL ${id}: ${excerpt}\n`);
        emitEvent({ event: 'fail', id, file: relFile, test: fullTitle, excerpt });
      } else if (!passedIDs.has(id) && !failedIDs.has(id)) {
        passedIDs.add(id);
        emitEvent({ event: 'pass', id });
      }
      return;
    }

    const matchers = casesByFile.get(normKey(relFile)) || [];
    const matched = matchers.filter(m => m.match(fullTitle));
    const isSubtestsFailed = data.details?.error?.failureType === 'subtestsFailed';
    if (matched.length === 0) {
      if (ev.type === 'test:fail') {
        const ancestors = matchAncestorMatchers(matchers, fullTitle);
        if (ancestors.length > 0) {
          if (!isSubtestsFailed) {
            const excerpt = formatNodeTestError(data.details?.error);
            for (const m of ancestors) {
              sawFailure = true;
              failedIDs.add(m.id);
              process.stderr.write(`FAIL ${m.id}: ${excerpt}\n`);
              emitEvent({ event: 'fail', id: m.id, file: m.file, test: fullTitle, excerpt });
            }
          }
        } else if (!isSubtestsFailed) {
          sawPreError = true;
          fileHasError.add(fKey);
          emitEvent({ event: 'pre_error', message: formatNodeTestError(data.details?.error) });
        }
      }
      return;
    }
    for (const m of matched) {
      matchedCounts.set(m.id, (matchedCounts.get(m.id) || 0) + 1);
      if (ev.type === 'test:fail') {
        sawFailure = true;
        if (isSubtestsFailed && failedIDs.has(m.id)) continue;
        failedIDs.add(m.id);
        const excerpt = formatNodeTestError(data.details?.error);
        process.stderr.write(`FAIL ${m.id}: ${excerpt}\n`);
        emitEvent({ event: 'fail', id: m.id, file: m.file, test: fullTitle, excerpt });
      } else if (m.kind === 'static' && !passedIDs.has(m.id) && !failedIDs.has(m.id)) {
        passedIDs.add(m.id);
        emitEvent({ event: 'pass', id: m.id });
      }
    }
  };

  await new Promise((done, fail) => {
    for (const type of ['test:stdout', 'test:stderr', 'test:dequeue', 'test:start', 'test:pass', 'test:fail', 'test:summary']) {
      stream.on(type, data => handleEvent({ type, data }));
    }
    stream.on('end', done);
    stream.on('error', fail);
    stream.resume();
  });

  let missingSummary = false;
  const requireFileSummary = runOpts.isolation === 'process';
  const trackedFiles = new Set(seenFiles);
  for (const abs of files || []) {
    trackedFiles.add(normKey(repoRelFile(abs, repoRoot, cwdDir)));
  }
  for (const fKey of trackedFiles) {
    if (requireFileSummary && !summarizedFiles.has(fKey) && !fileHasError.has(fKey)) {
      missingSummary = true;
    }
    if (!input.all && !fileHasError.has(fKey) && (!requireFileSummary || summarizedFiles.has(fKey))) {
      for (const m of casesByFile.get(fKey) || []) {
        if (m.kind === 'static') continue;
        if ((matchedCounts.get(m.id) || 0) > 0 && !failedIDs.has(m.id) && !passedIDs.has(m.id)) {
          passedIDs.add(m.id);
          emitEvent({ event: 'pass', id: m.id });
        }
      }
    }
  }

  const currentExit = Number(process.exitCode) || 0;
  if (missingSummary) {
    process.exit(currentExit);
  }
  if (openUnits.size > 0) {
    sawIncomplete = true;
  }
  const exitCode = sawPreError || sawFailure ? (currentExit || 1) : currentExit;
  emitEvent({ event: 'done', exit_code: exitCode, incomplete: sawIncomplete });
  process.exit(exitCode);
}

if (process.env.THEORA_NODE_PRELOAD === '1') {
  if (inputPath) {
    const input = JSON.parse(readFileSync(inputPath, 'utf8'));
    const cwdDir = process.cwd();
    const repoRoot = input.repo_root || cwdDir;
    let respectOnly = false;
    try { respectOnly = Boolean(parseNodeTestArgs(input.args).only); } catch {}
    installSelectionHooks(input, buildCasesByFile(input), repoRoot, cwdDir, respectOnly);
  }
} else {
  main().catch(err => {
    const msg = err?.stack || err?.message || String(err);
    emitEvent({ event: 'pre_error', message: msg });
    process.stderr.write(`${msg}\n`);
    process.exit(1);
  });
}
