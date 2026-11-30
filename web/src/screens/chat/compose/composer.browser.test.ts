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
import { chromiumExecutable } from '../../../../e2e/chromium';

const root = fileURLToPath(new URL('../../../../', import.meta.url));
const artifacts = resolve(root, 'test-results/chat-composer');
let server: ViteDevServer | undefined;
let browser: Browser | undefined;
let context: BrowserContext | undefined;
let page: Page | undefined;
let origin = '';
let messages: string[] = [];

const fixtureStyle = `body{margin:0;background:var(--bg);color:var(--text)}
.fixture-stage{display:flex;justify-content:center;align-items:stretch;height:100dvh;padding:24px;box-sizing:border-box}
.fixture-chat-pane{width:min(460px,100%);height:100%;box-sizing:border-box}`;

const html = `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><style>${fixtureStyle}</style></head>
<body><div id="root"></div><script type="module">
import { mountComposerFixture } from '/src/screens/chat/compose/composer-fixture.tsx';
await mountComposerFixture();
</script></body></html>`;

function requirePage(): Page {
  if (!page) throw new Error('Browser page is not initialized');
  return page;
}

async function startSuite() {
  server = await createServer({
    root,
    configFile: false,
    cacheDir: resolve(root, 'test-results/chat-composer-vite'),
    server: { host: '127.0.0.1', port: 0, watch: null, hmr: false },
    optimizeDeps: { entries: ['src/screens/chat/compose/composer-fixture.tsx'], include: ['react-dom/client'] },
    plugins: [react(), {
      name: 'chat-composer-fixture',
      configureServer(vite) {
        vite.middlewares.use('/favicon.ico', (_req, res) => { res.statusCode = 204; res.end(); });
        vite.middlewares.use('/composer-fixture', async (req, res) => {
          res.setHeader('Content-Type', 'text/html');
          res.end(await vite.transformIndexHtml(req.url ?? '/composer-fixture', html));
        });
      },
    }],
  });
  await server.listen();
  origin = server.resolvedUrls!.local[0];
  if (!origin) {
    const m = await import('./composer-fixture.tsx');
    await m.mountComposerFixture();
  }
  browser = await chromium.launch({ executablePath: chromiumExecutable(), headless: true, timeout: 0 });
}

