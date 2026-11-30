import { expect, test } from './test';

test('fixture board opens and closes detail, restores its row, and filters Goals with the input combobox', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 }); await page.goto('/tasks?view=status');
  const table = page.getByRole('grid', { name: 'Task 보드' });
  const row = table.getByRole('row').filter({ has: page.locator('[data-board-key]') }).first();
  await expect(row).toBeVisible(); const title = await row.locator('.board-task a').innerText();
  const banner = page.getByRole('banner');
  await expect(banner.getByRole('heading', { name: 'Task 보드', exact: true })).toBeVisible();
  const taskTabs = banner.getByRole('navigation', { name: 'Task', exact: true });
  await expect(taskTabs.getByRole('link', { name: '보드', exact: true })).toHaveAttribute('aria-current', 'true');
  await expect(table.locator('th[data-column="project"]')).toBeVisible();
  await row.click();
  await expect(page.getByRole('heading', { name: title, exact: true })).toBeVisible();
  await expect(table).toBeVisible();
  await expect(row).toHaveAttribute('aria-selected', 'true');
  await page.getByRole('button', { name: '닫기', exact: true }).click();
  await expect(table).toBeVisible(); await expect.poll(() => row.evaluate(node => node.contains(document.activeElement))).toBe(true);
  await row.focus(); await page.keyboard.press('Enter'); await expect(page.getByRole('heading', { name: title, exact: true })).toBeVisible();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeHidden();
  await row.click(); await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeVisible();
  await page.getByRole('region', { name: 'Task 상세', exact: true }).getByRole('button', { name: '닫기', exact: true }).click();
  await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeHidden();
  await page.getByRole('button', { name: 'Goal 필터', exact: true }).click();
  const input = page.getByRole('combobox', { name: 'Goal 필터 값 찾기' });
  await expect(input).toBeFocused(); await input.press('ArrowDown'); await input.press('Enter');
  await expect(input).toBeFocused(); await input.press('Escape');
  const selectedFilter = page.getByRole('button', { name: /Goal 필터.*1개 선택/ });
  await expect(selectedFilter).toBeFocused(); await expect(selectedFilter).toHaveAttribute('aria-pressed', 'true');
  await page.setViewportSize({ width: 390, height: 844 });
  await table.locator('.board-task a').first().click(); await expect(table).toBeHidden();
  await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '뒤로', exact: true }).click(); await expect(table).toBeVisible();
});

test.describe('touch board', () => {
  test.use({ hasTouch: true });
  test('taps activate once and compact tools retain selection and focus through viewport changes', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.addInitScript(() => {
      const paths: string[] = [];
      window.addEventListener('theora:navigate', () => { paths.push(location.pathname); document.documentElement.dataset.boardNavigation = JSON.stringify(paths); });
    });
    await page.goto('/tasks?view=status');
    const table = page.getByRole('grid', { name: 'Task 보드' });
    const row = table.getByRole('row').filter({ has: page.locator('[data-board-key]') }).first(), body = row.locator('[data-column=stage]');
    await body.tap(); await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeVisible();
    const path = new URL(page.url()).pathname;
    await expect(page.locator('html')).toHaveAttribute('data-board-navigation', JSON.stringify([path]));
    await page.getByRole('region', { name: 'Task 상세', exact: true }).getByRole('button', { name: '닫기', exact: true }).tap();
    await expect(table).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('data-board-navigation', JSON.stringify([path, '/tasks']));
    for (const width of [375, 390, 428]) {
      await page.setViewportSize({ width, height: 844 });
      await expect(page.getByRole('banner').getByRole('heading', { name: 'Task 보드', exact: true })).toBeVisible();
      await expect(page.getByRole('banner').getByRole('button', { name: '탐색 열기', exact: true })).toBeVisible();
      await expect(page.getByRole('button', { name: '검색', exact: true })).toBeVisible();
      await page.getByRole('button', { name: '보드 보기 · 상태별', exact: true }).tap();
      await expect(page.getByRole('menuitemradio', { name: '상태별' })).toHaveAttribute('aria-checked', 'true');
      const group = page.getByRole('menuitemcheckbox', { name: '프로젝트별' });
      await group.tap(); await expect(group).toHaveAttribute('aria-checked', 'true'); await group.tap();
      await page.getByRole('menuitemradio', { name: '그래프' }).focus();
      await page.setViewportSize({ width: 1440, height: 900 });
      await expect(page.getByRole('menuitemradio', { name: '그래프' })).toBeFocused();
      await page.keyboard.press('Escape'); await expect(page.getByRole('radio', { name: '상태별' })).toBeFocused();
      await expect(table).toBeVisible();
    }
  });
  test('keeps heading and required controls reachable with longer translated labels on touch', async ({ page }) => {
    await page.route('**/static/lang.js', route => route.fulfill({ contentType: 'text/javascript', body: `
      export const langCode = 'en'; export const languages = [];
      const labels = {'Task 보드':'Task board','보드':'Board','이력':'History','결정':'Decisions','보드 보기':'Board view','상태별':'Tasks grouped by current status',
        'Goal별':'Tasks grouped by Goal','그래프':'Dependency graph','검색':'Search','탐색 열기':'Open navigation'};
      export const t = (id, ...args) => (labels[id] || id).replace(/\\{(\\d+)\\}/g, (_, n) => String(args[Number(n)]));
    ` }));
    await page.goto('/tasks?view=status');
    for (const width of [375, 390, 428]) {
      await page.setViewportSize({ width, height: 844 });
      await expect(page.getByRole('banner').getByRole('heading', { name: 'Task board', exact: true })).toBeVisible();
      await expect(page.getByRole('banner').getByRole('button', { name: 'Open navigation', exact: true })).toBeVisible();
      await expect(page.getByRole('button', { name: 'Search', exact: true })).toBeVisible();
      const trigger = page.getByRole('button', { name: 'Board view · Tasks grouped by current status' });
      await trigger.tap(); await expect(page.getByRole('menuitemradio', { name: 'Tasks grouped by current status' })).toBeVisible();
      await page.keyboard.press('Escape'); await expect(trigger).toBeFocused();
    }
  });
});
