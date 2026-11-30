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
import { chromiumExecutable } from '../../../e2e/chromium';

const root = fileURLToPath(new URL('../../../', import.meta.url));
const artifacts = resolve(root, 'test-results/side-rows');
let server: ViteDevServer;
let browser: Browser;
let origin = '';
let activePage: Page | null = null;
let messages: string[] = [];

const html = `<html><head><meta name="viewport" content="width=device-width,initial-scale=1"></head><body><div id="root"></div><script type="module">
import { mountSideRowsFixture } from '/src/screens/workspace/side-rows-fixture.tsx';
await mountSideRowsFixture();
</script></body></html>`;

const legacyClasses = [
  '.workspace-group',
  '.workspace-choice',
  '.workspace-more',
  '.workspace-history',
  '.workspace-project-toggle',
  '.workspace-project-link',
  '.workspace-id',
  '.control-button',
];

async function startSuite() {
  server = await createServer({
    root,
    configFile: false,
    cacheDir: resolve(root, 'test-results/side-rows-vite'),
    server: { host: '127.0.0.1', port: 0 },
    plugins: [
      react(),
      {
        name: 'side-rows-fixture',
        configureServer(vite) {
          vite.middlewares.use('/favicon.ico', (_req, res) => { res.statusCode = 204; res.end(); });
          vite.middlewares.use('/side-rows-fixture', async (_req, res) => {
            res.setHeader('Content-Type', 'text/html');
            res.end(await vite.transformIndexHtml('/side-rows-fixture', html));
          });
        },
      },
    ],
  });
  await server.listen();
  origin = server.resolvedUrls!.local[0];
  if (!origin) {
    const mod = await import('./side-rows-fixture.tsx');
    await mod.mountSideRowsFixture();
  }
  browser = await chromium.launch({ executablePath: chromiumExecutable(), headless: true, timeout: 0 });
}

async function openContext(hasTouch: boolean): Promise<{ context: BrowserContext; page: Page }> {
  messages = [];
  const context = await browser.newContext({
    viewport: hasTouch ? { width: 390, height: 844 } : { width: 1440, height: 900 },
    hasTouch,
    isMobile: hasTouch,
  });
  context.setDefaultTimeout(0);
  context.setDefaultNavigationTimeout(0);
  const page = await context.newPage();
  activePage = page;
  page.on('console', message => messages.push(`${message.type()}: ${message.text()}`));
  page.on('pageerror', error => messages.push(`pageerror: ${error.message}`));
  await page.goto(new URL('side-rows-fixture', origin).href);
  await page.getByRole('region', { name: 'Goal 목록', exact: true }).getByRole('link', { name: /실행 중 Goal/ }).waitFor();
  return { context, page };
}

async function saveFailure(test: TestContext) {
  if (test.task.result?.state !== 'fail' || !activePage) return;
  const name = test.task.id.replace(/[^a-z0-9-]/gi, '-');
  await mkdir(artifacts, { recursive: true });
  await activePage.screenshot({ path: resolve(artifacts, `${name}.png`) });
  await writeFile(resolve(artifacts, `${name}.log`), messages.join('\n'));
}

async function stopSuite() {
  await browser?.close();
  await server?.close();
}

function measureDesktopMetrics(rootEl: HTMLElement, classes: string[]) {
  const rootStyle = getComputedStyle(document.documentElement);
  const bodyColor = getComputedStyle(document.body).color;
  const probe = document.createElement('span');
  probe.style.color = 'var(--text-sub)';
  rootEl.append(probe);
  const subColor = getComputedStyle(probe).color;
  probe.remove();

  const selectedRow = rootEl.querySelector<HTMLElement>('a[aria-current="page"]')!;
  const unselectedRow = [...rootEl.querySelectorAll<HTMLElement>('a[href^="/goal/"]')]
    .find(node => !node.hasAttribute('aria-current'))!;
  const projectRow = rootEl.querySelector<HTMLElement>('[data-reorder-box="projects"][data-reorder-item="A"]')!;
  const sectionTitle = rootEl.querySelector<HTMLElement>('[role="group"] > div > span > span')!;
  const sectionHeader = sectionTitle.closest<HTMLElement>('[role="group"] > div')!;
  const runningDot = selectedRow.querySelector<HTMLElement>('[role="img"][aria-label="실행 중"]')!;
  const unknownDot = rootEl.querySelector<HTMLElement>('[role="img"][aria-label="미확인"]')!;

  const selectedStyle = getComputedStyle(selectedRow);
  const unselectedStyle = getComputedStyle(unselectedRow);
  const titleStyle = getComputedStyle(sectionTitle);
  const headerStyle = getComputedStyle(sectionHeader);
  const runningStyle = getComputedStyle(runningDot);
  const unknownStyle = getComputedStyle(unknownDot);
  const legacyCounts = Object.fromEntries(classes.map(sel => [sel, rootEl.querySelectorAll(sel).length]));

  return {
    bodyColor,
    subColor,
    rootFontSize: Number.parseFloat(rootStyle.fontSize),
    goalHeight: unselectedRow.getBoundingClientRect().height,
    goalFontSize: Number.parseFloat(unselectedStyle.fontSize),
    goalColor: unselectedStyle.color,
    goalBorderBottomWidth: Number.parseFloat(unselectedStyle.borderBottomWidth),
    selectedFontWeight: Number.parseFloat(selectedStyle.fontWeight),
    unselectedFontWeight: Number.parseFloat(unselectedStyle.fontWeight),
    sectionTitleSize: Number.parseFloat(titleStyle.fontSize),
    sectionTitleWeight: Number.parseFloat(titleStyle.fontWeight),
    sectionTitleColor: titleStyle.color,
    sectionHeaderBg: headerStyle.backgroundColor,
    projectHeight: projectRow.getBoundingClientRect().height,
    runningAnimationName: runningStyle.animationName,
    runningIterationCount: runningStyle.animationIterationCount,
    unknownBg: unknownStyle.backgroundColor,
    unknownBorderWidth: Number.parseFloat(unknownStyle.borderTopWidth),
    unknownBorderColor: unknownStyle.borderTopColor,
    unknownSize: [unknownDot.getBoundingClientRect().width, unknownDot.getBoundingClientRect().height],
    legacyCounts,
  };
}

