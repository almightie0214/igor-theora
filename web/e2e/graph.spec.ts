import { expect, test } from './test';
import type { Page } from '@playwright/test';

const isElkAsset = (url: string) => /^elk\.bundled-[^/]+\.js$/.test(new URL(url).pathname.split('/').at(-1) ?? '');
async function appAssetAlias(page: Page) {
  const aliasName = 'index-elk-regression.js';
  const alias = `/assets/${aliasName}`, observed: string[] = [], duplicates: string[] = [];
  let original = '', originalName = '';
  const onRequest = (request: { url(): string }) => {
    const pathname = new URL(request.url()).pathname;
    if (pathname === alias) observed.push(alias);
    if (original && pathname === original) duplicates.push(pathname);
  };
  page.on('request', onRequest);
  const rewriteDoc = async (route: Parameters<Parameters<Page['route']>[1]>[0]) => {
    const response = await route.fetch(), html = await response.text();
    const script = html.match(/src="(\/assets\/(index-[^"]+\.js))"/);
    if (!script) throw new Error('Missing built application entry');
    original = script[1];
    originalName = script[2];
    await route.fulfill({ response, body: html.replaceAll(original, alias) });
  };
  const rewriteJs = async (route: Parameters<Parameters<Page['route']>[1]>[0]) => {
    const pathname = new URL(route.request().url()).pathname;
    const url = pathname === alias ? new URL(original, route.request().url()).href : route.request().url();
    const response = await route.fetch({ url });
    const body = await response.text();
    const rewritten = originalName && body.includes(originalName) ? body.replaceAll(originalName, aliasName) : body;
    // Prevent Chromium from caching alias-rewritten chunks as immutable across alias.stop() into the next page load.
    const headers: Record<string, string> = { ...response.headers(), 'cache-control': 'no-store' };
    delete headers.etag;
    await route.fulfill({ response, headers, body: rewritten });
  };
  await page.route('**/usage', rewriteDoc);
  await page.route('**/assets/*.js', rewriteJs);
  return {
    observed,
    duplicates,
    stop: async () => {
      page.off('request', onRequest);
      await page.unrouteAll({ behavior: 'wait' });
    },
  };
}

test('graph lazily loads ELK, selects incident edges, navigates a Task and restores scroll/focus', async ({ page }) => {
  const elkRequests: string[] = [];
  page.on('request', request => { if (isElkAsset(request.url())) elkRequests.push(request.url()); });
  const alias = await appAssetAlias(page);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/usage');
  await expect(page.getByRole('grid', { name: '상세 사용량', exact: true })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);
  expect(alias.observed).toEqual(['/assets/index-elk-regression.js']);
  expect(alias.duplicates).toEqual([]);
  expect(elkRequests).toHaveLength(0);
  await alias.stop();
  await page.goto('/tasks?view=graph');
  const node = page.locator('.graph-node[data-task*="board-states"]').first();
  await expect(node).toBeVisible();
  expect(elkRequests.length).toBeGreaterThan(0);
  await expect(page.getByRole('radio', { name: '그래프' })).toBeChecked();
  const goal = page.locator('.graph-goal').filter({ has: node });
  await expect(goal.locator('.graph-label a').first()).toHaveAttribute('href', /\/goal\/theora-uicheck-board/);
  await expect(goal.locator('.graph-stamp')).toContainText(['DONE']);
  await node.focus(); await page.keyboard.press('Space');
  await expect(node).toHaveAttribute('aria-pressed', 'true');
  await expect(goal.locator('.graph-overlay path')).not.toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(node).toHaveAttribute('aria-pressed', 'false');
  await node.click();
  await expect(node).toHaveAttribute('aria-pressed', 'true');
  await expect(goal.locator('.graph-overlay path')).not.toHaveCount(0);
  await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeVisible();
  await expect(goal).toBeVisible();
  await node.click();
  await expect(node).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeHidden();
  const svg = goal.locator('.graph-scroll > svg');
  const original = await svg.boundingBox();
  await goal.getByRole('button', { name: '확대', exact: true }).click();
  expect((await svg.boundingBox())!.width).toBeGreaterThan(original!.width);
  await goal.getByRole('button', { name: '축소', exact: true }).click();
  await page.setViewportSize({ width: 390, height: 844 });
  const scroll = goal.locator('.graph-scroll');
  await node.focus();
  const saved = await scroll.evaluate(el => { el.scrollLeft = 40; return el.scrollLeft; });
  expect(saved).toBeGreaterThan(0);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/task\/theora-uicheck-board\/board-states\?/);
  await page.goBack();
  await expect(node).toBeFocused();
  expect(await scroll.evaluate(el => el.scrollLeft)).toBe(saved);
});

test('graph offers the board view menu, priority toggle and panel at phone and wide widths', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/tasks?view=graph');
  await expect(page.getByRole('banner').getByRole('heading', { name: 'Task 보드', exact: true })).toBeVisible();
  // The graph is the third board view: same view segments and the priority toggle.
  await expect(page.getByRole('radio', { name: '그래프' })).toBeChecked();
  const priority = page.getByRole('button', { name: '우선순위', exact: true });
  await priority.click();
  await expect(page.getByRole('region', { name: '우선순위', exact: true })).toBeVisible();
  await page.getByRole('region', { name: '우선순위', exact: true }).getByRole('button', { name: '닫기', exact: true }).click();
  await expect(page.getByRole('region', { name: '우선순위', exact: true })).toBeHidden();
  for (const width of [375, 390]) {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/tasks?view=status');
    await page.getByRole('button', { name: '보드 보기 · 상태별', exact: true }).click();
    await page.getByRole('menuitemradio', { name: '그래프', exact: true }).click();
    await expect(page).toHaveURL(/view=graph/);
    // The screen title keeps its width beside folded tools, and no segment row overflows.
    const heading = page.getByRole('banner').getByRole('heading', { name: 'Task 보드', exact: true });
    await expect(heading).toBeVisible();
    await expect(heading).toBeInViewport();
    expect((await heading.boundingBox())!.width).toBeGreaterThan(0);
    const trigger = page.getByRole('button', { name: '보드 보기 · 그래프', exact: true });
    await trigger.click();
    await expect(page.getByRole('menuitemcheckbox', { name: '우선순위' })).toBeVisible();
    await page.keyboard.press('Escape'); await expect(trigger).toBeFocused();
    await expect(page.getByRole('radio', { name: '그래프' })).toBeHidden();
  }
});

test('graph search uses fixture API and clearing a complete empty result restores nodes', async ({ page }) => {
  await page.goto('/tasks?view=graph');
  await expect(page.locator('.graph-node').first()).toBeVisible();
  await page.getByRole('searchbox', { name: '검색', exact: true }).fill('no-such-task-needle');
  await expect(page.getByText('일치하는 Task가 없습니다.')).toBeVisible();
  await page.getByRole('button', { name: '필터 지우기' }).click();
  await expect(page.locator('.graph-node').first()).toBeVisible();
});
