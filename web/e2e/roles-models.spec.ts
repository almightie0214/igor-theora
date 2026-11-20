import { expect, test, settingsTest } from './test';

test('Role·모델 opens model tools without a write and keeps search through folding', async ({ page }) => {
  const writes: string[] = [];
  page.on('request', request => { if (request.method() === 'POST') writes.push(new URL(request.url()).pathname); });
  await page.goto('/settings/roles');
  await expect(page.getByRole('heading', { name: '역할별 모델' })).toBeVisible();
  await page.getByRole('button', { name: '사용 모델 펼치기' }).click();
  const search = page.getByRole('searchbox', { name: '모델 찾기' });
  await search.fill('no-such-model');
  await expect(page.getByText('일치하는 모델 없음')).toBeVisible();
  await page.getByRole('button', { name: '사용 모델 접기' }).click();
  await expect(search).toBeHidden();
  await page.getByRole('button', { name: '사용 모델 펼치기' }).click();
  await expect(search).toHaveValue('no-such-model');
  expect(writes.filter(path => path.startsWith('/settings/'))).toEqual([]);
});

settingsTest('an optional role can be turned off with one autosave and remains off after reload', async ({ page }) => {
  await page.goto('/settings/roles');
  const grid = page.getByRole('grid', { name: '역할별 모델' });
  await grid.locator('tr[data-key="retro:0"]').getByRole('button', { name: /모델/ }).click();
  const reply = page.waitForResponse(response => new URL(response.url()).pathname === '/settings/roles' && response.request().method() === 'POST');
  await page.getByRole('option', { name: '끄기', exact: true }).click();
  const response = await reply;
  expect(response.status()).toBe(200);
  expect(response.request().postDataJSON().entries).toEqual([]);
  await page.reload();
  await expect(grid.locator('tr[data-key="retro"]')).toContainText('꺼짐');
});
