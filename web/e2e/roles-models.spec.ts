import { expect, settingsTest } from './test';

settingsTest('an optional role can be turned off with one autosave and remains off after reload', async ({ page }) => {
  await page.goto('/settings/roles');
  const grid = page.getByRole('grid', { name: '역할별 모델' });
  await grid.locator('tr[data-key="librarian:0"]').getByRole('button', { name: /모델/ }).click();
  const reply = page.waitForResponse(response => new URL(response.url()).pathname === '/settings/roles' && response.request().method() === 'POST');
  await page.getByRole('option', { name: '끄기', exact: true }).click();
  const response = await reply;
  expect(response.status()).toBe(200);
  expect(response.request().postDataJSON().entries).toEqual([]);
  await page.reload();
  await expect(grid.locator('tr[data-key="librarian"]')).toContainText('꺼짐');
});
