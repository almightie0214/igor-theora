// @vitest-environment node
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import type { TestContext } from 'vitest';
import { mkdir, readFile, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { resolve } from 'node:path';
import { createServer } from 'vite';
import type { ViteDevServer } from 'vite';
import react from '@vitejs/plugin-react';
import { chromium } from 'playwright-core';
import type { Browser, BrowserContext, Page } from 'playwright-core';
import { chromiumExecutable } from '../../../../e2e/chromium';

const root = fileURLToPath(new URL('../../../../', import.meta.url));
const artifacts = resolve(root, 'test-results/chat-turns-markdown');
let server: ViteDevServer | undefined;
let browser: Browser | undefined;
let context: BrowserContext | undefined;
let page: Page | undefined;
let origin = '';
let messages: string[] = [];
let assetRequests: string[] = [];

const html = `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"></head>
<body><div id="root"></div><script type="module">
window.__cspViolations = [];
window.addEventListener('securitypolicyviolation', event => {
  window.__cspViolations.push({ directive: event.effectiveDirective, blockedURI: event.blockedURI });
});
import { mountMarkdownFixture } from '/src/screens/chat/turns/markdown-fixture.tsx';
await mountMarkdownFixture();
</script></body></html>`;

function requirePage(): Page {
  if (!page) throw new Error('Browser page is not initialized');
  return page;
}

async function startSuite() {
  const visualHtml = await readFile(resolve(root, 'public/visual.html'), 'utf8');
  server = await createServer({
    root,
    configFile: false,
    cacheDir: resolve(root, 'test-results/chat-turns-markdown-vite'),
    server: { host: '127.0.0.1', port: 0, watch: null, hmr: false },
    optimizeDeps: { entries: ['src/screens/chat/turns/markdown-fixture.tsx'], include: ['react-dom/client'] },
    plugins: [react(), {
      name: 'chat-turns-markdown-fixture',
      configureServer(vite) {
        vite.middlewares.use('/favicon.ico', (_req, res) => { res.statusCode = 204; res.end(); });
        vite.middlewares.use('/visual', (_req, res) => {
          res.setHeader('Content-Type', 'text/html; charset=utf-8');
          res.end(visualHtml);
        });
        vite.middlewares.use('/markdown-fixture', async (req, res) => {
          res.setHeader('Content-Type', 'text/html');
          res.setHeader('Content-Security-Policy', "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'");
          res.end(await vite.transformIndexHtml(req.url ?? '/markdown-fixture', html));
        });
      },
    }],
  });
  await server.listen();
  origin = server.resolvedUrls!.local[0];
  if (!origin) {
    const m = await import('./markdown-fixture.tsx');
    await m.mountMarkdownFixture();
  }
  browser = await chromium.launch({ executablePath: chromiumExecutable(), headless: true, timeout: 0 });
}

async function openFixture(mode: 'light' | 'dark') {
  if (!browser) throw new Error('Browser was not launched');
  messages = [];
  assetRequests = [];
  context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  context.setDefaultTimeout(0);
  context.setDefaultNavigationTimeout(0);
  await context.tracing.start({ screenshots: true, snapshots: true });
  page = await context.newPage();
  page.on('console', message => { if (message.type() === 'error') messages.push(message.text()); });
  page.on('pageerror', error => messages.push(`pageerror: ${error.message}`));
  page.on('request', request => {
    const url = request.url();
    if (url.includes('fixture-blocked-image') || url.includes('example.invalid')) {
      assetRequests.push(url);
    }
  });
  await page.goto(new URL(`markdown-fixture?theme=${mode}`, origin).href);
  await page.locator('[data-astryx-theme="neutral"] [data-testid="markdown-fixture"] table').waitFor();
}

async function closePage(test: TestContext) {
  const failed = test.task.result?.state === 'fail';
  const name = test.task.id.replace(/[^a-z0-9-]/gi, '-');
  if (failed && page) {
    await mkdir(artifacts, { recursive: true });
    await page.screenshot({ path: resolve(artifacts, `${name}.png`) });
    await writeFile(resolve(artifacts, `${name}.log`), messages.join('\n'));
  }
  await context?.tracing.stop(failed ? { path: resolve(artifacts, `${name}.zip`) } : {});
  await context?.close();
  context = undefined;
  page = undefined;
}

describe('chat markdown browser rendering', () => {
  beforeAll(async () => { await startSuite(); });
  afterEach(async test => { await closePage(test); });
  afterAll(async () => { await browser?.close(); await server?.close(); });

  it.each(['light', 'dark'] as const)('renders Astryx table, Theora code block, sandboxed svg iframe, and Goal link without runtime style injection in %s theme', async mode => {
    await openFixture(mode);
    const current = requirePage();

    const snapshot = await current.evaluate(() => {
      const fixture = document.querySelector('[data-testid="markdown-fixture"]');
      if (!fixture) throw new Error('Missing markdown fixture');
      const table = fixture.querySelector('table');
      const tableWrapper = fixture.querySelector('.astryx-markdown-table');
      const astryxTable = fixture.querySelector('.astryx-table');
      const legacyMarkdown = fixture.querySelectorAll('.surface-markdown, .surface-markdown-table');
      const images = fixture.querySelectorAll('img');
      const code = fixture.querySelector('pre.chat-markdown-code > code');
      const frame = fixture.querySelector<HTMLIFrameElement>('.surface-markdown-visual > iframe');
      const injectedStyles = Array.from(document.head.querySelectorAll('style:not([data-vite-dev-id])'));
      const astryxRuntimeStyles = Array.from(document.head.querySelectorAll('style[data-astryx-highlight-styles], style[data-astryx-scroll-anchoring]'));
      const cspViolations = (window as unknown as { __cspViolations?: unknown[] }).__cspViolations ?? [];
      return {
        hasTable: Boolean(table),
        hasAstryxTableWrapper: Boolean(tableWrapper),
        hasAstryxTable: Boolean(astryxTable),
        tableHeaderButtons: table ? table.querySelectorAll('th button').length : -1,
        legacyCount: legacyMarkdown.length,
        imageCount: images.length,
        codeText: code?.textContent ?? '',
        hasSvgFrame: Boolean(frame),
        svgSandbox: frame?.getAttribute('sandbox') ?? '',
        svgSrcPrefix: frame?.getAttribute('src')?.slice(0, 8) ?? '',
        injectedStyleCount: injectedStyles.length,
        astryxRuntimeStyleCount: astryxRuntimeStyles.length,
        cspViolationCount: cspViolations.length,
      };
    });

    expect(snapshot).toEqual({
      hasTable: true,
      hasAstryxTableWrapper: true,
      hasAstryxTable: true,
      tableHeaderButtons: 0,
      legacyCount: 0,
      imageCount: 0,
      codeText: 'export function selectPackages(changed: string[]) {\n  return changed.length;\n}',
      hasSvgFrame: true,
      svgSandbox: 'allow-scripts',
      svgSrcPrefix: '/visual#',
      injectedStyleCount: 0,
      astryxRuntimeStyleCount: 0,
      cspViolationCount: 0,
    });
    expect(assetRequests).toEqual([]);

    const internalImageLink = current.getByRole('link', { name: '내부 도표', exact: true });
    expect(await internalImageLink.getAttribute('href')).toBe('/fixture-blocked-image.png');
    expect(await internalImageLink.getAttribute('target')).toBeNull();
    const externalImageLink = current.getByRole('link', { name: '외부 도표', exact: true });
    expect(await externalImageLink.getAttribute('href')).toBe('https://example.invalid/fixture-external.png');
    expect(await externalImageLink.getAttribute('target')).toBe('_blank');

    const goalLink = current.getByRole('link', { name: 'Goal G-1', exact: true });
    await goalLink.click();
    expect(await current.getByTestId('opened-goal').textContent()).toBe('A/G-1');
    expect(messages).toEqual([]);
  });
});
