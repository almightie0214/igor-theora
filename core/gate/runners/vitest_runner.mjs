import { appendFileSync, existsSync, mkdirSync, readFileSync } from 'node:fs';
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

function escapeGlobPath(p) {
  return p.replace(/[\\*?[\]{}()!]/g, '\\$&');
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

function canonicalTitle(tc) {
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

function collectModuleErrors(mod) {
  const errs = [...(mod.errors() || [])];
  const walk = node => {
    for (const child of node.children || []) {
      if (child.type === 'suite') {
        errs.push(...(child.errors() || []));
        walk(child);
      }
    }
  };
  walk(mod);
  return errs;
}

function parseCliArgs(args, vitestNode) {
  if (
    typeof vitestNode.parseCLI !== 'function' ||
    typeof vitestNode.createCLI !== 'function' ||
    typeof vitestNode.createVitest !== 'function'
  ) {
    throw new Error('vitest/node CLI and createVitest API are required');
  }
  const list = Array.isArray(args) ? args : [];
  const cli = vitestNode.createCLI({ allowUnknownOptions: false });
  cli.parse(['node', '/index.js', 'run', ...list], { run: false });
  cli.matchedCommand?.checkUnknownOptions();
  const parsed = vitestNode.parseCLI(['vitest', 'run', ...list], { allowUnknownOptions: false });
  const opts = { ...(parsed.options || {}) };
  const viteOverrides = {};
  if (opts.configLoader) {
    viteOverrides.configLoader = opts.configLoader;
    delete opts.configLoader;
  }
  return { testOpts: opts, viteOverrides };
}

const CONFIG_FILES = ['vitest.config', 'vite.config'].flatMap(name =>
  ['.ts', '.mts', '.cts', '.js', '.mjs', '.cjs'].map(ext => name + ext)
);

function findNearestPackageType(startDir) {
  let dir = startDir;
  while (dir) {
    const pkgPath = join(dir, 'package.json');
    if (existsSync(pkgPath)) {
      try {
        return JSON.parse(readFileSync(pkgPath, 'utf8'))?.type || '';
      } catch {
        return '';
      }
    }
    const parent = dirname(dir);
    if (parent === dir) break;
    dir = parent;
  }
  return '';
}

function findActiveConfigFile(testOpts, cwdDir) {
  if (testOpts.config === false) return '';
  const rootDir = resolve(cwdDir, typeof testOpts.root === 'string' && testOpts.root ? testOpts.root : '.');
  if (typeof testOpts.config === 'string' && testOpts.config) {
    return resolve(rootDir, testOpts.config);
  }
  for (const name of CONFIG_FILES) {
    const full = join(rootDir, name);
    if (existsSync(full)) return full;
  }
  return '';
}

function isConfigPathESM(filePath) {
  if (/\.m[jt]s$/.test(filePath)) return true;
  if (/\.c[jt]s$/.test(filePath)) return false;
  return findNearestPackageType(dirname(filePath)) === 'module';
}

function isolateConfigLoader(requested, testOpts, cwdDir) {
  // Vite's "bundle" loader only writes <nearest node_modules>/.vite-temp for ESM configs;
  // CJS/CTS configs compile in memory via _require.extensions without touching disk.
  if (requested && requested !== 'bundle') {
    return requested;
  }
  const cfg = findActiveConfigFile(testOpts, cwdDir);
  if (cfg && !isConfigPathESM(cfg)) {
    return 'bundle';
  }
  return 'runner';
}

function resolveVitestNode(cwdDir) {
  const req = createRequire(join(cwdDir, 'package.json'));
  const resolved = req.resolve('vitest/node');
  return pathToFileURL(resolved).href;
}

function targetIncludeGlobs(input, cwdDir) {
  if (input.all) {
    return undefined;
  }
  const files = new Set();
  for (const c of input.cases || []) {
    const abs = resolve(input.repo_root, c.file);
    files.add(toSlash(relative(cwdDir, abs)));
  }
  return [...files].sort().map(escapeGlobPath);
}

function buildSelectedSpecs(testModules, casesByFile, repoRoot, cwdDir) {
  const specs = [];
  const errors = [];
  for (const mod of testModules || []) {
    const modErrors = collectModuleErrors(mod);
    if (modErrors.length > 0) {
      errors.push(formatErrors(modErrors));
      continue;
    }
    const rawFile = mod?.moduleId || mod?.relativeModuleId || '';
    const file = repoRelFile(rawFile, repoRoot, cwdDir);
    const matchers = casesByFile.get(normKey(file)) || [];
    if (matchers.length === 0) continue;
    if (matchers.some(m => m.kind === 'wildcard')) {
      specs.push(mod.project.createSpecification(mod.moduleId));
      continue;
    }
    const testIds = [];
    for (const tc of mod.children.allTests()) {
      const title = canonicalTitle(tc);
      if (matchers.some(m => m.match(title))) {
        testIds.push(tc.id);
      }
    }
    if (testIds.length > 0) {
      specs.push(mod.project.createSpecification(mod.moduleId, { testIds }));
    }
  }
  return { specs, errors };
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

  const includeGlobs = targetIncludeGlobs(input, cwdDir);
  if (!input.all && (!includeGlobs || includeGlobs.length === 0)) {
    emitEvent({ event: 'done', exit_code: 0 });
    process.exit(0);
  }

  const casesByFile = new Map();
  for (const c of input.cases || []) {
    const k = normKey(c.file);
    if (!casesByFile.has(k)) casesByFile.set(k, []);
    casesByFile.get(k).push(compileCaseMatcher(c));
  }

  const failedIDs = new Set();
  const passedIDs = new Set();
  const pendingSkippedIDs = new Set();
  const matchedCounts = new Map();
  const passedMatchCounts = new Map();
  const skippedMatchCounts = new Map();
  const endedModuleIds = new Set();
  let expectedModuleIds = null;
  let collecting = false;
  let sawPreError = false;
  let sawFailure = false;
  let sawIncomplete = false;

  const reporter = {
    onTestCaseReady(tc) {
      if (collecting) return;
      const rawFile = tc?.module?.moduleId || tc?.module?.relativeModuleId || '';
      const file = repoRelFile(rawFile, repoRoot, cwdDir);
      const title = canonicalTitle(tc);
      appendUnit('START', `${file} > ${title}`);
      emitEvent({ event: 'start', file, test: title });
    },
    onTestCaseResult(tc) {
      if (collecting) return;
      const rawFile = tc?.module?.moduleId || tc?.module?.relativeModuleId || '';
      const file = repoRelFile(rawFile, repoRoot, cwdDir);
      const title = canonicalTitle(tc);
      appendUnit('END', `${file} > ${title}`);
      const res = tc.result();
      const state = res?.state || 'pending';
      if (state === 'pending') return;

      if (input.all) {
        const id = `${file}::${title}`;
        if (state === 'failed') {
          sawFailure = true;
          failedIDs.add(id);
          emitEvent({ event: 'fail', id, file, test: title, excerpt: formatErrors(res?.errors) });
        } else if (state === 'passed') {
          if (!passedIDs.has(id) && !failedIDs.has(id)) {
            passedIDs.add(id);
            emitEvent({ event: 'pass', id });
          }
        } else if (state === 'skipped') {
          if (!passedIDs.has(id) && !failedIDs.has(id)) {
            pendingSkippedIDs.add(id);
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
        } else if (state === 'passed') {
          passedMatchCounts.set(m.id, (passedMatchCounts.get(m.id) || 0) + 1);
          if (m.kind === 'static' && !passedIDs.has(m.id) && !failedIDs.has(m.id)) {
            passedIDs.add(m.id);
            emitEvent({ event: 'pass', id: m.id });
          }
        } else if (state === 'skipped') {
          skippedMatchCounts.set(m.id, (skippedMatchCounts.get(m.id) || 0) + 1);
          if (m.kind === 'static' && !passedIDs.has(m.id) && !failedIDs.has(m.id)) {
            pendingSkippedIDs.add(m.id);
          }
        }
      }
    },
    onTestModuleEnd(mod) {
      if (collecting) return;
      if (mod?.moduleId) endedModuleIds.add(normKey(mod.moduleId));
      const rawFile = mod?.moduleId || mod?.relativeModuleId || '';
      const file = repoRelFile(rawFile, repoRoot, cwdDir);
      const modErrors = collectModuleErrors(mod);
      if (modErrors.length > 0) {
        sawPreError = true;
        emitEvent({ event: 'pre_error', message: formatErrors(modErrors) });
        return;
      }
      if (input.all) return;
      const matchers = casesByFile.get(normKey(file)) || [];
      const pendingTitles = new Set();
      for (const tc of mod?.children?.allTests?.() || []) {
        if ((tc.result()?.state || 'pending') === 'pending') {
          pendingTitles.add(canonicalTitle(tc));
        }
      }
      for (const m of matchers) {
        if (m.kind === 'static') continue;
        const hasPending = [...pendingTitles].some(t => m.match(t));
        if (hasPending || failedIDs.has(m.id) || passedIDs.has(m.id) || (matchedCounts.get(m.id) || 0) === 0) {
          continue;
        }
        if ((skippedMatchCounts.get(m.id) || 0) === 0 && (passedMatchCounts.get(m.id) || 0) > 0) {
          passedIDs.add(m.id);
          emitEvent({ event: 'pass', id: m.id });
        } else {
          pendingSkippedIDs.add(m.id);
        }
      }
    },
    onTestRunEnd(testModules, unhandledErrors, reason) {
      if (collecting) return;
      if (Array.isArray(unhandledErrors) && unhandledErrors.length > 0) {
        sawPreError = true;
        emitEvent({ event: 'pre_error', message: formatErrors(unhandledErrors) });
      }
      if (reason === 'interrupted') {
        sawIncomplete = true;
      }
      for (const mod of testModules || []) {
        const mState = typeof mod?.state === 'function' ? mod.state() : '';
        if (mState === 'pending') {
          sawIncomplete = true;
        }
        const rawFile = mod?.moduleId || mod?.relativeModuleId || '';
        const file = repoRelFile(rawFile, repoRoot, cwdDir);
        const matchers = input.all ? null : (casesByFile.get(normKey(file)) || []);
        for (const tc of mod?.children?.allTests?.() || []) {
          if ((tc.result()?.state || 'pending') !== 'pending') continue;
          if (input.all || matchers.some(m => m.match(canonicalTitle(tc)))) {
            sawIncomplete = true;
          }
        }
      }
    },
  };

  process.env.TEST = 'true';
  process.env.VITEST = 'true';
  process.env.NODE_ENV ??= 'test';

  const testOpts = {
    watch: false,
    run: true,
    cache: false,
    fsModuleCache: false,
    testTimeout: 0,
    hookTimeout: 0,
    ...parsedArgs.testOpts,
    fsModuleCachePath: join(input.cache_dir, 'fs-module-cache'),
    reporters: ['default', reporter],
  };
  if (includeGlobs) {
    testOpts.include = includeGlobs;
    testOpts.exclude = [];
  }
  const viteOverrides = {
    ...parsedArgs.viteOverrides,
    configLoader: isolateConfigLoader(parsedArgs.viteOverrides.configLoader, testOpts, cwdDir),
    cacheDir: input.cache_dir,
  };

  const vitest = await vitestNode.createVitest('test', testOpts, viteOverrides);
  if (!vitest) {
    sawPreError = true;
    emitEvent({ event: 'pre_error', message: 'createVitest returned empty instance' });
    emitEvent({ event: 'done', exit_code: 1 });
    process.exit(1);
  }

  try {
    if (input.all) {
      if (!input.filter_files) {
        await vitest.start([]);
      } else {
        await vitest.report('onInit', vitest);
        const incRes = (input.include_regexes || []).map(p => new RegExp(p));
        const excRes = (input.exclude_regexes || []).map(p => new RegExp(p));
        const allSpecs = await vitest.getRelevantTestSpecifications([]);
        const specs = allSpecs.filter(s => {
          const rel = toSlash(relative(cwdDir, s.moduleId)).replace(/^\.\//, '');
          return (incRes.length === 0 || incRes.some(r => r.test(rel))) && !excRes.some(r => r.test(rel));
        });
        if (specs.length > 0) {
          expectedModuleIds = new Set(specs.map(s => normKey(s.moduleId)));
          await vitest.runTestSpecifications(specs);
        }
      }
    } else {
      await vitest.report('onInit', vitest);
      collecting = true;
      const collected = await vitest.collect([], { staticParse: false });
      collecting = false;
      const unhandled = collected?.unhandledErrors || [];
      if (unhandled.length > 0) {
        sawPreError = true;
        emitEvent({ event: 'pre_error', message: formatErrors(unhandled) });
      }
      const { specs, errors } = buildSelectedSpecs(collected?.testModules, casesByFile, repoRoot, cwdDir);
      if (errors.length > 0) {
        sawPreError = true;
        emitEvent({ event: 'pre_error', message: errors.join('\n') });
      }
      if (!sawPreError && specs.length > 0) {
        expectedModuleIds = new Set(specs.map(s => normKey(s.moduleId)));
        await vitest.runTestSpecifications(specs);
      }
    }
  } finally {
    await vitest.close();
  }

  if (expectedModuleIds) {
    for (const id of expectedModuleIds) {
      if (!endedModuleIds.has(id)) {
        sawIncomplete = true;
        break;
      }
    }
  }
  if (!sawIncomplete && !sawPreError) {
    for (const id of pendingSkippedIDs) {
      if (!failedIDs.has(id) && !passedIDs.has(id)) {
        passedIDs.add(id);
        emitEvent({ event: 'pass', id });
      }
    }
  }

  let exitCode = Number(process.exitCode) || 0;
  if (exitCode !== 0 && !sawFailure && !sawPreError) {
    sawPreError = true;
    emitEvent({ event: 'pre_error', message: `vitest exited with code ${exitCode}` });
  }
  if (sawPreError || sawFailure) {
    exitCode = exitCode || 1;
  }
  emitEvent({ event: 'done', exit_code: exitCode, incomplete: sawIncomplete });
  process.exit(exitCode);
}

main().catch(err => {
  const msg = err?.stack || err?.message || String(err);
  emitEvent({ event: 'pre_error', message: msg });
  process.stderr.write(`${msg}\n`);
  process.exit(1);
});
