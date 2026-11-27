import { appendFileSync, mkdirSync, readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, isAbsolute, join, relative, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const inputPath = process.env.THEORA_TEST_INPUT || '';
const eventsPath = process.env.THEORA_TEST_EVENTS || '';
const unitFile = process.env.THEORA_UNIT_FILE || '';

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

function toVitestPattern(name) {
  if (name === '*') return null;
  if (name.startsWith('re:')) {
    let body = name.slice(3);
    if (body.startsWith('^')) body = body.slice(1);
    if (body.endsWith('$')) body = body.slice(0, -1);
    body = body.replaceAll(' > ', '(?: > |\\s+)');
    return `^\\s*${body}$`;
  }
  const parts = name.split(' > ').map(escapeRegExp);
  return `^\\s*${parts.join('(?: > |\\s+)')}$`;
}

function canonicalTitle(tc) {
  if (Array.isArray(tc?.titlePath) && tc.titlePath.length > 0) {
    return tc.titlePath.filter(Boolean).join(' > ');
  }
  const parts = [];
  let cur = tc;
  while (cur && cur.type !== 'module') {
    if (cur.name) parts.unshift(cur.name);
    cur = cur.parent;
  }
  if (parts.length > 0) return parts.join(' > ');
  return tc?.fullName || tc?.name || 'unknown';
}

function repoRelFile(rawFile, repoRoot, cwdDir) {
  if (!rawFile) return '';
  const abs = isAbsolute(rawFile) ? rawFile : resolve(cwdDir, rawFile);
  return toSlash(relative(repoRoot, abs));
}

function formatErrors(errors) {
  if (!Array.isArray(errors) || errors.length === 0) return '';
  return errors
    .map(err => {
      if (!err) return '';
      if (typeof err === 'string') return err;
      return err.stack || err.message || String(err);
    })
    .filter(Boolean)
    .join('\n');
}

function parseCliArgs(args, vitestNode) {
  const list = Array.isArray(args) ? args : [];
  if (typeof vitestNode.parseCLI === 'function') {
    const parsed = vitestNode.parseCLI(['vitest', 'run', ...list], { allowUnknownOptions: false });
    const opts = { ...(parsed.options || {}) };
    const viteOverrides = {};
    if (opts.configLoader) {
      viteOverrides.configLoader = opts.configLoader;
      delete opts.configLoader;
    }
    return { testOpts: opts, viteOverrides };
  }
  const testOpts = {};
  const viteOverrides = {};
  const valueFlags = new Set([
    '--config', '-c', '--configLoader', '--environment', '--project',
    '--maxWorkers', '--minWorkers', '--bail', '--root', '--pool',
    '--testTimeout', '--hookTimeout', '--sequence',
  ]);
  const boolFlags = new Set([
    '--silent', '--no-file-parallelism', '--fileParallelism', '--globals',
    '--isolate', '--no-isolate', '--passWithNoTests', '--run',
  ]);
  for (let i = 0; i < list.length; i++) {
    const arg = list[i];
    if (arg === '--') break;
    const eq = arg.indexOf('=');
    const key = eq >= 0 ? arg.slice(0, eq) : arg;
    const val = eq >= 0 ? arg.slice(eq + 1) : undefined;
    if (valueFlags.has(key)) {
      const next = val !== undefined ? val : list[++i];
      if (next === undefined) throw new Error(`missing value for flag ${key}`);
      if (key === '--configLoader') viteOverrides.configLoader = next;
      else if (key === '--config' || key === '-c') testOpts.config = next;
      else testOpts[key.replace(/^-+/, '')] = next;
      continue;
    }
    if (boolFlags.has(key)) {
      const prop = key.replace(/^--(?:no-)?/, '');
      testOpts[prop] = !key.startsWith('--no-');
      continue;
    }
    throw new Error(`unknown vitest argument: ${arg}`);
  }
  return { testOpts, viteOverrides };
}

function resolveVitestNode(cwdDir) {
  const req = createRequire(join(cwdDir, 'package.json'));
  const resolved = req.resolve('vitest/node');
  return pathToFileURL(resolved).href;
}

function buildRunGroups(input, cwdDir) {
  if (input.all) {
    return [{ filters: [], pattern: undefined }];
  }
  const byFile = new Map();
  for (const c of input.cases || []) {
    const abs = resolve(input.repo_root, c.file);
    const rel = toSlash(relative(cwdDir, abs));
    if (!byFile.has(rel)) byFile.set(rel, []);
    byFile.get(rel).push(c);
  }
  const wildcardFiles = [];
  const patternedFiles = [];
  const patterns = [];
  for (const [rel, cases] of byFile.entries()) {
    const hasWild = cases.some(c => c.name === '*');
    if (hasWild) {
      wildcardFiles.push(rel);
      continue;
    }
    patternedFiles.push(rel);
    for (const c of cases) {
      const pat = toVitestPattern(c.name);
      if (pat) patterns.push(pat);
    }
  }
  const groups = [];
  if (wildcardFiles.length > 0) {
    groups.push({ filters: wildcardFiles, pattern: undefined });
  }
  if (patternedFiles.length > 0) {
    const pattern = patterns.length > 0 ? new RegExp(patterns.join('|')) : undefined;
    groups.push({ filters: patternedFiles, pattern });
  }
  return groups;
}

async function main() {
  if (!inputPath) throw new Error('THEORA_TEST_INPUT is required');
  const input = JSON.parse(readFileSync(inputPath, 'utf8'));
  const cwdDir = process.cwd();
  const repoRoot = input.repo_root || cwdDir;

  let vitestNode;
  try {
    vitestNode = await import(resolveVitestNode(cwdDir));
  } catch (err) {
    const msg = `load vitest/node: ${err?.message || err}`;
    emitEvent({ event: 'pre_error', message: msg });
    process.stderr.write(`${msg}\n`);
    process.exit(1);
  }

  let parsedArgs;
  try {
    parsedArgs = parseCliArgs(input.args, vitestNode);
  } catch (err) {
    const msg = err?.message || String(err);
    emitEvent({ event: 'pre_error', message: msg });
    process.stderr.write(`${msg}\n`);
    process.exit(1);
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

  const createReporter = () => ({
    onTestCaseReady(tc) {
      const rawFile = tc?.module?.moduleId || tc?.module?.relativeModuleId || '';
      const file = repoRelFile(rawFile, repoRoot, cwdDir);
      const title = canonicalTitle(tc);
      appendUnit('START', `${file} > ${title}`);
      emitEvent({ event: 'start', file, test: title });
    },
    onTestCaseResult(tc) {
      const rawFile = tc?.module?.moduleId || tc?.module?.relativeModuleId || '';
      const file = repoRelFile(rawFile, repoRoot, cwdDir);
      const title = canonicalTitle(tc);
      appendUnit('END', `${file} > ${title}`);
      const res = typeof tc?.result === 'function' ? tc.result() : tc?.result;
      const state = res?.state || 'pending';
      if (state === 'pending') return;

      if (input.all) {
        const id = `${file}::${title}`;
        if (state === 'failed') {
          sawFailure = true;
          failedIDs.add(id);
          emitEvent({ event: 'fail', id, file, test: title, excerpt: formatErrors(res?.errors) });
        } else if (state === 'passed' || state === 'skipped') {
          if (!passedIDs.has(id) && !failedIDs.has(id)) {
            passedIDs.add(id);
            emitEvent({ event: 'pass', id });
          }
        }
        return;
      }

      const matchers = casesByFile.get(normKey(file)) || [];
      const matched = matchers.filter(m => m.match(title));
      if (matched.length === 0) return;
      for (const m of matched) {
        matchedCounts.set(m.id, (matchedCounts.get(m.id) || 0) + 1);
        if (state === 'failed') {
          sawFailure = true;
          failedIDs.add(m.id);
          emitEvent({ event: 'fail', id: m.id, file: m.file, test: title, excerpt: formatErrors(res?.errors) });
        } else if ((state === 'passed' || state === 'skipped') && m.kind === 'static') {
          if (!passedIDs.has(m.id) && !failedIDs.has(m.id)) {
            passedIDs.add(m.id);
            emitEvent({ event: 'pass', id: m.id });
          }
        }
      }
    },
    onTestModuleEnd(mod) {
      const rawFile = mod?.moduleId || mod?.relativeModuleId || '';
      const file = repoRelFile(rawFile, repoRoot, cwdDir);
      const modErrors = typeof mod?.errors === 'function' ? mod.errors() : (mod?.errors || []);
      if (modErrors.length > 0) {
        sawPreError = true;
        emitEvent({ event: 'pre_error', message: formatErrors(modErrors) });
        return;
      }
      if (input.all) return;
      const matchers = casesByFile.get(normKey(file)) || [];
      for (const m of matchers) {
        if (m.kind === 'static') continue;
        if ((matchedCounts.get(m.id) || 0) > 0 && !failedIDs.has(m.id) && !passedIDs.has(m.id)) {
          passedIDs.add(m.id);
          emitEvent({ event: 'pass', id: m.id });
        }
      }
    },
    onTestRunEnd(_modules, unhandledErrors) {
      if (Array.isArray(unhandledErrors) && unhandledErrors.length > 0) {
        sawPreError = true;
        emitEvent({ event: 'pre_error', message: formatErrors(unhandledErrors) });
      }
    },
  });

  const groups = buildRunGroups(input, cwdDir);
  let exitCode = 0;
  for (const group of groups) {
    const testOpts = {
      watch: false,
      run: true,
      cache: false,
      testTimeout: 0,
      hookTimeout: 0,
      ...parsedArgs.testOpts,
      reporters: ['default', createReporter()],
    };
    if (group.pattern) testOpts.testNamePattern = group.pattern;
    if (input.all && Array.isArray(input.include) && input.include.length > 0) {
      testOpts.include = input.include;
    }
    if (input.all && Array.isArray(input.exclude) && input.exclude.length > 0) {
      testOpts.exclude = input.exclude;
    }
    const viteOverrides = {
      ...parsedArgs.viteOverrides,
      cacheDir: input.cache_dir,
    };
    const vitest = await vitestNode.startVitest('test', group.filters, testOpts, viteOverrides);
    if (!vitest) {
      sawPreError = true;
      emitEvent({ event: 'pre_error', message: 'startVitest returned empty instance' });
      exitCode = 1;
      break;
    }
    await vitest.close();
    if (process.exitCode && process.exitCode !== 0) {
      exitCode = process.exitCode;
      process.exitCode = 0;
    }
    if (sawPreError) break;
  }

  if (sawPreError || sawFailure) {
    exitCode = exitCode || 1;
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
