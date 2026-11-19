import { expect, test } from './test';

test('opens device notifications and handles a worker click inside the existing shell', async ({ page }) => {
  await page.goto('/settings/notify');
  await expect(page.getByRole('heading', { name: '기기 알림' })).toBeVisible();
  // The HTTP loopback fixture deliberately does not advertise HTTPS push support.
  await expect(page.getByText('이 주소에서는 알림을 지원하지 않습니다.')).toBeVisible();
  await expect(page.getByRole('button', { name: '이 기기에서 알림 받기' })).toBeDisabled();
  await expect(page.getByRole('button', { name: '이 기기 알림 끄기' })).toBeDisabled();
  const shell = await page.getByRole('banner').elementHandle();
  await page.evaluate(async () => {
    await navigator.serviceWorker.register('/push-worker.js', { scope: '/' });
    await navigator.serviceWorker.ready;
    navigator.serviceWorker.dispatchEvent(new MessageEvent('message', { data: { type: 'theora-open', url: '/design' } }));
  });
  await expect(page).toHaveURL(/\/design\?project=/);
  expect(await shell!.evaluate(node => node.isConnected)).toBe(true);
  await page.goBack();
  await expect(page).toHaveURL(/\/settings\/notify$/);
  await expect(page.getByRole('heading', { name: '기기 알림' })).toBeVisible();
});
