import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { createInterface } from 'node:readline';
import { pathToFileURL } from 'node:url';

const [runtime, command] = process.argv.slice(1);
const { SandboxManager, SandboxRuntimeConfigSchema, VENDORED_SRT_WIN_EXE } =
  await import(pathToFileURL(runtime));
// A runtime must honor structured network denials.
if (SandboxManager.askCallbackDenyReason !== true) {
  throw new Error('사용 중인 srt는 사유가 있는 네트워크 거부를 지원하지 않습니다.');
}
const lines = createInterface({ input: process.stdin, crlfDelay: Infinity });
const input = lines[Symbol.asyncIterator]();
const {config: raw, prefix} = JSON.parse((await input.next()).value);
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
  config.windows = { ...config.windows, srtWin: { path: VENDORED_SRT_WIN_EXE } };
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
async function prepare() {
  try {
    if (windows && (SandboxManager.structuredWriteDac !== true || typeof SandboxManager.getWindowsWriteWarnings !== 'function')) {
      throw new Error('Windows 샌드박스를 쓰려면 Theora용 srt 포크 0.0.83-theora.4 이상을 설치해야 합니다.');
    }
    await SandboxManager.initialize(config, network);
    const launch = await SandboxManager.wrapWithSandboxArgv(command);
    // Publish the complete warning list before the worker can write "ready".
    const warnings = windows ? SandboxManager.getWindowsWriteWarnings() : [];
    await new Promise((resolve, reject) => process.stdout.write(JSON.stringify(warnings) + '\n', err => err ? reject(err) : resolve()));
    return launch;
  } catch (error) {
    process.stderr.write(prefix + JSON.stringify({failure: error.message, code: error.code, denials: error.denials, problems: error.problems}) + '\n');
    throw error;
  }
}
try {
  const { argv, env } = await prepare();
  if (interrupted) throw new Error(interrupted);
  child = spawn(argv[0], argv.slice(1), { shell: false, stdio: [windows ? 'ignore' : 3, 1, 2], env });
  const [code] = await once(child, 'exit');
  process.exitCode = code ?? 1;
} finally {
  try { SandboxManager.cleanupAfterCommand(); }
  finally { lines.close(); process.stdin.destroy(); await answers; await SandboxManager.reset(); }
}