describe('GoalList Astryx SideNav rows', () => {
  beforeAll(async () => { await startSuite(); });
  afterEach(async test => { await saveFailure(test); });
  afterAll(async () => { await stopSuite(); });

  it('measures desktop Goal rows, section titles, project rows, dots, and zero legacy classes at 1440x900', async () => {
    const { context, page } = await openContext(false);
    try {
      const region = page.getByRole('region', { name: 'Goal 목록', exact: true });
      const metrics = await region.evaluate(measureDesktopMetrics, legacyClasses);

      expect(metrics.goalHeight).toBeCloseTo(28, 0);
      expect(metrics.goalFontSize).toBeCloseTo(14, 0);
      expect(metrics.goalColor).toBe(metrics.bodyColor);
      expect(metrics.goalBorderBottomWidth).toBe(0);
      expect(metrics.selectedFontWeight).toBe(500);
      expect(metrics.selectedFontWeight).toBeGreaterThan(metrics.unselectedFontWeight);
      expect(metrics.sectionTitleSize).toBeCloseTo(12, 0);
      expect(metrics.sectionTitleWeight).toBe(600);
      expect(metrics.sectionTitleColor).toBe(metrics.subColor);
      expect(metrics.sectionHeaderBg).toBe('rgba(0, 0, 0, 0)');
      expect(metrics.projectHeight).toBeCloseTo(32, 0);
      expect(metrics.runningAnimationName).not.toBe('none');
      expect(metrics.runningIterationCount).toBe('infinite');
      expect(metrics.unknownBg).toBe('rgba(0, 0, 0, 0)');
      expect(metrics.unknownBorderWidth).toBeGreaterThan(0);
      expect(metrics.unknownBorderColor).toBe(metrics.subColor);
      expect(metrics.unknownSize).toEqual([8, 8]);
      for (const [selector, count] of Object.entries(metrics.legacyCounts)) {
        expect(count, `${selector} count`).toBe(0);
      }
      expect(messages.filter(message => /^(error|pageerror):/.test(message))).toEqual([]);
    } finally {
      await context.close();
      activePage = null;
    }
  });

  it('measures 44x44 reorder handles in hasTouch layout', async () => {
    const { context, page } = await openContext(true);
    try {
      expect(await page.evaluate(() => matchMedia('(hover: none), (pointer: coarse)').matches)).toBe(true);
      const region = page.getByRole('region', { name: 'Goal 목록', exact: true });
      const goalHandle = region.locator('[data-reorder-handle-box="goals:A"][data-reorder-handle-item="G-3"]');
      const projectHandle = region.locator('[data-reorder-handle-box="projects"][data-reorder-handle-item="A"]');
      await goalHandle.waitFor();
      const goalBox = (await goalHandle.boundingBox())!;
      const projectBox = (await projectHandle.boundingBox())!;
      expect(goalBox.width).toBeGreaterThanOrEqual(44);
      expect(goalBox.height).toBeGreaterThanOrEqual(44);
      expect(projectBox.width).toBeGreaterThanOrEqual(44);
      expect(projectBox.height).toBeGreaterThanOrEqual(44);
      expect(messages.filter(message => /^(error|pageerror):/.test(message))).toEqual([]);
    } finally {
      await context.close();
      activePage = null;
    }
  });
});
