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
import type { Browser, BrowserContext, Locator, Page } from 'playwright-core';
import { chromiumExecutable } from '../../e2e/chromium';

const root = fileURLToPath(new URL('../../', import.meta.url));
const artifacts = resolve(root, 'test-results/side-head');
let server: ViteDevServer, browser: Browser, context: BrowserContext, page: Page;
let origin = '', messages: string[] = [];

const html = `<html><head><meta name="viewport" content="width=device-width,initial-scale=1"></head><body><div id="root"></div><script type="module">
import { mountSideHeadFixture } from '/src/shell/side-head-fixture.tsx';
await mountSideHeadFixture();
</script></body></html>`;

async function startSuite() {
  server = await createServer({
    root,
    configFile: false,
    cacheDir: resolve(root, 'test-results/side-head-vite'),
    server: { host: '127.0.0.1', port: 0 },
    plugins: [react(), {
      name: 'side-head-fixture',
      configureServer(vite) {
        vite.middlewares.use('/favicon.ico', (_req, res) => { res.statusCode = 204; res.end(); });
        vite.middlewares.use('/side-head-fixture', async (_req, res) => {
          res.setHeader('Content-Type', 'text/html');
          res.end(await vite.transformIndexHtml('/side-head-fixture', html));
        });
      },
    }],
  });
  await server.listen();
  origin = server.resolvedUrls!.local[0];
  if (!origin) {
    const fixture = await import('./side-head-fixture.tsx');
    await fixture.mountSideHeadFixture();
  }
  browser = await chromium.launch({ executablePath: chromiumExecutable(), headless: true, timeout: 0 });
  context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  context.setDefaultTimeout(0);
  context.setDefaultNavigationTimeout(0);
  page = await context.newPage();
  page.on('console', message => messages.push(`${message.type()}: ${message.text()}`));
  page.on('pageerror', error => messages.push(`pageerror: ${error.message}`));
}

async function saveFailure(test: TestContext) {
  if (test.task.result?.state !== 'fail') return;
  const name = test.task.id.replace(/[^a-z0-9-]/gi, '-');
  await mkdir(artifacts, { recursive: true });
  await page.screenshot({ path: resolve(artifacts, `${name}.png`) });
  await writeFile(resolve(artifacts, `${name}.log`), messages.join('\n'));
}

async function stopSuite() {
  await context?.close();
  await browser?.close();
  await server?.close();
}

function measureExpanded(nav: Locator) {
  return nav.evaluate(side => {
    const sideRect = side.getBoundingClientRect();
    const collapseRect = side.querySelector<HTMLElement>('[data-layout-focus="sidebar-toggle"]')!.getBoundingClientRect();
    const newChat = side.querySelector<HTMLElement>('[data-layout-focus="new-goal-chat"]')!;
    const newChatRect = newChat.getBoundingClientRect();
    const topContainer = newChat.closest('.shell-sidebar-actions-stack')!.parentElement!;
    const topStyle = getComputedStyle(topContainer);
    const topInnerWidth = topContainer.getBoundingClientRect().width
      - Number.parseFloat(topStyle.paddingLeft)
      - Number.parseFloat(topStyle.paddingRight);

    const probe = document.createElement('div');
    probe.style.backgroundColor = 'var(--color-neutral)';
    probe.style.color = 'var(--color-text-primary)';
    side.appendChild(probe);
    const secondaryBg = getComputedStyle(probe).backgroundColor;
    const primaryText = getComputedStyle(probe).color;
    probe.style.backgroundColor = 'var(--color-accent)';
    const primaryBg = getComputedStyle(probe).backgroundColor;
    probe.remove();

    const inbox = side.querySelector<HTMLElement>('a[href="/inbox"]')!;
    const task = side.querySelector<HTMLElement>('a[href="/tasks"]')!;
    const taskStyle = getComputedStyle(task);
    const heading = side.querySelector<HTMLElement>('.astryx-side-nav-heading')!;
    const titleLink = heading.querySelector<HTMLElement>('a[data-layout-focus="brand"]')!;
    const subheadingNode = [...heading.querySelectorAll<HTMLElement>('span')]
      .find(node => node.textContent?.trim() === '전체 프로젝트' && node.children.length === 0)!;

    const goalList = side.querySelector('.shell-goal-list');
    const sideMenu = side.querySelector('.shell-side-menu-trigger')?.closest('div');
    const inHeadOrTop = (el: Element) => (!goalList || !goalList.contains(el)) && (!sideMenu || !sideMenu.contains(el));
    const legacyCounts = {
      controlButton: [...side.querySelectorAll('.control-button')].filter(inHeadOrTop).length,
      sidebarProject: side.querySelectorAll('.shell-sidebar-project').length,
      shellBrand: side.querySelectorAll('.shell-brand').length,
    };

    return {
      sideWidth: sideRect.width,
      collapseWidth: collapseRect.width,
      collapseHeight: collapseRect.height,
      newChatWidth: newChatRect.width,
      topInnerWidth,
      newChatBg: getComputedStyle(newChat).backgroundColor,
      secondaryBg,
      primaryBg,
      primaryText,
      inboxHeight: inbox.getBoundingClientRect().height,
      taskHeight: task.getBoundingClientRect().height,
      taskBg: taskStyle.backgroundColor,
      taskColor: taskStyle.color,
      taskWeight: Number(taskStyle.fontWeight),
      titleBottom: titleLink.getBoundingClientRect().bottom,
      subheadingTop: subheadingNode.getBoundingClientRect().top,
      subheadingInsideHeading: heading.contains(subheadingNode),
      legacyCounts,
    };
  });
}

