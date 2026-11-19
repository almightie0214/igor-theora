import { expect, test } from './test';

test('opens the auxiliary inbox from the header, navigates with keyboard and restores it on Back', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/tasks');
  await page.getByRole('button', { name: '받은편지함', exact: true }).click();
  await expect(page).toHaveURL(/\/inbox$/);
  const inbox = page.getByRole('region', { name: '받은편지함', exact: true });
  await expect(inbox).toBeVisible();
  await expect(inbox.getByRole('heading', { name: '받은편지함', exact: true })).toBeVisible();
  const settings = page.getByRole('navigation', { name: '탐색', exact: true }).getByRole('link', { name: '설정', exact: true });
  await settings.focus(); await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/settings$/);
  await page.goBack();
  await expect(page).toHaveURL(/\/inbox$/);
  await expect(inbox).toBeVisible();
  await expect(inbox.getByRole('heading', { name: '받은편지함', exact: true })).toBeVisible();
});
