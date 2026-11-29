import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { createAnalysisProgram, isDirectory, isRegularFile, normalizeRelPath } from './host.mjs';
import { createDeclState, extractFileDecls } from './decls.mjs';
import { analyzeAllEdges } from './edges.mjs';

function parseRequest(requestPath) {
  if (!isRegularFile(requestPath)) throw new Error(`request file not found: ${requestPath}`);
  const raw = JSON.parse(readFileSync(requestPath, 'utf8'));
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    throw new Error('request must be a JSON object');
  }
  if (typeof raw.root !== 'string' || raw.root.trim() === '') {
    throw new Error('request.root must be a non-empty string');
  }
  const rootDir = resolve(raw.root);
  if (!isDirectory(rootDir)) {
    throw new Error(`request.root is not a directory: ${rootDir}`);
  }
  if (!Array.isArray(raw.files) || !raw.files.every(f => typeof f === 'string' && f.trim() !== '')) {
    throw new Error('request.files must be an array of non-empty strings');
  }
  const files = [...new Set(raw.files.map(normalizeRelPath))].sort();
  return { rootDir, files };
}

export function analyzeRequest({ rootDir, files }) {
  if (files.length === 0) {
    return { decls: [], edges: [], unresolved: [], dynamic_sites: [], string_refs: {}, file_patterns: {}, asset_imports: {} };
  }
  const rawByRel = new Map();
  for (const rel of files) {
    const abs = resolve(rootDir, rel);
    if (!isRegularFile(abs)) throw new Error(`source file not found: ${rel}`);
    rawByRel.set(rel, readFileSync(abs, 'utf8'));
  }
  const { program, checker, absToRel, relToAbs, resolveModule } = createAnalysisProgram(rootDir, files);
  const state = createDeclState();
  for (const rel of files) {
    const sf = program.getSourceFile(relToAbs.get(rel));
    if (sf) extractFileDecls(program, sf, rel, rawByRel.get(rel), state);
    process.stdout.write(`ts: ${rel}\n`);
  }
  return analyzeAllEdges(program, checker, state, rootDir, absToRel, relToAbs, resolveModule);
}

export function runCli(argv) {
  if (argv.length !== 2 || !argv[0] || !argv[1]) {
    process.stderr.write('usage: ts_analyzer.mjs <request.json> <response.json>\n');
    return 2;
  }
  const [requestPath, responsePath] = argv;
  try {
    const req = parseRequest(requestPath);
    const result = analyzeRequest(req);
    mkdirSync(dirname(resolve(responsePath)), { recursive: true });
    writeFileSync(responsePath, JSON.stringify(result), 'utf8');
    return 0;
  } catch (err) {
    process.stderr.write(`${err instanceof Error ? err.message : String(err)}\n`);
    return 1;
  }
}

const code = runCli(process.argv.slice(2));
if (code !== 0) process.exit(code);
