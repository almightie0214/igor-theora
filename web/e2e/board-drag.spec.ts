import { expect, test } from './test';

test('fixture board separates explicit Task selection from navigation and opens the empty priority panel', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 }); await page.goto('/tasks?view=status');
  const table = page.getByRole('grid', { name: 'Task 보드', exact: true }); await expect(table).toBeVisible();
  const select = page.getByRole('button', { name: 'Task 선택', exact: true });
  await select.click(); await expect(select).toHaveAttribute('aria-pressed', 'true');
  const row = table.getByRole('row').filter({ has: page.locator('[data-board-key]') }).first();
  await row.focus(); await page.keyboard.press('Space');
  await expect(page.getByText('선택 0개', { exact: true })).toBeVisible();
  await expect(row).toHaveAttribute('aria-selected', 'false');
  await expect(page).toHaveURL(/\/tasks\?view=status$/);
  await select.click(); await expect(select).toHaveAttribute('aria-pressed', 'false');
  const priority = page.getByRole('button', { name: '우선순위', exact: true });
  await priority.click(); await expect(priority).toHaveAttribute('aria-pressed', 'true');
  const panel = page.getByRole('region', { name: '우선순위', exact: true });
  await expect(panel.getByText('넣은 Goal이 없습니다 · Goal별 보기의 Goal 머리에서 넣습니다').first()).toBeVisible();
  for (const close of ['button', 'back'] as const) {
    const title = await row.locator('.board-task a').innerText();
    await row.click(); await expect(page.getByRole('heading', { name: title, exact: true })).toBeVisible();
    if (close === 'button') await page.getByRole('button', { name: '닫기', exact: true }).click(); else await page.goBack();
    await expect(panel).toBeVisible();
    await expect.poll(() => row.evaluate(node => node.contains(document.activeElement))).toBe(true);
  }
  await panel.getByRole('button', { name: '닫기', exact: true }).click(); await expect(priority).toBeFocused();
});

test.describe('touch board controls', () => {
  test.use({ hasTouch: true });
  test('fixture phone menu opens priority and returns focus to the menu trigger', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 }); await page.goto('/tasks?view=goals');
    const trigger = page.getByRole('button', { name: '보드 보기 · Goal별', exact: true });
    await trigger.tap(); await page.getByRole('menuitemcheckbox', { name: '우선순위', exact: true }).tap();
    const panel = page.getByRole('region', { name: '우선순위', exact: true }); await expect(panel).toBeVisible();
    await expect(page.getByRole('menu', { name: '보드 보기', exact: true })).toBeHidden();
    await expect(panel.getByRole('heading', { name: '우선순위', exact: true })).toBeFocused();
    await expect(panel.getByText('넣은 Goal이 없습니다 · Goal별 보기의 Goal 머리에서 넣습니다').first()).toBeVisible();
    await panel.getByRole('button', { name: '뒤로', exact: true }).tap(); await expect(trigger).toBeFocused();
    await trigger.press('Enter'); await expect(page.getByRole('menuitemcheckbox', { name: '우선순위', exact: true })).toHaveAttribute('aria-checked', 'false');
    await page.keyboard.press('Escape'); await expect(trigger).toBeFocused();
  });
});