async function openFixture(query = '', options: { touch?: boolean } = {}) {
  if (!browser) throw new Error('Browser was not launched');
  messages = [];
  context = await browser.newContext(options.touch
    ? { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true }
    : { viewport: { width: 1440, height: 900 } });
  context.setDefaultTimeout(0);
  context.setDefaultNavigationTimeout(0);
  await context.tracing.start({ screenshots: true, snapshots: true });
  page = await context.newPage();
  page.on('console', message => { if (message.type() === 'error') messages.push(message.text()); });
  page.on('pageerror', error => messages.push(`pageerror: ${error.message}`));
  await page.goto(new URL(`composer-fixture${query ? `?${query}` : ''}`, origin).href);
  await page.getByRole('textbox', { name: '메시지 (32 KiB)', exact: true }).waitFor();
  await page.waitForFunction(() => {
    const el = document.querySelector<HTMLTextAreaElement>('textarea[aria-label="메시지 (32 KiB)"]');
    return Boolean(el && !el.disabled && document.querySelector('.chat-model-trigger'));
  });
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

const forbiddenSelector = '.control-button, .control-textarea, .compose-row, .compose-box, .compose-controls, .chat-context-gauge';

async function countForbiddenInSeat() {
  return requirePage().evaluate(selector => {
    const seat = document.querySelector('.chat-compose-seat');
    if (!seat) throw new Error('Missing .chat-compose-seat');
    return [...seat.querySelectorAll(selector)].filter(node => !node.closest('.chat-model-surface')).length;
  }, forbiddenSelector);
}

async function measureComposerLayout() {
  return requirePage().evaluate(() => {
    const seat = document.querySelector<HTMLElement>('.chat-compose-seat')!;
    const shell = seat.querySelector<HTMLElement>('.astryx-chat-composer')!;
    const textarea = seat.querySelector<HTMLTextAreaElement>('textarea[aria-label="메시지 (32 KiB)"]')!;
    const body = [...shell.children].find(child => child.contains(textarea)) as HTMLElement | undefined;
    if (!body) throw new Error('Missing ChatComposer body');
    const attach = seat.querySelector<HTMLElement>('button[aria-label="파일 첨부"]')!;
    const model = seat.querySelector<HTMLElement>('.chat-model-trigger')!;
    const send = seat.querySelector<HTMLElement>('button[aria-label="보내기 (Ctrl+Enter)"]')!;
    const probe = document.createElement('span');
    shell.append(probe);
    probe.style.backgroundColor = 'var(--accent-fill)';
    const accentFill = getComputedStyle(probe).backgroundColor;
    probe.remove();
    const bodyStyle = getComputedStyle(body), inputStyle = getComputedStyle(textarea), sendStyle = getComputedStyle(send);
    return {
      bodyRadius: [
        bodyStyle.borderTopLeftRadius, bodyStyle.borderTopRightRadius,
        bodyStyle.borderBottomLeftRadius, bodyStyle.borderBottomRightRadius,
      ],
      bodyShadow: bodyStyle.boxShadow,
      textareaRect: textarea.getBoundingClientRect().toJSON(),
      attachRect: attach.getBoundingClientRect().toJSON(),
      modelRect: model.getBoundingClientRect().toJSON(),
      sendRect: send.getBoundingClientRect().toJSON(),
      placeholder: textarea.placeholder,
      resize: inputStyle.resize,
      fontSize: inputStyle.fontSize,
      lineHeight: inputStyle.lineHeight,
      sendBg: sendStyle.backgroundColor,
      sendRadius: parseFloat(sendStyle.borderTopLeftRadius),
      accentFill,
    };
  });
}

async function readContextTone(expectedLabel: string) {
  return requirePage().evaluate(label => {
    const ctx = document.querySelector<HTMLElement>('.chat-context-text')!;
    const dot = ctx.querySelector<HTMLElement>(`[role="img"][aria-label="${label}"]`);
    const textEl = ctx.querySelector<HTMLElement>('.astryx-text')!;
    const probe = document.createElement('span');
    ctx.append(probe);
    probe.style.color = 'var(--color-text-secondary)';
    const secondary = getComputedStyle(probe).color;
    probe.remove();
    return { dotVariant: dot?.getAttribute('data-variant') ?? null, textColor: getComputedStyle(textEl).color, secondary };
  }, expectedLabel);
}

beforeAll(async () => { await startSuite(); });
afterEach(async test => { await closePage(test); });
afterAll(async () => { await browser?.close(); await server?.close(); });

describe('Astryx ChatComposer layout and tokens', () => {

  it.each(['light', 'dark'] as const)('renders Astryx ChatComposer box, full-width textarea, 32x32 accent send button, context text, and zero legacy classes in %s theme', async theme => {
    await openFixture(`theme=${theme}`);
    const current = requirePage();
    await current.getByText('문맥 38%').waitFor();
    const measured = await measureComposerLayout();

    expect(measured.bodyRadius).toEqual(['28px', '28px', '28px', '28px']);
    expect(measured.bodyShadow).not.toBe('none');
    expect(measured.textareaRect.width).toBeGreaterThanOrEqual(400);
    expect(measured.textareaRect.bottom).toBeLessThanOrEqual(measured.attachRect.top);
    expect(measured.textareaRect.bottom).toBeLessThanOrEqual(measured.modelRect.top);
    expect(measured.textareaRect.bottom).toBeLessThanOrEqual(measured.sendRect.top);
    expect(measured.placeholder).toBe('메시지');
    expect(measured.resize).toBe('none');
    expect(measured.fontSize).toBe('14px');
    expect(measured.lineHeight).toBe('20px');
    expect(measured.sendRect.width).toBe(32);
    expect(measured.sendRect.height).toBe(32);
    expect(measured.sendRadius).toBeGreaterThanOrEqual(16);
    expect(measured.sendBg).toBe(measured.accentFill);
    expect(await countForbiddenInSeat()).toBe(0);

    await current.keyboard.press('Tab');
    const focusRing = await current.evaluate(() => {
      const shell = document.querySelector<HTMLElement>('.astryx-chat-composer')!;
      const textarea = shell.querySelector<HTMLTextAreaElement>('textarea')!;
      const body = [...shell.children].find(child => child.contains(textarea)) as HTMLElement;
      return { focused: document.activeElement === textarea, outline: getComputedStyle(body).outlineStyle };
    });
    expect(focusRing.focused).toBe(true);
    expect(focusRing.outline).not.toBe('none');
    expect(messages).toEqual([]);
  });

  it('keeps zero legacy classes with new-chat project picker, attachments in drawer, and shows unmeasured context', async () => {
    await openFixture('kind=new&used=none');
    const current = requirePage();
    await current.getByText('문맥 —').waitFor();
    const projectBtn = current.getByRole('button', { name: /프로젝트 선택/ });
    await projectBtn.waitFor();
    await projectBtn.click();
    await current.getByRole('menu', { name: '프로젝트 선택', exact: true }).waitFor();
    await current.keyboard.press('Escape');

    const png = await current.evaluate(() => {
      const canvas = document.createElement('canvas');
      canvas.width = 4; canvas.height = 4;
      canvas.getContext('2d')!.fillRect(0, 0, 4, 4);
      return canvas.toDataURL('image/png').split(',')[1];
    });
    await current.locator('.chat-compose-seat input[type=file]').setInputFiles([
      { name: 'note.txt', mimeType: 'text/plain', buffer: Buffer.from('hello') },
      { name: 'shot.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64') },
    ]);
    await current.getByRole('button', { name: 'note.txt 제거', exact: true }).waitFor();
    await current.getByRole('button', { name: '사진 보기 · shot.png', exact: true }).waitFor();
    expect(await countForbiddenInSeat()).toBe(0);
    expect(messages).toEqual([]);
  });

  it.each([
    { used: 80000, text: '문맥 80%', variant: 'warning', label: '경고' },
    { used: 92000, text: '문맥 92%', variant: 'error', label: '위험' },
  ])('shows a leading $variant dot for $text while keeping secondary text color', async ({ used, text, variant, label }) => {
    await openFixture(`used=${used}`);
    await requirePage().getByText(text).waitFor();
    const info = await readContextTone(label);
    expect(info.dotVariant).toBe(variant);
    expect(info.textColor).toBe(info.secondary);
    expect(messages).toEqual([]);
  });

  it('keeps the pending-choice placeholder when a decision card is open', async () => {
    await openFixture('pendingChoice=1');
    const placeholder = await requirePage().getByRole('textbox', { name: '메시지 (32 KiB)', exact: true }).getAttribute('placeholder');
    expect(placeholder).toBe('글을 보내면 결정 카드가 닫힙니다');
    expect(messages).toEqual([]);
  });
});

