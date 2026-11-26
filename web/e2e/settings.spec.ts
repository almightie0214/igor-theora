import { expect, test, settingsTest } from './test';

test.describe('touch settings input', () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
  test('raw number and time fields keep editing through touch zoom and viewport changes', async ({ page }) => {
    const zoom = await page.context().newCDPSession(page);
    const fields = [
      ['/settings/execution', '최대 병렬작업 허용 설정값', '17'],
      ['/settings/execution', '대화 캐시 유지 시간', '61'],
      ['/settings/accounts', '월 상한 (USD)', '-1'],
      ['/settings/notify', '시각', ''],
    ];
    for (const [path, label, value] of fields) {
      await page.goto(path);
      const field = page.getByLabel(label, { exact: true });
      await field.tap();
      await expect(field).toBeFocused();
      await field.fill(value);
      await zoom.send('Emulation.setPageScaleFactor', { pageScaleFactor: 2 });
      await expect(field).toBeFocused();
      await expect(field).toHaveValue(value);
      await zoom.send('Emulation.setPageScaleFactor', { pageScaleFactor: 1 });
      await page.setViewportSize({ width: 780, height: 600 });
      await expect(field).toBeFocused();
      await expect(field).toHaveValue(value);
      await page.setViewportSize({ width: 390, height: 844 });
      await expect(field).toBeFocused();
      await expect(field).toHaveValue(value);
      await expect(field).toHaveAttribute('aria-invalid', 'true');
    }
    await zoom.detach();
  });
});

settingsTest('settings execution validates and autosaves on Enter or blur through the fixture API', async ({ page }) => {
  await page.goto('/settings/execution');
  const parallel = page.getByRole('spinbutton', { name: '최대 병렬작업 허용 설정값' });
  await expect(parallel).toBeVisible();
  await parallel.fill('17');
  await expect(page.getByText('병렬 수는 1~16 정수입니다.')).toBeVisible();
  const saved = page.waitForResponse(response => new URL(response.url()).pathname === '/settings/limits' && response.request().method() === 'POST');
  await parallel.fill('4');
  await parallel.press('Enter');
  expect((await saved).status()).toBe(200);
  await page.reload();
  await expect(parallel).toHaveValue('4');
});
