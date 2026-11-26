import { expect, test } from './test';

test('fixture Goal board folds with keyboard and restores the current Task after detail and view changes', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 }); await page.goto('/tasks?view=goals');
  const table = page.getByRole('grid', { name: 'Goal별', exact: true });
  const head = table.locator('.table-group').filter({ has: page.locator('.goal-board-title') }).first();
  const fold = head.locator('.table-group-toggle');
  await expect(fold).toHaveAttribute('aria-expanded', 'true');
  const task = table.locator('[data-board-key] a').first(), title = await task.innerText();
  await head.focus(); await expect(head).toBeFocused();
  await fold.focus(); await expect(fold).toBeFocused(); await fold.press('Enter'); await expect(fold).toHaveAttribute('aria-expanded', 'false');
  await expect(table.getByRole('link', { name: title, exact: true })).toBeHidden();
  await page.keyboard.press('Enter'); await expect(table.getByRole('link', { name: title, exact: true })).toBeVisible();
  const row = table.getByRole('link', { name: title, exact: true }).locator('..').locator('..').locator('..').locator('..');
  await table.getByRole('link', { name: title, exact: true }).click();
  const detail = page.getByRole('region', { name: 'Task 상세', exact: true });
  await expect(detail.getByRole('heading', { name: title, exact: true })).toBeVisible();
  await expect(table).toBeHidden(); expect(new URL(page.url()).searchParams.get('from')).toBe('tasks');
  await detail.getByRole('button', { name: '닫기', exact: true }).click();
  await expect.poll(() => row.evaluate(node => node.contains(document.activeElement))).toBe(true);
  await page.getByRole('radiogroup', { name: '보드 보기' }).getByText('상태별', { exact: true }).click();
  await page.getByRole('radiogroup', { name: '보드 보기' }).getByText('Goal별', { exact: true }).click();
  await expect(table).toBeVisible();
  await table.getByRole('button', { name: 'ID', exact: true }).click();
  await expect(table.locator('th[data-column=id]')).toHaveAttribute('aria-sort', 'ascending');
});

test.describe('touch Goal board', () => {
  test.use({ hasTouch: true });
  test('legacy address opens the Goal view and status selection restores its trigger', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 }); await page.goto('/?view=goals');
    const table = page.getByRole('grid', { name: 'Goal별', exact: true }); await expect(table).toBeVisible();
    await table.getByRole('button', { name: '상태 필터', exact: true }).tap();
    await page.getByRole('option', { name: '대기', exact: true }).tap();
    await expect(page.getByRole('option', { name: '대기', exact: true })).toHaveAttribute('aria-selected', 'true');
    await page.keyboard.press('Escape');
    await expect(table.getByRole('button', { name: /상태 필터.*1개 선택/ })).toBeFocused();
  });

  test('long Goal title wraps onto two lines on a 390px touch screen and opens the Goal', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto('/tasks?view=goals');
    const table = page.getByRole('grid', { name: 'Goal별', exact: true });
    await expect(table).toBeVisible();
    expect(await page.evaluate(() => matchMedia('(hover: none), (pointer: coarse)').matches)).toBe(true);
    const link = table.locator('.goal-board-title > a').first();
    await expect(link).toBeVisible();
    const title = await link.innerText();
    const visibleLines = await link.evaluate(node => {
      const target = node.firstElementChild instanceof HTMLElement ? node.firstElementChild : node;
      const box = target.getBoundingClientRect();
      const range = document.createRange();
      const textNode = target.firstChild;
      if (!textNode) return 0;
      range.selectNodeContents(textNode);
      return new Set(
        [...range.getClientRects()]
          .filter(rect => rect.width > 0 && rect.height > 0 && rect.bottom <= box.bottom + 1)
          .map(rect => Math.round(rect.top)),
      ).size;
    });
    expect(visibleLines).toBe(2);
    await link.tap();
    await expect(page).toHaveURL(/\/goal\//);
    await expect(page.getByRole('heading', { name: title })).toBeVisible();
  });
});
