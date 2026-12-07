import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { readFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';

const [runtime, command] = process.argv.slice(1);
const { SandboxManager, SandboxRuntimeConfigSchema, VENDORED_SRT_WIN_EXE } =
  await import(pathToFileURL(runtime));
const config = SandboxRuntimeConfigSchema.parse(JSON.parse(readFileSync(0, 'utf8')));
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
try {
  await SandboxManager.initialize(config, async () => windows);
  const { argv, env } = await SandboxManager.wrapWithSandboxArgv(command);
  if (interrupted) throw new Error(interrupted);
  child = spawn(argv[0], argv.slice(1), { shell: false, stdio: windows ? 'inherit' : [3, 1, 2], env });
  const [code] = await once(child, 'exit');
  process.exitCode = code ?? 1;
} finally {
  try { SandboxManager.cleanupAfterCommand(); }
  finally { await SandboxManager.reset(); }
}
