import { expect, test } from './test';

test('graph lazily loads ELK, selects incident edges, navigates a Task and restores scroll/focus', async ({ page }) => {
  const elkRequests: string[] = [];
  page.on('request', request => { if (request.url().includes('elk')) elkRequests.push(request.url()); });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/usage');
  await expect(page.getByRole('banner').getByRole('heading', { name: '사용량', exact: true })).toBeVisible();
  expect(elkRequests).toHaveLength(0);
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

test('graph search uses fixture API and clearing a complete empty result restores nodes', async ({ page }) => {
  await page.goto('/tasks?view=graph');
  await expect(page.locator('.graph-node').first()).toBeVisible();
  await page.getByRole('searchbox', { name: '검색', exact: true }).fill('no-such-task-needle');
  await expect(page.getByText('일치하는 Task가 없습니다.')).toBeVisible();
  await page.getByRole('button', { name: '필터 지우기' }).click();
  await expect(page.locator('.graph-node').first()).toBeVisible();
});
