// @vitest-environment node
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import type { TestContext } from 'vitest';
import { mkdir, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { resolve } from 'node:path';
import { createServer } from 'vite';
import type { ViteDevServer } from 'vite';
import react from '@vitejs/plugin-react';
import { chromium } from 'playwright-core';
import type { Browser, BrowserContext, CDPSession, Page } from 'playwright-core';
import { chromiumExecutable } from '../../../e2e/chromium';

const root = fileURLToPath(new URL('../../../', import.meta.url)), artifacts = resolve(root, 'test-results/accounts');
let server: ViteDevServer, browser: Browser, context: BrowserContext, page: Page, cdp: CDPSession;
let origin = ''; const messages: string[] = [];
const html = `<html><body><div id="root"></div><script type="module">
import { mountAccountsFixture } from '/src/screens/accounts/accounts-fixture.tsx';
await mountAccountsFixture();
</script></body></html>`;

async function startSuite() {
  server = await createServer({ root, configFile: false, cacheDir: resolve(artifacts, 'vite'),
    server: { host: '127.0.0.1', port: 0 }, plugins: [react(), {
      name: 'account-fixture',
      configureServer(vite) {
        vite.middlewares.use('/favicon.ico', (_req, res) => { res.statusCode = 204; res.end(); });
        vite.middlewares.use('/account-fixture', async (_req, res) => {
          res.setHeader('Content-Type', 'text/html');
          res.end(await vite.transformIndexHtml('/account-fixture', html));
        });
      },
    }] });
  await server.listen(); origin = server.resolvedUrls!.local[0];
  if (!origin) { const m = await import('./accounts-fixture.tsx'); await m.mountAccountsFixture(); }
  browser = await chromium.launch({ executablePath: chromiumExecutable(), headless: true, timeout: 0 });
  context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  context.setDefaultTimeout(0); context.setDefaultNavigationTimeout(0);
  page = await context.newPage(); cdp = await context.newCDPSession(page);
  await context.tracing.start({ screenshots: true, snapshots: true });
  page.on('console', message => messages.push(`${message.type()}: ${message.text()}`));
  page.on('pageerror', error => messages.push(`pageerror: ${error.message}`));
}
async function saveFailure(test: TestContext) {
  if (test.task.result?.state !== 'fail') return;
  await mkdir(artifacts, { recursive: true });
  await page.screenshot({ path: resolve(artifacts, `${test.task.id}.png`) });
  await writeFile(resolve(artifacts, `${test.task.id}.log`), messages.join('\n'));
}
async function stopSuite() {
  await mkdir(artifacts, { recursive: true });
  await context?.tracing.stop({ path: resolve(artifacts, 'trace.zip') });
  await context?.close(); await browser?.close(); await server?.close();
}
async function open(touch: boolean) {
  await cdp.send('Emulation.setTouchEmulationEnabled', { enabled: touch, maxTouchPoints: 1 });
  await page.goto(new URL('account-fixture', origin).href);
  await page.getByRole('button', { name: '1. one', exact: true }).waitFor();
}
const writes = () => page.evaluate<{ body: { accounts: string[] } }[]>('window.accountFixture.requests');
async function point(key: string, handle = false) {
  const row = page.locator(`tr[data-key="codex:${key}"]`);
  const box = await row.locator(handle ? '[data-account-order]' : 'td[data-column="detail"]').boundingBox();
  return { x: box!.x + box!.width / 2, y: box!.y + box!.height / 2 };
}
async function gesture(from: { x: number; y: number }, to: { x: number; y: number }) {
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [from] });
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [to] });
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
}

describe('accounts order', () => {
  beforeAll(async () => { await startSuite(); });
  afterEach(async test => { await saveFailure(test); });
  afterAll(async () => { await stopSuite(); });

  it('reorders with a precise pointer and keyboard, refuses sorting and cancels Escape', async () => {
    await open(false);
    const from = await point('one'), to = await point('two');
    await page.mouse.move(from.x, from.y); await page.mouse.down(); await page.mouse.move(to.x, to.y);
    await page.keyboard.press('Escape'); await page.mouse.up(); expect(await writes()).toEqual([]);
    await page.mouse.move(from.x, from.y); await page.mouse.down(); await page.mouse.move(to.x, to.y); await page.mouse.up();
    await page.waitForFunction('window.accountFixture.requests.length===1');
    expect((await writes())[0].body.accounts).toEqual(['two', 'one']);
    await page.getByRole('button', { name: '2. one', exact: true }).focus();
    await page.keyboard.press('Alt+ArrowUp');
    await page.waitForFunction('window.accountFixture.requests.length===2');
    expect((await writes())[1].body.accounts).toEqual(['one', 'two']);
    await page.getByRole('grid').getByRole('button', { name: '사용량', exact: true }).click();
    // Act only after the table itself reports the sort: a sorted table refuses order gestures.
    await page.waitForFunction(() => document.querySelector('th[data-column="usage"]')?.getAttribute('aria-sort') !== 'none');
    await page.getByRole('button', { name: '1. one', exact: true }).focus(); await page.keyboard.press('Alt+ArrowDown');
    expect(await writes()).toHaveLength(2);
  });
  it('touch body scroll never reorders but a handle drag does, without crossing providers', async () => {
    await open(true);
    const body = await point('one'), target = await point('two');
    await gesture(body, target); expect(await writes()).toEqual([]);
    const from = await point('one', true), to = await point('two', true);
    const other = await page.locator('tr[data-key="claude:other"] [data-account-order]').boundingBox();
    await gesture(from, { x: other!.x + other!.width / 2, y: other!.y + other!.height / 2 });
    expect(await writes()).toEqual([]);
    await gesture(from, to);
    await page.waitForFunction('window.accountFixture.requests.length===1');
    expect((await writes())[0].body.accounts).toEqual(['two', 'one']);
  });

  it.each([{ key: 'one', enabled: true }, { key: 'two', enabled: false }])(
    'touch actions expose and change the saved credit toggle for $key (enabled=$enabled)', async ({ key, enabled }) => {
      await open(true);
      await page.locator(`tr[data-key="codex:${key}"]`).getByRole('button', { name: '동작', exact: true }).click();
      const dialog = page.getByRole('dialog', { name: '동작', exact: true });
      const toggle = dialog.getByRole('button', { name: '한도 뒤 크레딧', exact: true });
      expect(await toggle.getAttribute('aria-pressed')).toBe(String(enabled));
      await toggle.click();
      await page.waitForFunction('window.accountFixture.requests.some(r=>r.path==="/provider/credits")');
      expect(await toggle.getAttribute('aria-pressed')).toBe(String(!enabled));
      expect(await page.evaluate('window.accountFixture.requests.filter(r=>r.path==="/provider/credits").map(r=>r.body)'))
        .toEqual([{ account: key, allow: !enabled }]);
    },
  );
});
