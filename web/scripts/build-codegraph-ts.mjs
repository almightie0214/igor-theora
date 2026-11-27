import { mkdirSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { rolldown } from 'rolldown';

const webDir = resolve(fileURLToPath(new URL('..', import.meta.url)));
const repoRoot = resolve(webDir, '..');
const entryFile = resolve(webDir, 'scripts/codegraph-ts/cli.mjs');
const outDir = resolve(repoRoot, 'core/codegraph/dist');
const outFile = resolve(outDir, 'ts_analyzer.mjs');
const keepFile = resolve(outDir, '.keep');

export async function buildTSAnalyzer() {
  mkdirSync(dirname(outFile), { recursive: true });
  writeFileSync(keepFile, '', 'utf8');
  const bundle = await rolldown({
    input: entryFile,
    platform: 'node',
    treeshake: true,
    onwarn(warning, warn) {
      if (warning.code === 'EVAL' || warning.code === 'CIRCULAR_DEPENDENCY') return;
      warn(warning);
    },
  });
  try {
    await bundle.write({
      file: outFile,
      format: 'esm',
      minify: true,
      codeSplitting: false,
      banner: "import { fileURLToPath as __theoraUrlToPath } from 'node:url';import { dirname as __theoraDir } from 'node:path';const __filename=__theoraUrlToPath(import.meta.url);const __dirname=__theoraDir(__filename);",
    });
  } finally {
    await bundle.close();
  }
  return outFile;
}

const isMain = process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url);
if (isMain) {
  buildTSAnalyzer().catch(err => {
    console.error(err instanceof Error ? err.stack || err.message : String(err));
    process.exit(1);
  });
}