async function inspectTouchDraftFile(name: string, suffix: string) {
  return requirePage().evaluate(({ targetName, targetSuffix }) => {
    const list = document.querySelector<HTMLElement>('.chat-draft-files')!;
    const chips = [...list.querySelectorAll<HTMLElement>('.chat-draft-chip')];
    const chip = chips.find(node => node.querySelector('.chat-draft-name')?.textContent?.includes(targetName));
    if (!chip) throw new Error(`Missing draft chip for ${targetName}`);
    chip.scrollIntoView({ inline: 'start', block: 'nearest' });
    const nameEl = chip.querySelector<HTMLElement>('.chat-draft-name')!;
    const removeBtn = chip.querySelector<HTMLElement>('button')!;
    const textNode = nameEl.firstChild;
    if (!textNode || textNode.nodeType !== Node.TEXT_NODE) throw new Error('Missing filename text node');
    const text = textNode.textContent ?? '';
    const start = text.indexOf(targetSuffix);
    if (start < 0) throw new Error(`Missing suffix ${targetSuffix} in ${text}`);
    const fullRange = document.createRange();
    fullRange.selectNodeContents(nameEl);
    const range = document.createRange();
    range.setStart(textNode, start);
    range.setEnd(textNode, start + targetSuffix.length);
    const suffixRect = range.getBoundingClientRect();
    const listRect = list.getBoundingClientRect();
    const removeRect = removeBtn.getBoundingClientRect();
    const style = getComputedStyle(nameEl);
    return {
      touchMedia: matchMedia('(hover: none), (pointer: coarse)').matches,
      textOverflow: style.textOverflow,
      whiteSpace: style.whiteSpace,
      overflowX: style.overflowX,
      scrollWidth: nameEl.scrollWidth,
      clientWidth: nameEl.clientWidth,
      lineCount: fullRange.getClientRects().length,
      suffixHeight: suffixRect.height,
      suffixWithinList: suffixRect.left >= listRect.left - 1 && suffixRect.right <= listRect.right + 1,
      removeWidth: removeRect.width,
      removeHeight: removeRect.height,
      writes: (window as unknown as { composerFixture: { writes: string[] } }).composerFixture.writes.length,
    };
  }, { targetName: name, targetSuffix: suffix });
}

