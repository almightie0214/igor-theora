import { expect, test } from './test';

test('phone new conversation and existing unlinked conversation use the workspace list and Back', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/design/1');
  const conversation = page.getByRole('region', { name: 'Goal 대화', exact: true });
  await expect(conversation).toBeVisible();
  await page.getByRole('button', { name: '뒤로', exact: true }).click();
  const list = page.getByRole('region', { name: 'Goal 목록', exact: true });
  await expect(list).toBeVisible(); await expect(conversation).toBeHidden();
  await list.getByRole('button', { name: '새 Goal 대화', exact: true }).click();
  await expect(page).toHaveURL(/\/design\?/);
  await expect(conversation).toBeVisible();
  await expect(page.getByRole('tab', { name: '대화', exact: true })).toHaveAttribute('aria-selected', 'true');
  await page.getByRole('button', { name: '뒤로', exact: true }).click();
  await expect(list).toBeVisible();
});
