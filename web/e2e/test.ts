import { test as base } from '@playwright/test';
import type { Page } from '@playwright/test';
import { createHash } from 'node:crypto';
import { createServer } from 'node:net';
import type { Server } from 'node:net';
import { setTimeout as delay } from 'node:timers/promises';

export const test = base.extend<{ browserConsole: void }>({
  browserConsole: [async ({ context }, use, info) => {
    const lines: string[] = [];
    const observe = (page: Page) => {
      page.on('console', message => lines.push(`[${message.type()}] ${message.text()}`));
      page.on('pageerror', error => lines.push(error.stack ?? error.message));
    };
    context.on('page', observe);
    for (const page of context.pages()) observe(page);
    await use();
    if (info.status !== info.expectedStatus) {
      const body = lines.join('\n');
      console.error(body || '(no browser console output)');
      await info.attach('browser-console', { body, contentType: 'text/plain' });
    }
    context.off('page', observe);
  }, { auto: true }],
});

// Windows pipes and Linux abstract sockets are released by the kernel even if a worker is killed.
function settingsPipe(key: string) {
  const hash = createHash('sha256').update(`${process.cwd()}:${key}`).digest('hex');
  return process.platform === 'win32' ? `\\\\.\\pipe\\theora-e2e-settings-${hash}` : `\0theora-e2e-settings-${hash}`;
}
function listen(server: Server, pipe: string) {
  return new Promise<void>((resolve, reject) => {
    server.once('error', reject);
    server.listen(pipe, () => { server.removeListener('error', reject); resolve(); });
  });
}
export async function withSettingsLock<T>(key: string, action: () => Promise<T>, timeout = 25000): Promise<T> {
  const pipe = settingsPipe(key), deadline = performance.now() + timeout;
  for (;;) {
    const server = createServer(socket => socket.end());
    try { await listen(server, pipe); }
    catch (failure) {
      if ((failure as NodeJS.ErrnoException).code !== 'EADDRINUSE') throw failure;
      if (performance.now() >= deadline) throw new Error('Timed out waiting for the fixture settings writer');
      // A contended kernel mutex has no release notification; retry at 50ms, bounded by 25s.
      await delay(50); continue;
    }
    try { return await action(); }
    finally { await new Promise<void>((resolve, reject) => server.close(error => error ? reject(error) : resolve())); }
  }
}
export const settingsTest = test.extend<{ settingsWriter: void }>({
  settingsWriter: [async ({}, use) => {
    const fixture = process.env.THEORA_E2E_FIXTURE_PORT, preview = process.env.THEORA_E2E_PREVIEW_PORT;
    if (!fixture || !preview) throw new Error('Missing fixture execution identity');
    await withSettingsLock(`${fixture}:${preview}`, use);
  }, { auto: true }],
});

export { expect } from '@playwright/test';
