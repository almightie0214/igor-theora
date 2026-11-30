// @vitest-environment node
import { afterAll, beforeAll, expect, it } from 'vitest';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import type { ViteDevServer } from 'vite';
import react from '@vitejs/plugin-react';
import { chromium } from 'playwright-core';
import type { Browser } from 'playwright-core';
import { chromiumExecutable } from '../../../../e2e/chromium';
import fixtureURL from './choice-fixture.tsx?url';

let server: ViteDevServer;
let browser: Browser;
beforeAll(async () => {
  server = await createServer({ root: fileURLToPath(new URL('../../../../', import.meta.url)), configFile: false,
    cacheDir: 'test-results/choice-vite', server: { host: '127.0.0.1', port: 0, watch: null, hmr: false },
    optimizeDeps: { entries: ['src/screens/chat/choice/choice-fixture.tsx'], include: ['react-dom/client'] },
    plugins: [react(), { name: 'choice-fixture', configureServer(vite) {
      vite.middlewares.use('/choice-fixture', async (_req, res) => {
        res.setHeader('Content-Type', 'text/html; charset=utf-8');
        res.end(await vite.transformIndexHtml('/choice-fixture', `<!doctype html><div id="root"></div><script type="module">
          import { mountChoiceFixture } from '${fixtureURL}'; mountChoiceFixture();</script>`));
      });
    } }],
  });
  await server.listen();
  browser = await chromium.launch({ executablePath: chromiumExecutable(), timeout: 0 });
});
afterAll(async () => { await browser?.close(); await server?.close(); });

it('renders one Astryx decision card and moves the focused note with its selection', async () => {
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  page.setDefaultTimeout(0);
  page.setDefaultNavigationTimeout(0);
  await page.goto(new URL('choice-fixture', server.resolvedUrls!.local[0]).href);
  const card = page.getByRole('region', { name: '결정 질문' });
  await card.waitFor();
  expect(await card.evaluate(el => el.matches('[data-astryx-theme="neutral"] .astryx-card'))).toBe(true);
  expect(await card.locator('.astryx-card').count()).toBe(0);
  for (const [variant, label] of [['warning', '결정 카드'], ['info', '추천']]) {
    const badge = card.locator(`.astryx-badge[data-variant="${variant}"]`);
    expect(await badge.innerText()).toBe(label);
    expect(await badge.isVisible()).toBe(true);
  }
  expect(await card.getByRole('radio').count()).toBe(3);
  const note = card.getByRole('textbox', { name: '덧붙이기 (선택)' });
  expect(await note.count()).toBe(0);
  await card.getByRole('radio', { name: '첫 방식' }).check();
  const original = await note.elementHandle();
  expect(await note.evaluate(el => el.closest('[data-choice-option]')?.getAttribute('data-choice-option'))).toBe('a');
  const height = await note.evaluate(el => el.clientHeight);
  const text = '쓰던 메모\n다음 줄';
  await note.fill(text);
  expect(await note.evaluate(el => el.clientHeight)).toBeGreaterThan(height);
  await note.evaluate((el: HTMLTextAreaElement) => el.setSelectionRange(1, 4, 'backward'));
  await card.locator('[data-choice-option="b"]').click();
  expect(await note.evaluate((el: HTMLTextAreaElement, before) => ({ same: el === before,
    row: el.closest('[data-choice-option]')?.getAttribute('data-choice-option'), focused: el === document.activeElement,
    value: el.value, selection: [el.selectionStart, el.selectionEnd, el.selectionDirection],
  }), original)).toEqual({ same: true, row: 'b', focused: true, value: text, selection: [1, 4, 'backward'] });
  await card.getByRole('button', { name: '다음 질문 (Ctrl+Enter)' }).click();
  await card.getByRole('radio', { name: '지금' }).check();
  const send = card.getByRole('button', { name: '선택 보내기 (Ctrl+Enter)' });
  expect(await send.evaluate(el => el.matches('.astryx-button[data-variant="primary"]') && getComputedStyle(el).backgroundColor !== 'rgba(0, 0, 0, 0)')).toBe(true);
  const close = card.getByRole('button', { name: '결정 카드 닫기' });
  expect(await close.evaluate(el => getComputedStyle(el).backgroundColor)).toBe('rgba(0, 0, 0, 0)');
  expect(await card.locator('.control-button, .chat-choice-radio, .chat-choice-note, .chat-choice-close').count()).toBe(0);
});