function measureCollapsed(nav: Locator) {
  return nav.evaluate(side => {
    const expandBtn = side.querySelector<HTMLElement>('[data-layout-focus="sidebar-toggle"]')!.getBoundingClientRect();
    const newChatIcon = side.querySelector<HTMLElement>('[data-layout-focus="new-goal-chat"]')!;
    const probe = document.createElement('div');
    probe.style.backgroundColor = 'var(--color-neutral)';
    side.appendChild(probe);
    const secondaryBg = getComputedStyle(probe).backgroundColor;
    probe.remove();

    const items = [...side.querySelectorAll<HTMLElement>('a.astryx-side-nav-item')].map(link => {
      const rect = link.getBoundingClientRect();
      return {
        label: link.getAttribute('aria-label') ?? '',
        width: Math.round(rect.width),
        height: Math.round(rect.height),
      };
    });
    return {
      expandWidth: Math.round(expandBtn.width),
      expandHeight: Math.round(expandBtn.height),
      newChatBg: getComputedStyle(newChatIcon).backgroundColor,
      secondaryBg,
      items,
    };
  });
}

describe('sidebar head, top rows, and collapsed rail measurements', () => {
  beforeAll(async () => { await startSuite(); });
  afterEach(async test => { await saveFailure(test); });
  afterAll(async () => { await stopSuite(); });

  it('matches prototype Astryx dimensions, backgrounds, ordering, and zero legacy classes at 1440x900', async () => {
    messages = [];
    await page.goto(new URL('side-head-fixture', origin).href);
    const nav = page.getByRole('navigation', { name: '탐색' });
    await nav.getByRole('link', { name: 'Task · 실행 2' }).waitFor();

    const expanded = await measureExpanded(nav);
    expect(Math.round(expanded.sideWidth)).toBe(288);
    expect(Math.round(expanded.collapseWidth)).toBe(32);
    expect(Math.round(expanded.collapseHeight)).toBe(32);
    expect(Math.abs(expanded.newChatWidth - expanded.topInnerWidth)).toBeLessThanOrEqual(1);
    expect(Math.round(expanded.newChatWidth)).toBeGreaterThanOrEqual(270);
    expect(Math.round(expanded.newChatWidth)).toBeLessThanOrEqual(272);
    expect(expanded.newChatBg).toBe(expanded.secondaryBg);
    expect(expanded.newChatBg).not.toBe(expanded.primaryBg);
    expect(Math.round(expanded.inboxHeight)).toBe(32);
    expect(Math.round(expanded.taskHeight)).toBe(32);
    expect(expanded.taskBg).toBe(expanded.secondaryBg);
    expect(expanded.taskColor).toBe(expanded.primaryText);
    expect(expanded.taskWeight).toBeGreaterThanOrEqual(500);
    expect(expanded.subheadingInsideHeading).toBe(true);
    expect(expanded.subheadingTop).toBeGreaterThanOrEqual(expanded.titleBottom - 1);
    expect(expanded.legacyCounts).toEqual({ controlButton: 0, sidebarProject: 0, shellBrand: 0 });

    const menuButton = nav.getByRole('button', { name: /^Theora, (?:Open menu|메뉴 열기)$/ });
    await menuButton.click();
    const projectMenu = page.getByRole('menu', { name: 'Theora', exact: true });
    await projectMenu.waitFor({ state: 'visible' });
    expect(await projectMenu.getByRole('menuitem').allInnerTexts()).toEqual(['전체 프로젝트', 'Alpha', 'Beta']);
    await page.keyboard.press('Escape');
    await projectMenu.waitFor({ state: 'hidden' });

    await nav.getByRole('button', { name: '사이드바 접기' }).click();
    await nav.getByRole('button', { name: '사이드바 펼치기' }).waitFor();

    const collapsed = await measureCollapsed(nav);
    expect(collapsed.expandWidth).toBe(32);
    expect(collapsed.expandHeight).toBe(32);
    expect(collapsed.newChatBg).toBe(collapsed.secondaryBg);
    expect(collapsed.items.map(item => item.label)).toEqual([
      '받은편지함 2',
      'Task · 실행 2',
      '답이 필요함 4',
      'Alpha · 진행 1',
      'Beta · 진행 1',
    ]);
    for (const item of collapsed.items) {
      expect([item.width, item.height], item.label).toEqual([32, 32]);
    }
    expect(messages.filter(message => /^(error|pageerror):/.test(message))).toEqual([]);
  });
});
