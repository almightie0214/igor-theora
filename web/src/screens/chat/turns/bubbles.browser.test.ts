// @vitest-environment node
import { afterAll, beforeAll, expect, it } from 'vitest';
import { fileURLToPath } from 'node:url';
import { resolve } from 'node:path';
import { createServer } from 'vite';
import type { ViteDevServer } from 'vite';
import react from '@vitejs/plugin-react';
import { chromium } from 'playwright-core';
import type { Browser } from 'playwright-core';
import { chromiumExecutable } from '../../../../e2e/chromium';

import fixtureUrl from './bubbles-fixture.tsx?url';

const root = fileURLToPath(new URL('../../../../', import.meta.url));
let server: ViteDevServer, browser: Browser;
beforeAll(async () => {
  server = await createServer({ root, configFile: false, cacheDir: resolve(root, 'test-results/bubbles-vite'),
    server: { host: '127.0.0.1', port: 0, watch: null, hmr: false },
    optimizeDeps: { entries: [fixtureUrl.replace(/^\//, '')], include: ['react-dom/client'] },
    plugins: [react(), {
      name: 'bubbles-fixture', configureServer(vite) {
        vite.middlewares.use('/fixture', async (_req, res) => {
          res.setHeader('Content-Type', 'text/html');
          res.end(await vite.transformIndexHtml('/fixture', `<!doctype html><html><head></head><body><div id="root"></div>
            <script type="module">import { mountBubbles } from '${fixtureUrl}'; mountBubbles();</script></body></html>`));
        });
      },
    }],
  });
  await server.listen();
  browser = await chromium.launch({ executablePath: chromiumExecutable(), timeout: 0 });
});
afterAll(async () => { await browser?.close(); await server?.close(); });

it('draws saved, local and streaming messages with the neutral theme', async () => {
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  page.setDefaultTimeout(0);
  await page.route('**/api/assistant/avatar?*', route => route.fulfill({ contentType: 'image/svg+xml', body: '<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" />' }));
  await page.goto(new URL('fixture', server.resolvedUrls!.local[0]).href);
  const list = page.locator('[data-astryx-theme="neutral"]').getByRole('region', { name: '내용' });
  await list.getByRole('log').waitFor();
  expect(await list.locator('.chat-bubble, .chat-message, .chat-answer, .chat-avatar, .chat-user-row').count()).toBe(0);
  const mine = list.locator('.astryx-chat-message-bubble[data-sender="user"]');
  expect(await mine.allTextContents()).toEqual(['내 글', '로컬 글']);
  for (const bubble of await mine.all()) {
    const result = await bubble.evaluate(el => {
      const parent = el.closest('[data-message], [data-local]')!;
      const probe = document.createElement('span');
      probe.style.backgroundColor = 'var(--p-chat-message-bg)';
      parent.append(probe);
      const style = getComputedStyle(el), expected = getComputedStyle(probe).backgroundColor;
      probe.style.backgroundColor = 'var(--bg-active)';
      const defaultBg = getComputedStyle(probe).backgroundColor;
      probe.remove();
      return { radius: style.borderRadius, themed: expected === defaultBg && expected === style.backgroundColor && expected !== 'rgba(0, 0, 0, 0)',
        rightAligned: Math.abs(parent.getBoundingClientRect().right - el.getBoundingClientRect().right) < 1,
        body: getComputedStyle(el.querySelector('p')!).fontSize };
    });
    expect(result).toEqual({ radius: '28px', themed: true, rightAligned: true, body: '14px' });
  }
  await list.evaluate(el => (el as HTMLElement).style.setProperty('--p-chat-message-bg', '#abcdef'));
  expect(await mine.evaluateAll(els => els.map(el => getComputedStyle(el).backgroundColor))).toEqual(Array(2).fill('rgb(171, 205, 239)'));
  expect(await list.locator('.astryx-chat-message time').evaluateAll(els => els.map(el => getComputedStyle(el).fontSize))).toEqual(['12px', '12px', '12px']);
  const responses = list.locator('.astryx-chat-message[data-sender="assistant"]');
  expect(await responses.count()).toBe(2);
  for (const [i, response] of (await responses.all()).entries()) {
    const name = response.getByText(i ? 'Theora' : '코리스', { exact: true });
    const avatar = response.locator('.astryx-avatar');
    expect(await avatar.isVisible()).toBe(true);
    expect(await name.evaluate(el => {
      const style = getComputedStyle(el);
      const secondary = document.createElement('span');
      secondary.style.color = 'var(--text-sub)';
      el.append(secondary);
      const matches = style.color === getComputedStyle(secondary).color;
      secondary.remove();
      return [style.fontSize, style.fontWeight, matches];
    })).toEqual(['12px', '600', true]);
    const body = response.getByText(i ? '답 후보' : '설계자 답', { exact: true });
    expect(await body.evaluate(el => getComputedStyle(el).fontSize)).toBe('14px');
    expect((await name.boundingBox())!.y).toBeLessThan((await body.boundingBox())!.y);
    expect(await response.locator('.astryx-chat-message-bubble').evaluate(el => getComputedStyle(el).backgroundColor)).toBe('rgba(0, 0, 0, 0)');
  }
  expect(await responses.first().locator('img').getAttribute('src')).toBe('/api/assistant/avatar?v=sample%20photo');
  expect(await responses.last().locator('.astryx-avatar-fallback').evaluate(el => getComputedStyle(el, '::before').content)).toContain('"T"');
  await page.setViewportSize({ width: 688, height: 900 });
  expect(await responses.first().locator('.astryx-avatar').isVisible()).toBe(false);
  expect(await responses.first().getByText('코리스', { exact: true }).isVisible()).toBe(true);
});
