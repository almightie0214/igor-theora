import { expect, test } from './test';

test.use({ viewport: { width: 1440, height: 900 } });

test('theme settings previews a saved theme, edits a part color and keeps it after reload', async ({ page }) => {
  await page.goto('/settings/theme');
  await expect(page.getByRole('heading', { name: '테마', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '기본 다크', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark');
  await page.getByRole('button', { name: '주 버튼', exact: true }).click();
  await page.getByRole('button', { name: '주 버튼 · 배경', exact: true }).click();
  await page.getByRole('button', { name: '직접', exact: true }).click();
  await page.getByRole('textbox', { name: '16진수', exact: true }).fill('#123456');
  await expect(page.locator('html')).toHaveAttribute('style', /--p-primary-bg: #123456/);
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: '저장', exact: true }).click();
  await expect(page.getByRole('button', { name: '삭제', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: '저장', exact: true })).toHaveCount(0);
  const nameInput = page.getByRole('textbox', { name: '이름', exact: true });
  await nameInput.fill('자동 저장 테마');
  await nameInput.press('Enter');
  await page.reload();
  await expect(page.getByRole('button', { name: '삭제', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: '저장', exact: true })).toHaveCount(0);
  await expect(page.getByRole('textbox', { name: '이름', exact: true })).toHaveValue('자동 저장 테마');
  await expect(page.locator('html')).toHaveAttribute('style', /--p-primary-bg: #123456/);
});

test('header theme menu previews on focus and restores the saved theme on Escape', async ({ page }) => {
  await page.goto('/tasks');
  const trigger = page.getByRole('button', { name: '테마', exact: true });
  await trigger.click();
  await page.getByRole('button', { name: '기본 다크', exact: true }).hover();
  await expect(page.locator('html')).toHaveAttribute('data-scheme', 'dark');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await page.keyboard.press('Escape');
  await expect(trigger).toBeFocused();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
});