describe('Astryx ChatComposer phone and touch attachments', () => {
  it('keeps the send button inside the composer box on a 390px phone viewport with new-chat controls', async () => {
    await openFixture('kind=new');
    const current = requirePage();
    await current.setViewportSize({ width: 390, height: 844 });
    const bounds = await current.evaluate(() => {
      const shell = document.querySelector<HTMLElement>('.astryx-chat-composer')!;
      const send = shell.querySelector<HTMLElement>('button[aria-label="보내기 (Ctrl+Enter)"]')!;
      const s = shell.getBoundingClientRect(), b = send.getBoundingClientRect();
      return { shellRight: s.right, sendRight: b.right, sendWidth: b.width };
    });
    expect(bounds.sendWidth).toBe(32);
    expect(bounds.sendRight).toBeLessThanOrEqual(bounds.shellRight + 1);
    expect(messages).toEqual([]);
  });

  it('reads distinguishing tails of long non-photo filenames on touch without removing or sending, while keeping photo viewing and removal', async () => {
    await openFixture('', { touch: true });
    const current = requirePage();
    const prefix = 'shared-design-review-attachment-prefix-2026-12-01-section-details-very-long-segment-a-b-c-d-e-f-g-h-i-j-k-l-';
    const first = `${prefix}variant-alpha.txt`;
    const second = `${prefix}variant-beta.txt`;
    const photo = `${prefix}capture.png`;
    const png = await current.evaluate(() => {
      const canvas = document.createElement('canvas');
      canvas.width = 4; canvas.height = 4;
      canvas.getContext('2d')!.fillRect(0, 0, 4, 4);
      return canvas.toDataURL('image/png').split(',')[1];
    });
    await current.locator('.chat-compose-seat input[type=file]').setInputFiles([
      { name: first, mimeType: 'text/plain', buffer: Buffer.from('alpha') },
      { name: second, mimeType: 'text/plain', buffer: Buffer.from('beta') },
      { name: photo, mimeType: 'image/png', buffer: Buffer.from(png, 'base64') },
    ]);
    await current.getByRole('button', { name: `${second} 제거`, exact: true }).waitFor();

    for (const [name, suffix] of [[first, 'variant-alpha.txt'], [second, 'variant-beta.txt']] as const) {
      const read = await inspectTouchDraftFile(name, suffix);
      expect(read.touchMedia).toBe(true);
      expect(read.textOverflow).not.toBe('ellipsis');
      expect(read.whiteSpace).not.toBe('nowrap');
      expect(read.overflowX).toBe('visible');
      expect(read.scrollWidth).toBeLessThanOrEqual(read.clientWidth + 1);
      expect(read.lineCount).toBeGreaterThan(1);
      expect(read.suffixHeight).toBeGreaterThan(0);
      expect(read.suffixWithinList).toBe(true);
      expect(read.removeWidth).toBeGreaterThanOrEqual(44);
      expect(read.removeHeight).toBeGreaterThanOrEqual(44);
      expect(read.writes).toBe(0);
    }

    const photoBtn = current.getByRole('button', { name: `사진 보기 · ${photo}`, exact: true });
    await photoBtn.scrollIntoViewIfNeeded();
    await photoBtn.click();
    const viewer = current.getByRole('dialog', { name: '사진 보기', exact: true });
    await viewer.waitFor();
    await viewer.getByRole('button', { name: '닫기', exact: true }).click();
    await viewer.waitFor({ state: 'detached' });

    const removeFirst = current.getByRole('button', { name: `${first} 제거`, exact: true });
    await removeFirst.scrollIntoViewIfNeeded();
    await removeFirst.click();
    await removeFirst.waitFor({ state: 'detached' });
    await current.getByRole('button', { name: `${second} 제거`, exact: true }).waitFor();
    expect(await countForbiddenInSeat()).toBe(0);
    expect(messages).toEqual([]);
  });
});
