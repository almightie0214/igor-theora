import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { readFile, rmdir } from 'node:fs/promises';
import { createInterface } from 'node:readline';
import { pathToFileURL } from 'node:url';

const [runtime, command] = process.argv.slice(1);
const { SandboxManager, SandboxRuntimeConfigSchema, VENDORED_SRT_WIN_EXE } =
  await import(pathToFileURL(runtime));
const lines = createInterface({ input: process.stdin, crlfDelay: Infinity });
const input = lines[Symbol.asyncIterator]();
const {config: raw, prefix, runtimeVersion, permissionIdleTimeoutMs} = JSON.parse((await input.next()).value);
const config = SandboxRuntimeConfigSchema.parse(raw);
const pending = new Map();
let sequence = 0;
async function network({host, port}) {
  const id = ++sequence;
  const response = new Promise(resolve => pending.set(id, resolve));
  process.stderr.write(prefix + JSON.stringify({id, host, port}) + '\n');
  return response;
}
async function readAnswers() {
  try {
    for await (const line of input) {
      const {id,allow,reason} = JSON.parse(line);
      pending.get(id)?.(allow === true ? true : {allow:false,reason});
      pending.delete(id);
    }
  } finally {
    for (const resolve of pending.values()) resolve({allow:false,reason:'판정 연결 종료'});
    pending.clear();
  }
}
const answers = readAnswers();
const windows = process.platform === 'win32';
if (windows) {
  config.windows = { ...config.windows, srtWin: { path: VENDORED_SRT_WIN_EXE, permissionIdleTimeoutMs } };
} else {
  for (const key of ['allowRead', 'denyRead', 'allowWrite', 'denyWrite']) {
    config.filesystem[key] = config.filesystem[key].map(path => ({ path, literal: true }));
  }
}

let child, interrupted;
for (const signal of ['SIGINT', 'SIGTERM']) {
  process.once(signal, () => {
    interrupted = signal;
    child?.kill(signal);
  });
}
// Versions are diagnostic context only. Neither startup nor cleanup
// depends on metadata, and unrelated failures retain their own cause.
async function writeWarnings() {
  try {
    const warnings = SandboxManager.getWindowsWriteWarnings();
    if (!Array.isArray(warnings) || warnings.some(w => typeof w?.message !== 'string')) {
      throw new Error('쓰기 제한 안내 형식이 맞지 않습니다.');
    }
    return warnings;
  } catch (error) {
    const pkg = new URL('../package.json', pathToFileURL(runtime));
    const version = await readFile(pkg, 'utf8').then(JSON.parse).then(p => p.version).catch(() => null);
    const info = version ? '설치된 포크 ' + version + ' · 엔진 지원 버전 ' + runtimeVersion + ' · ' : '';
    throw new Error('쓰기 제한 안내를 받지 못했습니다. ' + info + error.message);
  }
}

function reportFailure(details) {
  process.stderr.write(prefix + JSON.stringify(details) + '\n');
}

try {
  await SandboxManager.initialize(config, network);
  const { argv, env } = await SandboxManager.wrapWithSandboxArgv(command);
  // Publish the complete warning list before the worker can write "ready".
  const warnings = windows ? await writeWarnings() : [];
  await new Promise((resolve, reject) => process.stdout.write(JSON.stringify(warnings) + '\n', err => err ? reject(err) : resolve()));
  if (interrupted) throw new Error(interrupted);
  child = spawn(argv[0], argv.slice(1), { shell: false, stdio: [windows ? 'ignore' : 3, 1, 2], env });
  const [code] = await once(child, 'exit');
  process.exitCode = code ?? 1;
} catch (error) {
  reportFailure({failure: error.message, code: error.code, denials: error.denials, problems: error.problems});
  throw error;
} finally {
  try { SandboxManager.cleanupAfterCommand(); }
  finally {
    lines.close();
    process.stdin.destroy();
    await answers;
    try {
      await SandboxManager.reset();
      if (windows) await rmdir(config.filesystem.allowPrivateTemp[0]);
    } catch (error) { reportFailure({closeFailure: error.message, code: error.code}); }
  }
}
