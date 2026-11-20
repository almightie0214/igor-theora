// @vitest-environment node
import { expect, it } from 'vitest';
import { spawn } from 'node:child_process';
import { pathToFileURL } from 'node:url';
import { resolve } from 'node:path';
import { randomUUID } from 'node:crypto';

function worker(key: string, mode: string) {
  const module = pathToFileURL(resolve('e2e/test.ts')).href;
  const source = `
    import { withSettingsLock } from ${JSON.stringify(module)};
    const key = ${JSON.stringify(key)}, mode = ${JSON.stringify(mode)};
    const work = withSettingsLock(key, async () => {
      process.send('entered');
      if (mode !== 'next') await new Promise(resolve => process.once('message', resolve));
      if (mode === 'failure') throw new Error('intentional fixture failure');
    });
    process.send('attempted');
    try { await work; process.send('success'); }
    catch (error) { process.send(error.message); }
    process.disconnect();
  `;
  const child = spawn(process.execPath, ['--input-type=module', '-e', source], { stdio: ['ignore', 'pipe', 'pipe', 'ipc'] });
  const messages = new Set<string>(), listeners = new Map<string, () => void>();
  let diagnostic = '';
  child.stderr?.on('data', value => { diagnostic += value; });
  child.on('message', value => { messages.add(String(value)); listeners.get(String(value))?.(); });
  const exit = new Promise<number | null>(resolve => child.once('exit', resolve));
  const wait = (message: string) => messages.has(message) ? Promise.resolve() : new Promise<void>((resolve, reject) => {
    listeners.set(message, resolve);
    child.once('exit', code => { if (!messages.has(message)) reject(new Error(`worker exited ${code}: ${diagnostic}`)); });
  });
  return { child, messages, wait, exit };
}
it.each(['success', 'failure', 'killed'])('excludes another process and releases the fixture writer after %s', async mode => {
  const key = randomUUID(), first = worker(key, mode);
  let next: ReturnType<typeof worker> | undefined;
  try {
    await first.wait('entered'); next = worker(key, 'next'); await next.wait('attempted');
    expect(next.messages.has('entered')).toBe(false);
    if (mode === 'killed') first.child.kill(); else first.child.send('release');
    await next.wait('entered'); await next.wait('success'); expect(await next.exit).toBe(0);
    if (mode !== 'killed') {
      await first.wait(mode === 'failure' ? 'intentional fixture failure' : 'success'); expect(await first.exit).toBe(0);
    } else await first.exit;
  } finally { first.child.kill(); next?.child.kill(); }
}, 10000);
