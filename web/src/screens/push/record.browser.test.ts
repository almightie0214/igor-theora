// @vitest-environment node
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest';
import type { TestContext } from 'vitest';
import { mkdir, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { resolve } from 'node:path';
import { createServer } from 'vite';
import type { ViteDevServer } from 'vite';
import { chromium } from 'playwright-core';
import type { Browser, BrowserContext, Page } from 'playwright-core';
import { chromiumExecutable } from '../../../e2e/chromium';
import type { PushBrowser } from './browser';

declare global { interface Window { pushStorage: PushBrowser['record'] } }
const root = fileURLToPath(new URL('../../../', import.meta.url));
const artifacts = resolve(root, 'test-results/push-storage');
let server: ViteDevServer, browser: Browser, context: BrowserContext, page: Page;
let origin = '', consoleMessages: string[] = [];

async function startSuite() {
  server = await createServer({ root, configFile: false, cacheDir: resolve(artifacts, 'vite'),
    server: { host: '127.0.0.1', port: 0 }, plugins: [{
      name: 'push-storage-fixture',
      configureServer(vite) {
        vite.middlewares.use('/favicon.ico', (_req, res) => { res.statusCode = 204; res.end(); });
        vite.middlewares.use('/storage-test', (_req, res) => {
          res.setHeader('Content-Type', 'text/html');
          res.end(`<html><body><script type="module">
            import {browserPush} from '/src/screens/push/browser.ts';
            window.pushStorage = browserPush.record;
          </script></body></html>`);
        });
      },
    }] });
  await server.listen(); origin = server.resolvedUrls!.local[0];
  if (!origin) { const m = await import('./browser.ts'); await m.browserPush.record(); }
  browser = await chromium.launch({ executablePath: chromiumExecutable(), headless: true, timeout: 0 });
}
async function openPage() {
  consoleMessages = [];
  context = await browser.newContext();
  context.setDefaultTimeout(0);
  context.setDefaultNavigationTimeout(0);
  await context.tracing.start({ screenshots: true, snapshots: true });
  page = await context.newPage();
  page.on('console', message => consoleMessages.push(`${message.type()}: ${message.text()}`));
  page.on('pageerror', error => consoleMessages.push(`pageerror: ${error.message}`));
  await page.goto(new URL('storage-test', origin).href);
  await page.waitForFunction(() => typeof window.pushStorage === 'function');
}
async function closePage(test: TestContext) {
  const failed = test.task.result?.state === 'fail', name = test.task.id.replace(/[^a-z0-9-]/gi, '-');
  if (failed && page) {
    await mkdir(artifacts, { recursive: true });
    await page.screenshot({ path: resolve(artifacts, `${name}.png`) });
    await writeFile(resolve(artifacts, `${name}.log`), consoleMessages.join('\n'));
  }
  await context?.tracing.stop(failed ? { path: resolve(artifacts, `${name}.zip`) } : {});
  await context?.close();
}

describe('push record', () => {
  beforeAll(async () => { await startSuite(); });
  beforeEach(async () => { await openPage(); });
  afterEach(async test => { await closePage(test); });
  afterAll(async () => { await browser?.close(); await server?.close(); });

  it('persists, rereads, replaces and deletes the device using native IndexedDB', async () => {
    expect(await page.evaluate(() => window.pushStorage())).toBeNull();
    await page.evaluate(() => window.pushStorage({ device: 'first' }));
    expect(await page.evaluate(() => window.pushStorage())).toEqual({ device: 'first' });
    await page.evaluate(() => window.pushStorage({ device: 'second' }));
    expect(await page.evaluate(() => window.pushStorage())).toEqual({ device: 'second' });
    await page.evaluate(() => window.pushStorage(null));
    expect(await page.evaluate(() => window.pushStorage())).toBeNull();
  });

  it.each(['write', 'delete'] as const)('rejects an aborted native %s transaction without committing it', async action => {
    await page.evaluate(() => window.pushStorage({ device: 'original' }));
    const result = await page.evaluate(async action => {
      const original = IDBDatabase.prototype.transaction;
      // Only the browser transaction boundary is controlled; record and the database remain real.
      IDBDatabase.prototype.transaction = function (...args) {
        const transaction = original.apply(this, args);
        if (args[1] === 'readwrite') queueMicrotask(() => transaction.abort());
        return transaction;
      };
      let failure = '';
      try { await window.pushStorage(action === 'delete' ? null : { device: 'uncommitted' }); }
      catch (error) { failure = error instanceof Error ? error.message : String(error); }
      finally { IDBDatabase.prototype.transaction = original; }
      return { failure, stored: await window.pushStorage() };
    }, action);
    expect(result.failure).not.toBe('');
    expect(result.stored).toEqual({ device: 'original' });
  });
});
