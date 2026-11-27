import { spawn } from 'node:child_process';
import { appendFileSync, existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, isAbsolute, join, relative, resolve } from 'node:path';
import { run } from 'node:test';
import { fileURLToPath } from 'node:url';

const inputPath = process.env.THEORA_TEST_INPUT || '';
const eventsPath = process.env.THEORA_TEST_EVENTS || '';
const unitFile = process.env.THEORA_UNIT_FILE || '';
const groupDoneFile = process.env.THEORA_NODE_GROUP_DONE || '';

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

function escapeRegExp(s) {
  return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

function globSegmentRegex(seg) {
  let out = '^';
  for (let i = 0; i < seg.length; i++) {
    const ch = seg[i];
    if (ch === '*') out += '[^/]*';
    else if (ch === '?') out += '[^/]';
    else out += escapeRegExp(ch);
  }
  return new RegExp(`${out}$`);
}

function matchPathPattern(pattern, file) {
  if (pattern.endsWith('/')) return file.startsWith(pattern);
  const pat = pattern.split('/');
  const segs = file.split('/');
  let dp = new Array(segs.length + 1).fill(false);
  dp[0] = true;
  for (let i = 0; i < pat.length; i++) {
    const p = pat[i];
    const next = new Array(segs.length + 1).fill(false);
    if (p === '**') {
      const requireOne = i > 0 && i === pat.length - 1;
      let seen = false;
      for (let j = 0; j < dp.length; j++) {
        if (!requireOne) {
          seen = seen || dp[j];
          next[j] = seen;
        } else {
          if (j > 0) next[j] = seen;
          seen = seen || dp[j];
        }
      }
    } else {
      const re = globSegmentRegex(p);
      for (let j = 0; j < segs.length; j++) {
        if (dp[j] && re.test(segs[j])) next[j + 1] = true;
      }
    }
    dp = next;
  }
  return dp[segs.length];
}

function matchAny(patterns, file) {
  for (const p of patterns) {
    if (matchPathPattern(p, file)) return true;
  }
  return false;
}

function isDefaultNodeTestFile(rel) {
  const base = rel.split('/').pop() || '';
  if (/\.test\.[cm]?[jt]s$/.test(base)) return true;
  if (/^test\.[cm]?[jt]s$/.test(base)) return true;
  if (/(?:^|\/)test\/.+\.[cm]?[jt]s$/.test(rel)) return true;
  return false;
}

function walkTestFiles(rootDir, include, exclude) {
  const skipDirs = new Set(['.git', '.theora', 'node_modules', '.venv', 'dist']);
  const found = [];
  const visit = curDir => {
    const entries = readdirSync(curDir, { withFileTypes: true });
    for (const entry of entries) {
      if (entry.isDirectory()) {
        if (!skipDirs.has(entry.name)) visit(join(curDir, entry.name));
        continue;
      }
      if (!entry.isFile()) continue;
      const abs = join(curDir, entry.name);
      const rel = toSlash(relative(rootDir, abs));
      if (include.length > 0) {
        if (!matchAny(include, rel)) continue;
      } else if (!isDefaultNodeTestFile(rel)) {
        continue;
      }
      if (exclude.length > 0 && matchAny(exclude, rel)) continue;
      found.push(abs);
    }
  };
  visit(rootDir);
  found.sort();
  return found;
}

function compileCaseMatcher(c) {
  const name = c.name || '';
  if (name === '*') {
    return { ...c, kind: 'wildcard', match: () => true };
  }
  if (name.startsWith('re:')) {
    const re = new RegExp(name.slice(3));
    return { ...c, kind: 'regex', match: title => re.test(title) };
  }
  return { ...c, kind: 'static', match: title => title === name };
}

function leafPatternForNodeTest(name) {
  if (name === '*') return null;
  if (name.startsWith('re:')) {
    let body = name.slice(3);
    if (body.startsWith('^')) body = body.slice(1);
    if (body.endsWith('$')) body = body.slice(0, -1);
    const parts = body.split(' > ');
    return new RegExp(`^${parts[parts.length - 1]}$`);
  }
  const parts = name.split(' > ');
  return new RegExp(`^${escapeRegExp(parts[parts.length - 1])}$`);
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
      if (!Number.isInteger(n) || n < 1) throw new Error(`invalid value for --test-concurrency`);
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

function repoRelFile(rawFile, repoRoot, cwdDir) {
  if (!rawFile) return '';
  const abs = isAbsolute(rawFile) ? rawFile : resolve(cwdDir, rawFile);
  return toSlash(relative(repoRoot, abs));
}

function isFileEntry(data) {
  if (!data || data.nesting !== 0 || !data.file) return false;
  return normKey(data.name) === normKey(data.file);
}

function buildRunGroups(input, cwdDir) {
  if (input.all) {
    const files = walkTestFiles(cwdDir, input.include || [], input.exclude || []);
    return files.length > 0 ? [{ files, patterns: undefined, cases: [] }] : [];
  }
  const byFile = new Map();
  for (const c of input.cases || []) {
    const abs = resolve(input.repo_root, c.file);
    if (!byFile.has(abs)) byFile.set(abs, []);
    byFile.get(abs).push(c);
  }
  const wildcardFiles = [];
  const wildcardCases = [];
  const groups = [];
  for (const [abs, cases] of byFile.entries()) {
    if (cases.some(c => c.name === '*')) {
      wildcardFiles.push(abs);
      wildcardCases.push(...cases);
      continue;
    }
    const patterns = cases.map(c => leafPatternForNodeTest(c.name)).filter(Boolean);
    groups.push({ files: [abs], patterns: patterns.length > 0 ? patterns : undefined, cases });
  }
  if (wildcardFiles.length > 0) {
    groups.unshift({ files: wildcardFiles, patterns: undefined, cases: wildcardCases });
  }
  return groups;
}

function runSubGroup(input, group, index) {
  const selfPath = fileURLToPath(import.meta.url);
  const baseDir = dirname(inputPath);
  const subInput = join(baseDir, `group-input-${index}.json`);
  const doneMarker = join(baseDir, `group-done-${index}.json`);
  writeFileSync(subInput, JSON.stringify({ ...input, cases: group.cases }), 'utf8');
  return new Promise((done, fail) => {
    const child = spawn(process.execPath, [selfPath], {
      cwd: process.cwd(),
      stdio: 'inherit',
      env: { ...process.env, THEORA_TEST_INPUT: subInput, THEORA_NODE_GROUP_DONE: doneMarker },
    });
    child.on('error', fail);
    child.on('close', code => {
      let info = null;
      if (existsSync(doneMarker)) {
        try { info = JSON.parse(readFileSync(doneMarker, 'utf8')); } catch {}
        try { rmSync(doneMarker, { force: true }); } catch {}
      }
      try { rmSync(subInput, { force: true }); } catch {}
      done({ code: code ?? 1, info });
    });
  });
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

  const groups = buildRunGroups(input, cwdDir);
  if (groups.length > 1 && !groupDoneFile) {
    let anyFail = false;
    let sawPre = false;
    let firstCode = 0;
    for (let i = 0; i < groups.length; i++) {
      const sub = await runSubGroup(input, groups[i], i);
      if (sub.code !== 0 && firstCode === 0) firstCode = sub.code;
      if (!sub.info) {
        process.exit(sub.code);
      }
      if (sub.info.sawPreError) { sawPre = true; break; }
      if (sub.info.sawFailure) anyFail = true;
    }
    const exitCode = sawPre || anyFail ? (firstCode || 1) : firstCode;
    emitEvent({ event: 'done', exit_code: exitCode });
    process.exit(exitCode);
  }

  const casesByFile = new Map();
  for (const c of input.cases || []) {
    const k = normKey(c.file);
    if (!casesByFile.has(k)) casesByFile.set(k, []);
    casesByFile.get(k).push(compileCaseMatcher(c));
  }

  const failedIDs = new Set();
  const passedIDs = new Set();
  const matchedCounts = new Map();
  let sawPreError = false;
  let sawFailure = false;
  let missingSummary = false;

  for (const group of groups) {
    const runOpts = { isolation: 'none', files: group.files, ...cliOpts };
    if (group.patterns) runOpts.testNamePatterns = group.patterns;

    const dequeueStacks = new Map();
    const startStacks = new Map();
    const openUnits = new Map();
    const summarizedFiles = new Set();
    const fileStderr = new Map();
    const fileHasError = new Set();

    const stream = run(runOpts);
    const handleEvent = ev => {
      const data = ev.data || {};
      const fKey = normKey(data.file || '');
      const relFile = repoRelFile(data.file || '', repoRoot, cwdDir);

      if (ev.type === 'test:stdout' && data.message) {
        process.stdout.write(data.message);
        return;
      }
      if (ev.type === 'test:stderr' && data.message) {
        process.stderr.write(data.message);
        if (fKey) fileStderr.set(fKey, `${fileStderr.get(fKey) || ''}${data.message}`);
        return;
      }
      if (ev.type === 'test:dequeue') {
        if (isFileEntry(data)) return;
        const st = dequeueStacks.get(fKey) || [];
        st[data.nesting] = data.name;
        st.length = data.nesting + 1;
        dequeueStacks.set(fKey, st);
        const fullTitle = st.join(' > ');
        const unitId = `${relFile} > ${fullTitle}`;
        openUnits.set(`${fKey}\0${data.nesting}\0${data.name}`, unitId);
        appendUnit('START', unitId);
        return;
      }
      if (ev.type === 'test:start') {
        if (isFileEntry(data)) return;
        const st = startStacks.get(fKey) || [];
        st[data.nesting] = data.name;
        st.length = data.nesting + 1;
        startStacks.set(fKey, st);
        emitEvent({ event: 'start', file: relFile, test: st.join(' > ') });
        return;
      }
      if (ev.type === 'test:summary') {
        if (fKey) summarizedFiles.add(fKey);
        return;
      }
      if (ev.type !== 'test:pass' && ev.type !== 'test:fail') return;

      const uKey = `${fKey}\0${data.nesting}\0${data.name}`;
      if (openUnits.has(uKey)) {
        appendUnit('END', openUnits.get(uKey));
        openUnits.delete(uKey);
      }

      if (isFileEntry(data)) {
        if (ev.type === 'test:fail') {
          const ft = data.details?.error?.failureType;
          if (ft !== 'subtestsFailed') {
            sawPreError = true;
            fileHasError.add(fKey);
            const msg = fileStderr.get(fKey) || formatNodeTestError(data.details?.error);
            emitEvent({ event: 'pre_error', message: msg });
          }
        }
        return;
      }

      const st = startStacks.get(fKey) || [];
      st[data.nesting] = data.name;
      st.length = data.nesting + 1;
      const fullTitle = st.join(' > ');
      const isSuite = data.details?.type === 'suite';
      if (isSuite) {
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
      if (matched.length === 0) return;
      for (const m of matched) {
        matchedCounts.set(m.id, (matchedCounts.get(m.id) || 0) + 1);
        if (ev.type === 'test:fail') {
          sawFailure = true;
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

    const requireFileSummary = runOpts.isolation === 'process';
    for (const abs of group.files) {
      const fKey = normKey(abs);
      if (requireFileSummary && !summarizedFiles.has(fKey) && !fileHasError.has(fKey)) {
        missingSummary = true;
      }
      if (!input.all && !fileHasError.has(fKey) && (!requireFileSummary || summarizedFiles.has(fKey))) {
        const relFile = repoRelFile(abs, repoRoot, cwdDir);
        for (const m of casesByFile.get(normKey(relFile)) || []) {
          if (m.kind === 'static') continue;
          if ((matchedCounts.get(m.id) || 0) > 0 && !failedIDs.has(m.id) && !passedIDs.has(m.id)) {
            passedIDs.add(m.id);
            emitEvent({ event: 'pass', id: m.id });
          }
        }
      }
    }
    if (sawPreError) break;
  }

  if (missingSummary) {
    process.exit(0);
  }
  const exitCode = sawPreError || sawFailure ? 1 : 0;
  if (groupDoneFile) {
    writeFileSync(groupDoneFile, JSON.stringify({ sawPreError, sawFailure }), 'utf8');
    process.exit(exitCode);
  }
  emitEvent({ event: 'done', exit_code: exitCode });
  process.exit(exitCode);
}

main().catch(err => {
  const msg = err?.stack || err?.message || String(err);
  emitEvent({ event: 'pre_error', message: msg });
  process.stderr.write(`${msg}\n`);
  process.exit(1);
});
