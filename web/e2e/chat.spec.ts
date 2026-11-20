import { expect, test } from './test';

test('design bookmark opens the workspace conversation seat and keyboard tabs retain it', async ({ page }) => {
  await page.setViewportSize({ width: 1000, height: 768 });
  let detailReads = 0;
  page.on('request', request => { if (/\/api\/design\/1(?:\?|$)/.test(request.url())) detailReads++; });
  await page.goto('/design/1');
  const conversation = page.getByRole('region', { name: 'Goal 대화', exact: true });
  const thread = page.getByRole('region', { name: '내용', exact: true });
  await expect(conversation).toBeVisible();
  await expect(thread).toContainText(/시작하는 중|엔진이 꺼져 있습니다/);
  await expect(page.getByRole('tab', { name: '대화', exact: true })).toHaveAttribute('aria-selected', 'true');
  await page.getByRole('tab', { name: '대화', exact: true }).focus();
  await page.keyboard.press('ArrowLeft');
  await expect(conversation).toBeHidden();
  await page.keyboard.press('ArrowRight');
  await expect(thread).toBeVisible();
  expect(detailReads).toBe(1);
});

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
