import { expect, test } from './test';

test('sidebar navigation opens auxiliary screens and browser Back restores the previous screen', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const streams: string[] = [];
  page.on('request', request => { if (new URL(request.url()).pathname === '/events') streams.push(request.url()); });
  const connected = page.waitForResponse(response => new URL(response.url()).pathname === '/events');
  await page.goto('/tasks?view=goals');
  expect((await connected).ok()).toBe(true);
  const navigation = page.getByRole('navigation', { name: '탐색' });
  const banner = page.getByRole('banner');
  await navigation.getByRole('link', { name: '사용량' }).focus();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(navigation.getByRole('link', { name: '사용량' })).toBeFocused();
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(navigation.getByRole('link', { name: '사용량' })).toBeFocused();
  await navigation.getByRole('link', { name: '설정' }).focus();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByRole('button', { name: '더 보기', exact: true })).toBeFocused();
  await page.keyboard.press('Enter');
  await page.getByRole('menuitem', { name: '설정', exact: true }).focus();
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(navigation.getByRole('link', { name: '설정' })).toBeFocused();
  await expect(navigation.getByRole('link', { name: 'Task 보드' })).toHaveAttribute('aria-current', 'page');
  await navigation.getByRole('link', { name: '사용량' }).click();
  await expect(page).toHaveURL(url => url.pathname === '/usage');
  await expect(banner.getByRole('heading', { name: '사용량', exact: true })).toBeVisible();
  await navigation.getByRole('link', { name: '프로젝트', exact: true }).click();
  await expect(banner.getByRole('heading', { name: '프로젝트', exact: true })).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(url => url.pathname === '/usage');
  await expect(banner.getByRole('heading', { name: '사용량', exact: true })).toBeVisible();
  await expect(navigation.getByRole('link', { name: '사용량' })).toHaveAttribute('aria-current', 'page');
  await page.goBack();
  await expect(page).toHaveURL(/\/tasks\?view=goals$/);
  await expect(banner.getByRole('heading', { name: 'Task 보드', exact: true })).toBeVisible();
  // The Goal destination carries the unread-answer count in its accessible name when it is non-zero.
  const goalLink = () => navigation.getByRole('link', { name: /^Goal(?: \d+)?$/ });
  await goalLink().click();
  await expect(page).toHaveURL(/\/$/);
  await expect(goalLink()).toHaveAttribute('aria-current', 'page');
  await page.goBack();
  await expect(page).toHaveURL(/\/tasks\?view=goals$/);
  expect(streams).toHaveLength(1);
});

test('phone navigation exposes secondary destinations through a keyboard menu', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/tasks');
  const banner = page.getByRole('banner');
  await page.getByRole('button', { name: '더 보기', exact: true }).click();
  await expect(page.getByRole('menuitem', { name: '프로젝트', exact: true })).toBeVisible();
  await page.keyboard.press('End');
  await expect(page.getByRole('menuitem', { name: '사용현황', exact: true })).toBeFocused();
  await page.keyboard.press('Home');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/projects$/);
  await expect(banner.getByRole('heading', { name: '프로젝트', exact: true })).toBeVisible();
  await page.goBack();
  await expect(banner.getByRole('heading', { name: 'Task 보드', exact: true })).toBeVisible();
});

test('clipped Task title shows one tooltip on hover and keyboard focus, skips unclipped and titled cells', async ({ page }) => {
  await page.setViewportSize({ width: 800, height: 800 });
  await page.clock.install({ time: new Date('2026-11-26T00:00:00Z') });
  await page.goto('/tasks');
  const table = page.getByRole('grid', { name: 'Task 보드', exact: true });
  const taskLink = table.locator('.board-task a').first();
  await expect(taskLink).toBeVisible();
  const fullTitle = await taskLink.innerText();
  expect(await taskLink.evaluate(node => node.scrollWidth > node.clientWidth + 1)).toBe(true);

  await page.clock.pauseAt(new Date('2026-11-26T01:00:00Z'));
  await taskLink.hover();
  await expect(page.getByRole('tooltip')).toHaveCount(0);
  await page.clock.runFor(400);
  await expect(page.getByRole('tooltip')).toHaveCount(1);
  await expect(page.getByRole('tooltip')).toHaveText(fullTitle);

  await page.getByRole('banner').hover();
  await expect(page.getByRole('tooltip')).toHaveCount(0);

  const titled = table.locator('.board-goal > span[title]').first();
  await expect(titled).toBeVisible();
  expect(await titled.evaluate(node => node.scrollWidth > node.clientWidth + 1)).toBe(true);
  await titled.hover();
  await page.clock.runFor(400);
  await expect(page.getByRole('tooltip')).toHaveCount(0);

  const taskRow = taskLink.locator('xpath=ancestor::tr[1]');
  await taskRow.focus();
  await expect(taskRow).toBeFocused();
  await taskLink.focus();
  await expect(taskLink).toBeFocused();
  await expect(page.getByRole('tooltip')).toHaveCount(1);
  await expect(page.getByRole('tooltip')).toHaveText(fullTitle);
  await page.keyboard.press('Escape');
  await expect(page.getByRole('tooltip')).toHaveCount(0);

  await page.setViewportSize({ width: 1440, height: 900 });
  await expect.poll(() => taskLink.evaluate(node => node.scrollWidth <= node.clientWidth + 1)).toBe(true);
  await taskLink.hover();
  await page.clock.runFor(400);
  await expect(page.getByRole('tooltip')).toHaveCount(0);
});

test.describe('touch table title cells', () => {
  test.use({ hasTouch: true });
  test('non-link title cells stay on one line within the 48px row budget on 390px touch', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    const situation = '터치 표에서 링크가 없는 긴 상황 설명이 여러 줄로 늘어나지 않고 한 줄 말줄임을 유지하는지 확인하는 문장입니다';
    await page.route('**/api/decisions*', route => {
      const project = new URL(route.request().url()).searchParams.get('project') ?? '';
      return route.fulfill({
        json: {
          project,
          rows: [{
            seq: '1', goal: 'g1', task: 't1', goal_title: 'Goal 1', task_title: 'Task 1',
            situation, choice: 'keep', verdict: 'ok', at: '2026-11-26T00:00:00Z',
          }],
          total: 1, page: 1, goal_options: ['g1'],
        },
      });
    });
    await page.goto('/decisions');
    const cell = page.locator('td[data-kind="title"]').first();
    await expect(cell).toContainText(situation);
    const metrics = await cell.evaluate(node => {
      const rowHeight = node.closest('tr')!.getBoundingClientRect().height;
      const textWrap = node.querySelector<HTMLElement>('.table-cell-content')!;
      const box = textWrap.getBoundingClientRect();
      const range = document.createRange();
      range.selectNodeContents(textWrap);
      const visibleLines = new Set(
        [...range.getClientRects()]
          .filter(rect => rect.width > 0 && rect.height > 0 && rect.bottom <= box.bottom + 1)
          .map(rect => Math.round(rect.top)),
      ).size;
      return { rowHeight, visibleLines, clipped: textWrap.scrollWidth > textWrap.clientWidth + 1 };
    });
    expect(metrics.visibleLines).toBe(1);
    expect(metrics.clipped).toBe(true);
    expect(metrics.rowHeight).toBeLessThanOrEqual(48);
  });
});
