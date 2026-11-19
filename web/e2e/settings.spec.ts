import { expect, test } from './test';

test('settings execution validates and autosaves through the fixture API', async ({ page }) => {
  await page.goto('/settings/execution');
  const parallel = page.getByRole('spinbutton', { name: '최대 병렬작업 허용 설정값' });
  await expect(parallel).toBeVisible();
  await parallel.fill('17');
  await expect(page.getByText('병렬 수는 1~16 정수입니다.')).toBeVisible();
  const saved = page.waitForResponse(response => new URL(response.url()).pathname === '/settings/limits' && response.request().method() === 'POST');
  await parallel.fill('4');
  expect((await saved).status()).toBe(200);
  await page.reload();
  await expect(parallel).toHaveValue('4');
});

test('narrow settings navigation keeps the edited field and restores focus', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/settings/execution');
  const input = page.getByRole('spinbutton', { name: '대화 캐시 유지 시간' });
  await input.fill('61');
  const toggle = page.getByRole('button', { name: '실행 설정', exact: true });
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await page.keyboard.press('Escape');
  await expect(toggle).toBeFocused();
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(input).toHaveValue('61');
  await toggle.click();
  await page.getByRole('link', { name: '알림', exact: true }).click();
  await expect(page).toHaveURL(/\/settings\/notify$/);
  await expect(page.getByRole('button', { name: '알림', exact: true })).toBeFocused();
  await page.goBack();
  await expect(input).toHaveValue('61');
});
