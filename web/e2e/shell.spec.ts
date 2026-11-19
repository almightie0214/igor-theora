import { expect, test } from './test';

test('sidebar navigation opens auxiliary screens and browser Back restores the previous screen', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const streams: string[] = [];
  page.on('request', request => { if (new URL(request.url()).pathname === '/events') streams.push(request.url()); });
  const connected = page.waitForResponse(response => new URL(response.url()).pathname === '/events');
  await page.goto('/tasks?view=goals');
  expect((await connected).ok()).toBe(true);
  const navigation = page.getByRole('navigation', { name: '탐색' });
  await expect(navigation.getByRole('link', { name: 'Task 보드' })).toHaveAttribute('aria-current', 'page');
  await navigation.getByRole('link', { name: '사용량' }).click();
  await expect(page).toHaveURL(/\/usage$/);
  await expect(page.getByRole('heading', { name: '사용량', exact: true })).toBeVisible();
  await navigation.getByRole('link', { name: '프로젝트', exact: true }).click();
  await expect(page.getByRole('heading', { name: '프로젝트', exact: true })).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(/\/usage$/);
  await expect(page.getByRole('heading', { name: '사용량', exact: true })).toBeVisible();
  await expect(navigation.getByRole('link', { name: '사용량' })).toHaveAttribute('aria-current', 'page');
  await page.goBack();
  await expect(page).toHaveURL(/\/tasks\?view=goals$/);
  await expect(page.getByRole('heading', { name: 'Task 보드', exact: true })).toBeVisible();
  await navigation.getByRole('link', { name: 'Goal', exact: true }).click();
  await expect(page).toHaveURL(/\/$/);
  await expect(navigation.getByRole('link', { name: 'Goal', exact: true })).toHaveAttribute('aria-current', 'page');
  await page.goBack();
  await expect(page).toHaveURL(/\/tasks\?view=goals$/);
  expect(streams).toHaveLength(1);
});

test('phone navigation exposes secondary destinations through a keyboard menu', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/tasks');
  await page.getByRole('button', { name: '더 보기', exact: true }).click();
  await expect(page.getByRole('menuitem', { name: '프로젝트', exact: true })).toBeVisible();
  await page.keyboard.press('End');
  await expect(page.getByRole('menuitem', { name: '받은편지함', exact: true })).toBeFocused();
  await page.keyboard.press('Home');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/projects$/);
  await expect(page.getByRole('heading', { name: '프로젝트', exact: true })).toBeVisible();
  await page.goBack();
  await expect(page.getByRole('heading', { name: 'Task 보드', exact: true })).toBeVisible();
});
