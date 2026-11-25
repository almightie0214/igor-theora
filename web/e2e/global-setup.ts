import { spawn } from 'node:child_process';
import type { ChildProcess } from 'node:child_process';
import { mkdirSync } from 'node:fs';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const webDir = resolve(fileURLToPath(new URL('..', import.meta.url)));
const repoRoot = resolve(webDir, '..');
const binaryDir = resolve(webDir, 'test-results/uicheck');
const binaryPath = resolve(binaryDir, process.platform === 'win32' ? 'theora.exe' : 'theora');

function buildFixtureServer(): Promise<void> {
  mkdirSync(binaryDir, { recursive: true });
  return new Promise((resolveBuild, rejectBuild) => {
    const child = spawn('go', ['build', '-o', binaryPath, './cmd/theora'], {
      cwd: repoRoot,
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    let output = '';
    child.stdout.on('data', chunk => { output += String(chunk); });
    child.stderr.on('data', chunk => { output += String(chunk); });
    child.once('error', rejectBuild);
    child.once('exit', (code, signal) => {
      if (code === 0) resolveBuild();
      else rejectBuild(new Error(`go build uicheck binary failed (${code ?? signal}): ${output.trim()}`));
    });
  });
}

function waitReady(child: ChildProcess, expectedPrefix: string): Promise<void> {
  return new Promise((resolveReady, rejectReady) => {
    let buffer = '', output = '', settled = false;
    const finish = (error?: Error) => {
      if (settled) return;
      settled = true;
      child.stdout?.off('data', onStdout);
      child.stderr?.off('data', onStderr);
      child.off('error', onError);
      child.off('exit', onExit);
      child.stdout?.resume();
      child.stderr?.resume();
      if (error) rejectReady(error);
      else resolveReady();
    };
    const onStdout = (chunk: Buffer | string) => {
      const text = String(chunk);
      output += text;
      buffer += text;
      const lines = buffer.split(/\r?\n/);
      buffer = lines.pop() ?? '';
      if (lines.some(line => line.startsWith(expectedPrefix))) finish();
    };
    const onStderr = (chunk: Buffer | string) => { output += String(chunk); };
    const onError = (error: Error) => { finish(error); };
    const onExit = (code: number | null, signal: NodeJS.Signals | null) => {
      finish(new Error(`uicheck --serve exited before ready (${code ?? signal}): ${output.trim()}`));
    };
    child.stdout?.on('data', onStdout);
    child.stderr?.on('data', onStderr);
    child.once('error', onError);
    child.once('exit', onExit);
  });
}

async function stopChild(child: ChildProcess): Promise<void> {
  if (child.exitCode !== null || child.signalCode !== null) return;
  await new Promise<void>(resolveExit => {
    child.once('exit', () => resolveExit());
    if (!child.kill()) resolveExit();
  });
}

export default async function globalSetup(): Promise<() => Promise<void>> {
  const port = process.env.THEORA_E2E_FIXTURE_PORT;
  if (!port) throw new Error('Missing THEORA_E2E_FIXTURE_PORT');
  await buildFixtureServer();
  const child = spawn(binaryPath, ['uicheck', '--serve', port], {
    cwd: repoRoot,
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  try {
    await waitReady(child, `uicheck: serving http://127.0.0.1:${port}/`);
  } catch (error) {
    await stopChild(child);
    throw error;
  }
  return () => stopChild(child);
}
