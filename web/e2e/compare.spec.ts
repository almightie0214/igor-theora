import { expect, test } from './test';

test('comparison opens the fixture-backed creation flow and returns keyboard focus after cancel', async ({ page }) => {
  await page.goto('/compare');
  await expect(page.getByRole('grid', { name: '비교 목록' })).toBeVisible();
  const opener = page.getByRole('button', { name: '비교 만들기', exact: true });
  await opener.click();
  const dialog = page.getByRole('dialog', { name: '비교 만들기' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('textbox', { name: '제목', exact: true })).toHaveValue(/^비교 \d{2}-\d{2} #\d+$/);
  const candidates = page.waitForResponse(response => new URL(response.url()).pathname === '/api/compare/candidates'
    && new URL(response.url()).searchParams.get('q') === 'fixture');
  await dialog.getByRole('textbox', { name: '완료 Task 검색' }).fill('fixture');
  expect((await candidates).status()).toBe(200);
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(opener).toBeFocused();
});
