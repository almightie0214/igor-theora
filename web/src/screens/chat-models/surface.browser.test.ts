// @vitest-environment node
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest';
import type { TestContext } from 'vitest';
import { mkdir, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { resolve } from 'node:path';
import { createServer } from 'vite';
import type { ViteDevServer } from 'vite';
import react from '@vitejs/plugin-react';
import { chromium } from 'playwright-core';
import type { Browser, BrowserContext, BrowserServer, Page } from 'playwright-core';
import { chromiumExecutable } from '../../../e2e/chromium';

const root = fileURLToPath(new URL('../../../', import.meta.url));
const artifacts = resolve(root, 'test-results/chat-models');
// Playwright's browser.close() waits 30s before force-killing a stalled browser process tree.
// Escalate to BrowserServer.kill() after a shorter grace period while still awaiting full cleanup
// and allowing Windows taskkill/profile teardown headroom under heavy parallel test load.
const browserGraceCloseMs = 5_000;
let server: ViteDevServer | undefined;
let browserServer: BrowserServer | undefined;
let browser: Browser | undefined;
let context: BrowserContext | undefined;
let page: Page | undefined;
let tracing = false;
let origin = '', consoleMessages: string[] = [];

function requirePage(): Page {
  if (!page) throw new Error('Browser page is not initialized');
  return page;
}

async function runCleanup(steps: Array<() => Promise<void>>) {
  const errors: unknown[] = [];
  for (const step of steps) {
    try { await step(); } catch (error) { errors.push(error); }
  }
  if (errors.length === 1) throw errors[0];
  if (errors.length > 1) throw new AggregateError(errors, 'Browser test cleanup failed');
}

async function closeBrowserServer(target: BrowserServer) {
  let escalated = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const closing = target.close();
  const settled = closing.catch(() => undefined);
  try {
    await Promise.race([
      settled,
      new Promise<void>(resolve => {
        timer = setTimeout(() => { escalated = true; resolve(); }, browserGraceCloseMs);
      }),
    ]);
  } finally {
    if (timer) clearTimeout(timer);
  }
  await runCleanup([
    ...(escalated ? [async () => { await target.kill(); }] : []),
    async () => { await closing; },
  ]);
}

async function closeSuite() {
  const currentContext = context;
  const currentServer = server;
  const currentBrowser = browser;
  const currentBrowserServer = browserServer;
  const wasTracing = tracing;
  context = undefined;
  page = undefined;
  tracing = false;
  server = undefined;
  browser = undefined;
  browserServer = undefined;
  const steps: Array<() => Promise<void>> = [];
  if (currentContext && wasTracing) steps.push(async () => { await currentContext.tracing.stop({}); });
  if (currentContext) steps.push(async () => { await currentContext.close(); });
  if (currentServer) steps.push(async () => { await currentServer.close(); });
  if (currentBrowser) steps.push(async () => { await currentBrowser.close(); });
  if (currentBrowserServer) steps.push(async () => { await closeBrowserServer(currentBrowserServer); });
  await runCleanup(steps);
}

const style = `body{margin:0;background:var(--bg);color:var(--text);font:13px system-ui}
.console-shell{height:100dvh;display:flex;flex-direction:column}.fixture-conversation{position:relative;flex:1;min-height:0;margin:40px 16px 0}
.fixture-compose{position:absolute;bottom:0;left:20px;right:20px;border:1px solid var(--line-strong);padding:8px;display:flex;align-items:end;gap:8px;box-sizing:border-box;overflow:auto}
textarea{flex:1;min-width:0}.shell-bottom-nav{height:56px;flex:none}`;
const html = `<html><head><meta name="viewport" content="width=device-width,initial-scale=1"><style>${style}</style></head>
<body><div id="root"></div><script type="module">
import { mountModelSurfaceFixture } from '/src/screens/chat-models/surface-fixture.tsx';
await mountModelSurfaceFixture();
</script></body></html>`;

async function startSuite() {
  try {
    server = await createServer({
      root,
      configFile: false,
      cacheDir: resolve(root, 'test-results/model-vite'),
      server: { host: '127.0.0.1', port: 0, watch: null, hmr: false },
      optimizeDeps: { entries: ['src/screens/chat-models/surface-fixture.tsx'], include: ['react-dom/client'] },
      plugins: [react(), {
        name: 'model-continuity-fixture',
        configureServer(vite) {
          vite.middlewares.use('/favicon.ico', (_req, res) => { res.statusCode = 204; res.end(); });
          vite.middlewares.use('/model-fixture', async (_req, res) => {
            res.setHeader('Content-Type', 'text/html');
            res.end(await vite.transformIndexHtml('/model-fixture', html));
          });
        },
      }],
    });
    await server.listen();
    origin = server.resolvedUrls!.local[0];
    if (!origin) { const m = await import('./surface-fixture.tsx'); await m.mountModelSurfaceFixture(); }
    browserServer = await chromium.launchServer({ executablePath: chromiumExecutable(), headless: true, host: '127.0.0.1', timeout: 0 });
    browser = await chromium.connect(browserServer.wsEndpoint(), { timeout: 0 });
  } catch (error) {
    try { await closeSuite(); } catch (cleanupError) {
      throw new AggregateError([error, cleanupError], 'Browser suite setup and cleanup failed');
    }
    throw error;
  }
}
async function openPage() {
  if (!browser) throw new Error('Browser was not launched');
  consoleMessages = [];
  context = undefined;
  page = undefined;
  tracing = false;
  context = await browser.newContext({ viewport: { width: 1200, height: 900 } });
  context.setDefaultTimeout(0);
  context.setDefaultNavigationTimeout(0);
  await context.tracing.start({ screenshots: true, snapshots: true });
  tracing = true;
  page = await context.newPage();
  page.on('console', message => consoleMessages.push(`${message.type()}: ${message.text()}`));
  page.on('pageerror', error => consoleMessages.push(`pageerror: ${error.message}`));
  await page.goto(new URL('model-fixture', origin).href);
  await page.locator('.chat-model-trigger').click();
  await page.locator('.chat-model-name-trigger').click();
  await page.getByRole('option', { name: 'codex / model-79', exact: true }).waitFor();
}
async function closePage(test: TestContext) {
  const failed = test.task.result?.state === 'fail';
  const name = test.task.id.replace(/[^a-z0-9-]/gi, '-');
  const currentContext = context;
  const currentPage = page;
  const wasTracing = tracing;
  context = undefined;
  page = undefined;
  tracing = false;
  const steps: Array<() => Promise<void>> = [];
  if (failed) {
    steps.push(async () => { await mkdir(artifacts, { recursive: true }); });
    if (currentPage) steps.push(async () => { await currentPage.screenshot({ path: resolve(artifacts, `${name}.png`) }); });
    steps.push(async () => { await writeFile(resolve(artifacts, `${name}.log`), consoleMessages.join('\n')); });
  }
  if (currentContext && wasTracing) {
    steps.push(async () => { await currentContext.tracing.stop(failed ? { path: resolve(artifacts, `${name}.zip`) } : {}); });
  }
  if (currentContext) steps.push(async () => { await currentContext.close(); });
  await runCleanup(steps);
}

async function docked(value: boolean) {
  await requirePage().evaluate(touch => {
    (window as unknown as { modelFixture: { mode: (value: boolean) => void } }).modelFixture.mode(touch);
  }, value);
}
function readableMode(touch: boolean) {
  const surface = document.querySelector<HTMLElement>('.chat-model-surface');
  if (!surface) return false;
  const pc = !touch && !matchMedia('(width < 689px)').matches;
  if (surface.hasAttribute('data-docked') !== touch || surface.hasAttribute('data-pc') !== pc) return false;
  const rows = [...surface.querySelectorAll<HTMLElement>('[role=option]')];
  const scrollOwner = () => {
    let owner = rows[0]?.parentElement;
    while (owner) {
      if (['auto', 'scroll'].includes(getComputedStyle(owner).overflowY) && owner.scrollHeight > owner.clientHeight) return owner;
      owner = owner.parentElement;
    }
    return null;
  };
  const owner = scrollOwner();
  if (!owner) return false;
  const viewport = owner.getBoundingClientRect();
  const row = rows.find(node => {
    const rect = node.getBoundingClientRect();
    if (rect.top < viewport.top || rect.bottom > viewport.bottom) return false;
    const x = rect.x + rect.width / 2;
    return node.contains(document.elementFromPoint(x, rect.top + 1))
      && node.contains(document.elementFromPoint(x, rect.bottom - 1));
  });
  const header = row?.closest('[role=group]')?.querySelector<HTMLElement>('.chat-model-provider');
  if (!row || !header) return false;
  return { owner, id: row.getAttribute('aria-label'), offset: row.getBoundingClientRect().top - header.getBoundingClientRect().bottom };
}
async function reading(scroll?: number, touch = false) {
  const page = requirePage();
  const ready = await page.waitForFunction(readableMode, touch);
  try {
    if (scroll !== undefined) await ready.evaluate((state, top) => {
      if (!state || !state.owner.isConnected) throw new Error('Ready model scroll owner was detached');
      state.owner.scrollTop = top;
    }, scroll);
  } finally { await ready.dispose(); }
  const observed = await page.waitForFunction(readableMode, touch);
  try {
    return await observed.evaluate(state => {
      if (!state) throw new Error('No readable model row after surface preparation');
      return { id: state.id, offset: state.offset };
    });
  } finally { await observed.dispose(); }
}

async function expectNoSideEffects() {
  const errors = consoleMessages.filter(message => message.startsWith('pageerror:') || message.startsWith('error:'));
  expect(errors).toEqual([]);
  expect(await requirePage().evaluate(() => (window as unknown as { modelFixture: { requests: unknown[] } }).modelFixture.requests.length)).toBe(0);
}

describe('model surface', () => {
  beforeAll(async () => { await startSuite(); });
  beforeEach(async () => { await openPage(); });
  afterEach(async test => { await closePage(test); });
  afterAll(async () => { await closeSuite(); });

  it.each([1200, 550])('overflow 목록의 정밀 포인터 %s → 터치 → 정밀 포인터 읽기 위치를 양방향 인계한다', async width => {
    const page = requirePage();
    await page.setViewportSize({ width, height: 900 });
    const before = await reading(600);
    expect(before.id).not.toBe('codex / Beta');
    await docked(true);
    const touch = await reading(undefined, true);
    expect(touch.id).toBe(before.id);
    expect(Math.abs(touch.offset - before.offset)).toBeLessThan(1);
    const next = await reading(1050, true);
    await docked(false);
    const after = await reading();
    expect(after.id).toBe(next.id);
    expect(Math.abs(after.offset - next.offset)).toBeLessThan(1);
    expect(await page.getByRole('textbox', { name: '작성' }).inputValue()).toBe('미전송 초안');
    await expectNoSideEffects();
  });

  it.each(['range', 'fast'])('능력 조회 실패가 포커스된 %s를 제거해도 실제 브라우저 포커스를 모델명으로 인계한다', async control => {
    const page = requirePage();
    const focused = control === 'range' ? page.getByRole('slider') : page.locator('.chat-model-fast');
    await focused.focus();
    await page.evaluate(() => {
      (window as unknown as { modelFixture: { capability: (levels: string[], failure: string) => void } }).modelFixture.capability([], 'status');
    });
    await focused.waitFor({ state: 'detached' });
    expect(await page.locator('.chat-model-name-trigger').evaluate(node => node === document.activeElement)).toBe(true);
    await page.keyboard.press('Escape');
    await page.waitForFunction(() => document.activeElement?.classList.contains('chat-model-trigger'));
    await expectNoSideEffects();
  });
});
