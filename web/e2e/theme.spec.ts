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

test('theme sample popover restores trigger focus on Escape and tabs around trigger from non-modal palette', async ({ page }) => {
  await page.goto('/settings/theme');
  const primary = page.getByRole('button', { name: '주 버튼', exact: true });
  await primary.click();
  await page.getByRole('button', { name: '주 버튼 · 배경', exact: true }).click();
  await expect(page.getByRole('dialog', { name: '색 팔레트', exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(primary).toBeFocused();

  await primary.click();
  await page.getByRole('button', { name: '주 버튼 · 배경', exact: true }).click();
  await page.getByRole('button', { name: '뒤로', exact: true }).click();
  await expect(page.getByRole('dialog', { name: '주 버튼', exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(primary).toBeFocused();

  const link = page.getByRole('button', { name: '링크', exact: true });
  await link.click();
  await page.getByRole('button', { name: '링크 · 글자', exact: true }).click();
  await page.getByRole('button', { name: '연결', exact: true }).click();
  await primary.click();
  await page.getByRole('button', { name: '주 버튼 · 배경', exact: true }).click();
  await expect(page.getByRole('dialog', { name: '색 팔레트', exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(link).toBeFocused();

  await primary.click();
  await page.getByRole('button', { name: '주 버튼 · 배경', exact: true }).click();
  await page.getByRole('button', { name: '직접', exact: true }).click();
  await page.getByRole('textbox', { name: '16진수', exact: true }).focus();
  await page.keyboard.press('Tab');
  await expect(page.getByRole('button', { name: '위험 버튼', exact: true })).toBeFocused();
  await expect(page.getByRole('dialog', { name: '색 팔레트', exact: true })).toHaveCount(0);

  await primary.click();
  await page.getByRole('button', { name: '주 버튼 · 배경', exact: true }).click();
  await page.getByRole('button', { name: '뒤로', exact: true }).focus();
  await page.keyboard.press('Shift+Tab');
  await expect(page.getByRole('button', { name: '정지 길게 누르기', exact: true })).toBeFocused();
  await expect(page.getByRole('dialog', { name: '색 팔레트', exact: true })).toHaveCount(0);

  await primary.click();
  await page.getByRole('button', { name: '주 버튼 · 배경', exact: true }).click();
  await page.getByRole('button', { name: '자동', exact: true }).click();
  await page.getByRole('button', { name: '공통 색 바꾸기', exact: true }).click();
  await expect(page.getByRole('button', { name: '공통 색 바꾸기', exact: true })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(primary).toBeFocused();
  await expect(page.getByRole('dialog', { name: '색 팔레트', exact: true })).toHaveCount(0);

  await primary.click();
  await page.getByRole('button', { name: '주 버튼 · 배경', exact: true }).click();
  await page.getByRole('button', { name: '공통 색 바꾸기', exact: true }).focus();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('button', { name: '공통 색 바꾸기', exact: true })).toHaveCount(0);
  await page.keyboard.press('Shift+Tab');
  await expect(page.getByRole('button', { name: '정지 길게 누르기', exact: true })).toBeFocused();
  await expect(page.getByRole('dialog', { name: '색 팔레트', exact: true })).toHaveCount(0);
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
