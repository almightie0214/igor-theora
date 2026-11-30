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
import type { Browser, BrowserContext, Page } from 'playwright-core';
import { chromiumExecutable } from '../../e2e/chromium';

const root = fileURLToPath(new URL('../../', import.meta.url));
const artifacts = resolve(root, 'test-results/styles-links');
let server: ViteDevServer | undefined;
let browser: Browser | undefined;
let context: BrowserContext | undefined;
let page: Page | undefined;
let origin = '';
let messages: string[] = [];

const fixtureStyle = `.fixture-links { display: flex; flex-direction: column; align-items: flex-start; gap: 16px; padding: 24px; }
.fixture-custom-link { color: var(--text-sub); }`;

const html = `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><style>${fixtureStyle}</style></head>
<body><div id="root"></div><script type="module">
import { mountLinksFixture } from '/src/styles/links-fixture.tsx';
await mountLinksFixture();
</script></body></html>`;

function requirePage(): Page {
  if (!page) throw new Error('Browser page is not initialized');
  return page;
}

function parseRgb(raw: string): [number, number, number] {
  const match = /^rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)/.exec(raw.trim());
  if (!match) throw new Error(`Expected rgb() color, got ${JSON.stringify(raw)}`);
  return [Number(match[1]) / 255, Number(match[2]) / 255, Number(match[3]) / 255];
}

function luminance([r, g, b]: [number, number, number]): number {
  const channel = (v: number) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
  return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
}

function contrastRatio(a: string, b: string): number {
  const x = luminance(parseRgb(a));
  const y = luminance(parseRgb(b));
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

async function startSuite() {
  server = await createServer({
    root,
    configFile: false,
    cacheDir: resolve(root, 'test-results/styles-links-vite'),
    server: { host: '127.0.0.1', port: 0, watch: null, hmr: false },
    optimizeDeps: { entries: ['src/styles/links-fixture.tsx'], include: ['react-dom/client'] },
    plugins: [react(), {
      name: 'styles-links-fixture',
      configureServer(vite) {
        vite.middlewares.use('/favicon.ico', (_req, res) => { res.statusCode = 204; res.end(); });
        vite.middlewares.use('/links-fixture', async (req, res) => {
          res.setHeader('Content-Type', 'text/html');
          res.end(await vite.transformIndexHtml(req.url ?? '/links-fixture', html));
        });
      },
    }],
  });
  await server.listen();
  origin = server.resolvedUrls!.local[0];
  if (!origin) {
    const m = await import('./links-fixture.tsx');
    await m.mountLinksFixture();
  }
  browser = await chromium.launch({ executablePath: chromiumExecutable(), headless: true, timeout: 0 });
}

async function openFixture(mode: 'light' | 'dark') {
  if (!browser) throw new Error('Browser was not launched');
  messages = [];
  context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  context.setDefaultTimeout(0);
  context.setDefaultNavigationTimeout(0);
  await context.tracing.start({ screenshots: true, snapshots: true });
  page = await context.newPage();
  page.on('console', message => { if (message.type() === 'error') messages.push(message.text()); });
  page.on('pageerror', error => messages.push(`pageerror: ${error.message}`));
  await page.goto(new URL(`links-fixture?theme=${mode}`, origin).href);
  await page.locator('[data-astryx-theme="neutral"] [data-testid="bare-link"]').waitFor();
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

async function readResolvedTokens() {
  return requirePage().evaluate(() => {
    const wrapper = document.querySelector('[data-astryx-theme="neutral"]');
    if (!wrapper) throw new Error('Missing neutral Theme wrapper');
    const probe = document.createElement('span');
    wrapper.append(probe);
    try {
      const readColor = (expr: string) => {
        probe.style.color = expr;
        return getComputedStyle(probe).color;
      };
      return {
        accentText: readColor('var(--accent-text)'),
        textPrimary: readColor('var(--text)'),
        textSub: readColor('var(--text-sub)'),
        bg: getComputedStyle(document.body).backgroundColor,
      };
    } finally {
      probe.remove();
    }
  });
}

async function readLinkStyle(testId: string) {
  return requirePage().getByTestId(testId).evaluate(node => {
    const style = getComputedStyle(node);
    return { color: style.color, decoration: style.textDecorationLine };
  });
}

describe('base link styles', () => {
  beforeAll(async () => { await startSuite(); });
  afterEach(async test => { await closePage(test); });
  afterAll(async () => { await browser?.close(); await server?.close(); });

  it.each(['light', 'dark'] as const)('styles bare and markdown links in %s theme without overriding classed or Astryx links', async mode => {
    await openFixture(mode);
    const current = requirePage();
    const tokens = await readResolvedTokens();

    for (const id of ['bare-link', 'markdown-link']) {
      await current.mouse.move(0, 0);
      const idle = await readLinkStyle(id);
      expect(idle.color, `${mode} ${id} color`).toBe(tokens.accentText);
      expect(idle.decoration, `${mode} ${id} idle decoration`).toBe('none');
      await current.getByTestId(id).hover();
      const hovered = await readLinkStyle(id);
      expect(hovered.decoration, `${mode} ${id} hover decoration`).toBe('underline');
    }

    await current.mouse.move(0, 0);
    const classed = await readLinkStyle('classed-link');
    expect(classed.color).toBe(tokens.textSub);
    expect(classed.color).not.toBe(tokens.accentText);

    const astryxButton = await readLinkStyle('astryx-link-button');
    expect(astryxButton.color).toBe(tokens.textPrimary);
    expect(astryxButton.decoration).toBe('none');
    await current.getByTestId('astryx-link-button').hover();
    expect((await readLinkStyle('astryx-link-button')).decoration).toBe('none');

    if (mode === 'dark') {
      expect(contrastRatio(tokens.accentText, tokens.bg)).toBeGreaterThanOrEqual(4.5);
    }
    expect(messages).toEqual([]);
  });
});
