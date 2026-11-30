import { expect, test } from './test';

test('opens the auxiliary inbox from the sidebar, navigates with keyboard and restores it on Back', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/tasks');
  const nav = page.getByRole('navigation', { name: '탐색', exact: true });
  await nav.getByRole('link', { name: /^받은편지함(?: \d+)?$/ }).click();
  await expect(page).toHaveURL(/\/inbox$/);
  await expect(page.getByRole('banner').getByRole('heading', { name: '받은편지함', exact: true })).toBeVisible();
  await expect(page.getByRole('banner').getByRole('button', { name: '받은편지함' })).toHaveCount(0);
  const inbox = page.getByRole('region', { name: '받은편지함', exact: true });
  await expect(inbox).toBeVisible();
  await expect(inbox.getByRole('heading', { name: '받은편지함', exact: true })).toHaveCount(0);
  const tasks = nav.getByRole('link', { name: /^Task(?: ·|$)/ });
  await tasks.focus(); await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/tasks/);
  await page.goBack();
  await expect(page).toHaveURL(/\/inbox$/);
  await expect(inbox).toBeVisible();
  await expect(page.getByRole('banner').getByRole('heading', { name: '받은편지함', exact: true })).toBeVisible();
});
